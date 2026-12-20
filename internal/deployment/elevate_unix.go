//go:build !windows

package deployment

import (
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

func Elevate() (bool, error) {
	if os.Geteuid() == 0 {
		return false, nil
	}
	path, err := os.Executable()
	if err != nil {
		return true, err
	}
	if runtime.GOOS == "darwin" {
		// Copy to /tmp before osascript elevation because macOS TCC blocks
		// osascript-spawned root processes from reading ~/Downloads or ~/Desktop.
		if src, err := os.Open(path); err == nil {
			if tmp, err := os.CreateTemp("", "noduno-install-*"); err == nil {
				_, cpyErr := io.Copy(tmp, src)
				_ = tmp.Chmod(0755)
				_ = tmp.Close()
				_ = src.Close()
				if cpyErr == nil {
					path = tmp.Name()
					defer os.Remove(path)
				} else {
					_ = os.Remove(tmp.Name())
				}
			} else {
				_ = src.Close()
			}
		}
		quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
		command := quote(path) + " -install"
		cmd := exec.Command("osascript", "-e", "do shell script "+strconv.Quote(command)+" with administrator privileges")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return true, cmd.Run()
	}
	cmd := exec.Command("sudo", path, "-install")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return true, cmd.Run()
}

func restrict(root string) error { return os.Chmod(root, 0700) }
