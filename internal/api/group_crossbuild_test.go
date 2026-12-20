package api

import (
	"debug/pe"
	"os"
	"path/filepath"
	"testing"

	"noduno/internal/protocol"
)

// Exercise the actual group installer builder without using a live group secret.
func TestGroupDownloadCrossBuild(t *testing.T) {
	if os.Getenv("NODUNO_TEST_CROSSBUILD") != "1" {
		t.Skip("set NODUNO_TEST_CROSSBUILD=1 to build Windows downloads")
	}
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODUNO_SOURCE", dir)
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			f, err := buildAgent("https://example.invalid", protocol.NewID(), "desktop-test", "windows", arch)
			if err != nil {
				t.Fatal(err)
			}
			defer os.Remove(f)
			exe, err := pe.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			defer exe.Close()
			header, ok := exe.OptionalHeader.(*pe.OptionalHeader64)
			if !ok || header.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_CUI {
				t.Fatal("expected a visible Windows console executable")
			}
		})
	}
}
