//go:build !darwin && !windows

package main

import (
	"fmt"
	"os/exec"
	"runtime"
)

func hasLocalScreenCapturePermission() bool     { return true }
func requestLocalScreenCapturePermission() bool { return true }
func openLocalScreenRecordingSettings()         {}
func resetLocalScreenRecordingPermission()      {}

func listLocalCastSources() []castSource {
	return []castSource{{ID: "display:0", Label: "Primary Display"}}
}

func captureLocalSourceJPEG(_ string, quality int, _ int) ([]byte, error) {
	if runtime.GOOS == "js" {
		return nil, fmt.Errorf("screen broadcasting from the browser requires the native Desktop Admin app")
	}
	if _, err := exec.LookPath("import"); err == nil {
		return exec.Command("import", "-window", "root", "-quality", fmt.Sprintf("%d", quality), "jpg:-").Output()
	}
	return nil, fmt.Errorf("install ImageMagick ('import') on Linux to broadcast screen")
}
