//go:build !windows && !darwin && !linux

package main

import "fmt"

func openRemotePath(_ string) error {
	return fmt.Errorf("open_remote is not supported on this platform")
}
