package tests

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func collectImports(t *testing.T, dir string) map[string][]string {
	t.Helper()
	fset := token.NewFileSet()
	out := map[string][]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			pkg := strings.Trim(imp.Path.Value, `"`)
			out[path] = append(out[path], pkg)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return out
}

func TestSharedCoreDependencyBoundaries(t *testing.T) {
	sharedDirs := []string{
		filepath.Join("..", "pkg", "core"),
		filepath.Join("..", "pkg", "protocol"),
		filepath.Join("..", "pkg", "transport"),
		filepath.Join("..", "pkg", "buildinfo"),
	}
	forbidden := []string{
		"noduno/internal/",
		"noduno/pkg/deployment",
		"noduno/pkg/client",
		"gorm.io/",
		"github.com/gofiber/",
		"fyne.io/",
	}

	for _, dir := range sharedDirs {
		for file, list := range collectImports(t, dir) {
			for _, imp := range list {
				for _, bad := range forbidden {
					if imp == bad || strings.HasPrefix(imp, bad) {
						t.Errorf("shared package (%s) has forbidden import %q", file, imp)
					}
				}
			}
		}
	}
}

func TestComponentIsolationBoundaries(t *testing.T) {
	agentForbidden := []string{"noduno/internal/api", "noduno/internal/admin", "gorm.io/", "fyne.io/"}
	for file, list := range collectImports(t, filepath.Join("..", "internal", "agent")) {
		for _, imp := range list {
			for _, bad := range agentForbidden {
				if imp == bad || strings.HasPrefix(imp, bad) {
					t.Errorf("internal/agent (%s) has forbidden import %q", file, imp)
				}
			}
		}
	}

	adminForbidden := []string{"noduno/internal/api", "noduno/internal/agent", "gorm.io/"}
	for file, list := range collectImports(t, filepath.Join("..", "internal", "admin")) {
		for _, imp := range list {
			for _, bad := range adminForbidden {
				if imp == bad || strings.HasPrefix(imp, bad) {
					t.Errorf("internal/admin (%s) has forbidden import %q", file, imp)
				}
			}
		}
	}
}
