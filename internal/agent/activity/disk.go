package activity

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type diskLogger struct {
	mu      sync.Mutex
	client  client.Client
	enabled bool
	paths   []string
	stopCh  chan struct{}
}

func newDiskLogger(c client.Client) *diskLogger {
	return &diskLogger{client: c}
}

func defaultWatchPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	var out []string
	for _, sub := range []string{"Desktop", "Documents", "Downloads"} {
		p := filepath.Join(home, sub)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (l *diskLogger) Apply(enabled bool, paths []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if enabled == l.enabled && sameStrings(l.paths, paths) {
		return
	}
	l.enabled = enabled
	l.paths = append([]string(nil), paths...)
	if l.stopCh != nil {
		close(l.stopCh)
		l.stopCh = nil
	}
	if enabled {
		ch := make(chan struct{})
		l.stopCh = ch
		target := append([]string(nil), paths...)
		if len(target) == 0 {
			target = defaultWatchPaths()
		}
		go l.run(ch, target)
	}
}

func addWatchRecursive(w *fsnotify.Watcher, root string, maxDirs int) int {
	added := 0
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if added >= maxDirs {
			return filepath.SkipAll
		}
		name := d.Name()
		if name == ".git" || name == "node_modules" || name == ".Trash" {
			return filepath.SkipDir
		}
		if err := w.Add(p); err == nil {
			added++
		}
		return nil
	})
	return added
}

type pendingRename struct {
	path string
	at   time.Time
}

func (l *diskLogger) run(stop <-chan struct{}, roots []string) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	defer watcher.Close()

	added := 0
	for _, root := range roots {
		added += addWatchRecursive(watcher, root, 500-added)
		if added >= 500 {
			break
		}
	}

	uname := currentUsername()
	var pending []protocol.DiskActivityEntry
	var lastRename *pendingRename

	emit := func(evType, path1, path2 string, at time.Time) {
		pending = append(pending, protocol.DiskActivityEntry{
			EventTime: at.UTC().Format(time.RFC3339),
			EventType: evType,
			Username:  uname,
			Path1:     path1,
			Path2:     path2,
			LogDate:   at.UTC().Format("2006-01-02"),
		})
	}

	flush := func() {
		if len(pending) == 0 {
			return
		}
		batch := pending
		pending = nil
		if err := l.client.Do("POST", "/agent/activity/disk", batch, nil); err != nil {
			if len(batch) < 500 {
				pending = append(batch, pending...)
			}
		}
	}

	flushTick := time.NewTicker(10 * time.Second)
	defer flushTick.Stop()

	for {
		select {
		case <-stop:
			if lastRename != nil {
				emit("deleted", lastRename.path, "", lastRename.at)
			}
			flush()
			return
		case <-flushTick.C:
			if lastRename != nil && time.Since(lastRename.at) > 750*time.Millisecond {
				emit("deleted", lastRename.path, "", lastRename.at)
				lastRename = nil
			}
			flush()
		case ev, ok := <-watcher.Events:
			if !ok {
				return
			}
			now := time.Now()
			if ev.Op&fsnotify.Rename != 0 {
				if lastRename != nil {
					emit("deleted", lastRename.path, "", lastRename.at)
				}
				lastRename = &pendingRename{path: ev.Name, at: now}
				continue
			}
			if ev.Op&fsnotify.Create != 0 {
				if lastRename != nil && now.Sub(lastRename.at) <= 750*time.Millisecond {
					evType := "moved"
					if filepath.Dir(lastRename.path) == filepath.Dir(ev.Name) {
						evType = "renamed"
					}
					emit(evType, lastRename.path, ev.Name, now)
					lastRename = nil
				} else {
					emit("created", ev.Name, "", now)
				}
				if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
					_ = watcher.Add(ev.Name)
				}
				continue
			}
			if ev.Op&fsnotify.Remove != 0 {
				emit("deleted", ev.Name, "", now)
			}
		case _, ok := <-watcher.Errors:
			if !ok {
				return
			}
		}
	}
}
