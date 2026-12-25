package ui

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type recordWidget struct {
	widget.List
	owner *RecordList
}

func (l *recordWidget) Tapped(*fyne.PointEvent) {
	if l.owner != nil {
		l.owner.ClearSelection()
	}
}

func (l *recordWidget) TypedKey(event *fyne.KeyEvent) {
	if event.Name == fyne.KeyReturn || event.Name == fyne.KeyEnter {
		l.owner.Activate()
		return
	}
	if event.Name == fyne.KeyEscape {
		l.owner.ClearSelection()
		return
	}
	l.List.TypedKey(event)
}
func (l *recordWidget) TypedShortcut(shortcut fyne.Shortcut) {
	if _, ok := shortcut.(*fyne.ShortcutSelectAll); ok {
		l.owner.Selection.Keys = map[string]bool{}
		for _, row := range l.owner.Rows {
			l.owner.Selection.Keys[row.Key] = true
		}
		l.Refresh()
		if l.owner.Changed != nil && len(l.owner.Rows) > 0 {
			l.owner.Changed(l.owner.Rows[0].Key)
		}
	}
}

type recordRow struct {
	widget.BaseWidget
	fields       *fyne.Container
	background   *canvas.Rectangle
	accent       *canvas.Rectangle
	owner        *RecordList
	index        int
	hovered      bool
	modifier     fyne.KeyModifier
	mouseHandled bool
}

func (r *recordRow) syncVisuals() {
	selected := r.index >= 0 && r.index < len(r.owner.Rows) && r.owner.Selection.Keys[r.owner.Rows[r.index].Key]
	wantBg := color.Color(color.Transparent)
	wantAccent := color.Color(color.Transparent)
	if selected {
		wantBg = ThemeColor(theme.ColorNameSelection)
		wantAccent = ThemeColor(theme.ColorNamePrimary)
	} else if r.hovered {
		wantBg = ThemeColor(theme.ColorNameHover)
	}
	if r.background.FillColor != wantBg {
		r.background.FillColor = wantBg
		r.background.Refresh()
	}
	if r.accent.FillColor != wantAccent {
		r.accent.FillColor = wantAccent
		r.accent.Refresh()
	}
}

func (r *recordRow) MouseIn(*desktop.MouseEvent)    { r.hovered = true; r.syncVisuals() }
func (r *recordRow) MouseMoved(*desktop.MouseEvent) {}
func (r *recordRow) MouseOut()                      { r.hovered = false; r.syncVisuals() }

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
			c.Focus(r.owner.List)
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
		c.Focus(r.owner.List)
	}
	r.owner.selectRow(r.index, r.modifier)
	r.modifier = 0
}
func (r *recordRow) DoubleTapped(*fyne.PointEvent) {
	r.mouseHandled = false
	r.owner.selectRow(r.index, 0)
	r.owner.Activate()
}
func (r *recordRow) TappedSecondary(event *fyne.PointEvent) {
	if !r.owner.Selection.Keys[r.owner.Rows[r.index].Key] {
		r.owner.selectRow(r.index, 0)
	}
	r.owner.cursor = r.index
	if r.owner.Changed != nil {
		r.owner.Changed(r.owner.Rows[r.index].Key)
	}
	var items []*fyne.MenuItem
	if r.owner.Menu != nil {
		items = append(items, r.owner.Menu()...)
	}
	if r.index >= 0 && r.index < len(r.owner.Rows) {
		row := r.owner.Rows[r.index]
		copyRow := fyne.NewMenuItem("Copy row", func() {
			var parts []string
			for _, c := range row.Cells {
				if c.Text != "" {
					parts = append(parts, c.Text)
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
