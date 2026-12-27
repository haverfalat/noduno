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

	"noduno/internal/agent/diag"
	"noduno/internal/agent/spool"
	"noduno/pkg/client"
	"noduno/pkg/core/events"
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
		if runtime.GOOS == "windows" {
			for _, sub := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Videos", "Music"} {
				addDir(filepath.Join(home, sub))
			}
			return
		}
		// On Linux/macOS, watch the user's home directory directly so files outside
		// XDG Desktop/Documents (e.g. minimal desktops, Hyprland, servers) are captured.
		addDir(home)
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
		if runtime.GOOS == "linux" {
			addDir("/root")
			if len(out) == 0 {
				addDir("/opt")
				addDir("/srv")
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

func allFilesystemRoots(otherDrives bool) []string {
	if runtime.GOOS == "windows" {
		if !otherDrives {
			return []string{`C:\`}
		}
		var out []string
		for letter := 'A'; letter <= 'Z'; letter++ {
			p := string(letter) + `:\`
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				out = append(out, p)
			}
		}
		return out
	}
	// Prioritize user and data directories before /usr or /var so inotify watch limits
	// never starve user activity on Linux.
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if seen[p] {
			return
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range []string{"/home", "/root", "/opt", "/srv", "/etc", "/tmp", "/var", "/usr"} {
		add(p)
	}
	if otherDrives {
		for _, p := range otherDriveRoots() {
			add(p)
		}
	}
	if len(out) == 0 {
		return []string{"/"}
	}
	return out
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
				target = allFilesystemRoots(otherDrives)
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

var noisyDirs = map[string]bool{
	".git": true, "node_modules": true, ".Trash": true, "$RECYCLE.BIN": true,
	".cache": true, ".npm": true, ".cargo": true, ".rustup": true, ".gradle": true,
	".m2": true, ".venv": true, "__pycache__": true, ".mozilla": true,
	".thunderbird": true, "Cache": true, "CachedData": true, "Code Cache": true,
	"GPUCache": true, "Trash": true,
}

func addWatchRecursive(w *fsnotify.Watcher, root string, maxDirs int, allFiles bool) int {
	added := 0
	selfDir := filepath.Clean(filepath.Dir(spool.DefaultAgentEventPath()))
	limitHit := false
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if added >= maxDirs || limitHit {
			return filepath.SkipAll
		}
		clean := filepath.Clean(p)
		if clean == selfDir {
			return filepath.SkipDir
		}
		if runtime.GOOS != "windows" {
			if clean == "/proc" || clean == "/sys" || clean == "/dev" ||
				clean == "/snap" || clean == "/var/lib/docker" || clean == "/var/lib/containerd" ||
				(clean == "/run" && root != "/run/media") {
				return filepath.SkipDir
			}
		}
		if !allFiles {
			name := d.Name()
			if noisyDirs[name] {
				return filepath.SkipDir
			}
			// Skip deep hidden dot-directories under home (except the root itself).
			if clean != filepath.Clean(root) && strings.HasPrefix(name, ".") && name != ".ssh" && name != ".config" {
				return filepath.SkipDir
			}
		}
		if err := w.Add(clean); err == nil {
			added++
		} else if strings.Contains(strings.ToLower(err.Error()), "no space left on device") {
			limitHit = true
			log.Printf("disk activity: inotify watch limit reached after %d dirs (increase fs.inotify.max_user_watches)", added)
			return filepath.SkipAll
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

	selfDir := filepath.Clean(filepath.Dir(spool.DefaultAgentEventPath()))
	isSelfPath := func(p string) bool {
		if p == "" || selfDir == "" {
			return false
		}
		c := filepath.Clean(p)
		return c == selfDir || strings.HasPrefix(c, selfDir+string(filepath.Separator))
	}

	uname := currentUsername()
	var pending []protocol.DiskActivityEntry
	var lastRename *pendingRename
	lastWrite := map[string]time.Time{}

	emit := func(evType, path1, path2 string, at time.Time) {
		if isSelfPath(path1) || isSelfPath(path2) {
			return
		}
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

		// Enrich newly created/moved files on removable drives or executables with size + SHA-256.
		if evType == "created" || evType == "moved" {
			targetPath := path1
			if path2 != "" {
				targetPath = path2
			}
			if isRemovablePath(targetPath) {
				size, hash := fileSizeAndHash(targetPath)
				diag.PublishOrSpoolEvents(l.client, []protocol.AgentEvent{{
					Action:   "hardware.usb.file_transfer",
					Detail:   filepath.Base(targetPath),
					Category: events.CatDeviceActivity,
					Severity: events.SevInfo,
					Metadata: map[string]any{
						"path": targetPath, "size_bytes": size, "sha256_short": hash, "username": uname, "op": evType,
					},
				}})
			}
			if evType == "created" && isExecutablePath(targetPath) {
				size, hash := fileSizeAndHash(targetPath)
				diag.PublishOrSpoolEvents(l.client, []protocol.AgentEvent{{
					Action:   "security.executable.created",
					Detail:   filepath.Base(targetPath),
					Category: events.CatDeviceActivity,
					Severity: events.SevWarn,
					Metadata: map[string]any{
						"path": targetPath, "size_bytes": size, "sha256_short": hash, "username": uname,
					},
				}})
			}
		}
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
