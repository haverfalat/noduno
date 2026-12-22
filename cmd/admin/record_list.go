package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"image/color"
	"sort"
	"strings"
)

type record struct {
	key      string
	cells    []cell
	activate func()
}
type recordList struct {
	source     []record
	query      string
	sortColumn int
	descending bool
	*fyne.Container
	list      *recordWidget
	rows      []record
	selection selection
	empty     *widget.Label
	changed   func(string)
	menu      func() []*fyne.MenuItem
	selecting bool
	cursor    int
}
type recordWidget struct {
	widget.List
	owner *recordList
}

func (l *recordWidget) Tapped(*fyne.PointEvent) {
	if l.owner == nil || len(l.owner.selection.keys) == 0 {
		return
	}
	l.owner.selection.keys = nil
	l.owner.cursor = -1
	l.UnselectAll()
	l.Refresh()
	if l.owner.changed != nil {
		l.owner.changed("")
	}
}

func (l *recordWidget) TypedKey(event *fyne.KeyEvent) {
	if event.Name == fyne.KeyReturn || event.Name == fyne.KeyEnter {
		l.owner.activate()
		return
	}
	if event.Name == fyne.KeyEscape {
		l.owner.selection.keys = nil
		l.Refresh()
		return
	}
	l.List.TypedKey(event)
}
func (l *recordWidget) TypedShortcut(shortcut fyne.Shortcut) {
	if _, ok := shortcut.(*fyne.ShortcutSelectAll); ok {
		l.owner.selection.keys = map[string]bool{}
		for _, row := range l.owner.rows {
			l.owner.selection.keys[row.key] = true
		}
		l.Refresh()
	}
}

type recordRow struct {
	widget.BaseWidget
	fields       *fyne.Container
	background   *canvas.Rectangle
	accent       *canvas.Rectangle
	owner        *recordList
	index        int
	modifier     fyne.KeyModifier
	mouseHandled bool
}

func (r *recordRow) CreateRenderer() fyne.WidgetRenderer {
	r.accent.SetMinSize(fyne.NewSize(3, 1))
	return widget.NewSimpleRenderer(container.NewStack(r.background, container.NewBorder(nil, nil, r.accent, nil, r.fields)))
}

type emptyTapTarget struct {
	widget.BaseWidget
	onTap func()
}

func newEmptyTapTarget(onTap func()) *emptyTapTarget {
	e := &emptyTapTarget{onTap: onTap}
	e.ExtendBaseWidget(e)
	return e
}

func (e *emptyTapTarget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (e *emptyTapTarget) Tapped(*fyne.PointEvent) {
	if e.onTap != nil {
		e.onTap()
	}
}
func (r *recordRow) MouseDown(event *desktop.MouseEvent) {
	r.modifier = event.Modifier
	if event.Button == desktop.MouseButtonPrimary {
		r.mouseHandled = true
		if c := fyne.CurrentApp().Driver().CanvasForObject(r); c != nil {
			c.Focus(r.owner.list)
		}
		r.owner.selectRow(r.index, event.Modifier)
	}
}
func (r *recordRow) MouseUp(*desktop.MouseEvent) {}
func (r *recordRow) Tapped(*fyne.PointEvent) {
	if r.mouseHandled {
		r.mouseHandled = false
		r.modifier = 0
		return
	}
	if c := fyne.CurrentApp().Driver().CanvasForObject(r); c != nil {
		c.Focus(r.owner.list)
	}
	r.owner.selectRow(r.index, r.modifier)
	r.modifier = 0
}
func (r *recordRow) DoubleTapped(*fyne.PointEvent) {
	r.mouseHandled = false
	r.owner.selectRow(r.index, 0)
	r.owner.activate()
}
func (r *recordRow) TappedSecondary(event *fyne.PointEvent) {
	if !r.owner.selection.keys[r.owner.rows[r.index].key] {
		r.owner.selectRow(r.index, 0)
	}
	r.owner.cursor = r.index
	if r.owner.changed != nil {
		r.owner.changed(r.owner.rows[r.index].key)
	}
	var items []*fyne.MenuItem
	if r.owner.menu != nil {
		items = append(items, r.owner.menu()...)
	}
	if r.index >= 0 && r.index < len(r.owner.rows) {
		row := r.owner.rows[r.index]
		copyRow := fyne.NewMenuItem("Copy row", func() {
			var parts []string
			for _, c := range row.cells {
				if c.text != "" {
					parts = append(parts, c.text)
				}
			}
			fyne.CurrentApp().Clipboard().SetContent(strings.Join(parts, "\t"))
		})
		if len(items) > 0 {
			items = append(items, fyne.NewMenuItemSeparator())
		}
		items = append(items, copyRow)
	}
	if len(items) == 0 {
		return
	}
	position := fyne.CurrentApp().Driver().AbsolutePositionForObject(r).Add(event.Position)
	widget.NewPopUpMenu(fyne.NewMenu("", items...), fyne.CurrentApp().Driver().CanvasForObject(r)).ShowAtPosition(position)
}
type zeroMinWidthLayout struct{}

func (zeroMinWidthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objects {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (zeroMinWidthLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var h float32
	for _, o := range objects {
		if mh := o.MinSize().Height; mh > h {
			h = mh
		}
	}
	return fyne.NewSize(0, h)
}

func newRecordList(headers []string, empty string) *recordList {
	r := &recordList{empty: widget.NewLabel(empty), cursor: -1, sortColumn: -1}
	r.list = &recordWidget{owner: r}
	r.list.ExtendBaseWidget(r.list)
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
	r.list.Length = func() int { return len(r.rows) }
	r.list.CreateItem = func() fyne.CanvasObject {
		row := &recordRow{
			owner:      r,
			fields:     columns(false),
			background: canvas.NewRectangle(color.Transparent),
			accent:     canvas.NewRectangle(color.Transparent),
		}
		row.ExtendBaseWidget(row)
		return row
	}
	r.list.UpdateItem = func(index int, obj fyne.CanvasObject) {
		row := obj.(*recordRow)
		row.index = index
		wantBg := color.Color(color.Transparent)
		wantAccent := color.Color(color.Transparent)
		if r.selection.keys[r.rows[index].key] {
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
		for col, c := range r.rows[index].cells {
			label := row.fields.Objects[col].(*widget.Label)
			wantBold := col == 0
			if label.Importance != c.importance || label.TextStyle.Bold != wantBold || label.Text != c.text {
				label.Importance = c.importance
				label.TextStyle.Bold = wantBold
				label.SetText(c.text)
			}
		}
	}
	r.list.OnSelected = func(index int) {
		if !r.selecting {
			r.selectRow(index, 0)
		}
		// Immediately clear widget.List's internal selection so Fyne never paints
		// a ghost selection box on row 0 or fights our custom multi-selection highlight.
		r.selecting = true
		r.list.UnselectAll()
		r.selecting = false
	}
	clearBg := newEmptyTapTarget(func() {
		if len(r.selection.keys) == 0 {
			return
		}
		r.selection.keys = nil
		r.cursor = -1
		r.list.UnselectAll()
		r.list.Refresh()
		if r.changed != nil {
			r.changed("")
		}
	})
	headerBar := container.New(zeroMinWidthLayout{}, columns(true))
	r.Container = container.NewBorder(container.NewVBox(headerBar, widget.NewSeparator()), nil, nil, nil, container.NewStack(clearBg, r.list, container.NewCenter(r.empty)))
	return r
}
func (r *recordList) keys() []string {
	keys := make([]string, len(r.rows))
	for i, row := range r.rows {
		keys[i] = row.key
	}
	return keys
}
func (r *recordList) selectRow(index int, modifier fyne.KeyModifier) {
	if index < 0 || index >= len(r.rows) {
		return
	}
	row := r.rows[index]
	r.selection.apply(r.keys(), row.key, modifier&(fyne.KeyModifierControl|fyne.KeyModifierSuper) != 0, modifier&fyne.KeyModifierShift != 0)
	r.cursor = index
	r.selecting = true
	r.list.UnselectAll()
	r.selecting = false
	r.list.Refresh()
	if r.changed != nil {
		r.changed(row.key)
	}
}
func (r *recordList) activate() {
	if r.cursor >= 0 && r.cursor < len(r.rows) && r.rows[r.cursor].activate != nil {
		r.rows[r.cursor].activate()
	}
}
func (r *recordList) applyRows(rows []record) {
	cursor := ""
	if r.cursor >= 0 && r.cursor < len(r.rows) {
		cursor = r.rows[r.cursor].key
	}
	r.rows = rows
	r.selection.retain(r.sourceKeys())
	newCursor := -1
	for index, row := range rows {
		if row.key == cursor {
			newCursor = index
			break
		}
	}
	r.cursor = newCursor
	r.selecting = true
	if newCursor >= 0 {
		r.list.Select(newCursor)
	} else {
		r.list.UnselectAll()
	}
	r.selecting = false
	if len(rows) == 0 {
		r.empty.Show()
	} else {
		r.empty.Hide()
	}
	r.list.Refresh()
}

func (r *recordList) sourceKeys() []string {
	keys := make([]string, len(r.source))
	for i, row := range r.source {
		keys[i] = row.key
	}
	return keys
}
func (r *recordList) set(rows []record)   { r.source = rows; r.rebuild() }
func (r *recordList) filter(query string) { r.query = query; r.rebuild() }
func (r *recordList) rebuild() {
	rows := make([]record, 0, len(r.source))
	for _, row := range r.source {
		values := make([]string, len(row.cells))
		for i, cell := range row.cells {
			values[i] = cell.text
		}
		if matches(r.query, values...) {
			rows = append(rows, row)
		}
	}
	if r.sortColumn >= 0 {
		col := r.sortColumn
		sort.SliceStable(rows, func(i, j int) bool {
			left, right := rows[i].cells[col].text, rows[j].cells[col].text
			if value := rows[i].cells[col].sortValue; value != "" {
				left = value
			}
			if value := rows[j].cells[col].sortValue; value != "" {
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
func (r *recordList) focus(key string) {
	for index, row := range r.rows {
		if row.key != key {
			continue
		}
		if !r.selection.keys[key] {
			r.selection.apply(r.keys(), key, false, false)
		}
		r.cursor = index
		r.selecting = true
		r.list.Select(index)
		r.selecting = false
		r.list.Refresh()
		return
	}
}
