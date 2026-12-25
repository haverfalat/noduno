package admin

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	adminfiles "noduno/internal/admin/files"
	adminplatform "noduno/internal/admin/platform"
	"noduno/internal/admin/ui"
)

type adminManifest = adminplatform.AdminManifest

func browserServer() string            { return adminplatform.BrowserServer() }
func maximizeWindow(w fyne.Window)     { adminplatform.MaximizeWindow(w) }
func isAdminInstalled() bool           { return adminplatform.IsAdminInstalled() }
func installAdminApp() (string, error) { return adminplatform.InstallAdminApp() }
func uninstallAdminApp() error         { return adminplatform.UninstallAdminApp() }
func launchInstalledAdmin() error      { return adminplatform.LaunchInstalledAdmin() }

var appIcon = ui.AppIcon

type scrollNav = ui.ScrollNav
type cell = ui.Cell
type grid = ui.Grid
type notificationCenter = ui.NotificationCenter
type bgTaskManager = ui.BgTaskManager
type record = ui.Record
type recordList = ui.RecordList

const (
	densityUltra       = ui.DensityUltra
	densityCompact     = ui.DensityCompact
	densityComfortable = ui.DensityComfortable
	themeSystem        = ui.ThemeSystem
	themeDark          = ui.ThemeDark
	themeLight         = ui.ThemeLight
)

func setNativeDockIcon()                                 { ui.SetNativeDockIcon() }
func loadAppearance(a fyne.App) (string, string)         { return ui.LoadAppearance(a) }
func applyAppearance(a fyne.App, d, m string)            { ui.ApplyAppearance(a, d, m) }
func matches(query string, values ...string) bool        { return ui.Matches(query, values...) }
func newSearch(ph string, cb func(string)) *widget.Entry { return ui.NewSearch(ph, cb) }
func newScrollNav() *scrollNav                           { return ui.NewScrollNav() }
func value(text string) cell                             { return ui.Value(text) }
func action(text string, tap func()) cell                { return ui.Action(text, tap) }
func newGrid(names []string, widths []float32, empty string) *grid {
	return ui.NewGrid(names, widths, empty)
}
func primary(text string, icon fyne.Resource, tap func()) *widget.Button {
	return ui.Primary(text, icon, tap)
}
func metricGaugeCard(title string, icon fyne.Resource, pct float64, val, sub string) fyne.CanvasObject {
	return ui.MetricGaugeCard(title, icon, pct, val, sub)
}
func statusChip(icon fyne.Resource, text string, bg color.NRGBA) fyne.CanvasObject {
	return ui.StatusChip(icon, text, bg)
}
func newNotificationCenter() *notificationCenter { return ui.NewNotificationCenter() }
func showShortcutsDialog(parent fyne.Window)     { ui.ShowShortcutsDialog(parent) }
func newBgTaskManager() *bgTaskManager           { return ui.NewBgTaskManager() }
func newRecordList(headers []string, empty string) *recordList {
	return ui.NewRecordList(headers, empty)
}
func fitDialog(dlg dialog.Dialog, parent fyne.Window, w, h float32) { ui.FitDialog(dlg, parent, w, h) }
func platform(osName string) string                                 { return ui.FormatOS(osName) }
func connection(online bool) cell                                   { return ui.ConnectionCell(online) }
func size(n uint64) string                                          { return ui.FormatBytes(n) }
func transferSize(bytes int64) string                               { return adminfiles.TransferSize(bytes) }
