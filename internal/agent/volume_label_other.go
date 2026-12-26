//go:build !windows && !linux && !darwin

package agent

func volumeLabel(string) string { return "" }
