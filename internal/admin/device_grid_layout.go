package admin

import (
	"image/color"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

type gridTapArea struct {
	widget.BaseWidget
	onDown      func(fyne.KeyModifier)
	onDoubleTap func()
	lastDownAt  time.Time
}

func newGridTapArea(onDown func(fyne.KeyModifier), onDoubleTap func()) *gridTapArea {
	t := &gridTapArea{onDown: onDown, onDoubleTap: onDoubleTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *gridTapArea) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (t *gridTapArea) MouseDown(ev *desktop.MouseEvent) {
	if ev.Button != desktop.MouseButtonPrimary {
		return
	}
	now := time.Now()
	if !t.lastDownAt.IsZero() && now.Sub(t.lastDownAt) < 350*time.Millisecond && ev.Modifier == 0 {
		t.lastDownAt = time.Time{}
		if t.onDoubleTap != nil {
			t.onDoubleTap()
		}
		return
	}
	t.lastDownAt = now
	if t.onDown != nil {
		t.onDown(ev.Modifier)
	}
}

func (t *gridTapArea) MouseUp(*desktop.MouseEvent) {}

func (t *gridTapArea) Tapped(*fyne.PointEvent) {
	now := time.Now()
	if !t.lastDownAt.IsZero() && now.Sub(t.lastDownAt) < 120*time.Millisecond {
		return
	}
	if !t.lastDownAt.IsZero() && now.Sub(t.lastDownAt) < 420*time.Millisecond {
		t.lastDownAt = time.Time{}
		if t.onDoubleTap != nil {
			t.onDoubleTap()
		}
		return
	}
	t.lastDownAt = now
	if t.onDown != nil {
		t.onDown(0)
	}
}

func (t *gridTapArea) Cursor() desktop.Cursor {
	return desktop.PointerCursor
}

type responsiveGridLayout struct {
	minWidth  float32
	pad       float32
	lastWidth float32
}

func (r *responsiveGridLayout) columns(avail float32) (int, float32, float32) {
	minW := max(float32(180), r.minWidth)
	pad := r.pad
	if avail <= 0 {
		return 1, minW, minW*0.56 + 72
	}
	cols := max(1, int(math.Floor(float64((avail+pad)/(minW+pad)))))
	cw := (avail - pad*float32(cols-1)) / float32(cols)
	if cw < 160 && avail >= 160 {
		cw = 160
	} else if avail > 0 && cw > avail {
		cw = avail
	}
	return cols, cw, cw*0.56 + 72
}

func (r *responsiveGridLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	r.lastWidth = size.Width
	cols, cw, ch := r.columns(size.Width)
	for i, o := range objects {
		col, row := i%cols, i/cols
		o.Resize(fyne.NewSize(cw, ch))
		o.Move(fyne.NewPos(float32(col)*(cw+r.pad), float32(row)*(ch+r.pad)))
	}
}

func (r *responsiveGridLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.NewSize(0, 0)
	}
	cols, _, ch := r.columns(r.lastWidth)
	rows := (len(objects) + cols - 1) / cols
	return fyne.NewSize(0, float32(rows)*ch+float32(rows-1)*r.pad)
}
