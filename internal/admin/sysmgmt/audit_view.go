package sysmgmt

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

func (b *Handler) auditPage(parent fyne.Window, deviceID int64) fyne.CanvasObject {
	if parent == nil {
		parent = b.Window
	}
	list := ui.NewRecordList([]string{"ID", "Time (UTC)", "Severity", "Category", "User", "Device", "Action", "Result", "Duration", "Trace ID"}, "No audit events found")
	status := widget.NewLabel("Ready")

	offset := 0
	var lastEvents []protocol.AuditEvent
	var load func()

	search := ui.NewSearch("Search all fields, metadata, hashes (or user:admin sev:ERROR -heartbeat meta:usb)", func(string) {
		offset = 0
		load()
	})

	catSel := widget.NewSelect(append([]string{"All categories"}, events.Categories()...), nil)
	catSel.SetSelected("All categories")
	sevSel := widget.NewSelect(append([]string{"All severities"}, events.Severities()...), nil)
	sevSel.SetSelected("All severities")
	resSel := widget.NewSelect([]string{"All results", "ok", "error", "denied", "failed", "timeout"}, nil)
	resSel.SetSelected("All results")

	timeRangeSel := widget.NewSelect([]string{"Any time", "Last 15m", "Last 1h", "Last 24h", "Last 7d", "Last 30d", "Custom"}, nil)
	timeRangeSel.SetSelected("Any time")

	errorsOnlyCheck := widget.NewCheck("Errors only", nil)

	userEntry := widget.NewEntry()
	userEntry.SetPlaceHolder("e.g. admin,alice")
	deviceEntry := widget.NewEntry()
	if deviceID > 0 {
		deviceEntry.SetText(strconv.FormatInt(deviceID, 10))
	} else {
		deviceEntry.SetPlaceHolder("ID, name, hostname, or IP")
	}
	actionEntry := widget.NewEntry()
	actionEntry.SetPlaceHolder("e.g. screen,usb,terminal")
	errEntry := widget.NewEntry()
	errEntry.SetPlaceHolder("Error message contains...")
	metaEntry := widget.NewEntry()
	metaEntry.SetPlaceHolder("Metadata JSON contains...")
	traceEntry := widget.NewEntry()
	traceEntry.SetPlaceHolder("Trace, Request, or Session ID")
	hashEntry := widget.NewEntry()
	hashEntry.SetPlaceHolder("SHA-256 record/prev hash")
	fromEntry := widget.NewEntry()
	fromEntry.SetPlaceHolder("YYYY-MM-DD HH:MM:SS (UTC)")
	toEntry := widget.NewEntry()
	toEntry.SetPlaceHolder("YYYY-MM-DD HH:MM:SS (UTC)")
	minMsEntry := widget.NewEntry()
	minMsEntry.SetPlaceHolder("Min ms (e.g. 500)")
	maxMsEntry := widget.NewEntry()
	maxMsEntry.SetPlaceHolder("Max ms")

	limitSel := widget.NewSelect([]string{"100", "300", "1000", "2500", "5000"}, nil)
	limitSel.SetSelected("300")
	sortSel := widget.NewSelect([]string{"Newest first", "Oldest first", "Slowest first", "Fastest first"}, nil)
	sortSel.SetSelected("Newest first")

	for _, e := range []*widget.Entry{userEntry, deviceEntry, actionEntry, errEntry, metaEntry, traceEntry, hashEntry, fromEntry, toEntry, minMsEntry, maxMsEntry} {
		e.OnSubmitted = func(string) {
			offset = 0
			load()
		}
	}

	suppressTimeSync := false
	timeRangeSel.OnChanged = func(val string) {
		if suppressTimeSync {
			return
		}
		now := time.Now().UTC()
		switch val {
		case "Any time":
			fromEntry.SetText("")
			toEntry.SetText("")
		case "Last 15m":
			fromEntry.SetText(now.Add(-15 * time.Minute).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 1h":
			fromEntry.SetText(now.Add(-1 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 24h":
			fromEntry.SetText(now.Add(-24 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 7d":
			fromEntry.SetText(now.Add(-7 * 24 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Last 30d":
			fromEntry.SetText(now.Add(-30 * 24 * time.Hour).Format("2006-01-02 15:04:05"))
			toEntry.SetText("")
		case "Custom":
			return
		}
		offset = 0
		load()
	}

	buildQuery := func() string {
		v := url.Values{}
		lim := limitSel.Selected
		if lim == "" {
			lim = "300"
		}
		v.Set("limit", lim)
		if offset > 0 {
			v.Set("offset", strconv.Itoa(offset))
		}
		if q := strings.TrimSpace(search.Text); q != "" {
			v.Set("q", q)
		}
		if dev := strings.TrimSpace(deviceEntry.Text); dev != "" {
			v.Set("device", dev)
		} else if deviceID > 0 {
			v.Set("device", strconv.FormatInt(deviceID, 10))
		}
		if u := strings.TrimSpace(userEntry.Text); u != "" {
			v.Set("username", u)
		}
		if act := strings.TrimSpace(actionEntry.Text); act != "" {
			v.Set("action", act)
		}
		if catSel.Selected != "" && catSel.Selected != "All categories" {
			v.Set("category", catSel.Selected)
		}
		if sevSel.Selected != "" && sevSel.Selected != "All severities" {
			v.Set("severity", sevSel.Selected)
		}
		if resSel.Selected != "" && resSel.Selected != "All results" {
			v.Set("result", resSel.Selected)
		}
		if errorsOnlyCheck.Checked {
			v.Set("errors_only", "true")
		}
		if e := strings.TrimSpace(errEntry.Text); e != "" {
			v.Set("error", e)
		}
		if m := strings.TrimSpace(metaEntry.Text); m != "" {
			v.Set("metadata", m)
		}
		if t := strings.TrimSpace(traceEntry.Text); t != "" {
			v.Set("trace_id", t)
		}
		if h := strings.TrimSpace(hashEntry.Text); h != "" {
			v.Set("hash", h)
		}
		if f := strings.TrimSpace(fromEntry.Text); f != "" {
			v.Set("from", f)
		}
		if to := strings.TrimSpace(toEntry.Text); to != "" {
			v.Set("to", to)
		}
		if mn := strings.TrimSpace(minMsEntry.Text); mn != "" {
			v.Set("min_duration_ms", mn)
		}
		if mx := strings.TrimSpace(maxMsEntry.Text); mx != "" {
			v.Set("max_duration_ms", mx)
		}
		switch sortSel.Selected {
		case "Oldest first":
			v.Set("sort", "id_asc")
		case "Slowest first":
			v.Set("sort", "duration_desc")
		case "Fastest first":
			v.Set("sort", "duration_asc")
		}
		return "/audit?" + v.Encode()
	}

	var prevBtn, nextBtn *widget.Button
	load = func() {
		path := buildQuery()
		var eventsList []protocol.AuditEvent
		b.Request("GET", path, nil, &eventsList, func() {
			lastEvents = eventsList
			list.Set(auditEventRows(parent, eventsList))
			if prevBtn != nil {
				if offset > 0 {
					prevBtn.Enable()
				} else {
					prevBtn.Disable()
				}
			}
			limN, _ := strconv.Atoi(limitSel.Selected)
			if limN <= 0 {
				limN = 300
			}
			if nextBtn != nil {
				if len(eventsList) >= limN {
					nextBtn.Enable()
				} else {
					nextBtn.Disable()
				}
			}
			status.SetText(fmt.Sprintf("%d audit records (offset %d) - Double-click any row to inspect full trace, metadata & SHA-256 hash", len(eventsList), offset))
		})
	}

	catSel.OnChanged = func(string) { offset = 0; load() }
	sevSel.OnChanged = func(string) { offset = 0; load() }
	resSel.OnChanged = func(string) { offset = 0; load() }
	limitSel.OnChanged = func(string) { offset = 0; load() }
	sortSel.OnChanged = func(string) { offset = 0; load() }
	errorsOnlyCheck.OnChanged = func(bool) { offset = 0; load() }

	resetAll := func() {
		search.SetText("")
		userEntry.SetText("")
		if deviceID > 0 {
			deviceEntry.SetText(strconv.FormatInt(deviceID, 10))
		} else {
			deviceEntry.SetText("")
		}
		actionEntry.SetText("")
		errEntry.SetText("")
		metaEntry.SetText("")
		traceEntry.SetText("")
		hashEntry.SetText("")
		fromEntry.SetText("")
		toEntry.SetText("")
		minMsEntry.SetText("")
		maxMsEntry.SetText("")
		suppressTimeSync = true
		timeRangeSel.SetSelected("Any time")
		suppressTimeSync = false
		catSel.SetSelected("All categories")
		sevSel.SetSelected("All severities")
		resSel.SetSelected("All results")
		errorsOnlyCheck.SetChecked(false)
		sortSel.SetSelected("Newest first")
		offset = 0
		load()
	}

	fieldBox := func(label string, obj fyne.CanvasObject) fyne.CanvasObject {
		lbl := widget.NewLabel(label)
		lbl.TextStyle = fyne.TextStyle{Bold: true}
		return container.NewVBox(lbl, obj)
	}

	advPanel := container.NewVBox(
		widget.NewSeparator(),
		container.NewGridWithColumns(4,
			fieldBox("User / Initiator", userEntry),
			fieldBox("Device (ID / Name / IP)", deviceEntry),
			fieldBox("Action", actionEntry),
			fieldBox("Result", resSel),
		),
		container.NewGridWithColumns(4,
			fieldBox("Error Contains", errEntry),
			fieldBox("Metadata Contains", metaEntry),
			fieldBox("Trace / Request / Session", traceEntry),
			fieldBox("SHA-256 Hash", hashEntry),
		),
		container.NewGridWithColumns(4,
			fieldBox("From (UTC)", fromEntry),
			fieldBox("To (UTC)", toEntry),
			fieldBox("Min Duration (ms)", minMsEntry),
			fieldBox("Max Duration (ms)", maxMsEntry),
		),
		container.NewHBox(
			widget.NewLabel("Limit:"), limitSel,
			widget.NewLabel("Sort:"), sortSel,
			layout.NewSpacer(),
			widget.NewButtonWithIcon("Reset Filters", theme.ContentClearIcon(), resetAll),
			ui.Primary("Apply Filters", theme.SearchIcon(), func() { offset = 0; load() }),
		),
	)
	advPanel.Hide()

	var toggleFiltersBtn *widget.Button
	toggleFiltersBtn = widget.NewButtonWithIcon("Filters", theme.SearchReplaceIcon(), func() {
		if advPanel.Visible() {
			advPanel.Hide()
			toggleFiltersBtn.SetText("Filters")
		} else {
			advPanel.Show()
			toggleFiltersBtn.SetText("Hide Filters")
		}
	})

	exportCSV, exportJSON := auditExportButtons(list, func() []protocol.AuditEvent { return lastEvents }, status)

	prevBtn = widget.NewButton("Prev", func() {
		limN, _ := strconv.Atoi(limitSel.Selected)
		if limN <= 0 {
			limN = 300
		}
		if offset >= limN {
			offset -= limN
		} else {
			offset = 0
		}
		load()
	})
	prevBtn.Disable()

	nextBtn = widget.NewButton("Next", func() {
		limN, _ := strconv.Atoi(limitSel.Selected)
		if limN <= 0 {
			limN = 300
		}
		offset += limN
		load()
	})
	nextBtn.Disable()

	leftFilters := container.NewHBox(
		timeRangeSel,
		catSel,
		sevSel,
		errorsOnlyCheck,
	)
	rightActions := container.NewHBox(
		toggleFiltersBtn,
		widget.NewButtonWithIcon("Clear", theme.ContentClearIcon(), resetAll),
		widget.NewButtonWithIcon("Refresh", theme.ViewRefreshIcon(), load),
	)
	bar := container.NewVBox(
		search,
		container.NewBorder(nil, nil, leftFilters, rightActions, nil),
		advPanel,
	)
	footer := container.NewBorder(nil, nil, status, container.NewHBox(prevBtn, nextBtn, exportCSV, exportJSON), nil)
	load()
	return container.NewPadded(container.NewBorder(bar, footer, nil, nil, list.Container))
}
