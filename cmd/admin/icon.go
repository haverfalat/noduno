package main

import (
	_ "embed"
	"fyne.io/fyne/v2"
)

//go:embed assets/icon.png
var iconPNG []byte

var appIcon = fyne.NewStaticResource("noduno.png", iconPNG)
