package activity

import (
	"bytes"
	"image/jpeg"
	"sync"
	"time"

	"noduno/internal/agent/screen"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

const (
	idleThreshold          = 2 * time.Minute
	periodicMaxWidth       = 1280
	periodicJPEGQuality    = 55
	fingerprintW           = 32
	fingerprintH           = 18
	minVisualChangeMAD     = 3 // out of 255 (~1.2% mean luma delta)
	maxDedupeSuppressAfter = 15 * time.Minute
)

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
	var lastFP []uint8
	var lastSent time.Time

	capture := func() {
		if screen.IsHeadless() {
			return
		}
		if skipIdle && idleDuration() >= idleThreshold {
			return
		}
		img, err := screen.CaptureScreenSnapshot(periodicMaxWidth, periodicJPEGQuality)
		if err != nil || len(img) == 0 {
			return
		}
		fp := lumaFingerprint(img)
		if len(fp) > 0 && len(lastFP) == len(fp) && time.Since(lastSent) < maxDedupeSuppressAfter {
			if meanAbsDiff(lastFP, fp) < minVisualChangeMAD {
				return
			}
		}
		err = l.client.Do("POST", "/agent/activity/screenshots", protocol.ScreenshotUpload{
			CapturedAt: time.Now().UTC().Format(time.RFC3339),
			ImageJPEG:  img,
		}, nil)
		if err == nil {
			lastFP = fp
			lastSent = time.Now()
		}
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

func lumaFingerprint(jpegBytes []byte) []uint8 {
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	out := make([]uint8, fingerprintW*fingerprintH)
	for gy := 0; gy < fingerprintH; gy++ {
		sy := b.Min.Y + (gy*h)/fingerprintH
		for gx := 0; gx < fingerprintW; gx++ {
			sx := b.Min.X + (gx*w)/fingerprintW
			r, g, bl, _ := img.At(sx, sy).RGBA()
			// BT.601 luma scaled to 0..255
			luma := (299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000
			out[gy*fingerprintW+gx] = uint8(luma)
		}
	}
	return out
}

func meanAbsDiff(a, b []uint8) int {
	if len(a) == 0 || len(a) != len(b) {
		return 255
	}
	var sum int
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return sum / len(a)
}
