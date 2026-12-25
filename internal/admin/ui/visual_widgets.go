package ui

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

func MeterColor(pct float64) color.NRGBA {
	switch {
	case pct >= 90:
		return color.NRGBA{R: 239, G: 68, B: 68, A: 255}
	case pct >= 70:
		return color.NRGBA{R: 234, G: 179, B: 8, A: 255}
	default:
		return color.NRGBA{R: 34, G: 197, B: 94, A: 255}
	}
}

func VisualBar(pct float64, fillColor color.NRGBA) fyne.CanvasObject {
	return VisualBarFrom(pct, pct, fillColor)
}

func VisualBarFrom(fromPct, toPct float64, fillColor color.NRGBA) fyne.CanvasObject {
	if fromPct < 0 {
		fromPct = 0
	}
	if fromPct > 100 {
		fromPct = 100
	}
	if toPct < 0 {
		toPct = 0
	}
	if toPct > 100 {
		toPct = 100
	}
	track := canvas.NewRectangle(color.NRGBA{R: 128, G: 136, B: 148, A: 50})
	track.SetMinSize(fyne.NewSize(80, 6))
	track.CornerRadius = 2

	fill := canvas.NewRectangle(fillColor)
	fill.CornerRadius = 2

	start := float32(fromPct / 100.0)
	target := float32(toPct / 100.0)
	lay := &barLayout{frac: target}
	box := container.New(lay, track, fill)
	if start != target {
		lay.frac = start
		delta := target - start
		anim := fyne.NewAnimation(180*time.Millisecond, func(p float32) {
			lay.frac = start + delta*p
			box.Refresh()
		})
		anim.Curve = fyne.AnimationEaseOut
		anim.Start()
	}
	return box
}

type barLayout struct {
	frac float32
}

func (l *barLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(80, 6)
}

func (l *barLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if len(objs) < 2 {
		return
	}
	objs[0].Resize(size)
	objs[0].Move(fyne.NewPos(0, 0))
	fw := size.Width * l.frac
	if fw < 0 {
		fw = 0
	}
	objs[1].Resize(fyne.NewSize(fw, size.Height))
	objs[1].Move(fyne.NewPos(0, 0))
}

func MetricGaugeCard(title string, icon fyne.Resource, pct float64, valueText, sub string) fyne.CanvasObject {
	col := MeterColor(pct)
	valLbl := widget.NewLabelWithStyle(valueText, fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
	top := container.NewHBox(widget.NewIcon(icon), widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), layout.NewSpacer(), valLbl)
	bar := VisualBar(pct, col)
	subLbl := MutedLabel(sub)
	return container.New(layout.NewCustomPaddedLayout(6, 6, 8, 8), container.NewVBox(top, bar, subLbl))
}

func StatusChip(icon fyne.Resource, text string, bg color.NRGBA) fyne.CanvasObject {
	rect := canvas.NewRectangle(color.NRGBA{R: bg.R, G: bg.G, B: bg.B, A: 35})
	rect.CornerRadius = 4
	lbl := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	inner := container.New(layout.NewCustomPaddedLayout(3, 3, 8, 8), container.NewHBox(widget.NewIcon(icon), lbl))
	return container.NewStack(rect, inner)
}
