//go:build !js || !wasm

package platform

import (
	"net/url"

	"fyne.io/fyne/v2"
)

func OpenWebsite(address *url.URL) error { return fyne.CurrentApp().OpenURL(address) }
