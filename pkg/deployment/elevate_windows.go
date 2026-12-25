//go:build windows

package deployment

import (
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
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
	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return true, err
	}
	exePtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return true, err
	}
	argPtr, err := windows.UTF16PtrFromString(arg)
	if err != nil {
		return true, err
	}
	dirPtr, err := windows.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return true, err
	}
	return true, windows.ShellExecute(0, verbPtr, exePtr, argPtr, dirPtr, windows.SW_HIDE)
}

func restrict(root string) error {
	return exec.Command("icacls", root, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F").Run()
}
