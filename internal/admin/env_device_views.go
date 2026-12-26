package admin

import (
	"time"

	"fyne.io/fyne/v2"

	"noduno/internal/admin/files"
	"noduno/internal/admin/network"
	"noduno/internal/admin/remote"
	"noduno/internal/admin/state"
	"noduno/internal/admin/sysmgmt"
	"noduno/pkg/protocol"
)

func (b *dashboard) remoteHandler() *remote.Handler {
	if b.remoteH == nil {
		b.remoteH = &remote.Handler{Env: b.env()}
	} else {
		b.remoteH.Env = b.env()
	}
	return b.remoteH
}

func (b *dashboard) openFiles(w *computerWindow) {
	b.selectDevice(w.device.ID)
	w.files.start()
}
func (b *dashboard) openFilesAt(w *computerWindow, mountPath string) {
	if !b.available(w.device, "files") {
		return
	}
	b.selectDevice(w.device.ID)
	w.files.startWith(w.device, files.NewViewAt(b.env(), w.device, mountPath))
}
func (b *dashboard) openTerminal(w *computerWindow) {
	b.selectDevice(w.device.ID)
	w.terminals.start()
}
func (b *dashboard) filesView(d protocol.Device) sessionView {
	return files.NewView(b.env(), d)
}
func (b *dashboard) portForwardView(w *computerWindow) fyne.CanvasObject {
	return (&network.Handler{Env: b.env()}).PortForwardView(w.ctx())
}
func (b *dashboard) vpnRoutesView(w *computerWindow) fyne.CanvasObject {
	return (&network.Handler{Env: b.env()}).VPNRoutesView(w.ctx())
}
func (b *dashboard) sysMgmtCall(id int64, req protocol.SysMgmtFrame) (protocol.SysMgmtFrame, error) {
	return (&sysmgmt.Handler{Env: &state.Env{API: b.api}}).Call(id, req)
}
func (b *dashboard) sysMgmtCallTimeout(id int64, req protocol.SysMgmtFrame, t time.Duration) (protocol.SysMgmtFrame, error) {
	return (&sysmgmt.Handler{Env: &state.Env{API: b.api}}).CallTimeout(id, req, t)
}
func (b *dashboard) processesView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).ProcessesView(w.ctx())
}
func (b *dashboard) servicesView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).ServicesView(w.ctx())
}
func (b *dashboard) registryView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).RegistryView(w.ctx())
}
func (b *dashboard) hardwareView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).HardwareView(w.ctx())
}
func (b *dashboard) monitoringView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).MonitoringView(w.ctx())
}
func (b *dashboard) agentConfigView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).AgentConfigView(w.ctx())
}
func (b *dashboard) clipboardView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).ClipboardView(w.ctx())
}
func (b *dashboard) locationView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).LocationView(w.ctx())
}
func (b *dashboard) installer(group string) {
	(&sysmgmt.Handler{Env: b.env()}).Installer(group)
}
func (b *dashboard) profilesPage() fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).ProfilesPage()
}
func (b *dashboard) openProfileEditorForGroup(group string) {
	(&sysmgmt.Handler{Env: b.env()}).OpenProfileEditorForGroup(group, func() {
		if b.tabs != nil {
			b.tabs.SelectIndex(2)
		}
	})
}
func (b *dashboard) appsActivityView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).AppsActivityView(w.ctx())
}
func (b *dashboard) diskActivityView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).DiskActivityView(w.ctx())
}
func (b *dashboard) screenshotsActivityView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).ScreenshotsActivityView(w.ctx())
}
