package screen

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	errH264Unavailable = errors.New("ffmpeg unavailable for h264 encoding")

	h264ProbeOnce sync.Once
	h264FFmpeg    string
	h264CodecName string
)

func probeH264Encoder() (string, string) {
	h264ProbeOnce.Do(func() {
		bin, err := exec.LookPath("ffmpeg")
		if err != nil {
			return
		}
		h264FFmpeg = bin
		out, err := exec.Command(bin, "-hide_banner", "-encoders").Output()
		if err != nil {
			h264CodecName = "libx264"
			return
		}
		text := string(out)
		candidates := []string{"h264_nvenc", "h264_qsv", "h264_amf", "libx264"}
		if runtime.GOOS == "darwin" {
			candidates = []string{"h264_videotoolbox", "libx264"}
		} else if runtime.GOOS == "linux" {
			candidates = []string{"h264_nvenc", "h264_vaapi", "h264_qsv", "libx264"}
		}
		for _, c := range candidates {
			if !strings.Contains(text, " "+c+" ") {
				continue
			}
			// Quick smoke test on hardware encoders so missing GPU drivers fall back cleanly.
			if c != "libx264" {
				testCmd := exec.Command(bin, "-hide_banner", "-loglevel", "error",
					"-f", "lavfi", "-i", "color=c=black:s=64x64:d=0.04",
					"-frames:v", "1", "-c:v", c, "-f", "null", "-")
				if testCmd.Run() != nil {
					continue
				}
			}
			h264CodecName = c
			return
		}
		h264CodecName = "libx264"
	})
	return h264FFmpeg, h264CodecName
}

type h264Unit struct {
	data     []byte
	keyframe bool
}

type h264StreamEncoder struct {
	mu      sync.Mutex
	w, h    int
	fps     int
	quality int
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	outCh   chan h264Unit
	closed  bool
	rowBuf  []byte
}

func (e *h264StreamEncoder) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopLocked()
}

func (e *h264StreamEncoder) Close() {
	e.Reset()
}

func (e *h264StreamEncoder) stopLocked() {
	if e.stdin != nil {
		_ = e.stdin.Close()
		e.stdin = nil
	}
	if e.cmd != nil && e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
		_ = e.cmd.Wait()
	}
	e.cmd = nil
	e.outCh = nil
	e.w, e.h, e.fps, e.quality = 0, 0, 0, 0
}

func (e *h264StreamEncoder) startLocked(w, h, fps, quality int) error {
	bin, codec := probeH264Encoder()
	if bin == "" || codec == "" {
		return errH264Unavailable
	}
	e.stopLocked()
	kbps := max(400, min(12000, quality*90))
	gop := max(15, fps*2)

	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-fflags", "nobuffer",
		"-flags", "low_delay",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h),
		"-r", strconv.Itoa(fps),
		"-i", "pipe:0",
		"-an",
		"-c:v", codec,
		"-pix_fmt", "yuv420p",
		"-g", strconv.Itoa(gop),
		"-bf", "0",
		"-flush_packets", "1",
		"-b:v", fmt.Sprintf("%dk", kbps),
		"-maxrate", fmt.Sprintf("%dk", kbps*3/2),
		"-bufsize", fmt.Sprintf("%dk", kbps),
	}
	switch codec {
	case "libx264":
		args = append(args, "-preset", "ultrafast", "-tune", "zerolatency", "-profile:v", "baseline", "-x264-params", "repeat-headers=1:aud=1")
	case "h264_nvenc":
		args = append(args, "-preset", "p1", "-tune", "ull", "-profile:v", "baseline", "-zerolatency", "1", "-aud", "1")
	case "h264_videotoolbox":
		args = append(args, "-realtime", "1", "-profile:v", "baseline")
	default:
		args = append(args, "-profile:v", "baseline")
	}
	args = append(args, "-f", "h264", "pipe:1")

	cmd := exec.Command(bin, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}

	outCh := make(chan h264Unit, 4)
	e.cmd = cmd
	e.stdin = stdin
	e.outCh = outCh
	e.w, e.h, e.fps, e.quality = w, h, fps, quality

	go readAnnexBUnits(stdout, outCh)
	return nil
}

func readAnnexBUnits(r io.Reader, out chan h264Unit) {
	defer close(out)
	var buf []byte
	tmp := make([]byte, 64*1024)
	var pending []byte
	pendingKey := false

	emit := func() {
		if len(pending) == 0 {
			return
		}
		cp := make([]byte, len(pending))
		copy(cp, pending)
		select {
		case out <- h264Unit{data: cp, keyframe: pendingKey}:
		default:
			select {
			case <-out:
			default:
			}
			select {
			case out <- h264Unit{data: cp, keyframe: pendingKey}:
			default:
			}
		}
		pending = pending[:0]
		pendingKey = false
	}

	for {
		n, err := r.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for {
				start := findStartCode(buf, 0)
				if start < 0 {
					break
				}
				next := findStartCode(buf, start+3)
				if next < 0 {
					break
				}
				nal := buf[start:next]
				buf = buf[next:]
				nalType := extractNALType(nal)
				switch nalType {
				case 9:
					// Access Unit Delimiter marks the boundary between frames.
					if len(pending) > 0 {
						emit()
					}
				case 7, 8:
					if len(pending) > 0 && !pendingKey {
						emit()
					}
					pending = append(pending, nal...)
					pendingKey = true
				case 5:
					pending = append(pending, nal...)
					pendingKey = true
					emit()
				case 1:
					if len(pending) > 0 {
						emit()
					}
					pending = append(pending, nal...)
					pendingKey = false
					emit()
				}
			}
		}
		if err != nil {
			emit()
			return
		}
	}
}

func findStartCode(b []byte, from int) int {
	for i := from; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && (b[i+2] == 1 || (b[i+2] == 0 && b[i+3] == 1)) {
			return i
		}
	}
	return -1
}

func extractNALType(nal []byte) byte {
	if len(nal) >= 4 && nal[0] == 0 && nal[1] == 0 && nal[2] == 1 {
		return nal[3] & 0x1F
	}
	if len(nal) >= 5 && nal[0] == 0 && nal[1] == 0 && nal[2] == 0 && nal[3] == 1 {
		return nal[4] & 0x1F
	}
	return 0
}

func (e *h264StreamEncoder) Encode(rgba *image.RGBA, fps, quality int) ([]byte, int, int, bool, error) {
	b := rgba.Bounds()
	w := b.Dx() &^ 1
	h := b.Dy() &^ 1
	if w < 16 || h < 16 {
		return nil, 0, 0, false, errors.New("frame too small for h264")
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cmd == nil || e.w != w || e.h != h || e.fps != fps || e.quality != quality {
		if err := e.startLocked(w, h, fps, quality); err != nil {
			return nil, 0, 0, false, err
		}
	}

	rowBytes := w * 4
	need := rowBytes * h
	if len(e.rowBuf) < need {
		e.rowBuf = make([]byte, need)
	}
	frameBuf := e.rowBuf[:need]
	for y := 0; y < h; y++ {
		off := rgba.PixOffset(b.Min.X, b.Min.Y+y)
		copy(frameBuf[y*rowBytes:(y+1)*rowBytes], rgba.Pix[off:off+rowBytes])
	}
	if _, err := e.stdin.Write(frameBuf); err != nil {
		e.stopLocked()
		return nil, 0, 0, false, err
	}

	select {
	case u, ok := <-e.outCh:
		if !ok {
			e.stopLocked()
			return nil, 0, 0, false, errors.New("h264 encoder exited")
		}
		return bytes.Clone(u.data), w, h, u.keyframe, nil
	case <-time.After(350 * time.Millisecond):
		return nil, w, h, false, nil
	}
}
