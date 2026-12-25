//go:build windows

package terminal

import (
	"fmt"
	"noduno/internal/agent/ipc"
	"sync"
	"time"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func ServeViaHelper(conn *client.Stream, open protocol.TerminalFrame, send func(protocol.TerminalFrame) error, hooks HelperHooks) bool {
	if open.Context != "agent" || !ipc.IsSession0() {
		return false
	}
	termID := "term-" + protocol.NewID()[:10]
	exitCh := make(chan int, 1)
	var stopOnce sync.Once

	ipc.RegisterTermSink(termID, func(resp ipc.Response) {
		switch resp.Kind {
		case "term.output":
			if len(resp.JPEG) > 0 {
				if err := send(protocol.TerminalFrame{Kind: "output", Data: resp.JPEG}); err != nil {
					stopOnce.Do(func() {
						_ = ipc.Send(ipc.Request{ID: termID, Op: "term.close"})
					})
				}
			}
		case "term.exit":
			if resp.Error != "" {
				_ = send(protocol.TerminalFrame{Kind: "error", Error: resp.Error})
			}
			select {
			case exitCh <- resp.ExitCode:
			default:
			}
		}
	})
	defer ipc.UnregisterTermSink(termID)

	resp, err := ipc.Call(ipc.Request{
		ID:   termID,
		Op:   "term.open",
		ReqW: open.Columns,
		ReqH: open.Rows,
	}, 6*time.Second)
	if err != nil {
		_ = send(protocol.TerminalFrame{Kind: "error", Error: fmt.Sprintf("Agent/User 2-stage IPC terminal unavailable (%v). Switch to System context or ensure a user is logged in.", err)})
		return true
	}

	sid := uint32(resp.ExitCode)
	acct := resp.Output
	if acct == "" {
		acct = "Interactive User"
	}
	_ = send(protocol.TerminalFrame{
		Kind: "context",
		WindowsContext: &protocol.WindowsTerminalContext{
			Account:   acct + " (2-Stage IPC)",
			SessionID: &sid,
		},
	})

	go func() {
		defer stopOnce.Do(func() {
			_ = ipc.Send(ipc.Request{ID: termID, Op: "term.close"})
		})
		for {
			var frame protocol.TerminalFrame
			if conn.ReadJSON(&frame) != nil {
				return
			}
			switch frame.Kind {
			case "input":
				if len(frame.Data) > 0 {
					_ = ipc.Send(ipc.Request{ID: termID, Op: "term.input", TermData: frame.Data})
				}
			case "resize":
				_ = ipc.Send(ipc.Request{ID: termID, Op: "term.resize", ReqW: frame.Columns, ReqH: frame.Rows})
			case "accounts":
				_ = send(protocol.TerminalFrame{Kind: "accounts", Accounts: hooks.LocalAccounts()})
			case "proc.list":
				_ = send(protocol.TerminalFrame{Kind: "proc.list", Processes: hooks.ListProcesses()})
			case "proc.kill":
				if err := hooks.KillProcess(frame.PID); err != nil {
					_ = send(protocol.TerminalFrame{Kind: "error", Error: err.Error()})
				} else {
					_ = send(protocol.TerminalFrame{Kind: "proc.list", Processes: hooks.ListProcesses()})
				}
			case "close":
				return
			}
		}
	}()

	code := <-exitCh
	_ = send(protocol.TerminalFrame{Kind: "exit", Exit: code})
	return true
}
