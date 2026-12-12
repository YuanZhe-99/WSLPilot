package gui

import (
	"context"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/restart"
	"github.com/YuanZhe-99/WSLPilot/internal/wslc"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// The container table's columns, after the name (which takes the rest).
const (
	colState   float32 = 130
	colPorts   float32 = 170
	colCPU     float32 = 110
	colMemory  float32 = 96
	colRestart float32 = 120
)

// The table looks: a header of eyebrow labels and rows with lines between.
var (
	tableBox  = s.Of(fill, s.Radius(radiusCard), s.BorderWidth(1), s.BorderColor(colBorder), s.Background(colPane), s.Overflow(s.Clip))
	tableHead = s.Of(row, fill, s.Gap(sp3), s.Padding(sp2, sp4), s.Background(colInset), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colBorder))
	tableRow  = s.Of(row, fill, s.Gap(sp3), s.Padding(sp2, sp4), s.MinHeight(rowH+8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colLine),
		s.Hover(s.Background(colHover)))
	groupHead = s.Of(row, fill, s.Gap(sp2), s.Padding(6, sp4), s.Background(colInset), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colLine))
)

// cell is a fixed-width table cell.
func cell(w float32, fn func()) ui.Element {
	return ui.Row().Style(rowGap, s.Width(w), s.NoShrink(true)).Children(fn)
}

// headCell is a header label of a fixed-width column (0 = the rest).
func headCell(w float32, label string) {
	st := s.Of(eyebrow, oneLine)
	if w == 0 {
		ui.Text(strings.ToUpper(label)).Style(st, grow)
		return
	}
	ui.Text(strings.ToUpper(label)).Style(st, s.Width(w), s.NoShrink(true))
}

// containersView is the WSL Containers page: containers, images and
// networks, by the segmented control.
func (a *App) containersView() {
	p := &a.ctr
	if !p.loaded && !p.loading {
		a.loadContainers()
	}
	if !a.vol.loaded && !a.vol.loading {
		a.loadVolumes()
	}
	a.head(paneHead{title: L.NavWSLc(), sub: func() string {
		a.rev.Get()
		if a.report != nil && a.report.HasWSLc() {
			if sess := p.session.Get(); sess != "" {
				return L.CtrSubtitleSession(a.report.WSLc.Client.Version, sess)
			}
			return L.CtrSubtitle(a.report.WSLc.Client.Version)
		}
		return ""
	}, actions: func() {
		ui.Show(func() bool { a.rev.Get(); return len(p.sessions) > 1 }, func() {
			ui.Dynamic(func() {
				a.rev.Get()
				ui.Select(p.session, p.sessions).Label(L.CtrSession()).Style(s.Width(180)).OnChange(func() { a.selectSession(p.session.Peek()) })
			})
		})
		iconButton(iconRefresh, L.Refresh(), a.loadContainers)
		button(iconBroom, L.CtrCleanup(), false, a.openCleanup)
		ui.DynamicOn(p.tab.Get, func(tab int) {
			switch tab {
			case 1:
				button(iconDownload, L.ImgPull(), true, func() { a.openCtrDialog("pull") })
			case 2:
				button(iconPlus, L.NetCreate(), true, func() { a.openCtrDialog("network") })
			default:
				button(iconPlay, L.CtrRun(), true, func() { a.openRun("") })
			}
		})
	}})
	ui.Show(func() bool { a.rev.Get(); return a.report != nil && !a.report.HasWSLc() }, func() {
		body(false, func() { emptyState(iconBox, L.DashNotFound(), L.DashWSLcHint(), nil) })
	}, func() {
		body(true, func() {
			ui.Dynamic(func() {
				a.rev.Get()
				if p.err != nil {
					callout(toneBad, iconAlert, friendlyError(p.err), nil)
				}
			})
			a.ctrToolbar()
			ui.DynamicOn(p.tab.Get, func(tab int) {
				switch tab {
				case 1:
					a.imageList()
				case 2:
					a.networkList()
				default:
					a.containerList()
				}
			})
		})
	})
	a.containerDialog()
}

// ctrToolbar is the segmented control with counts, the filter chips and
// the search field.
func (a *App) ctrToolbar() {
	p := &a.ctr
	ui.Row().Style(rowGap, fill, s.Gap(sp3)).Children(func() {
		ui.Dynamic(func() {
			a.rev.Get()
			segChoice(p.tab, L.NavWSLc(), L.CtrContainersN(len(p.visible())), L.CtrImagesN(len(p.images)), L.CtrNetworksN(len(p.networks)))
		})
		ui.Show(func() bool { return p.tab.Get() == 0 }, func() {
			ui.Row().Style(rowGap, s.Gap(6)).Children(func() {
				for i, label := range []string{L.FilterAll(), L.FilterRunning(), L.FilterStopped()} {
					chip(label, func() bool { return p.filter.Get() == i }, func() { p.filter.Set(i) })
				}
			})
		})
		ui.Spacer()
		ui.TextInput(p.query).Search().Placeholder(L.CtrSearch()).Label(L.CtrSearch()).Style(s.Width(220))
	})
}

// shown reports whether a container passes the chips and the search.
func (p *containersPage) shown(c wslc.ContainerSummary) bool {
	switch p.filter.Get() {
	case 1:
		if !c.Running() {
			return false
		}
	case 2:
		if c.Running() {
			return false
		}
	}
	q := strings.ToLower(strings.TrimSpace(p.query.Get()))
	return q == "" || strings.Contains(strings.ToLower(c.Names), q) || strings.Contains(strings.ToLower(c.Image), q)
}

// containerState is a container's state as a word and tone.
func containerState(c wslc.ContainerSummary, d wslc.Container) (string, tone) {
	switch {
	case c.Running() && d.State.Health != nil && d.State.Health.Status == "healthy":
		return L.CtrHealthy(), toneGood
	case c.Running() && d.State.Health != nil && d.State.Health.Status == "unhealthy":
		return L.CtrUnhealthy(), toneBad
	case c.Running():
		return L.StateRunning(), toneGood
	case c.State == "exited" && d.State.ExitCode != 0:
		return L.CtrExited(d.State.ExitCode), toneBad
	case c.State == "exited":
		return L.CtrExited(0), toneNeutral
	}
	return c.State, toneNeutral
}

// restartText names a restart policy.
func restartText(pol string) string {
	switch {
	case pol == "" || pol == restart.No:
		return L.CtrRestartNo()
	case pol == restart.Always:
		return L.CtrRestartAlways()
	case pol == restart.UnlessStopped:
		return L.CtrRestartUnless()
	}
	return L.CtrRestartOnFailure()
}

// percent reads "12.5%" as 0.125 (0 when unreadable).
func percent(v string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "%")), 64)
	if err != nil {
		return 0
	}
	return f / 100
}

// containerList is the containers grouped by Compose project, then the
// others, with the chosen one's detail under them.
func (a *App) containerList() {
	p := &a.ctr
	ui.Dynamic(func() {
		a.rev.Get()
		if p.loaded && len(p.visible()) == 0 {
			emptyState(iconBox, L.CtrNone(), L.CtrNoneHint(), func() {
				button(iconPlay, L.CtrRun(), true, func() { a.openRun("") })
			})
			return
		}
		groups := map[string][]wslc.ContainerSummary{}
		var names []string
		for _, c := range p.visible() {
			if !p.shown(c) {
				continue
			}
			g := p.project(c)
			if _, ok := groups[g]; !ok {
				names = append(names, g)
			}
			groups[g] = append(groups[g], c)
		}
		sort.Slice(names, func(i, j int) bool {
			if (names[i] == "") != (names[j] == "") {
				return names[j] == ""
			}
			return names[i] < names[j]
		})
		ui.Column().Style(tableBox).Children(func() {
			ui.Row().Style(tableHead).Children(func() {
				headCell(0, L.ColName())
				headCell(colState, L.ColState())
				headCell(colPorts, L.CtrPorts())
				headCell(colCPU, L.CtrCPU())
				headCell(colMemory, L.CtrMemory())
				headCell(colRestart, L.CtrRestartPolicy())
			})
			if len(names) == 0 {
				small(L.CtrNoMatch()).Style(s.Padding(sp4))
			}
			for _, g := range names {
				if len(names) > 1 || g != "" {
					a.containerGroup(g, groups[g])
				}
				for _, c := range groups[g] {
					a.containerRow(c)
				}
			}
		})
		if c, ok := p.find(p.sel.Get()); ok {
			a.containerDetail(c)
		}
	})
}

// containerGroup is a group's header: the Compose project and a link to
// it, or "Other containers".
func (a *App) containerGroup(project string, cs []wslc.ContainerSummary) {
	ui.Row().Style(groupHead).Children(func() {
		if project == "" {
			ui.Text(L.CtrOther()).Style(eyebrow, grow)
			return
		}
		ui.Icon(iconLayers).Style(sq(13), s.TextColor(colMuted))
		ui.Text(project).Style(textBold, s.FontSize(sizeSmall))
		small(L.CtrInProject(len(cs))).Style(grow)
		link(L.CtrOpenProject(), func() { a.openProject(project) })
	})
}

// containerRow is a container in the table.
func (a *App) containerRow(c wslc.ContainerSummary) {
	p := &a.ctr
	d := p.detail[shortID(c.ID)]
	st := p.stats[shortID(c.ID)]
	on := func() bool { return p.sel.Get() == c.ID }
	ui.ButtonBase().Label(c.Names).OnClick(func() {
		if p.sel.Peek() == c.ID {
			return
		}
		p.sel.Set(c.ID)
		p.dtab.Set(0)
		a.openLogs(c.ID)
	}).Style(tableRow, s.Dynamic(func() s.Attr {
		if on() {
			return s.Of(s.Background(colAccentTint), s.Hover(s.Background(colAccentTint)))
		}
		return s.Of()
	})).Children(func() {
		ui.Row().Style(rowGap, grow, s.Gap(10)).Children(func() {
			tile(tileContainer, tileSmall, iconBox, "")
			ui.Column().Style(grow, s.Gap(1)).Children(func() {
				ui.Text(c.Names).Style(textBold, oneLine)
				ui.Text(c.Image).Style(textSmall, oneLine)
			})
		})
		label, k := containerState(c, d)
		cell(colState, func() { stateLine(label, k) })
		cell(colPorts, func() {
			ports := portList(d)
			if len(ports) == 0 {
				small("—")
				return
			}
			ui.Text(strings.Join(ports, ", ")).Style(s.FontSize(sizeSmall), s.TextColor(colAccent), oneLine)
		})
		cell(colCPU, func() {
			if st.CPUPerc == "" {
				small("—")
				return
			}
			ui.Box().Style(s.Width(44)).Children(func() { bar(4, seg{percent(st.CPUPerc), colAccent}) })
			ui.Text(st.CPUPerc).Style(s.FontSize(sizeSmall), oneLine)
		})
		cell(colMemory, func() {
			small(dashIfEmpty(strings.SplitN(st.MemUsage, " /", 2)[0]))
		})
		cell(colRestart, func() { small(restartText(d.Labels[restart.Label])).Style(oneLine) })
	})
}

// dashIfEmpty shows "—" for nothing.
func dashIfEmpty(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

// containerDetail is the chosen container: hero with its commands, and
// the Logs, Details, Mounts and Environment tabs.
func (a *App) containerDetail(c wslc.ContainerSummary) {
	p := &a.ctr
	d := p.detail[shortID(c.ID)]
	label, k := containerState(c, d)
	card("", nil, func() {
		hero(func() { tile(tileContainer, 44, iconBox, "") }, c.Names, func() { pill(label, k) }, c.Image+" · "+shortID(c.ID), func() {
			if c.Running() {
				button(iconTerminal, L.CtrShell(), false, func() {
					a.openTerminal(c.Names, []string{"wslc.exe", "container", "exec", "--interactive", "--tty", c.ID, "sh", "-c", "command -v bash >/dev/null && exec bash || exec sh"})
				})
				button(iconRestart, L.Restart(), false, func() {
					a.wslcJob(L.Restart()+" "+c.Names, "", func(ctx context.Context) error { return a.wc().Restart(ctx, c.ID) })
				})
				button(iconStop, L.Stop(), false, func() {
					a.wslcJob(L.JobStop(c.Names), "", func(ctx context.Context) error { return a.wc().Stop(ctx, -1, c.ID) })
				})
			} else {
				button(iconPlay, L.Start(), true, func() {
					a.wslcJob(L.JobStart(c.Names), "", func(ctx context.Context) error { return a.wc().Start(ctx, c.ID) })
				})
			}
			moreButton(func(m *ui.Menu) {
				if d.ID != "" && d.Labels["com.docker.compose.project"] == "" {
					m.Item(L.CtrEdit()).OnClick(func() { a.openEdit(d) })
				}
				if p.wt {
					m.Item(L.CtrAddProfile()).OnClick(func() { a.addContainerProfile(c.Names) })
				}
				m.Separator()
				m.Item(L.CtrRemove()).Danger().OnClick(func() {
					a.ask(L.CtrRemoveTitle(c.Names), L.CtrRemoveMessage(), L.CtrRemove(), func(bool) {
						a.wslcJob(L.CtrRemove()+" "+c.Names, "wslc.container.remove", func(ctx context.Context) error {
							return a.wc().Remove(ctx, true, false, c.ID)
						})
					})
				})
			})
		})
		ui.Tabs(p.dtab, L.CtrLogs(), L.CtrDetails(), L.CtrMounts(), L.CtrEnvironment()).Label(c.Names)
		ui.DynamicOn(p.dtab.Get, func(tab int) {
			switch tab {
			case 1:
				kvText(L.CtrImage(), c.Image)
				kvText("ID", d.ID)
				kvText(L.CtrCreated(), c.CreatedAt)
				kvText(L.CtrCommand(), strings.Join(append(append([]string{}, d.Config.Entrypoint...), d.Config.Cmd...), " "))
				kvText(L.CtrPorts(), dashIfEmpty(strings.Join(portList(d), ", ")))
				kvText(L.CtrNetworks(), dashIfEmpty(c.Networks))
				kvText(L.CtrRestartPolicy(), restartText(d.Labels[restart.Label]))
				small(L.CtrRestartNote())
			case 2:
				if len(d.Mounts) == 0 {
					small(L.CtrNoMounts())
				}
				for _, m := range d.Mounts {
					src, kind := m.Source, L.VolFolder()
					if m.Type == "volume" {
						src, kind = m.Name, L.NavVolumes()
					}
					kv(m.Destination, func() {
						ui.Row().Style(rowGap).Children(func() {
							ui.Text(src).Style(mono).Selectable()
							pill(kind, toneNeutral)
							if !m.ReadWrite {
								pill(L.CtrReadOnly(), toneWarn)
							}
						})
					})
				}
			case 3:
				if len(d.Config.Env) == 0 {
					small(L.CtrNoEnv())
				}
				for _, e := range d.Config.Env {
					k, v, _ := strings.Cut(e, "=")
					kv(k, func() { ui.Text(v).Style(mono).Selectable() })
				}
			default:
				a.logConsole(c.ID)
			}
		})
	})
}

// logConsole is the followed log on the console's dark ground, with its
// toolbar: search, Following, Timestamps and Wrap.
func (a *App) logConsole(id string) {
	p := &a.ctr
	ui.Column().Style(fill, s.Radius(radiusCard), s.Background(colConsole), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(rowGap, fill, s.Gap(sp3), s.Padding(sp2, sp3), s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.RGBA(255, 255, 255, 0.08)), s.TextColor(colConsoleInk)).Children(func() {
			ui.TextInput(p.logQuery).Search().Placeholder(L.CtrSearchLogs()).Label(L.CtrSearchLogs()).Style(s.Width(220))
			ui.Spacer()
			restartLogs := func() { a.openLogs(id) }
			ui.Checkbox(p.follow, L.CtrFollowing()).OnChange(func() {
				if p.follow.Peek() {
					restartLogs()
				} else if p.logsCancel != nil {
					p.logsCancel()
				}
			}).Style(s.TextColor(colConsoleInk))
			ui.Checkbox(p.stamps, L.CtrTimestamps()).OnChange(restartLogs).Style(s.TextColor(colConsoleInk))
			ui.Checkbox(p.wrap, L.CtrWrap()).Style(s.TextColor(colConsoleInk))
		})
		ui.ScrollView().Style(fill, s.Height(consoleHeight), s.Padding(sp2, sp3)).FollowEnd().Children(func() {
			ui.Text(func() string {
				p.logRev.Get()
				text := ""
				if p.logs != nil && p.logsFor == id {
					text = lastLines(p.logs.String(), 400)
				}
				if q := strings.ToLower(strings.TrimSpace(p.logQuery.Get())); q != "" {
					var keep []string
					for _, l := range strings.Split(text, "\n") {
						if strings.Contains(strings.ToLower(l), q) {
							keep = append(keep, l)
						}
					}
					text = strings.Join(keep, "\n")
				}
				if text == "" {
					return L.CtrNoLogs()
				}
				return text
			}).Style(mono, s.FontSize(12), s.TextColor(colConsoleInk), s.Dynamic(func() s.Attr {
				return s.NoWrap(!p.wrap.Get())
			})).Selectable()
		})
	})
}

// imageList is the images, with Run and Remove for the chosen one.
func (a *App) imageList() {
	p := &a.ctr
	ui.Dynamic(func() {
		a.rev.Get()
		if p.loaded && len(p.images) == 0 {
			emptyState(iconImage, L.ImgNone(), L.ImgNoneHint(), nil)
			return
		}
		q := strings.ToLower(strings.TrimSpace(p.query.Get()))
		ui.Column().Style(tableBox).Children(func() {
			ui.Row().Style(tableHead).Children(func() {
				headCell(0, L.ImgRepository())
				headCell(130, L.ImgTag())
				headCell(130, "ID")
				headCell(90, L.ColDisk())
				headCell(200, L.ImgCreated())
			})
			for _, im := range p.images {
				if q != "" && !strings.Contains(strings.ToLower(im.Ref()), q) {
					continue
				}
				ref := im.Ref()
				ui.ButtonBase().Label(ref).OnClick(func() { p.isel.Set(ref) }).Style(tableRow, s.Dynamic(func() s.Attr {
					if p.isel.Get() == ref {
						return s.Background(colAccentTint)
					}
					return s.Of()
				})).Children(func() {
					ui.Row().Style(rowGap, grow, s.Gap(10)).Children(func() {
						tile(tileNeutral, tileSmall, iconImage, "")
						ui.Text(im.Repository).Style(textBold, oneLine)
					})
					cell(130, func() { small(im.Tag) })
					cell(130, func() { ui.Text(shortID(strings.TrimPrefix(im.ID, "sha256:"))).Style(mono, textMuted) })
					cell(90, func() { small(im.Size) })
					cell(200, func() { small(im.CreatedAt).Style(oneLine) })
				})
			}
		})
		ui.DynamicOn(p.isel.Get, a.imageActions)
	})
}

// imageActions are the chosen image's Run and Remove, and Prune.
func (a *App) imageActions(ref string) {
	ui.Row().Style(rowGap, fill).Children(func() {
		if ref != "" {
			ui.Text(ref).Style(textBold, grow)
			button(iconPlay, L.CtrRun(), false, func() { a.openRun(ref) })
			ui.Button(L.ImgRemove()).Style(dangerBtn).OnClick(func() {
				a.ask(L.ImgRemoveTitle(ref), L.ImgRemoveMessage(), L.ImgRemove(), func(bool) {
					a.wslcJob(L.ImgRemove()+" "+ref, "wslc.image.remove", func(ctx context.Context) error { return a.wc().RemoveImages(ctx, false, ref) })
				})
			})
		} else {
			small(L.ImgPick()).Style(grow)
		}
		ui.Button(L.ImgPrune()).OnClick(func() {
			a.ask(L.ImgPruneTitle(), L.ImgPruneMessage(), L.ImgPrune(), func(bool) {
				a.wslcJob(L.ImgPrune(), "wslc.image.prune", func(ctx context.Context) error { _, err := a.wc().Prune(ctx, "image", false); return err })
			})
		})
	})
}

// networkList is the networks, with Remove for the chosen one.
func (a *App) networkList() {
	p := &a.ctr
	ui.Dynamic(func() {
		a.rev.Get()
		ui.Column().Style(tableBox).Children(func() {
			ui.Row().Style(tableHead).Children(func() {
				headCell(0, L.ColName())
				headCell(110, L.NetDriver())
				headCell(170, L.NetSubnet())
				headCell(110, L.CtrContainers())
			})
			for _, n := range p.networks {
				ui.ButtonBase().Label(n.Name).OnClick(func() { p.nsel.Set(n.Name) }).Style(tableRow, s.Dynamic(func() s.Attr {
					if p.nsel.Get() == n.Name {
						return s.Background(colAccentTint)
					}
					return s.Of()
				})).Children(func() {
					ui.Row().Style(rowGap, grow, s.Gap(10)).Children(func() {
						tile(tileNeutral, tileSmall, iconNetwork, "")
						ui.Text(n.Name).Style(textBold, oneLine)
						if n.Builtin() {
							pill(L.NetBuiltin(), toneNeutral)
						}
					})
					cell(110, func() { small(n.Driver) })
					cell(170, func() {
						if len(n.IPAM.Config) > 0 {
							ui.Text(n.IPAM.Config[0].Subnet).Style(mono, textMuted)
						}
					})
					cell(110, func() { small(itoa(len(n.Containers))) })
				})
			}
		})
		for _, n := range p.networks {
			if n.Name != p.nsel.Get() || n.Builtin() {
				continue
			}
			ui.Row().Style(rowGap, fill).Children(func() {
				ui.Text(n.Name).Style(textBold, grow)
				ui.Button(L.NetRemove()).Style(dangerBtn).OnClick(func() {
					a.ask(L.NetRemoveTitle(n.Name), L.NetRemoveMessage(), L.NetRemove(), func(bool) {
						a.wslcJob(L.NetRemove()+" "+n.Name, "wslc.network.remove", func(ctx context.Context) error { return a.wc().RemoveNetworks(ctx, n.Name) })
					})
				})
			})
		}
	})
}
