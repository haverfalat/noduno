package sysmgmt

import (
	"encoding/json"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func auditExportButtons(list *ui.RecordList, events func() []protocol.AuditEvent, status *widget.Label) (*widget.Button, *widget.Button) {
	exportCSV := widget.NewButton("Copy CSV", func() {
		var lines []string
		lines = append(lines, "ID,Time,Severity,Category,User,Device,Action,Result,Duration,TraceID")
		for _, r := range list.Rows {
			var cols []string
			for _, c := range r.Cells {
				cols = append(cols, strings.ReplaceAll(c.Text, ",", ";"))
			}
			lines = append(lines, strings.Join(cols, ","))
		}
		fyne.CurrentApp().Clipboard().SetContent(strings.Join(lines, "\n"))
		status.SetText("Audit CSV copied to clipboard")
	})

	exportJSON := widget.NewButton("Copy JSON", func() {
		lastEvents := events()
		raw, _ := json.MarshalIndent(lastEvents, "", "  ")
		fyne.CurrentApp().Clipboard().SetContent(string(raw))
		status.SetText(fmt.Sprintf("Copied %d audit events as JSON", len(lastEvents)))
	})
	return exportCSV, exportJSON
}
