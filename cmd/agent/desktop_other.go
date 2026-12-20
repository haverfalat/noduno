//go:build !windows

package main

func desktopAccessError() error { return nil }

func runDesktop() {}
