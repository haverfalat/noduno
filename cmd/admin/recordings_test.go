package main

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"testing"
)

func TestWAVAndMJPEGRecorders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// 1. Snapshot PNG
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	img.Set(10, 10, color.RGBA{R: 255, G: 120, B: 40, A: 255})
	snapPath, err := saveSnapshotImage("test-host", "screen", img)
	if err != nil {
		t.Fatalf("saveSnapshotImage failed: %v", err)
	}
	if st, err := os.Stat(snapPath); err != nil || st.Size() < 32 {
		t.Fatalf("expected valid PNG snapshot at %s, err=%v", snapPath, err)
	}

	// 2. WAV Recorder
	wav, err := newWAVRecorder("test-host", "mic", 24000, 1)
	if err != nil {
		t.Fatalf("newWAVRecorder failed: %v", err)
	}
	pcm := make([]byte, 4800)
	if err := wav.WritePCM(pcm); err != nil {
		t.Fatalf("WritePCM failed: %v", err)
	}
	wavPath, err := wav.Close()
	if err != nil {
		t.Fatalf("wav Close failed: %v", err)
	}
	wavData, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatalf("read wav failed: %v", err)
	}
	if len(wavData) != 44+len(pcm) || !bytes.Equal(wavData[0:4], []byte("RIFF")) || !bytes.Equal(wavData[8:12], []byte("WAVE")) {
		t.Fatalf("invalid WAV header/length: len=%d", len(wavData))
	}

	// 3. Video segment recorder with dimension rollover
	vrec := newVideoSegmentRecorder("test-host", "camera", 15)
	vrec.Start(15)
	vrec.WriteImage(image.NewRGBA(image.Rect(0, 0, 64, 48)))
	vrec.WriteImage(image.NewRGBA(image.Rect(0, 0, 64, 48)))
	// Switch dimensions mid-recording -> should cleanly finalize first segment and start a new one.
	vrec.WriteImage(image.NewRGBA(image.Rect(0, 0, 80, 60)))
	aviPath := vrec.Stop()
	if aviPath == "" {
		t.Fatal("expected AVI recording path")
	}
	aviData, err := os.ReadFile(aviPath)
	if err != nil {
		t.Fatalf("read avi failed: %v", err)
	}
	if len(aviData) < 256 || !bytes.Equal(aviData[0:4], []byte("RIFF")) || !bytes.Equal(aviData[8:12], []byte("AVI ")) {
		t.Fatalf("invalid AVI header/length: len=%d", len(aviData))
	}
}
