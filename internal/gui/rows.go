package gui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Settings rows (doc/en-us/gui.md, "Design"): Settings, a distribution's
// settings and the WSL Containers file are groups of rows, each a title
// and a sentence with its control at the end.

// focusTime is how long a setting found by search stays tinted.
const focusTime = 2 * time.Second

// rowGroup is a titled group of rows in one card, lines between them.
func rowGroup(title string, fn func()) ui.Element {
	return ui.Column().Style(fill, s.Gap(sp2)).Children(func() {
		if title != "" {
			eyebrowText(title).Style(s.Padding(0, 4))
		}
		ui.Column().Style(fill, s.Radius(radiusCard), s.BorderWidth(1), s.BorderColor(colBorder), s.Background(colPane),
			s.Overflow(s.Clip)).Dividers(s.Rule{Width: 1, Color: colLine}).Children(fn)
	})
}

// settingRow is one setting: an icon tile (nil for none), its title and
// help, and its control. tint, when not nil, tints the row while it holds
// (a changed field, a setting search found).
func settingRow(icon *ui.SVG, title, help string, tint func() tone, control func()) ui.Element {
	r := ui.Row().Style(fill, s.Gap(sp3), s.Padding(sp3, sp4), s.MinHeight(settingsRowH), s.Align(s.Center))
	if tint != nil {
		r.Style(s.Dynamic(func() s.Attr {
			switch k := tint(); k {
			case toneNeutral:
				return s.Of()
			default:
				return s.Background(toneSoft(k).Alpha(0.6))
			}
		}))
	}
	return r.Children(func() {
		if icon != nil {
			bg, ink := tileColors(tileNeutral)
			ui.Row().Style(sq(30), s.Radius(radiusCard-1), s.Background(bg), s.TextColor(ink), s.Justify(s.Center),
				s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(icon).Style(sq(15))
			})
		}
		ui.Column().Style(grow, s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontWeight(s.Medium))
			if help != "" {
				small(help)
			}
		})
		if control != nil {
			ui.Row().Style(rowGap, s.NoShrink(true), s.MaxWidth(420)).Children(control)
		}
	})
}

// settingBlock is a row of its own under a setting, for a wide control (a
// path field).
func settingBlock(fn func()) ui.Element {
	return ui.Row().Style(fill, s.Gap(sp2), s.Padding(0, sp4, sp3, 58)).Children(fn)
}

// pageIntro is the title and sentence over a Settings section.
func pageIntro(title, about string) ui.Element {
	return ui.Column().Style(s.Gap(4), s.Padding(0, 0, sp2, 0)).Children(func() {
		ui.Text(title).Style(pageTitle)
		if about != "" {
			muted(about)
		}
	})
}
