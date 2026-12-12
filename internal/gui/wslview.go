package gui

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/wsl"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// The master–detail looks: the list beside the detail pane.
var (
	masterLook = s.Of(s.Width(masterWidth), s.NoShrink(true), s.Gap(sp2), s.Height(s.Fill))
	detailLook = s.Of(grow, s.Height(s.Fill), s.Gap(sp4), s.Padding(0, 0, sp5, 0))
	listRow    = s.Of(row, s.Gap(sp3), s.Padding(sp2, 10), s.Radius(radiusCard), s.Width(s.Fill), s.BorderWidth(1),
		s.BorderColor(s.Transparent), s.Hover(s.Background(colHover)))
	listRowOn = s.Of(s.Background(colAccentTint), s.BorderColor(s.LightDark(s.Hex("#DCE5FA"), s.Hex("#33405F"))),
		s.Hover(s.Background(colAccentTint)))
)

// selectedLook is listRowOn while on holds.
func selectedLook(on func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		if on() {
			return listRowOn
		}
		return s.Of()
	})
}

// wslView is the WSL page: the distributions with the chosen one beside
// them, or a distribution's settings page.
func (a *App) wslView() {
	p := &a.wsl
	if !p.loaded && !p.loading {
		a.loadDistros()
	}
	ui.DynamicOn(p.settingsFor.Get, func(name string) {
		if name != "" {
			a.distroSettingsPage(name)
			return
		}
		a.wslList()
	})
	a.wslDialog()
}

// wslList is the page's list and detail.
func (a *App) wslList() {
	p := &a.wsl
	a.head(paneHead{title: L.WSLTitle(), sub: func() string {
		a.rev.Get()
		if a.report != nil && a.report.HasWSL() {
			return L.WSLSubtitleCount(a.report.WSL.WSL, len(p.distros))
		}
		return L.WSLSubtitle()
	}, actions: func() {
		moreButton(func(m *ui.Menu) {
			m.Item(L.WSLImport()).OnClick(func() { a.openWSLDialog("import", "") })
			m.Item(L.WSLUpdate()).OnClick(func() {
				a.startJob(L.WSLUpdate(), func(ctx context.Context, j *jobs.Job) error { return a.k.WSL.Update(ctx, false, j) }, a.Refresh)
			})
			m.Item(L.WSLShutdown()).OnClick(a.askShutdown)
			m.Separator()
			m.Item(L.Refresh()).OnClick(a.loadDistros)
		})
		button(iconSliders, L.WSLSettingsAll(), false, func() {
			name := "*"
			if p.sel.Peek() != "" {
				name = p.sel.Peek()
			}
			a.distroSettings(name, 1)
		})
		button(iconPlus, L.WSLInstall(), true, a.openInstall)
	}})
	body(false, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			if p.err != nil {
				callout(toneBad, iconAlert, friendlyError(p.err), nil)
			}
		})
		ui.Show(func() bool { a.rev.Get(); return p.loaded && len(p.distros) == 0 }, func() {
			emptyState(iconWSL, L.WSLNone(), L.WSLNoneHint(), func() {
				button(iconPlus, L.WSLInstall(), true, a.openInstall)
			})
		}, func() {
			ui.Row().Style(fill, growY, s.Gap(sp5), s.Align(s.Stretch)).Children(func() {
				ui.Column().Style(masterLook).Children(func() {
					ui.TextInput(p.filter).Search().Placeholder(L.WSLFilter()).Label(L.WSLFilter()).Style(fill)
					ui.ScrollView().Style(growY, s.Gap(2)).Children(func() {
						ui.Dynamic(func() {
							a.rev.Get()
							q := strings.ToLower(strings.TrimSpace(p.filter.Get()))
							for _, d := range p.distros {
								if q == "" || strings.Contains(strings.ToLower(d.Name), q) {
									a.distroRow(d)
								}
							}
						})
					})
				})
				ui.ScrollView().Style(detailLook).Children(func() {
					ui.Dynamic(func() {
						a.rev.Get()
						if d, ok := p.find(p.sel.Get()); ok {
							a.distroDetail(d)
						} else if !p.loaded {
							spinnerLine(L.Loading())
						}
					})
				})
			})
		})
	})
}

// distroRow is a distribution in the list: its tile, name and Default,
// and its state and size.
func (a *App) distroRow(d wsl.Distro) {
	p := &a.wsl
	on := func() bool { return p.sel.Get() == d.Name }
	ui.ButtonBase().Label(d.Name).OnClick(func() { p.sel.Set(d.Name); p.tab.Set(0) }).Style(listRow, selectedLook(on)).Children(func() {
		tile(distroTile(d.Flavor, d.Name), tileSmall+4, nil, d.Name)
		ui.Column().Style(grow, s.Gap(2)).Children(func() {
			ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
				ui.Text(d.Name).Style(textBold, oneLine)
				if d.Default {
					pill(L.WSLDefault(), toneAccent)
				}
			})
			ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
				state, k := L.StateStopped(), toneNeutral
				if d.Running {
					state, k = L.StateRunning(), toneGood
				}
				dot(k)
				line := state
				if d.DiskBytes > 0 {
					line += " · " + jobs.FormatBytes(d.DiskBytes)
				}
				ui.Text(line).Style(textSmall, oneLine)
			})
		})
	})
}

// distroDetail is the chosen distribution: hero with its commands, the
// stat strip, and the Overview and Backups tabs (Settings opens its page).
func (a *App) distroDetail(d wsl.Distro) {
	p := &a.wsl
	u, measured := p.df[d.Name]
	osLine := strings.TrimSpace(d.Flavor + " " + d.OSVersion)
	if osLine == "" {
		osLine = L.WSLUnknownOS()
	}
	hero(func() { tile(distroTile(d.Flavor, d.Name), tileLarge, nil, d.Name) }, d.Name, func() {
		if d.Running {
			pill(L.StateRunning(), toneGood)
		} else {
			pill(L.StateStopped(), toneNeutral)
		}
		if d.Default {
			pill(L.WSLDefault(), toneAccent)
		}
	}, osLine+" · WSL "+itoa(d.Version), func() {
		if d.Running {
			button(iconStop, L.Stop(), false, func() {
				a.distroJob(L.JobStop(d.Name), d.Name, "wsl.terminate", func(ctx context.Context, j *jobs.Job) error { return a.k.WSL.Terminate(ctx, d.Name) })
			})
		} else {
			button(iconPlay, L.Start(), false, func() {
				a.distroJob(L.JobStart(d.Name), d.Name, "", func(ctx context.Context, j *jobs.Job) error { return a.k.WSL.Start(ctx, d.Name) })
			})
		}
		ui.Button("").Label(L.WSLBackUp()).Menu(func(m *ui.Menu) {
			m.Item(L.WSLBackupNow()).OnClick(func() { a.backupDistroNow(d.Name) })
			m.Item(L.WSLExportBackup()).OnClick(func() { a.openWSLDialog("export", d.Name) })
		}).Children(func() {
			ui.Icon(iconArchive).Style(sq(14))
			ui.Text(L.WSLBackUp())
			ui.Icon(iconChevronDown).Style(sq(12))
		})
		moreButton(func(m *ui.Menu) { a.distroMenu(m, d) })
		button(iconTerminal, L.WSLOpenTerminal(), true, func() { a.openTerminal(d.Name, distroShell(d.Name)) })
	})
	used := "—"
	if measured {
		used = jobs.FormatBytes(u.UsedBytes)
	} else if d.Running && p.measuring[d.Name] {
		used = L.WSLMeasuring()
	}
	onDisk := "—"
	if d.DiskBytes > 0 {
		onDisk = jobs.FormatBytes(d.DiskBytes)
	}
	statStrip(
		stat{L.ColVersion(), "WSL " + itoa(d.Version)},
		stat{L.WSLOnDisk(), onDisk},
		stat{L.WSLUsedInside(), used},
		stat{L.WSLLastBackup(), a.lastBackupText(backup.SourceDistro, d.Name)},
	)
	ui.Tabs(p.tab, L.WSLTabOverview(), L.WSLTabBackups(), L.WSLTabSettings()).Label(d.Name).OnChange(func() {
		if p.tab.Peek() == 2 {
			p.tab.Set(0)
			a.distroSettings(d.Name, 0)
		}
	})
	ui.DynamicOn(p.tab.Get, func(tab int) {
		if tab == 1 {
			a.sourceBackups(backup.SourceDistro, d.Name, func() { a.backupDistroNow(d.Name) })
			return
		}
		a.distroOverview(d)
	})
}

// distroMenu is the detail's "⋯": what is done less often.
func (a *App) distroMenu(m *ui.Menu, d wsl.Distro) {
	if !d.Default {
		m.Item(L.WSLSetDefault()).OnClick(func() {
			a.distroJob(L.WSLSetDefault(), d.Name, "", func(ctx context.Context, j *jobs.Job) error { return a.k.WSL.SetDefault(ctx, d.Name) })
		})
	}
	m.Item(L.WSLDefaultUser()).OnClick(func() { a.openWSLDialog("user", d.Name) })
	if cmd := updateCommand(d.Flavor); cmd != "" {
		m.Item(L.WSLUpdatePackages()).OnClick(func() {
			a.openTerminal(d.Name, []string{"wsl.exe", "--distribution", d.Name, "--user", "root", "--exec", "sh", "-c", cmd + "; echo; echo Done.; sleep 600"})
		})
	}
	m.Separator()
	if d.Version == 2 {
		m.Item(L.WSLResize()).OnClick(func() { a.openWSLDialog("resize", d.Name) })
	}
	other := 1
	if d.Version == 1 {
		other = 2
	}
	m.Item(L.WSLConvert(other)).OnClick(func() { a.askConvert(d) })
	m.Item(L.WSLMove()).OnClick(func() { a.openWSLDialog("move", d.Name) })
	if d.BasePath != "" {
		m.Item(L.ShowInExplorer()).OnClick(func() { a.host.OpenPath(d.BasePath) })
	}
}

// distroOverview is the Overview tab: the disk, how the distribution meets
// Windows, and the danger zone.
func (a *App) distroOverview(d wsl.Distro) {
	p := &a.wsl
	if d.Version == 2 {
		card(L.WSLDisk(), nil, func() {
			u, measured := p.df[d.Name]
			if measured && d.DiskBytes > 0 {
				total := float64(d.DiskBytes)
				reclaim := max(d.DiskBytes-u.UsedBytes, 0)
				bar(barH, seg{float64(u.UsedBytes) / total, colAccent}, seg{float64(reclaim) / total, colReclaim})
				ui.Row().Style(rowGap, s.Gap(sp4)).Children(func() {
					legend(colAccent, L.DashUsedN(jobs.FormatBytes(u.UsedBytes)))
					legend(colReclaim, L.DashReclaimableN(jobs.FormatBytes(reclaim)))
				})
			} else {
				small(L.WSLDiskUnmeasured())
			}
			rowGroup("", func() {
				settingRow(iconHardDrive, L.WSLReclaimTitle(), L.WSLReclaimHelp(), nil, func() {
					ui.Button(L.WSLCompactOpen()).OnClick(func() {
						a.openWSLDialog("compact", d.Name)
						if d.Running {
							if _, ok := p.df[d.Name]; !ok {
								a.measure(d.Name)
							}
						}
					})
				})
				settingRow(iconLayers, L.WSLSparse(), L.WSLSparseHelp(), nil, func() {
					ui.Button(L.WSLSparseSet()).Menu(func(m *ui.Menu) {
						m.Item(L.WSLSparseOn()).OnClick(func() { a.setSparse(d.Name, true) })
						m.Item(L.WSLSparseOff()).OnClick(func() { a.setSparse(d.Name, false) })
					})
				})
				settingRow(iconFolder, L.WSLLocation(), d.BasePath, nil, func() {
					ui.Button(L.WSLMove()).OnClick(func() { a.openWSLDialog("move", d.Name) })
				})
			})
		})
	}
	card(L.WSLWithWindows(), nil, func() {
		kv(L.WSLDefaultDistro(), func() {
			if d.Default {
				pill(L.WSLIsDefault(), toneAccent)
			} else {
				link(L.WSLSetDefault(), func() {
					a.distroJob(L.WSLSetDefault(), d.Name, "", func(ctx context.Context, j *jobs.Job) error { return a.k.WSL.SetDefault(ctx, d.Name) })
				})
			}
		})
		kv(L.WSLTerminalProfile(), func() { link(L.WSLAddProfile(), func() { a.addDistroProfile(d.Name) }) })
		files := `\\wsl.localhost\` + d.Name
		kv(L.WSLFiles(), func() {
			ui.Row().Style(rowGap).Children(func() {
				ui.Text(files).Style(mono).Selectable()
				link(L.Open(), func() { a.host.OpenPath(files) })
			})
		})
		kv(L.WSLBackupPlan(), func() {
			a.ensurePlans()
			names := a.plansFor(backup.SourceDistro, d.Name)
			if len(names) == 0 {
				ui.Row().Style(rowGap).Children(func() {
					small(L.WSLNoPlan())
					link(L.BkNewPlan(), func() { a.show(PageBackups); a.bk.view.Set(1) })
				})
				return
			}
			ui.Text(strings.Join(names, ", ")).Style(s.FontSize(sizeSmall))
		})
	})
	ui.Row().Style(fill, s.Gap(sp3), s.Padding(sp4), s.Radius(radiusCard), s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#F1C4BF"), s.Hex("#5A2E2A"))), s.Align(s.Center)).Children(func() {
		ui.Column().Style(grow, s.Gap(2)).Children(func() {
			ui.Text(L.WSLDangerZone()).Style(textBold, s.TextColor(colDanger))
			small(L.WSLUnregisterAbout())
		})
		ui.Button(L.WSLUnregisterN(d.Name)).Style(dangerBtn).OnClick(func() { a.askUnregister(d.Name) })
	})
}

// distroSettingsPage is a distribution's settings (wsl.conf) or all of
// WSL (.wslconfig), under a breadcrumb back to the list.
func (a *App) distroSettingsPage(name string) {
	p := &a.wsl
	back := func() { p.settingsFor.Set("") }
	crumb := L.WSLTitle()
	if name != "*" {
		crumb = L.WSLTitle() + " › " + name
	}
	a.head(paneHead{crumb: crumb, onCrumb: back, title: L.NavSettings(), actions: func() {
		if name != "*" {
			segChoice(p.scope, L.WSLSettingsAll(), L.WSLThisDistro(), L.WSLSettingsAll())
		}
	}})
	ui.DynamicOn(func() int {
		if name == "*" {
			return 1
		}
		return p.scope.Get()
	}, func(scope int) {
		if scope == 1 {
			a.confPage(a.wslconfigConf())
			return
		}
		a.confPage(a.distroConf(name))
	})
}

// lastBackupText is when a source was last backed up, in words.
func (a *App) lastBackupText(kind, name string) string {
	a.ensureCatalog()
	t := a.lastBackup(kind, name)
	if t.IsZero() {
		if !a.bk.loaded {
			return "…"
		}
		return L.BkNever()
	}
	return ago(t)
}

// ago says how long ago a time was: "Today 14:02", "Yesterday", "3 days
// ago", or the date.
func ago(t time.Time) string {
	now := time.Now()
	y1, m1, d1 := now.Date()
	y2, m2, d2 := t.Local().Date()
	days := int(time.Date(y1, m1, d1, 0, 0, 0, 0, time.Local).Sub(time.Date(y2, m2, d2, 0, 0, 0, 0, time.Local)).Hours() / 24)
	switch {
	case days <= 0:
		return L.AgoToday(t.Local().Format("15:04"))
	case days == 1:
		return L.AgoYesterday(t.Local().Format("15:04"))
	case days < 7:
		return L.AgoDays(days)
	}
	return t.Local().Format("2006-01-02")
}
