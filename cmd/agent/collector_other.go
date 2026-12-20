//go:build !windows && !darwin && !linux

package main

func getActiveWindowTitle() (string, string) { return "", "" }
func snapshotOpenWindows() map[string]string { return nil }
