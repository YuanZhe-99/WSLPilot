package gui

import (
	"context"
	"errors"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/backup"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/scheduler"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// The restore view's columns: sources, versions, restore.
const (
	sourcesWidth float32 = 248
	runBarW      float32 = 8
	runBarH      float32 = 18
)

// backupsView is the Backups page: Restore, or Plans.
func (a *App) backupsView() {
	p := &a.bk
	a.ensureCatalog()
	a.ensurePlans()
	if !a.settings.agentChecked {
		a.checkAgent()
	}
	a.head(paneHead{title: L.NavBackups(), sub: func() string {
		a.rev.Get()
		if p.view.Get() == 1 {
			return a.plansLine()
		}
		return L.BkSubtitle()
	}, actions: func() {
		segChoice(p.view, L.NavBackups(), L.BkRestore(), L.BkPlans())
		ui.DynamicOn(p.view.Get, func(view int) {
			if view == 1 {
				button(iconPlus, L.BkNewPlanDots(), true, func() { a.editPlan(nil) })
				return
			}
			iconButton(iconRefresh, L.Refresh(), func() { p.loaded = false; a.loadCatalog() })
			button(iconFolder, L.BkOpenBackup(), false, func() { a.pickBackup(false) })
			ui.PrimaryButton(L.BkBackUpNow()).Menu(a.backUpNowMenu)
		})
	}})
	ui.DynamicOn(p.view.Get, func(view int) {
		if view == 1 {
			a.plansView()
			return
		}
		a.restoreView()
	})
	a.backupDialogs()
}

// backUpNowMenu lists what can be backed up now.
func (a *App) backUpNowMenu(m *ui.Menu) {
	for _, d := range a.wsl.distros {
		m.Item(L.BkDistro(d.Name)).OnClick(func() { a.backupDistroNow(d.Name) })
	}
	if len(a.cmp.projects) > 0 {
		m.Separator()
	}
	for _, pr := range a.cmp.projects {
		m.Item(L.BkProject(pr.Name)).OnClick(func() { a.backupProjectNow(pr.Name, false) })
	}
	if len(a.vol.list) > 0 {
		m.Separator()
	}
	for _, v := range a.vol.list {
		m.Item(L.BkVolume(v.Name)).OnClick(func() { a.backupVolumeNow(v.Name) })
	}
}

// plansLine sums the plans up: how many, and the next run.
func (a *App) plansLine() string {
	p := &a.bk
	var next time.Time
	for _, pl := range p.plans {
		if st := p.states[pl.ID]; pl.Enabled && !st.NextRun.IsZero() && (next.IsZero() || st.NextRun.Before(next)) {
			next = st.NextRun
		}
	}
	if next.IsZero() {
		return L.BkPlansN(len(p.plans))
	}
	return L.BkPlansNext(len(p.plans), whenText(next))
}

// whenText is a time as a person says it: "Today 02:00", "Thu 02:00",
// "28 Nov 14:05".
func whenText(t time.Time) string {
	t = t.Local()
	now := time.Now()
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	clock := t.Format("15:04")
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return L.AgoToday(clock)
	case y1 == y2 && m1 == m2 && d1 == d2-1:
		return L.AgoYesterday(clock)
	case y1 == y2 && m1 == m2 && d1 == d2+1:
		return L.TomorrowAt(clock)
	case now.Sub(t) < 6*24*time.Hour && now.After(t):
		return weekdayName(t.Weekday()) + " " + clock
	}
	return t.Format("2006-01-02 15:04")
}

// bucket is where a version goes on the timeline: 0 today, 1 this
// week, 2 earlier.
func bucket(t time.Time) int {
	t = t.Local()
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	switch {
	case !t.Before(day):
		return 0
	case t.After(day.AddDate(0, 0, -6)):
		return 1
	}
	return 2
}

// sourceKindOrder lists the source sections of the restore view.
func (a *App) sourceSection(g backup.Group) int {
	if len(g.Items) > 0 && a.otherComputer(g.Items[0]) {
		return 3
	}
	switch g.Source.Kind {
	case backup.SourceCompose:
		return 0
	case backup.SourceDistro:
		if g.Source.Name != "" {
			return 1
		}
	case backup.SourceVolume:
		return 2
	}
	return 4
}

// restoreView is the three columns: what can be restored and where it
// lies; the chosen source's versions; how to restore the chosen version.
func (a *App) restoreView() {
	p := &a.bk
	body(false, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			for _, e := range p.scanErrs {
				callout(toneWarn, iconAlert, e, nil)
			}
			if p.loaded && len(p.groups) == 0 {
				emptyState(iconHistory, L.BkNone(), L.BkRestoreHelp(), func() {
					button(iconFolder, L.BkOpenBackup(), false, func() { a.pickBackup(false) })
				})
				return
			}
			if !p.loaded {
				spinnerLine(L.Loading())
				return
			}
			ui.Row().Style(fill, growY, s.MinHeight(0), s.Gap(sp4), s.Align(s.Stretch)).Children(func() {
				ui.ScrollView().Style(s.Width(sourcesWidth), s.NoShrink(true), s.Gap(sp4)).Children(a.sourceList)
				ui.ScrollView().Style(grow, s.Gap(sp3)).Children(func() {
					ui.Dynamic(func() {
						if g, ok := p.group(p.gsel.Get()); ok {
							a.versionTimeline(g, p.vsel.Get())
						}
					})
				})
				ui.ScrollView().Style(s.Width(asideWidth), s.NoShrink(true), s.Gap(sp3)).Children(func() {
					ui.Dynamic(func() {
						g, ok := p.group(p.gsel.Get())
						if !ok {
							return
						}
						if it, ok := p.item(g, p.vsel.Get()); ok {
							a.restoreAside(it)
						}
					})
				})
			})
		})
	})
}

// sourceList is the sources by section, then the locations.
func (a *App) sourceList() {
	p := &a.bk
	titles := []string{L.BkSecProjects(), L.BkSecDistros(), L.BkSecVolumes(), L.BkSecOtherPC(), L.BkSecOutside()}
	for sec, title := range titles {
		var gs []backup.Group
		for _, g := range p.groups {
			if a.sourceSection(g) == sec {
				gs = append(gs, g)
			}
		}
		if len(gs) == 0 {
			continue
		}
		ui.Column().Style(fill, s.Gap(2)).Children(func() {
			ui.Text(strings.ToUpper(title)).Style(eyebrow, s.Padding(0, 10, 4, 10))
			for _, g := range gs {
				a.sourceRow(g)
			}
		})
	}
	ui.Column().Style(fill, s.Gap(2)).Children(func() {
		ui.Row().Style(rowGap, fill, s.Padding(0, 10, 4, 10)).Children(func() {
			ui.Text(strings.ToUpper(L.BkLocations())).Style(eyebrow, grow)
			link(L.BkAdd(), func() { a.pickBackup(true) })
		})
		for _, l := range p.locations {
			a.locationRow(l)
		}
	})
}

// sourceRow is a restorable source: its tile, name and version count.
func (a *App) sourceRow(g backup.Group) {
	p := &a.bk
	key := groupKey(g)
	title := groupTitle(g)
	ui.ButtonBase().Label(title).OnClick(func() {
		p.gsel.Set(key)
		p.vsel.Set("")
		p.restoreAs.Set("")
	}).Style(listRow, selectedLook(func() bool { return p.gsel.Get() == key })).Children(func() {
		switch g.Source.Kind {
		case backup.SourceCompose:
			tile(tilePurple, 24, iconLayers, "")
		case backup.SourceVolume:
			tile(tileNeutral, 24, iconDatabase, "")
		case backup.SourceDistro:
			tile(distroTile("", g.Source.Name), 24, nil, g.Source.Name)
		default:
			tile(tileNeutral, 24, iconArchive, "")
		}
		ui.Text(title).Style(grow, oneLine, s.FontSize(sizeSmall), s.FontWeight(s.Medium))
		if it := g.Items[0]; it.Note == backup.NoteEncrypted {
			ui.Icon(iconLock).Style(sq(13), s.TextColor(colWarnInk))
		}
		small(itoa(len(g.Items)))
	})
}

// locationRow is one backup location.
func (a *App) locationRow(l backup.Location) {
	label := l.Path
	if l.Label != "" {
		label = l.Label
	}
	ui.Row().Style(rowGap, fill, s.Padding(6, 10)).Children(func() {
		ui.Icon(iconHardDrive).Style(sq(15), s.TextColor(colMuted))
		ui.Text(label).Style(grow, oneLine, s.FontSize(sizeSmall)).Tooltip(l.Path)
		if l.ReadOnly {
			pill(L.BkReadOnly(), toneNeutral)
		}
		if l.Label == "" {
			path := l.Path
			moreButton(func(m *ui.Menu) {
				if l.ReadOnly {
					m.Item(L.BkTakeOver()).OnClick(func() { a.setLocation(path, false, false) })
				}
				m.Item(L.BkForget()).OnClick(func() { a.setLocation(path, false, true) })
			})
		}
	})
}

// versionTimeline is the chosen source's versions under Today, This
// week and Earlier.
// Inputs: vsel is the chosen version key.
func (a *App) versionTimeline(g backup.Group, vsel string) {
	p := &a.bk
	var stored int64
	plans := map[string]bool{}
	var planNames []string
	for _, it := range g.Items {
		stored += it.Size
		if it.Plan != "" && !plans[it.Plan] {
			plans[it.Plan] = true
			planNames = append(planNames, a.planName(it.Plan))
		}
	}
	line := []string{L.BkVersionsN(len(g.Items))}
	if stored > 0 {
		line = append(line, L.BkStored(jobs.FormatBytes(stored)))
	}
	line = append(line, planNames...)
	ui.Column().Style(s.Gap(2), s.Padding(0, 0, sp2, 0)).Children(func() {
		ui.Text(groupTitle(g)).Style(objTitle, oneLine)
		small(strings.Join(line, " · "))
	})
	chosen, _ := p.item(g, vsel)
	for b, title := range []string{L.BkToday(), L.BkThisWeek(), L.BkEarlier()} {
		var its []backup.Item
		for _, it := range g.Items {
			if bucket(it.Time) == b {
				its = append(its, it)
			}
		}
		if len(its) == 0 {
			continue
		}
		ui.Text(strings.ToUpper(title)).Style(eyebrow, s.Padding(sp2, 0, 0, 0))
		ui.Column().Style(tableBox).Children(func() {
			for _, it := range its {
				a.versionRow(it, itemKey(it) == itemKey(chosen))
			}
		})
	}
	small(L.BkTimelineHint())
}

// versionRow is a version on the timeline; right-click checks or
// deletes it.
func (a *App) versionRow(it backup.Item, on bool) {
	p := &a.bk
	key := itemKey(it)
	ui.ButtonBase().Label(whenText(it.Time)).OnClick(func() {
		p.vsel.Set(key)
		p.restoreAs.Set("")
	}).ContextMenu(func(m *ui.Menu) {
		m.Item(L.BkVerify()).OnClick(func() { p.vsel.Set(key); a.verifyItem(it) })
		m.Item(L.BkRestoreDots()).OnClick(func() { p.vsel.Set(key) })
		m.Separator()
		m.Item(L.Delete() + "…").Danger().Disabled(!a.canDelete(it)).OnClick(func() { a.deleteVersion(it) })
	}).Style(tableRow, s.When(on, s.Background(colAccentTint), s.Hover(s.Background(colAccentTint)))).Children(func() {
		ui.Text(whenText(it.Time)).Style(textBold, s.Width(130), s.NoShrink(true), oneLine)
		ui.Row().Style(rowGap, grow).Children(func() {
			small(versionKind(it))
			if !it.Consistent && it.Source.Kind != "" {
				pill(L.BkInconsistent(), toneWarn)
			}
			if it.Note == backup.NoteEncrypted {
				pill(L.BkLocked(), toneWarn)
			}
		})
		small(versionSize(it)).Style(s.Width(90), s.TextAlign(s.End))
		cell(90, func() {
			switch v := p.verified[itemKey(it)]; v {
			case "":
				small("—")
			case "ok":
				stateLine(L.BkCheckOK(), toneGood)
			default:
				stateLine(L.BkCheckBad(), toneBad).Tooltip(v)
			}
		})
	})
}

// restoreWay is one way to restore a version: its title, a line on what
// it does, and whether it replaces something.
type restoreWay struct {
	id, title, about string
	danger           bool
	open             func()
}

// restoreWays lists how a version can be restored.
func (a *App) restoreWays(it backup.Item) []restoreWay {
	var ws []restoreWay
	name := it.Source.Name
	switch it.Source.Kind {
	case backup.SourceCompose:
		m, done := a.projectManifest(it)
		if !done {
			return nil
		}
		ws = append(ws, restoreWay{"project", L.BkWayProject(), L.BkWayProjectAbout(name), true, func() { a.openRestore(it, "project", "", "") }})
		if m != nil && len(m.Volumes) > 0 {
			ws = append(ws, restoreWay{"one-volume", L.BkWayOneVolume(), L.BkWayOneVolumeAbout(), false, func() {
				a.openRestore(it, "project", "", m.Volumes[0].Name)
			}})
		}
	case backup.SourceVolume:
		ws = append(ws, restoreWay{"volume", L.BkWayNewVolume(), L.BkWayNewVolumeAbout(), false, func() { a.openRestore(it, "volume", "", "") }})
		if name != "" {
			ws = append(ws, restoreWay{"over-volume", L.BkRestoreOver(name), L.BkWayOverAbout(), true, func() { a.openRestore(it, "over-volume", name, "") }})
		}
	default:
		ws = append(ws, restoreWay{"distro", L.BkRestoreNewDistro(), L.BkWayNewDistroAbout(), false, func() { a.openRestore(it, "distro", "", "") }})
		if it.Kind != backup.KindVHDX {
			ws = append(ws, restoreWay{"files", L.BkRestoreFiles(), L.BkRestoreFilesHelp(), false, func() { a.openRestore(it, "files", "", "") }})
		}
		if it.Source.Kind == backup.SourceDistro && name != "" {
			ws = append(ws, restoreWay{"over-distro", L.BkRestoreOver(name), L.BkWayOverAbout(), true, func() { a.openRestore(it, "over-distro", name, "") }})
		} else if it.Kind != backup.KindVHDX && it.Source.Kind == backup.SourceUnknown {
			ws = append(ws, restoreWay{"volume", L.BkWayNewVolume(), L.BkWayNewVolumeAbout(), false, func() { a.openRestore(it, "volume", "", "") }})
		}
	}
	return ws
}

// restoreAside is the chosen version: what it holds, the ways to restore
// it, and Restore….
func (a *App) restoreAside(it backup.Item) {
	p := &a.bk
	card(L.BkRestoreAt(whenText(it.Time)), nil, func() {
		if it.Note == backup.NoteEncrypted {
			callout(toneWarn, iconLock, L.BkNoteEncrypted(), nil)
			button(iconLock, L.BkUnlock(), true, func() { a.openRestore(it, "unlock", "", "") })
			return
		}
		if it.Note != "" {
			callout(toneWarn, iconInfo, noteText(it.Note), nil)
		}
		a.versionContents(it)
		ws := a.restoreWays(it)
		if ws == nil {
			spinnerLine(L.Loading())
			return
		}
		ui.Text(strings.ToUpper(L.BkStepRestoreAs())).Style(eyebrow, s.Padding(sp2, 0, 0, 0))
		way := func() restoreWay {
			for _, w := range ws {
				if w.id == p.restoreAs.Get() {
					return w
				}
			}
			return ws[0]
		}
		for _, w := range ws {
			ui.ButtonBase().Label(w.title).OnClick(func() { p.restoreAs.Set(w.id) }).Style(fill, s.Direction(s.Vertical), s.Align(s.Start), s.Gap(2), s.Padding(10, sp3), s.Radius(radiusCard),
				s.BorderWidth(1), s.Gap(2), s.Dynamic(func() s.Attr {
					if way().id == w.id {
						return s.Of(s.BorderColor(colAccent), s.Background(colAccentTint))
					}
					return s.Of(s.BorderColor(colBorder), s.Hover(s.Background(colHover)))
				})).Children(func() {
				ui.Text(w.title).Style(textBold, s.FontSize(sizeSmall), s.When(w.danger, s.TextColor(colDanger)))
				small(w.about)
			})
		}
		ui.Row().Style(fill, s.Gap(sp2), s.Padding(sp2, 0, 0, 0)).Children(func() {
			ui.Button(L.BkVerify()).OnClick(func() { a.verifyItem(it) })
			ui.Spacer()
			ui.PrimaryButton(L.BkRestoreDots()).OnClick(func() { way().open() })
		})
		small(it.Path).Style(oneLine).Tooltip(it.Path)
	})
}

// versionContents lists what a version holds: a project's files,
// folders and volumes, or the one source.
func (a *App) versionContents(it backup.Item) {
	ui.Column().Style(fill).Dividers(s.Rule{Width: 1, Color: colLine}).Children(func() {
		line := func(icon *ui.SVG, name, size string) {
			ui.Row().Style(rowGap, fill, s.Padding(6, 0)).Children(func() {
				ui.Icon(icon).Style(sq(15), s.TextColor(colMuted))
				ui.Text(name).Style(grow, oneLine, s.FontSize(sizeSmall)).Tooltip(name)
				small(size)
			})
		}
		if it.Source.Kind != backup.SourceCompose {
			icon := iconWSL
			if it.Source.Kind == backup.SourceVolume {
				icon = iconDatabase
			}
			line(icon, groupTitle(backup.Group{Source: it.Source, Items: []backup.Item{it}}), versionSize(it))
			return
		}
		m, done := a.projectManifest(it)
		switch {
		case !done:
			spinnerLine(L.Loading())
		case m == nil:
			small(L.BkProjectV1())
		default:
			line(iconFile, strings.Join(m.Files, ", "), "")
			for _, v := range m.Volumes {
				line(iconDatabase, L.DataVolume()+" "+v.Name, "")
			}
			for _, f := range m.Folders {
				name := f.Source
				if f.Relative != "" {
					name = "./" + f.Relative
				}
				line(iconFolder, L.DataFolder()+" "+name, "")
			}
		}
		if m != nil && len(m.External) > 0 {
			small(L.BkProjectExternal(strings.Join(m.External, ", ")))
		}
	})
}

// sourceBackups is a source's latest versions inside another page (a
// distribution's Backups tab, a volume's detail), with Back up now.
func (a *App) sourceBackups(kind, name string, onBackup func()) {
	a.ensureCatalog()
	ui.Dynamic(func() {
		a.rev.Get()
		g, ok := a.bk.group(kind + "\x00" + name)
		ui.Row().Style(rowGap, fill).Children(func() {
			n := 0
			if ok {
				n = len(g.Items)
			}
			small(L.BkVersionsN(n)).Style(grow)
			if onBackup != nil {
				button(iconArchive, L.WSLBackupNow(), false, onBackup)
			}
		})
		if !ok {
			if a.bk.loaded {
				small(L.BkNever())
			} else {
				spinnerLine(L.Loading())
			}
			return
		}
		ui.Column().Style(fill).Dividers(s.Rule{Width: 1, Color: colLine}).Children(func() {
			for i, it := range g.Items {
				if i == 5 {
					break
				}
				ui.Row().Style(rowGap, fill, s.Padding(sp2, 0), s.Gap(sp3)).Children(func() {
					ui.Text(whenText(it.Time)).Style(textBold, s.FontSize(sizeSmall), s.Width(120), s.NoShrink(true))
					small(a.planName(it.Plan)+" · "+strings.ToLower(versionKind(it))).Style(grow, oneLine)
					small(versionSize(it))
					link(L.BkRestoreDots(), func() {
						a.showBackupsOf(kind, name)
						a.bk.vsel.Set(itemKey(it))
					})
				})
			}
		})
		if len(g.Items) > 5 {
			link(L.BkSeeAll(len(g.Items)), func() { a.showBackupsOf(kind, name) })
		}
	})
}

// plansView is the agent banner, the plan cards and the chosen plan.
func (a *App) plansView() {
	p := &a.bk
	body(false, func() {
		ui.Dynamic(func() {
			a.rev.Get()
			if a.settings.agentChecked && !a.settings.agentInstalled {
				callout(toneWarn, iconAlert, L.BkAgentMissing(), func() {
					ui.Button(L.SetInstallAgent()).OnClick(a.installAgent)
				})
			}
			if len(p.plans) == 0 {
				emptyState(iconHistory, L.DashNoPlans(), L.BkPlansHelp(), func() {
					button(iconPlus, L.BkNewPlanDots(), true, func() { a.editPlan(nil) })
				})
				return
			}
			ui.Row().Style(fill, growY, s.MinHeight(0), s.Gap(sp5), s.Align(s.Stretch)).Children(func() {
				ui.ScrollView().Style(s.Width(masterWidth+40), s.NoShrink(true), s.Gap(sp3)).Children(func() {
					for _, pl := range p.plans {
						a.planCard(pl)
					}
					ui.ButtonBase().Label(L.BkNewPlan()).OnClick(func() { a.editPlan(nil) }).Style(fill, s.Padding(sp3), s.Radius(radiusCard),
						s.BorderWidth(1), s.BorderColor(colBorder), s.Justify(s.Center), s.Direction(s.Horizontal), s.Gap(6),
						s.TextColor(colMuted2), s.Hover(s.Background(colHover))).Children(func() {
						ui.Icon(iconPlus).Style(sq(14))
						ui.Text(L.BkNewPlan()).Style(s.FontSize(sizeSmall))
					})
				})
				ui.ScrollView().Style(grow, s.Gap(sp4)).Children(func() {
					ui.DynamicOn(p.psel.Get, func(id string) {
						if pl, ok := p.findPlan(id); ok {
							a.planDetail(pl)
						}
					})
				})
			})
		})
	})
}

// runTone colors a run by its result.
func runTone(r scheduler.Record) tone {
	switch {
	case r.Result == "ok":
		return toneGood
	case strings.Contains(r.Result, "skipped"):
		return toneWarn
	}
	return toneBad
}

// planCard is a plan in the list: name and on/off, schedule, targets and
// its last runs as bars.
func (a *App) planCard(pl scheduler.Plan) {
	p := &a.bk
	ui.ButtonBase().Label(pl.Name).OnClick(func() { p.psel.Set(pl.ID) }).Style(cardLook, s.Gap(sp2), s.Dynamic(func() s.Attr {
		if p.psel.Get() == pl.ID {
			return s.Of(s.BorderColor(colAccent), s.Background(colAccentTint))
		}
		return s.Hover(s.BorderColor(colBorder), s.Background(colHover))
	})).Children(func() {
		ui.Row().Style(rowGap, fill).Children(func() {
			ui.Text(pl.Name).Style(heading, grow, oneLine)
			if pl.Enabled {
				pill(L.BkOn(), toneGood)
			} else {
				pill(L.BkPaused(), toneNeutral)
			}
		})
		small(scheduleText(pl.Schedule) + " · " + strings.ToLower(kindLabel(pl.Destination.Kind)))
		ui.Row().Style(rowGap, s.Gap(6), s.Wrap(true)).Children(func() {
			for _, t := range pl.Targets {
				switch t.Kind {
				case backup.SourceDistro:
					tile(distroTile("", t.Name), 18, nil, t.Name)
				case backup.SourceVolume:
					ui.Icon(iconDatabase).Style(sq(14), s.TextColor(colMuted))
				default:
					ui.Icon(iconLayers).Style(sq(14), s.TextColor(colMuted))
				}
				small(t.Name)
			}
		})
		hist := p.history[pl.ID]
		if len(hist) > 0 {
			ui.Row().Style(rowGap, s.Gap(sp2)).Children(func() {
				ui.Row().Style(s.Gap(3), s.Align(s.End)).Children(func() {
					for i := len(hist) - 1; i >= 0; i-- {
						ui.Box().Style(s.Size(runBarW, s.Length(runBarH)), s.Radius(2), s.Background(toneDot(runTone(hist[i]))))
					}
				})
				small(L.BkLastRuns(len(hist)))
			})
		}
	})
}

// planDetail is the chosen plan: its commands, what it does in words,
// and its recent runs.
func (a *App) planDetail(pl scheduler.Plan) {
	p := &a.bk
	st := p.states[pl.ID]
	next := L.BkNotScheduled()
	if pl.Enabled && !st.NextRun.IsZero() {
		next = L.BkNextRun(whenText(st.NextRun), untilText(st.NextRun))
	}
	hero(func() { tile(tileNeutral, tileLarge, iconHistory, "") }, pl.Name, nil, next, func() {
		ui.Button(L.Edit()).OnClick(func() { a.editPlan(&pl) })
		moreButton(func(m *ui.Menu) {
			if pl.Enabled {
				m.Item(L.BkPause()).OnClick(func() { a.setPlanEnabled(pl, false) })
			} else {
				m.Item(L.BkResume()).OnClick(func() { a.setPlanEnabled(pl, true) })
			}
			m.Separator()
			m.Item(L.Delete() + "…").Danger().OnClick(func() { a.deletePlan(pl) })
		})
		button(iconPlay, L.BkRunNow(), true, func() { a.runPlanNow(pl) })
	})
	card("", nil, func() {
		var targets []string
		for _, t := range pl.Targets {
			targets = append(targets, targetTitle(t))
		}
		kvText(L.BkWhen(), scheduleText(pl.Schedule))
		kvText(L.BkWhat(), strings.Join(targets, ", "))
		how := kindLabel(pl.Destination.Kind)
		if pl.Live {
			how += " · " + L.BkLive()
		} else {
			how += " · " + L.BkStopFirst()
		}
		kvText(L.BkHow(), how)
		kv(L.BkWhere(), func() {
			ui.Row().Style(rowGap).Children(func() {
				ui.Text(pl.Destination.Path).Style(mono, s.FontSize(sizeSmall)).Selectable()
				link(L.Open(), func() { a.host.OpenPath(pl.Destination.Path) })
			})
		})
		r := pl.Retention
		kvText(L.BkKeep(), L.BkRetentionText(r.KeepLast, r.KeepDaily, r.KeepWeekly, r.KeepMonthly))
		small(L.BkRunsClosed())
	})
	card(L.BkRecentRuns(), nil, func() {
		hist := p.history[pl.ID]
		if len(hist) == 0 {
			small(L.BkNoHistory())
		}
		ui.Column().Style(fill).Dividers(s.Rule{Width: 1, Color: colLine}).Children(func() {
			for _, r := range hist {
				ui.Row().Style(rowGap, fill, s.Padding(sp2, 0), s.Gap(sp3)).Children(func() {
					dot(runTone(r))
					ui.Text(whenText(r.Start)).Style(textBold, s.FontSize(sizeSmall), s.Width(110), s.NoShrink(true))
					text := L.BkHistoryOK(len(r.Items), len(r.Expired))
					if r.Result != "ok" {
						text = friendlyError(errors.New(r.Result))
					}
					ui.Text(text).Style(grow, s.FontSize(sizeSmall), oneLine).Tooltip(text)
					if !r.End.IsZero() {
						small(durationText(r.End.Sub(r.Start)))
					}
				})
			}
		})
	})
}

// untilText is how long until t, roughly: "in 11 h", "in 25 min".
func untilText(t time.Time) string {
	d := time.Until(t)
	switch {
	case d < time.Minute:
		return L.InMinutes(1)
	case d < time.Hour:
		return L.InMinutes(int(d.Minutes()))
	case d < 48*time.Hour:
		return L.InHours(int(d.Hours()))
	}
	return L.InDays(int(d.Hours() / 24))
}

// durationText is a run's length: "48 s", "3 min".
func durationText(d time.Duration) string {
	if d < time.Minute {
		return L.Seconds(int(d.Seconds()))
	}
	return L.Minutes(int(d.Minutes()))
}

// backupDialogs is the restore or plan dialog.
func (a *App) backupDialogs() {
	p := &a.bk
	ui.Dialog(p.open, func(panel ui.Element) {
		switch p.dlg {
		case "restore":
			a.restoreDialog(panel)
		case "plan":
			a.planDialog(panel)
		}
	})
}

// restoreDialog asks what the chosen way of restoring needs.
func (a *App) restoreDialog(panel ui.Element) {
	p := &a.bk
	in := &p.rin
	it := in.item
	closeIt := func() { p.open.Set(false) }
	run := func() { closeIt(); a.restoreItem(it, in.job()) }
	switch in.mode {
	case "distro":
		dialogFrame(panel, L.BkRestoreNewDistro(), whenText(it.Time), func() {
			field(L.ColName(), func() { ui.TextInput(in.name).Label(L.ColName()).Style(fill).AutoFocus() })
			a.pathField(L.WSLLocation(), in.location, true)
		}, closeIt, L.BkRestore(), func() bool { return validDistroName(in.name.Get()) && in.location.Get() != "" }, run)
	case "files":
		dialogFrame(panel, L.BkRestoreFiles(), L.BkRestoreFilesHelp(), func() {
			var names []string
			for _, d := range a.wsl.distros {
				names = append(names, d.Name)
			}
			field(L.WSLDistribution(), func() { ui.Select(in.name, names).Label(L.WSLDistribution()).Style(fill) })
			field(L.BkOnlyPath(), func() { ui.TextInput(in.prefix).Placeholder("home/user/project").Label(L.BkOnlyPath()).Style(fill) })
			field(L.BkIntoFolder(), func() { ui.TextInput(in.dir).Label(L.BkIntoFolder()).Style(fill) })
		}, closeIt, L.BkRestore(), func() bool { return in.name.Get() != "" && strings.HasPrefix(in.dir.Get(), "/") }, run)
	case "volume":
		dialogFrame(panel, L.BkRestoreNewVolume(), whenText(it.Time), func() {
			field(L.ColName(), func() { ui.TextInput(in.name).Label(L.ColName()).Style(fill).AutoFocus() })
		}, closeIt, L.BkRestore(), func() bool { return strings.TrimSpace(in.name.Get()) != "" }, run)
	case "over-distro", "over-volume":
		name := in.name.Peek()
		dialogFrame(panel, L.BkRestoreOver(name), "", func() {
			callout(toneWarn, iconAlert, L.BkRestoreOverMessage(), nil)
			field(L.ConfirmTypeName(name), func() { ui.TextInput(in.confirm).Placeholder(name).Label(L.ConfirmTypeName(name)).Style(fill) })
		}, closeIt, L.BkRestore(), func() bool { return in.confirm.Get() == name }, run)
	case "unlock":
		dialogFrame(panel, L.BkUnlock(), in.dir.Peek(), func() {
			field(L.BkPassword(), func() { ui.TextInput(in.password).Password(true).AutoFocus().Label(L.BkPassword()).Style(fill) })
		}, closeIt, L.BkUnlock(), func() bool { return in.password.Get() != "" }, func() {
			closeIt()
			dir, pw := in.dir.Peek(), in.password.Peek()
			in.password.Set("")
			a.async(func(ctx context.Context) func() {
				err := checkRepoPassword(dir, pw)
				if err == nil {
					a.k.RememberPassword(dir, pw)
				}
				return func() {
					if err != nil {
						a.notify(L.BkWrongPassword(), true)
						return
					}
					a.bk.loaded = false
					a.loadCatalog()
				}
			})
		})
	case "project":
		exists := func(name string) bool {
			a.rev.Get()
			for _, v := range a.vol.list {
				if v.Name == name {
					return true
				}
			}
			return false
		}
		dialogFrame(panel, L.BkRestoreProjectTitle(it.Source.Name), L.BkRestoreProjectHelp(), func() {
			ui.ScrollView().Style(fill, s.MaxHeight(440), s.Gap(sp3)).Children(func() {
				a.pathField(L.BkFilesInto(), in.dir, true)
				small(L.BkFilesIntoHelp())
				for _, v := range in.vols {
					ui.Checkbox(v.on, L.BkRestoreVolumeCheck(v.from))
					ui.Show(v.on, func() {
						ui.Column().Style(fill, s.Gap(6), s.Padding(0, 0, 0, 28)).Children(func() {
							field(L.BkVolumeInto(), func() { ui.TextInput(v.into).Label(L.BkVolumeInto()).Style(fill) })
							ui.Show(func() bool { return exists(strings.TrimSpace(v.into.Get())) }, func() {
								ui.Text(func() string { return L.BkVolumeExists(strings.TrimSpace(v.into.Get())) }).Style(s.TextColor(colWarnInk), s.FontSize(sizeSmall))
								ui.TextInput(v.confirm).Placeholder(L.BkTypeVolume()).Label(L.BkTypeVolume()).Style(fill)
							})
						})
					})
				}
			})
		}, closeIt, L.BkRestore(), func() bool {
			some := strings.TrimSpace(in.dir.Get()) != ""
			for _, v := range in.vols {
				if !v.on.Get() {
					continue
				}
				into := strings.TrimSpace(v.into.Get())
				if into == "" || (exists(into) && v.confirm.Get() != into) {
					return false
				}
				some = true
			}
			return some
		}, run)
	}
}

// labelSelect is a drop-down of values shown by their labels.
func labelSelect(val *ui.Signal[string], values []string, label func(string) string, name string) ui.Element {
	labels := make([]string, len(values))
	for i, v := range values {
		labels[i] = label(v)
	}
	shown := ui.NewSignal(label(val.Peek()))
	ui.Watch(shown.Get, func(l, _ string) {
		for i, v := range labels {
			if v == l {
				val.Set(values[i])
			}
		}
	})
	return ui.Select(shown, labels).Label(name)
}

// planDialog is the plan editor.
func (a *App) planDialog(panel ui.Element) {
	in := a.bk.plan
	if in == nil {
		return
	}
	closeIt := func() { a.bk.open.Set(false) }
	title := L.BkNewPlan()
	if in.p.Name != "" {
		title = in.p.Name
	}
	dialogFrame(panel, title, "", func() {
		panel.Style(s.Width(dialogWidth + 80))
		ui.ScrollView().Style(fill, s.MaxHeight(520), s.Gap(sp4)).Children(func() {
			field(L.ColName(), func() { ui.TextInput(in.name).Label(L.ColName()).Style(fill) })
			field(L.BkTargets(), func() {
				ui.Dynamic(func() {
					a.rev.Get()
					if in.options == nil {
						spinnerLine(L.Loading())
						return
					}
					for _, o := range in.options {
						ui.Checkbox(in.targets[o], targetTitle(o))
						switch {
						case o.Kind == backup.SourceVolume && in.volProject[o.Name] != "":
							proj := scheduler.Target{Kind: backup.SourceCompose, Name: in.volProject[o.Name]}
							ui.Show(func() bool { return in.chosen(proj) }, func() {
								small(L.BkInProject(proj.Name)).Style(s.Padding(0, 0, 0, 28))
							})
						case o.Kind == backup.SourceCompose && len(in.external[o.Name]) > 0:
							ui.Show(func() bool { return in.chosen(o) }, func() {
								ui.Text(L.BkProjectExternal(strings.Join(in.external[o.Name], ", "))).Style(s.FontSize(sizeSmall), s.TextColor(colWarnInk), s.Padding(0, 0, 0, 28))
							})
						}
					}
				})
			})
			field(L.BkKind(), func() {
				labelSelect(in.kind, []string{string(backup.KindRepo), string(backup.KindArchive), string(backup.KindFolder)},
					func(v string) string { return kindLabel(backup.Kind(v)) }, L.BkKind()).Style(s.Width(240))
				small(L.BkKindHelp())
			})
			ui.Show(func() bool { return in.kind.Get() == string(backup.KindArchive) }, func() {
				field(L.BkCompression(), func() {
					labelSelect(in.compression, []string{string(backup.CompressZstd), string(backup.CompressGzip), string(backup.CompressNone)},
						compressionLabel, L.BkCompression()).Style(s.Width(240))
				})
			})
			a.pathField(L.BkDestination(), in.dest, true)
			ui.Show(func() bool { return in.kind.Get() == string(backup.KindRepo) }, func() {
				field(L.BkEncrypt(), func() {
					ui.Checkbox(in.encrypt, L.BkEncryptOption())
					small(L.BkEncryptHelp())
					ui.Show(in.encrypt, func() {
						ui.TextInput(in.pw1).Password(true).Placeholder(L.BkPassword()).Label(L.BkPassword()).Style(fill)
						ui.TextInput(in.pw2).Password(true).Placeholder(L.BkPasswordAgain()).Label(L.BkPasswordAgain()).Style(fill)
					})
				})
			})
			field(L.BkSchedule(), func() {
				ui.Row().Style(rowGap, s.Gap(sp2), s.Wrap(true)).Children(func() {
					labelSelect(in.every, []string{string(scheduler.Daily), string(scheduler.Weekly), string(scheduler.Monthly), string(scheduler.Hourly), string(scheduler.Manual)},
						everyLabel, L.BkSchedule())
					ui.Show(func() bool { return in.every.Get() == string(scheduler.Weekly) }, func() {
						ui.Select(in.weekday, []string{L.Mon(), L.Tue(), L.Wed(), L.Thu(), L.Fri(), L.Sat(), L.Sun()}).Label(L.BkWeekday())
					})
					ui.Show(func() bool { return in.every.Get() == string(scheduler.Monthly) }, func() {
						ui.Select(in.day, numbers(1, 28, 1)).Label(L.BkDay())
					})
					ui.Show(func() bool {
						e := in.every.Get()
						return e != string(scheduler.Manual) && e != string(scheduler.Hourly)
					}, func() {
						small(L.BkAt())
						ui.Select(in.hour, numbers(0, 23, 1)).Label(L.BkHour()).Style(s.MinWidth(80))
						ui.Text(":")
					})
					ui.Show(func() bool { return in.every.Get() == string(scheduler.Hourly) }, func() { small(L.BkAtMinute()) })
					ui.Show(func() bool { return in.every.Get() != string(scheduler.Manual) }, func() {
						ui.Select(in.minute, numbers(0, 55, 5)).Label(L.BkMinute()).Style(s.MinWidth(80))
					})
				})
			})
			field(L.BkRetention(), func() {
				small(L.BkRetentionHelp())
				ui.Box().Style(fill, s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(sp2)).Children(func() {
					for _, k := range []struct {
						v     *ui.Signal[string]
						label string
					}{{in.keepLast, L.BkKeepLast()}, {in.keepDaily, L.BkKeepDaily()}, {in.keepWeekly, L.BkKeepWeekly()}, {in.keepMonthly, L.BkKeepMonthly()}} {
						ui.Column().Style(s.Gap(4)).Children(func() {
							small(k.label)
							ui.TextInput(k.v).Label(k.label).Style(fill)
						})
					}
				})
			})
			field(L.BkRetries(), func() {
				ui.TextInput(in.retries).Label(L.BkRetries()).Style(s.Width(90))
				small(L.BkRetriesHelp())
			})
			field(L.BkConsistency(), func() {
				ui.Checkbox(in.live, L.BkLiveOption())
				small(L.BkLiveHelp())
			})
			field(L.BkNotify(), func() {
				ui.Checkbox(in.notify, L.BkNotifyFail())
				ui.Checkbox(in.notifyOK, L.BkNotifyOK())
			})
			field(L.BkEnabled(), func() {
				ui.Switch(in.enabled, L.BkEnabled())
				small(L.BkEnabledHelp())
			})
		})
		ui.Text(func() string {
			if _, err := in.buildPlan(); err != nil {
				return friendlyError(err)
			}
			return ""
		}).Style(s.TextColor(colDanger), s.FontSize(sizeSmall))
	}, closeIt, L.Save(), func() bool { _, err := in.buildPlan(); return err == nil }, func() {
		closeIt()
		a.savePlan(in)
	})
}
