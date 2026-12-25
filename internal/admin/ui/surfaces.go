package ui

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type Surface struct {
	widget.BaseWidget
	content    fyne.CanvasObject
	bgName     fyne.ThemeColorName
	borderName fyne.ThemeColorName
	radius     float32
	stroke     float32
	padX       float32
	padY       float32
	bg         *canvas.Rectangle
	inner      fyne.CanvasObject
}

func NewSurface(bgName, borderName fyne.ThemeColorName, radius, stroke, padX, padY float32, content fyne.CanvasObject) *Surface {
	s := &Surface{
		content:    content,
		bgName:     bgName,
		borderName: borderName,
		radius:     radius,
		stroke:     stroke,
		padX:       padX,
		padY:       padY,
		bg:         canvas.NewRectangle(ThemeColor(bgName)),
	}
	s.bg.CornerRadius = radius
	s.bg.StrokeWidth = stroke
	if borderName != "" && stroke > 0 {
		s.bg.StrokeColor = ThemeColor(borderName)
	}
	s.inner = container.New(layout.NewCustomPaddedLayout(padY, padY, padX, padX), content)
	s.ExtendBaseWidget(s)
	return s
}

func (s *Surface) SetBorder(borderName fyne.ThemeColorName, stroke float32) {
	s.borderName = borderName
	s.stroke = stroke
	s.Refresh()
}

func (s *Surface) CreateRenderer() fyne.WidgetRenderer {
	return &surfaceRenderer{s: s, root: container.NewStack(s.bg, s.inner)}
}

type surfaceRenderer struct {
	s    *Surface
	root fyne.CanvasObject
}

func (r *surfaceRenderer) Layout(sz fyne.Size)          { r.root.Resize(sz) }
func (r *surfaceRenderer) MinSize() fyne.Size           { return r.root.MinSize() }
func (r *surfaceRenderer) Destroy()                     {}
func (r *surfaceRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.root} }
func (r *surfaceRenderer) Refresh() {
	if r.s.bgName != "" {
		r.s.bg.FillColor = ThemeColor(r.s.bgName)
	} else {
		r.s.bg.FillColor = color.Transparent
	}
	r.s.bg.CornerRadius = r.s.radius
	r.s.bg.StrokeWidth = r.s.stroke
	if r.s.borderName != "" && r.s.stroke > 0 {
		r.s.bg.StrokeColor = ThemeColor(r.s.borderName)
	} else {
		r.s.bg.StrokeColor = color.Transparent
	}
	r.s.bg.Refresh()
	r.root.Refresh()
}

func PanelCard(title, subtitle string, body fyne.CanvasObject) fyne.CanvasObject {
	if title == "" && subtitle == "" {
		return container.New(layout.NewCustomPaddedLayout(6, 10, 8, 8),
			container.NewBorder(nil, widget.NewSeparator(), nil, nil, body),
		)
	}
	headerItems := []fyne.CanvasObject{}
	if title != "" {
		headerItems = append(headerItems, widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	}
	if subtitle != "" {
		headerItems = append(headerItems, MutedLabel(subtitle))
	}
	head := container.NewVBox(headerItems...)
	content := container.NewBorder(container.NewVBox(head, widget.NewSeparator()), nil, nil, nil,
		container.New(layout.NewCustomPaddedLayout(4, 12, 0, 0), body),
	)
	return container.New(layout.NewCustomPaddedLayout(6, 6, 8, 8), content)
}

type NavItem struct {
	widget.BaseWidget
	label   string
	icon    *widget.Icon
	active  bool
	hovered bool
	onTap   func()
	bg      *canvas.Rectangle
	txt     *canvas.Text
	anim    *fyne.Animation
}

func NewNavItem(label string, icon fyne.Resource, onTap func()) *NavItem {
	n := &NavItem{
		label: label,
		icon:  widget.NewIcon(icon),
		onTap: onTap,
		bg:    canvas.NewRectangle(color.Transparent),
		txt:   canvas.NewText(label, color.White),
	}
	n.bg.CornerRadius = 4
	n.txt.TextSize = 13
	n.ExtendBaseWidget(n)
	return n
}

func (n *NavItem) targetBg() color.Color {
	if n.active {
		return ThemeColor(theme.ColorNameSelection)
	}
	if n.hovered {
		return ThemeColor(theme.ColorNameHover)
	}
	return color.Transparent
}

func (n *NavItem) animateToTarget() {
	if n.anim != nil {
		n.anim.Stop()
	}
	from := n.bg.FillColor
	if from == nil {
		from = color.Transparent
	}
	to := n.targetBg()
	if from == to {
		return
	}
	a := canvas.NewColorRGBAAnimation(from, to, 110*time.Millisecond, func(c color.Color) {
		n.bg.FillColor = c
		n.bg.Refresh()
	})
	a.Curve = fyne.AnimationEaseOut
	n.anim = a
	a.Start()
}

func (n *NavItem) SetActive(on bool) {
	if n.active == on {
		return
	}
	n.active = on
	n.Refresh()
}

func (n *NavItem) Tapped(*fyne.PointEvent) {
	if n.onTap != nil {
		n.onTap()
	}
}
func (n *NavItem) MouseIn(*desktop.MouseEvent)    { n.hovered = true; n.animateToTarget() }
func (n *NavItem) MouseMoved(*desktop.MouseEvent) {}
func (n *NavItem) MouseOut()                      { n.hovered = false; n.animateToTarget() }
func (n *NavItem) Cursor() desktop.Cursor         { return desktop.PointerCursor }

func (n *NavItem) CreateRenderer() fyne.WidgetRenderer {
	inner := container.New(layout.NewCustomPaddedLayout(6, 6, 10, 10),
		container.NewHBox(n.icon, n.txt),
	)
	return &navItemRenderer{n: n, root: container.NewStack(n.bg, inner)}
}

type navItemRenderer struct {
	n    *NavItem
	root fyne.CanvasObject
}

func (r *navItemRenderer) Layout(sz fyne.Size)          { r.root.Resize(sz) }
func (r *navItemRenderer) MinSize() fyne.Size           { return r.root.MinSize() }
func (r *navItemRenderer) Destroy()                     {}
func (r *navItemRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.root} }
func (r *navItemRenderer) Refresh() {
	r.n.bg.FillColor = r.n.targetBg()
	r.n.txt.Color = ThemeColor(theme.ColorNameForeground)
	if r.n.active {
		r.n.txt.TextStyle = fyne.TextStyle{Bold: true}
	} else {
		r.n.txt.TextStyle = fyne.TextStyle{}
	}
	r.n.bg.Refresh()
	r.n.txt.Refresh()
	r.root.Refresh()
}
