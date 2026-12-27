package mediastage

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"noduno/internal/agent/ipc"
)

var (
	namePattern = regexp.MustCompile(`^noduno-media-[a-f0-9]{32}\.[a-zA-Z0-9]{1,12}$`)
	mu          sync.Mutex
	pending     = map[string]*File{}
)

type File struct {
	name string
	Path string
}

// Reserve only agent-created directories. Never remove a path supplied by the console.
func Reserve(name string) (*File, error) {
	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("invalid media upload name")
	}
	mu.Lock()
	defer mu.Unlock()
	if pending[name] != nil {
		return nil, fmt.Errorf("media upload already reserved")
	}
	base := ""
	if ipc.IsSession0() {
		base = os.Getenv("PUBLIC")
	}
	dir, err := os.MkdirTemp(base, "noduno-playback-")
	if err != nil {
		return nil, err
	}
	f := &File{name: name, Path: filepath.Join(dir, name)}
	pending[name] = f
	return f, nil
}

func Take(name string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	f := pending[name]
	if f == nil {
		return "", fmt.Errorf("media upload expired")
	}
	delete(pending, name)
	return f.Path, nil
}

func (f *File) Close() {
	if f == nil {
		return
	}
	mu.Lock()
	if pending[f.name] == f {
		delete(pending, f.name)
	}
	mu.Unlock()
	dir := filepath.Dir(f.Path)
	if os.RemoveAll(dir) != nil {
		time.AfterFunc(3*time.Second, func() { _ = os.RemoveAll(dir) })
	}
}
