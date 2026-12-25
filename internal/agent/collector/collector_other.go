//go:build !windows && !darwin && !linux

package collector

func GetActiveWindowTitle() (string, string) { return "", "" }
func SnapshotOpenWindows() map[string]string { return nil }
