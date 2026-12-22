package main

import (
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// bgTask describes any live background operation shown in the unified Admin top bar.
// Reuse dashboard.bgTasks.Upsert / Remove for all background features (Broadcast Audio,
// Media Player, transfers, casts, or future long-running tasks) instead of building
// one-off top bars.
type bgTask struct {
	ID       string
	Icon     fyne.Resource
	Label    string
	Progress float64 // 0..1 to show a compact progress/VU bar; negative hides it
	Paused   bool
	OnPause  func()
	OnManage func()
	OnStop   func()
}

type bgTaskManager struct {
	mu    sync.Mutex
	order []string
	items map[string]bgTask
	rows  map[string]*bgTaskRow
	box   *fyne.Container
}

type bgTaskRow struct {
	root      fyne.CanvasObject
	icon      *widget.Icon
	label     *widget.Label
	bar       *widget.ProgressBar
	pauseBtn  *widget.Button
	manageBtn *widget.Button
	stopBtn   *widget.Button
	cur       bgTask
}

func newBgTaskManager() *bgTaskManager {
	m := &bgTaskManager{
		items: make(map[string]bgTask),
		rows:  make(map[string]*bgTaskRow),
		box:   container.NewVBox(),
	}
	m.box.Hide()
	return m
}

func (m *bgTaskManager) View() fyne.CanvasObject {
	if m == nil {
		return container.NewVBox()
	}
	return m.box
}

func (m *bgTaskManager) Upsert(t bgTask) {
	if m == nil || t.ID == "" {
		return
	}
	m.mu.Lock()
	if _, exists := m.items[t.ID]; !exists {
		m.order = append(m.order, t.ID)
	}
	m.items[t.ID] = t
	m.mu.Unlock()
	fyne.Do(func() { m.syncUI() })
}

func (m *bgTaskManager) Remove(id string) {
	if m == nil || id == "" {
		return
	}
	m.mu.Lock()
	delete(m.items, id)
	for i, k := range m.order {
		if k == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	fyne.Do(func() { m.syncUI() })
}

func (m *bgTaskManager) Clear() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.order = nil
	m.items = make(map[string]bgTask)
	m.mu.Unlock()
	fyne.Do(func() { m.syncUI() })
}

func (m *bgTaskManager) syncUI() {
	m.mu.Lock()
	order := append([]string(nil), m.order...)
	snapshot := make(map[string]bgTask, len(m.items))
	for k, v := range m.items {
		snapshot[k] = v
	}
	m.mu.Unlock()

	if len(order) == 0 {
		m.rows = make(map[string]*bgTaskRow)
		m.box.Objects = nil
		m.box.Hide()
		m.box.Refresh()
		return
	}

	// Remove rows for finished tasks.
	for id := range m.rows {
		if _, ok := snapshot[id]; !ok {
			delete(m.rows, id)
		}
	}

	objs := make([]fyne.CanvasObject, 0, len(order))
	for _, id := range order {
		t := snapshot[id]
		row := m.rows[id]
		if row == nil {
			row = m.newRow(t)
			m.rows[id] = row
		} else {
			m.updateRow(row, t)
		}
		objs = append(objs, row.root)
	}
	m.box.Objects = objs
	m.box.Show()
	m.box.Refresh()
}

func (m *bgTaskManager) newRow(t bgTask) *bgTaskRow {
	r := &bgTaskRow{
		icon:  widget.NewIcon(theme.InfoIcon()),
		label: widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		bar:   widget.NewProgressBar(),
	}
	r.label.Wrapping = fyne.TextTruncate
	r.pauseBtn = widget.NewButtonWithIcon("Pause", theme.MediaPauseIcon(), func() {
		if r.cur.OnPause != nil {
			r.cur.OnPause()
		}
	})
	r.manageBtn = widget.NewButtonWithIcon("Open", theme.SettingsIcon(), func() {
		if r.cur.OnManage != nil {
			r.cur.OnManage()
		}
	})
	r.stopBtn = widget.NewButtonWithIcon("Stop", theme.MediaStopIcon(), func() {
		if r.cur.OnStop != nil {
			r.cur.OnStop()
		}
	})
	r.stopBtn.Importance = widget.DangerImportance

	left := container.NewHBox(r.icon, r.label)
	right := container.NewHBox(r.pauseBtn, r.manageBtn, r.stopBtn)
	r.root = container.NewVBox(
		container.NewBorder(nil, nil, left, right, r.bar),
		widget.NewSeparator(),
	)
	m.updateRow(r, t)
	return r
}

func (m *bgTaskManager) updateRow(r *bgTaskRow, t bgTask) {
	r.cur = t
	if t.Icon != nil {
		r.icon.SetResource(t.Icon)
	}
	r.label.SetText(t.Label)
	if t.Progress < 0 {
		r.bar.Hide()
	} else {
		p := t.Progress
		if p > 1 {
			p = 1
		}
		r.bar.SetValue(p)
		r.bar.Show()
	}
	if t.OnPause != nil {
		if t.Paused {
			r.pauseBtn.SetText("Resume")
			r.pauseBtn.SetIcon(theme.MediaPlayIcon())
		} else {
			r.pauseBtn.SetText("Pause")
			r.pauseBtn.SetIcon(theme.MediaPauseIcon())
		}
		r.pauseBtn.Show()
	} else {
		r.pauseBtn.Hide()
	}
	if t.OnManage != nil {
		r.manageBtn.Show()
	} else {
		r.manageBtn.Hide()
	}
	if t.OnStop != nil {
		r.stopBtn.Show()
	} else {
		r.stopBtn.Hide()
	}
}
