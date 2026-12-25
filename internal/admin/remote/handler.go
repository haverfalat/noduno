package remote

import (
	"fyne.io/fyne/v2"

	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

type mediaViewControl struct {
	setAutoRecord func(bool)
	snapshot      func() (string, error)
	isRecording   func() bool
}

type Handler struct {
	*state.Env
	activeCast      *screenCastSession
	activeBroadcast *audioBroadcastSession
}

func platform(osName string) string { return ui.FormatOS(osName) }

func (b *Handler) StopAll() {
	if b.activeBroadcast != nil {
		b.activeBroadcast.stop()
		b.activeBroadcast = nil
	}
}

func (b *Handler) ScreenView(d protocol.Device) state.SessionView    { return b.screenView(d) }
func (b *Handler) CameraView(d protocol.Device) state.SessionView    { return b.cameraView(d) }
func (b *Handler) TerminalView(d protocol.Device) state.SessionView  { return b.terminalView(d) }
func (b *Handler) AudioPage(w state.DeviceContext) fyne.CanvasObject { return b.audioPage(w) }
func (b *Handler) SurveillanceView(w state.DeviceContext) fyne.CanvasObject {
	return b.surveillanceView(w)
}
func (b *Handler) MediaPlayerView(w state.DeviceContext) fyne.CanvasObject {
	return b.mediaPlayerView(w)
}
func (b *Handler) OpenLockDialog(parent fyne.Window, d protocol.Device) {
	b.openLockDialog(parent, d)
}
func (b *Handler) BuildCastBar() fyne.CanvasObject          { return b.buildCastBar() }
func FormatLockSummary(st *protocol.DeviceLockState) string { return formatLockSummary(st) }
func WindowForObject(obj fyne.CanvasObject, fallback fyne.Window) fyne.Window {
	return windowForObject(obj, fallback)
}
func (b *Handler) PopupView(w state.DeviceContext) fyne.CanvasObject { return b.popupView(w) }
func (b *Handler) OpenBatchLockDialog(parent fyne.Window, initial []protocol.Device) {
	b.openBatchLockDialog(parent, initial)
}
func (b *Handler) OpenDemoCastDialog(parent fyne.Window, initial []protocol.Device) {
	b.openDemoCastDialog(parent, initial)
}
func (b *Handler) OpenBroadcastAudioDialog(parent fyne.Window, targets []protocol.Device) {
	b.openBroadcastAudioDialog(parent, targets)
}
func (b *Handler) OpenBroadcastMediaDialog(parent fyne.Window, initial []protocol.Device) {
	b.openBroadcastMediaDialog(parent, initial)
}
func (b *Handler) ShowWebsites(parent fyne.Window) {
	b.showWebsites(parent)
}
func (b *Handler) ShowWebsitesFor(parent fyne.Window, initial []protocol.Device) {
	b.showWebsitesFor(parent, initial)
}
