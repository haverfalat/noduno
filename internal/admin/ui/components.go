package ui

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func Heading(text string) *widget.Label {
	return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

func MutedLabel(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.Importance = widget.LowImportance
	return l
}

func PrimaryButton(label string, onTap func()) *widget.Button {
	b := widget.NewButton(label, onTap)
	b.Importance = widget.HighImportance
	return b
}

func DangerButton(label string, onTap func()) *widget.Button {
	b := widget.NewButton(label, onTap)
	b.Importance = widget.DangerImportance
	return b
}

func IconButton(label string, icon fyne.Resource, onTap func()) *widget.Button {
	return widget.NewButtonWithIcon(label, icon, onTap)
}

func ActionBar(items ...fyne.CanvasObject) *fyne.Container {
	return container.NewHBox(items...)
}

func SectionHeader(title string, actions ...fyne.CanvasObject) fyne.CanvasObject {
	if len(actions) == 0 {
		return Heading(title)
	}
	return container.NewBorder(nil, nil, Heading(title), container.NewHBox(actions...))
}

func Card(title, subtitle string, body fyne.CanvasObject) *widget.Card {
	return widget.NewCard(title, subtitle, body)
}

func StatusBadge(text string, clr color.Color) fyne.CanvasObject {
	bg := canvas.NewRectangle(clr)
	bg.CornerRadius = 4
	lbl := canvas.NewText(text, color.White)
	lbl.TextSize = 11
	lbl.TextStyle = fyne.TextStyle{Bold: true}
	return container.NewStack(bg, container.NewPadded(lbl))
}

func EmptyState(title, subtitle string, action fyne.CanvasObject) fyne.CanvasObject {
	items := []fyne.CanvasObject{
		Heading(title),
		MutedLabel(subtitle),
	}
	if action != nil {
		items = append(items, action)
	}
	return container.NewCenter(container.NewVBox(items...))
}

func ConfirmDanger(title, message string, parent fyne.Window, onConfirm func()) {
	d := dialog.NewConfirm(title, message, func(ok bool) {
		if ok && onConfirm != nil {
			onConfirm()
		}
	}, parent)
	d.SetConfirmImportance(widget.DangerImportance)
	d.Show()
}

func ShowError(err error, parent fyne.Window) {
	if err == nil || parent == nil {
		return
	}
	dialog.ShowError(err, parent)
}

func Divider() fyne.CanvasObject {
	return widget.NewSeparator()
}

func Spacer() fyne.CanvasObject {
	return layout.NewSpacer()
}

type MaxWidthLayout struct{ MaxW float32 }

func (l MaxWidthLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	w := size.Width
	if l.MaxW > 0 && w > l.MaxW {
		w = l.MaxW
	}
	minH := objects[0].MinSize().Height
	h := minH
	if size.Height < h {
		h = size.Height
	}
	x := (size.Width - w) / 2
	y := (size.Height - h) / 2
	if y < 0 {
		y = 0
	}
	objects[0].Move(fyne.NewPos(x, y))
	objects[0].Resize(fyne.NewSize(w, minH))
}

func (l MaxWidthLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.Size{}
	}
	return fyne.NewSize(0, objects[0].MinSize().Height)
}

func AccentColor() color.Color {
	return fyne.CurrentApp().Settings().Theme().Color(theme.ColorNamePrimary, fyne.CurrentApp().Settings().ThemeVariant())
}

func FitDialog(dlg dialog.Dialog, parent fyne.Window, w, h float32) {
	if parent != nil && parent.Canvas() != nil {
		sz := parent.Canvas().Size()
		if sz.Width > 80 && w > sz.Width-24 {
			w = sz.Width - 24
		}
		if sz.Height > 100 && h > sz.Height-64 {
			h = sz.Height - 64
		}
	}
	dlg.Resize(fyne.NewSize(w, h))
}

func ShowFileOpen(cb func(fyne.URIReadCloser, error), parent fyne.Window) {
	d := dialog.NewFileOpen(cb, parent)
	FitDialog(d, parent, 960, 680)
	d.Show()
}

func ShowFileSave(fileName string, cb func(fyne.URIWriteCloser, error), parent fyne.Window) {
	d := dialog.NewFileSave(cb, parent)
	if fileName != "" {
		d.SetFileName(fileName)
	}
	FitDialog(d, parent, 960, 680)
	d.Show()
}

func ShowFolderOpen(cb func(fyne.ListableURI, error), parent fyne.Window) {
	d := dialog.NewFolderOpen(cb, parent)
	FitDialog(d, parent, 960, 680)
	d.Show()
}

func Facts(title string, fields ...string) fyne.CanvasObject {
	form := widget.NewForm()
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i+1] != "" {
			lbl := widget.NewLabel(fields[i+1])
			lbl.Wrapping = fyne.TextWrapWord
			form.Append(fields[i], lbl)
		}
	}
	return PanelCard(title, "", form)
}

func FormatOS(osName string) string {
	switch osName {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	case "android":
		return "Android"
	}
	return osName
}

func ConnectionCell(online bool) Cell {
	if online {
		return Cell{Text: "Online", Importance: widget.SuccessImportance}
	}
	return Cell{Text: "Offline", Importance: widget.DangerImportance}
}

func FormatBytes(n uint64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	}
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	if n >= 1<<10 {
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
