//go:build linux

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func adminInstallTarget() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", "noduno-admin")
}

func isAdminInstalled() bool {
	exe, err := os.Executable()
	if err != nil {
		return true
	}
	exe, _ = filepath.EvalSymlinks(exe)
	clean := filepath.Clean(exe)
	return clean == filepath.Clean(adminInstallTarget()) ||
		strings.HasPrefix(clean, "/usr/bin/") ||
		strings.HasPrefix(clean, "/usr/local/bin/")
}

func installAdminApp() (string, error) {
	src, err := os.Executable()
	if err != nil {
		return "", err
	}
	dst := adminInstallTarget()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return "", err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}

	home, _ := os.UserHomeDir()
	iconPath := filepath.Join(home, ".local", "share", "icons", "hicolor", "256x256", "apps", "noduno-admin.png")
	if len(iconPNG) > 0 {
		_ = os.MkdirAll(filepath.Dir(iconPath), 0755)
		_ = os.WriteFile(iconPath, iconPNG, 0644)
	}

	desktopPath := filepath.Join(home, ".local", "share", "applications", "noduno-admin.desktop")
	_ = os.MkdirAll(filepath.Dir(desktopPath), 0755)
	desktopEntry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Noduno Admin
Comment=Institutional Device Management Console
Exec=%s
Icon=noduno-admin
Terminal=false
Categories=Network;System;RemoteAccess;
StartupWMClass=io.noduno.admin
`, dst)
	if err := os.WriteFile(desktopPath, []byte(desktopEntry), 0644); err != nil {
		return dst, err
	}
	_ = exec.Command("update-desktop-database", filepath.Dir(desktopPath)).Run()
	return dst, nil
}

func uninstallAdminApp() error {
	home, _ := os.UserHomeDir()
	_ = os.Remove(filepath.Join(home, ".local", "share", "applications", "noduno-admin.desktop"))
	_ = os.Remove(filepath.Join(home, ".local", "share", "icons", "hicolor", "256x256", "apps", "noduno-admin.png"))
	_ = os.Remove(adminInstallTarget())
	return nil
}

func launchInstalledAdmin() error {
	return exec.Command(adminInstallTarget()).Start()
}
