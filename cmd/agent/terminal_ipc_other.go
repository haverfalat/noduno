//go:build !windows

package main

import (
	"noduno/internal/client"
	"noduno/internal/protocol"
)

func nativeTerminalViaHelper(_ *client.Stream, _ protocol.TerminalFrame, _ func(protocol.TerminalFrame) error) bool {
	return false
}
