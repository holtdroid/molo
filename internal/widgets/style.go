package widgets

const (
	colorSurface  = "#FFFFFF"
	colorSurface2 = "#EFECE5"
	colorBorder   = "#E3DFD6"
	colorInk      = "#1A1A1F"
	colorMuted    = "#5F5D57"
	colorAccent   = "#3B4FD8"
	colorAccentBg = "#E8EBFC"
	colorAgent    = "#B4500C"
	colorOK       = "#0E7A45"
	colorWarn     = "#8F5C00"
	colorDanger   = "#BF2D2A"
	colorDangerBg = "#FCEAEA"
	colorOnAccent = "#FFFFFF"
)

var (
	lightPalette    = Palette{Current: colorInk, Accent: colorAccent, Ink: colorInk, Muted: colorMuted}
	htmlPalette     = Palette{Accent: colorAccent, Ink: colorInk, Muted: colorMuted}
	onAccentPalette = Palette{Current: colorOnAccent, Accent: colorAccentBg, Ink: colorOnAccent, Muted: colorAccentBg}
)

func toneColor(t Tone) string {
	switch t {
	case ToneMuted:
		return colorMuted
	case ToneAccent:
		return colorAccent
	case ToneAgent:
		return colorAgent
	case ToneOK:
		return colorOK
	case ToneWarn:
		return colorWarn
	case ToneDanger:
		return colorDanger
	}
	return colorInk
}
