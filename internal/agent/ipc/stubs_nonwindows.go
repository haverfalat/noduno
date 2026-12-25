//go:build !windows

package ipc

import (
	"fmt"
	"time"
)

func IsSession0() bool                        { return false }
func DesktopAccessError() error               { return nil }
func RegisterTermSink(string, func(Response)) {}
func UnregisterTermSink(string)               {}
func Send(Request) error                      { return fmt.Errorf("session helper IPC is Windows-only") }
func Call(Request, time.Duration) (Response, error) {
	return Response{}, fmt.Errorf("session helper IPC is Windows-only")
}
