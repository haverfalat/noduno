//go:build !js || !wasm

package main

import (
	"net/url"

	"fyne.io/fyne/v2"
)

func openWebsite(address *url.URL) error { return fyne.CurrentApp().OpenURL(address) }
