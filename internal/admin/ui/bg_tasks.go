package ui

import (
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type BgTask struct {
	ID       string
	Icon     fyne.Resource
	Label    string
	Progress float64
	Paused   bool
	OnPause  func()
	OnManage func()
	OnStop   func()
}

type BgTaskManager struct {
	mu    sync.Mutex
	order []string
	items map[string]BgTask
	rows  map[string]*BgTaskRow
	box   *fyne.Container
}

type BgTaskRow struct {
	root      fyne.CanvasObject
	icon      *widget.Icon
	label     *widget.Label
	bar       *widget.ProgressBar
	pauseBtn  *widget.Button
	manageBtn *widget.Button
	stopBtn   *widget.Button
	cur       BgTask
}

func NewBgTaskManager() *BgTaskManager {
	m := &BgTaskManager{
		items: make(map[string]BgTask),
		rows:  make(map[string]*BgTaskRow),
		box:   container.NewVBox(),
	}
	m.box.Hide()
	return m
}

func (m *BgTaskManager) View() fyne.CanvasObject {
	if m == nil {
		return container.NewVBox()
	}
	return m.box
}

func (m *BgTaskManager) Upsert(t BgTask) {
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

func (m *BgTaskManager) Remove(id string) {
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

func (m *BgTaskManager) Clear() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.order = nil
	m.items = make(map[string]BgTask)
	m.mu.Unlock()
	fyne.Do(func() { m.syncUI() })
}

func (m *BgTaskManager) syncUI() {
	m.mu.Lock()
	order := append([]string(nil), m.order...)
	snapshot := make(map[string]BgTask, len(m.items))
	for k, v := range m.items {
		snapshot[k] = v
	}
	m.mu.Unlock()

	if len(order) == 0 {
		m.rows = make(map[string]*BgTaskRow)
		m.box.Objects = nil
		m.box.Hide()
		m.box.Refresh()
		return
	}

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

func (m *BgTaskManager) newRow(t BgTask) *BgTaskRow {
	r := &BgTaskRow{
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

func (m *BgTaskManager) updateRow(r *BgTaskRow, t BgTask) {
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
