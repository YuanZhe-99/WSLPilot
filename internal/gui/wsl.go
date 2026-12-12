package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/configdoc"
	"github.com/YuanZhe-99/WSLPilot/internal/elevate"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/vhdx"
	"github.com/YuanZhe-99/WSLPilot/internal/wsl"
	"github.com/YuanZhe-99/WSLPilot/internal/wtprofile"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// wslPage is the state of the WSL page.
type wslPage struct {
	loaded, loading bool
	err             error
	distros         []wsl.Distro
	// sel is the name of the distribution shown beside the list.
	sel    *ui.Signal[string]
	filter *ui.Signal[string]
	// tab is the detail's tab: Overview, Backups.
	tab *ui.Signal[int]

	measuring map[string]bool
	df        map[string]wsl.DiskUsage
	compact   *bool // wsl.exe has --manage --compact

	// settingsFor is the distribution whose settings page shows ("" for
	// the list, "*" for all of WSL without one); scope 0 is its wsl.conf,
	// 1 all of WSL (.wslconfig).
	settingsFor *ui.Signal[string]
	scope       *ui.Signal[int]
	conf        confForm
	confDistro  string
	wslconfig   confForm

	// dlg is the open dialog: install, import, export, move, resize,
	// user, compact; open follows it.
	dlg       string
	open      *ui.Signal[bool]
	online    []wsl.OnlineDistro
	onlineErr error
	in        wslInput
}

// wslInput holds the fields of the WSL dialogs.
type wslInput struct {
	distro                                         string
	name, location, file, format, size, user, pick *ui.Signal[string]
	web, vhd, backup                               *ui.Signal[bool]
}

// init makes the page's signals.
func (p *wslPage) init() {
	p.sel, p.filter, p.tab = ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(0)
	p.settingsFor, p.scope, p.open = ui.NewSignal(""), ui.NewSignal(0), ui.NewSignal(false)
	str := func() *ui.Signal[string] { return ui.NewSignal("") }
	p.in = wslInput{name: str(), location: str(), file: str(), format: ui.NewSignal("tar"), size: str(), user: str(), pick: str(),
		web: ui.NewSignal(false), vhd: ui.NewSignal(false), backup: ui.NewSignal(true)}
	p.conf.init(configdoc.WSLConf, false)
	p.wslconfig.init(configdoc.WSLConfig, false)
}

// openDialog resets the dialog fields and opens a dialog.
func (a *App) openWSLDialog(dlg, distro string) {
	p := &a.wsl
	in := &p.in
	in.distro = distro
	for _, v := range []*ui.Signal[string]{in.name, in.location, in.file, in.size, in.user, in.pick} {
		v.Set("")
	}
	in.format.Set("tar")
	in.web.Set(false)
	in.vhd.Set(false)
	in.backup.Set(true)
	p.dlg = dlg
	p.open.Set(true)
}

// loadDistros reads the distribution list; the first load selects the
// default distribution.
func (a *App) loadDistros() {
	p := &a.wsl
	if p.loading {
		return
	}
	p.loading = true
	a.async(func(ctx context.Context) func() {
		ds, err := a.k.WSL.List(ctx)
		var comp *bool
		if p.compact == nil {
			v := a.k.WSL.SupportsCompact(ctx)
			comp = &v
		}
		return func() {
			p.loading, p.loaded, p.err, p.distros = false, true, err, ds
			if comp != nil {
				p.compact = comp
			}
			if _, ok := p.find(p.sel.Peek()); !ok {
				name := ""
				for _, d := range ds {
					if d.Default || name == "" {
						name = d.Name
					}
				}
				p.sel.Set(name)
			}
			for _, d := range ds {
				if d.Running && d.Version == 2 {
					if _, ok := p.df[d.Name]; !ok && !p.measuring[d.Name] {
						a.measure(d.Name)
					}
				}
			}
		}
	})
}

// find returns a distribution by name.
func (p *wslPage) find(name string) (wsl.Distro, bool) {
	for _, d := range p.distros {
		if d.Name == name {
			return d, true
		}
	}
	return wsl.Distro{}, false
}

// defaultDistro is the default distribution, when there is one.
func (a *App) defaultDistro() (wsl.Distro, bool) {
	for _, d := range a.wsl.distros {
		if d.Default {
			return d, true
		}
	}
	return wsl.Distro{}, false
}

// distroJob runs a job that changes a distribution and reloads the list;
// audit names a destructive action to log ("" for none).
func (a *App) distroJob(title, distro, audit string, fn jobs.Func) {
	a.startJob(title, func(ctx context.Context, j *jobs.Job) error {
		err := fn(ctx, j)
		if audit != "" {
			a.k.Jobs.Audit(audit, distro, "", err)
		}
		return err
	}, a.loadDistros)
}

// measure reads df in a running distribution.
func (a *App) measure(name string) {
	if a.wsl.measuring == nil {
		a.wsl.measuring = map[string]bool{}
	}
	a.wsl.measuring[name] = true
	a.async(func(ctx context.Context) func() {
		u, err := a.k.WSL.DF(ctx, name)
		return func() {
			if err != nil {
				return // stays unmeasured; the disk shows its file size only
			}
			if a.wsl.df == nil {
				a.wsl.df = map[string]wsl.DiskUsage{}
			}
			a.wsl.df[name] = u
		}
	})
}

// setSparse turns sparse VHD on or off.
func (a *App) setSparse(name string, on bool) {
	title := L.WSLSparseOff()
	if on {
		title = L.WSLSparseOn()
	}
	a.distroJob(title, name, "", func(ctx context.Context, j *jobs.Job) error {
		if err := a.k.WSL.Terminate(ctx, name); err != nil {
			return err
		}
		return a.k.WSL.SetSparse(ctx, name, on)
	})
}

// backupOptions are the defaults for safety and manual backups.
func backupOptions() backup.Options { return backup.Options{} }

// safetyWriter is where backups made before a danger action go.
func (a *App) safetyWriter() backup.Writer {
	return &backup.ArchiveWriter{Dir: filepath.Join(a.backupDir(), "Safety"), Compression: backup.CompressZstd}
}

// backupDistroNow backs a distribution up into the default repository.
func (a *App) backupDistroNow(name string) {
	a.startJob(L.WSLBackupNow()+" "+name, func(ctx context.Context, j *jobs.Job) error {
		w := &backup.RepoWriter{Dir: filepath.Join(a.backupDir(), "Repository")}
		it, err := a.k.Backup.BackupDistro(ctx, name, w, backupOptions())
		if err == nil {
			j.Logf(it.Path)
		}
		return err
	}, func() { a.loadDistros(); a.bk.loaded = false; a.loadCatalog() })
}

// openInstall opens the install dialog and loads the online list.
func (a *App) openInstall() {
	p := &a.wsl
	a.openWSLDialog("install", "")
	if p.online != nil {
		return
	}
	a.async(func(ctx context.Context) func() {
		ds, err := a.k.WSL.ListOnline(ctx)
		return func() { p.online, p.onlineErr = ds, err }
	})
}

// askShutdown asks before shutting WSL down.
func (a *App) askShutdown() {
	a.ask(L.WSLShutdownTitle(), L.WSLShutdownMessage(), L.WSLShutdown(), func(bool) {
		a.startJob(L.WSLShutdown(), func(ctx context.Context, j *jobs.Job) error {
			err := a.k.WSL.Shutdown(ctx)
			a.k.Jobs.Audit("wsl.shutdown", "", "", err)
			return err
		}, a.loadDistros)
	})
}

// askUnregister asks before unregistering a distribution, offering a
// backup first (on by default) and the name to type.
func (a *App) askUnregister(name string) {
	a.askDanger(L.WSLUnregisterTitle(name), L.WSLUnregisterMessage(), L.WSLUnregister(), name, func(backupFirst bool) {
		a.distroJob(L.WSLUnregister()+" "+name, name, "wsl.unregister", func(ctx context.Context, j *jobs.Job) error {
			if backupFirst {
				j.SetProgress(-1, L.JobBackingUp())
				if _, err := a.k.Backup.BackupDistro(ctx, name, a.safetyWriter(), backupOptions()); err != nil {
					return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), err)
				}
			}
			return a.k.WSL.Unregister(ctx, name)
		})
	})
}

// askConvert asks before converting a distribution to the other version.
func (a *App) askConvert(d wsl.Distro) {
	other := 1
	if d.Version == 1 {
		other = 2
	}
	a.ask(L.WSLConvertTitle(d.Name, other), L.WSLConvertMessage(), L.WSLConvert(other), func(bool) {
		a.distroJob(L.WSLConvert(other), d.Name, "wsl.set-version", func(ctx context.Context, j *jobs.Job) error {
			return a.k.WSL.SetVersion(ctx, d.Name, other, j)
		})
	})
}

// wslDialog is the WSL page's dialog: the one dlg names.
func (a *App) wslDialog() {
	p := &a.wsl
	in := &p.in
	closeIt := func() { p.open.Set(false) }
	ui.Dialog(p.open, func(panel ui.Element) {
		switch p.dlg {
		case "install":
			a.installDialog(panel)
		case "import":
			a.importDialog(panel)
		case "export":
			a.exportDialog(panel)
		case "compact":
			a.compactDialog(panel)
		case "move":
			dialogFrame(panel, L.WSLMoveTitle(in.distro), L.WSLMoveHelp(), func() {
				a.pathField(L.WSLNewLocation(), in.location, true)
			}, closeIt, L.WSLMove(), func() bool { return in.location.Get() != "" }, func() {
				closeIt()
				name, loc := in.distro, in.location.Peek()
				a.distroJob(L.WSLMove()+" "+name, name, "wsl.move", func(ctx context.Context, j *jobs.Job) error {
					if err := a.k.WSL.Terminate(ctx, name); err != nil {
						return err
					}
					return a.k.WSL.Move(ctx, name, loc, j)
				})
			})
		case "resize":
			dialogFrame(panel, L.WSLResizeTitle(in.distro), L.WSLResizeHelp(), func() {
				field(L.WSLNewSize(), func() { ui.TextInput(in.size).Placeholder("256GB").Label(L.WSLNewSize()).Style(fill) })
			}, closeIt, L.WSLResize(), func() bool {
				v := in.size.Get()
				return v != "" && (configdoc.Field{Kind: configdoc.Size}).Validate(v) == nil
			}, func() {
				closeIt()
				name, size := in.distro, in.size.Peek()
				a.distroJob(L.WSLResize()+" "+name, name, "wsl.resize", func(ctx context.Context, j *jobs.Job) error {
					if err := a.k.WSL.Terminate(ctx, name); err != nil {
						return err
					}
					return a.k.WSL.Resize(ctx, name, size)
				})
			})
		case "user":
			dialogFrame(panel, L.WSLDefaultUser(), "", func() {
				field(L.WSLUserName(), func() { ui.TextInput(in.user).Label(L.WSLUserName()).Style(fill).AutoFocus() })
			}, closeIt, L.Save(), func() bool { return strings.TrimSpace(in.user.Get()) != "" }, func() {
				closeIt()
				name, user := in.distro, strings.TrimSpace(in.user.Peek())
				a.distroJob(L.WSLDefaultUser(), name, "", func(ctx context.Context, j *jobs.Job) error {
					return a.k.WSL.SetDefaultUser(ctx, name, user)
				})
			})
		}
	})
}

// installDialog chooses a distribution from the online list.
func (a *App) installDialog(panel ui.Element) {
	p := &a.wsl
	in := &p.in
	pick := func() string {
		for _, d := range p.online {
			if d.FriendlyName+" ("+d.Name+")" == in.pick.Get() {
				return d.Name
			}
		}
		return ""
	}
	dialogFrame(panel, L.WSLInstallTitle(), "", func() {
		ui.Dynamic(func() {
			a.rev.Get()
			switch {
			case p.onlineErr != nil:
				errorText(friendlyError(p.onlineErr))
			case p.online == nil:
				spinnerLine(L.Loading())
			default:
				names := make([]string, len(p.online))
				for i, d := range p.online {
					names[i] = d.FriendlyName + " (" + d.Name + ")"
				}
				field(L.WSLDistribution(), func() { ui.Select(in.pick, names).Label(L.WSLDistribution()).Style(fill) })
			}
		})
		field(L.WSLNameOptional(), func() { ui.TextInput(in.name).Label(L.WSLNameOptional()).Style(fill) })
		a.pathField(L.WSLLocationOptional(), in.location, true)
		ui.Checkbox(in.web, L.WSLWebDownload())
	}, func() { p.open.Set(false) }, L.WSLInstall(), func() bool { return pick() != "" }, func() {
		p.open.Set(false)
		distro, o := ui.Untrack(pick), wsl.InstallOptions{Name: in.name.Peek(), Location: in.location.Peek(), WebDownload: in.web.Peek()}
		a.startJob(L.WSLInstall()+" "+distro, func(ctx context.Context, j *jobs.Job) error {
			return a.k.WSL.Install(ctx, distro, o, j)
		}, a.loadDistros)
	})
}

// importDialog imports a TAR or VHDX as a new distribution.
func (a *App) importDialog(panel ui.Element) {
	in := &a.wsl.in
	dialogFrame(panel, L.WSLImportTitle(), L.WSLImportHelp(), func() {
		a.pathField(L.WSLImportFile(), in.file, false, "tar", "gz", "xz", "vhdx", "wsl")
		field(L.ColName(), func() { ui.TextInput(in.name).Label(L.ColName()).Style(fill) })
		ui.Show(func() bool { return in.name.Get() != "" && !validDistroName(in.name.Get()) }, func() { errorText(L.WSLBadName()) })
		a.pathField(L.WSLLocation(), in.location, true)
		ui.Checkbox(in.vhd, L.WSLImportVHD())
	}, func() { a.wsl.open.Set(false) }, L.WSLImport(), func() bool {
		return in.file.Get() != "" && validDistroName(in.name.Get()) && in.location.Get() != ""
	}, func() {
		a.wsl.open.Set(false)
		name, loc, file, vhd := in.name.Peek(), in.location.Peek(), in.file.Peek(), in.vhd.Peek()
		a.startJob(L.WSLImport()+" "+name, func(ctx context.Context, j *jobs.Job) error {
			vhd = vhd || strings.HasSuffix(strings.ToLower(file), ".vhdx")
			return a.k.WSL.Import(ctx, name, loc, file, wsl.ImportOptions{VHD: vhd}, nil, j)
		}, a.loadDistros)
	})
}

// exportDialog exports a distribution to a file.
func (a *App) exportDialog(panel ui.Element) {
	in := &a.wsl.in
	dialogFrame(panel, L.WSLExportTitle(in.distro), L.WSLExportHelp(), func() {
		field(L.WSLFormat(), func() {
			ui.Select(in.format, []string{"tar", "tar.gz", "tar.xz", "vhd"}).Label(L.WSLFormat()).Style(s.Width(200))
		})
		ui.Show(func() bool { return in.format.Get() == string(wsl.FormatVHD) }, func() {
			callout(toneWarn, iconAlert, L.WSLExportVHDWarning(), nil)
		})
		a.pathField(L.WSLExportTo(), in.file, false)
	}, func() { a.wsl.open.Set(false) }, L.WSLExport(), func() bool { return in.file.Get() != "" }, func() {
		a.wsl.open.Set(false)
		name, file, format := in.distro, in.file.Peek(), in.format.Peek()
		a.distroJob(L.WSLExport()+" "+name, name, "", func(ctx context.Context, j *jobs.Job) error {
			d, err := a.k.WSL.Get(ctx, name)
			if err != nil {
				return err
			}
			switch {
			case format == string(wsl.FormatVHD):
				// The utility VM keeps the disk attached after --terminate
				// (ERROR_SHARING_VIOLATION, verified on 3.0.3.0): only a
				// shutdown releases it.
				j.SetProgress(-1, L.WSLShutdown())
				if err := a.k.WSL.Shutdown(ctx); err != nil {
					return err
				}
			case d.Running:
				j.SetProgress(-1, L.JobStopping(name))
				if err := a.k.WSL.Terminate(ctx, name); err != nil {
					return err
				}
			}
			err = a.k.WSL.Export(ctx, name, file, wsl.ExportFormat(format), nil)
			if err != nil {
				os.Remove(file)
			}
			return err
		})
	})
}

// compactSteps are what compaction will do, in order.
func (a *App) compactSteps(d wsl.Distro) []string {
	official := a.wsl.compact != nil && *a.wsl.compact
	st := []string{L.WSLCompactStep1(d.Name)}
	if official {
		st = append(st, L.WSLCompactStep2Official(d.Name))
	} else {
		others := 0
		for _, o := range a.wsl.distros {
			if o.Running && o.Name != d.Name {
				others++
			}
		}
		st = append(st, L.WSLCompactStep2Shutdown(others), L.WSLCompactStep3Admin())
	}
	return append(st, L.WSLCompactStepCheck(d.Name))
}

// compactDialog shows the steps compaction takes, "Back up first" (on),
// and the action.
func (a *App) compactDialog(panel ui.Element) {
	p := &a.wsl
	d, ok := p.find(p.in.distro)
	if !ok {
		return
	}
	official := p.compact != nil && *p.compact
	sub := ""
	if u, measured := p.df[d.Name]; measured && d.DiskBytes > u.UsedBytes {
		sub = L.WSLReclaimShort(jobs.FormatBytes(d.DiskBytes - u.UsedBytes))
	}
	label := L.WSLCompact()
	if !official {
		label = L.WSLCompactShutdown()
	}
	dialogFrame(panel, L.WSLCompactTitle(d.Name), sub, func() {
		steps(a.compactSteps(d)...)
		ui.Row().Style(insetLook, fill).Children(func() { ui.Checkbox(p.in.backup, L.WSLCompactBackupFirst()) })
	}, func() { p.open.Set(false) }, label, nil, func() {
		p.open.Set(false)
		a.runCompact(d, official, p.in.backup.Peek())
	})
}

// runCompact compacts a distribution's disk as a job.
func (a *App) runCompact(d wsl.Distro, official, backupFirst bool) {
	a.distroJob(L.WSLCompact()+" "+d.Name, d.Name, "wsl.compact", func(ctx context.Context, j *jobs.Job) error {
		before := d.DiskBytes
		if backupFirst {
			j.SetProgress(-1, L.JobBackingUp())
			if _, err := a.k.Backup.BackupDistro(ctx, d.Name, a.safetyWriter(), backupOptions()); err != nil {
				return fmt.Errorf("%s: %w", L.JobBackupFailedStop(), err)
			}
		}
		if d.Running {
			j.SetProgress(-1, L.JobTrim())
			a.k.WSL.Exec(ctx, d.Name, "root", "fstrim", "-a")
		}
		if official {
			j.SetProgress(-1, L.WSLCompact())
			if err := a.k.WSL.Compact(ctx, d.Name, j); err != nil {
				return err
			}
		} else {
			j.SetProgress(-1, L.WSLShutdown())
			if err := a.k.WSL.Shutdown(ctx); err != nil {
				return err
			}
			time.Sleep(2 * time.Second)
			j.SetProgress(-1, L.JobElevated())
			if _, err := vhdx.Compact(ctx, elevate.Run, d.VHDPath, j.Logf); err != nil {
				return err
			}
		}
		if st, err := os.Stat(d.VHDPath); err == nil {
			j.Logf(L.WSLCompacted(jobs.FormatBytes(before), jobs.FormatBytes(st.Size())))
		}
		return nil
	})
}

// addDistroProfile adds a Windows Terminal profile for the distribution.
func (a *App) addDistroProfile(name string) {
	a.async(func(ctx context.Context) func() {
		fr, err := wtprofile.Default()
		if err == nil {
			err = fr.Put(wtprofile.DistroShell(name, "", "~"))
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

// validDistroName follows WSL's rule: letters, digits, '.', '-', '_'.
func validDistroName(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// updateCommand is the package update command for a distribution flavor
// (os-release ID, as WSL records it), run in a terminal the user watches.
// Returns: "" for a flavor WSLPilot does not know.
func updateCommand(flavor string) string {
	switch strings.ToLower(flavor) {
	case "ubuntu", "debian", "kali", "kali-linux", "pengwin":
		return "apt-get update && apt-get -y full-upgrade"
	case "fedora", "almalinux", "rocky", "rhel", "centos", "ol":
		return "dnf -y upgrade"
	case "opensuse-tumbleweed":
		return "zypper --non-interactive dup"
	case "opensuse-leap", "sles", "opensuse":
		return "zypper --non-interactive up"
	case "arch", "archlinux":
		return "pacman -Syu --noconfirm"
	case "alpine":
		return "apk update && apk upgrade"
	}
	return ""
}

// distroSettings opens a distribution's settings page (or all of WSL).
func (a *App) distroSettings(name string, scope int) {
	a.wsl.scope.Set(scope)
	a.wsl.settingsFor.Set(name)
}

// distroConf points the wsl.conf form at a distribution.
func (a *App) distroConf(name string) *confForm {
	p := &a.wsl
	f := &p.conf
	if p.confDistro != name {
		p.confDistro = name
		f.loaded, f.loading, f.err = false, false, nil
	}
	const path = "/etc/wsl.conf"
	f.source = confSource{
		path: `\\wsl.localhost\` + name + `\etc\wsl.conf`,
		read: func(ctx context.Context) (configdoc.Snapshot, error) {
			text, exists, err := a.k.WSL.ReadFile(ctx, name, path)
			if err != nil {
				return configdoc.Snapshot{}, err
			}
			return configdoc.FromText(path, text, exists), nil
		},
		save: func(ctx context.Context, text string) error {
			cur, _, err := a.k.WSL.ReadFile(ctx, name, path)
			if err != nil {
				return err
			}
			if f.snap.Changed(cur) {
				return configdoc.ErrConflict
			}
			bak := path + ".wslpilot-" + time.Now().Format("20060102-150405")
			return a.k.WSL.WriteFile(ctx, name, path, bak, []byte(text))
		},
		effect: L.CfgEffectDistro(name),
		extra:  L.CfgSaveRestart(name),
		after: func() {
			a.distroJob(L.Restart()+" "+name, name, "", func(ctx context.Context, j *jobs.Job) error {
				if err := a.k.WSL.Terminate(ctx, name); err != nil {
					return err
				}
				return a.k.WSL.Start(ctx, name)
			})
		},
	}
	return f
}

// wslconfigConf points the .wslconfig form at the user's file.
func (a *App) wslconfigConf() *confForm {
	f := &a.wsl.wslconfig
	path := filepath.Join(os.Getenv("USERPROFILE"), ".wslconfig")
	f.source = confSource{
		path: path,
		read: func(ctx context.Context) (configdoc.Snapshot, error) { return configdoc.ReadFile(path) },
		save: func(ctx context.Context, text string) error {
			_, err := f.snap.Save(text)
			return err
		},
		effect: L.CfgEffectWSL(),
	}
	return f
}
