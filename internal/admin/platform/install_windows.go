//go:build windows

package platform

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows/registry"

	"noduno/internal/admin/ui"
)

const adminUninstallRegKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\NodunoAdmin`

func adminInstallTarget() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	return filepath.Join(base, "Noduno Admin", "noduno-admin.exe")
}

func IsAdminInstalled() bool {
	exe, err := os.Executable()
	if err != nil {
		return true
	}
	exe, _ = filepath.EvalSymlinks(exe)
	return strings.EqualFold(filepath.Clean(exe), filepath.Clean(adminInstallTarget()))
}

func copyExecutableFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		old := dst + ".old"
		_ = os.Remove(old)
		_ = os.Rename(dst, old)
	}
	return os.Rename(tmp, dst)
}

func writeAdminICO(icoPath string) error {
	if len(ui.IconPNG) == 0 {
		return fmt.Errorf("embedded icon empty")
	}
	var hdr [22]byte
	binary.LittleEndian.PutUint16(hdr[2:4], 1)
	binary.LittleEndian.PutUint16(hdr[4:6], 1)
	binary.LittleEndian.PutUint16(hdr[10:12], 1)
	binary.LittleEndian.PutUint16(hdr[12:14], 32)
	binary.LittleEndian.PutUint32(hdr[14:18], uint32(len(ui.IconPNG)))
	binary.LittleEndian.PutUint32(hdr[18:22], 22)
	f, err := os.OpenFile(icoPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(hdr[:]); err != nil {
		return err
	}
	_, err = f.Write(ui.IconPNG)
	return err
}

func createWindowsShortcut(lnkPath, target, workDir, iconLoc, desc string) error {
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0755); err != nil {
		return err
	}
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err == nil {
		defer ole.CoUninitialize()
	}
	unknown, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return err
	}
	defer unknown.Release()
	ws, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer ws.Release()

	scVar, err := oleutil.CallMethod(ws, "CreateShortcut", lnkPath)
	if err != nil {
		return err
	}
	sc := scVar.ToIDispatch()
	defer sc.Release()

	_, _ = oleutil.PutProperty(sc, "TargetPath", target)
	_, _ = oleutil.PutProperty(sc, "WorkingDirectory", workDir)
	_, _ = oleutil.PutProperty(sc, "IconLocation", iconLoc)
	_, _ = oleutil.PutProperty(sc, "Description", desc)
	_, err = oleutil.CallMethod(sc, "Save")
	return err
}

func InstallAdminApp() (string, error) {
	src, err := os.Executable()
	if err != nil {
		return "", err
	}
	dst := adminInstallTarget()
	if err := copyExecutableFile(src, dst); err != nil {
		return "", err
	}

	icoPath := filepath.Join(filepath.Dir(dst), "noduno-admin.ico")
	iconLoc := dst + ",0"
	if writeAdminICO(icoPath) == nil {
		iconLoc = icoPath + ",0"
	}

	startMenu := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Noduno Admin.lnk")
	desktop := filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "Noduno Admin.lnk")
	for _, lnk := range []string{startMenu, desktop} {
		if err := createWindowsShortcut(lnk, dst, filepath.Dir(dst), iconLoc, "Noduno Admin Console"); err != nil {
			return dst, fmt.Errorf("shortcut registration failed: %w", err)
		}
	}

	k, _, err := registry.CreateKey(registry.CURRENT_USER, adminUninstallRegKey, registry.SET_VALUE)
	if err != nil {
		return dst, err
	}
	defer k.Close()
	_ = k.SetStringValue("DisplayName", "Noduno Admin")
	_ = k.SetStringValue("DisplayVersion", CurrentAdminVersion())
	_ = k.SetStringValue("Publisher", "Noduno")
	_ = k.SetStringValue("InstallLocation", filepath.Dir(dst))
	_ = k.SetStringValue("DisplayIcon", icoPath)
	_ = k.SetStringValue("UninstallString", `"`+dst+`" -uninstall`)
	_ = k.SetDWordValue("NoModify", 1)
	_ = k.SetDWordValue("NoRepair", 1)
	return dst, nil
}

func UninstallAdminApp() error {
	startMenu := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Noduno Admin.lnk")
	desktop := filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "Noduno Admin.lnk")
	_ = os.Remove(startMenu)
	_ = os.Remove(desktop)
	_ = registry.DeleteKey(registry.CURRENT_USER, adminUninstallRegKey)
	dst := adminInstallTarget()
	_ = os.Remove(filepath.Join(filepath.Dir(dst), "noduno-admin.ico"))
	_ = os.Remove(dst)
	_ = os.Remove(dst + ".old")
	_ = os.Remove(filepath.Dir(dst))
	return nil
}

func LaunchInstalledAdmin() error {
	return exec.Command(adminInstallTarget()).Start()
}
