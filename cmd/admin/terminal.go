package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	terminal "github.com/fyne-io/terminal"
	"noduno/internal/client"
	"noduno/internal/protocol"
)

func windowsTerminalLabel(c *protocol.WindowsTerminalContext) string {
	if c == nil {
		return "Windows terminal, Execution identity unconfirmed"
	}
	account := c.Account
	if account == "" {
		account = "Account unknown"
	}
	if c.SessionID == nil {
		return "Windows session unknown, " + account
	}
	if *c.SessionID == 0 {
		return "Service session 0, " + account
	}
	return fmt.Sprintf("Interactive session %d, %s", *c.SessionID, account)
}

type terminalInput struct {
	stream *client.Stream
	mu     *sync.Mutex
}

func (t terminalInput) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.stream.WriteJSON(protocol.TerminalFrame{Kind: "input", Data: data}); err != nil {
		return 0, err
	}
	return len(data), nil
}
func (t terminalInput) Close() error { return t.stream.Close() }

func (b *dashboard) openTerminal(w *computerWindow) {
	b.selectDevice(w.device.ID)
	w.terminals.start()
}

func (b *dashboard) terminalView(d protocol.Device) sessionView {
	scope := newScope()
	status := widget.NewLabel("Connecting, Agent account " + d.Username)

	selectedUser := d.Username
	selectedContext := "agent"
	elevated := false

	ctxOpts := []string{"Agent (" + d.Username + ")", "System / Root"}
	if d.OS == "windows" {
		selectedContext = "system"
		ctxOpts = []string{"System (Service / SYSTEM)", "Agent (User via 2-Stage IPC)"}
	}
	var acctSelect *widget.Select
	var elevCheck *widget.Check

	ctxSelect := widget.NewSelect(ctxOpts, func(val string) {
		if strings.HasPrefix(val, "System") {
			selectedContext = "system"
			if d.OS != "windows" {
				selectedUser = "root"
				elevated = true
				if acctSelect != nil {
					acctSelect.SetSelected("root")
				}
				if elevCheck != nil {
					elevCheck.SetChecked(true)
				}
			}
		} else {
			selectedContext = "agent"
			if d.OS != "windows" {
				selectedUser = d.Username
				elevated = false
				if acctSelect != nil {
					acctSelect.SetSelected(d.Username)
				}
				if elevCheck != nil {
					elevCheck.SetChecked(false)
				}
			}
		}
	})
	ctxSelect.SetSelectedIndex(0)

	acctOpts := []string{d.Username}
	if d.OS != "windows" && d.Username != "root" {
		acctOpts = append(acctOpts, "root")
	}
	acctSelect = widget.NewSelect(acctOpts, func(val string) {
		selectedUser = val
	})
	acctSelect.SetSelected(d.Username)

	elevCheck = widget.NewCheck("Elevated", func(v bool) { elevated = v })

	if d.OS == "windows" {
		acctSelect.Hide()
		elevCheck.Hide()
	}
	var mu sync.Mutex
	var activeStream *client.Stream
	var procWin fyne.Window
	var procList *recordList
	var procData []protocol.Process

	sendFrame := func(f protocol.TerminalFrame) {
		mu.Lock()
		st := activeStream
		mu.Unlock()
		if st != nil {
			_ = st.WriteJSON(f)
		}
	}

	termHolder := container.NewStack()

	var startSession func()
	startSession = func() {
		requestedUser, requestedElevation, requestedCtx := selectedUser, elevated, selectedContext
		screen := terminal.New()
		scope.update(func() {
			termHolder.Objects = []fyne.CanvasObject{screen}
			termHolder.Refresh()
			mode := requestedUser
			if requestedElevation {
				mode += " (elevated)"
			}
			status.SetText("Connecting, " + mode)
		})

		go func() {
			stream, err := b.api.OpenSession(d.ID, "terminal")
			if err != nil {
				scope.update(func() { status.SetText("Connection failed: " + err.Error()) })
				return
			}
			defer stream.Close()
			mu.Lock()
			activeStream = stream
			mu.Unlock()
			unregister := scope.add(func() { stream.Close() })
			defer unregister()
			if scope.closed() {
				return
			}

			mutex := &sync.Mutex{}
			_ = stream.WriteJSON(protocol.TerminalFrame{Kind: "accounts"})
			if err := stream.WriteJSON(protocol.TerminalFrame{
				Kind:     "open",
				Columns:  120,
				Rows:     30,
				User:     requestedUser,
				Context:  requestedCtx,
				Elevated: requestedElevation,
			}); err != nil {
				scope.update(func() { status.SetText("Failed to open shell: " + err.Error()) })
				return
			}

			reader, writer := io.Pipe()
			defer reader.Close()
			unregTerm := scope.add(func() { screen.Close(); writer.Close(); reader.Close() })
			defer unregTerm()

			resize := make(chan terminal.Config, 4)
			scope.update(func() {
				screen.AddListener(resize)
				scope.add(func() { screen.RemoveListener(resize) })
				if d.OS == "windows" {
					status.SetText(windowsTerminalLabel(nil))
					return
				}
				label := "Connected, Runs as " + requestedUser
				if requestedElevation {
					label += " (elevated)"
				}
				status.SetText(label)
			})

			go func() {
				for {
					select {
					case <-scope.done:
						return
					case config, ok := <-resize:
						if !ok {
							return
						}
						mutex.Lock()
						err := stream.WriteJSON(protocol.TerminalFrame{Kind: "resize", Columns: int(config.Columns), Rows: int(config.Rows)})
						mutex.Unlock()
						if err != nil {
							return
						}
					}
				}
			}()

			go func() {
				defer writer.Close()
				for {
					var frame protocol.TerminalFrame
					if err := stream.ReadJSON(&frame); err != nil {
						scope.update(func() { status.SetText("Disconnected: " + err.Error()) })
						return
					}
					switch frame.Kind {
					case "context":
						if d.OS == "windows" {
							label := windowsTerminalLabel(frame.WindowsContext)
							scope.update(func() { status.SetText(label) })
						}
					case "accounts":
						if len(frame.Accounts) > 0 {
							scope.update(func() {
								acctSelect.Options = frame.Accounts
								acctSelect.Refresh()
							})
						}
					case "proc.list":
						procData = frame.Processes
						if procList != nil {
							scope.update(func() {
								var rows []record
								for _, p := range procData {
									rows = append(rows, record{
										key: strconv.Itoa(int(p.PID)),
										cells: []cell{
											value(strconv.Itoa(int(p.PID))),
											value(p.Name),
											value(p.User),
											value(fmt.Sprintf("%.1f%%", p.CPU)),
											value(fmt.Sprintf("%.1f%%", p.Mem)),
											value(p.Command),
										},
									})
								}
								procList.set(rows)
							})
						}
					case "output":
						if _, err := writer.Write(frame.Data); err != nil {
							return
						}
					case "exit":
						scope.update(func() { status.SetText(fmt.Sprintf("Exited, Code %d", frame.Exit)) })
						return
					case "error":
						scope.update(func() { status.SetText("Error: " + frame.Error) })
					}
				}
			}()

			screen.RunWithConnection(terminalInput{stream, mutex}, terminalReader{reader})
		}()
	}

	openProcs := func() {
		if procWin != nil {
			procWin.Show()
			procWin.RequestFocus()
			sendFrame(protocol.TerminalFrame{Kind: "proc.list"})
			return
		}
		procWin = fyne.CurrentApp().NewWindow("Processes, " + d.Host)
		procList = newRecordList([]string{"PID", "Name", "User", "CPU", "Memory", "Command"}, "Loading processes…")
		search := newSearch("Filter processes", func(q string) { procList.filter(q) })
		refreshBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
			sendFrame(protocol.TerminalFrame{Kind: "proc.list"})
		})
		killBtn := widget.NewButtonWithIcon("End process", theme.DeleteIcon(), func() {
			sel := procList.selection.selected(procList.sourceKeys())
			if len(sel) == 0 {
				return
			}
			dialog.ShowConfirm("End process", fmt.Sprintf("Terminate %d selected process(es)?", len(sel)), func(ok bool) {
				if !ok {
					return
				}
				for _, s := range sel {
					if pid, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
						sendFrame(protocol.TerminalFrame{Kind: "proc.kill", PID: int32(pid)})
					}
				}
			}, procWin)
		})
		killBtn.Importance = widget.DangerImportance
		top := container.NewBorder(nil, nil, nil, container.NewHBox(refreshBtn, killBtn), search)
		procWin.SetContent(container.NewPadded(container.NewBorder(top, nil, nil, nil, procList.Container)))
		procWin.Resize(fyne.NewSize(780, 480))
		procWin.SetOnClosed(func() { procWin = nil; procList = nil })
		scope.add(func() {
			if procWin != nil {
				procWin.Close()
			}
		})
		procWin.Show()
		sendFrame(protocol.TerminalFrame{Kind: "proc.list"})
	}

	openSavedCmds := func() {
		win := fyne.CurrentApp().NewWindow("Saved Commands, " + d.Host)
		nameE := widget.NewEntry()
		nameE.SetPlaceHolder("Command preset name")
		cmdE := widget.NewMultiLineEntry()
		cmdE.SetMinRowsVisible(6)
		cmdE.SetPlaceHolder("Enter single or multiline shell script/commands…")
		cmdStatus := widget.NewLabel("Saved per account")

		var presets []protocol.UserPreset
		selIdx := -1
		list := widget.NewList(
			func() int { return len(presets) },
			func() fyne.CanvasObject { return widget.NewLabel("") },
			func(i widget.ListItemID, o fyne.CanvasObject) {
				if i < len(presets) {
					o.(*widget.Label).SetText(presets[i].Name)
				}
			},
		)
		list.OnSelected = func(id widget.ListItemID) {
			selIdx = id
			if id >= 0 && id < len(presets) {
				nameE.SetText(presets[id].Name)
				var sc protocol.SavedCommand
				if json.Unmarshal([]byte(presets[id].Payload), &sc) == nil {
					cmdE.SetText(sc.Command)
				}
			}
		}
		reload := func() {
			var items []protocol.UserPreset
			b.request("GET", "/presets?kind=command", nil, &items, func() {
				presets = items
				selIdx = -1
				list.Refresh()
			})
		}
		saveBtn := widget.NewButtonWithIcon("Save", theme.DocumentSaveIcon(), func() {
			n := strings.TrimSpace(nameE.Text)
			if n == "" || strings.TrimSpace(cmdE.Text) == "" {
				return
			}
			raw, _ := json.Marshal(protocol.SavedCommand{Command: cmdE.Text})
			var saved protocol.UserPreset
			b.request("POST", "/presets", protocol.UserPreset{Kind: "command", Name: n, Payload: string(raw)}, &saved, func() {
				cmdStatus.SetText("Saved command: " + saved.Name)
				reload()
			})
		})
		delBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
			if selIdx < 0 || selIdx >= len(presets) {
				return
			}
			id := presets[selIdx].ID
			b.request("DELETE", fmt.Sprintf("/presets/%d", id), nil, nil, func() {
				cmdStatus.SetText("Deleted")
				reload()
			})
		})
		runBtn := primary("Run in Terminal", theme.MediaPlayIcon(), func() {
			txt := cmdE.Text
			if strings.TrimSpace(txt) == "" {
				return
			}
			if !strings.HasSuffix(txt, "\n") {
				txt += "\n"
			}
			sendFrame(protocol.TerminalFrame{Kind: "input", Data: []byte(txt)})
			cmdStatus.SetText("Sent to active terminal")
		})
		left := container.NewBorder(container.NewHBox(heading("Saved Commands"), layout.NewSpacer(), delBtn), nil, nil, nil, list)
		right := container.NewBorder(nameE, container.NewVBox(container.NewHBox(saveBtn, layout.NewSpacer(), runBtn), cmdStatus), nil, nil, cmdE)
		split := container.NewHSplit(left, right)
		split.Offset = 0.32
		win.SetContent(container.NewPadded(split))
		win.Resize(fyne.NewSize(720, 440))
		win.Show()
		reload()
	}

	restartBtn := widget.NewButtonWithIcon("Restart shell", theme.ViewRefreshIcon(), func() {
		mu.Lock()
		st := activeStream
		mu.Unlock()
		if st != nil {
			_ = st.Close()
		}
		startSession()
	})
	procsBtn := widget.NewButtonWithIcon("Processes", theme.ListIcon(), openProcs)
	cmdsBtn := widget.NewButtonWithIcon("Saved Commands", theme.DocumentSaveIcon(), openSavedCmds)

	toolbar := container.NewHBox(
		widget.NewLabel("Context:"),
		ctxSelect,
		acctSelect,
		elevCheck,
		restartBtn,
		procsBtn,
		cmdsBtn,
		layout.NewSpacer(),
	)

	startSession()
	return sessionView{
		scope:   scope,
		content: container.NewBorder(toolbar, status, nil, nil, termHolder),
	}
}

type terminalReader struct{ io.Reader }

func (r terminalReader) Read(data []byte) (int, error) {
	n, err := r.Reader.Read(data)
	if errors.Is(err, io.ErrClosedPipe) {
		return n, io.EOF
	}
	return n, err
}
