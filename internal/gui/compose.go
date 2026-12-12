package gui

import (
	"context"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/compose"
	"github.com/YuanZhe-99/WSLPilot/internal/configdoc"
	"github.com/YuanZhe-99/WSLPilot/internal/core"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// composePage is the state of the Compose page.
type composePage struct {
	loaded, loading bool
	err             error
	projects        []*compose.Project
	ps              map[string][]compose.ContainerStatus
	// reports are the validation of each project (nil while validating).
	reports map[string]*compose.Report
	// data is what each project mounts and backs up (nil while loading);
	// fsize the measured size of each bind folder (-1 while measuring).
	data  map[string]*core.ProjectData
	fsize map[string]int64

	// sel is the ID of the open project ("" for the list); tab its tab:
	// Services, Data, compose.yaml, Logs.
	sel *ui.Signal[string]
	tab *ui.Signal[int]

	// The Compose file in the editor.
	fileFor  string
	file     *editor.State
	fileSnap configdoc.Snapshot
	fileErr  string
	diagFor  *compose.Report // the report the editor marks

	logs       *logBuffer
	logsFor    string
	logsCancel context.CancelFunc
	logRev     *ui.Signal[int]

	// dlg is the open dialog: add, backup, store, down.
	dlg  string
	open *ui.Signal[bool]
	in   composeInput
}

// composeInput holds the Compose dialogs' fields.
type composeInput struct {
	file, name *ui.Signal[string]
	// removeVolumes: Down also deletes the volumes; live: a backup leaves
	// running services running.
	removeVolumes, live *ui.Signal[bool]
	// key and mode are the named volume and native | bind of Storage.
	key        string
	mode, path *ui.Signal[string]
}

// init makes the page's signals.
func (p *composePage) init() {
	p.sel, p.tab, p.logRev, p.open = ui.NewSignal(""), ui.NewSignal(0), ui.NewSignal(0), ui.NewSignal(false)
	p.in = composeInput{file: ui.NewSignal(""), name: ui.NewSignal(""), removeVolumes: ui.NewSignal(false), live: ui.NewSignal(false),
		mode: ui.NewSignal("native"), path: ui.NewSignal("")}
}

// openComposeDialog resets the fields and opens a dialog.
func (a *App) openComposeDialog(dlg string) {
	in := &a.cmp.in
	in.file.Set("")
	in.name.Set("")
	in.removeVolumes.Set(false)
	in.live.Set(false)
	a.cmp.dlg = dlg
	a.cmp.open.Set(true)
}

var composeNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// loadProjects reads the added projects and their containers.
func (a *App) loadProjects() {
	p := &a.cmp
	if p.loading || a.k.Compose == nil {
		return
	}
	p.loading = true
	a.async(func(ctx context.Context) func() {
		list, err := a.k.Projects.List()
		ps := map[string][]compose.ContainerStatus{}
		for _, pr := range list {
			if b, berr := a.k.Compose.For(pr); berr == nil {
				ps[pr.ID], _ = b.Ps(ctx, pr)
			}
		}
		return func() { p.loading, p.loaded, p.err, p.projects, p.ps = false, true, err, list, ps }
	})
}

// project returns the open project.
func (p *composePage) project(id string) *compose.Project {
	for _, pr := range p.projects {
		if pr.ID == id {
			return pr
		}
	}
	return nil
}

// openProject opens a project by name on the Compose page.
func (a *App) openProject(name string) {
	for _, pr := range a.cmp.projects {
		if pr.Name == name {
			a.cmp.sel.Set(pr.ID)
			a.cmp.tab.Set(0)
		}
	}
	a.show(PageCompose)
}

// running counts a project's running containers.
func (p *composePage) running(pr *compose.Project) (running, all int) {
	for _, st := range p.ps[pr.ID] {
		if st.State == "running" {
			running++
		}
	}
	return running, len(p.ps[pr.ID])
}

// validate runs the backend's validation for a project.
func (a *App) validate(pr *compose.Project) {
	p := &a.cmp
	if p.reports == nil {
		p.reports = map[string]*compose.Report{}
	}
	p.reports[pr.ID] = nil
	a.async(func(ctx context.Context) func() {
		b, err := a.k.Compose.For(pr)
		var r compose.Report
		if err == nil {
			r, err = b.Validate(ctx, pr)
		}
		return func() {
			if err != nil {
				r = compose.Report{Errors: []compose.Issue{{Message: friendlyError(err)}}}
			}
			p.reports[pr.ID] = &r
		}
	})
}

// composeJob runs a project command as a job.
func (a *App) composeJob(pr *compose.Project, what string, opts *compose.DownOptions) {
	title := pr.Name + " " + what
	a.startJob(title, func(ctx context.Context, j *jobs.Job) error {
		b, err := a.k.Compose.For(pr)
		if err != nil {
			return err
		}
		progress := func(e compose.Event) {
			v := string(e.Step)
			if e.Service != "" {
				v = e.Service + ": " + v
			}
			if e.Message != "" {
				v += " " + e.Message
			}
			j.SetProgress(-1, v)
			j.Logf(v)
		}
		switch what {
		case "up":
			err = b.Up(ctx, pr, compose.UpOptions{Log: j}, progress)
		case "stop":
			err = b.Stop(ctx, pr, nil, progress)
		case "restart":
			err = b.Restart(ctx, pr, nil, progress)
		case "down":
			o := compose.DownOptions{}
			if opts != nil {
				o = *opts
			}
			err = b.Down(ctx, pr, o, progress)
			a.k.Jobs.Audit("compose.down", pr.Name, "", err)
		}
		return err
	}, func() { a.loadProjects(); a.loadContainers() })
}

// openProjectLogs follows the merged logs of a project.
func (a *App) openProjectLogs(pr *compose.Project) {
	p := &a.cmp
	if p.logsFor == pr.ID && p.logs != nil {
		return
	}
	if p.logsCancel != nil {
		p.logsCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.logsFor, p.logsCancel = pr.ID, cancel
	buf := &logBuffer{a: a}
	p.logs = buf
	go func() {
		b, err := a.k.Compose.For(pr)
		if err == nil {
			b.Logs(ctx, pr, compose.LogsOptions{Follow: true, Tail: 200, Timestamps: true}, buf)
		}
	}()
}

// defaultProjectName derives a Compose name from the file's folder.
func defaultProjectName(file string) string {
	base := strings.ToLower(filepath.Base(filepath.Dir(file)))
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}

// snapshotProject copies a project for saving on a goroutine while the
// view keeps the original.
func snapshotProject(p *compose.Project) *compose.Project {
	cp := *p
	cp.Files = append([]string(nil), p.Files...)
	cp.EnvFiles = append([]string(nil), p.EnvFiles...)
	cp.Profiles = append([]string(nil), p.Profiles...)
	cp.Volumes = maps.Clone(p.Volumes)
	return &cp
}

// saveProject stores a project's metadata.
func (a *App) saveProject(pr *compose.Project, then func()) {
	proj := snapshotProject(pr)
	a.async(func(ctx context.Context) func() {
		err := a.k.Projects.Save(proj)
		return func() {
			if err != nil {
				a.notify(friendlyError(err), true)
				return
			}
			if then != nil {
				then()
			}
		}
	})
}

// askRemoveProject asks before forgetting a project (its files and
// containers stay).
func (a *App) askRemoveProject(pr *compose.Project) {
	a.ask(L.CmpRemoveTitle(pr.Name), L.CmpRemoveMessage(), L.CmpRemove(), func(bool) {
		id, name := pr.ID, pr.Name
		a.async(func(ctx context.Context) func() {
			err := a.k.Projects.Delete(id)
			a.k.Jobs.Audit("compose.project.remove", name, "", err)
			return func() {
				if err != nil {
					a.notify(friendlyError(err), true)
				}
				a.cmp.sel.Set("")
				a.loadProjects()
			}
		})
	})
}

// loadProjectData reads what a project mounts and backs up.
func (a *App) loadProjectData(pr *compose.Project) {
	p := &a.cmp
	if p.data == nil {
		p.data = map[string]*core.ProjectData{}
	}
	if _, ok := p.data[pr.ID]; ok {
		return
	}
	p.data[pr.ID] = nil
	id := pr.ID
	proj := snapshotProject(pr)
	a.async(func(ctx context.Context) func() {
		d, err := a.k.ProjectData(ctx, proj)
		return func() {
			if err != nil {
				return
			}
			p.data[id] = &d
			for _, f := range d.Folders {
				a.measureFolder(f.Source)
			}
		}
	})
}

// measureFolder sums a Windows folder's file sizes in the background.
func (a *App) measureFolder(path string) {
	p := &a.cmp
	if p.fsize == nil {
		p.fsize = map[string]int64{}
	}
	if _, ok := p.fsize[path]; ok {
		return
	}
	p.fsize[path] = -1
	a.async(func(ctx context.Context) func() {
		var n int64
		filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || ctx.Err() != nil {
				return nil
			}
			if d.Type().IsRegular() {
				if info, err := d.Info(); err == nil {
					n += info.Size()
				}
			}
			return nil
		})
		return func() { p.fsize[path] = n }
	})
}

// sizeText is a measured size, "…" while measuring and "—" when unknown.
func sizeText(n int64, ok bool) string {
	switch {
	case !ok:
		return "—"
	case n < 0:
		return "…"
	}
	return jobs.FormatBytes(n)
}

// volumeSize is a volume's size as the Volumes page knows it.
func (a *App) volumeSize(name string) (int64, bool) {
	n, ok := a.vol.sizes[name]
	return n, ok && n > 0
}

// openVolume shows a volume on the Volumes page, selected.
func (a *App) openVolume(name string) {
	a.vol.sel.Set(name)
	a.show(PageVolumes)
	a.loadVolumes()
}

// openStore opens the storage dialog for a named volume.
func (a *App) openStore(pr *compose.Project, key string) {
	ch := pr.Volumes[key]
	mode := string(ch.Mode)
	if mode == "" {
		mode = "native"
	}
	in := &a.cmp.in
	in.key = key
	in.mode.Set(mode)
	in.path.Set(ch.Path)
	a.cmp.dlg = "store"
	a.cmp.open.Set(true)
}

// backupProjectNow backs a project up into the default repository; live
// leaves running services running.
func (a *App) backupProjectNow(name string, live bool) {
	a.startJob(L.CmpBackUpTitle(name), func(ctx context.Context, j *jobs.Job) error {
		if a.k.ComposeBackup == nil {
			return nil
		}
		w := &backup.RepoWriter{Dir: filepath.Join(a.backupDir(), "Repository")}
		o := backupOptions()
		o.Live = live
		_, err := a.k.ComposeBackup(ctx, name, w, o)
		return err
	}, func() { a.bk.loaded = false; a.loadCatalog() })
}

// backupVolumeNow backs one volume up into the default repository.
func (a *App) backupVolumeNow(name string) {
	a.startJob(L.WSLBackupNow()+" "+name, func(ctx context.Context, j *jobs.Job) error {
		_, err := a.k.Backup.BackupVolume(ctx, name, &backup.RepoWriter{Dir: filepath.Join(a.backupDir(), "Repository")}, backupOptions())
		return err
	}, func() { a.bk.loaded = false; a.loadCatalog(); a.loadVolumes() })
}

// loadComposeFile reads a project's first Compose file into the editor.
func (a *App) loadComposeFile(pr *compose.Project) {
	p := &a.cmp
	if len(pr.Files) == 0 {
		return
	}
	path := pr.Files[0]
	if p.fileFor == path {
		return
	}
	p.fileFor, p.file, p.fileErr = path, nil, ""
	a.async(func(ctx context.Context) func() {
		snap, err := configdoc.ReadFile(path)
		return func() {
			if err != nil {
				p.fileErr = friendlyError(err)
				return
			}
			p.fileSnap = snap
			buf := editor.NewBuffer(snap.Text)
			buf.SetLanguage(editor.LanguageFor(path))
			p.file = &editor.State{Buffer: buf}
			p.diagFor = nil
		}
	})
}

// saveComposeFile writes the edited Compose file (conflict-checked, backed
// up), then validates again.
func (a *App) saveComposeFile(pr *compose.Project) {
	p := &a.cmp
	text, snap := p.file.Buffer.String(), p.fileSnap
	if err := configdoc.ParseYAML(text).Validate(); err != nil {
		p.fileErr = friendlyError(err)
		a.changed()
		return
	}
	a.async(func(ctx context.Context) func() {
		_, err := snap.Save(text)
		return func() {
			switch {
			case err == configdoc.ErrConflict:
				p.fileErr = L.CfgConflict()
			case err != nil:
				p.fileErr = friendlyError(err)
			default:
				p.fileErr, p.fileFor = "", ""
				a.loadComposeFile(pr)
				a.validate(pr)
				a.notify(L.CfgSaved(), false)
			}
		}
	})
}

// issueDiagnostics places validation errors on the lines of their keys:
// the key's last segment under the service's block, else the service.
func issueDiagnostics(text string, rep *compose.Report) []editor.Diagnostic {
	var ds []editor.Diagnostic
	add := func(list []compose.Issue, sev editor.Severity) {
		for _, is := range list {
			if start, end, ok := locateKey(text, is.Service, is.Key); ok {
				ds = append(ds, editor.Diagnostic{Start: start, End: end, Severity: sev, Message: is.Message, Source: "WSLPilot"})
			}
		}
	}
	add(rep.Errors, editor.SeverityError)
	add(rep.Warnings, editor.SeverityWarning)
	return ds
}

// locateKey finds the byte range of "key:" inside service's block of a
// Compose file (a line search, enough to mark the line).
func locateKey(text, service, key string) (int, int, bool) {
	seg := key
	if i := strings.LastIndex(key, "."); i >= 0 {
		seg = key[i+1:]
	}
	off, inService := 0, service == ""
	for _, line := range strings.SplitAfter(text, "\n") {
		trim := strings.TrimSpace(line)
		if service != "" && strings.HasPrefix(trim, service+":") {
			inService = true
		} else if inService && seg != "" && strings.HasPrefix(trim, seg+":") {
			st := off + strings.Index(line, seg)
			return st, st + len(strings.TrimRight(strings.TrimSpace(line), "\r")), true
		}
		off += len(line)
	}
	return 0, 0, false
}

// roText marks a read-only mount.
func roText(ro bool) string {
	if ro {
		return " · " + L.DataReadOnly()
	}
	return ""
}
