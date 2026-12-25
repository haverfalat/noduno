package sysmgmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/protocol"
)

func inspectAuditEvent(parent fyne.Window, e protocol.AuditEvent) {
	localTime := "Unavailable"
	if t, err := time.Parse("2006-01-02 15:04:05", e.At); err == nil {
		localTime = t.UTC().Local().Format("2006-01-02 15:04:05 MST")
	}
	var prettyMeta bytes.Buffer
	metaStr := e.Metadata
	if metaStr == "" {
		metaStr = "{}"
	}
	if json.Indent(&prettyMeta, []byte(metaStr), "", "  ") == nil {
		metaStr = prettyMeta.String()
	}
	rawJSON, _ := json.MarshalIndent(e, "", "  ")
	errField := e.Error
	if errField == "" {
		errField = "(none)"
	}
	detail := widget.NewMultiLineEntry()
	detail.SetMinRowsVisible(14)
	detail.SetText(fmt.Sprintf(
		"Event ID:        %d\nTimestamp (UTC): %s\nTimestamp (Loc): %s\nCategory:        %s\nSeverity:        %s\nInitiator:       %s\nTarget Device:   %d\nAction:          %s\nResult:          %s\nError:           %s\nDuration (ms):   %d\nRequest ID:      %s\nTrace ID:        %s\nSession ID:      %s\nSHA-256 Hash:    %s\n\nMetadata (complete):\n%s\n\nRaw Event Record (JSON):\n%s",
		e.ID, e.At, localTime, e.Category, e.Severity, e.Username, e.Device, e.Action, e.Result, errField,
		e.DurationMs, e.RequestID, e.TraceID, e.Session, e.RecordHash, metaStr, string(rawJSON),
	))
	copyJSON := widget.NewButtonWithIcon("Copy Full Event JSON", theme.ContentCopyIcon(), func() {
		fyne.CurrentApp().Clipboard().SetContent(string(rawJSON))
	})
	body := container.NewBorder(container.NewHBox(ui.Heading(fmt.Sprintf("Audit Event #%d, %s", e.ID, e.Action)), layout.NewSpacer(), copyJSON), nil, nil, nil, detail)

	dlg := dialog.NewCustom(fmt.Sprintf("Audit Event #%d", e.ID), "Close", body, parent)
	ui.FitDialog(dlg, parent, 740, 520)
	dlg.Show()
}

func auditEventRows(parent fyne.Window, eventsList []protocol.AuditEvent) []ui.Record {
	var rows []ui.Record
	for _, ev := range eventsList {
		e := ev
		resCell := ui.Value(e.Result)
		if e.Result != "ok" {
			resCell.Importance = widget.DangerImportance
		}
		sevCell := ui.Value(e.Severity)
		if e.Severity == "WARN" {
			sevCell.Importance = widget.WarningImportance
		} else if e.Severity == "ERROR" || e.Severity == "CRITICAL" {
			sevCell.Importance = widget.DangerImportance
		}
		tid := e.TraceID
		if len(tid) > 10 {
			tid = tid[:10] + "â€¦"
		}
		dur := fmt.Sprintf("%d ms", e.DurationMs)
		rows = append(rows, ui.Record{
			Key: fmt.Sprint(e.ID),
			Cells: []ui.Cell{
				ui.Value(strconv.FormatInt(e.ID, 10)),
				ui.Value(e.At),
				sevCell,
				ui.Value(e.Category),
				ui.Value(e.Username),
				ui.Value(strconv.FormatInt(e.Device, 10)),
				ui.Value(e.Action),
				resCell,
				ui.Value(dur),
				ui.Value(tid),
			},
			Activate: func() { inspectAuditEvent(parent, e) },
		})
	}
	return rows
}
