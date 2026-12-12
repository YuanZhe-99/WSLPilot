package gui

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/capability"
	"github.com/YuanZhe-99/WSLPilot/internal/compose"
	"github.com/YuanZhe-99/WSLPilot/internal/core"
	"github.com/YuanZhe-99/WSLPilot/internal/procexec"
	"github.com/YuanZhe-99/WSLPilot/internal/volume"
	"github.com/YuanZhe-99/WSLPilot/internal/wslc"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// allPages are the pages in sidebar order.
var allPages = []string{PageDashboard, PageWSL, PageWSLc, PageCompose, PageVolumes, PageBackups, PageTerminal, PageTasks}

// Every page, the settings sheet and the palette follow MyGo's rules for
// signals: no writes while a view builds, no signal read where nothing
// follows it, no Watch or Effect that reads none.
func TestPagesFollowSignalRules(t *testing.T) {
	a, _, _ := testApp(t)
	withWSLc(a)
	a.k.Projects.Save(demoProject(t))
	tt := ui.NewTester(a.View, 1300, 820)
	check := func(where string) {
		t.Helper()
		frames(tt, 20)
		if w := ours(tt.OwnedWrites()); len(w) > 0 {
			t.Errorf("%s: writes while building: %q", where, w)
		}
		if u := ours(tt.Untracked()); len(u) > 0 {
			t.Errorf("%s: reads nothing follows: %q", where, u)
		}
		if e := ours(tt.StaticEffects()); len(e) > 0 {
			t.Errorf("%s: effects that never run again: %q", where, e)
		}
	}
	for _, p := range allPages {
		a.page.Set(p)
		check(p)
	}
	a.page.Set(PageWSL)
	settle(t, tt, func() bool { return len(a.wsl.distros) > 0 })
	a.wsl.sel.Set("Debian")
	check("wsl detail")
	a.distroSettings("Debian", 0)
	check("distro settings")
	a.wsl.settingsFor.Set("")
	a.page.Set(PageWSLc)
	settle(t, tt, func() bool { return a.ctr.loaded })
	a.ctr.sel.Set(a.ctr.list[0].ID)
	check("container detail")
	a.page.Set(PageCompose)
	settle(t, tt, func() bool { return a.cmp.loaded && len(a.cmp.projects) == 1 })
	a.cmp.sel.Set(a.cmp.projects[0].ID)
	check("compose project")
	for _, sec := range []settingsSection{setGeneral, setBackups, setContainers, setAbout} {
		a.openSettings(sec)
		check("settings " + sectionName(sec))
	}
	a.settingsOpen.Set(false)
	a.palette.open.Set(true)
	check("palette")
}

// ours drops findings inside MyGo itself (command.Palette reads the theme
// untracked in beta.11; doc/en-us/upstream.md).
func ours(found []string) []string {
	var out []string
	for _, f := range found {
		if !strings.Contains(f, "/egoist/mygo@") {
			out = append(out, f)
		}
	}
	return out
}

// Every page opens from the sidebar, and folding the sidebar keeps the
// pages reachable and is remembered.
func TestSidebarNavigatesAndFolds(t *testing.T) {
	a, _, _ := testApp(t)
	tt := ui.NewTester(a.View, 1300, 820)
	labels := []string{L.NavDashboard(), L.NavWSL(), L.NavWSLc(), L.NavCompose(), L.NavVolumes(), L.NavBackups(), L.NavTerminal(), L.NavTasks()}
	click := func(i int) {
		t.Helper()
		if err := tt.Click(labels[i]); err != nil {
			t.Fatalf("%s: %v", labels[i], err)
		}
		frames(tt, 2)
		if a.page.Peek() != allPages[i] {
			t.Errorf("%s opened %s", labels[i], a.page.Peek())
		}
	}
	for i := len(labels) - 1; i >= 0; i-- {
		click(i)
	}
	if err := tt.Click(L.SidebarFold()); err != nil {
		t.Fatal(err)
	}
	settle(t, tt, func() bool { return tt.HasText(L.SidebarUnfold()) && a.k.LoadPrefs().SidebarRail })
	click(4)
	if err := tt.Click(L.SidebarUnfold()); err != nil {
		t.Fatal(err)
	}
	settle(t, tt, func() bool { return tt.HasText(L.SidebarFold()) && !a.k.LoadPrefs().SidebarRail })
}

func TestDashboardShowsProbe(t *testing.T) {
	a, _, _ := testApp(t)
	tt := ui.NewTester(a.View, 1300, 820)
	if !tt.HasText(L.DashChecking()) {
		t.Fatalf("before a probe: texts %q", tt.Texts())
	}
	a.Refresh()
	settle(t, tt, func() bool { return a.wsl.loaded && tt.HasText(L.DashKpiDistros()) && tt.HasText(L.DashDiskUsage()) })
	if !hasPart(tt, "WSL 3.0.3.0") {
		t.Errorf("version missing: %q", tt.Texts())
	}
}

func TestAutoInstallDue(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 11, 5, h, 30, 0, 0, time.Local) }
	for _, c := range []struct {
		mode    string
		hour    int
		now     time.Time
		idle    time.Duration
		lastTry time.Time
		want    bool
	}{
		{"", 3, at(3), time.Hour, time.Time{}, false},
		{autoInstallIdle, 0, at(9), 20 * time.Minute, time.Time{}, true},
		{autoInstallIdle, 0, at(9), 5 * time.Minute, time.Time{}, false},
		{autoInstallIdle, 0, at(9), 0, time.Time{}, false}, // idle not reported
		{autoInstallDaily, 3, at(3), 0, time.Time{}, true},
		{autoInstallDaily, 3, at(4), 0, time.Time{}, false},
		{autoInstallDaily, 3, at(3), 0, at(3).Add(-time.Hour), false}, // retry waits
		{autoInstallDaily, 3, at(3), 0, at(3).Add(-7 * time.Hour), true},
	} {
		if got := autoInstallDue(c.mode, c.hour, c.now, c.idle, c.lastTry); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

func TestRefreshRunsOneProbeAtATime(t *testing.T) {
	a, _, _ := testApp(t)
	calls := 0
	block := make(chan struct{})
	a.probe = func(context.Context) capability.Report { calls++; <-block; return capability.Report{} }
	a.Refresh()
	a.Refresh() // ignored: the first probe has not reported yet
	close(block)
	for a.probing {
		drain()
		time.Sleep(time.Millisecond)
	}
	if calls != 1 {
		t.Errorf("calls %d", calls)
	}
}

func TestWSLPageListsAndCompacts(t *testing.T) {
	a, cmd, _ := testApp(t)
	tt := ui.NewTester(a.View, 1300, 820)
	tt.Click(L.NavWSL())
	settle(t, tt, func() bool { return tt.HasText("Debian") && tt.HasText("wslpilot-test-d1") })
	a.wsl.sel.Set("Debian")
	a.openWSLDialog("compact", "Debian")
	// The dialog lists the steps; a backup first is on by default.
	settle(t, tt, func() bool { return tt.HasText(L.WSLCompactStep2Official("Debian")) })
	if !a.wsl.in.backup.Peek() {
		t.Error("backup first is off by default")
	}
	a.wsl.open.Set(false)
	d, _ := a.wsl.find("Debian")
	a.runCompact(d, true, false)
	settle(t, tt, func() bool { return cmd.ran("--manage Debian --compact") && a.k.Jobs.Active() == 0 })
}

func TestUnregisterNeedsTypedName(t *testing.T) {
	a, cmd, _ := testApp(t)
	tt := ui.NewTester(a.View, 1300, 820)
	tt.Click(L.NavWSL())
	settle(t, tt, func() bool { return len(a.wsl.distros) == 2 })
	a.askUnregister("wslpilot-test-d1")
	tt.Frame()
	if !a.confirm.open.Peek() || a.confirm.typeName != "wslpilot-test-d1" || !a.confirm.backup.Peek() {
		t.Fatalf("confirm %+v", a.confirm)
	}
	// The action stays disabled until the name is typed.
	tt.Click(L.WSLUnregister())
	frames(tt, 3)
	if cmd.ran("--unregister") {
		t.Fatal("unregistered without the typed name")
	}
}

func TestContainersPageOpensShell(t *testing.T) {
	a, _, h := testApp(t)
	withWSLc(a)
	tt := ui.NewTester(a.View, 1300, 820)
	tt.Click(L.NavWSLc())
	settle(t, tt, func() bool { return tt.HasText("wslpilot-test-c1") })
	a.ctr.sel.Set(a.ctr.visible()[0].ID)
	settle(t, tt, func() bool { return tt.HasText(L.CtrShell()) })
	if err := tt.Click(L.CtrShell()); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(h.terminals) != 1 || h.terminals[0][0] != "wslc.exe" || a.page.Peek() != PageTerminal {
		t.Errorf("terminals %q page %s", h.terminals, a.page.Peek())
	}
}

func TestFriendlyError(t *testing.T) {
	err := &procexec.ExitError{Name: "wsl.exe", Args: []string{"--unregister", "x"}, Code: 1, Stderr: "There is no distribution with the supplied name.\nError code: Wsl/Service/WSL_E_DISTRO_NOT_FOUND"}
	if got := friendlyError(err); got != "There is no distribution with the supplied name." {
		t.Errorf("got %q", got)
	}
}

func TestRunSpecParsesDialog(t *testing.T) {
	var p containersPage
	p.init()
	in := &p.in
	in.image.Set("nginx")
	in.ports.Set("8080:80, 127.0.0.1:53:53/udp")
	in.env.Set("A=1\n\nB=2")
	in.volumes.Set(`C:\My Data:/data:ro` + "\nweb:/srv")
	in.restart.Set("always")
	sp := runSpec(in)
	if len(sp.Ports) != 2 || sp.Ports[1].Protocol != "udp" || sp.Ports[1].HostIP != "127.0.0.1" || len(sp.Env) != 2 {
		t.Errorf("spec %+v", sp)
	}
	if len(sp.Mounts) != 2 || sp.Mounts[0].Type != "bind" || sp.Mounts[0].Source != `C:\My Data` || !sp.Mounts[0].ReadOnly || sp.Mounts[1].Type != "volume" {
		t.Errorf("mounts %+v", sp.Mounts)
	}
	if sp.Labels["io.wslpilot.restart"] != "always" {
		t.Errorf("labels %v", sp.Labels)
	}
}

// ctrWith is a container in a state, with labels, mounting volumes.
func ctrWith(running bool, labels map[string]string, vols ...string) wslc.Container {
	var c wslc.Container
	c.State.Running = running
	c.Labels = labels
	for _, v := range vols {
		c.Mounts = append(c.Mounts, wslc.Mount{Type: "volume", Name: v})
	}
	return c
}

// A cleanup keeps volumes a running container uses and those of added
// Compose projects (even down), and takes those only stopped containers
// use when it removes the stopped containers too.
func TestCleanupVolumes(t *testing.T) {
	vols := []wslc.Volume{
		{Name: "in-use"},
		{Name: "stopped-only"},
		{Name: "loose"},
		{Name: "proj_db", Labels: map[string]string{compose.LabelProject: "proj"}},
		{Name: "gone_db", Labels: map[string]string{compose.LabelProject: "gone"}},
		{Name: "helped"},
	}
	cs := []wslc.Container{
		ctrWith(true, nil, "in-use"),
		ctrWith(false, nil, "stopped-only"),
		ctrWith(true, map[string]string{volume.HelperLabel: "1"}, "helped"),
	}
	owned := func(p string) bool { return p == "proj" }
	if got := cleanupVolumes(vols, cs, true, owned); !slices.Equal(got, []string{"stopped-only", "loose", "gone_db", "helped"}) {
		t.Errorf("with stopped removed: %v", got)
	}
	if got := cleanupVolumes(vols, cs, false, owned); !slices.Equal(got, []string{"loose", "gone_db", "helped"}) {
		t.Errorf("stopped kept: %v", got)
	}
}

// The dialog runs the chosen prunes in order and leaves volumes alone
// unless asked.
func TestCleanupRunsChosenPrunes(t *testing.T) {
	a, cmd, _ := testApp(t)
	withWSLc(a)
	for _, k := range []string{"container prune --force", "network prune --force", "image prune --force --all"} {
		cmd.out[k] = "Deleted:\n"
	}
	tt := ui.NewTester(a.View, 1300, 820)
	tt.Click(L.NavWSLc())
	settle(t, tt, func() bool { return a.ctr.loaded })
	a.openCleanup()
	settle(t, tt, func() bool { return tt.HasText(L.CtrCleanupImagesAll()) })
	if err := tt.Click(L.CtrCleanupImagesAll()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.ctr.open.Set(false)
	a.runCleanup(cleanupChoice{containers: true, networks: true, images: true, allImages: a.ctr.clean.allImages.Peek()})
	settle(t, tt, func() bool { return cmd.ran("image prune --force --all") })
	for _, k := range []string{"container prune --force", "network prune --force"} {
		if !cmd.ran(k) {
			t.Errorf("did not run %s", k)
		}
	}
	if cmd.ran("volume prune") || cmd.ran("volume remove") {
		t.Error("touched volumes without being asked")
	}
}

// A project that was taken down has no containers, but its volumes still
// hold its data: Remove unused must leave them alone (regression).
func TestRemoveUnusedKeepsProjectVolumes(t *testing.T) {
	a, _, _ := testApp(t)
	a.vol.list = []wslc.Volume{
		{Name: "demo_db", Labels: map[string]string{compose.LabelProject: "demo"}},
		{Name: "gone_db", Labels: map[string]string{compose.LabelProject: "gone"}},
		{Name: "loose"},
	}
	a.cmp.projects = []*compose.Project{{Name: "demo"}}
	if got := a.unusedVolumes(); !slices.Equal(got, []string{"gone_db", "loose"}) {
		t.Fatalf("unused %v", got)
	}
}

// demoProject writes a project with a bind folder inside its folder, a
// named volume and an external volume.
func demoProject(t *testing.T) *compose.Project {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "vc-data"), 0o755)
	os.WriteFile(filepath.Join(dir, "vc-data", "a.txt"), []byte("12345"), 0o644)
	file := filepath.Join(dir, "compose.yaml")
	os.WriteFile(file, []byte(`services:
  web:
    image: alpine:3.20
    ports: ["127.0.0.1:8080:80"]
    volumes:
      - ./vc-data:/data
      - db:/var/lib/db
      - shared:/shared:ro
volumes:
  db: {}
  shared:
    external: true
    name: wslpilot-test-shared
`), 0o644)
	p, err := compose.NewProject("wslpilot-test-data", file)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// ProjectData lists the folders, volumes and external volumes a project
// backup is built from, and what each service mounts.
func TestProjectData(t *testing.T) {
	a, _, _ := testApp(t)
	p := demoProject(t)
	d, err := a.k.ProjectData(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Folders) != 1 || d.Folders[0].Relative != "vc-data" || !slices.Equal(d.Folders[0].Services, []string{"web"}) {
		t.Errorf("folders %+v", d.Folders)
	}
	if len(d.Volumes) != 1 || d.Volumes[0].Name != "wslpilot-test-data_db" || d.Volumes[0].Key != "db" {
		t.Errorf("volumes %+v", d.Volumes)
	}
	if !slices.Equal(d.External, []string{"wslpilot-test-shared"}) {
		t.Errorf("external %v", d.External)
	}
	sd := d.Services["web"]
	if !slices.Equal(sd.Ports, []string{"127.0.0.1:8080 → 80"}) || len(sd.Mounts) != 3 || sd.Mounts[0].Display != "./vc-data" || sd.Mounts[0].Kind != core.MountFolder {
		t.Errorf("service %+v", sd)
	}
}

// The project page reports unsupported keys (never drops them), lists the
// project's data, and its backup dialog says external volumes are left
// out.
func TestComposeProjectPage(t *testing.T) {
	a, _, _ := testApp(t)
	p := demoProject(t)
	os.WriteFile(p.Files[0], []byte("services:\n  web:\n    image: alpine:3.20\n    privileged: true\n    volumes: [\"./vc-data:/data\", \"shared:/shared\"]\nvolumes:\n  shared:\n    external: true\n    name: wslpilot-test-shared\n"), 0o644)
	a.k.Projects.Save(p)
	tt := ui.NewTester(a.View, 1300, 820)
	tt.Click(L.NavCompose())
	settle(t, tt, func() bool { return tt.HasText("wslpilot-test-data") })
	a.cmp.sel.Set(a.cmp.projects[0].ID)
	settle(t, tt, func() bool { return hasPart(tt, "privileged") })
	a.cmp.tab.Set(cmpTabData)
	settle(t, tt, func() bool { return tt.HasText("./vc-data") && tt.HasText(L.DataExternal()) })
	a.openComposeDialog("backup")
	settle(t, tt, func() bool { return tt.HasText(L.CmpBackUpExternal("wslpilot-test-shared")) })
}

// Deleting a repository version from the Backups page leaves the other
// version restorable; the message says data moves on to later versions.
func TestDeleteRepositoryVersionFromBackups(t *testing.T) {
	a, _, _ := testApp(t)
	ctx := context.Background()
	writeVersions(t, a, "wslpilot-test-del", 2)
	tt := ui.NewTester(a.View, 1300, 820)
	tt.Click(L.NavBackups())
	settle(t, tt, func() bool { return a.bk.loaded && len(a.bk.groups) == 1 && len(a.bk.groups[0].Items) == 2 })
	if !tt.HasText("wslpilot-test-del") {
		t.Errorf("source not listed: %q", tt.Texts())
	}
	it := a.bk.groups[0].Items[0]
	if !a.canDelete(it) {
		t.Fatal("a repository version in this PC's folder cannot be deleted")
	}
	a.deleteVersion(it)
	settle(t, tt, func() bool { return tt.HasText(L.BkDeleteRepoMessage()) })
	if err := tt.Click(L.Delete()); err != nil {
		t.Fatal(err)
	}
	settle(t, tt, func() bool { return a.bk.loaded && len(a.bk.groups) == 1 && len(a.bk.groups[0].Items) == 1 })
	if err := backup.Verify(ctx, a.bk.groups[0].Items[0]); err != nil {
		t.Fatal(err)
	}
}

// The plan editor offers every source and refuses a plan without one.
func TestPlanEditor(t *testing.T) {
	a, _, _ := testApp(t)
	tt := ui.NewTester(a.View, 1300, 820)
	a.show(PageBackups)
	a.bk.view.Set(1)
	frames(tt, 3)
	a.editPlan(nil)
	settle(t, tt, func() bool { return a.bk.plan.options != nil && tt.HasText(L.BkDistro("Debian")) })
	a.bk.plan.name.Set("wslpilot-test-plan")
	if _, err := a.bk.plan.buildPlan(); err == nil || err.Error() != L.BkNeedTarget() {
		t.Errorf("no target: %v", err)
	}
	if err := tt.Click(L.BkDistro("Debian")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pl, err := a.bk.plan.buildPlan()
	if err != nil || len(pl.Targets) != 1 || pl.Targets[0].Name != "Debian" {
		t.Errorf("plan %+v, %v", pl, err)
	}
}

// Settings: segments and the language select save, and search finds rows.
func TestSettingsSave(t *testing.T) {
	a, _, h := testApp(t)
	tt := ui.NewTester(a.View, 1300, 820)
	a.openSettings(setGeneral)
	settle(t, tt, func() bool { return tt.HasText(L.SetThemeLight()) })
	if err := tt.Click(L.SetThemeDark()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(L.SetCloseQuit()); err != nil {
		t.Fatal(err)
	}
	settle(t, tt, func() bool { return a.Prefs().Theme == "dark" && a.Prefs().CloseQuits })
	if err := tt.Click(languageLabel("")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("简体中文"); err != nil {
		t.Fatal(err)
	}
	settle(t, tt, func() bool { return h.language == "zh-Hans" && a.Prefs().Language == "zh-Hans" })
	a.settingsQ.Set(L.SetCloseWindow())
	settle(t, tt, func() bool { return len(searchSettings(settingsHits(), a.settingsQ.Peek())) > 0 })
}

// Start in the tray is on by default.
func TestLoginToTrayDefault(t *testing.T) {
	a, _, _ := testApp(t)
	if !a.LoginToTray() {
		t.Fatal("a start at sign-in should stay in the tray by default")
	}
}

// WSLPilot draws its own window buttons on Windows; each reaches the host.
func TestWindowButtons(t *testing.T) {
	if !ownWindowButtons {
		t.Skip("the system draws the window buttons here")
	}
	a, _, h := testApp(t)
	tt := ui.NewTester(a.View, 1300, 820)
	tt.Frame()
	for _, label := range []string{L.WindowMinimize(), L.WindowMaximize(), L.WindowClose()} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	want := []WindowOp{WindowMinimize, WindowToggleMaximize, WindowClose}
	if fmt.Sprint(h.ops) != fmt.Sprint(want) {
		t.Errorf("ops %v, want %v", h.ops, want)
	}
}

// writeVersions writes n small versions of a volume into the app's
// backup repository, a minute apart.
func writeVersions(t *testing.T, a *App, name string, n int) {
	t.Helper()
	w := &backup.RepoWriter{Dir: filepath.Join(a.backupDir(), "Repository")}
	for i := 0; i < n; i++ {
		var b bytes.Buffer
		tw := tar.NewWriter(&b)
		tw.WriteHeader(&tar.Header{Name: "f", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1})
		tw.Write([]byte{byte('a' + i)})
		tw.Close()
		meta := backup.Meta{Source: backup.Source{Kind: backup.SourceVolume, Name: name}, Time: time.Unix(int64(1700000000+i*60), 0), Consistent: true}
		if _, err := w.Write(context.Background(), &b, meta); err != nil {
			t.Fatal(err)
		}
	}
}

// A command that fails without a message never shows its command line or
// exit code in the main interface (regression: the distro settings page
// showed the wsl.exe call).
func TestFriendlyErrorWithoutMessage(t *testing.T) {
	err := fmt.Errorf("read /etc/wsl.conf: %w", &procexec.ExitError{Name: "wsl.exe", Args: []string{"--distribution", "Debian"}, Code: 1})
	got := friendlyError(err)
	if strings.Contains(got, "--distribution") || strings.Contains(got, "exit code") || !strings.Contains(got, L.ErrNoMessage("wsl.exe")) {
		t.Errorf("got %q", got)
	}
}
