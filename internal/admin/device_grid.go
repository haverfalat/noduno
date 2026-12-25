package admin

import (
	"fmt"
	"image/color"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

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
	mu         sync.Mutex
	active     atomic.Bool
	intervalMs atomic.Int64
	snapWidth  atomic.Int32
	cardWidth  atomic.Int32
	cards      map[int64]*deviceGridCard
	streams    map[int64]*client.Stream
	order      []int64
	gridWrap   *fyne.Container
	scroll     *container.Scroll
	wakeCh     chan struct{}
	pollerOnce sync.Once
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
			if b.devices.recordList.Selection.Keys == nil {
				b.devices.recordList.Selection.Keys = map[string]bool{}
			}
			if b.devices.recordList.Selection.Keys[key] {
				delete(b.devices.recordList.Selection.Keys, key)
			} else {
				b.devices.recordList.Selection.Keys[key] = true
			}
			b.devices.recordList.List.Refresh()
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
		if b.devices.recordList.Selection.Keys == nil {
			b.devices.recordList.Selection.Keys = map[string]bool{}
		}
		if b.devices.recordList.Selection.Keys[key] {
			delete(b.devices.recordList.Selection.Keys, key)
		} else {
			b.devices.recordList.Selection.Keys[key] = true
		}
		b.devices.recordList.List.Refresh()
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
	} else if st.Text != "" && st.Text != "Normal" && st.Text != "-" {
		c.badgeLbl.SetText(st.Text)
		c.badgeLbl.Importance = st.Importance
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
	if b.devices != nil && b.devices.recordList.Selection.Keys != nil {
		selected = b.devices.recordList.Selection.Keys[strconv.FormatInt(c.deviceID, 10)]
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
