package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

const (
	DensityUltra       = "ultra"
	DensityCompact     = "compact"
	DensityComfortable = "comfortable"

	ThemeSystem = "system"
	ThemeDark   = "dark"
	ThemeLight  = "light"
)

type nodunoTheme struct {
	fyne.Theme
	density string
	mode    string
}

func LoadAppearance(a fyne.App) (string, string) {
	if a == nil {
		return DensityCompact, ThemeSystem
	}
	prefs := a.Preferences()
	d := prefs.StringWithFallback("ui.density", DensityCompact)
	m := prefs.StringWithFallback("ui.theme", ThemeSystem)
	return d, m
}

func ApplyAppearance(a fyne.App, density, mode string) {
	if a == nil {
		return
	}
	if density == "" {
		density = DensityCompact
	}
	if mode == "" {
		mode = ThemeSystem
	}
	prefs := a.Preferences()
	prefs.SetString("ui.density", density)
	prefs.SetString("ui.theme", mode)
	a.Settings().SetTheme(nodunoTheme{Theme: theme.DefaultTheme(), density: density, mode: mode})
}

func (t nodunoTheme) effectiveVariant(variant fyne.ThemeVariant) fyne.ThemeVariant {
	switch t.mode {
	case ThemeLight:
		return theme.VariantLight
	case ThemeDark:
		return theme.VariantDark
	default:
		return variant
	}
}

func (t nodunoTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	v := t.effectiveVariant(variant)
	pick := func(light, dark uint32) color.Color {
		rgb := light
		if v != theme.VariantLight {
			rgb = dark
		}
		return color.NRGBA{R: byte(rgb >> 16), G: byte(rgb >> 8), B: byte(rgb), A: 255}
	}
	switch name {
	case theme.ColorNameBackground:
		return pick(0xf6f8fb, 0x0f141d)
	case theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground:
		return pick(0xffffff, 0x161d29)
	case theme.ColorNameHeaderBackground, theme.ColorNameButton:
		return pick(0xe8eef6, 0x1f2a3b)
	case theme.ColorNameHover:
		return color.NRGBA{R: 59, G: 130, B: 246, A: 24}
	case theme.ColorNameInputBackground:
		return pick(0xffffff, 0x182130)
	case theme.ColorNameInputBorder, theme.ColorNameSeparator:
		return pick(0xd2dbe6, 0x2a364a)
	case theme.ColorNamePrimary:
		return pick(0x1d5bd6, 0x6ea8fe)
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnError:
		return pick(0xffffff, 0x0b1019)
	case theme.ColorNameSuccess:
		return pick(0x0a7b53, 0x4ade80)
	case theme.ColorNameWarning:
		return pick(0xb45309, 0xfbbf24)
	case theme.ColorNameError:
		return pick(0xc81e3a, 0xf87171)
	case theme.ColorNameFocus, theme.ColorNameSelection:
		return color.NRGBA{R: 59, G: 130, B: 246, A: 105}
	}
	return t.Theme.Color(name, v)
}

func (t nodunoTheme) Size(name fyne.ThemeSizeName) float32 {
	d := t.density
	if d == "" {
		d = DensityCompact
	}
	switch name {
	case theme.SizeNamePadding:
		switch d {
		case DensityUltra:
			return 2
		case DensityComfortable:
			return 6
		default:
			return 3
		}
	case theme.SizeNameInnerPadding:
		switch d {
		case DensityUltra:
			return 3
		case DensityComfortable:
			return 8
		default:
			return 5
		}
	case theme.SizeNameText:
		switch d {
		case DensityUltra:
			return 12
		case DensityComfortable:
			return 14
		default:
			return 13
		}
	case theme.SizeNameHeadingText:
		switch d {
		case DensityUltra:
			return 15
		case DensityComfortable:
			return 18
		default:
			return 16
		}
	case theme.SizeNameSubHeadingText:
		switch d {
		case DensityUltra:
			return 13
		case DensityComfortable:
			return 16
		default:
			return 14
		}
	case theme.SizeNameInlineIcon:
		switch d {
		case DensityUltra:
			return 14
		case DensityComfortable:
			return 18
		default:
			return 16
		}
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 3
	case theme.SizeNameSeparatorThickness:
		return 1
	case theme.SizeNameScrollBar:
		return 10
	}
	return t.Theme.Size(name)
}
