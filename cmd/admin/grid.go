package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

type cell struct {
	text       string
	sortValue  string
	importance widget.Importance
	action     func()
}

func value(text string) cell              { return cell{text: text} }
func action(text string, tap func()) cell { return cell{text: text, action: tap} }

type grid struct {
	*fyne.Container
	table *widget.Table
	empty *widget.Label
	rows  [][]cell
}

func newGrid(names []string, widths []float32, empty string) *grid {
	g := &grid{empty: widget.NewLabel(empty)}
	g.table = widget.NewTable(func() (int, int) { return len(g.rows), len(names) }, func() fyne.CanvasObject {
		label := widget.NewLabel("")
		label.Truncation = fyne.TextTruncateEllipsis
		button := widget.NewButton("", nil)
		button.Importance = widget.LowImportance
		return container.NewStack(label, button)
	}, func(id widget.TableCellID, obj fyne.CanvasObject) {
		item := g.rows[id.Row][id.Col]
		parts := obj.(*fyne.Container).Objects
		label, button := parts[0].(*widget.Label), parts[1].(*widget.Button)
		if item.action != nil {
			label.Hide()
			button.OnTapped = item.action
			button.SetText(item.text)
			button.Show()
			return
		}
		button.Hide()
		label.Importance = item.importance
		label.TextStyle.Bold = id.Col == 0
		label.SetText(item.text)
		label.Show()
		label.Refresh()
	})
	g.table.ShowHeaderRow = true
	g.table.CreateHeader = func() fyne.CanvasObject { return heading("") }
	g.table.UpdateHeader = func(id widget.TableCellID, o fyne.CanvasObject) { o.(*widget.Label).SetText(names[id.Col]) }
	for col, width := range widths {
		g.table.SetColumnWidth(col, width)
	}
	g.Container = container.NewStack(g.table, container.NewCenter(g.empty))
	g.empty.Hide()
	return g
}

func (g *grid) set(rows [][]cell) {
	g.rows = rows
	if len(rows) == 0 {
		g.empty.Show()
	} else {
		g.empty.Hide()
	}
	g.table.Refresh()
}

func primary(text string, icon fyne.Resource, tap func()) *widget.Button {
	btn := widget.NewButtonWithIcon(text, icon, tap)
	btn.Importance = widget.HighImportance
	return btn
}
