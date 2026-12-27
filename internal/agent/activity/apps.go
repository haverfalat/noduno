package activity

import (
	"os/user"
	"strings"
	"sync"
	"time"

	"noduno/internal/agent/collector"
	"noduno/internal/agent/ipc"
	"noduno/internal/agent/screen"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type appLogger struct {
	mu       sync.Mutex
	client   client.Client
	enabled  bool
	minUsage int
	stopCh   chan struct{}
}

func newAppLogger(c client.Client) *appLogger {
	return &appLogger{client: c}
}

func (l *appLogger) Apply(enabled bool, minUsageSec int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.minUsage = minUsageSec
	if enabled == l.enabled {
		return
	}
	l.enabled = enabled
	if l.stopCh != nil {
		close(l.stopCh)
		l.stopCh = nil
	}
	if enabled {
		ch := make(chan struct{})
		l.stopCh = ch
		go l.run(ch)
	}
}

func currentUsername() string {
	// Prefer the active interactive user session over the SYSTEM/computer account (e.g. WORKGROUP\PC$).
	sessions, helper := ipc.CollectSessionReport()
	if helper != nil && helper.Username != "" && !isMachineAccount(helper.Username) {
		return helper.Username
	}
	for _, s := range sessions {
		if s.Active && s.Username != "" {
			u := s.Username
			if s.Domain != "" && !strings.Contains(u, `\`) {
				u = s.Domain + `\` + u
			}
			if !isMachineAccount(u) {
				return u
			}
		}
	}
	for _, s := range sessions {
		if s.Username != "" && !isMachineAccount(s.Username) {
			if s.Domain != "" && !strings.Contains(s.Username, `\`) {
				return s.Domain + `\` + s.Username
			}
			return s.Username
		}
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return ""
}

func isMachineAccount(name string) bool {
	trimmed := strings.TrimSpace(name)
	return strings.HasSuffix(trimmed, "$") || strings.EqualFold(trimmed, `NT AUTHORITY\SYSTEM`)
}

func (l *appLogger) run(stop <-chan struct{}) {
	pollTick := time.NewTicker(500 * time.Millisecond)
	flushTick := time.NewTicker(4 * time.Second)
	defer pollTick.Stop()
	defer flushTick.Stop()

	var curApp, curTitle string
	var curStart time.Time
	var pending []protocol.AppActivityEntry
	uname := currentUsername()

	recordSession := func(end time.Time) {
		if curApp == "" && curTitle == "" {
			return
		}
		if u := currentUsername(); u != "" {
			uname = u
		}
		dur := int64(end.Sub(curStart).Seconds())
		l.mu.Lock()
		minU := l.minUsage
		l.mu.Unlock()
		if minU > 0 && dur < int64(minU) {
			return
		}
		if dur <= 0 {
			dur = 1
		}
		pending = append(pending, protocol.AppActivityEntry{
			AppName:     curApp,
			WindowTitle: curTitle,
			StartedAt:   curStart.UTC().Format(time.RFC3339),
			DurationSec: dur,
			Username:    uname,
			LogDate:     curStart.UTC().Format("2006-01-02"),
		})
	}

	flush := func() {
		if len(pending) == 0 {
			return
		}
		batch := pending
		pending = nil
		if err := l.client.Do("POST", "/agent/activity/apps", batch, nil); err != nil {
			if len(batch) < 500 {
				pending = append(batch, pending...)
			}
		}
	}

	for {
		select {
		case <-stop:
			recordSession(time.Now())
			flush()
			return
		case now := <-pollTick.C:
			if screen.IsHeadless() {
				continue
			}
			app, title := collector.GetActiveWindowTitle()
			if app != curApp || title != curTitle {
				if !curStart.IsZero() {
					recordSession(now)
				}
				curApp = app
				curTitle = title
				curStart = now
			}
		case <-flushTick.C:
			if len(pending) > 0 {
				flush()
			}
		}
	}
}
