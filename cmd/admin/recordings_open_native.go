//go:build !js

package main

import (
	"os/exec"
	"runtime"
)

func openRecordingsFolder(dir string) {
	if dir == "" {
		var err error
		dir, err = recordingsRoot()
		if err != nil {
			return
		}
	}
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", dir).Start()
	case "windows":
		_ = exec.Command("explorer.exe", dir).Start()
	default:
		_ = exec.Command("xdg-open", dir).Start()
	}
}
