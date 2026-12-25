//go:build windows

package lock

import (
	"fmt"
	"time"

	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

func RunDarwinViewer() {}

func StartViewer(cfg protocol.DemoConfig) error {
	SetWindowsPolicies(cfg.Mode == "fullscreen", GetState().InternetDisabled)
	resp, err := ipc.Call(ipc.Request{
		Op:   "demo.start",
		Demo: &cfg,
	}, 10*time.Second)
	if err != nil {
		return err
	}
	if !resp.OK && resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

func PushFrame(jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	resp, err := ipc.Call(ipc.Request{
		Op:        "demo.frame",
		DemoFrame: jpegBytes,
	}, 5*time.Second)
	if err != nil {
		return err
	}
	if !resp.OK && resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

func StopViewer() error {
	st := GetState()
	SetWindowsPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)
	_, err := ipc.Call(ipc.Request{Op: "demo.stop"}, 5*time.Second)
	return err
}
