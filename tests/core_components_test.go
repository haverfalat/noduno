package tests

import (
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"noduno/internal/agent/files"
	"noduno/internal/agent/spool"
	"noduno/pkg/buildinfo"
	"noduno/pkg/deployment"
	"noduno/pkg/media/recording"
)

func TestBuildInfoReadsRootVersion(t *testing.T) {
	v := buildinfo.Current()
	if v == "" || v == "0.0.0-dev" {
		t.Fatalf("expected non-empty embedded VERSION, got %q", v)
	}
}

func TestEmbeddedConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "agent")
	dst := filepath.Join(dir, "agent-group")
	if err := os.WriteFile(src, []byte("fake-binary-payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := deployment.ReadEmbeddedConfig(src); ok {
		t.Fatal("expected no embedded config in plain binary")
	}
	want := deployment.EmbeddedConfig{Server: "https://noduno.example.com", Token: "secret-123", Version: "1.0.0"}
	if err := deployment.WriteEmbeddedConfig(src, dst, want); err != nil {
		t.Fatal(err)
	}
	got, ok := deployment.ReadEmbeddedConfig(dst)
	if !ok || got != want {
		t.Fatalf("got (%+v, %v), want (%+v, true)", got, ok, want)
	}
}

func TestEmbeddedConfigCannotTruncateItsSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent")
	payload := []byte("example agent executable bytes")
	if err := os.WriteFile(path, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := deployment.EmbeddedConfig{Server: "https://noduno.example.com"}
	if err := deployment.WriteEmbeddedConfig(path, path, cfg); err == nil {
		t.Fatal("writing an installer over its source unexpectedly succeeded")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(payload) {
		t.Fatalf("source installer contents changed: %q, err=%v", data, err)
	}
}

func TestSpoolEnqueueFlushAndRetention(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "events.db")
	q := spool.New[string](dbPath, 3)

	if err := q.Enqueue([]string{"e1", "e2", "e3", "e4"}); err != nil {
		t.Fatal(err)
	}

	errOffline := errors.New("offline")
	if err := q.Flush(2, func([]string) error { return errOffline }); !errors.Is(err, errOffline) {
		t.Fatalf("expected offline error, got %v", err)
	}

	var got []string
	if err := q.Flush(2, func(batch []string) error {
		got = append(got, batch...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != "e2" || got[2] != "e4" {
		t.Fatalf("unexpected flushed items: %v", got)
	}
}

func TestMediaRecordingsWAVAndVideo(t *testing.T) {
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	wavRec, err := recording.NewWAV("test-host", "audio", 24000, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := wavRec.WritePCM(make([]byte, 4800)); err != nil {
		t.Fatal(err)
	}
	wavPath, err := wavRec.Close()
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(wavPath); err != nil || st.Size() < 4844 {
		t.Fatalf("invalid WAV output: err=%v size=%v", err, st)
	}

	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	img.Set(10, 10, color.RGBA{R: 255, A: 255})
	vidRec, err := recording.NewVideo("test-host", "screen", 15)
	if err != nil {
		t.Fatal(err)
	}
	if err := vidRec.WriteImage(img); err != nil {
		t.Fatal(err)
	}
	vidPath, err := vidRec.Close()
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(vidPath); err != nil || st.Size() == 0 {
		t.Fatalf("invalid AVI output: err=%v size=%v", err, st)
	}
}

func TestAgentFilesCopyAndArchive(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "hello.txt"), []byte("noduno"), 0o644); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "copied")
	if err := files.CopyTree(src, copied); err != nil {
		t.Fatal(err)
	}
	zipFile := filepath.Join(dir, "bundle.zip")
	if err := files.ZipPaths(zipFile, []string{copied}); err != nil {
		t.Fatal(err)
	}
	extracted := filepath.Join(dir, "extracted")
	if err := files.ExtractZip(zipFile, extracted); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(extracted, "copied", "nested", "hello.txt"))
	if err != nil || string(data) != "noduno" {
		t.Fatalf("round-trip file mismatch: %q err=%v", string(data), err)
	}
}

func TestCopyTreePreservesReadOnlyDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not enforce Unix directory modes")
	}
	root := t.TempDir()
	source, destination := filepath.Join(root, "source"), filepath.Join(root, "destination")
	if err := os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "notes.txt"), []byte("example"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(source, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(source, 0755)
		_ = os.Chmod(destination, 0755)
	})
	if err := files.CopyTree(source, destination); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0555 {
		t.Fatalf("copied directory mode = %o, want 555", info.Mode().Perm())
	}
	data, err := os.ReadFile(filepath.Join(destination, "notes.txt"))
	if err != nil || string(data) != "example" {
		t.Fatalf("copied file = %q, err = %v", data, err)
	}
}
