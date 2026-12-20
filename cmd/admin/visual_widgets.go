package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

func meterColor(pct float64) color.NRGBA {
	switch {
	case pct >= 90:
		return color.NRGBA{R: 235, G: 77, B: 75, A: 255}
	case pct >= 70:
		return color.NRGBA{R: 230, G: 162, B: 60, A: 255}
	default:
		return color.NRGBA{R: 46, G: 160, B: 67, A: 255}
	}
}

// visualBar renders a proportional colored bar with rounded-style track.
func visualBar(pct float64, fillColor color.NRGBA) fyne.CanvasObject {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	track := canvas.NewRectangle(color.NRGBA{R: 128, G: 136, B: 148, A: 55})
	track.SetMinSize(fyne.NewSize(120, 8))
	track.CornerRadius = 4

	fill := canvas.NewRectangle(fillColor)
	fill.CornerRadius = 4

	return container.New(&barLayout{frac: float32(pct / 100.0)}, track, fill)
}

type barLayout struct {
	frac float32
}

func (l *barLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(80, 8)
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

func metricGaugeCard(title string, icon fyne.Resource, pct float64, valueText, sub string) fyne.CanvasObject {
	col := meterColor(pct)
	valLbl := widget.NewLabelWithStyle(valueText, fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
	top := container.NewHBox(widget.NewIcon(icon), widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), layout.NewSpacer(), valLbl)
	bar := visualBar(pct, col)
	subLbl := widget.NewLabel(sub)
	subLbl.TextStyle = fyne.TextStyle{Italic: true}
	return widget.NewCard("", "", container.NewVBox(top, bar, subLbl))
}

func statusChip(icon fyne.Resource, text string, bg color.NRGBA) fyne.CanvasObject {
	rect := canvas.NewRectangle(bg)
	rect.CornerRadius = 6
	lbl := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	inner := container.NewPadded(container.NewHBox(widget.NewIcon(icon), lbl))
	return container.NewStack(rect, inner)
}
