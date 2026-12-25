package media

import (
	"image"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

type RemoteCanvas struct {
	widget.BaseWidget
	Img       *canvas.Image
	OnMouse   func(action string, x, y float64, button string)
	OnScroll  func(x, y, dx, dy float64)
	OnRune    func(r rune)
	OnKey     func(action string, key fyne.KeyName, mods []string)
	OnTopEdge func(nearTop bool)
	OnFocus   func()
	focused   bool
	modMu     sync.Mutex
	modsHeld  map[string]bool
}

func NewRemoteCanvas() *RemoteCanvas {
	rc := &RemoteCanvas{
		Img:      canvas.NewImageFromImage(nil),
		modsHeld: make(map[string]bool),
	}
	rc.Img.FillMode = canvas.ImageFillContain
	rc.Img.ScaleMode = canvas.ImageScaleFastest
	rc.ExtendBaseWidget(rc)
	return rc
}

func (rc *RemoteCanvas) SetImage(im image.Image) {
	rc.Img.Image = im
	rc.Img.Refresh()
}

func (rc *RemoteCanvas) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(rc.Img))
}

func (rc *RemoteCanvas) normalize(pos fyne.Position) (float64, float64, bool) {
	sz := rc.Size()
	if sz.Width <= 0 || sz.Height <= 0 || rc.Img.Image == nil {
		return 0, 0, false
	}
	b := rc.Img.Image.Bounds()
	iw, ih := float32(b.Dx()), float32(b.Dy())
	if iw <= 0 || ih <= 0 {
		return 0, 0, false
	}
	scale := min(sz.Width/iw, sz.Height/ih)
	dw, dh := iw*scale, ih*scale
	ox := (sz.Width - dw) / 2
	oy := (sz.Height - dh) / 2
	nx := float64(pos.X-ox) / float64(dw)
	ny := float64(pos.Y-oy) / float64(dh)
	if nx < 0 || nx > 1 || ny < 0 || ny > 1 {
		return 0, 0, false
	}
	return nx, ny, true
}

func mouseButtonName(b desktop.MouseButton) string {
	switch b {
	case desktop.MouseButtonSecondary:
		return "right"
	case desktop.MouseButtonTertiary:
		return "middle"
	default:
		return "left"
	}
}

func (rc *RemoteCanvas) MouseIn(*desktop.MouseEvent) {}
func (rc *RemoteCanvas) MouseOut()                   {}
func (rc *RemoteCanvas) MouseMoved(e *desktop.MouseEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok {
		if rc.OnTopEdge != nil {
			rc.OnTopEdge(ny <= 0.035)
		}
		if rc.OnMouse != nil {
			rc.OnMouse("move", nx, ny, "")
		}
	}
}
func (rc *RemoteCanvas) MouseDown(e *desktop.MouseEvent) {
	if c := fyne.CurrentApp().Driver().CanvasForObject(rc); c != nil {
		c.Focus(rc)
	}
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.OnMouse != nil {
		rc.OnMouse("down", nx, ny, mouseButtonName(e.Button))
	}
}
func (rc *RemoteCanvas) MouseUp(e *desktop.MouseEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.OnMouse != nil {
		rc.OnMouse("up", nx, ny, mouseButtonName(e.Button))
	}
}
func (rc *RemoteCanvas) Dragged(e *fyne.DragEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.OnMouse != nil {
		rc.OnMouse("move", nx, ny, "")
	}
}
func (rc *RemoteCanvas) DragEnd() {}
func (rc *RemoteCanvas) Scrolled(e *fyne.ScrollEvent) {
	if nx, ny, ok := rc.normalize(e.Position); ok && rc.OnScroll != nil {
		rc.OnScroll(nx, ny, float64(e.Scrolled.DX), float64(e.Scrolled.DY))
	}
}
func (rc *RemoteCanvas) FocusGained() {
	rc.focused = true
	if rc.OnFocus != nil {
		rc.OnFocus()
	}
}
func (rc *RemoteCanvas) FocusLost() {
	rc.focused = false
	rc.modMu.Lock()
	for m := range rc.modsHeld {
		delete(rc.modsHeld, m)
	}
	rc.modMu.Unlock()
}

func modNameForKey(k fyne.KeyName) string {
	switch k {
	case desktop.KeyShiftLeft, desktop.KeyShiftRight:
		return "shift"
	case desktop.KeyControlLeft, desktop.KeyControlRight:
		return "ctrl"
	case desktop.KeyAltLeft, desktop.KeyAltRight:
		return "alt"
	case desktop.KeySuperLeft, desktop.KeySuperRight:
		return "super"
	}
	return ""
}

func (rc *RemoteCanvas) activeMods() (list []string, hasNonShift bool) {
	rc.modMu.Lock()
	defer rc.modMu.Unlock()
	for m, on := range rc.modsHeld {
		if !on {
			continue
		}
		list = append(list, m)
		if m != "shift" {
			hasNonShift = true
		}
	}
	return list, hasNonShift
}

func isPrintableKey(k fyne.KeyName) bool {
	if len(k) == 1 {
		return true
	}
	switch k {
	case fyne.KeySpace, fyne.KeyComma, fyne.KeyPeriod, fyne.KeySlash, fyne.KeyBackslash,
		fyne.KeySemicolon, fyne.KeyApostrophe, fyne.KeyEqual, fyne.KeyMinus,
		fyne.KeyLeftBracket, fyne.KeyRightBracket, fyne.KeyBackTick:
		return true
	}
	return false
}

func (rc *RemoteCanvas) KeyDown(e *fyne.KeyEvent) {
	if rc.OnKey == nil || e == nil {
		return
	}
	if m := modNameForKey(e.Name); m != "" {
		rc.modMu.Lock()
		rc.modsHeld[m] = true
		rc.modMu.Unlock()
		mods, _ := rc.activeMods()
		rc.OnKey("key_down", e.Name, mods)
		return
	}
	mods, hasNonShift := rc.activeMods()
	if hasNonShift || !isPrintableKey(e.Name) {
		rc.OnKey("key_down", e.Name, mods)
	}
}

func (rc *RemoteCanvas) KeyUp(e *fyne.KeyEvent) {
	if rc.OnKey == nil || e == nil {
		return
	}
	if m := modNameForKey(e.Name); m != "" {
		rc.modMu.Lock()
		delete(rc.modsHeld, m)
		rc.modMu.Unlock()
		mods, _ := rc.activeMods()
		rc.OnKey("key_up", e.Name, mods)
		return
	}
	mods, hasNonShift := rc.activeMods()
	if hasNonShift || !isPrintableKey(e.Name) {
		rc.OnKey("key_up", e.Name, mods)
	}
}

func (rc *RemoteCanvas) TypedRune(r rune) {
	_, hasNonShift := rc.activeMods()
	if hasNonShift {
		return
	}
	if rc.OnRune != nil {
		rc.OnRune(r)
	}
}
func (rc *RemoteCanvas) TypedKey(e *fyne.KeyEvent) {

	if e == nil || rc.OnKey == nil {
		return
	}
	if !isPrintableKey(e.Name) && modNameForKey(e.Name) == "" {
		return
	}
}
