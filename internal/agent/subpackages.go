package agent

import (
	"context"

	"github.com/aymanbagabas/go-pty"

	agentaudio "noduno/internal/agent/audio"
	"noduno/internal/agent/camera"
	"noduno/internal/agent/collector"
	"noduno/internal/agent/diag"
	"noduno/internal/agent/files"
	"noduno/internal/agent/hardware"
	"noduno/internal/agent/helper"
	"noduno/internal/agent/ipc"
	"noduno/internal/agent/location"
	"noduno/internal/agent/lock"
	"noduno/internal/agent/mediaplayer"
	"noduno/internal/agent/netctl"
	"noduno/internal/agent/openurl"
	"noduno/internal/agent/permissions"
	"noduno/internal/agent/popup"
	"noduno/internal/agent/screen"
	"noduno/internal/agent/sysmgmt"
	"noduno/internal/agent/terminal"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func nativeFiles(conn *client.Stream)             { files.Serve(conn) }
func nativePortForward(stream *client.Stream)     { netctl.ServePortForward(stream) }
func nativeVPNRoutes(stream *client.Stream)       { netctl.ServeVPNRoutes(stream) }
func getDeviceLocation() protocol.LocationInfo    { return location.Get() }
func openRemotePath(path string) error            { return openurl.OpenPath(path) }
func requestPlatformPermissions()                 { permissions.Request() }
func audioState(enabled bool) protocol.AudioState { return agentaudio.State(enabled) }
func setAudio(s protocol.AudioSetting) bool       { return agentaudio.Set(s) }
func nativeAudioStream(conn *client.Stream)       { agentaudio.ServeStream(conn) }

func listNetConnections() []protocol.NetConnection { return diag.ListNetConnections() }
func runNetDiag(kind, host string) (string, error) { return diag.RunNetDiag(kind, host) }
func checkSecurityStatus() protocol.SecurityStatus { return diag.CheckSecurityStatus() }
func listInstalledApps() []protocol.InstalledApp   { return diag.ListInstalledApps() }
func listStartupItems() []protocol.StartupItem     { return diag.ListStartupItems() }
func listScheduledTasks() []protocol.ScheduledTask { return diag.ListScheduledTasks() }
func listEventLogs() []protocol.EventLogEntry      { return diag.ListEventLogs() }
func runPowerAction(op string) error               { return diag.RunPowerAction(op) }

func listServices() ([]protocol.ServiceInfo, error) { return sysmgmt.ListServices() }
func controlService(name, action string) error      { return sysmgmt.ControlService(name, action) }
func setServiceStartup(name, mode string) error     { return sysmgmt.SetServiceStartup(name, mode) }
func listRegistryKey(path string) (*protocol.RegistryKey, error) {
	return sysmgmt.ListRegistryKey(path)
}
func setRegistryValue(path, name, typ, data string) error {
	return sysmgmt.SetRegistryValue(path, name, typ, data)
}
func deleteRegistryEntry(path, name string) error     { return sysmgmt.DeleteRegistryEntry(path, name) }
func createRegistryKey(path string) error             { return sysmgmt.CreateRegistryKey(path) }
func searchRegistry(root, q string) ([]string, error) { return sysmgmt.SearchRegistry(root, q) }
func exportRegistry(path string) (string, error)      { return sysmgmt.ExportRegistry(path) }
func discoverHardware() protocol.HardwareInventory    { return sysmgmt.DiscoverHardware() }
func opticalControl(drive string, eject bool) error   { return sysmgmt.OpticalControl(drive, eject) }

func startSessionManager() { ipc.StartSessionManager() }
func collectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
	return ipc.CollectSessionReport()
}
func showNativePopup(req protocol.PopupRequest) (protocol.PopupResult, error) {
	return popup.Show(req)
}

func setLockAPIServer(u string)                    { lock.SetAPIServer(u) }
func getDeviceLockState() protocol.DeviceLockState { return lock.GetState() }
func applyDeviceLock(st protocol.DeviceLockState) (protocol.DeviceLockState, error) {
	return lock.Apply(st)
}
func runDarwinLockOverlay()                         { lock.RunDarwinOverlay() }
func runDarwinDemoViewer()                          { lock.RunDarwinViewer() }
func startDemoViewer(cfg protocol.DemoConfig) error { return lock.StartViewer(cfg) }
func pushDemoFrame(jpegBytes []byte) error          { return lock.PushFrame(jpegBytes) }
func stopDemoViewer() error                         { return lock.StopViewer() }

func runMediaHost(cfgPath string) { mediaplayer.RunHost(cfgPath) }
func handleMediaOp(op string, req *protocol.MediaPlayRequest) (protocol.MediaPlayState, error) {
	return mediaplayer.Handle(op, req)
}

func nativeCamera(conn *client.Stream) { camera.Serve(conn) }
func nativeScreen(conn *client.Stream) { screen.Serve(conn) }
func captureScreenSnapshot(displayID, quality int) ([]byte, error) {
	return screen.CaptureScreenSnapshot(displayID, quality)
}
func getClipboardText() (string, error)  { return screen.ReadClipboardText() }
func setClipboardText(text string) error { return screen.SetClipboardText(text) }

func platformInfo(r *protocol.Report)                   { hardware.PopulateReport(r) }
func portNames() map[string]string                      { return hardware.PortNames() }
func terminalContext() *protocol.WindowsTerminalContext { return terminal.Context() }
func terminalSupport() error                            { return terminal.Support() }
func buildShellCommand(ctx context.Context, p pty.Pty, targetUser string, elevated bool) (*pty.Cmd, error) {
	return terminal.BuildShellCommand(ctx, p, targetUser, elevated)
}
func nativeTerminalViaHelper(stream *client.Stream, start protocol.TerminalFrame, send func(protocol.TerminalFrame) error) bool {
	return terminal.ServeViaHelper(stream, start, send, terminal.HelperHooks{
		LocalAccounts: localAccounts,
		ListProcesses: listProcesses,
		KillProcess:   killProcess,
	})
}
func runSessionHelper(addr string)         { helper.Run(addr) }
func startActivityMonitor(c client.Client) { collector.StartActivityMonitor(c) }
