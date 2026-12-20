//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func adminInstallTarget() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	return filepath.Join(base, "Noduno Admin", "noduno-admin.exe")
}

func isAdminInstalled() bool {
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

// writeAdminICO writes a valid Windows ICO file wrapping the embedded PNG icon (supported on Vista+).
func writeAdminICO(icoPath string) error {
	if len(iconPNG) == 0 {
		return fmt.Errorf("embedded icon empty")
	}
	var hdr [22]byte
	binary.LittleEndian.PutUint16(hdr[0:2], 0) // reserved
	binary.LittleEndian.PutUint16(hdr[2:4], 1) // type = 1 (ICO)
	binary.LittleEndian.PutUint16(hdr[4:6], 1) // image count = 1
	hdr[6] = 0                                 // width 256 (0 means 256)
	hdr[7] = 0                                 // height 256
	hdr[8] = 0                                 // palette
	hdr[9] = 0                                 // reserved
	binary.LittleEndian.PutUint16(hdr[10:12], 1)
	binary.LittleEndian.PutUint16(hdr[12:14], 32)
	binary.LittleEndian.PutUint32(hdr[14:18], uint32(len(iconPNG)))
	binary.LittleEndian.PutUint32(hdr[18:22], 22) // offset after 22-byte header
	f, err := os.OpenFile(icoPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(hdr[:]); err != nil {
		return err
	}
	_, err = f.Write(iconPNG)
	return err
}

func installAdminApp() (string, error) {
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
	esc := func(s string) string { return strings.ReplaceAll(s, "'", "''") }

	ps := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$ws = New-Object -ComObject WScript.Shell
foreach ($lnkPath in @('%s', '%s')) {
  $dir = Split-Path -Parent $lnkPath
  if ($dir -and !(Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  $sc = $ws.CreateShortcut($lnkPath)
  $sc.TargetPath = '%s'
  $sc.WorkingDirectory = '%s'
  $sc.IconLocation = '%s'
  $sc.Description = 'Noduno Institutional Admin Console'
  $sc.Save()
}
$regPath = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\NodunoAdmin'
New-Item -Path $regPath -Force | Out-Null
Set-ItemProperty -Path $regPath -Name 'DisplayName' -Value 'Noduno Admin'
Set-ItemProperty -Path $regPath -Name 'DisplayVersion' -Value '%s'
Set-ItemProperty -Path $regPath -Name 'Publisher' -Value 'Noduno'
Set-ItemProperty -Path $regPath -Name 'InstallLocation' -Value '%s'
Set-ItemProperty -Path $regPath -Name 'DisplayIcon' -Value '%s'
Set-ItemProperty -Path $regPath -Name 'UninstallString' -Value ('"' + '%s' + '" -uninstall')
Set-ItemProperty -Path $regPath -Name 'NoModify' -Value 1 -Type DWord
Set-ItemProperty -Path $regPath -Name 'NoRepair' -Value 1 -Type DWord
`, esc(startMenu), esc(desktop), esc(dst), esc(filepath.Dir(dst)), esc(iconLoc), esc(adminVersion), esc(filepath.Dir(dst)), esc(icoPath), esc(dst))

	if out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps).CombinedOutput(); err != nil {
		return dst, fmt.Errorf("shortcut registration failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return dst, nil
}

func uninstallAdminApp() error {
	startMenu := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Noduno Admin.lnk")
	desktop := filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "Noduno Admin.lnk")
	_ = os.Remove(startMenu)
	_ = os.Remove(desktop)
	_ = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command",
		`Remove-Item -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\NodunoAdmin' -Force -ErrorAction SilentlyContinue`).Run()
	dst := adminInstallTarget()
	_ = os.Remove(filepath.Join(filepath.Dir(dst), "noduno-admin.ico"))
	_ = os.Remove(dst)
	_ = os.Remove(dst + ".old")
	_ = os.Remove(filepath.Dir(dst))
	return nil
}

func launchInstalledAdmin() error {
	return exec.Command(adminInstallTarget()).Start()
}
