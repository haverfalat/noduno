//go:build !windows

package terminal

import (
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func ServeViaHelper(*client.Stream, protocol.TerminalFrame, func(protocol.TerminalFrame) error, HelperHooks) bool {
	return false
}
