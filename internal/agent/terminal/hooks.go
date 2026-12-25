package terminal

import "noduno/pkg/protocol"

type HelperHooks struct {
	LocalAccounts func() []string
	ListProcesses func() []protocol.Process
	KillProcess   func(int32) error
}
