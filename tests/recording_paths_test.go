package tests

import (
	"image"
	"os"
	"testing"

	"noduno/internal/admin/media"
	"noduno/pkg/media/recording"
)

func TestEmptyRecordingDoesNotReportPreviousFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	rec := media.NewVideoSegmentRecorder("device", "camera", 15)
	rec.Start(15)
	rec.WriteImage(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	if saved := rec.Stop(); saved == "" {
		t.Fatal("recording with a frame did not save a file")
	}
	rec.Start(15)
	if saved := rec.Stop(); saved != "" {
		t.Fatalf("recording without a frame reported a previous file: %q", saved)
	}
}

func TestRecordingsCreatedTogetherHaveDistinctPaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	paths := map[string]bool{}
	for range 3 {
		png, err := recording.SaveSnapshot("device", "camera", img)
		if err != nil {
			t.Fatal(err)
		}
		wav, err := recording.NewWAV("device", "audio", 24000, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := wav.WritePCM([]byte{0, 1}); err != nil {
			t.Fatal(err)
		}
		wavPath, err := wav.Close()
		if err != nil {
			t.Fatal(err)
		}
		avi, err := recording.NewVideo("device", "screen", 15)
		if err != nil {
			t.Fatal(err)
		}
		if err := avi.WriteImage(img); err != nil {
			t.Fatal(err)
		}
		aviPath, err := avi.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{png, wavPath, aviPath} {
			if paths[path] {
				t.Fatalf("recording reused path %q", path)
			}
			paths[path] = true
			if info, err := os.Stat(path); err != nil || info.Size() == 0 {
				t.Fatalf("recording %q is missing or empty: %v", path, err)
			}
		}
	}

	empty, err := recording.NewVideo("device", "screen", 15)
	if err != nil {
		t.Fatal(err)
	}
	path, err := empty.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unused recording left a file at %q: %v", path, err)
	}
}
