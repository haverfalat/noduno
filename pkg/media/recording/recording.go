package recording

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-audio/audio"
	"github.com/go-audio/wav"
	"github.com/icza/mjpeg"
)

func SanitizeName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "device"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func RootDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.TempDir()
	}
	dir := filepath.Join(home, "Documents", "NodunoAdmin", "Recordings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func DirFor(host string) (string, error) {
	root, err := RootDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, SanitizeName(host), time.Now().Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func createRecording(host, kind, extension string) (*os.File, error) {
	dir, err := DirFor(host)
	if err != nil {
		return nil, err
	}
	pattern := time.Now().Format("150405") + "_" + SanitizeName(kind) + "_*" + extension
	return os.CreateTemp(dir, pattern)
}

func SaveSnapshot(host, kind string, img image.Image) (string, error) {
	if img == nil {
		return "", fmt.Errorf("no image frame available yet")
	}
	f, err := createRecording(host, kind, ".png")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

type WAVRecorder struct {
	mu       sync.Mutex
	f        *os.File
	enc      *wav.Encoder
	path     string
	rate     int
	channels int
	closed   bool
}

func NewWAV(host, kind string, sampleRate, channels int) (*WAVRecorder, error) {
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	if channels <= 0 {
		channels = 1
	}
	f, err := createRecording(host, kind, ".wav")
	if err != nil {
		return nil, err
	}
	enc := wav.NewEncoder(f, sampleRate, 16, channels, 1)
	return &WAVRecorder{
		f:        f,
		enc:      enc,
		path:     f.Name(),
		rate:     sampleRate,
		channels: channels,
	}, nil
}

func (r *WAVRecorder) Path() string { return r.path }

func (r *WAVRecorder) WritePCM(pcm []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.enc == nil || len(pcm) < 2 {
		return nil
	}
	n := len(pcm) / 2
	samples := make([]int, n)
	for i := 0; i < n; i++ {
		samples[i] = int(int16(binary.LittleEndian.Uint16(pcm[i*2 : i*2+2])))
	}
	buf := &audio.IntBuffer{
		Format:         &audio.Format{NumChannels: r.channels, SampleRate: r.rate},
		Data:           samples,
		SourceBitDepth: 16,
	}
	return r.enc.Write(buf)
}

func (r *WAVRecorder) Close() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.f == nil {
		return r.path, nil
	}
	r.closed = true
	encErr := r.enc.Close()
	closeErr := r.f.Close()
	r.f = nil
	r.enc = nil
	if encErr != nil {
		return r.path, encErr
	}
	return r.path, closeErr
}

type VideoRecorder struct {
	mu     sync.Mutex
	writer mjpeg.AviWriter
	path   string
	fps    int32
	closed bool
}

func NewVideo(host, kind string, fps int) (*VideoRecorder, error) {
	if fps <= 0 {
		fps = 15
	}
	f, err := createRecording(host, kind, ".avi")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return &VideoRecorder{path: path, fps: int32(fps)}, nil
}

func (r *VideoRecorder) Path() string { return r.path }

func (r *VideoRecorder) WriteImage(img image.Image) error {
	if img == nil {
		return nil
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 84}); err != nil {
		return err
	}
	b := img.Bounds()
	return r.WriteJPEG(buf.Bytes(), b.Dx(), b.Dy())
}

func (r *VideoRecorder) WriteJPEG(jpegBytes []byte, w, h int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || len(jpegBytes) == 0 {
		return nil
	}
	if r.writer == nil {
		if w <= 0 || h <= 0 {
			w, h = 1280, 720
		}
		aw, err := mjpeg.New(r.path, int32(w), int32(h), r.fps)
		if err != nil {
			return err
		}
		r.writer = aw
	}
	return r.writer.AddFrame(jpegBytes)
}

func (r *VideoRecorder) Close() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return r.path, nil
	}
	r.closed = true
	if r.writer == nil {
		return r.path, os.Remove(r.path)
	}
	err := r.writer.Close()
	r.writer = nil
	return r.path, err
}
