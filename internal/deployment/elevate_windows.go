package deployment

import (
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"strings"
)

func Elevate() (bool, error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}
	path, err := os.Executable()
	if err != nil {
		return true, err
	}
	arg := "-install"
	for _, a := range os.Args[1:] {
		if a == "-uninstall" {
			arg = "-uninstall"
			break
		}
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-WindowStyle", "Hidden", "-Command", "$p = Start-Process -FilePath '"+strings.ReplaceAll(path, "'", "''")+"' -ArgumentList '"+arg+"' -Verb RunAs -Wait -PassThru; exit $p.ExitCode")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return true, cmd.Run()
}

func restrict(root string) error {
	return exec.Command("icacls", root, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F").Run()
}
