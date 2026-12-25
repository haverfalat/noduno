package state

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/platform"
	"noduno/internal/admin/ui"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type DeviceContext struct {
	fyne.Window
	Device        protocol.Device
	Manage        bool
	Tabs          *ui.ScrollNav
	AddOnClose    func(func())
	AudioScope    func() *ViewScope
	SetAudioScope func(*ViewScope)
	AudioPanel    func() fyne.CanvasObject
	SetAudioPanel func(fyne.CanvasObject)
}

type Env struct {
	fyne.Window
	API     client.Client
	Admin   bool
	Done    chan struct{}
	Notifs  *ui.NotificationCenter
	BgTasks *ui.BgTaskManager
	Status  *widget.Label

	Data                     func() protocol.Inventory
	Releases                 func() map[string]protocol.ReleaseInfo
	Available                func(protocol.Device, string) bool
	CanManageDevice          func(protocol.Device) bool
	SelectDevice             func(int64)
	DeviceWindow             func(int64) fyne.Window
	OpenDeviceDetails        func(protocol.Device)
	OpenFiles                func(protocol.Device)
	OpenTerminal             func(protocol.Device)
	Request                  func(method, path string, in, out any, done func())
	Refresh                  func()
	CreateUser               func()
	LoadReleases             func(func())
	ReleaseFor               func(osName, arch string) (protocol.ReleaseInfo, bool)
	PromptAdminSelfUpdate    func(platform.AdminManifest, *widget.Label)
	SysMgmtCall              func(deviceID int64, req protocol.SysMgmtFrame) (protocol.SysMgmtFrame, error)
	SysMgmtCallTimeout       func(deviceID int64, req protocol.SysMgmtFrame, timeout time.Duration) (protocol.SysMgmtFrame, error)
	SetRefreshUpdatesUI      func(func())
	TriggerRefreshUpdatesUI  func()
	SetReleases              func(map[string]protocol.ReleaseInfo)
	UpdateDevices            func()
	SetRefreshIAM            func(func())
	TargetDevices            func() []protocol.Device
	SelectedDevices          func() []protocol.Device
	ListedDeviceCount        func() int
	ClearDeviceSelection     func()
	SyncBulk                 func()
	OpenBatchLockDialog      func(fyne.Window, []protocol.Device)
	OpenDemoCastDialog       func(fyne.Window, []protocol.Device)
	OpenBroadcastAudioDialog func(fyne.Window, []protocol.Device)
	OpenBroadcastMediaDialog func(fyne.Window, []protocol.Device)
	ShowWebsitesFor          func(fyne.Window, []protocol.Device)
	WindowForObject          func(fyne.CanvasObject, fyne.Window) fyne.Window
	RunBulkAction            func(actionID string, targets []protocol.Device, params map[string]string)
	Notify                   func(severity, title, detail string)
}
