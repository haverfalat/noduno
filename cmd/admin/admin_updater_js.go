//go:build js

package main

import "errors"

var adminVersion = "2026.12.38"

type adminManifest struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Path    string `json:"path"`
}

func selfUpdateAdmin(_, _ string) error {
	return errors.New("browser console updates automatically on page reload")
}

func relaunchAdmin() error {
	return nil
}
