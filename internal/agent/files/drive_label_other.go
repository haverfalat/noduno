//go:build !windows && !linux && !darwin

package files

func VolumeLabel(string) string { return "" }
