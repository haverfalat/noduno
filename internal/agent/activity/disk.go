package activity

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type diskLogger struct {
	mu          sync.Mutex
	client      client.Client
	enabled     bool
	paths       []string
	otherDrives bool
	allFiles    bool
	stopCh      chan struct{}
}

func newDiskLogger(c client.Client) *diskLogger {
	return &diskLogger{client: c}
}

func defaultWatchPaths() []string {
	seen := map[string]bool{}
	var out []string
	addDir := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if seen[key] {
			return
		}
		if st, err := os.Stat(clean); err == nil && st.IsDir() {
			seen[key] = true
			out = append(out, clean)
		}
	}

	addUserRoot := func(home string) {
		for _, sub := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Videos", "Music"} {
			addDir(filepath.Join(home, sub))
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" && !strings.Contains(strings.ToLower(home), "systemprofile") {
		addUserRoot(home)
	}

	if runtime.GOOS == "windows" {
		usersRoot := `C:\Users`
		if entries, err := os.ReadDir(usersRoot); err == nil {
			skip := map[string]bool{
				"default": true, "default user": true, "all users": true, "public": true,
			}
			for _, e := range entries {
				if !e.IsDir() || skip[strings.ToLower(e.Name())] {
					continue
				}
				addUserRoot(filepath.Join(usersRoot, e.Name()))
			}
		}
		addDir(`C:\Users\Public\Desktop`)
		addDir(`C:\Users\Public\Documents`)
	} else {
		base := "/home"
		if runtime.GOOS == "darwin" {
			base = "/Users"
		}
		if entries, err := os.ReadDir(base); err == nil {
			for _, e := range entries {
				if !e.IsDir() || e.Name() == "Shared" {
					continue
				}
				addUserRoot(filepath.Join(base, e.Name()))
			}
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

func otherDriveRoots() []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if clean == "" || seen[key] {
			return
		}
		if st, err := os.Stat(clean); err == nil && st.IsDir() {
			seen[key] = true
			out = append(out, clean)
		}
	}
	if runtime.GOOS == "windows" {
		for letter := 'A'; letter <= 'Z'; letter++ {
			if letter == 'C' {
				continue
			}
			add(string(letter) + `:\`)
		}
		return out
	}
	if runtime.GOOS == "darwin" {
		if entries, err := os.ReadDir("/Volumes"); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					add(filepath.Join("/Volumes", e.Name()))
				}
			}
		}
		return out
	}
	for _, base := range []string{"/mnt", "/media"} {
		if entries, err := os.ReadDir(base); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					add(filepath.Join(base, e.Name()))
				}
			}
		}
	}
	if users, err := os.ReadDir("/run/media"); err == nil {
		for _, u := range users {
			if !u.IsDir() {
				continue
			}
			userDir := filepath.Join("/run/media", u.Name())
			if vols, err := os.ReadDir(userDir); err == nil {
				for _, v := range vols {
					if v.IsDir() {
						add(filepath.Join(userDir, v.Name()))
					}
				}
			}
		}
	}
	return out
}

func allFilesystemRoots() []string {
	if runtime.GOOS == "windows" {
		var out []string
		for letter := 'A'; letter <= 'Z'; letter++ {
			p := string(letter) + `:\`
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				out = append(out, p)
			}
		}
		return out
	}
	return []string{"/"}
}

func (l *diskLogger) Apply(enabled bool, paths []string, otherDrives, allFiles bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if enabled == l.enabled && sameStrings(l.paths, paths) && otherDrives == l.otherDrives && allFiles == l.allFiles {
		return
	}
	l.enabled = enabled
	l.paths = append([]string(nil), paths...)
	l.otherDrives = otherDrives
	l.allFiles = allFiles
	if l.stopCh != nil {
		close(l.stopCh)
		l.stopCh = nil
	}
	if enabled {
		ch := make(chan struct{})
		l.stopCh = ch
		target := append([]string(nil), paths...)
		if len(target) == 0 {
			if allFiles {
				target = allFilesystemRoots()
			} else {
				target = defaultWatchPaths()
				if otherDrives {
					target = append(target, otherDriveRoots()...)
				}
			}
		}
		go l.run(ch, target, allFiles, otherDrives)
	}
}

func addWatchRecursive(w *fsnotify.Watcher, root string, maxDirs int, allFiles bool) int {
	added := 0
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if added >= maxDirs {
			return filepath.SkipAll
		}
		if runtime.GOOS != "windows" {
			if p == "/proc" || p == "/sys" || p == "/dev" {
				return filepath.SkipDir
			}
		}
		if !allFiles {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == ".Trash" || name == "$RECYCLE.BIN" {
				return filepath.SkipDir
			}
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

func (l *diskLogger) run(stop <-chan struct{}, roots []string, allFiles, otherDrives bool) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("disk activity watcher error: %v", err)
		return
	}
	defer watcher.Close()

	maxDirs := 1500
	if allFiles {
		maxDirs = 12000
	} else if otherDrives {
		maxDirs = 4000
	}
	added := 0
	for _, root := range roots {
		added += addWatchRecursive(watcher, root, maxDirs-added, allFiles)
		if added >= maxDirs {
			break
		}
	}
	log.Printf("disk activity watching %d directories across %d root(s) (all=%v otherDrives=%v)", added, len(roots), allFiles, otherDrives)

	uname := currentUsername()
	var pending []protocol.DiskActivityEntry
	var lastRename *pendingRename
	lastWrite := map[string]time.Time{}

	emit := func(evType, path1, path2 string, at time.Time) {
		if u := currentUsername(); u != "" {
			uname = u
		}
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

	flushTick := time.NewTicker(3 * time.Second)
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
			if len(lastWrite) > 512 {
				cutoff := time.Now().Add(-10 * time.Second)
				for k, v := range lastWrite {
					if v.Before(cutoff) {
						delete(lastWrite, k)
					}
				}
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
				lastWrite[ev.Name] = now
				if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
					_ = addWatchRecursive(watcher, ev.Name, 64, allFiles)
				}
				continue
			}
			if ev.Op&fsnotify.Remove != 0 {
				delete(lastWrite, ev.Name)
				emit("deleted", ev.Name, "", now)
				continue
			}
			if ev.Op&fsnotify.Write != 0 {
				if prev, ok := lastWrite[ev.Name]; ok && now.Sub(prev) < 2*time.Second {
					continue
				}
				lastWrite[ev.Name] = now
				emit("modified", ev.Name, "", now)
			}
		case _, ok := <-watcher.Errors:
			if !ok {
				return
			}
		}
	}
}
