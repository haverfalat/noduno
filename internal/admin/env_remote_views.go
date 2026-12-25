package admin

import (
	"fyne.io/fyne/v2"

	"noduno/pkg/protocol"
)

func (b *dashboard) screenView(d protocol.Device) sessionView {
	return b.remoteHandler().ScreenView(d)
}
func (b *dashboard) cameraView(d protocol.Device) sessionView {
	return b.remoteHandler().CameraView(d)
}
func (b *dashboard) terminalView(d protocol.Device) sessionView {
	return b.remoteHandler().TerminalView(d)
}
func (b *dashboard) audioPage(w *computerWindow) fyne.CanvasObject {
	return b.remoteHandler().AudioPage(w.ctx())
}
func (b *dashboard) surveillanceView(w *computerWindow) fyne.CanvasObject {
	return b.remoteHandler().SurveillanceView(w.ctx())
}
func (b *dashboard) mediaPlayerView(w *computerWindow) fyne.CanvasObject {
	return b.remoteHandler().MediaPlayerView(w.ctx())
}
func (b *dashboard) openLockDialog(parent fyne.Window, d protocol.Device) {
	b.remoteHandler().OpenLockDialog(parent, d)
}
func (b *dashboard) popupView(w *computerWindow) fyne.CanvasObject {
	return b.remoteHandler().PopupView(w.ctx())
}
func (b *dashboard) openBatchLockDialog(parent fyne.Window, initial []protocol.Device) {
	b.remoteHandler().OpenBatchLockDialog(parent, initial)
}
func (b *dashboard) openDemoCastDialog(parent fyne.Window, initial []protocol.Device) {
	b.remoteHandler().OpenDemoCastDialog(parent, initial)
}
func (b *dashboard) openBroadcastAudioDialog(parent fyne.Window, targets []protocol.Device) {
	b.remoteHandler().OpenBroadcastAudioDialog(parent, targets)
}
func (b *dashboard) openBroadcastMediaDialog(parent fyne.Window, initial []protocol.Device) {
	b.remoteHandler().OpenBroadcastMediaDialog(parent, initial)
}
func (b *dashboard) showWebsites(parent fyne.Window) {
	b.remoteHandler().ShowWebsites(parent)
}
func (b *dashboard) showWebsitesFor(parent fyne.Window, initial []protocol.Device) {
	b.remoteHandler().ShowWebsitesFor(parent, initial)
}
func (b *dashboard) buildCastBar() fyne.CanvasObject {
	return b.remoteHandler().BuildCastBar()
}
