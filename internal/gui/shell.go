package gui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// TitleBarOptions hides the system title bar: the pane's header takes its
// place (doc/en-us/gui.md, "Window"). On Windows the view draws minimize,
// maximize and close at the end of the header; the window keeps its
// resizing edges, shadow and corners, and Mica shows around the pane.
// Inputs: o, the window's other options.
// Returns: o with the title-bar fields set.
func TitleBarOptions(o mygo.WindowOptions) mygo.WindowOptions {
	o.TitleBarStyle = mygo.TitleBarHidden
	o.TitleBarHeight = int(paneMargin + paneHeaderH)
	o.HideWindowButtons = ownWindowButtons
	o.Vibrancy = mygo.VibrancyMica
	return o
}

// The shell's looks.
var (
	windowLook = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	sideLook   = s.Of(s.Width(sidebarWidth), s.NoShrink(true), s.Padding(sp3, sp3, sp3, sp3), s.Gap(2))
	paneLook   = s.Of(s.Grow(1), s.MinWidth(0), s.Margin(paneMargin, paneMargin, paneMargin, 0), s.Radius(radiusCard),
		s.Background(colPane), s.BorderWidth(1), s.BorderColor(colBorder), s.Overflow(s.Clip),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: colShadow}))
	navLook = s.Of(row, s.Gap(10), s.Height(navRowH), s.Padding(0, 10), s.Radius(6), s.Width(s.Fill),
		s.TextColor(colMuted2), s.Hover(s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.04), s.RGBA(255, 255, 255, 0.05)))))
	// navOn draws over Selected's accent fill: the design's quiet pill.
	navOn = s.Checked(s.Background(colPane), s.TextColor(colInk), s.FontWeight(s.Semibold),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: colShadow}))
	navCount  = s.Of(s.FontSize(sizeEyebrow), s.TextColor(colMuted), s.NoShrink(true))
	headLook  = s.Of(row, s.Height(paneHeaderH), s.NoShrink(true), s.Padding(0, sp2, 0, panePadX), s.Gap(sp3))
	bodyLook  = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(0, panePadX, panePadX, panePadX), s.Gap(sp4))
	searchBox = s.Of(row, s.Gap(sp2), s.Height(32), s.Padding(0, 10), s.Radius(6), s.Margin(sp2, 0, sp3, 0),
		s.Background(s.LightDark(s.RGBA(255, 255, 255, 0.7), s.RGBA(255, 255, 255, 0.06))), s.BorderWidth(1),
		s.BorderColor(colBorder), s.TextColor(colMuted), s.Width(s.Fill), s.Hover(s.BorderColor(s.Palette.BorderStrong)))
)

// View builds the window: the sidebar on the window's material and beside
// it one pane whose header is the title bar; Settings, the command palette
// and dialogs go over everything.
func (a *App) View() {
	c := ui.Current()
	a.ui = c
	c.SetThemes(theme(false), theme(true))
	if len(a.pending) > 0 {
		c.Post(func() {
			for _, t := range a.pending {
				a.notify(t.text, t.error)
			}
			a.pending = nil
		})
	}
	ui.Effect(func() {
		if c.Vibrancy().Get() {
			c.Root().Style(s.Background(s.Transparent))
		} else {
			c.Root().Style(s.Background(colMica))
		}
	})
	ui.Row().Style(windowLook).Children(func() {
		ui.DynamicOn(a.rail.Get, func(rail bool) {
			if rail {
				a.railBar()
				return
			}
			a.sidebar()
		})
		ui.Column().Style(paneLook).Children(func() {
			ui.DynamicOn(a.page.Get, func(page string) {
				switch page {
				case PageWSL:
					a.wslView()
				case PageWSLc:
					a.containersView()
				case PageCompose:
					a.composeView()
				case PageVolumes:
					a.volumesView()
				case PageBackups:
					a.backupsView()
				case PageTerminal:
					a.terminalView()
				case PageTasks:
					a.tasksView()
				default:
					a.dashboard()
				}
			})
		})
	})
	a.settingsSheet()
	a.commandPalette()
	a.confirmDialog()
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { a.palette.open.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { a.openSettings(setGeneral) })
}

// sidebar is the app's name, the search field that opens the command
// palette, and the pages in sections with their counts; at the bottom the
// state of WSL, Settings and the appearance.
func (a *App) sidebar() {
	ui.Column().Style(sideLook).Children(func() {
		ui.Row().Style(rowGap, s.Height(paneHeaderH-sp3), s.Gap(10), s.Padding(0, 6)).DragWindow().Children(func() {
			if appIcon != nil {
				ui.Image(appIcon).Style(sq(22))
			}
			ui.Text(L.AppName()).Style(s.FontSize(sizeHeading), s.FontWeight(650), grow)
			a.foldButton(true)
		})
		ui.ButtonBase().Label(L.PaletteOpen()).OnClick(func() { a.palette.open.Set(true) }).Style(searchBox).Children(func() {
			ui.Icon(iconSearch).Style(sq(14))
			ui.Text(L.PaletteOpen()).Style(grow, oneLine, s.FontSize(sizeSmall))
			ui.Text("Ctrl K").Style(s.FontSize(11), s.Padding(1, 5), s.Radius(4), s.Background(colTrack), s.TextColor(colMuted))
		})
		ui.ScrollView().Style(growY, s.Gap(2)).Children(func() {
			a.navRow(PageDashboard, iconDashboard, L.NavDashboard(), nil)
			navSection(L.NavWorkloads())
			a.navRow(PageWSL, iconWSL, L.NavWSL(), func() string {
				a.rev.Get()
				if !a.wsl.loaded {
					return ""
				}
				return itoa(len(a.wsl.distros))
			})
			a.navRow(PageWSLc, iconBox, L.NavWSLc(), func() string {
				a.rev.Get()
				if !a.ctr.loaded {
					return ""
				}
				run, all := a.ctr.counts()
				return itoa(run) + " / " + itoa(all)
			})
			a.navRow(PageCompose, iconLayers, L.NavCompose(), func() string {
				a.rev.Get()
				if !a.cmp.loaded {
					return ""
				}
				return itoa(len(a.cmp.projects))
			})
			navSection(L.NavData())
			a.navRow(PageVolumes, iconDatabase, L.NavVolumes(), nil)
			a.navRow(PageBackups, iconHistory, L.NavBackups(), nil)
			navSection(L.NavTools())
			a.navRow(PageTerminal, iconTerminal, L.NavTerminal(), func() string {
				a.rev.Get()
				if n := len(a.term.sessions); n > 0 {
					return itoa(n)
				}
				return ""
			})
			a.navTasks()
		})
		a.sidebarFooter()
	})
}

// foldButton folds the sidebar to its icons (fold) or shows it again,
// and keeps the choice.
func (a *App) foldButton(fold bool) {
	label := L.SidebarFold()
	if !fold {
		label = L.SidebarUnfold()
	}
	iconButton(iconSidebar, label, func() {
		a.rail.Set(fold)
		a.settings.prefs.SidebarRail = fold
		a.savePrefs()
	}).Tooltip(label)
}

// railBar is the sidebar folded to its icons: unfold, the pages, and at
// the bottom Tasks and Settings.
func (a *App) railBar() {
	ui.Column().Style(s.Width(railWidth), s.NoShrink(true), s.Height(s.Fill), s.Padding(sp3, 0), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Height(paneHeaderH-sp3), fill, s.Justify(s.Center), s.Align(s.Center)).DragWindow().Children(func() {
			a.foldButton(false)
		})
		for _, it := range []struct {
			page  string
			icon  *ui.SVG
			label string
		}{{PageDashboard, iconDashboard, L.NavDashboard()}, {PageWSL, iconWSL, L.NavWSL()}, {PageWSLc, iconBox, L.NavWSLc()},
			{PageCompose, iconLayers, L.NavCompose()}, {PageVolumes, iconDatabase, L.NavVolumes()}, {PageBackups, iconHistory, L.NavBackups()},
			{PageTerminal, iconTerminal, L.NavTerminal()}, {PageTasks, iconTasks, L.NavTasks()}} {
			ui.ButtonBase().Label(it.label).Tooltip(it.label).OnClick(func() { a.show(it.page) }).Style(sq(railButton), s.Radius(6),
				s.Justify(s.Center), s.Align(s.Center), s.TextColor(colMuted), s.Hover(s.Background(colHover)),
				s.Checked(s.Background(colPane), s.TextColor(colAccent), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: colShadow}))).Children(func() {
				ui.Icon(it.icon).Style(sq(navIconSize))
			}).Selected(func() bool { return a.page.Get() == it.page })
		}
		ui.Box().Style(growY, fill).DragWindow()
		iconButton(iconSettings, L.NavSettings(), func() { a.openSettings(setGeneral) })
		a.themeButton()
	})
}

// navSection is a section title in the sidebar.
func navSection(title string) {
	ui.Text(title).Style(eyebrow, s.Padding(sp4, 10, 6, 10))
}

// navRow is a page in the sidebar; count, when not nil, gives the number
// shown at its end ("" for none).
func (a *App) navRow(page string, icon *ui.SVG, label string, count func() string) {
	ui.ButtonBase().Label(label).OnClick(func() { a.show(page) }).Style(navLook, navOn).Children(func() {
		ui.Icon(icon).Style(sq(navIconSize), s.Dynamic(func() s.Attr {
			if a.page.Get() == page {
				return s.TextColor(colAccent)
			}
			return s.TextColor(colMuted)
		}))
		ui.Text(label).Style(grow, oneLine)
		if count != nil {
			ui.Text(count).Style(navCount)
		}
	}).Selected(func() bool { return a.page.Get() == page })
}

// navTasks is the Tasks row, with an accent badge while jobs run.
func (a *App) navTasks() {
	running := func() int {
		a.jobRev.Get()
		return a.k.Jobs.Active()
	}
	ui.ButtonBase().Label(L.NavTasks()).OnClick(func() { a.show(PageTasks) }).Style(navLook, navOn).Selected(func() bool { return a.page.Get() == PageTasks }).Children(func() {
		ui.Icon(iconTasks).Style(sq(navIconSize), s.TextColor(colMuted))
		ui.Text(L.NavTasks()).Style(grow, oneLine)
		ui.Show(func() bool { return running() > 0 }, func() {
			ui.Text(func() string { return itoa(running()) }).Style(s.FontSize(11), s.FontWeight(s.Bold), s.Padding(1, 7),
				s.Radius(999), s.Background(colAccent), s.TextColor(colOnAccent))
		})
	})
}

// sidebarFooter shows whether WSL is ready, and opens Settings and
// switches the appearance.
func (a *App) sidebarFooter() {
	ui.Column().Style(s.Gap(2), s.Padding(sp2, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colBorder)).Children(func() {
		ui.Dynamic(func() {
			a.rev.Get()
			text, k := L.DashChecking(), toneNeutral
			if r := a.report; r != nil && !a.probing {
				switch {
				case r.HasWSL():
					text, k = L.SideReady(r.WSL.WSL), toneGood
				default:
					text, k = L.DashWSLMissing(), toneBad
				}
			}
			ui.Row().Style(rowGap, s.Padding(6, 10), s.Gap(sp2)).Children(func() {
				dot(k)
				ui.Text(text).Style(textSmall, oneLine)
			})
		})
		ui.Row().Style(rowGap, s.Gap(2)).Children(func() {
			ui.ButtonBase().Label(L.NavSettings()).OnClick(func() { a.openSettings(setGeneral) }).Style(navLook, grow).Children(func() {
				ui.Icon(iconSettings).Style(sq(navIconSize), s.TextColor(colMuted))
				ui.Text(L.NavSettings()).Style(grow, oneLine)
			})
			a.themeButton()
		})
	})
}

// themeButton cycles the appearance: system, light, dark.
func (a *App) themeButton() {
	icon := func() *ui.SVG {
		a.settings.theme.Get()
		switch a.settings.prefs.Theme {
		case "light":
			return iconSun
		case "dark":
			return iconMoon
		}
		return iconSunMoon
	}
	ui.Button("").Label(L.SetTheme()).Tooltip(func() string {
		a.settings.theme.Get()
		return L.SetTheme() + ": " + themeLabel(a.settings.prefs.Theme)
	}).Style(s.Padding(7), s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(colHover))).OnClick(func() {
		a.loadPrefs()
		next := map[string]string{"system": "light", "light": "dark", "dark": "system"}[a.settings.prefs.Theme]
		if next == "" {
			next = "light"
		}
		a.setTheme(next)
	}).Children(func() {
		ui.Icon(icon).Style(sq(16), s.TextColor(colMuted2))
	})
}

// paneHead is what a page's header shows: a breadcrumb (crumb and onCrumb)
// or the title with a line under it, and the page's actions.
type paneHead struct {
	crumb   string
	onCrumb func()
	title   string
	sub     func() string
	actions func()
}

// head draws a page's header: the title bar of the window. Empty parts of
// it drag the window, and on Windows the window buttons end it.
func (a *App) head(h paneHead) {
	ui.Row().Style(headLook).DragWindow().Children(func() {
		ui.Column().Style(grow, s.Gap(2)).Children(func() {
			if h.crumb != "" {
				ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
					link(h.crumb, h.onCrumb)
					ui.Icon(iconChevron).Style(sq(12), s.TextColor(colMuted))
				})
			}
			ui.Text(h.title).Style(pageTitle, oneLine)
			if h.sub != nil && h.crumb == "" {
				ui.Text(h.sub).Style(textSmall, oneLine)
			}
		})
		if h.actions != nil {
			ui.Row().Style(rowGap, s.NoShrink(true)).Children(h.actions)
		}
		a.windowButtons()
	})
}

// body is a page's content under its header; scroll makes it scroll.
func body(scroll bool, fn func()) ui.Element {
	if scroll {
		return ui.ScrollView().Style(bodyLook).Children(fn)
	}
	return ui.Column().Style(bodyLook).Children(fn)
}

// windowButtons are minimize, maximize and close, drawn on Windows where
// the title bar is hidden.
func (a *App) windowButtons() {
	if !ownWindowButtons || a.host == nil {
		return
	}
	c := ui.Current()
	btn := func(glyph func() *ui.SVG, label func() string, closeBtn bool, op WindowOp) ui.Element {
		hover := s.Hover(s.Background(colHover), s.TextColor(colInk))
		if closeBtn {
			hover = s.Hover(s.Background(colCloseHover), s.TextColor(colWhite))
		}
		return ui.ButtonBase().Label(label).Tooltip(label).OnClick(func() { a.host.Window(op) }).Style(
			s.Size(winButtonW, s.Length(winButtonH)), s.Radius(6), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
			s.TextColor(colMuted), hover).Children(func() {
			ui.Icon(glyph).Style(sq(winGlyph))
		})
	}
	ui.Box().Style(s.Size(1, s.Length(18)), s.NoShrink(true), s.Margin(0, 4), s.Background(colBorder))
	btn(func() *ui.SVG { return winMinimize }, L.WindowMinimize, false, WindowMinimize)
	btn(func() *ui.SVG {
		c.Size().Get()
		if a.host.Maximized() {
			return winRestore
		}
		return winMaximize
	}, func() string {
		c.Size().Get()
		if a.host.Maximized() {
			return L.WindowRestore()
		}
		return L.WindowMaximize()
	}, false, WindowToggleMaximize).MaximizeButton()
	btn(func() *ui.SVG { return winClose }, L.WindowClose, true, WindowClose)
}

// jobTone is the tone of a job's state.
func jobTone(st jobs.State) (string, tone) {
	switch st {
	case jobs.Running:
		return L.JobStateRunning(), toneAccent
	case jobs.Failed:
		return L.JobStateFailed(), toneBad
	case jobs.Cancelled:
		return L.JobStateCancelled(), toneNeutral
	}
	return L.JobStateDone(), toneGood
}
