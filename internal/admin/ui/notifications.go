package ui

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

type AppNotification struct {
	Time     time.Time
	Severity string
	Title    string
	Detail   string
	Read     bool
}

type NotificationCenter struct {
	mu       sync.Mutex
	items    []AppNotification
	OnChange func(unread int)
}

func NewNotificationCenter() *NotificationCenter {
	return &NotificationCenter{}
}

func (n *NotificationCenter) Add(severity, title, detail string) {
	n.mu.Lock()
	n.items = append([]AppNotification{{
		Time: time.Now(), Severity: severity, Title: title, Detail: detail,
	}}, n.items...)
	if len(n.items) > 100 {
		n.items = n.items[:100]
	}
	unread := n.unreadLocked()
	cb := n.OnChange
	n.mu.Unlock()
	if cb != nil {
		fyne.Do(func() { cb(unread) })
	}
}

func (n *NotificationCenter) unreadLocked() int {
	c := 0
	for _, it := range n.items {
		if !it.Read {
			c++
		}
	}
	return c
}

func (n *NotificationCenter) MarkAllRead() {
	n.mu.Lock()
	for i := range n.items {
		n.items[i].Read = true
	}
	cb := n.OnChange
	n.mu.Unlock()
	if cb != nil {
		fyne.Do(func() { cb(0) })
	}
}

func (n *NotificationCenter) Clear() {
	n.mu.Lock()
	n.items = nil
	cb := n.OnChange
	n.mu.Unlock()
	if cb != nil {
		fyne.Do(func() { cb(0) })
	}
}

func (n *NotificationCenter) Show(parent fyne.Window) {
	n.MarkAllRead()
	list := NewRecordList([]string{"Time", "Severity", "Event", "Details"}, "No notifications yet")
	reload := func() {
		n.mu.Lock()
		items := append([]AppNotification(nil), n.items...)
		n.mu.Unlock()
		var rows []Record
		for i, it := range items {
			sev := Value(it.Severity)
			switch it.Severity {
			case "error":
				sev.Importance = widget.DangerImportance
			case "warning":
				sev.Importance = widget.WarningImportance
			case "success":
				sev.Importance = widget.SuccessImportance
			}
			rows = append(rows, Record{
				Key:   fmt.Sprint(i),
				Cells: []Cell{Value(it.Time.Format("15:04:05")), sev, Value(it.Title), Value(it.Detail)},
			})
		}
		list.Set(rows)
	}
	reload()
	clearBtn := widget.NewButtonWithIcon("Clear all", theme.DeleteIcon(), func() {
		n.Clear()
		reload()
	})
	body := container.NewBorder(container.NewHBox(Heading("Notification Center"), layout.NewSpacer(), clearBtn), nil, nil, nil, list.Container)
	dlg := dialog.NewCustom("Notifications", "Close", body, parent)
	FitDialog(dlg, parent, 740, 420)
	dlg.Show()
}

func ShowShortcutsDialog(parent fyne.Window) {
	shortcuts := Facts("Keyboard Shortcuts",
		"Cmd / Ctrl + K", "Open Global Command Palette (devices, actions, tabs, appearance)",
		"Cmd / Ctrl + /", "Focus active search input",
		"Cmd / Ctrl + R", "Refresh inventory",
		"Cmd / Ctrl + A", "Select all rows in focused table",
		"Escape", "Clear selection / close overlay",
		"Enter / Double-click", "Open selected device, folder, or job",
		"Right-click", "Open contextual menu on any row",
	)
	dlg := dialog.NewCustom("Keyboard Shortcuts", "Close", shortcuts, parent)
	FitDialog(dlg, parent, 560, 320)
	dlg.Show()
}
