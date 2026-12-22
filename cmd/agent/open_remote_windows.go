//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
)

func openRemotePath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("empty path")
	}
	if err := exec.Command("explorer.exe", path).Start(); err == nil {
		return nil
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", path).Start()
}
