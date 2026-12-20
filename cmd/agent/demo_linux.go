//go:build linux

package main

import (
	"os"
	"os/exec"
	"strings"
	"sync"

	"noduno/internal/protocol"
)

const linuxDemoImagePath = "/tmp/noduno_demo.jpg"

var (
	demoLinuxMu          sync.Mutex
	demoLinuxCmd         *exec.Cmd
	demoLinuxDisabledIDs []string
)

func runDarwinDemoViewer() {}

func startDemoViewer(cfg protocol.DemoConfig) error {
	_ = stopDemoViewer()

	demoLinuxMu.Lock()
	defer demoLinuxMu.Unlock()

	if cfg.Mode == "fullscreen" {
		if out, err := exec.Command("xinput", "list", "--id-only").CombinedOutput(); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				id := strings.TrimSpace(line)
				if id != "" && id != "2" && id != "3" {
					if exec.Command("xinput", "disable", id).Run() == nil {
						demoLinuxDisabledIDs = append(demoLinuxDisabledIDs, id)
					}
				}
			}
		}
	}

	if _, err := exec.LookPath("feh"); err == nil {
		args := []string{"--reload", "0.1", "--auto-zoom", "--scale-down"}
		if cfg.Mode == "fullscreen" {
			args = append(args, "-F")
		} else {
			args = append(args, "-g", "960x540")
		}
		args = append(args, linuxDemoImagePath)
		cmd := exec.Command("feh", args...)
		if err := cmd.Start(); err == nil {
			demoLinuxCmd = cmd
		}
	}
	return nil
}

func pushDemoFrame(jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	tmp := linuxDemoImagePath + ".tmp"
	if err := os.WriteFile(tmp, jpegBytes, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, linuxDemoImagePath)
}

func stopDemoViewer() error {
	demoLinuxMu.Lock()
	cmd := demoLinuxCmd
	ids := demoLinuxDisabledIDs
	demoLinuxCmd = nil
	demoLinuxDisabledIDs = nil
	demoLinuxMu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	for _, id := range ids {
		_ = exec.Command("xinput", "enable", id).Run()
	}
	_ = os.Remove(linuxDemoImagePath)
	return nil
}
