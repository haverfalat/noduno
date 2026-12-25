//go:build !windows

package collector

func ReadLocalForegroundWindow() (string, string) { return "", "" }
func ReadLocalOpenWindows() string                { return "" }
