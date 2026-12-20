package main

import (
	"bytes"
	"fmt"
	"image/color"
	"image/jpeg"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/client"
	"noduno/internal/protocol"
)

type gridTapArea struct {
	widget.BaseWidget
	onDown      func()
	onDoubleTap func()
	lastDownAt  time.Time
}

func newGridTapArea(onDown, onDoubleTap func()) *gridTapArea {
	t := &gridTapArea{onDown: onDown, onDoubleTap: onDoubleTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *gridTapArea) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// MouseDown fires immediately (0ms) without Fyne's DoubleTappable 350ms delay,
// while still detecting a fast second click for double-click open.
func (t *gridTapArea) MouseDown(ev *desktop.MouseEvent) {
	if ev.Button != desktop.MouseButtonPrimary {
		return
	}
	now := time.Now()
	if !t.lastDownAt.IsZero() && now.Sub(t.lastDownAt) < 350*time.Millisecond {
		t.lastDownAt = time.Time{}
		if t.onDoubleTap != nil {
			t.onDoubleTap()
		}
		return
	}
	t.lastDownAt = now
	if t.onDown != nil {
		t.onDown()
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
		t.onDown()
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
	minW := r.minWidth
	if minW < 180 {
		minW = 180
	}
	pad := r.pad
	if avail <= 0 {
		return 1, minW, minW*0.56 + 72
	}
	cols := int(math.Floor(float64((avail + pad) / (minW + pad))))
	if cols < 1 {
		cols = 1
	}
	cw := (avail - pad*float32(cols-1)) / float32(cols)
	if cw < 160 && avail >= 160 {
		cw = 160
	} else if avail > 0 && cw > avail {
		cw = avail
	}
	ch := cw*0.56 + 72
	return cols, cw, ch
}

func (r *responsiveGridLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	r.lastWidth = size.Width
	cols, cw, ch := r.columns(size.Width)
	for i, o := range objects {
		col := i % cols
		row := i / cols
		x := float32(col) * (cw + r.pad)
		y := float32(row) * (ch + r.pad)
		o.Resize(fyne.NewSize(cw, ch))
		o.Move(fyne.NewPos(x, y))
	}
}

func (r *responsiveGridLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.NewSize(0, 0)
	}
	cols, _, ch := r.columns(r.lastWidth)
	rows := (len(objects) + cols - 1) / cols
	totalH := float32(rows)*ch + float32(rows-1)*r.pad
	return fyne.NewSize(0, totalH)
}

type deviceGridCard struct {
	deviceID  int64
	dev       protocol.Device
	root      fyne.CanvasObject
	border    *canvas.Rectangle
	titleLbl  *widget.Label
	badgeLbl  *widget.Label
	img       *canvas.Image
	hintLbl   *widget.Label
	footerLbl *widget.Label
	lastAt    time.Time
}

type deviceGrid struct {
	mu          sync.Mutex
	active      atomic.Bool
	intervalMs  atomic.Int64
	snapWidth   atomic.Int32
	cardWidth   atomic.Int32
	cards       map[int64]*deviceGridCard
	streams     map[int64]*client.Stream
	order       []int64
	gridWrap    *fyne.Container
	scroll      *container.Scroll
	wakeCh      chan struct{}
	pollerOnce  sync.Once
}

func (b *dashboard) newDeviceGrid() *deviceGrid {
	g := &deviceGrid{
		cards:   map[int64]*deviceGridCard{},
		streams: map[int64]*client.Stream{},
		wakeCh:  make(chan struct{}, 1),
	}
	g.intervalMs.Store(2000)
	g.snapWidth.Store(720)
	g.cardWidth.Store(320)
	g.gridWrap = container.New(&responsiveGridLayout{minWidth: 320, pad: 8})
	g.scroll = container.NewVScroll(g.gridWrap)
	return g
}

func (g *deviceGrid) cardSize() fyne.Size {
	w := float32(g.cardWidth.Load())
	if w < 220 {
		w = 330
	}
	h := w*0.58 + 72
	return fyne.NewSize(w, h)
}

func (g *deviceGrid) wake() {
	select {
	case g.wakeCh <- struct{}{}:
	default:
	}
}

func (g *deviceGrid) closeStreams() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, st := range g.streams {
		_ = st.Close()
		delete(g.streams, id)
	}
}

func (b *dashboard) getOrCreateGridCard(d protocol.Device) *deviceGridCard {
	g := b.grid
	g.mu.Lock()
	c, ok := g.cards[d.ID]
	g.mu.Unlock()
	if ok {
		b.updateGridCardMeta(c, d)
		return c
	}

	border := canvas.NewRectangle(color.Transparent)
	border.StrokeWidth = 2
	border.StrokeColor = color.NRGBA{R: 55, G: 65, B: 81, A: 180}
	border.CornerRadius = 6

	bg := canvas.NewRectangle(color.NRGBA{R: 15, G: 23, B: 42, A: 255})
	bg.CornerRadius = 6

	img := canvas.NewImageFromImage(nil)
	img.FillMode = canvas.ImageFillContain
	img.ScaleMode = canvas.ImageScaleSmooth

	hintLbl := widget.NewLabel("Waiting for preview…")
	hintLbl.Alignment = fyne.TextAlignCenter

	titleLbl := widget.NewLabelWithStyle(d.Host, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	titleLbl.Truncation = fyne.TextTruncateEllipsis
	badgeLbl := widget.NewLabel("")
	badgeLbl.Alignment = fyne.TextAlignTrailing
	footerLbl := widget.NewLabel("")
	footerLbl.Truncation = fyne.TextTruncateEllipsis

	var card *deviceGridCard
	tap := newGridTapArea(
		func() {
			if b.devices == nil {
				return
			}
			key := strconv.FormatInt(d.ID, 10)
			if b.devices.recordList.selection.keys == nil {
				b.devices.recordList.selection.keys = map[string]bool{}
			}
			if b.devices.recordList.selection.keys[key] {
				delete(b.devices.recordList.selection.keys, key)
			} else {
				b.devices.recordList.selection.keys[key] = true
			}
			b.devices.recordList.list.Refresh()
			b.syncGridSelectionBorders()
			if b.syncBulk != nil {
				b.syncBulk()
			}
		},
		func() {
			b.deviceDetails(card.dev)
		},
	)

	btnDesktop := widget.NewButtonWithIcon("", theme.ComputerIcon(), func() {
		b.selectDevice(card.dev.ID)
		b.deviceDetails(card.dev)
		if cw := b.details[card.dev.ID]; cw != nil && cw.screen != nil {
			cw.screen.start()
		}
	})
	btnDesktop.Importance = widget.LowImportance
	btnLock := widget.NewButtonWithIcon("", theme.WarningIcon(), func() {
		b.openBatchLockDialog(b.Window, []protocol.Device{card.dev})
	})
	btnLock.Importance = widget.LowImportance
	btnDetails := widget.NewButtonWithIcon("", theme.InfoIcon(), func() {
		b.deviceDetails(card.dev)
	})
	btnDetails.Importance = widget.LowImportance

	headerTap := newGridTapArea(nil, func() {
		b.deviceDetails(card.dev)
	})
	header := container.NewStack(
		container.NewBorder(nil, nil, nil, container.NewHBox(badgeLbl, btnDesktop, btnLock, btnDetails), titleLbl),
	)
	_ = headerTap
	titleBox := container.NewStack(titleLbl, newGridTapArea(func() {
		if b.devices == nil {
			return
		}
		key := strconv.FormatInt(d.ID, 10)
		if b.devices.recordList.selection.keys == nil {
			b.devices.recordList.selection.keys = map[string]bool{}
		}
		if b.devices.recordList.selection.keys[key] {
			delete(b.devices.recordList.selection.keys, key)
		} else {
			b.devices.recordList.selection.keys[key] = true
		}
		b.devices.recordList.list.Refresh()
		b.syncGridSelectionBorders()
		if b.syncBulk != nil {
			b.syncBulk()
		}
	}, func() {
		b.deviceDetails(card.dev)
	}))
	header = container.NewBorder(nil, nil, nil, container.NewHBox(badgeLbl, btnDesktop, btnLock, btnDetails), titleBox)
	screenBox := container.NewStack(bg, img, container.NewCenter(hintLbl), tap)
	inner := container.NewBorder(header, footerLbl, nil, nil, screenBox)
	root := container.NewStack(border, container.NewPadded(inner))

	card = &deviceGridCard{
		deviceID:  d.ID,
		dev:       d,
		root:      root,
		border:    border,
		titleLbl:  titleLbl,
		badgeLbl:  badgeLbl,
		img:       img,
		hintLbl:   hintLbl,
		footerLbl: footerLbl,
	}

	g.mu.Lock()
	g.cards[d.ID] = card
	g.mu.Unlock()

	b.updateGridCardMeta(card, d)
	return card
}

func (b *dashboard) updateGridCardMeta(c *deviceGridCard, d protocol.Device) {
	c.dev = d
	c.titleLbl.SetText(d.Host)

	st := deviceStateCell(d)
	if !d.Online {
		c.badgeLbl.SetText("Offline")
		c.badgeLbl.Importance = widget.DangerImportance
		c.hintLbl.SetText("Offline")
		c.hintLbl.Show()
	} else if st.text != "" && st.text != "Normal" && st.text != "-" {
		c.badgeLbl.SetText(st.text)
		c.badgeLbl.Importance = st.importance
	} else {
		c.badgeLbl.SetText("Online")
		c.badgeLbl.Importance = widget.SuccessImportance
	}
	c.badgeLbl.Refresh()

	if d.Online && !b.available(d, "screen") {
		c.hintLbl.SetText("No screen capability")
		c.hintLbl.Show()
	} else if d.Online && c.img.Image == nil {
		c.hintLbl.SetText("Loading preview…")
		c.hintLbl.Show()
	}

	user := d.Username
	if user == "" {
		user = "-"
	}
	cpuStr, ramStr := "-", "-"
	if d.Report != nil && d.Report.Metrics != nil {
		cpuStr = fmt.Sprintf("%.0f%%", d.Report.Metrics.CPUPct)
		ramStr = fmt.Sprintf("%.0f%%", d.Report.Metrics.MemPct)
	}
	ago := ""
	if !c.lastAt.IsZero() {
		ago = " · " + c.lastAt.Format("15:04:05")
	}
	c.footerLbl.SetText(fmt.Sprintf("%s · %s · CPU %s · RAM %s%s", user, platform(d.OS), cpuStr, ramStr, ago))
	b.syncGridCardBorder(c)
}

func (b *dashboard) syncGridCardBorder(c *deviceGridCard) {
	selected := false
	if b.devices != nil && b.devices.recordList.selection.keys != nil {
		selected = b.devices.recordList.selection.keys[strconv.FormatInt(c.deviceID, 10)]
	}
	if selected {
		c.border.StrokeColor = theme.Color(theme.ColorNamePrimary)
		c.border.StrokeWidth = 3
	} else {
		c.border.StrokeColor = color.NRGBA{R: 55, G: 65, B: 81, A: 180}
		c.border.StrokeWidth = 1.5
	}
	c.border.Refresh()
}

func (b *dashboard) syncGridSelectionBorders() {
	if b.grid == nil {
		return
	}
	b.grid.mu.Lock()
	cards := make([]*deviceGridCard, 0, len(b.grid.cards))
	for _, c := range b.grid.cards {
		cards = append(cards, c)
	}
	b.grid.mu.Unlock()
	for _, c := range cards {
		b.syncGridCardBorder(c)
	}
}

func (b *dashboard) syncDeviceGrid(rows []protocol.Device) {
	if b.grid == nil {
		return
	}
	g := b.grid
	objs := make([]fyne.CanvasObject, 0, len(rows))
	order := make([]int64, 0, len(rows))
	for _, d := range rows {
		c := b.getOrCreateGridCard(d)
		objs = append(objs, c.root)
		order = append(order, d.ID)
	}
	g.mu.Lock()
	g.order = order
	g.mu.Unlock()

	g.gridWrap.Objects = objs
	w := float32(g.cardWidth.Load())
	if w < 180 {
		w = 320
	}
	if rl, ok := g.gridWrap.Layout.(*responsiveGridLayout); ok {
		rl.minWidth = w
	} else {
		g.gridWrap.Layout = &responsiveGridLayout{minWidth: w, pad: 8}
	}
	g.gridWrap.Refresh()
	if g.active.Load() {
		g.wake()
	}
}

func (b *dashboard) startGridPoller() {
	if b.grid == nil {
		return
	}
	g := b.grid
	g.pollerOnce.Do(func() {
		go func() {
			defer g.closeStreams()
			for {
				select {
				case <-b.done:
					return
				default:
				}
				ms := g.intervalMs.Load()
				onDevicesTab := b.tabs == nil || b.tabs.SelectedIndex() == 0
				if !g.active.Load() || ms <= 0 || !onDevicesTab {
					select {
					case <-b.done:
						return
					case <-g.wakeCh:
					case <-time.After(600 * time.Millisecond):
					}
					continue
				}

				g.mu.Lock()
				ids := append([]int64(nil), g.order...)
				g.mu.Unlock()

				var targets []protocol.Device
				for _, id := range ids {
					g.mu.Lock()
					c := g.cards[id]
					g.mu.Unlock()
					if c != nil && c.dev.Online && b.available(c.dev, "screen") {
						targets = append(targets, c.dev)
					}
				}

				if len(targets) > 0 {
					b.pollGridSnapshots(targets)
				}

				wait := time.Duration(ms) * time.Millisecond
				select {
				case <-b.done:
					return
				case <-g.wakeCh:
				case <-time.After(wait):
				}
			}
		}()
	})
}

func (b *dashboard) pollGridSnapshots(targets []protocol.Device) {
	g := b.grid
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	snapW := int(g.snapWidth.Load())
	if snapW <= 0 {
		snapW = 640
	}

	for _, dev := range targets {
		if !g.active.Load() {
			break
		}
		d := dev
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			g.mu.Lock()
			st := g.streams[d.ID]
			g.mu.Unlock()

			if st == nil {
				var err error
				st, err = b.api.OpenSession(d.ID, "sysmgmt")
				if err != nil {
					return
				}
				g.mu.Lock()
				g.streams[d.ID] = st
				g.mu.Unlock()
			}

			req := protocol.SysMgmtFrame{
				ID:              protocol.NewID(),
				Op:              "screen.snapshot",
				SnapshotWidth:   snapW,
				SnapshotQuality: 78,
			}
			_ = st.SetWriteDeadline(time.Now().Add(4 * time.Second))
			err := st.WriteJSON(req)
			var resp protocol.SysMgmtFrame
			if err == nil {
				_ = st.SetReadDeadline(time.Now().Add(6 * time.Second))
				err = st.ReadJSON(&resp)
			}
			if err != nil {
				_ = st.Close()
				g.mu.Lock()
				if g.streams[d.ID] == st {
					delete(g.streams, d.ID)
				}
				g.mu.Unlock()
				return
			}
			if !resp.OK || len(resp.DemoFrame) == 0 {
				return
			}
			decoded, err := jpeg.Decode(bytes.NewReader(resp.DemoFrame))
			if err != nil {
				return
			}
			now := time.Now()
			fyne.Do(func() {
				g.mu.Lock()
				c := g.cards[d.ID]
				g.mu.Unlock()
				if c == nil {
					return
				}
				c.img.Image = decoded
				c.img.Refresh()
				c.hintLbl.Hide()
				c.lastAt = now
				b.updateGridCardMeta(c, c.dev)
			})
		}()
	}
	wg.Wait()
}
