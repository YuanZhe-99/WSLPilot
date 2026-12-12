package gui

import (
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// The design's building blocks (doc/en-us/gui.md, "Design"): every page is
// made of these, so pages look alike and change together.

// card is a white box with a border and an optional title row; extra draws
// at the end of the title row (a link or a pill).
// Returns: the card, whose Style merges over its look (a width, a grow).
func card(title string, extra func(), body func()) ui.Element {
	return ui.Column().BaseStyle(cardLook).Children(func() {
		if title != "" || extra != nil {
			ui.Row().Style(rowGap, fill).Children(func() {
				ui.Text(title).Style(heading, grow, oneLine)
				if extra != nil {
					extra()
				}
			})
		}
		body()
	})
}

// muted is text in the secondary color; small is smaller still.
func muted(v string) ui.Element { return ui.Text(v).Style(textMuted) }

func small(v string) ui.Element { return ui.Text(v).Style(textSmall) }

// eyebrowText is an uppercase section label, as over a group of rows.
func eyebrowText(v string) ui.Element {
	return ui.Text(strings.ToUpper(v)).Style(eyebrow, oneLine)
}

// pill is a small rounded label in a tone: a state, a kind, "Default".
func pill(text string, k tone) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeEyebrow), s.FontWeight(s.Semibold), s.Padding(2, 8),
		s.Radius(999), s.Background(toneSoft(k)), s.TextColor(toneInk(k)), oneLine, s.NoShrink(true))
}

// dot is a state dot: green for running, gray for stopped, amber or red
// for trouble.
func dot(k tone) ui.Element {
	return ui.Box().Style(sq(8), s.Radius(4), s.Background(toneDot(k)), s.NoShrink(true))
}

// stateLine is a dot and a word, as "● Running".
func stateLine(text string, k tone) ui.Element {
	return ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
		dot(k)
		ui.Text(text).Style(s.FontSize(sizeSmall), s.TextColor(colMuted2), oneLine)
	})
}

// seg is a segment of a bar: its share of the whole (0–1) and its color.
type seg struct {
	share float64
	color s.Color
}

// bar draws segments one after another on a track; shares past 1 are cut.
func bar(height float32, segs ...seg) ui.Element {
	return ui.Row().Style(fill, s.Height(height), s.Radius(height/2), s.Background(colTrack), s.Overflow(s.Clip)).Children(func() {
		left := 1.0
		for _, g := range segs {
			v := min(max(g.share, 0), left)
			left -= v
			if v <= 0 {
				continue
			}
			ui.Box().Style(s.Width(s.Percent(float32(v*100))), s.Height(s.Fill), s.Background(g.color))
		}
	})
}

// legend is a swatch and its label under a bar.
func legend(color s.Color, label string) ui.Element {
	return ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
		ui.Box().Style(sq(10), s.Radius(3), s.Background(color))
		small(label)
	})
}

// tile is an identity tile: a rounded square with a glyph or initials.
// Inputs: size in DIPs; glyph is drawn when not nil, else the initials of
// name.
func tile(k tileKind, size float32, glyph *ui.SVG, name string) ui.Element {
	bg, ink := tileColors(k)
	return ui.Row().Style(sq(size), s.Radius(size/4), s.Background(bg), s.TextColor(ink),
		s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		if glyph != nil {
			ui.Icon(glyph).Style(sq(size / 2))
			return
		}
		ui.Text(initials(name)).Style(s.FontSize(size*0.38), s.FontWeight(s.Bold), s.TextColor(ink))
	})
}

// initials are the first letters of a name's first two words, or its first
// two letters.
func initials(name string) string {
	f := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	switch {
	case len(f) >= 2:
		return strings.ToUpper(string([]rune(f[0])[:1]) + string([]rune(f[1])[:1]))
	case len(f) == 1:
		r := []rune(f[0])
		if len(r) > 1 {
			return strings.ToUpper(string(r[0])) + string(r[1])
		}
		return strings.ToUpper(string(r))
	}
	return "?"
}

// iconButton is a quiet square button with only an icon; label names it
// and shows as its tooltip.
func iconButton(icon *ui.SVG, label string, onClick func()) ui.Element {
	return ui.Button("").Label(label).Tooltip(label).Style(s.Padding(6), s.Background(s.Transparent),
		s.BorderWidth(0), s.Hover(s.Background(colHover))).OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(sq(16), s.TextColor(colMuted2))
	})
}

// button is a button with an icon before its label; primary is the page's
// one accent button.
func button(icon *ui.SVG, label string, primary bool, onClick func()) ui.Element {
	var b ui.Element
	if primary {
		b = ui.PrimaryButton("")
	} else {
		b = ui.Button("")
	}
	return b.Label(label).OnClick(onClick).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(sq(14))
		}
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// link is accent text that acts: "Open project", "Show in editor".
func link(label string, onClick func()) ui.Element {
	return ui.ButtonBase().Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(linkLook, oneLine)
	})
}

// moreButton is the "⋯" menu button of a command bar.
func moreButton(build func(m *ui.Menu)) ui.Element {
	return ui.Button("").Label(L.More()).Tooltip(L.More()).Menu(build).Children(func() {
		ui.Icon(iconMore).Style(sq(16))
	})
}

// callout is a tinted message across a page: a warning, an error, a hint;
// action, when not nil, draws its buttons at the end.
func callout(k tone, icon *ui.SVG, text string, action func()) ui.Element {
	if icon == nil {
		icon = iconInfo
	}
	return ui.Row().Style(fill, s.Gap(sp3), s.Padding(sp3, sp4), s.Radius(radiusCard), s.Background(toneSoft(k)),
		s.Align(s.Center)).Children(func() {
		ui.Icon(icon).Style(sq(16), s.TextColor(toneInk(k)), s.NoShrink(true))
		ui.Text(text).Style(grow, s.TextColor(toneInk(k)), s.FontSize(sizeSmall))
		if action != nil {
			action()
		}
	})
}

// emptyState fills a page or card with what is missing and what to do.
func emptyState(icon *ui.SVG, title, hint string, action func()) ui.Element {
	return ui.Column().Style(fill, s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(sp3), s.Padding(sp6)).Children(func() {
		tile(tileNeutral, 48, icon, "")
		ui.Text(title).Style(heading)
		ui.Text(hint).Style(textMuted, s.MaxWidth(420), s.TextAlign(s.Center))
		if action != nil {
			ui.Row().Style(rowGap).Children(action)
		}
	})
}

// kv is a label–value row of a details list.
func kv(label string, value func()) ui.Element {
	return ui.Row().Style(fill, s.Gap(sp3), s.Padding(6, 0), s.Align(s.Start)).Children(func() {
		ui.Text(label).Style(textMuted, s.Width(132), s.NoShrink(true), s.FontSize(sizeSmall))
		ui.Column().Style(grow, s.Align(s.Start), s.MinWidth(0)).Children(value)
	})
}

// kvText is kv with plain text.
func kvText(label, value string) ui.Element {
	return kv(label, func() { ui.Text(value).Style(s.FontSize(sizeSmall)).Selectable() })
}

// hero is an object's header in a detail pane: tile, name, pills and a
// line under them, with the command bar at the end.
func hero(drawTile func(), name string, pills func(), line string, commands func()) ui.Element {
	return ui.Row().Style(fill, s.Gap(sp4), s.Align(s.Center)).Children(func() {
		drawTile()
		ui.Column().Style(grow, s.Gap(4)).Children(func() {
			ui.Row().Style(rowGap, s.Gap(10)).Children(func() {
				ui.Text(name).Style(objTitle, oneLine)
				if pills != nil {
					pills()
				}
			})
			if line != "" {
				ui.Text(line).Style(textSmall, oneLine)
			}
		})
		if commands != nil {
			ui.Row().Style(rowGap, s.NoShrink(true)).Children(commands)
		}
	})
}

// stat is a cell of a stat strip: a small label over a value.
type stat struct{ label, value string }

// statStrip is a row of stats in an inset box, under a hero.
func statStrip(stats ...stat) ui.Element {
	return ui.Row().Style(fill, s.Radius(radiusCard), s.Background(colInset), s.Padding(sp3, 0)).Children(func() {
		for i, st := range stats {
			ui.Column().Style(grow, s.Basis(0), s.Gap(2), s.Padding(0, sp4), s.When(i > 0, s.BorderWidth(0, 0, 0, 1), s.BorderColor(colBorder))).Children(func() {
				small(st.label)
				ui.Text(st.value).Style(s.FontWeight(s.Semibold), oneLine)
			})
		}
	})
}

// sectionTitle is a heading inside a detail pane, with an optional line.
func sectionTitle(title, sub string) ui.Element {
	return ui.Column().Style(s.Gap(2), s.Padding(sp2, 0, 0, 0)).Children(func() {
		ui.Text(title).Style(heading)
		if sub != "" {
			small(sub)
		}
	})
}

// dialogFrame lays a dialog out: title, an optional line, the body and the
// buttons at the end (Cancel and the action).
// Inputs: ok enables the action, read where the binding needs it.
func dialogFrame(panel ui.Element, title, sub string, body func(), cancel func(), action string, ok func() bool, act func()) {
	panel.Style(s.Width(dialogWidth), s.Padding(sp5), s.Gap(sp4), s.Radius(radiusSheet))
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(650))
		if sub != "" {
			muted(sub)
		}
	})
	body()
	ui.Row().Style(fill, s.Gap(sp2), s.Justify(s.End)).Children(func() {
		ui.Button(L.Cancel()).OnClick(cancel)
		if act != nil {
			b := ui.PrimaryButton(strings.TrimSuffix(action, "…")).OnClick(act)
			if ok != nil {
				b.Disabled(func() bool { return !ok() })
			}
		}
	})
}

// field is a labeled control in a dialog.
func field(label string, control func()) ui.Element {
	return ui.Column().Style(fill, s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.FontSize(sizeSmall), s.FontWeight(s.Semibold), s.TextColor(colMuted2))
		control()
	})
}

// steps lists numbered steps, as the compaction dialog's.
func steps(items ...string) ui.Element {
	return ui.Column().Style(fill, s.Gap(sp2)).Children(func() {
		for i, it := range items {
			ui.Row().Style(fill, s.Gap(sp3), s.Align(s.Start)).Children(func() {
				ui.Text(itoa(i+1)).Style(sq(22), s.Radius(11), s.Background(colAccentSoft), s.TextColor(colAccentInk),
					s.FontSize(sizeEyebrow), s.FontWeight(s.Bold), s.TextAlign(s.Center), s.NoShrink(true), s.Padding(3, 0))
				ui.Text(it).Style(grow, s.FontSize(sizeSmall))
			})
		}
	})
}

// spinnerLine is a spinner and a word, while something loads.
func spinnerLine(text string) ui.Element {
	return ui.Row().Style(rowGap, s.Gap(10), s.Padding(sp2, 0)).Children(func() {
		ui.Spinner()
		muted(text)
	})
}

// errorText is an error sentence in the danger color.
func errorText(v string) ui.Element {
	return ui.Text(v).Style(s.TextColor(colDanger), s.FontSize(sizeSmall)).Selectable()
}

// segChoice is a segmented control over labels, bound to an index, on a
// grey track so the chosen segment stands out.
// Notes: the theme gives Surface and Background the pane's color, which
// Segmented uses for its track and its chosen segment.
func segChoice(sel *ui.Signal[int], label string, labels ...string) ui.Element {
	return ui.Segmented(sel, labels...).Label(label).Style(s.Background(colTrack), s.BorderColor(colTrack))
}

// chip is a filter chip: accent when chosen.
func chip(label string, on func() bool, onClick func()) ui.Element {
	return ui.ButtonBase().Label(label).OnClick(onClick).Style(s.Padding(4, 12), s.Radius(999), s.BorderWidth(1),
		s.FontSize(sizeSmall), s.Hover(s.Background(colHover)),
		s.Dynamic(func() s.Attr {
			if on() {
				return s.Of(s.Background(colAccentSoft), s.BorderColor(colAccentSoft), s.TextColor(colAccentInk), s.FontWeight(s.Semibold))
			}
			return s.Of(s.BorderColor(colBorder), s.TextColor(colMuted2))
		})).Children(func() {
		ui.Text(label).Style(oneLine)
	})
}
