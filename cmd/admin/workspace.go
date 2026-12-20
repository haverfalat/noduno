package main

import (
	"fmt"
	"slices"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"noduno/internal/protocol"
)

// viewScope owns connections and callbacks for one tab.
type viewScope struct {
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	cleanup map[int]func()
	next    int
}

func newScope() *viewScope { return &viewScope{done: make(chan struct{})} }
func (s *viewScope) closed() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}
func (s *viewScope) add(cleanup func()) func() {
	s.mu.Lock()
	if s.closed() {
		s.mu.Unlock()
		cleanup()
		return func() {}
	}
	if s.cleanup == nil {
		s.cleanup = map[int]func(){}
	}
	s.next++
	id := s.next
	s.cleanup[id] = cleanup
	s.mu.Unlock()
	return func() { s.mu.Lock(); delete(s.cleanup, id); s.mu.Unlock() }
}
func (s *viewScope) close() {
	s.once.Do(func() {
		close(s.done)
		s.mu.Lock()
		callbacks := s.cleanup
		s.cleanup = nil
		s.mu.Unlock()
		for _, cleanup := range callbacks {
			cleanup()
		}
	})
}
func (s *viewScope) update(callback func()) {
	fyne.Do(func() {
		if !s.closed() {
			callback()
		}
	})
}

type sessionView struct {
	content fyne.CanvasObject
	scope   *viewScope
}
type workspace struct {
	dashboard *dashboard
	computer  *computerWindow
	kind      string
	documents *container.DocTabs
	item      *container.TabItem
	open      *widget.Button
	views     map[*container.TabItem]*viewScope
	serial    int
	empty     *widget.Label
	create    func(protocol.Device) sessionView
}

func (b *dashboard) newWorkspace(computer *computerWindow, kind, title string, create func(protocol.Device) sessionView) *workspace {
	w := &workspace{dashboard: b, computer: computer, kind: kind, create: create, documents: container.NewDocTabs(), views: map[*container.TabItem]*viewScope{}, empty: widget.NewLabel("Select an online device to open a session.")}
	w.open = primary("New session", nil, w.start)
	w.open.Disable()
	w.documents.OnClosed = func(item *container.TabItem) {
		if scope := w.views[item]; scope != nil {
			scope.close()
			delete(w.views, item)
		}
		if len(w.views) == 0 {
			w.empty.Show()
		}
	}
	bar := container.NewHBox(w.open, widget.NewButton("Pop out", w.popOut))
	w.item = container.NewTabItem(title, container.NewPadded(container.NewBorder(bar, nil, nil, nil, container.NewStack(w.documents, container.NewCenter(w.empty)))))
	return w
}
func (w *workspace) popOut() {
	item := w.documents.Selected()
	if item == nil {
		return
	}
	scope := w.views[item]
	delete(w.views, item)
	w.documents.Remove(item)
	if len(w.views) == 0 {
		w.empty.Show()
	}
	win := fyne.CurrentApp().NewWindow(item.Text + ", Noduno")
	win.SetContent(item.Content)
	win.Resize(fyne.NewSize(1100, 700))
	if scope != nil {
		win.SetOnClosed(func() { scope.close() })
	}
	win.Show()
}
func (w *workspace) targetDevice() (protocol.Device, bool) {
	if w.computer != nil {
		return w.computer.device, w.computer.device.ID != 0
	}
	return w.dashboard.selected()
}
func (b *dashboard) selected() (protocol.Device, bool) {
	for _, d := range b.data.Devices {
		if d.ID == b.selectedDevice {
			return d, true
		}
	}
	return protocol.Device{}, false
}
func (b *dashboard) selectDevice(id int64) {
	b.selectedDevice = id
	if b.devices != nil {
		b.devices.recordList.focus(fmt.Sprint(id))
	}
	if b.filesTab != nil {
		b.filesTab.sync()
	}
	if b.termTab != nil {
		b.termTab.sync()
	}
}
func (w *workspace) sync() {
	d, ok := w.targetDevice()
	if !ok {
		w.empty.SetText("Select a device from the Devices tab to open a session.")
		w.open.Disable()
		return
	}
	supported := w.dashboard.available(d, w.kind)
	switch {
	case !d.Online:
		w.empty.SetText(d.Host + " is offline.")
	case !w.dashboard.canManageDevice(d):
		w.empty.SetText("Operator access is required.")
	case !supported && d.OS == "windows" && w.kind == "screen" && d.Report != nil:
		w.empty.SetText("This agent cannot share the Windows desktop.\nOpen Noduno on the signed-in desktop and approve sharing.\nIn Devices, select the online entry marked Windows Desktop.")
	case !supported:
		w.empty.SetText("Update the agent on " + d.Host + " to support this feature.")
	default:
		w.empty.SetText("Open a new session for " + d.Host + ".")
	}
	if supported {
		w.open.Enable()
	} else {
		w.open.Disable()
	}
}
func (w *workspace) start() {
	d, ok := w.targetDevice()
	if !ok || !w.dashboard.available(d, w.kind) {
		return
	}
	view := w.create(d)
	w.serial++
	item := container.NewTabItem(fmt.Sprintf("%s, %d", d.Host, w.serial), view.content)
	w.views[item] = view.scope
	w.empty.Hide()
	w.documents.Append(item)
	w.documents.Select(item)
	if w.computer != nil {
		w.computer.tabs.Select(w.item)
	} else {
		w.dashboard.tabs.Select(w.item)
	}
}
func (w *workspace) close() {
	for _, scope := range w.views {
		scope.close()
	}
}
func (b *dashboard) available(d protocol.Device, kind string) bool {
	return d.Online && b.canManageDevice(d) && d.Report != nil && slices.Contains(d.Report.Capabilities, kind)
}
