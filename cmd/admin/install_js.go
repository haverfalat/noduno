//go:build js

package main

import "errors"

func isAdminInstalled() bool { return true }
func installAdminApp() (string, error) {
	return "", errors.New("not supported in browser")
}
func uninstallAdminApp() error    { return nil }
func launchInstalledAdmin() error { return nil }
