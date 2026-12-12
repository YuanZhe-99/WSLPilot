package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/compose"
	"github.com/YuanZhe-99/WSLPilot/internal/configdoc"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/restart"
	"github.com/YuanZhe-99/WSLPilot/internal/volume"
	"github.com/YuanZhe-99/WSLPilot/internal/wslc"
	"github.com/YuanZhe-99/WSLPilot/internal/wtprofile"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// containersPage is the state of the WSL Containers page.
type containersPage struct {
	// tab is 0 containers, 1 images, 2 networks; filter 0 all, 1 running,
	// 2 stopped; query filters by name or image.
	tab    *ui.Signal[int]
	filter *ui.Signal[int]
	query  *ui.Signal[string]

	loaded, loading bool
	err             error
	list            []wslc.ContainerSummary
	detail          map[string]wslc.Container
	stats           map[string]wslc.Stats
	images          []wslc.Image
	networks        []wslc.Network
	wt              bool // Windows Terminal is installed

	// sel, isel and nsel are the chosen container ID, image ref and
	// network name.
	sel, isel, nsel *ui.Signal[string]
	dtab            *ui.Signal[int] // the detail's tab

	// sessions are the WSLc sessions running; session is the chosen name.
	// client addresses it (nil = the default CLI session); it is read by
	// background jobs, hence atomic.
	sessions []string
	session  *ui.Signal[string]
	client   atomic.Pointer[wslc.Client]

	storageBytes int64 // the CLI session's storage.vhdx

	// The log of the chosen container, while it is followed.
	logsFor    string
	logs       *logBuffer
	logsCancel context.CancelFunc
	logRev     *ui.Signal[int]
	logQuery   *ui.Signal[string]
	follow     *ui.Signal[bool]
	stamps     *ui.Signal[bool]
	wrap       *ui.Signal[bool]

	// dlg is the open dialog: run, pull, network, cleanup.
	dlg   string
	open  *ui.Signal[bool]
	in    ctrInput
	clean cleanupInput
}

// ctrInput holds the fields of the container dialogs.
type ctrInput struct {
	image, name, ports, env, volumes, command, restart, network, ref, subnet *ui.Signal[string]
	start                                                                    bool
	// replace is the ID of the container the dialog recreates ("" = new).
	replace, replaceName string
}

// init makes the page's signals.
func (p *containersPage) init() {
	p.tab, p.filter, p.query, p.dtab = ui.NewSignal(0), ui.NewSignal(0), ui.NewSignal(""), ui.NewSignal(0)
	p.sel, p.isel, p.nsel, p.session = ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	p.logRev, p.logQuery = ui.NewSignal(0), ui.NewSignal("")
	p.follow, p.stamps, p.wrap = ui.NewSignal(true), ui.NewSignal(true), ui.NewSignal(true)
	p.open = ui.NewSignal(false)
	str := func() *ui.Signal[string] { return ui.NewSignal("") }
	p.in = ctrInput{image: str(), name: str(), ports: str(), env: str(), volumes: str(), command: str(), restart: ui.NewSignal(restart.No),
		network: str(), ref: str(), subnet: str()}
	p.clean.init()
}

// counts are the running and the visible containers.
func (p *containersPage) counts() (running, all int) {
	for _, c := range p.visible() {
		if c.Running() {
			running++
		}
	}
	return running, len(p.visible())
}

// logBuffer collects streamed log text, bounded, safe across goroutines.
type logBuffer struct {
	mu   sync.Mutex
	text []byte
	a    *App
}

// Write appends p and tells the log view.
func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.text = append(b.text, p...)
	if len(b.text) > 512<<10 {
		b.text = append([]byte(nil), b.text[len(b.text)-256<<10:]...)
	}
	b.mu.Unlock()
	b.a.update(func() { b.a.ctr.logRev.Set(b.a.ctr.logRev.Peek() + 1) })
	return len(p), nil
}

// String returns the collected text.
func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.text)
}

// wc is the wslc client of the session the page shows.
func (a *App) wc() *wslc.Client {
	if c := a.ctr.client.Load(); c != nil {
		return c
	}
	return a.k.WSLc
}

// selectSession switches the page to another WSLc session.
func (a *App) selectSession(name string) {
	if name == "" || wslc.IsCLISession(name) {
		a.ctr.client.Store(nil)
	} else {
		a.ctr.client.Store(a.k.WSLc.WithSession(name))
	}
	a.closeLogs()
	a.ctr.sel.Set("")
	a.ctr.isel.Set("")
	a.ctr.nsel.Set("")
	a.loadContainers()
}

// loadContainers reads containers, images and networks.
func (a *App) loadContainers() {
	p := &a.ctr
	if p.loading {
		return
	}
	p.loading = true
	a.async(func(ctx context.Context) func() {
		var sessions []string
		if info, ierr := a.k.WSLc.Info(ctx); ierr == nil {
			for _, ss := range info.Server.Sessions {
				sessions = append(sessions, ss.Name)
			}
		}
		list, err := a.wc().Containers(ctx)
		ids := make([]string, 0, len(list))
		for _, c := range list {
			ids = append(ids, c.ID)
		}
		detail := map[string]wslc.Container{}
		if ds, derr := a.wc().InspectContainers(ctx, ids...); derr == nil {
			for _, d := range ds {
				detail[shortID(d.ID)] = d
			}
		}
		stats := map[string]wslc.Stats{}
		if ss, serr := a.wc().Stats(ctx); serr == nil {
			for _, st := range ss {
				stats[shortID(st.ID)] = st
			}
		}
		imgs, _ := a.wc().Images(ctx)
		nets, _ := a.wc().Networks(ctx)
		wt := wtprofile.Installed()
		var storage int64
		for _, ss := range sessions {
			if wslc.IsCLISession(ss) {
				storage = sessionStorageSize(ss)
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Names < list[j].Names })
		return func() {
			p.loading, p.loaded, p.err = false, true, err
			p.list, p.detail, p.stats, p.images, p.networks, p.wt = list, detail, stats, imgs, nets, wt
			p.sessions, p.storageBytes = sessions, storage
			if p.session.Peek() == "" {
				for _, ss := range sessions {
					if wslc.IsCLISession(ss) {
						p.session.Set(ss)
					}
				}
			}
		}
	})
}

// shortID is the 12-character form wslc lists use.
func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// visible returns the containers the page shows (helpers hidden).
func (p *containersPage) visible() []wslc.ContainerSummary {
	var res []wslc.ContainerSummary
	for _, c := range p.list {
		if d, ok := p.detail[shortID(c.ID)]; ok && d.Labels[volume.HelperLabel] == "1" {
			continue
		}
		res = append(res, c)
	}
	return res
}

// project is the Compose project a container belongs to ("" for none).
func (p *containersPage) project(c wslc.ContainerSummary) string {
	return p.detail[shortID(c.ID)].Labels["com.docker.compose.project"]
}

// find returns a container by ID.
func (p *containersPage) find(id string) (wslc.ContainerSummary, bool) {
	for _, c := range p.list {
		if c.ID == id {
			return c, true
		}
	}
	return wslc.ContainerSummary{}, false
}

// lastLines keeps the last n lines of v.
func lastLines(v string, n int) string {
	lines := strings.Split(strings.TrimRight(v, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// openLogs starts following a container's log.
func (a *App) openLogs(id string) {
	a.closeLogs()
	p := &a.ctr
	ctx, cancel := context.WithCancel(context.Background())
	p.logsFor, p.logsCancel, p.logs = id, cancel, &logBuffer{a: a}
	buf := p.logs
	o := wslc.LogOptions{Follow: p.follow.Peek(), Tail: 500, Timestamps: p.stamps.Peek()}
	go a.wc().Logs(ctx, id, o, buf)
}

// closeLogs stops following.
func (a *App) closeLogs() {
	p := &a.ctr
	if p.logsCancel != nil {
		p.logsCancel()
	}
	p.logsFor, p.logsCancel, p.logs = "", nil, nil
}

// wslcJob runs a WSLc command as a job and reloads the page.
func (a *App) wslcJob(title, audit string, fn func(ctx context.Context) error) {
	a.startJob(title, func(ctx context.Context, j *jobs.Job) error {
		err := fn(ctx)
		if audit != "" {
			a.k.Jobs.Audit(audit, title, "", err)
		}
		return err
	}, func() { a.loadContainers(); a.vol.loaded = false })
}

// openRun opens the run dialog, for image when given.
func (a *App) openRun(image string) {
	in := &a.ctr.in
	for _, v := range []*ui.Signal[string]{in.image, in.name, in.ports, in.env, in.volumes, in.command} {
		v.Set("")
	}
	in.image.Set(image)
	in.restart.Set(restart.No)
	in.replace, in.replaceName, in.start = "", "", true
	a.ctr.dlg = "run"
	a.ctr.open.Set(true)
}

// openEdit opens the run dialog filled from a container, to recreate it.
func (a *App) openEdit(d wslc.Container) {
	a.openRun("")
	editInput(&a.ctr.in, d)
}

// openCtrDialog opens the pull or new-network dialog.
func (a *App) openCtrDialog(dlg string) {
	in := &a.ctr.in
	in.ref.Set("")
	in.network.Set("")
	in.subnet.Set("")
	a.ctr.dlg = dlg
	a.ctr.open.Set(true)
}

// containerDialog is the page's dialog: the one dlg names.
func (a *App) containerDialog() {
	p := &a.ctr
	in := &p.in
	closeIt := func() { p.open.Set(false) }
	ui.Dialog(p.open, func(panel ui.Element) {
		switch p.dlg {
		case "run":
			title, sub := L.CtrRunTitle(), ""
			if in.replace != "" {
				title, sub = L.CtrEditTitle(in.replaceName), L.CtrEditWarning()
			}
			dialogFrame(panel, title, sub, func() {
				ui.ScrollView().Style(fill, s.MaxHeight(460), s.Gap(sp3)).Children(func() {
					field(L.CtrImage(), func() { ui.TextInput(in.image).Placeholder("nginx:latest").Label(L.CtrImage()).Style(fill) })
					field(L.ColName(), func() { ui.TextInput(in.name).Label(L.ColName()).Style(fill) })
					field(L.CtrPorts(), func() {
						ui.TextInput(in.ports).Placeholder("8080:80, 443:443").Label(L.CtrPorts()).Style(fill)
						small(L.CtrPortsHelp())
					})
					field(L.CtrEnv(), func() {
						ui.TextArea(in.env).Label(L.CtrEnv()).Style(fill, s.Height(64))
						small(L.CtrEnvHelp())
					})
					field(L.CtrVolumes(), func() {
						ui.TextArea(in.volumes).Label(L.CtrVolumes()).Style(fill, s.Height(48))
						small(L.CtrVolumesHelp())
					})
					field(L.CtrCommand(), func() { ui.TextInput(in.command).Label(L.CtrCommand()).Style(fill) })
					field(L.CtrRestartPolicy(), func() {
						ui.Select(in.restart, []string{restart.No, restart.Always, restart.UnlessStopped, restart.OnFailure}).Label(L.CtrRestartPolicy()).Style(s.Width(200))
						small(L.CtrRestartHelp())
					})
				})
			}, closeIt, L.CtrRun(), func() bool { return strings.TrimSpace(in.image.Get()) != "" }, func() {
				closeIt()
				spec := runSpec(in)
				if in.replace != "" {
					a.recreate(in.replace, spec)
					return
				}
				a.wslcJob(L.CtrRun()+" "+spec.Image, "", func(ctx context.Context) error {
					id, err := a.wc().Create(ctx, spec)
					if err != nil {
						return err
					}
					return a.wc().Start(ctx, id)
				})
			})
		case "cleanup":
			a.cleanupDialog(panel)
		case "pull":
			dialogFrame(panel, L.ImgPull(), "", func() {
				field(L.CtrImage(), func() { ui.TextInput(in.ref).Placeholder("alpine:3.20").Label(L.CtrImage()).Style(fill).AutoFocus() })
			}, closeIt, L.ImgPull(), func() bool { return strings.TrimSpace(in.ref.Get()) != "" }, func() {
				closeIt()
				ref := strings.TrimSpace(in.ref.Peek())
				a.startJob(L.ImgPull()+" "+ref, func(ctx context.Context, j *jobs.Job) error { return a.wc().Pull(ctx, ref, j) }, a.loadContainers)
			})
		case "network":
			dialogFrame(panel, L.NetCreate(), "", func() {
				field(L.ColName(), func() { ui.TextInput(in.network).Label(L.ColName()).Style(fill).AutoFocus() })
				field(L.NetSubnet(), func() { ui.TextInput(in.subnet).Placeholder("172.30.0.0/16").Label(L.NetSubnet()).Style(fill) })
			}, closeIt, L.NetCreate(), func() bool { return strings.TrimSpace(in.network.Get()) != "" }, func() {
				closeIt()
				name, subnet := strings.TrimSpace(in.network.Peek()), strings.TrimSpace(in.subnet.Peek())
				a.wslcJob(L.NetCreate()+" "+name, "", func(ctx context.Context) error {
					return a.wc().CreateNetwork(ctx, name, wslc.NetworkOptions{Subnet: subnet})
				})
			})
		}
	})
}

// runSpec turns the run dialog into a container spec.
func runSpec(in *ctrInput) wslc.ContainerSpec {
	sp := wslc.ContainerSpec{Image: strings.TrimSpace(in.image.Peek()), Name: strings.TrimSpace(in.name.Peek())}
	for _, p := range splitList(in.ports.Peek()) {
		parts := strings.Split(p, ":")
		pb := wslc.PortBinding{ContainerPort: parts[len(parts)-1]}
		if cp, proto, ok := strings.Cut(pb.ContainerPort, "/"); ok {
			pb.ContainerPort, pb.Protocol = cp, proto
		}
		switch len(parts) {
		case 2:
			pb.HostPort = parts[0]
		case 3:
			pb.HostIP, pb.HostPort = parts[0], parts[1]
		}
		sp.Ports = append(sp.Ports, pb)
	}
	for _, e := range strings.Split(in.env.Peek(), "\n") {
		if e = strings.TrimSpace(e); e != "" {
			sp.Env = append(sp.Env, e)
		}
	}
	for _, v := range strings.Split(in.volumes.Peek(), "\n") {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		// "source:target[:ro]"; a Windows source has a drive colon.
		ro := strings.HasSuffix(v, ":ro")
		v = strings.TrimSuffix(v, ":ro")
		i := strings.LastIndex(v, ":")
		if i <= 1 {
			continue
		}
		src, dst := v[:i], v[i+1:]
		kind := "volume"
		if strings.ContainsAny(src, `\/`) {
			kind = "bind"
		}
		sp.Mounts = append(sp.Mounts, wslc.MountSpec{Type: kind, Source: src, Target: dst, ReadOnly: ro})
	}
	if cmd := strings.TrimSpace(in.command.Peek()); cmd != "" {
		sp.Command = strings.Fields(cmd)
	}
	if pol := in.restart.Peek(); pol != "" && pol != restart.No {
		sp.Labels = map[string]string{restart.Label: pol}
	}
	return sp
}

// splitList splits "a, b c" on commas and spaces.
func splitList(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })
}

// editInput fills the run dialog from a container's inspect data.
// Notes: environment variables the image sets (such as PATH) are shown
// too; they are passed again unchanged.
func editInput(in *ctrInput, d wslc.Container) {
	in.image.Set(d.Config.Image)
	in.name.Set(d.DisplayName())
	in.start, in.replace, in.replaceName = d.State.Running, d.ID, d.DisplayName()
	in.env.Set(strings.Join(d.Config.Env, "\n"))
	in.command.Set(strings.Join(d.Config.Cmd, " "))
	in.ports.Set(strings.Join(portList(d), ", "))
	var vols []string
	for _, m := range d.Mounts {
		src := m.Source
		if m.Type == "volume" {
			src = m.Name
		}
		if m.Type == "tmpfs" || src == "" {
			continue
		}
		v := src + ":" + m.Destination
		if !m.ReadWrite {
			v += ":ro"
		}
		vols = append(vols, v)
	}
	in.volumes.Set(strings.Join(vols, "\n"))
	pol := restart.No
	if v := d.Labels[restart.Label]; v != "" {
		pol = v
	}
	in.restart.Set(pol)
}

// portList is a container's published ports as "host:container".
func portList(d wslc.Container) []string {
	var ports []string
	for cport, binds := range d.Ports {
		for _, b := range binds {
			p := b.HostPort + ":" + cport
			if b.HostIP != "" && b.HostIP != "0.0.0.0" {
				p = b.HostIP + ":" + p
			}
			ports = append(ports, strings.TrimSuffix(p, "/tcp"))
		}
	}
	sort.Strings(ports)
	return ports
}

// recreate replaces a container by one made from spec. The new spec is
// tried first under a temporary name, so an invalid configuration never
// costs the old container.
func (a *App) recreate(oldID string, spec wslc.ContainerSpec) {
	a.wslcJob(L.CtrEdit()+" "+spec.Name, "wslc.container.recreate", func(ctx context.Context) error {
		probe := spec
		probe.Name = spec.Name + "-wslpilot-check"
		probe.Ports = nil // the old container still holds them
		id, err := a.wc().Create(ctx, probe)
		if err != nil {
			return err
		}
		a.wc().Remove(ctx, true, false, id)
		// Safety copy of the container's own files (wslc exports only
		// stopped containers).
		if err := a.wc().Stop(ctx, -1, oldID); err != nil {
			return err
		}
		dir := filepath.Join(a.backupDir(), "Safety")
		os.MkdirAll(dir, 0o755)
		safety := filepath.Join(dir, backup.SafeName("container-"+spec.Name)+"-"+time.Now().Format("20060102-150405")+".tar")
		f, err := os.Create(safety)
		if err != nil {
			return err
		}
		err = a.wc().ExportContainer(ctx, oldID, f)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(safety)
			return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), err)
		}
		if err := a.wc().Remove(ctx, true, false, oldID); err != nil {
			return err
		}
		id, err = a.wc().Create(ctx, spec)
		if err != nil {
			return err
		}
		return a.wc().Start(ctx, id)
	})
}

// addContainerProfile adds a Windows Terminal profile for a container.
func (a *App) addContainerProfile(name string) {
	a.async(func(ctx context.Context) func() {
		fr, err := wtprofile.Default()
		if err == nil {
			err = fr.Put(wtprofile.ContainerShell(name, "sh"))
		}
		return func() {
			if err != nil {
				a.notify(friendlyError(err), true)
			} else {
				a.notify(L.CtrProfileAdded(), false)
			}
		}
	})
}

// sessionStorageSize is the size of a session's storage.vhdx under the
// storage path of settings.yaml (default %LOCALAPPDATA%).
func sessionStorageSize(session string) int64 {
	base := os.Getenv("LOCALAPPDATA")
	if snap, err := configdoc.ReadFile(filepath.Join(base, "wslc", "settings.yaml")); err == nil {
		if v, ok := configdoc.ParseYAML(snap.Text).Get("session.storagePath"); ok && v != "default" && v != "" {
			base = strings.Trim(v, `"'`)
		}
	}
	st, err := os.Stat(filepath.Join(base, "wslc", "sessions", session, "storage.vhdx"))
	if err != nil {
		return 0
	}
	return st.Size()
}

// System cleanup (doc/en-us/gui.md, "Containers"): what `docker system
// prune` does, from WSLc's own prune commands, which have no system-wide
// form. Volumes are WSLPilot's choice, not `wslc volume prune`: a Compose
// project's volumes stay, even with the project down.

// cleanupInput holds the cleanup dialog's choices.
type cleanupInput struct {
	containers, networks, images, allImages *ui.Signal[bool]
	volumes, backup                         *ui.Signal[bool]
}

// init makes the choices' signals.
func (in *cleanupInput) init() {
	b := func() *ui.Signal[bool] { return ui.NewSignal(false) }
	*in = cleanupInput{containers: b(), networks: b(), images: b(), allImages: b(), volumes: b(), backup: b()}
}

// cleanupChoice is what a cleanup removes.
type cleanupChoice struct {
	containers, networks, images, allImages, volumes, backup bool
}

// openCleanup opens the cleanup dialog with the safe choices on.
func (a *App) openCleanup() {
	in := &a.ctr.clean
	in.containers.Set(true)
	in.networks.Set(true)
	in.images.Set(true)
	in.allImages.Set(false)
	in.volumes.Set(false)
	in.backup.Set(true)
	a.ctr.dlg = "cleanup"
	a.ctr.open.Set(true)
	a.loadVolumes()
	if !a.cmp.loaded && a.k.Compose != nil {
		a.loadProjects()
	}
}

// cleanupVolumes lists the volumes a cleanup removes: those none of the
// containers left mounts (stopped ones count as gone when removeStopped)
// and that no added Compose project owns.
// Inputs: owned reports whether a project name is an added project.
func cleanupVolumes(vols []wslc.Volume, cs []wslc.Container, removeStopped bool, owned func(string) bool) []string {
	used := map[string]bool{}
	for _, c := range cs {
		if c.Labels[volume.HelperLabel] == "1" || c.Config.Labels[volume.HelperLabel] == "1" {
			continue
		}
		if removeStopped && !c.State.Running {
			continue
		}
		for _, m := range c.Mounts {
			if m.Type == "volume" {
				used[m.Name] = true
			}
		}
	}
	var out []string
	for _, v := range vols {
		if used[v.Name] || owned(v.Labels[compose.LabelProject]) {
			continue
		}
		out = append(out, v.Name)
	}
	return out
}

// projectOwner reports, for the volumes' project label, whether it names
// an added Compose project.
func (a *App) projectOwner() func(string) bool {
	names := map[string]bool{}
	for _, p := range a.cmp.projects {
		names[p.Name] = true
	}
	return func(n string) bool { return n != "" && names[n] }
}

// cleanupDialog shows what a cleanup removes and runs it.
func (a *App) cleanupDialog(panel ui.Element) {
	p := &a.ctr
	in := &p.clean
	defaultSession := p.client.Load() == nil
	stopped := 0
	for _, c := range p.list {
		if !c.Running() {
			stopped++
		}
	}
	vols := func() []string {
		a.rev.Get()
		var details []wslc.Container
		for _, c := range p.list {
			if d, ok := p.detail[shortID(c.ID)]; ok {
				details = append(details, d)
			}
		}
		return cleanupVolumes(a.vol.list, details, in.containers.Get(), a.projectOwner())
	}
	option := func(on *ui.Signal[bool], label, help string) {
		ui.Column().Style(fill, s.Gap(2)).Children(func() {
			ui.Checkbox(on, label)
			if help != "" {
				small(help).Style(s.Padding(0, 0, 0, 28))
			}
		})
	}
	dialogFrame(panel, L.CtrCleanupTitle(), L.CtrCleanupHelp(), func() {
		option(in.containers, L.CtrCleanupContainers(stopped), L.CtrCleanupContainersHelp())
		option(in.networks, L.CtrCleanupNetworks(), "")
		option(in.images, L.CtrCleanupImages(), "")
		ui.Show(in.images, func() {
			ui.Row().Style(s.Padding(0, 0, 0, 28)).Children(func() { ui.Checkbox(in.allImages, L.CtrCleanupImagesAll()) })
		})
		if !defaultSession {
			small(L.CtrCleanupVolumesOther())
			return
		}
		ui.Dynamic(func() { option(in.volumes, L.CtrCleanupVolumes(len(vols())), L.CtrCleanupVolumesHelp()) })
		ui.Show(in.volumes, func() {
			ui.Column().Style(fill, s.Gap(4), s.Padding(0, 0, 0, 28)).Children(func() {
				ui.Text(func() string { return strings.Join(vols(), ", ") }).Style(s.FontSize(sizeSmall), s.TextColor(colDanger))
				ui.Checkbox(in.backup, L.ConfirmBackupFirst())
			})
		})
	}, func() { p.open.Set(false) }, L.CtrCleanup(), func() bool {
		return in.containers.Get() || in.networks.Get() || in.images.Get() || (in.volumes.Get() && defaultSession)
	}, func() {
		p.open.Set(false)
		a.runCleanup(cleanupChoice{containers: in.containers.Peek(), networks: in.networks.Peek(), images: in.images.Peek(),
			allImages: in.allImages.Peek(), volumes: in.volumes.Peek() && defaultSession, backup: in.backup.Peek()})
	})
}

// runCleanup removes, in order, stopped containers (which frees what only
// they used), unused networks, images, then volumes, as one job.
// Side effects: every step is written to the job's log and the audit log;
// volumes are backed up to Safety first when chosen.
func (a *App) runCleanup(in cleanupChoice) {
	cl := a.wc()
	owned := a.projectOwner()
	a.startJob(L.CtrCleanupTitle(), func(ctx context.Context, j *jobs.Job) error {
		prune := func(kind string, all bool) error {
			j.SetProgress(-1, kind)
			out, err := cl.Prune(ctx, kind, all)
			if strings.TrimSpace(out) != "" {
				j.Logf(strings.TrimSpace(out))
			}
			a.k.Jobs.Audit("wslc."+kind+".prune", kind, "", err)
			return err
		}
		if in.containers {
			if err := prune("container", false); err != nil {
				return err
			}
		}
		if in.networks {
			if err := prune("network", false); err != nil {
				return err
			}
		}
		if in.images {
			if err := prune("image", in.allImages); err != nil {
				return err
			}
		}
		if !in.volumes {
			return nil
		}
		// Read again: the containers removed above no longer hold theirs.
		vs, err := cl.Volumes(ctx)
		if err != nil {
			return err
		}
		cs, err := cl.ContainersDetailed(ctx)
		if err != nil {
			return err
		}
		for _, name := range cleanupVolumes(vs, cs, false, owned) {
			if in.backup {
				j.SetProgress(-1, L.JobBackingUp()+" "+name)
				if _, err := a.k.Backup.BackupVolume(ctx, name, a.safetyWriter(), backupOptions()); err != nil {
					return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), err)
				}
			}
			err := cl.RemoveVolumes(ctx, name)
			a.k.Jobs.Audit("wslc.volume.remove", name, "cleanup", err)
			if err != nil {
				return err
			}
			j.Logf("removed volume " + name)
		}
		return nil
	}, func() { a.loadContainers(); a.loadVolumes() })
}
