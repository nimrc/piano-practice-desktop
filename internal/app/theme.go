package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The iOS app's tokens, light and dark; the accent is the system's.
var (
	cCanvas      = s.LightDark(s.Hex("#F4F2ED"), s.Hex("#18171C"))
	cCard        = s.LightDark(s.Hex("#FBFAF7"), s.Hex("#212025"))
	cChip        = s.LightDark(s.Hex("#ECEAE5"), s.Hex("#2C2B2F"))
	cInk         = s.LightDark(s.Hex("#1B1A1E"), s.Hex("#F4F3F1"))
	cText        = s.LightDark(s.Hex("#3A393E"), s.Hex("#D6D5D9"))
	cSecondary   = s.LightDark(s.Hex("#6A696F"), s.Hex("#A9A8AD"))
	cTertiary    = s.LightDark(s.Hex("#8A898F"), s.Hex("#86858B"))
	cAccent      = s.Palette.Accent
	cPaper       = s.LightDark(s.Hex("#FBFAF7"), s.Hex("#1D1C21"))
	cMusic       = s.LightDark(s.Hex("#1B1A1E"), s.Hex("#E8E7EA"))
	cCorrect     = s.LightDark(s.Hex("#2F8A71"), s.Hex("#62B9A1"))
	cWrong       = s.LightDark(s.Hex("#B4532A"), s.Hex("#E8875F"))
	cMissed      = s.LightDark(s.Hex("#9A7418"), s.Hex("#D2B56B"))
	cCursor      = s.Palette.Accent.Alpha(0.32)
	cLoop        = s.Palette.Accent.Alpha(0.11)
	cAccentDim   = s.Palette.Accent.Alpha(0.18)
	cWhiteKey    = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#E9E8EC"))
	cBlackKey    = s.LightDark(s.Hex("#1B1A1E"), s.Hex("#0E0D11"))
	cAccentMark  = s.Palette.Accent.Alpha(0.55)
	cCorrectMark = s.LightDark(s.RGBA(0x2F, 0x8A, 0x71, 0.6), s.RGBA(0x62, 0xB9, 0xA1, 0.6))
	cTagBg       = s.LightDark(s.RGBA(255, 255, 255, 0.92), s.RGBA(20, 20, 20, 0.88))
	cKeyLine     = s.LightDark(s.Hex("#C9C7C1"), s.Hex("#5A595F"))
)

func themes() (light, dark *ui.Theme) {
	l := *ui.LightTheme()
	l.Background, l.Surface, l.Text, l.TextMuted = s.Hex("#F4F2ED"), s.Hex("#FBFAF7"), s.Hex("#1B1A1E"), s.Hex("#6A696F")
	d := *ui.DarkTheme()
	d.Background, d.Surface, d.Text, d.TextMuted = s.Hex("#18171C"), s.Hex("#212025"), s.Hex("#F4F3F1"), s.Hex("#A9A8AD")
	l.Radius, d.Radius = 8, 8
	return &l, &d
}

var (
	sFill    = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	sCard    = s.Of(s.Background(cCard), s.Radius(14), s.Padding(16), s.Gap(10))
	sTitle   = s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(cInk))
	sH2      = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(cInk))
	sBody    = s.Of(s.FontSize(14), s.TextColor(cText))
	sMuted   = s.Of(s.FontSize(13), s.TextColor(cSecondary))
	sSmall   = s.Of(s.FontSize(12), s.TextColor(cTertiary))
	sRow     = s.Of(s.Gap(8), s.Align(s.Center))
	sBigNum  = s.Of(s.FontSize(34), s.FontWeight(s.Bold), s.TextColor(cInk))
	sChip    = s.Of(s.Background(cChip), s.Radius(999), s.PaddingX(10), s.PaddingY(4), s.FontSize(13), s.TextColor(cText))
	sSection = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cTertiary))
)
