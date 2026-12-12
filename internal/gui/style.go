package gui

import (
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The design's layout tokens (doc/en-us/gui.md, "Design"): spacing on a
// 4-point grid, radii of 4 for controls, 8 for cards and 12 for sheets.
const (
	sp1 float32 = 4
	sp2 float32 = 8
	sp3 float32 = 12
	sp4 float32 = 16
	sp5 float32 = 24
	sp6 float32 = 32

	radiusControl float32 = 4
	radiusCard    float32 = 8
	radiusSheet   float32 = 12

	sidebarWidth  float32 = 232
	railWidth     float32 = 56 // the sidebar folded to its icons
	railButton    float32 = 36
	paneMargin    float32 = 8  // around the pane, where Mica shows
	paneHeaderH   float32 = 64 // the pane's header, which is the title bar
	panePadX      float32 = 24
	navRowH       float32 = 32
	navIconSize   float32 = 16
	winButtonW    float32 = 44 // a window button the view draws on Windows
	winButtonH    float32 = 32
	winGlyph      float32 = 10
	masterWidth   float32 = 280 // the list of a master–detail page
	asideWidth    float32 = 320 // the column beside a page's main column
	dialogWidth   float32 = 520
	drawerWidth   float32 = 420
	editorHeight  float32 = 360
	rowH          float32 = 44 // a row of a list
	tileSmall     float32 = 28 // an identity tile in a list
	tileLarge     float32 = 52 // an identity tile in a hero
	barH          float32 = 8
	settingsNavW  float32 = 248
	settingsRowH  float32 = 56
	rowControlW   float32 = 220
	consoleHeight float32 = 260

	sizeTitle   float32 = 22 // a page's title
	sizeObject  float32 = 20 // an object's name in its hero
	sizeHeading float32 = 15 // a card's title
	sizeBody    float32 = 14
	sizeSmall   float32 = 13
	sizeEyebrow float32 = 12 // uppercase section labels
	sizeStat    float32 = 28 // a KPI tile's number
)

// sq is a square of side v.
func sq(v float32) s.Attr { return s.Size(v, s.Length(v)) }

// ownWindowButtons: on Windows the view draws minimize, maximize and close
// at the end of the pane header (the title bar is hidden).
var ownWindowButtons = runtime.GOOS == "windows"

// The design's colors, light and dark (doc/en-us/gui.md, "Design").
var (
	colMica       = s.LightDark(s.Hex("#EEF1F5"), s.Hex("#1A1B1F"))
	colPane       = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#24252A"))
	colInset      = s.LightDark(s.Hex("#F7F8FA"), s.Hex("#202126"))
	colInk        = s.LightDark(s.Hex("#17181C"), s.Hex("#EDEEF1"))
	colMuted      = s.LightDark(s.Hex("#5B6170"), s.Hex("#A6ACB8"))
	colMuted2     = s.LightDark(s.Hex("#4A505E"), s.Hex("#B9BEC8"))
	colBorder     = s.LightDark(s.Hex("#E3E6EB"), s.Hex("#34363D"))
	colLine       = s.LightDark(s.Hex("#F0F2F5"), s.Hex("#2E3036"))
	colHover      = s.LightDark(s.Hex("#F1F3F6"), s.Hex("#2E3036"))
	colPressed    = s.LightDark(s.Hex("#E3E7EE"), s.Hex("#34363D"))
	colAccent     = s.LightDark(s.Hex("#2457D6"), s.Hex("#7AA2F7"))
	colOnAccent   = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#0E1A33"))
	colAccentSoft = s.LightDark(s.Hex("#E8EEFC"), s.Hex("#263252"))
	colAccentInk  = s.LightDark(s.Hex("#1C46B0"), s.Hex("#A9C3FF"))
	colAccentTint = s.LightDark(s.Hex("#F4F7FE"), s.Hex("#222B40"))
	colGood       = s.LightDark(s.Hex("#1E7B3E"), s.Hex("#4CC37A"))
	colGoodSoft   = s.LightDark(s.Hex("#E6F4EA"), s.Hex("#1F3328"))
	colWarn       = s.LightDark(s.Hex("#B86E00"), s.Hex("#E8A33A"))
	colWarnInk    = s.LightDark(s.Hex("#8A5300"), s.Hex("#F2C46B"))
	colWarnSoft   = s.LightDark(s.Hex("#FCF0D9"), s.Hex("#3A2F1B"))
	colDanger     = s.LightDark(s.Hex("#B42318"), s.Hex("#F28B82"))
	colDangerSoft = s.LightDark(s.Hex("#FDECEA"), s.Hex("#3D2220"))
	colReclaim    = s.Hex("#E7B44A")
	colOnDisk     = s.LightDark(s.Hex("#C9D3E6"), s.Hex("#4A5060"))
	colTrack      = s.LightDark(s.Hex("#EDEFF3"), s.Hex("#303238"))
	colConsole    = s.Hex("#16171B")
	colConsoleInk = s.Hex("#D9DCE3")
	colConsoleDim = s.Hex("#8B91A0")
	colConsoleErr = s.Hex("#F28B82")
	colScrim      = s.RGBA(10, 12, 18, 0.38)
	colShadow     = s.LightDark(s.RGBA(16, 24, 40, 0.08), s.RGBA(0, 0, 0, 0.35))
	colCloseHover = s.RGB(196, 43, 28)
	colWhite      = s.RGB(255, 255, 255)
)

// theme returns MyGo's theme in the design's colors: controls, focus and
// selection follow the accent, and Palette tokens resolve to the design's.
// Inputs: dark picks the dark appearance.
func theme(dark bool) *ui.Theme {
	t := ui.LightTheme()
	pick := func(c s.Color) s.Color {
		l, d, ok := c.Pair()
		if !ok {
			return c
		}
		if dark {
			return d
		}
		return l
	}
	if dark {
		t = ui.DarkTheme()
	}
	t.Background = pick(colPane)
	t.Surface = pick(colPane)
	t.SurfaceHover = pick(colHover)
	t.SurfacePressed = pick(colPressed)
	t.Border = pick(s.LightDark(s.Hex("#DADEE5"), s.Hex("#3A3C44")))
	t.BorderStrong = pick(s.LightDark(s.Hex("#C9D3E6"), s.Hex("#4A5060")))
	t.Text = pick(colInk)
	t.TextMuted = pick(colMuted)
	t.Accent = pick(colAccent)
	t.AccentHover = pick(s.LightDark(s.Hex("#1F4CC0"), s.Hex("#8DB0F8")))
	t.AccentPressed = pick(s.LightDark(s.Hex("#1C46B0"), s.Hex("#A9C3FF")))
	t.AccentText = pick(colOnAccent)
	t.Danger = pick(colDanger)
	t.Warning = pick(colWarn)
	t.Success = pick(colGood)
	t.Radius = radiusControl
	t.FontSize = sizeBody
	return t
}

// tone is the meaning a pill, dot or callout carries.
type tone int

const (
	toneNeutral tone = iota
	toneAccent
	toneGood
	toneWarn
	toneBad
)

// toneInk is a tone's text and dot color; toneSoft its background.
func toneInk(k tone) s.Color {
	switch k {
	case toneAccent:
		return colAccentInk
	case toneGood:
		return colGood
	case toneWarn:
		return colWarnInk
	case toneBad:
		return colDanger
	}
	return colMuted
}

func toneSoft(k tone) s.Color {
	switch k {
	case toneAccent:
		return colAccentSoft
	case toneGood:
		return colGoodSoft
	case toneWarn:
		return colWarnSoft
	case toneBad:
		return colDangerSoft
	}
	return colTrack
}

// toneDot is a state dot's color (stronger than toneInk for warnings).
func toneDot(k tone) s.Color {
	switch k {
	case toneWarn:
		return colWarn
	case toneNeutral:
		return s.LightDark(s.Hex("#9AA1AE"), s.Hex("#6B7180"))
	}
	return toneInk(k)
}

// Identity tiles: the colored squares that tell objects apart at a glance.
type tileKind int

const (
	tileDistro tileKind = iota
	tileUbuntu
	tileDebian
	tileAlpine
	tileContainer
	tilePurple // Compose projects and volumes
	tileNeutral
)

// tileColors returns a tile's background and ink.
func tileColors(k tileKind) (bg, ink s.Color) {
	switch k {
	case tileUbuntu:
		return s.LightDark(s.Hex("#FCE8DE"), s.Hex("#3B2A20")), s.LightDark(s.Hex("#B43F0E"), s.Hex("#F5A27A"))
	case tileDebian:
		return s.LightDark(s.Hex("#F9E3E9"), s.Hex("#3A2229")), s.LightDark(s.Hex("#A3123A"), s.Hex("#F08AA5"))
	case tileAlpine:
		return s.LightDark(s.Hex("#DDEBF3"), s.Hex("#1E3140")), s.LightDark(s.Hex("#0D597F"), s.Hex("#8CC8EA"))
	case tileContainer:
		return s.LightDark(s.Hex("#E6F1EA"), s.Hex("#1F3328")), s.LightDark(s.Hex("#2F6B45"), s.Hex("#7FD3A0"))
	case tilePurple:
		return s.LightDark(s.Hex("#ECE8F7"), s.Hex("#2D2842")), s.LightDark(s.Hex("#5B3FA8"), s.Hex("#B9A6F2"))
	case tileNeutral:
		return colTrack, colMuted2
	}
	return colAccentSoft, colAccentInk
}

// distroTile picks a distribution's tile from its flavor or name.
func distroTile(flavor, name string) tileKind {
	for _, v := range []string{flavor, name} {
		switch v = strings.ToLower(v); {
		case strings.Contains(v, "ubuntu"):
			return tileUbuntu
		case strings.Contains(v, "debian"), strings.Contains(v, "kali"):
			return tileDebian
		case strings.Contains(v, "alpine"):
			return tileAlpine
		}
	}
	return tileDistro
}

// Shared styles.
var (
	fill      = s.Of(s.Width(s.Fill))
	grow      = s.Of(s.Grow(1), s.MinWidth(0))
	growY     = s.Of(s.Grow(1), s.MinHeight(0))
	row       = s.Of(s.Direction(s.Horizontal), s.Align(s.Center))
	rowGap    = s.Of(row, s.Gap(sp2))
	colGap    = s.Of(s.Gap(sp2))
	oneLine   = s.Of(s.SingleLine(true))
	textMuted = s.Of(s.TextColor(colMuted))
	textSmall = s.Of(s.FontSize(sizeSmall), s.TextColor(colMuted))
	textBold  = s.Of(s.FontWeight(s.Semibold))
	mono      = s.Of(s.Font("monospace"), s.FontSize(sizeSmall))
	eyebrow   = s.Of(s.FontSize(sizeEyebrow), s.FontWeight(s.Semibold), s.TextColor(colMuted), s.LetterSpacing(0.4))
	pageTitle = s.Of(s.FontSize(sizeTitle), s.FontWeight(650), s.TextColor(colInk))
	objTitle  = s.Of(s.FontSize(sizeObject), s.FontWeight(650), s.TextColor(colInk))
	heading   = s.Of(s.FontSize(sizeHeading), s.FontWeight(s.Semibold), s.TextColor(colInk))
	cardLook  = s.Of(s.Padding(sp4+2), s.Gap(sp3), s.Radius(radiusCard), s.Background(colPane),
		s.BorderWidth(1), s.BorderColor(colBorder))
	insetLook = s.Of(s.Padding(sp3), s.Gap(sp2), s.Radius(radiusCard), s.Background(colInset))
	linkLook  = s.Of(s.FontSize(sizeSmall), s.FontWeight(s.Semibold), s.TextColor(colAccent),
		s.Hover(s.Underline(true)), s.Cursor(s.CursorPointer))
	hoverRow  = s.Of(s.Radius(radiusCard-2), s.Hover(s.Background(colHover)), s.Pressed(s.Background(colPressed)))
	dangerBtn = s.Of(s.TextColor(colDanger), s.BorderColor(s.LightDark(s.Hex("#F1C4BF"), s.Hex("#5A2E2A"))),
		s.Hover(s.Background(colDangerSoft)))
)
