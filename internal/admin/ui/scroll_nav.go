package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type ScrollNav struct {
	widget.BaseWidget
	Items      []*container.TabItem
	OnSelected func(*container.TabItem)

	navBox    *fyne.Container
	navBtns   map[*container.TabItem]*widget.Button
	body      *fyne.Container
	root      *fyne.Container
	sidebar   fyne.CanvasObject
	mobileBar fyne.CanvasObject
	menuBtn   *widget.Button
	parent    fyne.Window
	compact   bool
	selected  int
}

func NewScrollNav() *ScrollNav {
	n := &ScrollNav{
		navBox:   container.NewVBox(),
		navBtns:  make(map[*container.TabItem]*widget.Button),
		body:     container.NewStack(),
		selected: -1,
	}
	scroll := container.NewVScroll(container.NewPadded(n.navBox))
	scroll.SetMinSize(fyne.NewSize(188, 200))
	n.sidebar = container.NewBorder(nil, nil, nil, widget.NewSeparator(), scroll)

	n.menuBtn = widget.NewButtonWithIcon("Sections", theme.MenuIcon(), n.showPicker)
	n.menuBtn.Alignment = widget.ButtonAlignLeading
	n.mobileBar = container.NewVBox(n.menuBtn, widget.NewSeparator())
	n.mobileBar.Hide()

	n.root = container.NewBorder(n.mobileBar, nil, n.sidebar, nil, n.body)
	n.ExtendBaseWidget(n)
	return n
}

func (n *ScrollNav) SetCompact(compact bool, parent fyne.Window) {
	n.compact = compact
	n.parent = parent
	if compact {
		n.sidebar.Hide()
		n.mobileBar.Show()
	} else {
		n.mobileBar.Hide()
		n.sidebar.Show()
	}
	n.syncMenuLabel()
	n.root.Refresh()
}

func (n *ScrollNav) syncMenuLabel() {
	if n.menuBtn == nil {
		return
	}
	if cur := n.Selected(); cur != nil {
		n.menuBtn.SetText(cur.Text)
	}
}

func (n *ScrollNav) showPicker() {
	parent := n.parent
	if parent == nil {
		return
	}
	list := container.NewVBox()
	var dlg dialog.Dialog
	for i, it := range n.Items {
		idx := i
		item := it
		b := widget.NewButtonWithIcon(item.Text, item.Icon, func() {
			n.SelectIndex(idx)
			if dlg != nil {
				dlg.Hide()
			}
		})
		b.Alignment = widget.ButtonAlignLeading
		if idx == n.selected {
			b.Importance = widget.HighImportance
		} else {
			b.Importance = widget.LowImportance
		}
		list.Add(b)
	}
	dlg = dialog.NewCustom("Sections", "Close", container.NewVScroll(list), parent)
	FitDialog(dlg, parent, 420, 520)
	dlg.Show()
}

func (n *ScrollNav) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(n.root)
}

func (n *ScrollNav) Section(title string) {
	if len(n.navBox.Objects) > 0 {
		n.navBox.Add(widget.NewSeparator())
	}
	lbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	n.navBox.Add(lbl)
}

func (n *ScrollNav) Append(item *container.TabItem) {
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

func (n *ScrollNav) SelectedIndex() int {
	return n.selected
}

func (n *ScrollNav) Selected() *container.TabItem {
	if n.selected < 0 || n.selected >= len(n.Items) {
		return nil
	}
	return n.Items[n.selected]
}

func (n *ScrollNav) Select(item *container.TabItem) {
	for i, it := range n.Items {
		if it == item {
			n.SelectIndex(i)
			return
		}
	}
}

func (n *ScrollNav) Refresh() {
	if cur := n.Selected(); cur != nil && cur.Content != nil {
		if len(n.body.Objects) != 1 || n.body.Objects[0] != cur.Content {
			n.body.Objects = []fyne.CanvasObject{cur.Content}
			n.body.Refresh()
		}
	}
	n.BaseWidget.Refresh()
}

func (n *ScrollNav) SelectIndex(idx int) {
	if idx < 0 || idx >= len(n.Items) {
		return
	}
	n.selected = idx
	item := n.Items[idx]
	if n.OnSelected != nil {
		n.OnSelected(item)
	}
	for it, btn := range n.navBtns {
		if it == item {
			btn.Importance = widget.HighImportance
		} else {
			btn.Importance = widget.LowImportance
		}
		btn.Refresh()
	}
	n.syncMenuLabel()
	n.body.Objects = []fyne.CanvasObject{item.Content}
	n.body.Refresh()
}
