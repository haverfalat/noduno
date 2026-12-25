package admin

import (
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/bulk"
	adminiam "noduno/internal/admin/iam"
	"noduno/internal/admin/remote"
	"noduno/internal/admin/state"
	"noduno/internal/admin/sysmgmt"
	"noduno/pkg/protocol"
)

type bulkEngine = bulk.Engine
type bulkAction = bulk.Action

func newBulkEngine() *bulkEngine { return bulk.NewEngine() }
func bulkRegistry() []bulkAction { return bulk.Registry() }

func (w *computerWindow) ctx() state.DeviceContext {
	return state.DeviceContext{
		Window: w.Window,
		Device: w.device,
		Manage: w.manage,
		Tabs:   w.tabs,
		AddOnClose: func(fn func()) {
			w.onClose = append(w.onClose, fn)
		},
		AudioScope:    func() *state.ViewScope { return w.audioScope },
		SetAudioScope: func(s *state.ViewScope) { w.audioScope = s },
		AudioPanel:    func() fyne.CanvasObject { return w.audioPanel },
		SetAudioPanel: func(o fyne.CanvasObject) { w.audioPanel = o },
	}
}

func (b *dashboard) selectedDevices() []protocol.Device {
	if b.devices == nil {
		return nil
	}
	keys := b.devices.recordList.Selection.Selected(b.devices.recordList.SourceKeys())
	if len(keys) == 0 {
		return nil
	}
	want := map[int64]bool{}
	for _, k := range keys {
		if id, err := strconv.ParseInt(k, 10, 64); err == nil {
			want[id] = true
		}
	}
	var out []protocol.Device
	for _, d := range b.data.Devices {
		if want[d.ID] {
			out = append(out, d)
		}
	}
	return out
}

func (b *dashboard) targetDevices() []protocol.Device {
	if sel := b.selectedDevices(); len(sel) > 0 {
		return sel
	}
	if b.devices != nil {
		keys := b.devices.recordList.SourceKeys()
		want := map[int64]bool{}
		for _, k := range keys {
			if id, err := strconv.ParseInt(k, 10, 64); err == nil {
				want[id] = true
			}
		}
		var out []protocol.Device
		for _, d := range b.data.Devices {
			if want[d.ID] {
				out = append(out, d)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return append([]protocol.Device(nil), b.data.Devices...)
}

func (b *dashboard) env() *state.Env {
	return &state.Env{
		Window:   b.Window,
		API:      b.api,
		Admin:    b.admin,
		Done:     b.done,
		Notifs:   b.notifs,
		BgTasks:  b.bgTasks,
		Status:   b.status,
		Data:     func() protocol.Inventory { return b.data },
		Releases: func() map[string]protocol.ReleaseInfo { return b.releases },
		Available: func(d protocol.Device, kind string) bool {
			return b.available(d, kind)
		},
		CanManageDevice: func(d protocol.Device) bool {
			return b.canManageDevice(d)
		},
		SelectDevice: func(id int64) { b.selectDevice(id) },
		DeviceWindow: func(id int64) fyne.Window {
			if w := b.details[id]; w != nil {
				return w.Window
			}
			return b.Window
		},
		OpenDeviceDetails: func(d protocol.Device) { b.deviceDetails(d) },
		OpenFiles: func(d protocol.Device) {
			b.deviceDetails(d)
			if w := b.details[d.ID]; w != nil {
				b.openFiles(w)
			}
		},
		OpenTerminal: func(d protocol.Device) {
			b.deviceDetails(d)
			if w := b.details[d.ID]; w != nil {
				b.openTerminal(w)
			}
		},
		Request:               func(m, p string, in, out any, done func()) { b.request(m, p, in, out, done) },
		Refresh:               func() { b.refresh() },
		CreateUser:            func() { b.user() },
		LoadReleases:          func(onDone func()) { b.loadReleases(onDone) },
		ReleaseFor:            func(o, a string) (protocol.ReleaseInfo, bool) { return b.releaseFor(o, a) },
		PromptAdminSelfUpdate: func(m adminManifest, st *widget.Label) { b.promptAdminSelfUpdate(m, st) },
		SysMgmtCall: func(id int64, req protocol.SysMgmtFrame) (protocol.SysMgmtFrame, error) {
			return b.sysMgmtCall(id, req)
		},
		SysMgmtCallTimeout: func(id int64, req protocol.SysMgmtFrame, t time.Duration) (protocol.SysMgmtFrame, error) {
			return b.sysMgmtCallTimeout(id, req, t)
		},
		SetRefreshUpdatesUI: func(fn func()) { b.refreshUpdatesUI = fn },
		TriggerRefreshUpdatesUI: func() {
			if b.refreshUpdatesUI != nil {
				b.refreshUpdatesUI()
			}
		},
		SetReleases:     func(m map[string]protocol.ReleaseInfo) { b.releases = m },
		UpdateDevices:   func() { b.updateDevices() },
		SetRefreshIAM:   func(fn func()) { b.refreshIAM = fn },
		TargetDevices:   func() []protocol.Device { return b.targetDevices() },
		SelectedDevices: func() []protocol.Device { return b.selectedDevices() },
		ListedDeviceCount: func() int {
			if b.devices != nil {
				return len(b.devices.rows)
			}
			return 0
		},
		ClearDeviceSelection: func() {
			if b.devices != nil {
				b.devices.recordList.Selection.Keys = map[string]bool{}
				b.devices.recordList.List.Refresh()
				b.syncGridSelectionBorders()
			}
			if b.syncBulk != nil {
				b.syncBulk()
			}
		},
		SyncBulk: func() {
			if b.syncBulk != nil {
				b.syncBulk()
			}
		},
		OpenBatchLockDialog:      func(p fyne.Window, t []protocol.Device) { b.openBatchLockDialog(p, t) },
		OpenDemoCastDialog:       func(p fyne.Window, t []protocol.Device) { b.openDemoCastDialog(p, t) },
		OpenBroadcastAudioDialog: func(p fyne.Window, t []protocol.Device) { b.openBroadcastAudioDialog(p, t) },
		OpenBroadcastMediaDialog: func(p fyne.Window, t []protocol.Device) { b.openBroadcastMediaDialog(p, t) },
		ShowWebsitesFor:          func(p fyne.Window, t []protocol.Device) { b.showWebsitesFor(p, t) },
		WindowForObject:          func(o fyne.CanvasObject, fb fyne.Window) fyne.Window { return remote.WindowForObject(o, fb) },
		RunBulkAction: func(actionID string, targets []protocol.Device, params map[string]string) {
			if b.bulk == nil {
				return
			}
			bh := b.bulkHandler()
			for _, act := range bulk.Registry() {
				if act.ID == actionID {
					job := bh.Engine.Start(bh, act, targets, params)
					bh.OpenJobMonitor(job)
					return
				}
			}
		},
		Notify: func(sev, title, detail string) {
			if b.notifs != nil {
				b.notifs.Add(sev, title, detail)
			}
		},
	}
}

func (b *dashboard) bulkHandler() *bulk.Handler {
	return &bulk.Handler{Env: b.env(), Engine: b.bulk}
}

func (b *dashboard) auditPage(parent fyne.Window, deviceID int64) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).AuditPage(parent, deviceID)
}
func (b *dashboard) diagnosticsView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).DiagnosticsView(w.ctx())
}
func (b *dashboard) systemToolsView(w *computerWindow) fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).SystemToolsView(w.ctx())
}
func (b *dashboard) updatesPage() fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).UpdatesPage()
}
func (b *dashboard) schedulerPage() fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).SchedulerPage()
}
func (b *dashboard) exportPage() fyne.CanvasObject {
	return (&sysmgmt.Handler{Env: b.env()}).ExportPage()
}
func (b *dashboard) releaseFor(osName, arch string) (protocol.ReleaseInfo, bool) {
	return (&sysmgmt.Handler{Env: b.env()}).ReleaseFor(osName, arch)
}
func (b *dashboard) loadReleases(done func()) {
	(&sysmgmt.Handler{Env: b.env()}).LoadReleases(done)
}
func (b *dashboard) promptAdminSelfUpdate(man adminManifest, st *widget.Label) {
	(&sysmgmt.Handler{Env: b.env()}).PromptAdminSelfUpdate(man, st)
}
func (b *dashboard) checkAdminUpdateOnLogin() {
	(&sysmgmt.Handler{Env: b.env()}).CheckAdminUpdateOnLogin()
}
func (b *dashboard) iamPage() fyne.CanvasObject {
	return (&adminiam.Handler{Env: b.env()}).Page()
}

func (b *dashboard) openBulkActionDialog(act bulkAction, targets []protocol.Device) {
	b.bulkHandler().OpenActionDialog(act, targets)
}
func (b *dashboard) bulkJobsPage() fyne.CanvasObject {
	return b.bulkHandler().JobsPage()
}
func (b *dashboard) buildBulkToolbar() (*fyne.Container, func()) {
	return b.bulkHandler().BuildToolbar()
}
