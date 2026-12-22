//go:build darwin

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
	return exec.Command("open", path).Start()
}
