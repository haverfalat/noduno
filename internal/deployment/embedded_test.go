package deployment

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "agent")
	dst := filepath.Join(dir, "agent-group")
	if err := os.WriteFile(src, []byte("fake-binary-payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadEmbeddedConfig(src); ok {
		t.Fatal("expected no embedded config in plain binary")
	}
	want := EmbeddedConfig{Server: "https://noduno.example.com", Token: "secret-123", Version: "1.0.0"}
	if err := WriteEmbeddedConfig(src, dst, want); err != nil {
		t.Fatal(err)
	}
	got, ok := ReadEmbeddedConfig(dst)
	if !ok {
		t.Fatal("expected embedded config to be read back")
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
