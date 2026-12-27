//go:build !windows && !darwin && !linux

package activity

func currentWifiSSID() string { return "" }
