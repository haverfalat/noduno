package admin

import (
	"fmt"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/state"
	"noduno/pkg/protocol"
)

type viewScope = state.ViewScope
type sessionView = state.SessionView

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
			scope.Close()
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
		win.SetOnClosed(func() { scope.Close() })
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
		b.devices.recordList.Focus(fmt.Sprint(id))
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
	w.startWith(d, w.create(d))
}

func (w *workspace) startWith(d protocol.Device, view sessionView) {
	w.serial++
	item := container.NewTabItem(fmt.Sprintf("%s, %d", d.Host, w.serial), view.Content)
	w.views[item] = view.Scope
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
		scope.Close()
	}
}
func (b *dashboard) available(d protocol.Device, kind string) bool {
	return d.Online && b.canManageDevice(d) && d.Report != nil && slices.Contains(d.Report.Capabilities, kind)
}
