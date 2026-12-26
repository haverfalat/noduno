package activity

import (
	"sync"
	"time"

	"noduno/internal/agent/screen"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

const idleThreshold = 2 * time.Minute

type screenshotLogger struct {
	mu       sync.Mutex
	client   client.Client
	enabled  bool
	interval int
	skipIdle bool
	stopCh   chan struct{}
}

func newScreenshotLogger(c client.Client) *screenshotLogger {
	return &screenshotLogger{client: c}
}

func (l *screenshotLogger) Apply(enabled bool, intervalSec int, skipIdle bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if intervalSec < 10 {
		intervalSec = 60
	}
	if enabled == l.enabled && intervalSec == l.interval && skipIdle == l.skipIdle {
		return
	}
	l.enabled = enabled
	l.interval = intervalSec
	l.skipIdle = skipIdle
	if l.stopCh != nil {
		close(l.stopCh)
		l.stopCh = nil
	}
	if enabled {
		ch := make(chan struct{})
		l.stopCh = ch
		go l.run(ch, time.Duration(intervalSec)*time.Second, skipIdle)
	}
}

func (l *screenshotLogger) run(stop <-chan struct{}, interval time.Duration, skipIdle bool) {
	capture := func() {
		if screen.IsHeadless() {
			return
		}
		if skipIdle && idleDuration() >= idleThreshold {
			return
		}
		img, err := screen.CaptureScreenSnapshot(2560, 88)
		if err != nil || len(img) == 0 {
			return
		}
		_ = l.client.Do("POST", "/agent/activity/screenshots", protocol.ScreenshotUpload{
			CapturedAt: time.Now().UTC().Format(time.RFC3339),
			ImageJPEG:  img,
		}, nil)
	}

	capture()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			capture()
		}
	}
}
