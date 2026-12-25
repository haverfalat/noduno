//go:build !js || !wasm

package platform

func BrowserServer() string { return "" }
