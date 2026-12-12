package gui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestScreenshots renders every page, the settings sheet and dark mode
// with fixture data into $WSLPILOT_SHOTS, for checking the layout by eye
// against the design.
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("WSLPILOT_SHOTS")
	if dir == "" {
		t.Skip("set WSLPILOT_SHOTS to a folder")
	}
	os.MkdirAll(dir, 0o755)
	a, _, _ := testApp(t)
	withWSLc(a)
	a.k.Projects.Save(demoProject(t))
	writeVersions(t, a, "wslpilot-test-vhd", 3)
	tt := ui.NewTester(a.View, 1440, 900)
	shot := func(name string) {
		frames(tt, 30)
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, tt.Image())
		f.Close()
	}
	pages := func(suffix string) {
		a.show(PageDashboard)
		shot("dashboard" + suffix)
		a.show(PageWSL)
		settle(t, tt, func() bool { return len(a.wsl.distros) > 0 })
		a.wsl.sel.Set("Debian")
		shot("wsl" + suffix)
		a.openWSLDialog("compact", "Debian")
		shot("wsl-compact" + suffix)
		a.wsl.open.Set(false)
		a.distroSettings("Debian", 0)
		shot("distro-settings" + suffix)
		a.wsl.settingsFor.Set("")
		a.show(PageWSLc)
		settle(t, tt, func() bool { return a.ctr.loaded })
		a.ctr.sel.Set(a.ctr.visible()[0].ID)
		shot("containers" + suffix)
		a.ctr.tab.Set(1)
		shot("images" + suffix)
		a.ctr.tab.Set(0)
		a.show(PageCompose)
		a.cmp.sel.Set("")
		settle(t, tt, func() bool { return a.cmp.loaded })
		shot("compose-list" + suffix)
		a.cmp.sel.Set(a.cmp.projects[0].ID)
		shot("compose" + suffix)
		a.show(PageVolumes)
		settle(t, tt, func() bool { return a.vol.loaded })
		shot("volumes" + suffix)
		a.openImport()
		shot("volumes-import" + suffix)
		a.vol.importing.Set(false)
		a.show(PageBackups)
		settle(t, tt, func() bool { return a.bk.loaded && len(a.bk.groups) > 0 })
		a.bk.gsel.Set(groupKey(a.bk.groups[0]))
		shot("backups" + suffix)
		a.bk.view.Set(1)
		shot("plans" + suffix)
		a.bk.view.Set(0)
		a.show(PageTerminal)
		shot("terminal" + suffix)
		a.show(PageTasks)
		shot("tasks" + suffix)
		a.show(PageDashboard)
		for _, sec := range []settingsSection{setGeneral, setBackups, setContainers, setAbout} {
			a.openSettings(sec)
			shot("settings-" + itoa(int(sec)) + suffix)
		}
		a.settingsOpen.Set(false)
		a.palette.open.Set(true)
		shot("palette" + suffix)
		a.palette.open.Set(false)
	}
	pages("")
	tt.SetDark(true)
	pages("-dark")
}
