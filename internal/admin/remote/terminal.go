package remote

import (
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

	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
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

func (b *Handler) terminalView(d protocol.Device) state.SessionView {
	scope := state.NewScope()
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
	var procList *ui.RecordList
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
		scope.Update(func() {
			termHolder.Objects = []fyne.CanvasObject{screen}
			termHolder.Refresh()
			mode := requestedUser
			if requestedElevation {
				mode += " (elevated)"
			}
			status.SetText("Connecting, " + mode)
		})

		go func() {
			stream, err := b.API.OpenSession(d.ID, "terminal")
			if err != nil {
				scope.Update(func() { status.SetText("Connection failed: " + err.Error()) })
				return
			}
			defer stream.Close()
			mu.Lock()
			activeStream = stream
			mu.Unlock()
			unregister := scope.Add(func() { stream.Close() })
			defer unregister()
			if scope.Closed() {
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
				scope.Update(func() { status.SetText("Failed to open shell: " + err.Error()) })
				return
			}

			reader, writer := io.Pipe()
			defer reader.Close()
			unregTerm := scope.Add(func() { screen.Close(); writer.Close(); reader.Close() })
			defer unregTerm()

			resize := make(chan terminal.Config, 4)
			scope.Update(func() {
				screen.AddListener(resize)
				scope.Add(func() { screen.RemoveListener(resize) })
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
					case <-scope.Done:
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
						scope.Update(func() { status.SetText("Disconnected: " + err.Error()) })
						return
					}
					switch frame.Kind {
					case "context":
						if d.OS == "windows" {
							label := windowsTerminalLabel(frame.WindowsContext)
							scope.Update(func() { status.SetText(label) })
						}
					case "accounts":
						if len(frame.Accounts) > 0 {
							scope.Update(func() {
								acctSelect.Options = frame.Accounts
								acctSelect.Refresh()
							})
						}
					case "proc.list":
						procData = frame.Processes
						if procList != nil {
							scope.Update(func() {
								var rows []ui.Record
								for _, p := range procData {
									rows = append(rows, ui.Record{
										Key: strconv.Itoa(int(p.PID)),
										Cells: []ui.Cell{
											ui.Value(strconv.Itoa(int(p.PID))),
											ui.Value(p.Name),
											ui.Value(p.User),
											ui.Value(fmt.Sprintf("%.1f%%", p.CPU)),
											ui.Value(fmt.Sprintf("%.1f%%", p.Mem)),
											ui.Value(p.Command),
										},
									})
								}
								procList.Set(rows)
							})
						}
					case "output":
						if _, err := writer.Write(frame.Data); err != nil {
							return
						}
					case "exit":
						scope.Update(func() { status.SetText(fmt.Sprintf("Exited, Code %d", frame.Exit)) })
						return
					case "error":
						scope.Update(func() { status.SetText("Error: " + frame.Error) })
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
		procList = ui.NewRecordList([]string{"PID", "Name", "User", "CPU", "Memory", "Command"}, "Loading processes…")
		search := ui.NewSearch("Filter processes", func(q string) { procList.Filter(q) })
		refreshBtn := widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), func() {
			sendFrame(protocol.TerminalFrame{Kind: "proc.list"})
		})
		killBtn := widget.NewButtonWithIcon("End process", theme.DeleteIcon(), func() {
			sel := procList.Selection.Selected(procList.SourceKeys())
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
		scope.Add(func() {
			if procWin != nil {
				procWin.Close()
			}
		})
		procWin.Show()
		sendFrame(protocol.TerminalFrame{Kind: "proc.list"})
	}

	openSavedCmds := func() { b.openSavedTerminalCommands(d, sendFrame) }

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
	return state.SessionView{
		Scope:   scope,
		Content: container.NewBorder(toolbar, status, nil, nil, termHolder),
	}
}
