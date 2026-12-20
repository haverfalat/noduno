package deployment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsRemovalPreservesUnknownFiles(t *testing.T) {
	root := t.TempDir()
	release := strings.Repeat("a", 64) + ".exe"
	for _, name := range []string{"config.json", "initial.exe", release, "health-" + release + ".running", "notes.txt", "other.exe", "health-personal.exe"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "state.json"), 0700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var rep UninstallReport
	for _, entry := range entries {
		rep.removeWindowsFile(root, entry)
	}
	if rep.CredentialRevoked || len(rep.Removed) != 4 || len(rep.Remaining) != 4 || len(rep.Failed) != 0 {
		t.Fatal(rep)
	}
	for _, name := range []string{"notes.txt", "other.exe", "state.json", "health-personal.exe"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
}
