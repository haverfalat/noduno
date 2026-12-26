//go:build !windows && !linux && !darwin

package files

func driveLabel(string) string { return "" }
