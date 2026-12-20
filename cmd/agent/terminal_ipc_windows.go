//go:build windows

package main

import (
	"fmt"
	"sync"
	"time"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

func nativeTerminalViaHelper(conn *client.Stream, open protocol.TerminalFrame, send func(protocol.TerminalFrame) error) bool {
	if open.Context != "agent" || !isSession0() {
		return false
	}
	termID := "term-" + protocol.NewID()[:10]
	exitCh := make(chan int, 1)
	var stopOnce sync.Once

	registerTermSink(termID, func(resp ipcResponse) {
		switch resp.Kind {
		case "term.output":
			if len(resp.JPEG) > 0 {
				if err := send(protocol.TerminalFrame{Kind: "output", Data: resp.JPEG}); err != nil {
					stopOnce.Do(func() {
						_ = sessionHelperSend(ipcRequest{ID: termID, Op: "term.close"})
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
	defer unregisterTermSink(termID)

	resp, err := sessionHelperCall(ipcRequest{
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
			_ = sessionHelperSend(ipcRequest{ID: termID, Op: "term.close"})
		})
		for {
			var frame protocol.TerminalFrame
			if conn.ReadJSON(&frame) != nil {
				return
			}
			switch frame.Kind {
			case "input":
				if len(frame.Data) > 0 {
					_ = sessionHelperSend(ipcRequest{ID: termID, Op: "term.input", TermData: frame.Data})
				}
			case "resize":
				_ = sessionHelperSend(ipcRequest{ID: termID, Op: "term.resize", ReqW: frame.Columns, ReqH: frame.Rows})
			case "accounts":
				_ = send(protocol.TerminalFrame{Kind: "accounts", Accounts: localAccounts()})
			case "proc.list":
				_ = send(protocol.TerminalFrame{Kind: "proc.list", Processes: listProcesses()})
			case "proc.kill":
				if err := killProcess(frame.PID); err != nil {
					_ = send(protocol.TerminalFrame{Kind: "error", Error: err.Error()})
				} else {
					_ = send(protocol.TerminalFrame{Kind: "proc.list", Processes: listProcesses()})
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
