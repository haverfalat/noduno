package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fasthttp/websocket"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"noduno/internal/client"
	"noduno/internal/protocol"
	"noduno/internal/transport"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func BenchmarkMediaStages(b *testing.B) {
	im := image.NewRGBA(image.Rect(0, 0, 1440, 810))
	for y := 0; y < 810; y++ {
		for x := 0; x < 1440; x++ {
			i := im.PixOffset(x, y)
			v := byte((x/9 + y/16) * 23)
			im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = v, byte(x), byte(y), 255
		}
	}
	var buf bytes.Buffer
	encode := func() {
		buf.Reset()
		if err := jpeg.Encode(&buf, im, &jpeg.Options{Quality: 75}); err != nil {
			b.Fatal(err)
		}
	}
	encode()
	b.Run("JPEG", func(b *testing.B) {
		for b.Loop() {
			encode()
		}
	})
	data := buf.Bytes()
	b.Run("Decode", func(b *testing.B) {
		for b.Loop() {
			if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("CameraJSON", func(b *testing.B) {
		for b.Loop() {
			raw, _ := json.Marshal(protocol.CameraFrame{Kind: "frame", Data: data})
			payload, z := transport.CompressIfBeneficial(raw)
			if z {
				payload, _ = transport.Decompress(payload)
			}
			var f protocol.CameraFrame
			if err := json.Unmarshal(payload, &f); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Binary", func(b *testing.B) {
		for b.Loop() {
			raw, _ := transport.EncodeFrame(transport.Frame{Type: transport.MsgStreamChunk, Flags: transport.FlagBinary, Payload: data}, nil)
			if _, err := transport.DecodeFrame(raw, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestMediaPressureAndChanges(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 1440, 810))
	b := image.NewRGBA(a.Bounds())
	if !changedArea(a, b).Empty() {
		t.Fatal("static frame")
	}
	b.Pix[b.PixOffset(1438, 808)+2] = 1
	r := changedArea(a, b)
	if !image.Pt(1438, 808).In(r) || r.Dx() > 32 || r.Dy() > 16 || hashImage(a) == hashImage(b) {
		t.Fatal(r)
	}
	var f mediaFlow
	now := time.Now()
	for i := 0; i < 3; i++ {
		if !f.ready(now, 30, true) {
			t.Fatal(i)
		}
		f.advance(1024)
		now = now.Add(time.Second / 30)
	}
	if f.ready(now, 30, true) || f.ready(now.Add(time.Second), 30, true) {
		t.Fatal("overflow")
	}
	f.ack.Store(2)
	if !f.ready(now.Add(2*time.Second), 30, true) {
		t.Fatal("stalled")
	}
}

func BenchmarkDesktopPatch(b *testing.B) {
	a := image.NewRGBA(image.Rect(0, 0, 1440, 810))
	cur := image.NewRGBA(a.Bounds())
	cur.Pix[cur.PixOffset(517, 412)] = 255
	var buf bytes.Buffer
	for b.Loop() {
		area := changedArea(a, cur)
		buf.Reset()
		if err := jpeg.Encode(&buf, cur.SubImage(area), &jpeg.Options{Quality: 75}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(buf.Len()), "bytes/frame")
}

func TestCameraPipeSplit(t *testing.T) {
	jpegBytes := []byte{255, 216, 1, 2, 3, 255, 217}
	n := 0
	err := readMJPEG(iotest.OneByteReader(bytes.NewReader(append([]byte{9}, bytes.Repeat(jpegBytes, 3)...))), func(p []byte) bool {
		if !bytes.Equal(p, jpegBytes) {
			t.Fatal(p)
		}
		n++
		return n < 3
	})
	if err != nil || n != 3 {
		t.Fatal(err, n)
	}
}

func TestWindowedFiles(t *testing.T) {
	for _, size := range []int{0, 1, 3<<20 + 77} {
		dir := t.TempDir()
		src, err := os.CreateTemp(dir, "src")
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		content := bytes.Repeat([]byte{123}, size)
		if _, err = src.Write(content); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "uploaded")
		id := protocol.NewID()
		offset := size / 4
		if err = os.WriteFile(path+".noduno-"+id, content[:offset], 0600); err != nil {
			t.Fatal(err)
		}
		up := remoteConnection(t, nativeFiles)
		stats, err := up.UploadFile(src, protocol.FilesFrame{Op: "upload", Path: path, Offset: -1, Transfer: id, Total: int64(size)}, nil)
		if err != nil || !stats.Verified || stats.Bytes != int64(size-offset) {
			t.Fatal(size, stats, err)
		}
		dst, err := os.CreateTemp(dir, "dst")
		if err != nil {
			t.Fatal(err)
		}
		defer dst.Close()
		if _, err = dst.Write(content[:offset]); err != nil {
			t.Fatal(err)
		}
		req := protocol.FilesFrame{Op: "download", Path: path, Offset: int64(offset)}
		stats, err = remoteConnection(t, nativeFiles).DownloadFile(dst, req, nil)
		if err != nil || !stats.Verified || stats.Bytes != int64(size-offset) {
			t.Fatal(size, stats, err)
		}
		got, err := os.ReadFile(dst.Name())
		if err != nil || !bytes.Equal(got, content) {
			t.Fatal(size, err)
		}
		if offset > 0 {
			if _, err = dst.WriteAt([]byte{100}, 0); err != nil {
				t.Fatal(err)
			}
			if _, err = remoteConnection(t, nativeFiles).DownloadFile(dst, req, nil); !errors.Is(err, client.ErrIntegrity) {
				t.Fatal(err)
			}
		}
	}
}

func TestMediaWire(t *testing.T) {
	for _, start := range []int64{0, time.Now().UnixMicro()} {
		data := bytes.Repeat([]byte{18, 13, 26}, 100000)
		want := client.MediaFrame{Width: 1920, Height: 1080, Format: "jpeg", Seq: 34, Data: data, Started: start}
		if start > 0 {
			want.Patch = true
			want.X = 96
			want.Y = 48
			want.EncodeUS = 456
			want.CaptureUS = 123
		}
		c := remoteConnection(t, func(s *client.Stream) { s.WriteMediaFrame(want) })
		got, ok, err := c.ReadMediaOrJSON(&protocol.ScreenFrame{})
		if err != nil || !ok || !reflect.DeepEqual(got, want) {
			t.Fatal(err, ok)
		}
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		resp := ipcResponse{ID: "test", OK: true, Width: 1920, Height: 1080, JPEG: data, Patch: want.Patch, X: want.X, Y: want.Y}
		go func() { defer a.Close(); writeIPCMedia(a, resp) }()
		var decoded ipcResponse
		if err := readIPC(b, &decoded); err != nil || !reflect.DeepEqual(resp, decoded) {
			t.Fatal(err)
		}
	}
}

// Delay credit availability, not each read. Multiple ACKs can travel
// concurrently, as they do over a high-latency network.
func BenchmarkFileWindow(b *testing.B) {
	const size = 2 << 20
	file, err := os.CreateTemp(b.TempDir(), "bench")
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(size); err != nil {
		b.Fatal(err)
	}
	for _, chunk := range []int{0, 256 << 10} {
		b.Run(fmt.Sprintf("chunk-%d", chunk), func(b *testing.B) {
			type credit struct {
				due    time.Time
				offset int64
			}
			acks := make(chan credit, 8)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var up websocket.Upgrader
				ws, err := up.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer ws.Close()
				for {
					_, p, err := ws.ReadMessage()
					if err != nil {
						return
					}
					var offset int64
					if transport.IsNDP2(p) {
						f, err := transport.DecodeFrame(p, nil)
						if err != nil {
							return
						}
						offset = int64(binary.BigEndian.Uint64(f.Payload)) + int64(len(f.Payload)-8)
					} else {
						var f protocol.FilesFrame
						if json.Unmarshal(p, &f) != nil {
							return
						}
						if f.Done {
							continue
						}
						offset = f.Offset + int64(len(f.Data))
					}
					acks <- credit{time.Now().Add(40 * time.Millisecond), offset}
				}
			}))
			defer server.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if err != nil {
				b.Fatal(err)
			}
			defer ws.Close()
			stream := &client.Stream{Conn: ws}
			b.SetBytes(size)
			for b.Loop() {
				_, err = stream.SendFileBody(file, protocol.FilesFrame{Total: size, ChunkSize: chunk}, func() (protocol.FilesFrame, error) {
					a := <-acks
					time.Sleep(time.Until(a.due))
					return protocol.FilesFrame{Offset: a.offset}, nil
				}, nil)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestDistantDesktopEdits(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 1440, 810))
	cur := image.NewRGBA(a.Bounds())
	cur.Pix[0] = 255
	cur.Pix[cur.PixOffset(1439, 809)] = 123
	var buf bytes.Buffer
	img, patch, x, y := desktopRegion(a, cur, true, true, &buf)
	if !patch || x != protocol.TileMarker || y != 2 || buf.Len() != 8 || img.Bounds() != image.Rect(0, 0, 128, 64) {
		t.Fatal(x, y, buf.Len())
	}
	if binary.BigEndian.Uint16(buf.Bytes()[4:]) != 1408 || binary.BigEndian.Uint16(buf.Bytes()[6:]) != 768 {
		t.Fatal("edge tile")
	}
	var f mediaFlow
	now := time.Now()
	f.ready(now, 30, true)
	f.advance(150 << 10)
	if f.ready(now.Add(50*time.Millisecond), 30, true) {
		t.Fatal("oversized frame did not apply backpressure")
	}
	f.ack.Store(1)
	if !f.ready(now.Add(time.Second), 30, true) {
		t.Fatal("ack did not release credit")
	}
}

func BenchmarkDistantEdits(b *testing.B) {
	a := image.NewRGBA(image.Rect(0, 0, 1440, 810))
	for i := range a.Pix {
		a.Pix[i] = byte(i / 11)
	}
	cur := image.NewRGBA(a.Bounds())
	copy(cur.Pix, a.Pix)
	cur.Pix[0] ^= 255
	cur.Pix[cur.PixOffset(1439, 809)] ^= 255
	for _, tiles := range []bool{false, true} {
		b.Run(fmt.Sprintf("tiles=%v", tiles), func(b *testing.B) {
			var buf bytes.Buffer
			for b.Loop() {
				buf.Reset()
				img, _, _, _ := desktopRegion(a, cur, true, tiles, &buf)
				if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(buf.Len()), "bytes/frame")
		})
	}
}

func TestLosslessScreenPreservesScale(t *testing.T) {
	for level := 0; level <= 4; level++ {
		for _, multi := range []bool{false, true} {
			for _, scale := range []float64{.5, .75, 1} {
				q, s := screenEncoding(100, scale, "png", level, true, multi)
				if q != 100 || s != scale {
					t.Fatalf("level %d, multi %t: got %d %.2f", level, multi, q, s)
				}
			}
		}
	}
	if q, s := screenEncoding(75, .75, "jpeg", 4, true, true); q >= 75 || s >= .75 {
		t.Fatal("adaptive JPEG disabled")
	}
}
