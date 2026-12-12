// Package gui is WSLPilot's native interface: a sidebar of pages and the
// views of each, on MyGo's retained UI. Views run once and bind to the
// App's signals; every probe or command runs on a goroutine and publishes
// its result through the window's Update (see doc/en-us/architecture.md).
package gui

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/capability"
	"github.com/YuanZhe-99/WSLPilot/internal/core"
)

// Page IDs, also the sidebar item IDs.
const (
	PageDashboard = "dashboard"
	PageWSL       = "wsl"
	PageWSLc      = "wslc"
	PageCompose   = "compose"
	PageVolumes   = "volumes"
	PageBackups   = "backups"
	PageTerminal  = "terminal"
	PageTasks     = "tasks"
)

// probeTimeout bounds one capability probe; wslc may need to start its
// session manager on the first call.
const probeTimeout = 30 * time.Second

// commandTimeout bounds one short list or inspect command.
const commandTimeout = 60 * time.Second

// App is the GUI state. Loaded data lives in plain fields of the page
// structs, written on the UI thread only; rev counts their changes, and
// the views' data regions (ui.Dynamic) follow it. What a control edits
// lives in signals of its own, so typing never rebuilds a region.
type App struct {
	// page is the page shown, also the sidebar's selection.
	page *ui.Signal[string]
	// rev changes whenever loaded data or a page's plain state changes
	// (changed); jobRev whenever a job starts, progresses or ends.
	rev    *ui.Signal[int]
	jobRev *ui.Signal[int]

	// bg counts background work started by async, so tests can wait for
	// it before their temporary folders go away.
	bg sync.WaitGroup

	probing bool
	report  *capability.Report

	k      *core.Core
	host   Host
	probe  func(context.Context) capability.Report
	update func(func())

	// ui is the window's context once the view ran (toasts); toasts wait
	// in pending until then.
	ui      *ui.Context
	pending []toast

	confirm confirmState
	palette paletteState

	// settingsOpen shows the Settings sheet at settingsAt.
	settingsOpen *ui.Signal[bool]
	settingsAt   *ui.Signal[settingsSection]
	settingsQ    *ui.Signal[string]
	// rail is the sidebar folded to its icons (settings.json "sidebarRail").
	rail *ui.Signal[bool]

	upd updateState

	// hidden is true while the window is closed into the tray.
	hidden bool

	wsl      wslPage
	ctr      containersPage
	vol      volumesPage
	bk       backupsPage
	cmp      composePage
	term     terminalPage
	settings settingsPage
}

// toast is a message waiting for the window.
type toast struct {
	text  string
	error bool
}

// New returns the GUI state.
//
// Inputs: k holds the services (fakes in tests); host gives the window's
// system services (file dialogs, terminals); update runs a function on
// the UI thread (mygo.Window.Update in the app).
func New(k *core.Core, host Host, update func(func())) *App {
	a := &App{
		page:         ui.NewSignal(PageDashboard),
		rev:          ui.NewSignal(0),
		jobRev:       ui.NewSignal(0),
		k:            k,
		host:         host,
		update:       update,
		settingsOpen: ui.NewSignal(false),
		settingsAt:   ui.NewSignal(setGeneral),
		settingsQ:    ui.NewSignal(""),
		rail:         ui.NewSignal(false),
	}
	a.probe = k.Prober.Probe
	k.Jobs.OnChange = func() { a.update(a.jobsChanged) }
	k.Jobs.OnFinish = a.jobFinished
	a.confirm.init()
	a.palette.init()
	a.wsl.init()
	a.ctr.init()
	a.vol.init()
	a.bk.init()
	a.cmp.init()
	a.settings.init()
	a.upd.init()
	a.loadPrefs()
	a.rail.Set(a.settings.prefs.SidebarRail)
	return a
}

// SetUpdate replaces the UI-thread hand-off, once the window exists.
func (a *App) SetUpdate(update func(func())) { a.update = update }

// changed tells the views that plain state changed.
// Notes: call it on the UI thread, from a handler or an update.
func (a *App) changed() { a.rev.Set(a.rev.Peek() + 1) }

// jobsChanged tells the job views that a job changed.
func (a *App) jobsChanged() { a.jobRev.Set(a.jobRev.Peek() + 1) }

// show goes to a page.
func (a *App) show(page string) { a.page.Set(page) }

// Refresh starts a capability probe unless one is running.
//
// Side effects: runs wsl.exe and wslc.exe on a goroutine; the report reaches
// the view through update.
func (a *App) Refresh() {
	if a.probing {
		return
	}
	a.probing = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		defer cancel()
		r := a.probe(ctx)
		a.update(func() {
			a.report = &r
			a.probing = false
			a.changed()
		})
	}()
}

// async runs fn on a goroutine with a command timeout; the function fn
// returns is applied on the UI thread, after which the views follow.
func (a *App) async(fn func(ctx context.Context) func()) {
	a.bg.Add(1)
	go func() {
		defer a.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		apply := fn(ctx)
		a.update(func() {
			if apply != nil {
				apply()
			}
			a.changed()
		})
	}()
}

// notify shows a toast (an error stays until dismissed).
// Notes: call it on the UI thread.
func (a *App) notify(text string, isError bool) {
	if a.ui == nil {
		a.pending = append(a.pending, toast{text, isError})
		return
	}
	if isError {
		a.ui.AddToast(ui.Toast{Title: text, Type: "error"})
		return
	}
	a.ui.Toast(text)
}

// SetHidden records whether the window is closed into the tray.
func (a *App) SetHidden(h bool) { a.hidden = h }

// Prefs returns the stored preferences (theme, close behavior, updates).
func (a *App) Prefs() Prefs {
	a.loadPrefs()
	return a.settings.prefs
}

// TakeRelaunchHidden reports whether the window should stay hidden after
// an update relaunch, and clears the flag.
func (a *App) TakeRelaunchHidden() bool {
	a.loadPrefs()
	h := a.settings.prefs.RelaunchHidden
	if h {
		a.settings.prefs.RelaunchHidden = false
		a.k.SavePrefs(a.settings.prefs)
	}
	return h
}

// LoginToTray reports whether a start at sign-in keeps the window closed
// (Settings › General, "Start in the tray"; on unless turned off).
func (a *App) LoginToTray() bool {
	a.loadPrefs()
	return !a.settings.prefs.LoginWindow
}

// CloseHint reports whether to tell the user once that closing the window
// keeps WSLPilot in the tray, and records that it was told.
func (a *App) CloseHint() bool {
	a.loadPrefs()
	p := &a.settings.prefs
	if p.CloseHinted || p.CloseQuits {
		return false
	}
	p.CloseHinted = true
	a.k.SavePrefs(*p)
	return true
}

// OpenUpdates opens Settings at About & updates and checks now (the tray's
// "Check for updates").
// Notes: call it on the UI thread.
func (a *App) OpenUpdates() {
	a.openSettings(setAbout)
	if a.host != nil && a.host.UpdatesEnabled() {
		go a.checkUpdate(context.Background(), true)
	}
}
