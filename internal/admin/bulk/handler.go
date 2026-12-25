package bulk

import (
	"fyne.io/fyne/v2"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

type Handler struct {
	*state.Env
	Engine *Engine
}

func (b *Handler) OpenActionDialog(act Action, targets []protocol.Device) {
	b.openBulkActionDialog(act, targets)
}
func (b *Handler) OpenJobMonitor(job *Job) {
	b.openBulkJobMonitor(job)
}
func (b *Handler) BuildToolbar() (*fyne.Container, func()) {
	return b.buildBulkToolbar()
}

func platform(osName string) string { return ui.FormatOS(osName) }
func size(n uint64) string          { return ui.FormatBytes(n) }
