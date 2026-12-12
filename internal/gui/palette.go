package gui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// paletteState is the command palette (Ctrl+K, and the sidebar's search
// field): the pages, the common actions and a terminal for each
// distribution, searched by name.
type paletteState struct {
	open *ui.Signal[bool]
	pal  *command.State
}

// init makes the palette's state.
func (p *paletteState) init() {
	p.pal = command.NewState()
	p.open = p.pal.Open
}

// paletteItems are the palette's commands; their IDs say what to do
// ("page:wsl", "term:Debian", "act:install").
func (a *App) paletteItems() []command.Item {
	a.rev.Get()
	go2 := L.PalettePage()
	items := []command.Item{
		{ID: "page:" + PageDashboard, Title: L.NavDashboard(), Detail: go2},
		{ID: "page:" + PageWSL, Title: L.NavWSL(), Detail: go2, Keywords: "distributions linux"},
		{ID: "page:" + PageWSLc, Title: L.NavWSLc(), Detail: go2, Keywords: "docker images"},
		{ID: "page:" + PageCompose, Title: L.NavCompose(), Detail: go2, Keywords: "projects"},
		{ID: "page:" + PageVolumes, Title: L.NavVolumes(), Detail: go2},
		{ID: "page:" + PageBackups, Title: L.NavBackups(), Detail: go2, Keywords: "restore plans"},
		{ID: "page:" + PageTerminal, Title: L.NavTerminal(), Detail: go2},
		{ID: "page:" + PageTasks, Title: L.NavTasks(), Detail: go2, Keywords: "jobs"},
		{ID: "act:settings", Title: L.NavSettings(), Keywords: "preferences options", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyComma}},
		{ID: "act:install", Title: L.WSLInstall(), Keywords: "distribution add"},
		{ID: "act:shutdown", Title: L.WSLShutdown(), Keywords: "stop all"},
	}
	if a.report != nil && a.report.HasWSLc() {
		items = append(items,
			command.Item{ID: "act:run", Title: L.DashRunContainer(), Keywords: "container image"},
			command.Item{ID: "act:import", Title: L.DashImportTar(), Keywords: "volume tar"},
		)
	}
	for _, d := range a.wsl.distros {
		items = append(items, command.Item{ID: "term:" + d.Name, Title: L.DashOpenTerminal(d.Name), Keywords: "shell " + d.Flavor})
	}
	if a.host != nil && a.host.UpdatesEnabled() {
		items = append(items, command.Item{ID: "act:updates", Title: L.UpdCheckNow()})
	}
	return items
}

// commandPalette draws the palette and runs what is chosen.
func (a *App) commandPalette() {
	p := &a.palette
	p.pal.Placeholder = L.PaletteOpen()
	command.Palette(p.pal, a.paletteItems, func(id string) {
		kind, arg, _ := strings.Cut(id, ":")
		switch kind {
		case "page":
			a.show(arg)
		case "term":
			a.openTerminal(arg, distroShell(arg))
		case "act":
			switch arg {
			case "settings":
				a.openSettings(setGeneral)
			case "install":
				a.show(PageWSL)
				a.openInstall()
			case "shutdown":
				a.askShutdown()
			case "run":
				a.show(PageWSLc)
				a.openRun("")
			case "import":
				a.show(PageVolumes)
				a.openImport()
			case "updates":
				a.OpenUpdates()
			}
		}
	})
}
