//go:build darwin && !js

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func adminAppBundleDir() string {
	sysApp := "/Applications/Noduno Admin.app"
	if f, err := os.OpenFile(filepath.Join("/Applications", ".noduno-write-test"), os.O_CREATE|os.O_WRONLY, 0644); err == nil {
		f.Close()
		_ = os.Remove(filepath.Join("/Applications", ".noduno-write-test"))
		return sysApp
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Applications", "Noduno Admin.app")
}

func adminInstallTarget() string {
	return filepath.Join(adminAppBundleDir(), "Contents", "MacOS", "noduno-admin")
}

func isAdminInstalled() bool {
	exe, err := os.Executable()
	if err != nil {
		return true
	}
	exe, _ = filepath.EvalSymlinks(exe)
	return strings.Contains(exe, "Noduno Admin.app/Contents/MacOS/")
}

func installAdminApp() (string, error) {
	src, err := os.Executable()
	if err != nil {
		return "", err
	}
	bundle := adminAppBundleDir()
	dst := filepath.Join(bundle, "Contents", "MacOS", "noduno-admin")
	resDir := filepath.Join(bundle, "Contents", "Resources")
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return "", err
	}
	_ = os.MkdirAll(resDir, 0755)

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

	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>noduno-admin</string>
  <key>CFBundleIdentifier</key><string>io.noduno.admin</string>
  <key>CFBundleName</key><string>Noduno Admin</string>
  <key>CFBundleDisplayName</key><string>Noduno Admin</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>%s</string>
  <key>CFBundleVersion</key><string>%s</string>
  <key>CFBundleIconFile</key><string>icon.png</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
`, adminVersion, adminVersion)
	if err := os.WriteFile(filepath.Join(bundle, "Contents", "Info.plist"), []byte(plist), 0644); err != nil {
		return dst, err
	}
	if len(iconPNG) > 0 {
		_ = os.WriteFile(filepath.Join(resDir, "icon.png"), iconPNG, 0644)
	}
	_ = exec.Command("/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister", "-f", bundle).Run()
	return bundle, nil
}

func uninstallAdminApp() error {
	home, _ := os.UserHomeDir()
	_ = os.RemoveAll("/Applications/Noduno Admin.app")
	_ = os.RemoveAll(filepath.Join(home, "Applications", "Noduno Admin.app"))
	return nil
}

func launchInstalledAdmin() error {
	return exec.Command("open", "-n", adminAppBundleDir()).Start()
}
