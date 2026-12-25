package admin

import (
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"noduno/internal/admin/ui"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type deviceGridCard struct {
	deviceID   int64
	dev        protocol.Device
	root       fyne.CanvasObject
	surface    *ui.Surface
	titleTxt   *canvas.Text
	statusTxt  *canvas.Text
	img        *canvas.Image
	hintLbl    *widget.Label
	footerTxt  *canvas.Text
	previewErr string
	lastAt     time.Time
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
	g.gridWrap = container.New(&responsiveGridLayout{minWidth: 320, pad: 10})
	clearTap := newGridTapArea(func(fyne.KeyModifier) {
		b.clearDeviceSelection()
	}, nil)
	g.scroll = container.NewVScroll(container.NewStack(
		clearTap,
		container.New(layout.NewCustomPaddedLayout(10, 10, 10, 10), g.gridWrap),
	))
	return g
}

func (b *dashboard) clearDeviceSelection() {
	if b.devices != nil {
		b.devices.recordList.ClearSelection()
	}
	b.syncGridSelectionBorders()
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

	img := canvas.NewImageFromImage(nil)
	img.FillMode = canvas.ImageFillContain
	img.ScaleMode = canvas.ImageScaleSmooth

	hintLbl := ui.MutedLabel("Waiting for preview…")
	hintLbl.Alignment = fyne.TextAlignCenter

	titleTxt := canvas.NewText(d.Host, ui.ThemeColor(theme.ColorNameForeground))
	titleTxt.TextSize = 13
	titleTxt.TextStyle = fyne.TextStyle{Bold: true}
	statusTxt := canvas.NewText("Offline", ui.ThemeColor(theme.ColorNameError))
	statusTxt.TextSize = 12
	statusTxt.Alignment = fyne.TextAlignTrailing
	footerTxt := canvas.NewText("", ui.ThemeColor(theme.ColorNamePlaceHolder))
	footerTxt.TextSize = 11.5

	var card *deviceGridCard
	selectCard := func(mod fyne.KeyModifier) {
		if b.devices == nil {
			return
		}
		key := strconv.FormatInt(d.ID, 10)
		b.devices.recordList.SelectKey(key, mod)
		b.syncGridSelectionBorders()
	}
	openDetails := func() {
		b.deviceDetails(card.dev)
	}

	tap := newGridTapArea(selectCard, openDetails)
	viewport := ui.NewSurface(ui.ColorNameViewport, "", 0, 0, 0, 0,
		container.NewStack(img, container.NewCenter(hintLbl), tap))

	topMeta := container.NewBorder(nil, nil, nil, statusTxt, titleTxt)
	infoStrip := container.NewStack(
		container.New(layout.NewCustomPaddedLayout(5, 3, 4, 4), container.NewVBox(topMeta, footerTxt)),
		newGridTapArea(selectCard, openDetails),
	)

	inner := container.NewBorder(nil, infoStrip, nil, nil, viewport)
	surface := ui.NewSurface(ui.ColorNameSurface, "", 4, 0, 4, 4, inner)

	card = &deviceGridCard{
		deviceID:  d.ID,
		dev:       d,
		root:      surface,
		surface:   surface,
		titleTxt:  titleTxt,
		statusTxt: statusTxt,
		img:       img,
		hintLbl:   hintLbl,
		footerTxt: footerTxt,
	}

	g.mu.Lock()
	g.cards[d.ID] = card
	g.mu.Unlock()

	b.updateGridCardMeta(card, d)
	return card
}

func (b *dashboard) updateGridCardMeta(c *deviceGridCard, d protocol.Device) {
	c.dev = d
	c.titleTxt.Text = d.Host
	c.titleTxt.Color = ui.ThemeColor(theme.ColorNameForeground)
	c.titleTxt.Refresh()

	st := deviceStateCell(d)
	switch {
	case !d.Online:
		c.statusTxt.Text = "Offline"
		c.statusTxt.Color = ui.ThemeColor(theme.ColorNameError)
		c.hintLbl.SetText("Offline")
		c.hintLbl.Show()
	case st.Text != "" && st.Text != "Normal" && st.Text != "-":
		c.statusTxt.Text = st.Text
		switch st.Importance {
		case widget.DangerImportance:
			c.statusTxt.Color = ui.ThemeColor(theme.ColorNameError)
		case widget.WarningImportance:
			c.statusTxt.Color = ui.ThemeColor(theme.ColorNameWarning)
		default:
			c.statusTxt.Color = ui.ThemeColor(theme.ColorNamePrimary)
		}
	default:
		c.statusTxt.Text = "Online"
		c.statusTxt.Color = ui.ThemeColor(theme.ColorNameSuccess)
	}
	c.statusTxt.Refresh()

	if d.Online && !b.available(d, "screen") {
		c.hintLbl.SetText("No screen")
		c.hintLbl.Show()
	} else if d.Online && c.img.Image == nil {
		if c.previewErr != "" {
			c.hintLbl.SetText(c.previewErr)
		} else {
			c.hintLbl.SetText("Loading preview…")
		}
		c.hintLbl.Show()
	}

	cpuStr, ramStr := "-", "-"
	if d.Report != nil && d.Report.Metrics != nil {
		cpuStr = fmt.Sprintf("%.0f%%", d.Report.Metrics.CPUPct)
		ramStr = fmt.Sprintf("%.0f%%", d.Report.Metrics.MemPct)
	}
	ago := ""
	if !c.lastAt.IsZero() {
		ago = "  " + c.lastAt.Format("15:04")
	}
	c.footerTxt.Text = fmt.Sprintf("%s  CPU %s  RAM %s%s", platform(d.OS), cpuStr, ramStr, ago)
	c.footerTxt.Color = ui.ThemeColor(theme.ColorNamePlaceHolder)
	c.footerTxt.Refresh()
	b.syncGridCardBorder(c)
}

func (b *dashboard) syncGridCardBorder(c *deviceGridCard) {
	selected := false
	if b.devices != nil && b.devices.recordList.Selection.Keys != nil {
		selected = b.devices.recordList.Selection.Keys[strconv.FormatInt(c.deviceID, 10)]
	}
	if selected {
		c.surface.SetBorder(theme.ColorNamePrimary, 2)
	} else {
		c.surface.SetBorder("", 0)
	}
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
		g.gridWrap.Layout = &responsiveGridLayout{minWidth: w, pad: 10}
	}
	g.gridWrap.Refresh()
	if g.active.Load() {
		g.wake()
	}
}
