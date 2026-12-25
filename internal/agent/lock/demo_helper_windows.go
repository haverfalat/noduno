//go:build windows

package lock

import (
	"strings"

	"noduno/pkg/protocol"
)

func ApplyHelperDemoStart(cfg protocol.DemoConfig) error {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "fullscreen" {
		mode = "window"
	}
	demoMu.Lock()
	demoActive = true
	demoMode = mode
	demoTitle = strings.TrimSpace(cfg.Title)
	demoMu.Unlock()
	ensureDemoPumpThread()
	return nil
}

func ApplyHelperDemoFrame(jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	demoDecodeOnce.Do(func() {
		go func() {
			for frameBytes := range demoDecodeCh {
				decodeAndPaintDemoFrame(frameBytes)
			}
		}()
	})

	select {
	case <-demoDecodeCh:
	default:
	}
	select {
	case demoDecodeCh <- jpegBytes:
	default:
	}
	return nil
}

func ApplyHelperDemoStop() {
	demoMu.Lock()
	demoActive = false
	demoFrameBGRA = nil
	tid := demoThreadID
	demoMu.Unlock()
	if tid != 0 {
		pPostThreadMessageW.Call(uintptr(tid), wmAppDemoClose, 0, 0)
	}
}
