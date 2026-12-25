//go:build linux

package lock

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"

	"noduno/pkg/protocol"
)

func linuxDemoImagePath() string {
	if st, err := os.Stat("/dev/shm"); err == nil && st.IsDir() {
		return "/dev/shm/noduno_demo.jpg"
	}
	return "/tmp/noduno_demo.jpg"
}

var (
	demoLinuxMu          sync.Mutex
	demoLinuxCmds        []*exec.Cmd
	demoLinuxDisabledIDs []string
	demoLinuxPath        string
	xrandrGeomRE         = regexp.MustCompile(`connected(?: primary)? (\d+x\d+\+\d+\+\d+)`)
)

func linuxMonitorGeometries() []string {
	out, err := exec.Command("xrandr", "--query").Output()
	if err != nil {
		return nil
	}
	var geoms []string
	for _, m := range xrandrGeomRE.FindAllStringSubmatch(string(out), -1) {
		if len(m) == 2 && m[1] != "" {
			geoms = append(geoms, m[1])
		}
	}
	return geoms
}

func RunDarwinViewer() {}

func StartViewer(cfg protocol.DemoConfig) error {
	_ = StopViewer()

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

	imgPath := linuxDemoImagePath()
	demoLinuxPath = imgPath
	if _, err := exec.LookPath("feh"); err == nil {
		if cfg.Mode == "fullscreen" {
			geoms := linuxMonitorGeometries()
			if len(geoms) > 1 {
				for _, g := range geoms {
					cmd := exec.Command("feh", "--reload", "0.033", "--auto-zoom", "--scale-down", "-x", "-g", g, imgPath)
					if err := cmd.Start(); err == nil {
						demoLinuxCmds = append(demoLinuxCmds, cmd)
					}
				}
				return nil
			}
		}
		args := []string{"--reload", "0.033", "--auto-zoom", "--scale-down"}
		if cfg.Mode == "fullscreen" {
			args = append(args, "-F")
		} else {
			args = append(args, "-g", "960x540")
		}
		args = append(args, imgPath)
		cmd := exec.Command("feh", args...)
		if err := cmd.Start(); err == nil {
			demoLinuxCmds = append(demoLinuxCmds, cmd)
		}
	}
	return nil
}

func PushFrame(jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	demoLinuxMu.Lock()
	imgPath := demoLinuxPath
	demoLinuxMu.Unlock()
	if imgPath == "" {
		imgPath = linuxDemoImagePath()
	}
	tmp := imgPath + ".tmp"
	if err := os.WriteFile(tmp, jpegBytes, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, imgPath)
}

func StopViewer() error {
	demoLinuxMu.Lock()
	cmds := demoLinuxCmds
	ids := demoLinuxDisabledIDs
	imgPath := demoLinuxPath
	demoLinuxCmds = nil
	demoLinuxDisabledIDs = nil
	demoLinuxPath = ""
	demoLinuxMu.Unlock()

	for _, cmd := range cmds {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}
	for _, id := range ids {
		_ = exec.Command("xinput", "enable", id).Run()
	}
	if imgPath == "" {
		imgPath = linuxDemoImagePath()
	}
	_ = os.Remove(imgPath)
	_ = os.Remove(imgPath + ".tmp")
	return nil
}
