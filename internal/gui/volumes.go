package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/compose"
	"github.com/YuanZhe-99/WSLPilot/internal/elevate"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/vhdx"
	"github.com/YuanZhe-99/WSLPilot/internal/volume"
	"github.com/YuanZhe-99/WSLPilot/internal/wslc"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// volumesPage is the state of the Volumes page.
type volumesPage struct {
	loaded, loading bool
	err             error
	list            []wslc.Volume
	users           map[string][]volUse // volume → the containers mounting it
	sizes           map[string]int64    // vhd volume → its VHDX file's size

	// sel is the chosen volume's name.
	sel *ui.Signal[string]

	// dlg is the open dialog: create or export; importing opens the
	// import drawer.
	dlg       string
	open      *ui.Signal[bool]
	importing *ui.Signal[bool]
	in        volInput
	// impSize is the size of the archive impSizeOf names.
	impSize   int64
	impSizeOf string
}

// volUse is a container mounting a volume, and where.
type volUse struct{ container, target string }

// volInput holds the volume dialogs' fields.
type volInput struct {
	name, driver, size, file, target *ui.Signal[string]
	// into is 0 for a new volume, 1 to replace an existing one's contents.
	into  *ui.Signal[int]
	check *ui.Signal[bool]
}

// init makes the page's signals.
func (p *volumesPage) init() {
	p.sel, p.open, p.importing = ui.NewSignal(""), ui.NewSignal(false), ui.NewSignal(false)
	str := func() *ui.Signal[string] { return ui.NewSignal("") }
	p.in = volInput{name: str(), driver: ui.NewSignal("guest"), size: str(), file: str(), target: str(), into: ui.NewSignal(0), check: ui.NewSignal(true)}
}

// resetInput empties the fields for a new dialog.
func (p *volumesPage) resetInput(name string) {
	in := &p.in
	in.name.Set(name)
	in.driver.Set("guest")
	in.size.Set("")
	in.file.Set("")
	in.target.Set("")
	in.into.Set(0)
	in.check.Set(true)
}

// openVolDialog opens the create or export dialog.
func (a *App) openVolDialog(dlg, name string) {
	a.vol.resetInput(name)
	a.vol.dlg = dlg
	a.vol.open.Set(true)
}

// openImport opens the Import TAR drawer.
func (a *App) openImport() {
	a.vol.resetInput("")
	a.show(PageVolumes)
	a.vol.importing.Set(true)
}

// loadVolumes reads the volumes, who mounts them and their sizes.
func (a *App) loadVolumes() {
	p := &a.vol
	if p.loading {
		return
	}
	p.loading = true
	a.async(func(ctx context.Context) func() {
		vs, err := a.k.WSLc.Volumes(ctx)
		users := map[string][]volUse{}
		if cs, cerr := a.k.WSLc.ContainersDetailed(ctx); cerr == nil {
			for _, c := range cs {
				if c.Labels[volume.HelperLabel] == "1" {
					continue
				}
				for _, m := range c.Mounts {
					if m.Type == "volume" {
						users[m.Name] = append(users[m.Name], volUse{c.DisplayName(), m.Destination})
					}
				}
			}
		}
		sizes := map[string]int64{}
		for _, v := range vs {
			if v.Status.HostPath != "" {
				if st, err := os.Stat(v.Status.HostPath); err == nil {
					sizes[v.Name] = st.Size()
				}
			}
		}
		sort.Slice(vs, func(i, j int) bool { return vs[i].Name < vs[j].Name })
		return func() {
			p.loading, p.loaded, p.err, p.list, p.users, p.sizes = false, true, err, vs, users, sizes
			if p.sel.Peek() == "" && len(vs) > 0 {
				p.sel.Set(vs[0].Name)
			}
		}
	})
}

// find returns a volume by name.
func (p *volumesPage) find(name string) (wslc.Volume, bool) {
	for _, v := range p.list {
		if v.Name == name {
			return v, true
		}
	}
	return wslc.Volume{}, false
}

// total is the volumes' summed size.
func (p *volumesPage) total() int64 {
	var n int64
	for _, v := range p.sizes {
		n += v
	}
	return n
}

// ownerProject is the added Compose project that owns a volume ("" when
// none does).
func (a *App) ownerProject(v wslc.Volume) string {
	name := v.Labels[compose.LabelProject]
	if name != "" && a.projectOwner()(name) {
		return name
	}
	return ""
}

// unusedVolumes lists the volumes no container uses and no added Compose
// project owns: a project taken down has no containers, but its volumes
// still hold its data.
func (a *App) unusedVolumes() []string {
	p := &a.vol
	var ns []string
	for _, v := range p.list {
		if len(p.users[v.Name]) == 0 && a.ownerProject(v) == "" {
			ns = append(ns, v.Name)
		}
	}
	return ns
}

// volumesView is the Volumes page: the volumes grouped by project with
// the chosen one beside them, and the Import TAR drawer.
func (a *App) volumesView() {
	p := &a.vol
	if !p.loaded && !p.loading {
		a.loadVolumes()
	}
	if !a.cmp.loaded && !a.cmp.loading && a.k.Compose != nil {
		a.loadProjects()
	}
	a.head(paneHead{title: L.NavVolumes(), sub: func() string {
		a.rev.Get()
		return L.VolSubtitleN(len(p.list), jobs.FormatBytes(p.total()))
	}, actions: func() {
		iconButton(iconRefresh, L.Refresh(), a.loadVolumes)
		ui.Button(L.VolRemoveUnusedDots()).Disabled(func() bool { a.rev.Get(); return len(a.unusedVolumes()) == 0 }).
			OnClick(func() { a.removeVolumes(a.unusedVolumes()) })
		button(iconUpload, L.VolImportDots(), false, a.openImport)
		button(iconPlus, L.VolNew(), true, func() { a.openVolDialog("create", "") })
	}})
	ui.Show(func() bool { a.rev.Get(); return a.report != nil && !a.report.HasWSLc() }, func() {
		body(false, func() { emptyState(iconDatabase, L.DashNotFound(), L.DashWSLcHint(), nil) })
	}, func() {
		body(false, func() {
			ui.Dynamic(func() {
				a.rev.Get()
				if p.err != nil {
					callout(toneBad, iconAlert, friendlyError(p.err), nil)
				}
				if p.loaded && len(p.list) == 0 {
					emptyState(iconDatabase, L.VolNone(), L.VolHelp(), func() {
						button(iconUpload, L.VolImportDots(), false, a.openImport)
					})
					return
				}
				ui.Row().Style(fill, growY, s.MinHeight(0), s.Gap(sp5), s.Align(s.Stretch)).Children(func() {
					ui.ScrollView().Style(s.Width(masterWidth+80), s.NoShrink(true)).Children(a.volumeTable)
					ui.ScrollView().Style(grow, s.Gap(sp4)).Children(func() {
						ui.DynamicOn(p.sel.Get, func(name string) {
							if v, ok := p.find(name); ok {
								a.volumeDetail(v)
							}
						})
					})
				})
			})
		})
	})
	a.volumeDialogs()
	a.importDrawer()
}

// volumeTable is the volumes, grouped by their Compose project, then the
// others, then those not in use.
func (a *App) volumeTable() {
	p := &a.vol
	groups := map[string][]wslc.Volume{}
	var names []string
	const unused, others = "\x00unused", "\x00others"
	for _, v := range p.list {
		g := v.Labels[compose.LabelProject]
		switch {
		case g != "":
		case len(p.users[v.Name]) == 0:
			g = unused
		default:
			g = others
		}
		if _, ok := groups[g]; !ok {
			names = append(names, g)
		}
		groups[g] = append(groups[g], v)
	}
	sort.Slice(names, func(i, j int) bool {
		rank := func(n string) int {
			switch n {
			case others:
				return 1
			case unused:
				return 2
			}
			return 0
		}
		if rank(names[i]) != rank(names[j]) {
			return rank(names[i]) < rank(names[j])
		}
		return names[i] < names[j]
	})
	ui.Column().Style(tableBox).Children(func() {
		ui.Row().Style(tableHead).Children(func() {
			headCell(0, L.ColName())
			headCell(56, L.NetDriver())
			headCell(72, L.VolSize())
		})
		for _, g := range names {
			ui.Row().Style(groupHead).Children(func() {
				switch g {
				case unused:
					ui.Text(L.VolNotInUse()).Style(eyebrow)
				case others:
					ui.Text(L.CtrOther()).Style(eyebrow)
				default:
					ui.Icon(iconLayers).Style(sq(13), s.TextColor(colMuted))
					ui.Text(g).Style(textBold, s.FontSize(sizeSmall))
				}
			})
			for _, v := range groups[g] {
				ui.ButtonBase().Label(v.Name).OnClick(func() { p.sel.Set(v.Name) }).Style(tableRow, s.Dynamic(func() s.Attr {
					if p.sel.Get() == v.Name {
						return s.Of(s.Background(colAccentTint), s.Hover(s.Background(colAccentTint)))
					}
					return s.Of()
				})).Children(func() {
					ui.Row().Style(rowGap, grow, s.Gap(10)).Children(func() {
						ui.Icon(iconDatabase).Style(sq(16), s.TextColor(colMuted))
						ui.Text(v.Name).Style(textBold, oneLine)
					})
					cell(56, func() { small(v.Driver) })
					cell(72, func() { small(sizeText(p.sizes[v.Name], p.sizes[v.Name] > 0)) })
				})
			}
		}
	})
}

// volumeLine is the line under a volume's name: kind, size and owner.
func (a *App) volumeLine(v wslc.Volume) string {
	kind := L.VolGuest()
	if v.Driver == "vhd" {
		kind = L.VolVHD()
	}
	parts := []string{kind, sizeText(a.vol.sizes[v.Name], a.vol.sizes[v.Name] > 0)}
	if pr := a.ownerProject(v); pr != "" {
		parts = append(parts, L.VolKeptBy(pr))
	}
	return strings.Join(parts, " · ")
}

// volumeDetail is the chosen volume: hero with its commands, the
// ownership callout, who uses it, details and its backups.
func (a *App) volumeDetail(v wslc.Volume) {
	project := a.ownerProject(v)
	hero(func() { tile(tileNeutral, tileLarge, iconDatabase, "") }, v.Name, nil, a.volumeLine(v), func() {
		button(iconDownload, L.VolExportDots(), false, func() { a.openVolDialog("export", v.Name) })
		moreButton(func(m *ui.Menu) {
			m.Item(L.VolBackUp()).OnClick(func() { a.backupVolumeNow(v.Name) })
			if v.Driver == "vhd" && v.Status.HostPath != "" {
				m.Item(L.WSLCompact()).OnClick(func() { a.compactVolume(v) })
			}
			m.Item(L.VolReplaceDots()).OnClick(func() {
				a.openImport()
				a.vol.in.into.Set(1)
				a.vol.in.target.Set(v.Name)
			})
			m.Separator()
			m.Item(L.VolDelete()).Danger().OnClick(func() { a.removeVolumes([]string{v.Name}) })
		})
		if project != "" {
			button(iconArchive, L.CmpBackUpProjectDots(), true, func() {
				a.openProject(project)
				a.openComposeDialog("backup")
			})
		} else {
			button(iconArchive, L.VolBackUp(), true, func() { a.backupVolumeNow(v.Name) })
		}
	})
	if project != "" {
		callout(toneAccent, iconInfo, L.VolOfProject(project), func() {
			link(L.CtrOpenProject(), func() { a.openProject(project) })
		})
	} else if v.Labels[compose.LabelProject] != "" {
		callout(toneNeutral, iconInfo, L.VolProject(v.Labels[compose.LabelProject])+" · "+L.VolProjectNotAdded(), nil)
	}
	card(L.VolUsedBy(), nil, func() {
		us := a.vol.users[v.Name]
		if len(us) == 0 {
			small(L.VolNoUsers())
		}
		for _, u := range us {
			ui.Row().Style(rowGap, fill, s.Gap(10)).Children(func() {
				tile(tileContainer, 24, iconBox, "")
				ui.Text(u.container).Style(textBold, grow, oneLine)
				ui.Text(u.target).Style(mono, textMuted)
			})
		}
	})
	card(L.CtrDetails(), nil, func() {
		kvText(L.NetDriver(), v.Driver)
		if v.CreatedAt != "" {
			kvText(L.CtrCreated(), v.CreatedAt)
		}
		if v.Status.HostPath != "" {
			kv(L.VolDisk(), func() { ui.Text(v.Status.HostPath).Style(mono, s.FontSize(sizeSmall)).Selectable() })
		}
	})
	card(L.WSLTabBackups(), nil, func() {
		a.sourceBackups(backup.SourceVolume, v.Name, func() { a.backupVolumeNow(v.Name) })
	})
}

// removeVolumes confirms and removes volumes, backing each up first unless
// the person turns that off (behavior contract).
func (a *App) removeVolumes(names []string) {
	title, typeName := L.VolRemoveUnusedTitle(len(names)), ""
	msg := L.VolRemoveUnusedMessage(strings.Join(names, ", "))
	if len(names) == 1 {
		title, msg, typeName = L.VolRemoveTitle(names[0]), L.VolRemoveMessage(), names[0]
	}
	a.askDanger(title, msg, L.Delete(), typeName, func(backupFirst bool) {
		a.startJob(L.VolRemove()+" "+strings.Join(names, ", "), func(ctx context.Context, j *jobs.Job) error {
			for _, name := range names {
				if backupFirst {
					j.SetProgress(-1, L.JobBackingUp()+" "+name)
					if _, err := a.k.Backup.BackupVolume(ctx, name, a.safetyWriter(), backupOptions()); err != nil {
						return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), err)
					}
				}
				err := a.k.WSLc.RemoveVolumes(ctx, name)
				a.k.Jobs.Audit("wslc.volume.remove", name, "", err)
				if err != nil {
					return err
				}
			}
			return nil
		}, func() { a.vol.sel.Set(""); a.loadVolumes() })
	})
}

// compactVolume confirms and compacts a vhd volume's disk.
func (a *App) compactVolume(v wslc.Volume) {
	path, name := v.Status.HostPath, v.Name
	a.ask(L.WSLCompactTitle(name), L.VolCompactMessage(), L.WSLCompact(), func(bool) {
		a.startJob(L.WSLCompact()+" "+name, func(ctx context.Context, j *jobs.Job) error {
			j.SetProgress(-1, L.VolStoppingSession())
			if err := a.k.WSLc.TerminateSession(ctx); err != nil {
				return err
			}
			time.Sleep(2 * time.Second)
			j.SetProgress(-1, L.JobElevated())
			r, err := vhdx.Compact(ctx, elevate.Run, path, j.Logf)
			if err == nil {
				j.Logf(L.WSLCompacted(jobs.FormatBytes(r.Before), jobs.FormatBytes(r.After)))
			}
			a.k.Jobs.Audit("wslc.volume.compact", name, "", err)
			return err
		}, a.loadVolumes)
	})
}

// volumeDialogs is the create or export dialog.
func (a *App) volumeDialogs() {
	p := &a.vol
	in := &p.in
	closeIt := func() { p.open.Set(false) }
	ui.Dialog(p.open, func(panel ui.Element) {
		switch p.dlg {
		case "create":
			dialogFrame(panel, L.VolCreate(), "", func() { volumeFields(in) }, closeIt, L.VolCreate(), func() bool { return volumeInputOK(in) }, func() {
				closeIt()
				name, driver, size := strings.TrimSpace(in.name.Peek()), in.driver.Peek(), in.size.Peek()
				a.startJob(L.VolCreate()+" "+name, func(ctx context.Context, j *jobs.Job) error {
					opts := map[string]string{}
					if driver == "vhd" {
						opts["SizeBytes"] = strconv.FormatInt(parseSize(size), 10)
					}
					return a.k.WSLc.CreateVolume(ctx, name, driver, opts, nil)
				}, a.loadVolumes)
			})
		case "export":
			name := in.name.Peek()
			dialogFrame(panel, L.VolExport()+" "+name, L.VolExportHelp(), func() {
				a.pathField(L.WSLExportTo(), in.file, false)
			}, closeIt, L.VolExport(), func() bool { return in.file.Get() != "" }, func() {
				closeIt()
				file := in.file.Peek()
				a.startJob(L.VolExport()+" "+name, func(ctx context.Context, j *jobs.Job) error {
					f, err := os.Create(file)
					if err != nil {
						return err
					}
					st, err := a.k.Volumes.Export(ctx, name, &jobs.ProgressWriter{Job: j, Writer: f, Step: L.VolExport()})
					if cerr := f.Close(); err == nil {
						err = cerr
					}
					if err != nil {
						os.Remove(file)
						return err
					}
					j.Logf(L.VolEntries(int(st.Entries), jobs.FormatBytes(st.Bytes)))
					return nil
				}, nil)
			})
		}
	})
}

// importDrawer is "Import a TAR archive", a panel at the window's right
// edge: the archive, where it goes, what is kept and the entry check.
func (a *App) importDrawer() {
	p := &a.vol
	in := &p.in
	ui.DialogBase(p.importing, func(back, panel ui.Element) {
		back.Style(s.Background(colScrim), s.Direction(s.Horizontal), s.Align(s.Stretch), s.Justify(s.End))
		panel.Style(s.Width(drawerWidth), s.Height(s.Fill), s.Background(colPane), s.Padding(sp5), s.Gap(sp4),
			s.Shadow(s.BoxShadow{X: -8, Blur: 32, Color: colShadow}))
		closeIt := func() { p.importing.Set(false) }
		ui.Row().Style(rowGap, fill).Children(func() {
			ui.Text(L.VolImportTitle()).Style(s.FontSize(18), s.FontWeight(650), grow)
			iconButton(iconClose, L.Close(), closeIt)
		})
		ui.ScrollView().Style(fill, growY, s.Gap(sp4)).Children(func() {
			ui.Column().Style(fill, s.Gap(sp2), s.Padding(sp5, sp4), s.Radius(radiusCard), s.BorderWidth(1), s.BorderColor(colBorder),
				s.Background(colInset), s.Align(s.Center)).Children(func() {
				ui.Icon(iconUpload).Style(sq(24), s.TextColor(colMuted))
				ui.Text(func() string {
					if f := in.file.Get(); f != "" {
						return f
					}
					return L.VolPickArchive()
				}).Style(s.TextAlign(s.Center), s.FontSize(sizeSmall))
				ui.Text(func() string {
					a.rev.Get()
					if p.impSize > 0 && p.impSizeOf == in.file.Get() {
						return L.VolArchiveSize(jobs.FormatBytes(p.impSize))
					}
					return ""
				}).Style(textSmall)
				a.browse(L.VolArchive(), in.file, false, "tar", "gz", "tgz", "zst")
			})
			ui.Watch(in.file.Get, func(file, _ string) { a.statArchive(file) })
			field(L.VolTarget(), func() {
				ui.RadioGroup(func() {
					ui.Radio(in.into, 0, L.VolIntoNew())
					ui.Radio(in.into, 1, L.VolIntoExisting()).Disabled(func() bool { a.rev.Get(); return len(p.list) == 0 })
				})
			})
			ui.DynamicOn(in.into.Get, func(into int) {
				if into == 0 {
					volumeFields(in)
					return
				}
				ui.Dynamic(func() {
					a.rev.Get()
					names := make([]string, len(p.list))
					for i, v := range p.list {
						names[i] = v.Name
					}
					field(L.VolTarget(), func() { ui.Select(in.target, names).Label(L.VolTarget()).Style(fill) })
				})
				callout(toneWarn, iconAlert, L.VolReplaceWarning(), nil)
			})
			ui.Column().Style(fill, s.Gap(4), s.Padding(sp3), s.Radius(radiusCard), s.Background(colAccentTint)).Children(func() {
				ui.Text(L.VolKeptTitle()).Style(textBold, s.FontSize(sizeSmall))
				ui.Text(L.VolKept()).Style(s.FontSize(sizeSmall))
				small(L.VolImportHelp())
			})
			ui.Checkbox(in.check, L.VolCheckAfter())
		})
		ui.Row().Style(fill, s.Gap(sp2), s.Justify(s.End)).Children(func() {
			ui.Button(L.Cancel()).OnClick(closeIt)
			ui.PrimaryButton(L.VolImportGo()).Disabled(func() bool {
				if in.file.Get() == "" {
					return true
				}
				if in.into.Get() == 0 {
					return !volumeInputOK(in)
				}
				return in.target.Get() == ""
			}).OnClick(func() {
				closeIt()
				job := importJob{file: in.file.Peek(), check: in.check.Peek()}
				if in.into.Peek() == 0 {
					job.name, job.driver, job.size = strings.TrimSpace(in.name.Peek()), in.driver.Peek(), parseSize(in.size.Peek())
				} else {
					job.target = in.target.Peek()
				}
				a.importVolume(job)
			})
		})
	})
}

// statArchive reads the chosen archive's size off the UI thread.
func (a *App) statArchive(file string) {
	p := &a.vol
	p.impSizeOf, p.impSize = file, 0
	if file == "" {
		return
	}
	a.async(func(ctx context.Context) func() {
		st, err := os.Stat(file)
		return func() {
			if err == nil && p.impSizeOf == file {
				p.impSize = st.Size()
			}
		}
	})
}

// importJob is what an import does: into a new volume (name, driver,
// size) or over target's contents.
type importJob struct {
	file, name, driver, target string
	size                       int64
	check                      bool
}

// importVolume runs a TAR import, with a safety backup before replacing.
func (a *App) importVolume(in importJob) {
	name := in.target
	if name == "" {
		name = in.name
	}
	a.startJob(L.VolImport()+" "+name, func(ctx context.Context, j *jobs.Job) error {
		f, err := os.Open(in.file)
		if err != nil {
			return err
		}
		defer f.Close()
		size := int64(0)
		if st, err := f.Stat(); err == nil {
			size = st.Size()
		}
		o := volume.ImportOptions{Labels: map[string]string{}}
		replace := in.target != ""
		if !replace {
			o.Create, o.Driver, o.Size = true, in.driver, in.size
		} else {
			j.SetProgress(-1, L.JobBackingUp())
			if _, err := a.k.Backup.BackupVolume(ctx, name, a.safetyWriter(), backupOptions()); err != nil {
				return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), err)
			}
			o.Replace = true
		}
		st, found, err := a.k.Volumes.Import(ctx, name, &jobs.ProgressReader{Job: j, Reader: f, Total: size, Step: L.VolImport()}, o)
		if replace {
			a.k.Jobs.Audit("wslc.volume.replace", name, in.file, err)
		}
		if err != nil {
			return err
		}
		j.Logf(L.VolImported(int(st.Entries), found))
		// The archive lists "./" itself, which is not counted inside.
		if in.check && found < st.Entries-1 {
			return errors.New(L.VolCheckFailed(st.Entries, found))
		}
		return nil
	}, a.loadVolumes)
}

// volumeFields are the name, driver and size inputs.
func volumeFields(in *volInput) {
	field(L.ColName(), func() { ui.TextInput(in.name).Label(L.ColName()).Style(fill) })
	field(L.NetDriver(), func() {
		ui.Select(in.driver, []string{"guest", "vhd"}).Label(L.NetDriver()).Style(s.Width(160))
		small(L.VolDriverHelp())
	})
	ui.Show(func() bool { return in.driver.Get() == "vhd" }, func() {
		field(L.VolSize(), func() { ui.TextInput(in.size).Placeholder("10GB").Label(L.VolSize()).Style(s.Width(160)) })
	})
}

// volumeInputOK reports whether the name (and a vhd's size) is filled.
func volumeInputOK(in *volInput) bool {
	if strings.TrimSpace(in.name.Get()) == "" {
		return false
	}
	return in.driver.Get() != "vhd" || parseSize(in.size.Get()) > 0
}

// parseSize reads "10GB", "512M" or bytes (binary units, as wslc).
func parseSize(v string) int64 {
	v = strings.ToUpper(strings.TrimSpace(v))
	mult := int64(1)
	for _, u := range []struct {
		suf string
		m   int64
	}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"T", 1 << 40}, {"G", 1 << 30}, {"M", 1 << 20}, {"K", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(v, u.suf) {
			v, mult = strings.TrimSpace(strings.TrimSuffix(v, u.suf)), u.m
			break
		}
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n * mult
}
