package internal_test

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
	sharedPkgs := []string{
		"actions",
		"capabilities",
		"configuration",
		"errors",
		"events",
		"operations",
		"permissions",
		"protocol",
		"transport",
	}
	forbidden := []string{
		"noduno/internal/api",
		"noduno/internal/deployment",
		"noduno/internal/client",
		"gorm.io/",
		"github.com/gofiber/",
		"fyne.io/",
	}

	for _, pkg := range sharedPkgs {
		imports := collectImports(t, pkg)
		for file, list := range imports {
			for _, imp := range list {
				for _, bad := range forbidden {
					if imp == bad || strings.HasPrefix(imp, bad) {
						t.Errorf("shared package internal/%s (%s) has forbidden import %q", pkg, file, imp)
					}
				}
			}
		}
	}
}

func TestComponentIsolationBoundaries(t *testing.T) {
	// Agent must never import API server, database ORM, or desktop GUI framework.
	agentForbidden := []string{"noduno/internal/api", "gorm.io/", "fyne.io/"}
	for file, list := range collectImports(t, filepath.Join("..", "cmd", "agent")) {
		for _, imp := range list {
			for _, bad := range agentForbidden {
				if imp == bad || strings.HasPrefix(imp, bad) {
					t.Errorf("cmd/agent (%s) has forbidden import %q", file, imp)
				}
			}
		}
	}

	// Admin UI must never import API server internals or database ORM.
	adminForbidden := []string{"noduno/internal/api", "gorm.io/"}
	for file, list := range collectImports(t, filepath.Join("..", "cmd", "admin")) {
		for _, imp := range list {
			for _, bad := range adminForbidden {
				if imp == bad || strings.HasPrefix(imp, bad) {
					t.Errorf("cmd/admin (%s) has forbidden import %q", file, imp)
				}
			}
		}
	}
}
