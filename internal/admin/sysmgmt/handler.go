package sysmgmt

import (
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

type Handler struct{ *state.Env }

func platform(osName string) string { return ui.FormatOS(osName) }
func size(n uint64) string          { return ui.FormatBytes(n) }

func (b *Handler) Call(deviceID int64, req protocol.SysMgmtFrame) (protocol.SysMgmtFrame, error) {
	return b.sysMgmtCall(deviceID, req)
}
func (b *Handler) CallTimeout(deviceID int64, req protocol.SysMgmtFrame, timeout time.Duration) (protocol.SysMgmtFrame, error) {
	stream, err := b.API.OpenSession(deviceID, "sysmgmt")
	if err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	defer stream.Close()
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	req.ID = protocol.NewID()
	_ = stream.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := stream.WriteJSON(req); err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	_ = stream.SetReadDeadline(time.Now().Add(timeout))
	var resp protocol.SysMgmtFrame
	if err := stream.ReadJSON(&resp); err != nil {
		return protocol.SysMgmtFrame{}, err
	}
	if resp.Error != "" {
		return resp, fmt.Errorf("%s", resp.Error)
	}
	return resp, nil
}
func (b *Handler) ProcessesView(w state.DeviceContext) fyne.CanvasObject  { return b.processesView(w) }
func (b *Handler) ServicesView(w state.DeviceContext) fyne.CanvasObject   { return b.servicesView(w) }
func (b *Handler) RegistryView(w state.DeviceContext) fyne.CanvasObject   { return b.registryView(w) }
func (b *Handler) HardwareView(w state.DeviceContext) fyne.CanvasObject   { return b.hardwareView(w) }
func (b *Handler) MonitoringView(w state.DeviceContext) fyne.CanvasObject { return b.monitoringView(w) }
func (b *Handler) AgentConfigView(w state.DeviceContext) fyne.CanvasObject {
	return b.agentConfigView(w)
}
func (b *Handler) AuditPage(parent fyne.Window, deviceID int64) fyne.CanvasObject {
	return b.auditPage(parent, deviceID)
}
func (b *Handler) DiagnosticsView(w state.DeviceContext) fyne.CanvasObject {
	return b.diagnosticsView(w)
}
func (b *Handler) SystemToolsView(w state.DeviceContext) fyne.CanvasObject {
	return b.systemToolsView(w)
}
func (b *Handler) TransportPage() fyne.CanvasObject { return b.transportPage() }
func (b *Handler) UpdatesPage() fyne.CanvasObject   { return b.updatesPage() }
func (b *Handler) SchedulerPage() fyne.CanvasObject { return b.schedulerPage() }
func (b *Handler) ExportPage() fyne.CanvasObject    { return b.exportPage() }
func (b *Handler) ReleaseFor(osName, arch string) (protocol.ReleaseInfo, bool) {
	return b.releaseFor(osName, arch)
}
func (b *Handler) LoadReleases(done func()) { b.loadReleases(done) }
func (b *Handler) PromptAdminSelfUpdate(man adminplatform.AdminManifest, st *widget.Label) {
	b.promptAdminSelfUpdate(man, st)
}
func (b *Handler) CheckAdminUpdateOnLogin() { b.checkAdminUpdateOnLogin() }

func (b *Handler) ClipboardView(w state.DeviceContext) fyne.CanvasObject { return b.clipboardView(w) }
func (b *Handler) LocationView(w state.DeviceContext) fyne.CanvasObject  { return b.locationView(w) }
func (b *Handler) Installer(group string)                                { b.installer(group) }
