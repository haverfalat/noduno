//go:build !js

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var adminVersion = "2026.12.38"

type adminManifest struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Path    string `json:"path"`
}

func selfUpdateAdmin(serverURL, expectedSHA string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)

	dlURL := strings.TrimRight(serverURL, "/") + fmt.Sprintf("/admin/release/%s/%s?sha256=%s", runtime.GOOS, runtime.GOARCH, expectedSHA)
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(dlURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}

	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".noduno-admin-update-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	gotSHA := hex.EncodeToString(h.Sum(nil))
	if expectedSHA != "" && !strings.EqualFold(gotSHA, expectedSHA) {
		return fmt.Errorf("SHA-256 mismatch: got %s, expected %s", gotSHA, expectedSHA)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tmpPath, 0755); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, exe); err != nil {
			return err
		}
		if runtime.GOOS == "darwin" {
			if idx := strings.Index(exe, ".app/Contents/MacOS/"); idx > 0 {
				appBundle := exe[:idx+4]
				signID := findDarwinSigningIdentity()
				_ = exec.Command("codesign", "--force", "--deep", "--sign", signID, "--identifier", "io.noduno.admin", appBundle).Run()
			}
		}
		return nil
	}
	// Windows cannot overwrite a running .exe in place, but allows renaming it first.
	oldPath := exe + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(exe, oldPath); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, exe); err != nil {
		_ = os.Rename(oldPath, exe)
		return err
	}
	return nil
}

func relaunchAdmin() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		if idx := strings.Index(exe, ".app/Contents/MacOS/"); idx > 0 {
			appBundle := exe[:idx+4]
			return exec.Command("open", "-n", appBundle).Start()
		}
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	return cmd.Start()
}

func findDarwinSigningIdentity() string {
	out, err := exec.Command("security", "find-identity", "-v", "-p", "codesigning").Output()
	if err == nil {
		lines := strings.Split(string(out), "\n")
		var fallback string
		for _, ln := range lines {
			q1 := strings.IndexByte(ln, '"')
			q2 := strings.LastIndexByte(ln, '"')
			if q1 >= 0 && q2 > q1 {
				name := ln[q1+1 : q2]
				if strings.Contains(name, "Noduno") {
					return name
				}
				if fallback == "" {
					fallback = name
				}
			}
		}
		if fallback != "" {
			return fallback
		}
	}
	return "-"
}
