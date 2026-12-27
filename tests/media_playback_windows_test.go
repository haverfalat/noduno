package tests

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"noduno/internal/agent/mediaplayer"
	"noduno/internal/agent/mediastage"
	"noduno/pkg/protocol"
)

func TestWindowsMediaPlayback(t *testing.T) {
	if os.Getenv("NODUNO_TEST_PLAYER") == "" {
		t.Skip("requires interactive Windows Media Player")
	}
	data := make([]byte, 44+640000)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	for i, v := range map[int]uint32{4: uint32(len(data) - 8), 16: 16, 20: 65537, 24: 8000, 28: 16000, 32: 1048578, 40: 640000} {
		binary.LittleEndian.PutUint32(data[i:], v)
	}
	path := t.TempDir() + "/test audio.wav"
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "audio.wav", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	for name, src := range map[string]string{"file": path, "url": srv.URL + "/audio.wav?example=1", "upload": "noduno-media-0123456789abcdef0123456789abcdef.wav"} {
		t.Run(name, func(t *testing.T) {
			req := &protocol.MediaPlayRequest{Source: src, Controller: "test", Kind: "audio", Volume: 0, Mode: "windowed"}
			call := func(op string) protocol.MediaPlayState {
				st, err := mediaplayer.Handle("media."+op, req)
				if err != nil {
					t.Fatal(op, err)
				}
				return st
			}
			req.MediaUpload = name == "upload"
			st := call("prepare")
			defer mediaplayer.Handle("media.stop", req)
			if req.MediaUpload {
				dest, err := mediastage.Take(src)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(dest, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			deadline := time.Now().Add(20 * time.Second)
			for st.Active && !st.Ready && time.Now().Before(deadline) {
				time.Sleep(200 * time.Millisecond)
				st = call("status")
			}
			if !st.Ready || st.Playing || st.Volume != 0 || st.DurationSec < 39 {
				t.Fatalf("prepare: %+v", st)
			}
			if !call("resume").Playing {
				t.Fatal("resume")
			}
			if call("pause").Playing {
				t.Fatal("pause")
			}
			req.SeekSec = 3
			call("seek")
			req.Volume = 37
			if call("volume").Volume != 37 {
				t.Fatal("volume")
			}
			req.Muted = true
			if !call("mute").Muted {
				t.Fatal("mute")
			}
			if call("status").PositionSec < 2 {
				t.Fatal("seek")
			}
			if call("stop").Active {
				t.Fatal("stop")
			}
		})
	}
}
