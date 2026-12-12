package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// terminalPage holds the open terminal sessions.
type terminalPage struct {
	sessions []*termSession
	// active is the ID of the session shown.
	active *ui.Signal[int]
	nextID int
}

// termSession is one tab.
type termSession struct {
	id    int
	title string
	argv  []string
	term  Term
}

// distroShell is the argv of a shell in a distribution, in its home.
func distroShell(name string) []string {
	return []string{"wsl.exe", "--distribution", name, "--cd", "~"}
}

// openTerminal starts argv in a new terminal tab and shows the page.
// Notes: call it on the UI thread.
func (a *App) openTerminal(title string, argv []string) {
	t, err := a.host.Terminal(title, argv)
	if err != nil {
		a.notify(L.TermFailed(friendlyError(err)), true)
		return
	}
	p := &a.term
	if p.active == nil {
		p.active = ui.NewSignal(0)
	}
	p.nextID++
	p.sessions = append(p.sessions, &termSession{id: p.nextID, title: title, argv: argv, term: t})
	p.active.Set(p.nextID)
	a.changed()
	a.show(PageTerminal)
}

// closeTerminal ends a session; the one before it shows.
func (a *App) closeTerminal(id int) {
	p := &a.term
	for i, ss := range p.sessions {
		if ss.id != id {
			continue
		}
		ss.term.Close()
		p.sessions = append(p.sessions[:i], p.sessions[i+1:]...)
		if p.active.Peek() == id {
			next := 0
			if len(p.sessions) > 0 {
				next = p.sessions[max(i-1, 0)].id
			}
			p.active.Set(next)
		}
		break
	}
	a.changed()
}

// session returns the session with an ID.
func (p *terminalPage) session(id int) *termSession {
	for _, ss := range p.sessions {
		if ss.id == id {
			return ss
		}
	}
	return nil
}

// terminalView is the Terminal page: a tab strip of sessions with the
// launcher, and the active session on the console's dark ground.
func (a *App) terminalView() {
	p := &a.term
	if p.active == nil {
		p.active = ui.NewSignal(0)
	}
	if !a.wsl.loaded {
		a.loadDistros()
	}
	a.head(paneHead{title: L.NavTerminal(), sub: func() string { return L.TermSubtitle() }, actions: func() {
		button(iconPlus, L.TermNew(), true, nil).Menu(a.terminalMenu)
	}})
	ui.Dynamic(func() {
		a.rev.Get()
		if len(p.sessions) == 0 {
			body(false, func() {
				emptyState(iconTerminal, L.TermNone(), L.TermNoneHint(), func() {
					ui.Button(L.TermNew()).Menu(a.terminalMenu)
				})
			})
			return
		}
		ui.Column().Style(bodyLook, s.Gap(0)).Children(func() {
			ui.Row().Style(fill, s.Gap(4), s.Align(s.End)).Children(func() {
				for _, ss := range p.sessions {
					a.terminalTab(ss)
				}
			})
			ui.Column().Style(fill, growY, s.Padding(sp2), s.Radius(0, radiusCard, radiusCard, radiusCard), s.Background(colConsole)).Children(func() {
				ui.DynamicOn(p.active.Get, func(id int) {
					if ss := p.session(id); ss != nil {
						ss.term.View().Style(s.Width(s.Fill), s.Height(s.Fill)).AutoFocus()
					}
				})
			})
		})
	})
}

// terminalTab is a session's tab: its title (and "ended" once the program
// exited) and a close button.
func (a *App) terminalTab(ss *termSession) {
	p := &a.term
	on := func() bool { return p.active.Get() == ss.id }
	title := ss.title
	if ss.term.Done() {
		title += " · " + L.TermEnded()
	}
	ui.ButtonBase().Label(ss.title).OnClick(func() { p.active.Set(ss.id) }).Style(rowGap, s.Padding(7, 8, 7, 12),
		s.Radius(radiusCard, radiusCard, 0, 0), s.Dynamic(func() s.Attr {
			if on() {
				return s.Of(s.Background(colConsole), s.TextColor(colConsoleInk))
			}
			return s.Of(s.TextColor(colMuted), s.Hover(s.Background(colHover)))
		})).Children(func() {
		ui.Icon(iconTerminal).Style(sq(13))
		ui.Text(title).Style(s.FontSize(sizeSmall), s.NoWrap(true))
		ui.ButtonBase().Label(L.Close()).Tooltip(L.Close()).OnClick(func() { a.closeTerminal(ss.id) }).Style(sq(18),
			s.Radius(4), s.Justify(s.Center), s.Align(s.Center), s.Hover(s.Background(s.RGBA(128, 128, 128, 0.2)))).Children(func() {
			ui.Icon(iconClose).Style(sq(11))
		})
	})
}

// terminalMenu lists what a new terminal can open: the distributions, the
// running containers and PowerShell.
func (a *App) terminalMenu(m *ui.Menu) {
	for _, d := range a.wsl.distros {
		m.Item(d.Name).OnClick(func() { a.openTerminal(d.Name, distroShell(d.Name)) })
	}
	m.Separator()
	for _, c := range a.ctr.list {
		if c.Running() {
			m.Item(c.Names + " (WSLc)").OnClick(func() { a.openContainerShell(c.Names, c.ID) })
		}
	}
	m.Separator()
	m.Item("PowerShell").OnClick(func() { a.openTerminal("PowerShell", nil) })
}

// openContainerShell opens a shell in a running container.
func (a *App) openContainerShell(name, id string) {
	a.openTerminal(name, []string{"wslc.exe", "container", "exec", "--interactive", "--tty", id, "sh"})
}
