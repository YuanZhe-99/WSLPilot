package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/backup/wpbk"
	"github.com/YuanZhe-99/WSLPilot/internal/compose"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/scheduler"
	"github.com/YuanZhe-99/WSLPilot/internal/secret"
	"github.com/YuanZhe-99/WSLPilot/internal/volume"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// backupsPage is the state of the Backups page.
type backupsPage struct {
	// view is 0 restore, 1 plans.
	view *ui.Signal[int]

	locations       []backup.Location
	loaded, loading bool
	groups          []backup.Group
	scanErrs        []string
	// gsel is the chosen source (groupKey), vsel the chosen version
	// (itemKey); restoreAs the chosen way to restore it.
	gsel, vsel, restoreAs *ui.Signal[string]
	verified              map[string]string // item key → "ok" or error

	plansLoaded bool
	plans       []scheduler.Plan
	states      map[string]scheduler.State
	history     map[string][]scheduler.Record // plan ID → its latest runs
	psel        *ui.Signal[string]            // the chosen plan's ID

	// dlg is the open dialog: restore or plan.
	dlg  string
	open *ui.Signal[bool]
	rin  restoreInput
	plan *planInput

	// manifests holds the contents of project backups by item key: nil
	// while reading or for a version 1 backup (see manifestDone).
	manifests    map[string]*backup.ProjectManifest
	manifestDone map[string]bool
}

// restoreInput holds the restore dialog's fields.
type restoreInput struct {
	// mode is distro, volume, over-distro, over-volume, files, project or
	// unlock.
	mode                                           string
	item                                           backup.Item
	name, location, dir, prefix, confirm, password *ui.Signal[string]
	// vols are the volumes a project restore brings back.
	vols []volChoice
}

// volChoice is one volume of a project restore: the volume in the backup,
// the volume to restore it into, and the typed name confirming a replace.
type volChoice struct {
	from, key     string
	into, confirm *ui.Signal[string]
	on            *ui.Signal[bool]
}

// planInput holds the plan editor's fields.
type planInput struct {
	p                                        scheduler.Plan
	name, dest                               *ui.Signal[string]
	kind, every, weekday, day                *ui.Signal[string]
	hour, minute, compression                *ui.Signal[string]
	keepLast, keepDaily, keepWeekly          *ui.Signal[string]
	keepMonthly, retries                     *ui.Signal[string]
	encrypt, live, notify, notifyOK, enabled *ui.Signal[bool]
	pw1, pw2                                 *ui.Signal[string]
	// targets are the offered targets (nil while they load) and whether
	// each is chosen; volProject maps a volume to the Compose project
	// owning it; external lists each project's external volumes.
	options    []scheduler.Target
	targets    map[scheduler.Target]*ui.Signal[bool]
	volProject map[string]string
	external   map[string][]string
}

// locationsDoc is where the restore view remembers locations.
const locationsDoc = "locations.json"

// init makes the page's signals.
func (p *backupsPage) init() {
	p.view, p.open = ui.NewSignal(0), ui.NewSignal(false)
	p.gsel, p.vsel, p.restoreAs, p.psel = ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	str := func() *ui.Signal[string] { return ui.NewSignal("") }
	p.rin = restoreInput{name: str(), location: str(), dir: str(), prefix: str(), confirm: str(), password: str()}
}

// ensureCatalog scans the locations once.
func (a *App) ensureCatalog() {
	if !a.bk.loaded && !a.bk.loading {
		a.loadCatalog()
	}
}

// loadCatalog scans every location.
func (a *App) loadCatalog() {
	p := &a.bk
	if p.loading {
		return
	}
	p.loading = true
	own, label := a.backupDir(), L.BkDefaultLocation()
	a.async(func(ctx context.Context) func() {
		var locs []backup.Location
		a.k.Store.Load(locationsDoc, 1, &locs)
		all := append([]backup.Location{{Path: own, Label: label}}, locs...)
		var items []backup.Item
		var errs []string
		for _, l := range all {
			if _, err := os.Stat(l.Path); err != nil {
				continue
			}
			its, es := backup.Scan(l)
			items = append(items, its...)
			for _, e := range es {
				errs = append(errs, e.Error())
			}
		}
		groups := backup.GroupBySource(items)
		return func() {
			p.loading, p.loaded, p.locations, p.groups, p.scanErrs = false, true, all, groups, errs
			if _, ok := p.group(p.gsel.Peek()); !ok {
				p.gsel.Set("")
				if len(groups) > 0 {
					p.gsel.Set(groupKey(groups[0]))
				}
			}
		}
	})
}

// ensurePlans loads plans, their states and recent runs once.
func (a *App) ensurePlans() {
	p := &a.bk
	if p.plansLoaded {
		return
	}
	p.plansLoaded = true
	a.async(func(ctx context.Context) func() {
		ps, _ := a.k.Scheduler.Plans()
		st := map[string]scheduler.State{}
		hist := map[string][]scheduler.Record{}
		for _, pl := range ps {
			st[pl.ID] = a.k.Scheduler.State(pl.ID)
			hist[pl.ID] = a.k.Scheduler.History(pl.ID, 14)
		}
		return func() {
			p.plans, p.states, p.history = ps, st, hist
			if _, ok := p.findPlan(p.psel.Peek()); !ok && len(ps) > 0 {
				p.psel.Set(ps[0].ID)
			}
		}
	})
}

// reloadPlans reads the plans again.
func (a *App) reloadPlans() {
	a.bk.plansLoaded = false
	a.ensurePlans()
}

// findPlan returns a plan by ID.
func (p *backupsPage) findPlan(id string) (scheduler.Plan, bool) {
	for _, pl := range p.plans {
		if pl.ID == id {
			return pl, true
		}
	}
	return scheduler.Plan{}, false
}

// groupKey identifies a source across scans.
func groupKey(g backup.Group) string {
	if g.Source.Name == "" && len(g.Items) > 0 {
		return "\x01" + g.Items[0].Path
	}
	return g.Source.Kind + "\x00" + g.Source.Name
}

// group returns a source by its key.
func (p *backupsPage) group(key string) (backup.Group, bool) {
	for _, g := range p.groups {
		if groupKey(g) == key {
			return g, true
		}
	}
	return backup.Group{}, false
}

// item returns the chosen version of a group (its newest by default).
func (p *backupsPage) item(g backup.Group, key string) (backup.Item, bool) {
	for _, it := range g.Items {
		if itemKey(it) == key {
			return it, true
		}
	}
	if len(g.Items) > 0 {
		return g.Items[0], true
	}
	return backup.Item{}, false
}

// lastBackup is when a source was last backed up (zero when never).
func (a *App) lastBackup(kind, name string) time.Time {
	var t time.Time
	if g, ok := a.bk.group(kind + "\x00" + name); ok {
		for _, it := range g.Items {
			if it.Time.After(t) {
				t = it.Time
			}
		}
	}
	return t
}

// plansFor names the plans that back a source up.
func (a *App) plansFor(kind, name string) []string {
	var out []string
	for _, pl := range a.bk.plans {
		for _, t := range pl.Targets {
			if t.Kind == kind && t.Name == name {
				out = append(out, pl.Name)
			}
		}
	}
	return out
}

// showBackupsOf opens the restore view on a source.
func (a *App) showBackupsOf(kind, name string) {
	p := &a.bk
	p.view.Set(0)
	p.gsel.Set(kind + "\x00" + name)
	p.vsel.Set("")
	p.restoreAs.Set("")
	a.show(PageBackups)
	a.ensureCatalog()
}

// pickBackup asks for a backup file or folder and adds its location.
func (a *App) pickBackup(folder bool) {
	go func() {
		var ps []string
		if folder {
			ps = a.host.PickFiles(L.BkOpenFolder(), true)
		} else {
			ps = a.host.PickFiles(L.BkOpenFile(), false, "tar", "gz", "tgz", "zst", "xz", "vhdx")
		}
		if len(ps) > 0 {
			a.update(func() { a.addLocation(ps[0]) })
		}
	}()
}

// addLocation remembers a location opened from outside (read-only).
func (a *App) addLocation(path string) {
	a.async(func(ctx context.Context) func() {
		var locs []backup.Location
		a.k.Store.Load(locationsDoc, 1, &locs)
		for _, l := range locs {
			if strings.EqualFold(l.Path, path) {
				return func() { a.bk.loaded = false; a.loadCatalog() }
			}
		}
		locs = append(locs, backup.Location{Path: path, ReadOnly: true})
		err := a.k.Store.Save(locationsDoc, 1, locs)
		return func() {
			if err != nil {
				a.notify(friendlyError(err), true)
			}
			a.bk.loaded = false
			a.loadCatalog()
		}
	})
}

// setLocation saves a changed or removed location.
func (a *App) setLocation(path string, readOnly, remove bool) {
	a.async(func(ctx context.Context) func() {
		var locs []backup.Location
		a.k.Store.Load(locationsDoc, 1, &locs)
		kept := locs[:0]
		for _, l := range locs {
			if strings.EqualFold(l.Path, path) {
				if remove {
					continue
				}
				l.ReadOnly = readOnly
			}
			kept = append(kept, l)
		}
		err := a.k.Store.Save(locationsDoc, 1, kept)
		return func() {
			if err != nil {
				a.notify(friendlyError(err), true)
			}
			a.bk.loaded = false
			a.loadCatalog()
		}
	})
}

// locationOf returns the location an item belongs to.
func (p *backupsPage) locationOf(it backup.Item) backup.Location {
	best, n := backup.Location{Path: it.Path, ReadOnly: true}, -1
	for _, l := range p.locations {
		if strings.HasPrefix(strings.ToLower(it.Path), strings.ToLower(l.Path)) && len(l.Path) > n {
			best, n = l, len(l.Path)
		}
	}
	return best
}

// groupTitle names a source for the list.
func groupTitle(g backup.Group) string {
	switch g.Source.Kind {
	case backup.SourceDistro:
		if g.Source.Name == "" {
			return L.BkOutsideDisk(filepath.Base(g.Items[0].Path))
		}
		return g.Source.Name
	case backup.SourceVolume, backup.SourceCompose:
		return g.Source.Name
	}
	if it := g.Items[0]; it.Kind == backup.KindRepo && it.Note == backup.NoteEncrypted {
		return L.BkEncryptedRepo(filepath.Base(it.Path))
	}
	return L.BkOutsideTar(filepath.Base(g.Items[0].Path))
}

// targetTitle names a plan target with its kind ("Distribution Debian").
func targetTitle(t scheduler.Target) string {
	switch t.Kind {
	case backup.SourceDistro:
		return L.BkDistro(t.Name)
	case backup.SourceVolume:
		return L.BkVolume(t.Name)
	case backup.SourceCompose:
		return L.BkProject(t.Name)
	}
	return t.Name
}

// itemKey identifies a version.
func itemKey(it backup.Item) string { return it.Path + "#" + it.ID }

// kindLabel names a backup kind.
func kindLabel(k backup.Kind) string {
	switch k {
	case backup.KindFolder:
		return L.BkKindFolder()
	case backup.KindArchive:
		return L.BkKindArchive()
	case backup.KindRepo:
		return L.BkKindRepo()
	case backup.KindVHDX:
		return L.BkKindVHDX()
	}
	return L.BkKindTar()
}

// versionKind is a version's kind as the timeline shows it: Full or
// Incremental in a repository, else the backup kind.
func versionKind(it backup.Item) string {
	if it.Kind == backup.KindRepo && it.ID != "" {
		if it.Full {
			return L.BkKindFull()
		}
		return L.BkIncremental()
	}
	return kindLabel(it.Kind)
}

// versionSize is a version's size: what it adds for an incremental one.
func versionSize(it backup.Item) string {
	if it.Size <= 0 {
		return ""
	}
	if it.Kind == backup.KindRepo && it.ID != "" && !it.Full {
		return "+" + jobs.FormatBytes(it.Size)
	}
	return jobs.FormatBytes(it.Size)
}

// noteText localizes the notes Scan attaches.
func noteText(n string) string {
	switch {
	case n == backup.NoteEncrypted:
		return L.BkNoteEncrypted()
	case strings.HasPrefix(n, "no WSLPilot metadata"):
		return L.BkNoteNoMeta()
	case strings.HasPrefix(n, "disk image"):
		return L.BkNoteVHDX()
	case n == "incomplete":
		return L.BkNoteIncomplete()
	}
	return n
}

// planName names the plan that made a version.
func (a *App) planName(id string) string {
	if id == "" {
		return L.BkManual()
	}
	for _, p := range a.bk.plans {
		if p.ID == id {
			return p.Name
		}
	}
	return L.BkOtherPlan()
}

// otherComputer reports whether a version was made on another PC.
func (a *App) otherComputer(it backup.Item) bool {
	return it.Source.Host != "" && !strings.EqualFold(it.Source.Host, a.k.Backup.Host)
}

// verifyItem checks a version as a job.
func (a *App) verifyItem(it backup.Item) {
	a.startJob(L.BkVerify()+" "+filepath.Base(it.Path), func(ctx context.Context, j *jobs.Job) error {
		err := backup.Verify(ctx, it)
		res := "ok"
		if err != nil {
			res = friendlyError(err)
		}
		a.update(func() {
			if a.bk.verified == nil {
				a.bk.verified = map[string]string{}
			}
			a.bk.verified[itemKey(it)] = res
			a.changed()
		})
		return err
	}, nil)
}

// restoreJob is a restore as the dialog chose it, read off its signals.
type restoreJob struct {
	mode, name, location, dir, prefix string
	vols                              []volJob
}

// volJob is one volume of a project restore.
type volJob struct{ from, key, into, confirm string }

// job reads the dialog's choice.
func (in *restoreInput) job() restoreJob {
	j := restoreJob{mode: in.mode, name: strings.TrimSpace(in.name.Peek()), location: in.location.Peek(), dir: in.dir.Peek(), prefix: in.prefix.Peek()}
	for _, v := range in.vols {
		if v.on.Peek() {
			j.vols = append(j.vols, volJob{v.from, v.key, strings.TrimSpace(v.into.Peek()), v.confirm.Peek()})
		}
	}
	return j
}

// restoreItem runs the chosen restore as a job.
func (a *App) restoreItem(it backup.Item, in restoreJob) {
	title := L.BkRestore() + " " + filepath.Base(it.Path)
	a.startJob(title, func(ctx context.Context, j *jobs.Job) error {
		j.SetProgress(-1, L.BkVerifying())
		if err := backup.Verify(ctx, it); err != nil {
			return fmt.Errorf("%s: %w", L.BkVerifyFailed(), err)
		}
		// A copy of the runner, so this job's log does not catch other jobs' lines.
		runner := *a.k.Backup
		runner.Log = j.Logf
		r := &runner
		j.SetProgress(-1, title)
		var err error
		switch in.mode {
		case "distro":
			err = r.RestoreAsDistro(ctx, it, in.name, in.location)
		case "over-distro":
			_, err = r.ReplaceDistro(ctx, it, in.name, a.safetyWriter())
		case "files":
			prefix := strings.Trim(strings.TrimSpace(in.prefix), "/")
			var filter func(string) bool
			if prefix != "" {
				filter = func(n string) bool {
					n = strings.TrimPrefix(strings.TrimPrefix(n, "./"), "/")
					return n == prefix || strings.HasPrefix(n, prefix+"/")
				}
			}
			err = r.RestoreIntoDistro(ctx, it, in.name, in.dir, filter)
		case "volume":
			err = r.RestoreToVolume(ctx, it, in.name, volume.ImportOptions{Create: true})
		case "over-volume":
			if _, berr := r.BackupVolume(ctx, in.name, a.safetyWriter(), backupOptions()); berr != nil {
				return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), berr)
			}
			err = r.RestoreToVolume(ctx, it, in.name, volume.ImportOptions{Replace: true})
		case "project":
			err = a.restoreProject(ctx, j, r, it, in)
		default:
			err = errors.New("unknown restore mode")
		}
		if strings.HasPrefix(in.mode, "over-") {
			a.k.Jobs.Audit("backup.restore-over", in.name, it.Path, err)
		}
		return err
	}, func() { a.loadDistros(); a.loadVolumes(); a.bk.loaded = false; a.loadCatalog() })
}

// restoreProject writes a project backup's files and folders into a
// folder, then each chosen volume into a volume: a new one, or an
// existing one after a safety backup (the person typed its name).
func (a *App) restoreProject(ctx context.Context, j *jobs.Job, r *backup.Runner, it backup.Item, in restoreJob) error {
	if in.dir != "" {
		j.SetProgress(-1, L.BkRestoreFilesStep())
		placed, err := backup.ExtractProject(ctx, it, in.dir)
		for _, p := range placed {
			j.Logf(p)
		}
		if err != nil {
			return err
		}
	}
	existing := map[string]bool{}
	if vs, err := a.k.WSLc.Volumes(ctx); err == nil {
		for _, v := range vs {
			existing[v.Name] = true
		}
	}
	for _, v := range in.vols {
		j.SetProgress(-1, L.BkRestoreVolumeStep(v.into))
		o := volume.ImportOptions{Create: true}
		if v.into == v.from && v.key != "" {
			o.Labels = map[string]string{compose.LabelProject: it.Source.Name, compose.LabelVolume: v.key, compose.LabelBackend: string(compose.BackendBuiltin)}
		}
		if existing[v.into] {
			if v.confirm != v.into {
				return fmt.Errorf("%s: %s", v.into, L.BkVolumeNotConfirmed())
			}
			if _, err := r.BackupVolume(ctx, v.into, a.safetyWriter(), backupOptions()); err != nil {
				return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), err)
			}
			o = volume.ImportOptions{Replace: true}
		}
		err := r.RestoreProjectVolume(ctx, it, v.from, v.into, o)
		if existing[v.into] {
			a.k.Jobs.Audit("backup.restore-over", v.into, it.Path, err)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", v.into, err)
		}
	}
	return nil
}

// projectManifest returns a project backup's manifest, reading it in the
// background the first time. done is false while it is being read; a
// version 1 backup is done with a nil manifest.
func (a *App) projectManifest(it backup.Item) (m *backup.ProjectManifest, done bool) {
	p := &a.bk
	key := itemKey(it)
	if p.manifestDone[key] {
		return p.manifests[key], true
	}
	if p.manifests == nil {
		p.manifests, p.manifestDone = map[string]*backup.ProjectManifest{}, map[string]bool{}
	}
	if _, reading := p.manifests[key]; !reading {
		p.manifests[key] = nil
		a.async(func(ctx context.Context) func() {
			m, err := backup.ReadProjectManifest(ctx, it)
			return func() {
				if err != nil {
					a.notify(friendlyError(err), true)
				}
				p.manifests[key], p.manifestDone[key] = m, true
			}
		})
	}
	return nil, false
}

// canDelete reports whether a version can be deleted here: an archive, a
// folder backup or a repository snapshot, in a location of this PC.
func (a *App) canDelete(it backup.Item) bool {
	if a.bk.locationOf(it).ReadOnly {
		return false
	}
	switch it.Kind {
	case backup.KindArchive, backup.KindFolder:
		return true
	case backup.KindRepo:
		return it.ID != ""
	}
	return false
}

// repoVersions counts the snapshots the catalog shows for a repository.
func (a *App) repoVersions(dir string) int {
	n := 0
	for _, g := range a.bk.groups {
		for _, it := range g.Items {
			if it.Kind == backup.KindRepo && it.ID != "" && strings.EqualFold(it.Path, dir) {
				n++
			}
		}
	}
	return n
}

// deleteVersion confirms and deletes one version. In a repository the
// version is forgotten and its data merged into the versions after it;
// the last version takes the repository with it.
func (a *App) deleteVersion(it backup.Item) {
	p := &a.bk
	loc := p.locationOf(it)
	msg := L.BkDeleteMessage()
	if it.Kind == backup.KindRepo {
		msg = L.BkDeleteRepoMessage()
		if a.repoVersions(it.Path) <= 1 {
			msg = L.BkDeleteRepoLast(it.Path)
		}
	}
	a.ask(L.BkDeleteTitle(), msg, L.Delete(), func(bool) {
		a.startJob(L.BkDeleteJob(it.Time.Local().Format("2006-01-02 15:04")), func(ctx context.Context, j *jobs.Job) error {
			err := backup.DeleteVersion(ctx, loc, it)
			a.k.Jobs.Audit("backup.delete", it.Path, it.ID, err)
			return err
		}, func() {
			p.vsel.Set("")
			p.loaded = false
			a.loadCatalog()
		})
	})
}

// openRestore opens the restore dialog for a version in a mode.
// Inputs: name is the distribution or volume it replaces, when it does;
// only, for a project, the one volume to restore ("" = all).
func (a *App) openRestore(it backup.Item, mode, name, only string) {
	in := &a.bk.rin
	in.mode, in.item = mode, it
	for _, v := range []*ui.Signal[string]{in.location, in.prefix, in.confirm, in.password} {
		v.Set("")
	}
	in.name.Set(name)
	in.dir.Set("")
	switch mode {
	case "files":
		in.dir.Set("/")
		if name == "" && len(a.wsl.distros) > 0 {
			in.name.Set(a.wsl.distros[0].Name)
		}
	case "unlock":
		in.dir.Set(it.Path)
	case "project":
		in.vols = nil
		if m, _ := a.projectManifest(it); m != nil {
			for _, v := range m.Volumes {
				in.vols = append(in.vols, volChoice{from: v.Name, key: v.Key, into: ui.NewSignal(v.Name), confirm: ui.NewSignal(""),
					on: ui.NewSignal(only == "" || only == v.Name)})
			}
		}
		a.loadVolumes()
	}
	a.bk.dlg = "restore"
	a.bk.open.Set(true)
}

// runPlanNow runs a plan as a job.
func (a *App) runPlanNow(pl scheduler.Plan) {
	a.startJob(L.BkRunNow()+" "+pl.Name, func(ctx context.Context, j *jobs.Job) error {
		r := a.k.Scheduler.Run(ctx, pl)
		if r.Result != "ok" {
			return errors.New(r.Result)
		}
		return nil
	}, func() { a.reloadPlans(); a.bk.loaded = false; a.loadCatalog() })
}

// deletePlan asks before deleting a plan (its backups stay).
func (a *App) deletePlan(pl scheduler.Plan) {
	a.ask(L.BkDeletePlanTitle(pl.Name), L.BkDeletePlanMessage(), L.Delete(), func(bool) {
		id := pl.ID
		a.async(func(ctx context.Context) func() {
			err := a.k.Scheduler.Delete(id)
			return func() {
				if err != nil {
					a.notify(friendlyError(err), true)
				}
				a.bk.psel.Set("")
				a.reloadPlans()
			}
		})
	})
}

// setPlanEnabled turns a plan on or off.
func (a *App) setPlanEnabled(pl scheduler.Plan, on bool) {
	pl.Enabled = on
	a.async(func(ctx context.Context) func() {
		err := a.k.Scheduler.Save(pl)
		return func() {
			if err != nil {
				a.notify(friendlyError(err), true)
			}
			a.reloadPlans()
		}
	})
}

// scheduleText describes a schedule.
func scheduleText(sc scheduler.Schedule) string {
	switch sc.Every {
	case scheduler.Hourly:
		parts := strings.SplitN(sc.At, ":", 2)
		return L.BkEveryHour(parts[len(parts)-1])
	case scheduler.Daily:
		return L.BkEveryDay(sc.At)
	case scheduler.Weekly:
		return L.BkEveryWeek(weekdayName(sc.Weekday), sc.At)
	case scheduler.Monthly:
		return L.BkEveryMonth(sc.Day, sc.At)
	}
	return L.BkManual()
}

// weekdayName names a weekday.
func weekdayName(d time.Weekday) string {
	return []string{L.Sun(), L.Mon(), L.Tue(), L.Wed(), L.Thu(), L.Fri(), L.Sat()}[d]
}

// editPlan opens the plan editor (nil: a new plan).
func (a *App) editPlan(pl *scheduler.Plan) {
	str := func(v string) *ui.Signal[string] { return ui.NewSignal(v) }
	in := &planInput{name: str(""), dest: str(filepath.Join(a.backupDir(), "Repository")), kind: str(string(backup.KindRepo)),
		every: str(string(scheduler.Daily)), weekday: str(weekdayName(time.Sunday)), day: str("01"), hour: str("02"), minute: str("00"),
		compression: str(string(backup.CompressZstd)), keepLast: str("7"), keepDaily: str("7"), keepWeekly: str("4"), keepMonthly: str("6"),
		retries: str("2"), encrypt: ui.NewSignal(false), live: ui.NewSignal(false), notify: ui.NewSignal(true), notifyOK: ui.NewSignal(false),
		enabled: ui.NewSignal(true), pw1: str(""), pw2: str("")}
	in.p = scheduler.Plan{ID: scheduler.NewID(), Enabled: true, Notify: true}
	if pl != nil {
		in.p = *pl
		in.name.Set(pl.Name)
		in.dest.Set(pl.Destination.Path)
		in.kind.Set(string(pl.Destination.Kind))
		in.every.Set(string(pl.Schedule.Every))
		in.weekday.Set(weekdayName(pl.Schedule.Weekday))
		in.day.Set(fmt.Sprintf("%02d", max(pl.Schedule.Day, 1)))
		if h, m, ok := strings.Cut(pl.Schedule.At, ":"); ok {
			in.hour.Set(h)
			in.minute.Set(m)
		}
		r := pl.Retention
		in.keepLast.Set(itoa(r.KeepLast))
		in.keepDaily.Set(itoa(r.KeepDaily))
		in.keepWeekly.Set(itoa(r.KeepWeekly))
		in.keepMonthly.Set(itoa(r.KeepMonthly))
		in.retries.Set(itoa(pl.Retry.Max))
		in.encrypt.Set(pl.Destination.ProtectedPassword != "")
		if pl.Destination.Compression != "" {
			in.compression.Set(string(pl.Destination.Compression))
		}
		in.live.Set(pl.Live)
		in.notify.Set(pl.Notify)
		in.notifyOK.Set(pl.NotifySuccess)
		in.enabled.Set(pl.Enabled)
	}
	a.bk.plan, a.bk.dlg = in, "plan"
	a.bk.open.Set(true)
	// Offer every distribution, volume and project as a target.
	a.async(func(ctx context.Context) func() {
		var opts []scheduler.Target
		volProject, external := map[string]string{}, map[string][]string{}
		if ds, err := a.k.WSL.List(ctx); err == nil {
			for _, d := range ds {
				opts = append(opts, scheduler.Target{Kind: backup.SourceDistro, Name: d.Name})
			}
		}
		if vs, err := a.k.WSLc.Volumes(ctx); err == nil {
			for _, v := range vs {
				opts = append(opts, scheduler.Target{Kind: backup.SourceVolume, Name: v.Name})
				if pr := v.Labels[compose.LabelProject]; pr != "" {
					volProject[v.Name] = pr
				}
			}
		}
		if ps, err := a.k.Projects.List(); err == nil {
			for _, p := range ps {
				opts = append(opts, scheduler.Target{Kind: backup.SourceCompose, Name: p.Name})
				if d, err := a.k.ProjectData(ctx, p); err == nil {
					external[p.Name] = d.External
				}
			}
		}
		return func() {
			chosen := map[scheduler.Target]bool{}
			for _, t := range in.p.Targets {
				chosen[t] = true
			}
			in.targets = map[scheduler.Target]*ui.Signal[bool]{}
			for _, o := range opts {
				in.targets[o] = ui.NewSignal(chosen[o])
			}
			in.options, in.volProject, in.external = opts, volProject, external
		}
	})
}

// chosen reports whether a target is ticked.
func (in *planInput) chosen(t scheduler.Target) bool {
	on := in.targets[t]
	return on != nil && on.Get()
}

// buildPlan turns the editor into a plan, or says what is missing.
func (in *planInput) buildPlan() (scheduler.Plan, error) {
	p := in.p
	p.Name = strings.TrimSpace(in.name.Get())
	p.Targets = nil
	for _, o := range in.options {
		if in.chosen(o) {
			p.Targets = append(p.Targets, o)
		}
	}
	p.Destination.Path = strings.TrimSpace(in.dest.Get())
	p.Destination.Kind = backup.Kind(in.kind.Get())
	p.Destination.Compression = backup.Compression(in.compression.Get())
	p.Schedule = scheduler.Schedule{Every: scheduler.Every(in.every.Get()), At: in.hour.Get() + ":" + in.minute.Get()}
	for i := 0; i < 7; i++ {
		if weekdayName(time.Weekday(i)) == in.weekday.Get() {
			p.Schedule.Weekday = time.Weekday(i)
		}
	}
	if p.Schedule.Every == scheduler.Monthly {
		p.Schedule.Day, _ = strconv.Atoi(strings.TrimLeft(in.day.Get(), "0"))
	}
	n := func(v *ui.Signal[string]) int { x, _ := strconv.Atoi(strings.TrimSpace(v.Get())); return max(x, 0) }
	p.Retention = backup.Policy{KeepLast: n(in.keepLast), KeepDaily: n(in.keepDaily), KeepWeekly: n(in.keepWeekly), KeepMonthly: n(in.keepMonthly)}
	p.Retry = scheduler.Retry{Max: n(in.retries), Initial: 10 * time.Minute, Limit: 2 * time.Hour}
	p.Live, p.Notify, p.NotifySuccess, p.Enabled = in.live.Get(), in.notify.Get(), in.notifyOK.Get(), in.enabled.Get()
	if p.Name == "" {
		return p, errors.New(L.BkNeedName())
	}
	if len(p.Targets) == 0 {
		return p, errors.New(L.BkNeedTarget())
	}
	pw1, pw2 := in.pw1.Get(), in.pw2.Get()
	keep := pw1 == "" && in.p.Destination.ProtectedPassword != ""
	if p.Destination.Kind == backup.KindRepo && in.encrypt.Get() && !keep {
		if len(pw1) < 8 {
			return p, errors.New(L.BkPasswordShort())
		}
		if pw1 != pw2 {
			return p, errors.New(L.BkPasswordMismatch())
		}
	}
	if p.Destination.Kind != backup.KindRepo {
		p.Destination.ProtectedPassword = ""
	}
	return p, p.Schedule.Validate()
}

// savePlan stores the edited plan, protecting a new password first.
func (a *App) savePlan(in *planInput) {
	plan, err := in.buildPlan()
	if err != nil {
		return
	}
	encrypt, pw := in.encrypt.Peek(), in.pw1.Peek()
	a.async(func(ctx context.Context) func() {
		if encrypt && pw != "" {
			prot, perr := secret.Protect(pw)
			if perr != nil {
				return func() { a.notify(friendlyError(perr), true) }
			}
			plan.Destination.ProtectedPassword = prot
		} else if !encrypt {
			plan.Destination.ProtectedPassword = ""
		}
		serr := a.k.Scheduler.Save(plan)
		return func() {
			if serr != nil {
				a.notify(friendlyError(serr), true)
			}
			a.bk.psel.Set(plan.ID)
			a.reloadPlans()
		}
	})
}

// checkRepoPassword opens an encrypted repository read-only with password.
func checkRepoPassword(dir, password string) error {
	r, err := wpbk.Open(dir, wpbk.OpenOptions{ReadOnly: true, Password: password})
	if err != nil {
		return err
	}
	return r.Close()
}

// numbers lists from..to by step as two-digit strings ("00", "05", …).
func numbers(from, to, step int) []string {
	var out []string
	for n := from; n <= to; n += step {
		out = append(out, fmt.Sprintf("%02d", n))
	}
	return out
}

// everyLabel names a schedule frequency.
func everyLabel(v string) string {
	switch scheduler.Every(v) {
	case scheduler.Hourly:
		return L.BkEveryHourly()
	case scheduler.Daily:
		return L.BkEveryDaily()
	case scheduler.Weekly:
		return L.BkEveryWeekly()
	case scheduler.Monthly:
		return L.BkEveryMonthly()
	}
	return L.BkEveryManual()
}

// compressionLabel names an archive compression.
func compressionLabel(v string) string {
	switch backup.Compression(v) {
	case backup.CompressZstd:
		return L.BkCompZstd()
	case backup.CompressGzip:
		return L.BkCompGzip()
	}
	return L.BkCompNone()
}
