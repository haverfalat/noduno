//go:build !windows && !linux && !darwin

package collector

func detectPlatformVM(func(sig, vendor string, strong bool)) {}
