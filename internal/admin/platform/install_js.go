//go:build js

package platform

import "errors"

func IsAdminInstalled() bool { return true }
func InstallAdminApp() (string, error) {
	return "", errors.New("not supported in browser")
}
func UninstallAdminApp() error    { return nil }
func LaunchInstalledAdmin() error { return nil }
