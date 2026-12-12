package gui

import (
	"context"
	"path/filepath"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/compose"
	"github.com/YuanZhe-99/WSLPilot/internal/core"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/restart"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// The project page's tabs.
const (
	cmpTabServices = iota
	cmpTabData
	cmpTabFile
	cmpTabLogs
)

// composeView is the Compose page: the projects, or one project.
func (a *App) composeView() {
	p := &a.cmp
	if a.k.Compose == nil {
		a.head(paneHead{title: L.NavCompose()})
		body(false, func() { spinnerLine(L.Loading()) })
		return
	}
	if !p.loaded && !p.loading {
		a.loadProjects()
	}
	ui.DynamicOn(p.sel.Get, func(id string) {
		if id != "" {
			ui.Dynamic(func() {
				a.rev.Get()
				if pr := p.project(id); pr != nil {
					a.projectPage(pr)
				} else if p.loaded {
					ui.Current().Post(func() { p.sel.Set("") })
				}
			})
			return
		}
		a.projectList()
	})
	a.composeDialogs()
}

// projectList is the added projects as cards.
func (a *App) projectList() {
	p := &a.cmp
	a.head(paneHead{title: L.NavCompose(), sub: func() string { return L.CmpHelp() }, actions: func() {
		iconButton(iconRefresh, L.Refresh(), a.loadProjects)
		button(iconPlus, L.CmpAdd(), true, func() { a.openComposeDialog("add") })
	}})
	body(true, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			if p.err != nil {
				callout(toneBad, iconAlert, friendlyError(p.err), nil)
			}
			if !p.loaded {
				spinnerLine(L.Loading())
				return
			}
			if len(p.projects) == 0 {
				emptyState(iconLayers, L.CmpNone(), L.CmpAddHelp(), func() {
					button(iconPlus, L.CmpAdd(), true, func() { a.openComposeDialog("add") })
				})
				return
			}
			ui.Box().Style(fill, s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(sp4)).Children(func() {
				for _, pr := range p.projects {
					a.projectCard(pr)
				}
			})
		})
	})
}

// projectTone is a project's state as a word and tone.
func (p *composePage) projectTone(pr *compose.Project) (string, tone) {
	running, all := p.running(pr)
	switch {
	case all == 0:
		return L.CmpNotUpShort(), toneNeutral
	case running == all:
		return L.CmpUpOf(running, all), toneGood
	case running > 0:
		return L.CmpUpOf(running, all), toneWarn
	}
	return L.StateStopped(), toneNeutral
}

// projectCard is a project in the list.
func (a *App) projectCard(pr *compose.Project) {
	label, k := a.cmp.projectTone(pr)
	ui.ButtonBase().Label(pr.Name).OnClick(func() {
		a.cmp.tab.Set(cmpTabServices)
		a.cmp.sel.Set(pr.ID)
	}).Style(cardLook, s.Gap(sp3), s.Hover(s.BorderColor(colAccent))).Children(func() {
		ui.Row().Style(rowGap, fill, s.Gap(sp3)).Children(func() {
			tile(tilePurple, 40, iconLayers, "")
			ui.Column().Style(grow, s.Gap(2)).Children(func() {
				ui.Text(pr.Name).Style(heading, oneLine)
				small(strings.Join(pr.Files, " · ")).Style(oneLine)
			})
		})
		ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
			pill(label, k)
			pill(L.CmpBackendIs(string(pr.Backend)), toneNeutral)
			if pr.Autostart {
				pill(L.CmpAutostart(), toneAccent)
			}
		})
	})
}

// ensureProject starts what a project page reads: validation, data, the
// Compose file and the volume sizes. Runs on the UI thread, outside views.
func (a *App) ensureProject(pr *compose.Project) {
	p := &a.cmp
	if _, ok := p.reports[pr.ID]; !ok {
		a.validate(pr)
	}
	a.loadProjectData(pr)
	a.loadComposeFile(pr)
	if !a.vol.loaded && !a.vol.loading {
		a.loadVolumes()
	}
	a.ensureCatalog()
}

// markFile puts the validation's problems on the editor's lines.
func (a *App) markFile(pr *compose.Project) {
	p := &a.cmp
	rep := p.reports[pr.ID]
	if p.file == nil || rep == nil || p.diagFor == rep {
		return
	}
	p.diagFor = rep
	p.file.SetDiagnostics(p.file.Buffer.Version(), issueDiagnostics(p.file.Buffer.String(), rep))
}

// projectPage is one project: hero with its commands, the unsupported-key
// alert, the tabs, and Data and Backend beside them.
func (a *App) projectPage(pr *compose.Project) {
	p := &a.cmp
	ui.Current().Post(func() { a.ensureProject(pr); a.markFile(pr) })
	running, all := p.running(pr)
	rep := p.reports[pr.ID]
	blocked := rep != nil && !rep.OK()
	issues := 0
	if rep != nil {
		issues = len(rep.Errors) + len(rep.Warnings)
	}
	a.head(paneHead{crumb: L.CmpCrumb(len(p.projects)), onCrumb: func() { p.sel.Set("") }, title: pr.Name, actions: func() {
		iconButton(iconRefresh, L.Refresh(), func() { a.loadProjects(); a.validate(pr) })
	}})
	body(false, func() {
		label, k := p.projectTone(pr)
		hero(func() { tile(tilePurple, tileLarge, iconLayers, "") }, pr.Name, func() {
			pill(label, k)
			pill(L.CmpBackendIs(string(pr.Backend)), toneNeutral)
		}, strings.Join(pr.Files, " · "), func() {
			button(iconRestart, L.Restart(), false, func() { a.composeJob(pr, "restart", nil) }).Disabled(running == 0)
			button(iconStop, L.Stop(), false, func() { a.composeJob(pr, "stop", nil) }).Disabled(running == 0)
			button(iconArchive, L.CmpBackUpDots(), false, func() { a.openComposeDialog("backup") })
			moreButton(func(m *ui.Menu) {
				m.Item(L.ShowInExplorer()).OnClick(func() {
					if len(pr.Files) > 0 {
						a.host.OpenPath(filepath.Dir(pr.Files[0]))
					}
				})
				m.Item(L.CmpAutostart()).Checked(pr.Autostart).OnClick(func() {
					pr.Autostart = !pr.Autostart
					a.saveProject(pr, a.changed)
				})
				m.Separator()
				m.Item(L.CmpDown()).Danger().Disabled(all == 0).OnClick(func() { a.openComposeDialog("down") })
				m.Item(L.CmpRemove()).Danger().OnClick(func() { a.askRemoveProject(pr) })
			})
			up := L.CmpUpStart()
			if all > 0 {
				up = L.CmpApply()
			}
			button(iconPlay, up, true, func() { a.composeJob(pr, "up", nil) }).Disabled(blocked).Tooltip(L.CmpApplyHelp())
		})
		ui.Row().Style(fill, s.Gap(sp5), s.Align(s.Stretch), growY, s.MinHeight(0)).Children(func() {
			ui.Column().Style(grow, s.MinHeight(0), s.Gap(sp4)).Children(func() {
				fileTab := L.CmpFileTab()
				if issues > 0 {
					fileTab += " · " + itoa(issues)
				}
				ui.Tabs(p.tab, L.CmpServices(), L.CmpData(), fileTab, L.CtrLogs()).Label(pr.Name).OnChange(func() {
					if p.tab.Peek() == cmpTabLogs {
						a.openProjectLogs(pr)
					}
				})
				if rep != nil && len(rep.Errors) > 0 {
					is := rep.Errors[0]
					callout(toneBad, iconAlert, L.CmpNotApplied(is.String()), func() {
						link(L.CmpShowInEditor(), func() { p.tab.Set(cmpTabFile) })
					})
				}
				ui.DynamicOn(p.tab.Get, func(tab int) {
					switch tab {
					case cmpTabData:
						ui.ScrollView().Style(fill, growY).Children(func() { a.dataCard(pr) })
					case cmpTabFile:
						a.composeFile(pr, rep)
					case cmpTabLogs:
						a.projectLogs(pr)
					default:
						ui.ScrollView().Style(fill, growY, s.Gap(sp3)).Children(func() { a.serviceCards(pr) })
					}
				})
			})
			ui.Column().Style(s.Width(asideWidth), s.NoShrink(true), s.Gap(sp4)).Children(func() {
				a.dataAside(pr)
				card(L.CmpBackend(), nil, func() {
					ui.Text(L.CmpBackendName(string(pr.Backend))).Style(textBold)
					small(L.CmpBackendAbout())
				})
			})
		})
	})
}

// serviceCards is a card for each service's container.
func (a *App) serviceCards(pr *compose.Project) {
	p := &a.cmp
	ps := p.ps[pr.ID]
	if len(ps) == 0 {
		emptyState(iconLayers, L.CmpNotUpShort(), L.CmpNotUp(), nil)
		return
	}
	var sds map[string]core.ServiceData
	if d := p.data[pr.ID]; d != nil {
		sds = d.Services
	}
	for _, st := range ps {
		a.serviceCard(st, sds[st.Service])
	}
}

// serviceState is a service container's state as a word and tone.
func serviceState(st compose.ContainerStatus) (string, tone) {
	switch {
	case st.Health == "healthy":
		return L.CtrHealthy(), toneGood
	case st.Health == "unhealthy":
		return L.CtrUnhealthy(), toneBad
	case st.State == "running":
		return L.StateRunning(), toneGood
	case st.State == "exited" && st.Exit != 0:
		return L.CtrExited(st.Exit), toneBad
	case st.State == "exited":
		return L.StateStopped(), toneNeutral
	}
	return st.State, toneNeutral
}

// serviceCard is one service: name, image and state; its ports; usage
// and restart policy; what it mounts.
func (a *App) serviceCard(st compose.ContainerStatus, sd core.ServiceData) {
	stats, hasStats := a.ctr.stats[shortID(st.ID)]
	detail := a.ctr.detail[shortID(st.ID)]
	card("", nil, func() {
		ui.Row().Style(rowGap, fill, s.Gap(sp3)).Children(func() {
			tile(tileContainer, tileSmall+4, iconBox, "")
			ui.Column().Style(grow, s.Gap(1)).Children(func() {
				ui.Text(st.Service).Style(textBold, oneLine)
				small(st.Image).Style(oneLine)
			})
			label, k := serviceState(st)
			stateLine(label, k)
		})
		ui.Row().Style(rowGap, s.Gap(6), s.Wrap(true)).Children(func() {
			if len(sd.Ports) == 0 {
				small(L.CmpNoPorts())
			}
			for _, port := range sd.Ports {
				pill(port, toneAccent)
			}
		})
		ui.Row().Style(rowGap, s.Gap(sp5)).Children(func() {
			cpu, mem := "—", "—"
			if hasStats && st.State == "running" {
				cpu, mem = dashIfEmpty(stats.CPUPerc), dashIfEmpty(strings.SplitN(stats.MemUsage, " /", 2)[0])
			}
			miniStat(L.CtrCPU(), cpu)
			miniStat(L.CtrMemory(), mem)
			miniStat(L.CtrRestartPolicy(), restartText(detail.Labels[restart.Label]))
		})
		if len(sd.Mounts) > 0 {
			ui.Column().Style(fill, s.Gap(4), s.Padding(sp2, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colLine)).Children(func() {
				for _, m := range sd.Mounts {
					var kind string
					icon, k := iconFolder, toneNeutral
					switch m.Kind {
					case core.MountFolder:
						kind = L.DataFolder()
					case core.MountVolume:
						icon, kind, k = iconDatabase, L.DataVolume(), toneAccent
					default:
						continue
					}
					ui.Row().Style(rowGap, fill).Children(func() {
						ui.Icon(icon).Style(sq(14), s.TextColor(colMuted))
						name := m.Display
						if m.Kind == core.MountVolume {
							name = m.Source
						}
						ui.Text(name+" → "+m.Target+roText(m.ReadOnly)).Style(s.FontSize(sizeSmall), oneLine, grow).Tooltip(m.Source)
						pill(kind, k)
					})
				}
			})
		}
	})
}

// miniStat is a muted label before a value, on one line.
func miniStat(label, value string) {
	ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
		small(label)
		ui.Text(value).Style(s.FontSize(sizeSmall), s.FontWeight(s.Semibold))
	})
}

// dataAside sums up where the project keeps data and when it was last
// backed up.
func (a *App) dataAside(pr *compose.Project) {
	p := &a.cmp
	d := p.data[pr.ID]
	card(L.CmpData(), nil, func() {
		if d == nil {
			spinnerLine(L.Loading())
			return
		}
		var vbytes, fbytes int64
		for _, v := range d.Volumes {
			if n, ok := a.volumeSize(v.Name); ok {
				vbytes += n
			}
		}
		for _, f := range d.Folders {
			if n := p.fsize[f.Source]; n > 0 {
				fbytes += n
			}
		}
		kvText(L.CmpVolumesN(len(d.Volumes)), jobs.FormatBytes(vbytes))
		kvText(L.CmpFoldersN(len(d.Folders)), jobs.FormatBytes(fbytes))
		kvText(L.WSLLastBackup(), a.lastBackupText(backup.SourceCompose, pr.Name))
		link(L.CmpSeeBackups(pr.Name), func() { a.showBackupsOf(backup.SourceCompose, pr.Name) }).Style(s.AlignSelf(s.Start))
	})
}

// dataCard lists where the project keeps its data. Named volumes can be
// moved between a volume and a folder ("Storage…").
func (a *App) dataCard(pr *compose.Project) {
	p := &a.cmp
	d := p.data[pr.ID]
	card(L.CmpData(), func() {
		button(iconArchive, L.CmpBackUpDots(), false, func() { a.openComposeDialog("backup") })
	}, func() {
		small(L.CmpDataHelp())
		if d == nil {
			spinnerLine(L.Loading())
			return
		}
		services := func(v []string) string {
			if len(v) == 0 {
				return L.DataUnused()
			}
			return L.DataUsedBy(strings.Join(v, ", "))
		}
		byPath := map[string]string{} // folder of a named volume → its key
		for key, ch := range pr.Volumes {
			if ch.Mode == compose.VolumeBind {
				byPath[strings.ToLower(filepath.Clean(ch.Path))] = key
			}
		}
		ui.Column().Style(fill).Dividers(s.Rule{Width: 1, Color: colLine}).Children(func() {
			for _, v := range d.Volumes {
				size, ok := a.volumeSize(v.Name)
				dataRow(iconDatabase, v.Name, L.DataVolume(), toneAccent, sizeText(size, ok)+" · "+services(v.Services), func() {
					ui.Button(L.DataStore()).OnClick(func() { a.openStore(pr, v.Key) })
					iconButton(iconExternal, L.DataOpenVolume(), func() { a.openVolume(v.Name) })
				})
			}
			for _, f := range d.Folders {
				name := f.Source
				if f.Relative != "" {
					name = "./" + f.Relative
				}
				size, ok := p.fsize[f.Source]
				dataRow(iconFolder, name, L.DataFolder(), toneNeutral, sizeText(size, ok)+" · "+services(f.Services), func() {
					if key, ok := byPath[strings.ToLower(filepath.Clean(f.Source))]; ok {
						ui.Button(L.DataStore()).OnClick(func() { a.openStore(pr, key) })
					}
					src := f.Source
					if f.File {
						src = filepath.Dir(src)
					}
					iconButton(iconExternal, L.ShowInExplorer(), func() { a.host.OpenPath(src) })
				})
			}
			for _, name := range d.External {
				dataRow(iconDatabase, name, L.DataVolume(), toneAccent, L.DataExternal(), func() {
					iconButton(iconExternal, L.DataOpenVolume(), func() { a.openVolume(name) })
				})
			}
		})
		if len(d.Volumes)+len(d.Folders)+len(d.External) == 0 {
			small(L.DataNone())
		}
	})
}

// dataRow is one data location: icon, name and kind, a line of size and
// services, and its actions.
func dataRow(icon *ui.SVG, name, kind string, k tone, line string, actions func()) {
	ui.Row().Style(rowGap, fill, s.Gap(sp3), s.Padding(sp2, 0)).Children(func() {
		ui.Icon(icon).Style(sq(18), s.TextColor(colMuted))
		ui.Column().Style(grow, s.Gap(2)).Children(func() {
			ui.Row().Style(rowGap).Children(func() {
				ui.Text(name).Style(textBold, oneLine).Tooltip(name)
				pill(kind, k)
			})
			small(line).Style(oneLine)
		})
		if actions != nil {
			actions()
		}
	})
}

// composeFile is compose.yaml in the editor, with Save, and the
// validation's problems under it.
func (a *App) composeFile(pr *compose.Project, rep *compose.Report) {
	p := &a.cmp
	if len(pr.Files) == 0 {
		return
	}
	path := pr.Files[0]
	ui.Column().Style(fill, growY, s.MinHeight(0), s.Radius(radiusCard), s.BorderWidth(1), s.BorderColor(colBorder), s.Background(colPane), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(rowGap, fill, s.Padding(sp2, sp3, sp2, sp4), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colBorder)).Children(func() {
			ui.Text(filepath.Base(path)).Style(textBold, grow, oneLine).Tooltip(path)
			ui.Button(L.ShowInExplorer()).OnClick(func() { a.host.OpenPath(filepath.Dir(path)) })
			ui.Button(L.CmpValidate()).OnClick(func() { a.validate(pr) })
			if p.file != nil {
				st := p.file
				ui.PrimaryButton(L.CfgSave()).Disabled(func() bool { st.Buffer.Version(); return !st.Buffer.Modified() }).
					OnClick(func() { a.saveComposeFile(pr) })
			}
		})
		if p.fileErr != "" {
			ui.Box().Style(s.Padding(10, sp4)).Children(func() { errorText(p.fileErr) })
		}
		if p.file == nil {
			ui.Box().Style(s.Padding(sp4)).Children(func() { spinnerLine(L.Loading()) })
			return
		}
		editor.View(p.file).Style(fill, growY, s.MinHeight(200))
		ui.Column().Style(fill, s.NoShrink(true), s.MaxHeight(180), s.Padding(sp3, sp4), s.Gap(6), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colBorder)).Children(func() {
			if rep == nil {
				spinnerLine(L.CmpValidating())
				return
			}
			for _, is := range rep.Errors {
				issueLine(L.CmpError(), toneBad, is.String())
			}
			for _, is := range rep.Warnings {
				issueLine(L.CmpWarning(), toneWarn, is.String())
			}
			if rep.OK() && len(rep.Warnings) == 0 {
				ui.Row().Style(rowGap, fill).Children(func() {
					ui.Icon(iconCheck).Style(sq(16), s.TextColor(colGood))
					ui.Text(L.CmpValid()).Style(s.FontSize(sizeSmall), s.TextColor(colGood), grow)
				})
			}
			native := L.CmpNativeNo()
			if a.report != nil && a.report.NativeCompose {
				native = L.CmpNativeYes()
			}
			ui.Row().Style(rowGap, fill).Children(func() {
				ui.Icon(iconInfo).Style(sq(16), s.TextColor(colMuted))
				small(native).Style(grow)
			})
		})
	})
}

// issueLine is one problem: its kind, then the message.
func issueLine(kind string, k tone, msg string) {
	ui.Row().Style(fill, s.Gap(sp3)).Children(func() {
		ui.Text(kind).Style(s.FontSize(sizeSmall), s.FontWeight(s.Semibold), s.TextColor(toneInk(k)), s.MinWidth(56), s.NoShrink(true))
		ui.Text(msg).Style(s.FontSize(sizeSmall), grow).Selectable()
	})
}

// projectLogs is the project's merged log on the console ground.
func (a *App) projectLogs(pr *compose.Project) {
	p := &a.cmp
	ui.ScrollView().Style(fill, growY, s.MinHeight(0), s.Radius(radiusCard), s.Background(colConsole), s.Padding(sp2, sp3)).FollowEnd().Children(func() {
		ui.Text(func() string {
			p.logRev.Get()
			a.ctr.logRev.Get() // logBuffer tells the containers' signal
			text := ""
			if p.logs != nil && p.logsFor == pr.ID {
				text = lastLines(p.logs.String(), 400)
			}
			if text == "" {
				return L.CtrNoLogs()
			}
			return text
		}).Style(mono, s.FontSize(12), s.TextColor(colConsoleInk)).Selectable()
	})
}

// composeDialogs is the page's dialog: add, backup, store or down.
func (a *App) composeDialogs() {
	p := &a.cmp
	in := &p.in
	closeIt := func() { p.open.Set(false) }
	ui.Dialog(p.open, func(panel ui.Element) {
		pr := p.project(p.sel.Peek())
		switch p.dlg {
		case "add":
			dialogFrame(panel, L.CmpAdd(), L.CmpAddHelp(), func() {
				a.pathField(L.CmpFile(), in.file, false, "yaml", "yml")
				ui.Watch(in.file.Get, func(file, _ string) {
					if in.name.Peek() == "" && file != "" {
						in.name.Set(defaultProjectName(file))
					}
				})
				field(L.ColName(), func() {
					ui.TextInput(in.name).Label(L.ColName()).Style(fill)
					small(L.CmpNameHelp())
				})
			}, closeIt, L.CmpAdd(), func() bool { return in.file.Get() != "" && composeNameRe.MatchString(in.name.Get()) }, func() {
				closeIt()
				name, file := in.name.Peek(), in.file.Peek()
				a.async(func(ctx context.Context) func() {
					pr, err := compose.NewProject(name, file)
					if err == nil {
						err = a.k.Projects.Save(pr)
					}
					return func() {
						if err != nil {
							a.notify(friendlyError(err), true)
						}
						p.loaded = false
						a.loadProjects()
					}
				})
			})
		case "backup":
			if pr != nil {
				a.backupDialog(panel, pr)
			}
		case "store":
			if pr != nil {
				a.storeDialog(panel, pr)
			}
		case "down":
			if pr == nil {
				return
			}
			dialogFrame(panel, L.CmpDownTitle(pr.Name), L.CmpDownMessage(), func() {
				ui.Checkbox(in.removeVolumes, L.CmpRemoveVolumes())
				ui.Show(in.removeVolumes, func() {
					ui.Text(L.CmpRemoveVolumesWarning()).Style(s.TextColor(colDanger))
				})
			}, closeIt, L.CmpDown(), nil, func() {
				closeIt()
				o := compose.DownOptions{RemoveVolumes: in.removeVolumes.Peek()}
				a.composeJob(pr, "down", &o)
			})
		}
	})
}

// storeDialog chooses where a named volume keeps its data.
func (a *App) storeDialog(panel ui.Element, pr *compose.Project) {
	in := &a.cmp.in
	cur := pr.Volumes[in.key]
	changed := func() bool {
		mode, path := in.mode.Get(), strings.TrimSpace(in.path.Get())
		return (cur.Mode == "" && mode != "native") || (cur.Mode != "" && string(cur.Mode) != mode) || cur.Path != path
	}
	dialogFrame(panel, L.DataStoreTitle(in.key), "", func() {
		ui.RadioGroup(func() {
			ui.Radio(in.mode, "native", L.DataStoreVolume())
			ui.Radio(in.mode, "bind", L.DataStoreFolder())
		})
		ui.Show(func() bool { return in.mode.Get() == "bind" }, func() { a.pathField(L.DataFolder(), in.path, true) })
		ui.Show(changed, func() { ui.Text(L.CmpVolumesWarning()).Style(s.TextColor(colWarnInk)) })
	}, func() { a.cmp.open.Set(false) }, L.Save(), func() bool {
		return changed() && (in.mode.Get() == "native" || strings.TrimSpace(in.path.Get()) != "")
	}, func() {
		a.cmp.open.Set(false)
		if pr.Volumes == nil {
			pr.Volumes = map[string]compose.VolumeChoice{}
		}
		if in.mode.Peek() == "native" {
			delete(pr.Volumes, in.key)
		} else {
			pr.Volumes[in.key] = compose.VolumeChoice{Mode: compose.VolumeBind, Path: strings.TrimSpace(in.path.Peek())}
		}
		a.saveProject(pr, func() {
			delete(a.cmp.reports, pr.ID)
			delete(a.cmp.data, pr.ID)
			a.notify(L.CfgSaved(), false)
		})
	})
}

// backupDialog says what a project backup holds, where it goes and
// whether the project stops, then runs it.
func (a *App) backupDialog(panel ui.Element, pr *compose.Project) {
	p := &a.cmp
	in := &p.in
	d := p.data[pr.ID]
	running, _ := p.running(pr)
	dialogFrame(panel, L.CmpBackUpTitle(pr.Name), L.CmpBackUpIncludes(), func() {
		if d == nil {
			spinnerLine(L.Loading())
			return
		}
		ui.Column().Style(fill, insetLook, s.Gap(2)).Children(func() {
			var files []string
			for name := range d.Files {
				files = append(files, name)
			}
			sort.Strings(files)
			line := func(icon *ui.SVG, name, size string) {
				ui.Row().Style(rowGap, fill, s.Gap(10), s.Padding(6, 0)).Children(func() {
					ui.Icon(icon).Style(sq(16), s.TextColor(colMuted))
					ui.Text(name).Style(grow, oneLine).Tooltip(name)
					small(size)
				})
			}
			line(iconFile, L.CmpBackUpFiles(strings.Join(files, ", ")), "")
			for _, f := range d.Folders {
				name := f.Source
				if f.Relative != "" {
					name = "./" + f.Relative
				}
				size, ok := p.fsize[f.Source]
				line(iconFolder, L.DataFolder()+" "+name, sizeText(size, ok))
			}
			for _, v := range d.Volumes {
				size, ok := a.volumeSize(v.Name)
				line(iconDatabase, L.DataVolume()+" "+v.Name, sizeText(size, ok))
			}
		})
		if len(d.External) > 0 {
			callout(toneWarn, iconInfo, L.CmpBackUpExternal(strings.Join(d.External, ", ")), func() {
				ui.Button(L.VolBackUp()).OnClick(func() {
					for _, name := range d.External {
						a.backupVolumeNow(name)
					}
				})
			})
		}
		small(L.CmpBackUpTo(filepath.Join(a.backupDir(), "Repository")))
		if running > 0 {
			ui.Checkbox(in.live, L.CmpBackUpLive())
			small(L.CmpBackUpLiveHelp())
		}
	}, func() { p.open.Set(false) }, L.CmpBackUpStart(), func() bool { a.rev.Get(); return p.data[pr.ID] != nil }, func() {
		p.open.Set(false)
		a.backupProjectNow(pr.Name, in.live.Peek())
	})
}
