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
	openLocalPath(dir)
}

func openLocalPath(path string) {
	if path == "" {
		return
	}
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", path).Start()
	case "windows":
		_ = exec.Command("cmd", "/c", "start", "", path).Start()
	default:
		_ = exec.Command("xdg-open", path).Start()
	}
}
