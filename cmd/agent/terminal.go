package main

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	pty "github.com/aymanbagabas/go-pty"
	"github.com/shirou/gopsutil/v4/process"
	"noduno/internal/client"
	"noduno/internal/protocol"
)

func sessionLoop(c client.Client) {
	setLockAPIServer(c.Server)
	for {
		var ticket protocol.SessionTicket
		err := c.Do("GET", "/sessions/next", nil, &ticket)
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		if ticket.ID != "" {
			go func() {
				eligible := client.DirectEligible(ticket.Kind)
				stream, err := c.StreamWithDirect("/agent/sessions/"+ticket.ID, eligible)
				if err != nil {
					log.Print(err)
					return
				}
				defer stream.Close()
				if eligible {
					stream.ServeDirectUpgrade()
				}
				switch ticket.Kind {
				case "files":
					nativeFiles(stream)
				case "terminal":
					nativeTerminal(stream)
				case "screen":
					nativeScreen(stream)
				case "camera":
					nativeCamera(stream)
				case "audio":
					nativeAudioStream(stream)
				case "sysmgmt":
					nativeSysMgmt(stream)
				case protocol.PortForwardSession:
					nativePortForward(stream)
				case protocol.VPNRoutesSession:
					nativeVPNRoutes(stream)
				}
			}()
		}
	}
}

func nativeTerminal(conn *client.Stream) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var writeMu sync.Mutex
	send := func(f protocol.TerminalFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(f)
	}

	var open protocol.TerminalFrame
	for {
		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		if conn.ReadJSON(&open) != nil {
			return
		}
		switch open.Kind {
		case "accounts":
			_ = send(protocol.TerminalFrame{Kind: "accounts", Accounts: localAccounts()})
			continue
		case "proc.list":
			_ = send(protocol.TerminalFrame{Kind: "proc.list", Processes: listProcesses()})
			continue
		case "proc.kill":
			if err := killProcess(open.PID); err != nil {
				_ = send(protocol.TerminalFrame{Kind: "error", Error: err.Error()})
			} else {
				_ = send(protocol.TerminalFrame{Kind: "proc.list", Processes: listProcesses()})
			}
			continue
		case "open":
		default:
			return
		}
		break
	}
	conn.SetReadDeadline(time.Time{})

	if nativeTerminalViaHelper(conn, open, send) {
		return
	}

	if err := terminalSupport(); err != nil {
		_ = send(protocol.TerminalFrame{Kind: "error", Error: err.Error()})
		return
	}
	terminal, err := pty.New()
	if err != nil {
		_ = send(protocol.TerminalFrame{Kind: "error", Error: err.Error()})
		return
	}
	var lifecycle sync.Mutex
	closed := false
	closeTerminal := sync.OnceFunc(func() {
		lifecycle.Lock()
		closed = true
		lifecycle.Unlock()
		_ = terminal.Close()
	})
	defer closeTerminal()

	command, err := buildShellCommand(ctx, terminal, open.User, open.Elevated)
	if err != nil {
		_ = send(protocol.TerminalFrame{Kind: "error", Error: err.Error()})
		return
	}
	terminal.Resize(max(20, min(open.Columns, 500)), max(5, min(open.Rows, 200)))
	if err := command.Start(); err != nil {
		_ = send(protocol.TerminalFrame{Kind: "error", Error: err.Error()})
		return
	}
	// On Unix (especially Linux), close the parent's copy of the slave PTY fd so
	// master.Read returns EIO once the child exits instead of blocking forever.
	if u, ok := terminal.(pty.UnixPty); ok {
		_ = u.Slave().Close()
	}
	if identity := terminalContext(); identity != nil {
		if err := send(protocol.TerminalFrame{Kind: "context", WindowsContext: identity}); err != nil {
			cancel()
			closeTerminal()
			_ = command.Wait()
			return
		}
	}
	// ConPTY may keep the output pipe open until ClosePseudoConsole.
	// Wait concurrently while the reader drains the final output.
	waited := make(chan error, 1)
	go func() {
		err := command.Wait()
		if runtime.GOOS == "windows" {
			closeTerminal()
		}
		waited <- err
	}()
	go func() {
		defer closeTerminal()
		defer cancel()
		for {
			var frame protocol.TerminalFrame
			if conn.ReadJSON(&frame) != nil {
				return
			}
			switch frame.Kind {
			case "input":
				if _, err := terminal.Write(frame.Data); err != nil {
					return
				}
			case "resize":
				lifecycle.Lock()
				if !closed {
					_ = terminal.Resize(max(20, min(frame.Columns, 500)), max(5, min(frame.Rows, 200)))
				}
				lifecycle.Unlock()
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

	buf := make([]byte, 32<<10)
	for {
		n, err := terminal.Read(buf)
		if n > 0 {
			if send(protocol.TerminalFrame{Kind: "output", Data: buf[:n]}) != nil {
				cancel()
				if runtime.GOOS == "windows" {
					_, _ = io.Copy(io.Discard, terminal)
				}
				break
			}
		}
		if err != nil {
			if err != io.EOF {
				log.Printf("terminal output ended: %v", err)
			}
			break
		}
	}
	err = <-waited
	exit := 0
	if command.ProcessState != nil {
		exit = command.ProcessState.ExitCode()
	} else if err != nil {
		exit = -1
	}
	_ = send(protocol.TerminalFrame{Kind: "exit", Exit: exit})
}

func localAccounts() []string {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	if cur, err := user.Current(); err == nil {
		add(cur.Username)
	}
	if runtime.GOOS == "darwin" {
		if b, err := exec.Command("dscl", ".", "-list", "/Users").Output(); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				u := strings.TrimSpace(line)
				if u != "" && !strings.HasPrefix(u, "_") && u != "daemon" && u != "nobody" {
					add(u)
				}
			}
		}
	} else if runtime.GOOS == "linux" {
		if b, err := os.ReadFile("/etc/passwd"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				parts := strings.Split(line, ":")
				if len(parts) >= 7 && !strings.Contains(parts[6], "nologin") && !strings.Contains(parts[6], "false") {
					add(parts[0])
				}
			}
		}
	}
	if runtime.GOOS != "windows" {
		add("root")
	}
	return out
}

func listProcesses() []protocol.Process {
	procs, err := process.Processes()
	if err != nil {
		return nil
	}
	out := make([]protocol.Process, 0, len(procs))
	for _, p := range procs {
		name, _ := p.Name()
		cpuPct, _ := p.CPUPercent()
		memPct, _ := p.MemoryPercent()
		usr, _ := p.Username()
		cmdline, _ := p.Cmdline()
		out = append(out, protocol.Process{
			PID:     p.Pid,
			Name:    name,
			CPU:     cpuPct,
			Mem:     memPct,
			User:    usr,
			Command: cmdline,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CPU > out[j].CPU })
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

func killProcess(pid int32) error {
	p, err := process.NewProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
