package ui

import (
	"image/color"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type Record struct {
	Key      string
	Cells    []Cell
	Activate func()
}
type RecordList struct {
	source     []Record
	query      string
	sortColumn int
	descending bool
	*fyne.Container
	List      *recordWidget
	Rows      []Record
	Selection Selection
	empty     *widget.Label
	Changed   func(string)
	Menu      func() []*fyne.MenuItem
	selecting bool
	cursor    int
}

func NewRecordList(headers []string, empty string) *RecordList {
	r := &RecordList{empty: widget.NewLabel(empty), cursor: -1, sortColumn: -1}
	r.List = &recordWidget{owner: r}
	r.List.ExtendBaseWidget(r.List)
	columns := func(header bool) *fyne.Container {
		row := container.NewGridWithColumns(len(headers))
		for col, name := range headers {
			if header {
				btn := widget.NewButton(name, func() {
					if r.sortColumn == col {
						r.descending = !r.descending
					} else {
						r.sortColumn = col
						r.descending = false
					}
					r.rebuild()
				})
				btn.Alignment = widget.ButtonAlignLeading
				btn.Importance = widget.LowImportance
				row.Add(btn)
				continue
			}
			label := widget.NewLabel(name)
			label.Truncation = fyne.TextTruncateEllipsis
			label.TextStyle.Bold = header
			row.Add(label)
		}
		return row
	}
	r.List.Length = func() int { return len(r.Rows) }
	r.List.CreateItem = func() fyne.CanvasObject {
		row := &recordRow{
			owner:      r,
			fields:     columns(false),
			background: canvas.NewRectangle(color.Transparent),
			accent:     canvas.NewRectangle(color.Transparent),
		}
		row.ExtendBaseWidget(row)
		return row
	}
	r.List.UpdateItem = func(index int, obj fyne.CanvasObject) {
		row := obj.(*recordRow)
		row.index = index
		wantBg := color.Color(color.Transparent)
		wantAccent := color.Color(color.Transparent)
		if r.Selection.Keys[r.Rows[index].Key] {
			wantBg = theme.Color(theme.ColorNameSelection)
			wantAccent = theme.Color(theme.ColorNamePrimary)
		}
		if row.background.FillColor != wantBg {
			row.background.FillColor = wantBg
			row.background.Refresh()
		}
		if row.accent.FillColor != wantAccent {
			row.accent.FillColor = wantAccent
			row.accent.Refresh()
		}
		for col, c := range r.Rows[index].Cells {
			label := row.fields.Objects[col].(*widget.Label)
			wantBold := col == 0
			if label.Importance != c.Importance || label.TextStyle.Bold != wantBold || label.Text != c.Text {
				label.Importance = c.Importance
				label.TextStyle.Bold = wantBold
				label.SetText(c.Text)
			}
		}
	}
	r.List.OnSelected = func(index int) {
		if !r.selecting {
			r.selectRow(index, 0)
		}

		r.selecting = true
		r.List.UnselectAll()
		r.selecting = false
	}
	clearBg := newEmptyTapTarget(func() {
		if len(r.Selection.Keys) == 0 {
			return
		}
		r.Selection.Keys = nil
		r.cursor = -1
		r.List.UnselectAll()
		r.List.Refresh()
		if r.Changed != nil {
			r.Changed("")
		}
	})
	headerBar := container.New(zeroMinWidthLayout{}, columns(true))
	r.Container = container.NewBorder(container.NewVBox(headerBar, widget.NewSeparator()), nil, nil, nil, container.NewStack(clearBg, r.List, container.NewCenter(r.empty)))
	return r
}
func (r *RecordList) Keys() []string {
	keys := make([]string, len(r.Rows))
	for i, row := range r.Rows {
		keys[i] = row.Key
	}
	return keys
}
func (r *RecordList) selectRow(index int, modifier fyne.KeyModifier) {
	if index < 0 || index >= len(r.Rows) {
		return
	}
	row := r.Rows[index]
	r.Selection.Apply(r.Keys(), row.Key, modifier&(fyne.KeyModifierControl|fyne.KeyModifierSuper) != 0, modifier&fyne.KeyModifierShift != 0)
	r.cursor = index
	r.selecting = true
	r.List.UnselectAll()
	r.selecting = false
	r.List.Refresh()
	if r.Changed != nil {
		r.Changed(row.Key)
	}
}
func (r *RecordList) Activate() {
	if r.cursor >= 0 && r.cursor < len(r.Rows) && r.Rows[r.cursor].Activate != nil {
		r.Rows[r.cursor].Activate()
	}
}
func (r *RecordList) applyRows(rows []Record) {
	cursor := ""
	if r.cursor >= 0 && r.cursor < len(r.Rows) {
		cursor = r.Rows[r.cursor].Key
	}
	r.Rows = rows
	r.Selection.Retain(r.SourceKeys())
	newCursor := -1
	for index, row := range rows {
		if row.Key == cursor {
			newCursor = index
			break
		}
	}
	r.cursor = newCursor
	r.selecting = true
	if newCursor >= 0 {
		r.List.Select(newCursor)
	} else {
		r.List.UnselectAll()
	}
	r.selecting = false
	if len(rows) == 0 {
		r.empty.Show()
	} else {
		r.empty.Hide()
	}
	r.List.Refresh()
}

func (r *RecordList) SourceKeys() []string {
	keys := make([]string, len(r.source))
	for i, row := range r.source {
		keys[i] = row.Key
	}
	return keys
}
func (r *RecordList) Set(rows []Record)   { r.source = rows; r.rebuild() }
func (r *RecordList) Filter(query string) { r.query = query; r.rebuild() }
func (r *RecordList) rebuild() {
	rows := make([]Record, 0, len(r.source))
	for _, row := range r.source {
		values := make([]string, len(row.Cells))
		for i, Cell := range row.Cells {
			values[i] = Cell.Text
		}
		if Matches(r.query, values...) {
			rows = append(rows, row)
		}
	}
	if r.sortColumn >= 0 {
		col := r.sortColumn
		sort.SliceStable(rows, func(i, j int) bool {
			left, right := rows[i].Cells[col].Text, rows[j].Cells[col].Text
			if value := rows[i].Cells[col].SortValue; value != "" {
				left = value
			}
			if value := rows[j].Cells[col].SortValue; value != "" {
				right = value
			}
			comparison := strings.Compare(strings.ToLower(left), strings.ToLower(right))
			if r.descending {
				return comparison > 0
			}
			return comparison < 0
		})
	}
	r.applyRows(rows)
}
func (r *RecordList) Focus(key string) {
	for index, row := range r.Rows {
		if row.Key != key {
			continue
		}
		if !r.Selection.Keys[key] {
			r.Selection.Apply(r.Keys(), key, false, false)
		}
		r.cursor = index
		r.selecting = true
		r.List.Select(index)
		r.selecting = false
		r.List.Refresh()
		return
	}
}
