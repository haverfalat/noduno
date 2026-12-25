package ui

import (
	_ "embed"
	"fyne.io/fyne/v2"
)

//go:embed assets/icon.png
var IconPNG []byte

var AppIcon = fyne.NewStaticResource("noduno.png", IconPNG)
