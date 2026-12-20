package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// scrollNav is a scrollable left-sidebar navigation container that mirrors AppTabs'
// selection API without ever collapsing tabs into a 3-dot overflow menu.
type scrollNav struct {
	widget.BaseWidget
	Items      []*container.TabItem
	OnSelected func(*container.TabItem)

	navBox   *fyne.Container
	navBtns  map[*container.TabItem]*widget.Button
	body     *fyne.Container
	root     *fyne.Container
	selected int
}

func newScrollNav() *scrollNav {
	n := &scrollNav{
		navBox:   container.NewVBox(),
		navBtns:  make(map[*container.TabItem]*widget.Button),
		body:     container.NewStack(),
		selected: -1,
	}
	scroll := container.NewVScroll(container.NewPadded(n.navBox))
	scroll.SetMinSize(fyne.NewSize(195, 200))
	sidebar := container.NewBorder(nil, nil, nil, widget.NewSeparator(), scroll)
	n.root = container.NewBorder(nil, nil, sidebar, nil, n.body)
	n.ExtendBaseWidget(n)
	return n
}

func (n *scrollNav) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(n.root)
}

func (n *scrollNav) Section(title string) {
	if len(n.navBox.Objects) > 0 {
		n.navBox.Add(widget.NewSeparator())
	}
	lbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	n.navBox.Add(lbl)
}

func (n *scrollNav) Append(item *container.TabItem) {
	if item == nil {
		return
	}
	n.Items = append(n.Items, item)
	btn := widget.NewButtonWithIcon(item.Text, item.Icon, func() {
		n.Select(item)
	})
	btn.Alignment = widget.ButtonAlignLeading
	btn.Importance = widget.LowImportance
	n.navBtns[item] = btn
	n.navBox.Add(btn)
	if n.selected == -1 {
		n.SelectIndex(0)
	}
}

func (n *scrollNav) SelectedIndex() int {
	return n.selected
}

func (n *scrollNav) Selected() *container.TabItem {
	if n.selected < 0 || n.selected >= len(n.Items) {
		return nil
	}
	return n.Items[n.selected]
}

func (n *scrollNav) Select(item *container.TabItem) {
	for i, it := range n.Items {
		if it == item {
			n.SelectIndex(i)
			return
		}
	}
}

func (n *scrollNav) SelectIndex(idx int) {
	if idx < 0 || idx >= len(n.Items) {
		return
	}
	n.selected = idx
	cur := n.Items[idx]
	for item, btn := range n.navBtns {
		if item == cur {
			btn.Importance = widget.HighImportance
		} else {
			btn.Importance = widget.LowImportance
		}
		btn.Refresh()
	}
	if n.OnSelected != nil {
		n.OnSelected(cur)
	}
	if cur.Content != nil {
		n.body.Objects = []fyne.CanvasObject{cur.Content}
	} else {
		n.body.Objects = nil
	}
	n.body.Refresh()
}

func (n *scrollNav) Refresh() {
	if cur := n.Selected(); cur != nil && cur.Content != nil {
		n.body.Objects = []fyne.CanvasObject{cur.Content}
		n.body.Refresh()
	}
	n.BaseWidget.Refresh()
}
