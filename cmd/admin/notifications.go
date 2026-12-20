package main

import (
	"fmt"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type appNotification struct {
	Time     time.Time
	Severity string // "info", "success", "warning", "error"
	Title    string
	Detail   string
	Read     bool
}

type notificationCenter struct {
	mu       sync.Mutex
	items    []appNotification
	onChange func(unread int)
}

func newNotificationCenter() *notificationCenter {
	return &notificationCenter{}
}

func (n *notificationCenter) Add(severity, title, detail string) {
	n.mu.Lock()
	n.items = append([]appNotification{{
		Time: time.Now(), Severity: severity, Title: title, Detail: detail,
	}}, n.items...)
	if len(n.items) > 100 {
		n.items = n.items[:100]
	}
	unread := n.unreadLocked()
	cb := n.onChange
	n.mu.Unlock()
	if cb != nil {
		fyne.Do(func() { cb(unread) })
	}
}

func (n *notificationCenter) unreadLocked() int {
	c := 0
	for _, it := range n.items {
		if !it.Read {
			c++
		}
	}
	return c
}

func (n *notificationCenter) MarkAllRead() {
	n.mu.Lock()
	for i := range n.items {
		n.items[i].Read = true
	}
	cb := n.onChange
	n.mu.Unlock()
	if cb != nil {
		fyne.Do(func() { cb(0) })
	}
}

func (n *notificationCenter) Clear() {
	n.mu.Lock()
	n.items = nil
	cb := n.onChange
	n.mu.Unlock()
	if cb != nil {
		fyne.Do(func() { cb(0) })
	}
}

func (n *notificationCenter) Show(parent fyne.Window) {
	n.MarkAllRead()
	list := newRecordList([]string{"Time", "Severity", "Event", "Details"}, "No notifications yet")
	reload := func() {
		n.mu.Lock()
		items := append([]appNotification(nil), n.items...)
		n.mu.Unlock()
		var rows []record
		for i, it := range items {
			sev := value(it.Severity)
			switch it.Severity {
			case "error":
				sev.importance = widget.DangerImportance
			case "warning":
				sev.importance = widget.WarningImportance
			case "success":
				sev.importance = widget.SuccessImportance
			}
			rows = append(rows, record{
				key:   fmt.Sprint(i),
				cells: []cell{value(it.Time.Format("15:04:05")), sev, value(it.Title), value(it.Detail)},
			})
		}
		list.set(rows)
	}
	reload()
	clearBtn := widget.NewButtonWithIcon("Clear all", theme.DeleteIcon(), func() {
		n.Clear()
		reload()
	})
	body := container.NewBorder(container.NewHBox(heading("Notification Center"), layout.NewSpacer(), clearBtn), nil, nil, nil, list.Container)
	dlg := dialog.NewCustom("Notifications", "Close", body, parent)
	fitDialog(dlg, parent, 740, 420)
	dlg.Show()
}

func showShortcutsDialog(parent fyne.Window) {
	shortcuts := facts("Keyboard Shortcuts",
		"Cmd / Ctrl + K", "Open Global Command Palette (devices, actions, tabs, appearance)",
		"Cmd / Ctrl + /", "Focus active search input",
		"Cmd / Ctrl + R", "Refresh inventory",
		"Cmd / Ctrl + A", "Select all rows in focused table",
		"Escape", "Clear selection / close overlay",
		"Enter / Double-click", "Open selected device, folder, or job",
		"Right-click", "Open contextual menu on any row",
	)
	dlg := dialog.NewCustom("Keyboard Shortcuts", "Close", shortcuts, parent)
	fitDialog(dlg, parent, 560, 320)
	dlg.Show()
}
