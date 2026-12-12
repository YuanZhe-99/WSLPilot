package gui

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/upstream"
	"github.com/YuanZhe-99/WSLPilot/internal/wsl"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// dashboard is the overview: four figures, disk usage on one scale,
// activity, what runs now and quick starts.
func (a *App) dashboard() {
	a.head(paneHead{title: L.NavDashboard(), sub: func() string {
		a.rev.Get()
		r := a.report
		if r == nil || a.probing {
			return L.DashChecking()
		}
		parts := []string{L.DashCheckedAt(r.At.Local().Format("15:04"))}
		if r.HasWSL() {
			parts = append(parts, "WSL "+r.WSL.WSL)
			if r.WSL.Kernel != "" {
				parts = append(parts, L.DashKernel(r.WSL.Kernel))
			}
		}
		return strings.Join(parts, " · ")
	}, actions: func() {
		button(iconRefresh, L.DashRefresh(), false, func() {
			a.Refresh()
			a.wsl.loaded, a.ctr.loaded, a.vol.loaded, a.cmp.loaded, a.bk.loaded = false, false, false, false, false
			a.bk.plansLoaded = false
		}).Disabled(func() bool { a.rev.Get(); return a.probing })
		ui.PrimaryButton(L.DashNew()).Menu(func(m *ui.Menu) {
			m.Item(L.DashInstallDistro()).OnClick(func() { a.show(PageWSL); a.openInstall() })
			if a.report != nil && a.report.HasWSLc() {
				m.Item(L.DashRunContainer()).OnClick(func() { a.show(PageWSLc); a.openRun("") })
				m.Item(L.VolNew()).OnClick(func() { a.show(PageVolumes); a.openVolDialog("create", "") })
			}
			if a.k.Compose != nil {
				m.Item(L.CmpAdd()).OnClick(func() { a.show(PageCompose); a.openComposeDialog("add") })
			}
			m.Item(L.BkNewPlan()).OnClick(func() { a.show(PageBackups); a.bk.view.Set(1); a.editPlan(nil) })
		})
	}})
	body(true, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			r := a.report
			if r == nil {
				spinnerLine(L.DashChecking())
				return
			}
			a.dashLoad()
			if r.HasWSL() && upstream.NewerThanTested(r.WSL.WSL) {
				callout(toneWarn, iconAlert, L.DashUntested(r.WSL.WSL), nil)
			}
			if !r.HasWSL() {
				callout(toneBad, iconAlert, L.DashNoWSL(), nil)
			}
			ui.Box().Style(fill, s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(sp4)).Children(func() {
				a.kpiDistros()
				a.kpiContainers()
				a.kpiCompose()
				a.kpiBackups()
			})
			ui.Row().Style(fill, s.Gap(sp4), s.Align(s.Start)).Children(func() {
				a.diskCard().Style(s.Grow(3), s.Basis(0))
				a.activityCard().Style(s.Grow(2), s.Basis(0))
			})
			ui.Row().Style(fill, s.Gap(sp4), s.Align(s.Start)).Children(func() {
				a.runningCard().Style(s.Grow(3), s.Basis(0))
				a.quickCard().Style(s.Grow(2), s.Basis(0))
			})
		})
	})
}

// dashLoad starts the loads the dashboard reads (each loads once).
func (a *App) dashLoad() {
	if !a.wsl.loaded && !a.wsl.loading {
		a.loadDistros()
	}
	if a.report.HasWSLc() {
		if !a.ctr.loaded && !a.ctr.loading {
			a.loadContainers()
		}
		if !a.vol.loaded && !a.vol.loading {
			a.loadVolumes()
		}
	}
	if a.k.Compose != nil && !a.cmp.loaded && !a.cmp.loading {
		a.loadProjects()
	}
	a.ensurePlans()
	a.ensureCatalog()
	for _, d := range a.wsl.distros {
		if d.Running && d.Version == 2 && !a.wsl.measuring[d.Name] {
			a.measure(d.Name)
		}
	}
}

// kpi is a figure at the top: a label, a big value, a line, and the page
// a click opens.
func (a *App) kpi(label, value, line, page string) {
	ui.ButtonBase().Label(label).OnClick(func() { a.show(page) }).Style(cardLook, s.Direction(s.Vertical), s.Align(s.Start), s.Gap(4), s.Hover(s.BorderColor(colAccent))).Children(func() {
		ui.Text(strings.ToUpper(label)).Style(eyebrow)
		ui.Text(value).Style(s.FontSize(sizeStat), s.FontWeight(650), oneLine)
		small(line).Style(oneLine)
	})
}

// kpiDistros counts the distributions.
func (a *App) kpiDistros() {
	running := 0
	for _, d := range a.wsl.distros {
		if d.Running {
			running++
		}
	}
	line := L.DashRunningN(running)
	if d, ok := a.defaultDistro(); ok {
		line += " · " + L.DashDefaultIs(d.Name)
	}
	a.kpi(L.DashKpiDistros(), itoa(len(a.wsl.distros)), line, PageWSL)
}

// kpiContainers counts the containers.
func (a *App) kpiContainers() {
	if a.report != nil && !a.report.HasWSLc() {
		a.kpi(L.NavWSLc(), "—", L.DashNotFound(), PageWSLc)
		return
	}
	run, all := a.ctr.counts()
	a.kpi(L.NavWSLc(), itoa(all), L.DashRunningN(run)+" · "+L.CtrImagesN(len(a.ctr.images)), PageWSLc)
}

// kpiCompose counts the Compose projects.
func (a *App) kpiCompose() {
	p := &a.cmp
	up := 0
	for _, pr := range p.projects {
		if run, _ := p.running(pr); run > 0 {
			up++
		}
	}
	line := L.DashProjectsUp(up, len(p.projects))
	a.kpi(L.DashKpiProjects(), itoa(len(p.projects)), line, PageCompose)
}

// kpiBackups shows the next scheduled backup and how the last went.
func (a *App) kpiBackups() {
	next, _ := a.nextBackup()
	value := "—"
	if !next.IsZero() {
		value = next.Local().Format("15:04")
	}
	line := L.DashNoPlans()
	if last, ok := a.lastRun(); ok {
		if last.Result == "ok" {
			line = L.DashLastRunOK()
		} else {
			line = L.DashLastRunFailed()
		}
		if !next.IsZero() {
			line += " · " + L.DashNext(whenText(next))
		}
	}
	a.kpi(L.NavBackups(), value, line, PageBackups)
}

// lastRun is the latest run of any plan.
func (a *App) lastRun() (r struct{ Result string }, ok bool) {
	var at time.Time
	for _, pl := range a.bk.plans {
		st := a.bk.states[pl.ID]
		if !st.LastRun.IsZero() && st.LastRun.After(at) {
			at, r.Result, ok = st.LastRun, st.LastResult, true
		}
	}
	return r, ok
}

// nextBackup is the soonest scheduled run of an enabled plan.
func (a *App) nextBackup() (time.Time, string) {
	var at time.Time
	var name string
	for _, p := range a.bk.plans {
		st := a.bk.states[p.ID]
		if !p.Enabled || st.NextRun.IsZero() {
			continue
		}
		if at.IsZero() || st.NextRun.Before(at) {
			at, name = st.NextRun, p.Name
		}
	}
	return at, name
}

// diskUse is one disk on the dashboard: its size, and what is used inside
// when measured.
type diskUse struct {
	name       string
	kind       tileKind
	glyph      bool // a container glyph instead of initials
	size, used int64
	measured   bool
	distro     string
}

// disks lists the WSL 2 disks and WSL Containers' storage.
func (a *App) disks() []diskUse {
	var ds []diskUse
	for _, d := range a.wsl.distros {
		if d.Version != 2 || d.DiskBytes == 0 {
			continue
		}
		u, ok := a.wsl.df[d.Name]
		ds = append(ds, diskUse{name: d.Name, kind: distroTile(d.Flavor, d.Name), size: d.DiskBytes, used: u.UsedBytes, measured: ok, distro: d.Name})
	}
	if a.ctr.storageBytes > 0 {
		ds = append(ds, diskUse{name: L.NavWSLc(), kind: tileContainer, glyph: true, size: a.ctr.storageBytes})
	}
	return ds
}

// diskCard is disk usage on one scale, so sizes compare at a glance.
func (a *App) diskCard() ui.Element {
	ds := a.disks()
	var total, reclaim, largest int64
	for _, d := range ds {
		total += d.size
		largest = max(largest, d.size)
		if d.measured {
			reclaim += max(d.size-d.used, 0)
		}
	}
	return card(L.DashDiskUsage(), func() {
		small(L.DashDiskTotal(jobs.FormatBytes(total)))
		if reclaim > 1<<30 {
			link(L.DashReclaim(jobs.FormatBytes(reclaim)), func() { a.show(PageWSL) })
		}
	}, func() {
		if len(ds) == 0 {
			small(L.DashNoDisks())
			return
		}
		unmeasured := false
		for _, d := range ds {
			ui.Row().Style(rowGap, fill, s.Gap(sp3)).Children(func() {
				if d.glyph {
					tile(d.kind, tileSmall, iconBox, "")
				} else {
					tile(d.kind, tileSmall, nil, d.name)
				}
				ui.Column().Style(grow, s.Gap(6)).Children(func() {
					ui.Row().Style(rowGap, fill).Children(func() {
						ui.Text(d.name).Style(s.FontSize(sizeSmall), s.FontWeight(s.Medium), grow, oneLine)
						ui.Text(jobs.FormatBytes(d.size)).Style(s.FontSize(sizeSmall), s.FontWeight(s.Semibold))
					})
					scale := float64(largest)
					if d.measured {
						bar(barH, seg{float64(d.used) / scale, colAccent}, seg{float64(max(d.size-d.used, 0)) / scale, colReclaim})
					} else {
						unmeasured = true
						bar(barH, seg{float64(d.size) / scale, colOnDisk})
					}
				})
			})
		}
		ui.Row().Style(rowGap, s.Gap(sp4)).Children(func() {
			legend(colAccent, L.WSLUsedInside())
			legend(colReclaim, L.DashReclaimable())
			if unmeasured {
				legend(colOnDisk, L.DashOnDisk())
			}
		})
	})
}

// activityCard is the running jobs with their progress and the last
// results.
func (a *App) activityCard() ui.Element {
	return card(L.DashActivity(), func() {
		link(L.DashAllTasks(), func() { a.show(PageTasks) })
	}, func() {
		ui.Dynamic(func() {
			a.jobRev.Get()
			list := a.k.Jobs.List()
			shown := 0
			for _, st := range list {
				if st.State != jobs.Running {
					continue
				}
				shown++
				ui.Column().Style(fill, s.Gap(6), s.Padding(sp3), s.Radius(radiusCard), s.Background(colAccentTint)).Children(func() {
					ui.Row().Style(rowGap, fill).Children(func() {
						ui.Text(st.Title).Style(textBold, grow, oneLine)
						if st.Progress >= 0 {
							small(itoa(int(st.Progress*100)) + "%")
						}
					})
					progress(st)
					ui.Row().Style(rowGap, fill).Children(func() {
						small(st.Step).Style(grow, oneLine)
						link(L.Cancel(), func() { a.cancelJob(st.ID) })
					})
				})
			}
			ui.Column().Style(fill).Dividers(s.Rule{Width: 1, Color: colLine}).Children(func() {
				done := 0
				for _, st := range list {
					if st.State == jobs.Running || done >= 4 {
						continue
					}
					done++
					shown++
					k := toneGood
					switch st.State {
					case jobs.Failed:
						k = toneBad
					case jobs.Cancelled:
						k = toneNeutral
					}
					ui.Row().Style(rowGap, fill, s.Padding(sp2, 0), s.Gap(10)).Children(func() {
						dot(k)
						ui.Column().Style(grow, s.Gap(1)).Children(func() {
							ui.Text(st.Title).Style(s.FontSize(sizeSmall), s.FontWeight(s.Medium), oneLine)
							line := whenText(st.Ended)
							if st.State == jobs.Failed {
								line += " · " + friendlyError(st.Err)
							}
							small(line).Style(oneLine)
						})
					})
				}
			})
			if shown == 0 {
				small(L.DashNoActivity())
			}
		})
	})
}

// runningCard lists what runs now: distributions and containers, with
// their usage.
func (a *App) runningCard() ui.Element {
	var running []wsl.Distro
	for _, d := range a.wsl.distros {
		if d.Running {
			running = append(running, d)
		}
	}
	return card(L.DashRunningNow(), func() {
		if a.ctr.loaded {
			small(L.DashUsageAsOf(time.Now().Format("15:04")))
		}
	}, func() {
		n := 0
		ui.Column().Style(fill).Dividers(s.Rule{Width: 1, Color: colLine}).Children(func() {
			for _, d := range running {
				n++
				ui.Row().Style(rowGap, fill, s.Padding(sp2, 0), s.Gap(sp3)).Children(func() {
					tile(distroTile(d.Flavor, d.Name), tileSmall, nil, d.Name)
					ui.Column().Style(grow, s.Gap(1)).Children(func() {
						ui.Text(d.Name).Style(textBold, oneLine)
						small(L.DashDistribution())
					})
					if u, ok := a.wsl.df[d.Name]; ok {
						small(jobs.FormatBytes(u.UsedBytes))
					}
					button(iconTerminal, L.NavTerminal(), false, func() { a.openTerminal(d.Name, distroShell(d.Name)) })
				})
			}
			for _, c := range a.ctr.visible() {
				if !c.Running() {
					continue
				}
				n++
				st := a.ctr.stats[shortID(c.ID)]
				ui.Row().Style(rowGap, fill, s.Padding(sp2, 0), s.Gap(sp3)).Children(func() {
					tile(tileContainer, tileSmall, iconBox, "")
					ui.Column().Style(grow, s.Gap(1)).Children(func() {
						ui.Text(c.Names).Style(textBold, oneLine)
						if proj := a.ctr.project(c); proj != "" {
							small(L.DashInProject(proj))
						} else {
							small(c.Image).Style(oneLine)
						}
					})
					small(dashIfEmpty(st.CPUPerc)).Style(s.Width(56), s.TextAlign(s.End))
					small(dashIfEmpty(strings.SplitN(st.MemUsage, " /", 2)[0])).Style(s.Width(72), s.TextAlign(s.End))
					ports := portList(a.ctr.detail[shortID(c.ID)])
					p := ""
					if len(ports) > 0 {
						p = ":" + strings.SplitN(ports[0], ":", 2)[0]
					}
					ui.Text(p).Style(s.Width(56), s.FontSize(sizeSmall), s.TextColor(colAccent))
				})
			}
		})
		if n == 0 {
			small(L.DashNothingRunning())
		}
	})
}

// quickCard is the shortcuts to common first steps.
func (a *App) quickCard() ui.Element {
	return card(L.DashStart(), nil, func() {
		item := func(icon *ui.SVG, label string, fn func()) {
			ui.ButtonBase().Label(label).OnClick(fn).Style(row, fill, s.Gap(sp3), s.Padding(sp2, 10), s.Radius(radiusCard),
				s.Hover(s.Background(colHover))).Children(func() {
				ui.Box().Style(sq(tileSmall), s.Radius(radiusCard), s.Background(colAccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(icon).Style(sq(15), s.TextColor(colAccentInk))
				})
				ui.Text(label).Style(grow, s.FontSize(sizeSmall), s.FontWeight(s.Medium))
				ui.Icon(iconChevron).Style(sq(12), s.TextColor(colMuted))
			})
		}
		if d, ok := a.defaultDistro(); ok {
			item(iconTerminal, L.DashOpenTerminal(d.Name), func() { a.openTerminal(d.Name, distroShell(d.Name)) })
		}
		item(iconDownload, L.DashInstallDistro(), func() { a.show(PageWSL); a.openInstall() })
		if a.report != nil && a.report.HasWSLc() {
			item(iconPlay, L.DashRunContainer(), func() { a.show(PageWSLc); a.openRun("") })
			item(iconUpload, L.DashImportTar(), a.openImport)
		}
	})
}
