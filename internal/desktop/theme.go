package desktop

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// darkTheme wraps Fyne's built-in theme and pins it to the dark variant, with
// a small palette tuned for the FlitzDrop window.
type darkTheme struct {
	base fyne.Theme
}

func newDarkTheme() fyne.Theme {
	return &darkTheme{base: theme.DefaultTheme()}
}

func (t *darkTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return color.NRGBA{R: 0x0f, G: 0x14, B: 0x1a, A: 0xff}
	case theme.ColorNameInputBackground:
		return color.NRGBA{R: 0x18, G: 0x21, B: 0x2b, A: 0xff}
	case theme.ColorNameButton:
		return color.NRGBA{R: 0x22, G: 0x30, B: 0x3d, A: 0xff}
	case theme.ColorNameHeaderBackground:
		return color.NRGBA{R: 0x12, G: 0x1a, B: 0x24, A: 0xff}
	case theme.ColorNameMenuBackground:
		return color.NRGBA{R: 0x14, G: 0x1d, B: 0x27, A: 0xff}
	case theme.ColorNameOverlayBackground:
		return color.NRGBA{R: 0x16, G: 0x20, B: 0x2b, A: 0xff}
	case theme.ColorNameForeground:
		return color.NRGBA{R: 0xe6, G: 0xed, B: 0xf3, A: 0xff}
	case theme.ColorNamePrimary:
		return color.NRGBA{R: 0x38, G: 0xbd, B: 0xf8, A: 0xff}
	case theme.ColorNameForegroundOnPrimary:
		return color.NRGBA{R: 0x08, G: 0x15, B: 0x22, A: 0xff}
	case theme.ColorNameHover:
		return color.NRGBA{R: 0x24, G: 0x33, B: 0x44, A: 0xff}
	case theme.ColorNameSelection:
		return color.NRGBA{R: 0x1e, G: 0x4a, B: 0x66, A: 0xff}
	case theme.ColorNameSeparator:
		return color.NRGBA{R: 0x2a, G: 0x39, B: 0x48, A: 0xff}
	case theme.ColorNameSuccess:
		return color.NRGBA{R: 0x22, G: 0xc5, B: 0x5e, A: 0xff}
	case theme.ColorNameWarning:
		return color.NRGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff}
	case theme.ColorNameError:
		return color.NRGBA{R: 0xef, G: 0x44, B: 0x44, A: 0xff}
	default:
		return t.base.Color(name, theme.VariantDark)
	}
}

func (t *darkTheme) Font(style fyne.TextStyle) fyne.Resource {
	return t.base.Font(style)
}

func (t *darkTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t *darkTheme) Size(name fyne.ThemeSizeName) float32 {
	return t.base.Size(name)
}
