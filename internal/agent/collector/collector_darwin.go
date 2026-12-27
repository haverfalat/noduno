//go:build darwin

package collector

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	macWinMu       sync.Mutex
	macWinApp      string
	macWinTitle    string
	macWinCachedAt time.Time
)

func GetActiveWindowTitle() (appName, title string) {
	macWinMu.Lock()
	if time.Since(macWinCachedAt) < 2*time.Second {
		a, t := macWinApp, macWinTitle
		macWinMu.Unlock()
		return a, t
	}
	macWinMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", `tell application "System Events"
set fp to first application process whose frontmost is true
set aname to name of fp
set wtitle to ""
try
  set wtitle to name of front window of fp
end try
return aname & "|||" & wtitle
end tell`).Output()
	if err != nil {
		return "", ""
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|||", 2)
	if len(parts) == 2 {
		appName, title = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	} else {
		appName, title = strings.TrimSpace(string(out)), ""
	}
	macWinMu.Lock()
	macWinApp, macWinTitle, macWinCachedAt = appName, title, time.Now()
	macWinMu.Unlock()
	return appName, title
}

func SnapshotOpenWindows() map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", `tell application "System Events"
set res to ""
repeat with p in (every application process whose visible is true)
  set pname to name of p
  try
    repeat with w in (every window of p)
      set wname to name of w
      if wname is not "" then
        set res to res & pname & "|||" & wname & linefeed
      end if
    end repeat
  end try
end repeat
return res
end tell`).Output()
	if err != nil {
		return nil
	}
	res := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if parts := strings.SplitN(line, "|||", 2); len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
			app := strings.TrimSpace(parts[0])
			title := strings.TrimSpace(parts[1])
			res[app+":"+title] = title + " (" + app + ")"
		}
	}
	return res
}
