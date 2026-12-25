//go:build windows

package helper

import (
	"context"
	"os"
	"sync"

	pty "github.com/aymanbagabas/go-pty"

	"noduno/internal/agent/ipc"
	"noduno/internal/agent/terminal"
)

type helperTerm struct {
	pty    pty.Pty
	cancel context.CancelFunc
	once   sync.Once
}

type helperTerminals struct {
	mu    sync.Mutex
	terms map[string]*helperTerm
}

func (t *helperTerminals) close() {
	t.mu.Lock()
	for _, ht := range t.terms {
		ht.once.Do(func() {
			ht.cancel()
			_ = ht.pty.Close()
		})
	}
	t.terms = nil
	t.mu.Unlock()
}

func (t *helperTerminals) open(req ipc.Request, resp *ipc.Response, uname string, sendAsync func(ipc.Response)) {
	if err := terminal.Support(); err != nil {
		resp.Error = err.Error()
		return
	}
	tPty, err := pty.New()
	if err != nil {
		resp.Error = err.Error()
		return
	}
	shell, err := terminal.PowerShellPath()
	if err != nil {
		_ = tPty.Close()
		resp.Error = err.Error()
		return
	}
	tCtx, tCancel := context.WithCancel(context.Background())
	tCmd := tPty.CommandContext(tCtx, shell, "-NoLogo", "-NoProfile")
	tCmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
		tCmd.Dir = home
	}
	cols, rows := req.ReqW, req.ReqH
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 30
	}
	_ = tPty.Resize(max(20, min(cols, 500)), max(5, min(rows, 200)))
	if err := tCmd.Start(); err != nil {
		tCancel()
		_ = tPty.Close()
		resp.Error = err.Error()
		return
	}
	ht := &helperTerm{pty: tPty, cancel: tCancel}
	t.mu.Lock()
	t.terms[req.ID] = ht
	t.mu.Unlock()

	resp.OK = true
	resp.Output = uname
	resp.ExitCode = int(ipc.CurrentSessionID())

	go func(id string, h *helperTerm) {
		defer func() {
			h.once.Do(func() {
				h.cancel()
				_ = h.pty.Close()
			})
			t.mu.Lock()
			delete(t.terms, id)
			t.mu.Unlock()
		}()
		go func() {
			_ = tCmd.Wait()
			h.once.Do(func() {
				_ = h.pty.Close()
			})
		}()
		buf := make([]byte, 32<<10)
		for {
			n, rErr := h.pty.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				sendAsync(ipc.Response{ID: id, Kind: "term.output", JPEG: chunk})
			}
			if rErr != nil {
				sendAsync(ipc.Response{ID: id, Kind: "term.exit"})
				return
			}
		}
	}(req.ID, ht)
}

func (t *helperTerminals) update(req ipc.Request) {
	switch req.Op {
	case "term.input":
		t.mu.Lock()
		ht := t.terms[req.ID]
		t.mu.Unlock()
		if ht != nil && len(req.TermData) > 0 {
			_, _ = ht.pty.Write(req.TermData)
		}
	case "term.resize":
		t.mu.Lock()
		ht := t.terms[req.ID]
		t.mu.Unlock()
		if ht != nil {
			_ = ht.pty.Resize(max(20, min(req.ReqW, 500)), max(5, min(req.ReqH, 200)))
		}
	case "term.close":
		t.mu.Lock()
		ht := t.terms[req.ID]
		delete(t.terms, req.ID)
		t.mu.Unlock()
		if ht != nil {
			ht.once.Do(func() {
				ht.cancel()
				_ = ht.pty.Close()
			})
		}
	}
}
