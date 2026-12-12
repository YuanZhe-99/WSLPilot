package gui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/YuanZhe-99/WSLPilot/internal/configdoc"
	"github.com/YuanZhe-99/WSLPilot/internal/core"
	"github.com/YuanZhe-99/WSLPilot/internal/jobs"
	"github.com/YuanZhe-99/WSLPilot/internal/scheduler"
	"github.com/YuanZhe-99/WSLPilot/internal/volume"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// Prefs are WSLPilot's preferences (shared with the agent through core).
type Prefs = core.Prefs

// The Settings sheet's layout.
const (
	sheetX      float32 = 48 // from the window's sides
	sheetY      float32 = 36 // from its top and bottom
	sheetNavRow float32 = 34 // a section in its navigation
)

// settingsSection is a section of the Settings sheet.
type settingsSection int

// Sections.
const (
	setGeneral settingsSection = iota
	setBackups
	setContainers
	setAbout
)

// settingsItem is a section in the sheet's navigation.
type settingsItem struct {
	sec   settingsSection
	icon  *ui.SVG
	label string
}

// settingsGroup is a group of the sheet's sections.
type settingsGroup struct {
	title string
	items []settingsItem
}

// settingsGroups are the sheet's sections: the app's preferences, this
// computer, and the app itself.
func settingsGroups() []settingsGroup {
	return []settingsGroup{
		{L.SetGroupPreferences(), []settingsItem{{setGeneral, iconSliders, L.SetGeneral()}}},
		{L.SetGroupComputer(), []settingsItem{
			{setBackups, iconHistory, L.SetBackupsAgent()},
			{setContainers, iconBox, L.SetWSLc()},
		}},
		{L.AppName(), []settingsItem{{setAbout, iconInfo, L.SetAboutUpdates()}}},
	}
}

// sectionName is a section's name in the navigation.
func sectionName(sec settingsSection) string {
	for _, g := range settingsGroups() {
		for _, it := range g.items {
			if it.sec == sec {
				return it.label
			}
		}
	}
	return ""
}

// settingsPage is the state of the Settings sheet's pages.
type settingsPage struct {
	loaded bool
	prefs  Prefs
	// dir is the backup folder, read by jobs on their goroutines.
	dir atomic.Value

	// The sheet's controls.
	theme       *ui.Signal[string] // the appearance, also the theme button's
	themeIdx    *ui.Signal[int]
	language    *ui.Signal[string]
	openAtLogin *ui.Signal[bool]
	loginTray   *ui.Signal[bool] // !prefs.LoginWindow
	closeIdx    *ui.Signal[int]
	backupDir   *ui.Signal[string]
	helperImage *ui.Signal[string]

	agentInstalled bool
	agentChecked   bool

	wslc   confForm
	moving *ui.Signal[bool]
	moveTo *ui.Signal[string]

	// focus is the title of the setting a search hit leads to, tinted for
	// focusTime.
	focus *ui.Signal[string]
}

// init makes the sheet's signals.
func (st *settingsPage) init() {
	st.theme, st.themeIdx, st.language = ui.NewSignal("system"), ui.NewSignal(0), ui.NewSignal("")
	st.openAtLogin, st.loginTray, st.closeIdx = ui.NewSignal(false), ui.NewSignal(true), ui.NewSignal(0)
	st.backupDir, st.helperImage = ui.NewSignal(""), ui.NewSignal("")
	st.moving, st.moveTo, st.focus = ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal("")
	st.wslc.init(configdoc.WSLcSettings, true)
	st.dir.Store("")
}

// openSettings opens the Settings sheet at a section.
// Notes: call it on the UI thread.
func (a *App) openSettings(sec settingsSection) {
	a.loadPrefs()
	st := &a.settings
	st.theme.Set(st.prefs.Theme)
	st.themeIdx.Set(max(slices.Index([]string{"system", "light", "dark"}, st.prefs.Theme), 0))
	st.language.Set(st.prefs.Language)
	st.loginTray.Set(!st.prefs.LoginWindow)
	st.closeIdx.Set(map[bool]int{false: 0, true: 1}[st.prefs.CloseQuits])
	st.backupDir.Set(st.prefs.BackupDir)
	st.helperImage.Set(st.prefs.HelperImage)
	if a.host != nil {
		st.openAtLogin.Set(a.host.OpenAtLogin())
	}
	a.upd.fromPrefs(st.prefs)
	a.settingsAt.Set(sec)
	st.focus.Set("")
	a.settingsQ.Set("")
	a.settingsOpen.Set(true)
	a.checkAgent()
}

// loadPrefs reads the preferences once.
func (a *App) loadPrefs() {
	st := &a.settings
	if st.loaded {
		return
	}
	st.loaded = true
	st.prefs = a.k.LoadPrefs()
	if st.prefs.Theme == "" {
		st.prefs.Theme = "system"
	}
	st.dir.Store(st.prefs.BackupDir)
}

// backupDir is where backups go: the folder in Settings, or "WSLPilot
// Backups" in the user's folder.
// Notes: safe on any goroutine.
func (a *App) backupDir() string {
	d, _ := a.settings.dir.Load().(string)
	if !a.settings.loaded {
		d = a.k.LoadPrefs().BackupDir
	}
	if d != "" {
		return d
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "WSLPilot Backups")
}

// checkAgent finds out whether the scheduled task is registered.
func (a *App) checkAgent() {
	a.async(func(ctx context.Context) func() {
		ok := scheduler.Installed(ctx)
		return func() { a.settings.agentInstalled, a.settings.agentChecked = ok, true }
	})
}

// installAgent registers the agent task.
func (a *App) installAgent() {
	a.async(func(ctx context.Context) func() {
		err := scheduler.Install(ctx, core.AgentPath())
		return func() {
			if err != nil {
				a.notify(friendlyError(err), true)
			} else {
				a.notify(L.SetAgentInstalled(), false)
			}
			a.checkAgent()
		}
	})
}

// savePrefs stores the preferences on a goroutine.
func (a *App) savePrefs() {
	prefs := a.settings.prefs
	a.settings.dir.Store(prefs.BackupDir)
	a.async(func(ctx context.Context) func() {
		err := a.k.SavePrefs(prefs)
		return func() {
			if err != nil {
				a.notify(friendlyError(err), true)
			}
		}
	})
}

// setTheme applies and remembers the appearance.
func (a *App) setTheme(mode string) {
	a.loadPrefs()
	a.settings.prefs.Theme = mode
	a.settings.theme.Set(mode)
	a.settings.themeIdx.Set(max(slices.Index([]string{"system", "light", "dark"}, mode), 0))
	if a.host != nil {
		a.host.SetTheme(mode)
	}
	a.savePrefs()
}

// themeLabel names an appearance.
func themeLabel(mode string) string {
	switch mode {
	case "light":
		return L.SetThemeLight()
	case "dark":
		return L.SetThemeDark()
	}
	return L.SetThemeSystem()
}

// settingsSheet is Settings: a sheet over the whole window, dimmed behind;
// its sections on the left under a search field, the chosen section
// beside them.
func (a *App) settingsSheet() {
	ui.DialogBase(a.settingsOpen, func(back, panel ui.Element) {
		back.Style(s.Background(colScrim), s.Padding(sheetY, sheetX))
		panel.Style(s.Width(s.Fill), s.Height(s.Fill), s.MaxWidth(1100), s.Direction(s.Horizontal), s.Radius(radiusSheet),
			s.Background(colPane), s.Overflow(s.Clip), s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: s.RGBA(0, 0, 0, 0.25)}))
		ui.Column().Style(s.Width(settingsNavW), s.NoShrink(true), s.Background(colInset), s.Padding(sp4, sp3), s.Gap(2),
			s.BorderWidth(0, 1, 0, 0), s.BorderColor(colBorder)).Children(func() {
			ui.Text(L.NavSettings()).Style(pageTitle, s.Padding(4, 8, sp3, 8))
			ui.TextInput(a.settingsQ).Search().Placeholder(L.SetSearch()).Label(L.SetSearch()).Style(fill, s.Margin(0, 0, sp2, 0))
			ui.ScrollView().Style(growY, s.Gap(2)).Children(func() {
				ui.DynamicOn(func() bool { return strings.TrimSpace(a.settingsQ.Get()) != "" }, func(searching bool) {
					if searching {
						a.settingsHitsView()
						return
					}
					a.settingsNav()
				})
			})
			ui.Column().Style(s.Gap(2), s.Padding(sp3), s.Radius(radiusCard), s.Background(colPane), s.BorderWidth(1),
				s.BorderColor(colBorder)).Children(func() {
				ui.Row().Style(rowGap).Children(func() {
					if appIcon != nil {
						ui.Image(appIcon).Style(sq(18))
					}
					ui.Text(L.AppName()).Style(textBold)
				})
				small(L.SetVersion(appVersion()))
			})
		})
		ui.Column().Style(grow, s.Height(s.Fill)).Children(func() {
			ui.Row().Style(fill, s.Justify(s.End), s.Padding(sp2, sp2, 0, 0)).Children(func() {
				iconButton(iconClose, L.Close(), func() { a.settingsOpen.Set(false) })
			})
			ui.ScrollView().Style(growY, s.Padding(0, sp6, sp6, sp6)).Children(func() {
				ui.DynamicOn(a.settingsAt.Get, func(sec settingsSection) {
					ui.Column().Style(fill, s.MaxWidth(720), s.Gap(sp5)).Children(func() {
						switch sec {
						case setBackups:
							a.backupsSettings()
						case setContainers:
							a.containersSettings()
						case setAbout:
							a.aboutSettings()
						default:
							a.generalSettings()
						}
					})
				})
			})
		})
	})
	a.moveDataDialog()
}

// settingsNav lists the sections by group; Backups and agent carries a
// warning dot while the agent is not installed.
func (a *App) settingsNav() {
	for _, g := range settingsGroups() {
		ui.Text(g.title).Style(eyebrow, s.Padding(sp3, 10, 4, 10))
		for _, it := range g.items {
			on := func() bool { return a.settingsAt.Get() == it.sec }
			ui.ButtonBase().Label(it.label).OnClick(func() { a.settingsAt.Set(it.sec); a.settings.focus.Set("") }).Style(navLook, s.Height(sheetNavRow), navOn).Selected(on).Children(func() {
				ui.Icon(it.icon).Style(sq(navIconSize), s.TextColor(colMuted))
				ui.Text(it.label).Style(grow, oneLine)
				if it.sec == setBackups {
					ui.Show(func() bool {
						a.rev.Get()
						return a.settings.agentChecked && !a.settings.agentInstalled
					}, func() { dot(toneWarn) })
				}
			})
		}
	}
}

// settingsHitsView lists the settings a search finds; a click goes to the
// section and tints the setting.
func (a *App) settingsHitsView() {
	ui.Dynamic(func() {
		hits := searchSettings(settingsHits(), a.settingsQ.Get())
		if len(hits) == 0 {
			small(L.SetSearchNone()).Style(s.Padding(10))
		}
		for _, h := range hits {
			ui.ButtonBase().Label(h.title).OnClick(func() {
				a.settingsAt.Set(h.sec)
				a.settingsQ.Set("")
				a.focusSetting(h.title)
			}).Style(s.Width(s.Fill), s.Radius(6), s.Padding(6, 10), s.Gap(2), s.Hover(s.Background(colHover))).Children(func() {
				ui.Text(h.title)
				small(sectionName(h.sec)).Style(oneLine)
			})
		}
	})
}

// focusSetting tints a setting for focusTime.
func (a *App) focusSetting(title string) {
	a.settings.focus.Set(title)
	if a.ui != nil {
		a.ui.After(focusTime, func() {
			if a.settings.focus.Peek() == title {
				a.settings.focus.Set("")
			}
		})
	}
}

// hit is a settingRow tint: accent while search leads to the setting.
func (a *App) hit(title string) func() tone {
	return func() tone {
		if a.settings.focus.Get() == title {
			return toneAccent
		}
		return toneNeutral
	}
}

// settingsHit is a setting search finds: its section, its title and the
// words that describe it.
type settingsHit struct {
	sec   settingsSection
	title string
	words string
}

// settingsHits are every setting search can find.
func settingsHits() []settingsHit {
	return []settingsHit{
		{setGeneral, L.SetTheme(), L.SetThemeHelp()},
		{setGeneral, L.SetLanguage(), L.SetLanguageHelp() + " English 简体中文 Language 语言"},
		{setGeneral, L.SetOpenAtLogin(), L.SetOpenAtLoginHelp()},
		{setGeneral, L.SetLoginTray(), L.SetLoginTrayHelp()},
		{setGeneral, L.SetCloseWindow(), L.SetCloseWindowHelp()},
		{setBackups, L.SetAgent(), L.SetAgentHelp()},
		{setBackups, L.SetBackupDir(), L.SetBackupDirHelp()},
		{setBackups, L.SetHelperImage(), L.SetHelperImageHelp()},
		{setContainers, L.SetWSLcFile(), L.CfgEffectSession()},
		{setContainers, L.SetMoveData(), L.SetMoveDataHelp()},
		{setContainers, L.SetRestartSession(), L.SetRestartSessionMessage()},
		{setAbout, L.SetUpdates(), L.SetUpdatesHelp()},
		{setAbout, L.SetCheckDaily(), L.SetCheckDailyHelp()},
		{setAbout, L.SetAutoInstall(), L.SetAutoInstallHelp()},
		{setAbout, L.SetLicenses(), L.SetLicensesHelp()},
		{setAbout, L.SetData(), L.SetDataHelp()},
	}
}

// searchSettings lists the settings whose title or words hold every word
// of the query (case-insensitive).
func searchSettings(all []settingsHit, q string) []settingsHit {
	words := strings.Fields(strings.ToLower(q))
	var res []settingsHit
	for _, h := range all {
		text := strings.ToLower(h.title + " " + h.words)
		ok := true
		for _, w := range words {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			res = append(res, h)
		}
	}
	return res
}

// generalSettings: appearance, language, sign-in and the close button.
func (a *App) generalSettings() {
	st := &a.settings
	pageIntro(L.SetGeneral(), L.SetGeneralAbout())
	rowGroup(L.SetGroupLook(), func() {
		settingRow(iconSunMoon, L.SetTheme(), L.SetThemeHelp(), a.hit(L.SetTheme()), func() {
			segChoice(st.themeIdx, L.SetTheme(), L.SetThemeSystem(), L.SetThemeLight(), L.SetThemeDark()).OnChange(func() {
				a.setTheme([]string{"system", "light", "dark"}[st.themeIdx.Peek()])
			})
		})
		settingRow(iconGlobe, L.SetLanguage(), L.SetLanguageHelp(), a.hit(L.SetLanguage()), func() {
			tags := []string{"", "en", "zh-Hans"}
			labels := make([]string, len(tags))
			for i, t := range tags {
				labels[i] = languageLabel(t)
			}
			sel := ui.NewSignal(labels[max(slices.Index(tags, st.language.Peek()), 0)])
			ui.Select(sel, labels).Label(L.SetLanguage()).Style(s.Width(170)).OnChange(func() {
				st.prefs.Language = tags[max(slices.Index(labels, sel.Peek()), 0)]
				st.language.Set(st.prefs.Language)
				a.host.SetLanguage(st.prefs.Language)
				a.savePrefs()
			})
		})
	})
	rowGroup(L.SetGroupStartClose(), func() {
		settingRow(iconPower, L.SetOpenAtLogin(), L.SetOpenAtLoginHelp(), a.hit(L.SetOpenAtLogin()), func() {
			ui.Switch(st.openAtLogin, "").Label(L.SetOpenAtLogin()).OnChange(func() {
				if err := a.host.SetOpenAtLogin(st.openAtLogin.Peek()); err != nil {
					a.notify(friendlyError(err), true)
				}
			})
		})
		settingRow(iconTray, L.SetLoginTray(), L.SetLoginTrayHelp(), a.hit(L.SetLoginTray()), func() {
			ui.Switch(st.loginTray, "").Label(L.SetLoginTray()).Disabled(func() bool { return !st.openAtLogin.Get() }).OnChange(func() {
				st.prefs.LoginWindow = !st.loginTray.Peek()
				a.savePrefs()
			})
		})
		settingRow(iconWindow, L.SetCloseWindow(), L.SetCloseWindowHelp(), a.hit(L.SetCloseWindow()), func() {
			segChoice(st.closeIdx, L.SetCloseWindow(), L.SetCloseToTray(), L.SetCloseQuit()).OnChange(func() {
				st.prefs.CloseQuits = st.closeIdx.Peek() == 1
				a.savePrefs()
			})
		})
	})
}

// backupsSettings: the background agent, the backup folder, the helper
// image.
func (a *App) backupsSettings() {
	st := &a.settings
	pageIntro(L.SetBackupsAgent(), L.SetBackupsAbout())
	rowGroup(L.SetAgent(), func() {
		ui.Dynamic(func() {
			a.rev.Get()
			about, k := L.SetAgentHelp(), toneNeutral
			if st.agentChecked && !st.agentInstalled {
				about, k = L.BkAgentMissing(), toneWarn
			}
			settingRow(iconClock, L.SetAgent(), about, func() tone {
				if t := a.hit(L.SetAgent())(); t != toneNeutral {
					return t
				}
				return k
			}, func() {
				switch {
				case !st.agentChecked:
					ui.Spinner()
				case st.agentInstalled:
					pill(L.SetAgentOn(), toneGood)
					ui.Button(L.SetUninstallAgent()).OnClick(func() {
						a.async(func(ctx context.Context) func() {
							scheduler.Uninstall(ctx)
							return a.checkAgent
						})
					})
				default:
					ui.PrimaryButton(L.SetInstallAgent()).OnClick(a.installAgent)
				}
			})
		})
	})
	rowGroup(L.SetGroupStorage(), func() {
		settingRow(iconFolder, L.SetBackupDir(), L.SetBackupDirHelp(), a.hit(L.SetBackupDir()), nil)
		settingBlock(func() {
			ui.TextInput(st.backupDir).Placeholder(filepath.Join(os.Getenv("USERPROFILE"), "WSLPilot Backups")).Label(L.SetBackupDir()).Style(grow)
			a.browse(L.SetBackupDir(), st.backupDir, true)
			ui.Button(L.Save()).Disabled(func() bool { return strings.TrimSpace(st.backupDir.Get()) == st.prefs.BackupDir }).OnClick(func() {
				st.prefs.BackupDir = strings.TrimSpace(st.backupDir.Peek())
				a.savePrefs()
				a.bk.loaded = false
				a.changed()
			})
		})
		settingRow(iconImage, L.SetHelperImage(), L.SetHelperImageHelp(), a.hit(L.SetHelperImage()), nil)
		settingBlock(func() {
			ui.TextInput(st.helperImage).Placeholder(volume.DefaultHelperImage).Label(L.SetHelperImage()).Style(grow)
			ui.Button(L.Save()).Disabled(func() bool { return strings.TrimSpace(st.helperImage.Get()) == st.prefs.HelperImage }).OnClick(func() {
				st.prefs.HelperImage = strings.TrimSpace(st.helperImage.Peek())
				a.k.ApplyPrefs(st.prefs)
				a.savePrefs()
				a.changed()
			})
		})
	})
}

// wslcSettingsPath is WSL Containers' settings.yaml.
func (a *App) wslcSettingsPath() string {
	if a.report != nil && a.report.WSLc.Client.SettingsFile != "" {
		return a.report.WSLc.Client.SettingsFile
	}
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "wslc", "settings.yaml")
}

// containersSettings: moving the data, restarting the session, and the
// settings.yaml form.
func (a *App) containersSettings() {
	f := &a.settings.wslc
	path := a.wslcSettingsPath()
	f.source = confSource{
		path: path,
		read: func(ctx context.Context) (configdoc.Snapshot, error) { return configdoc.ReadFile(path) },
		save: func(ctx context.Context, text string) error {
			_, err := f.snap.Save(text)
			return err
		},
		effect: L.CfgEffectSession(),
	}
	pageIntro(L.SetWSLc(), L.SetWSLcAbout())
	rowGroup(L.SetGroupData(), func() {
		settingRow(iconHardDrive, L.SetMoveData(), L.SetMoveDataHelp(), a.hit(L.SetMoveData()), func() {
			ui.Button(L.SetMoveData()).OnClick(func() { a.settings.moveTo.Set(""); a.settings.moving.Set(true) })
		})
		settingRow(iconRestart, L.SetRestartSession(), L.SetRestartSessionMessage(), a.hit(L.SetRestartSession()), func() {
			ui.Button(L.SetRestartSession()).OnClick(func() {
				a.ask(L.SetRestartSession(), L.SetRestartSessionMessage(), L.SetRestartSession(), func(bool) {
					a.wslcJob(L.SetRestartSession(), "wslc.session.terminate", a.k.WSLc.TerminateSession)
				})
			})
		})
	})
	eyebrowText(L.SetWSLcFile()).Style(s.Padding(0, 4))
	a.confRows(f)
}

// moveDataDialog asks where WSL Containers data should go and moves it.
func (a *App) moveDataDialog() {
	st := &a.settings
	ui.Dialog(st.moving, func(panel ui.Element) {
		dialogFrame(panel, L.SetMoveData(), "", func() {
			callout(toneWarn, iconAlert, L.SetMoveDataMessage(), nil)
			a.pathField(L.WSLNewLocation(), st.moveTo, true)
		}, func() { st.moving.Set(false) }, L.SetMoveData(), func() bool { return filepath.IsAbs(st.moveTo.Get()) }, func() {
			st.moving.Set(false)
			dest, settingsPath := st.moveTo.Peek(), a.wslcSettingsPath()
			staging := filepath.Join(a.backupDir(), "WSLc move "+time.Now().Format("20060102-150405"))
			a.startJob(L.SetMoveData(), func(ctx context.Context, j *jobs.Job) error {
				res, err := a.k.MoveWSLcData(ctx, dest, settingsPath, staging, func(v string) { j.SetProgress(-1, v); j.Logf(v) })
				a.k.Jobs.Audit("wslc.storage.move", dest, staging, err)
				if err == nil {
					j.Logf(L.SetMoveDataDone(res.Images, res.Volumes, strings.Join(res.Containers, ", "), res.Staging))
				}
				return err
			}, func() { a.settings.wslc.loaded = false; a.loadContainers(); a.loadVolumes() })
		})
	})
}

// aboutSettings: the version and source, licenses, updates, diagnostics.
func (a *App) aboutSettings() {
	pageIntro(L.SetAboutUpdates(), L.SetAboutAbout())
	rowGroup(L.AppName(), func() {
		settingRow(iconWSL, L.SetVersion(appVersion()), L.SetAboutText(), nil, func() {
			ui.Button(L.SetSource()).OnClick(func() { a.host.OpenURL("https://github.com/YuanZhe-99/WSLPilot") })
		})
		settingRow(iconFile, L.SetLicenses(), L.SetLicensesHelp(), a.hit(L.SetLicenses()), func() {
			ui.Button(L.SetShow()).OnClick(func() {
				a.host.OpenURL("https://github.com/YuanZhe-99/WSLPilot/blob/main/THIRD_PARTY_NOTICES.md")
			})
		})
	})
	rowGroup(L.SetUpdates(), a.updateRows)
	rowGroup(L.SetDiagnostics(), func() {
		settingRow(iconFolder, L.SetData(), L.SetDataHelp(), a.hit(L.SetData()), func() {
			ui.Button(L.ShowInExplorer()).OnClick(func() { a.host.OpenPath(a.k.Store.Dir) })
		})
	})
}

// languageLabel names an interface language in itself, so a person who
// cannot read the current one still finds theirs.
func languageLabel(tag string) string {
	switch tag {
	case "en":
		return "English"
	case "zh-Hans":
		return "简体中文"
	}
	return L.SetLanguageSystem()
}

// browse is a Browse button that fills v with a picked file or folder.
func (a *App) browse(title string, v *ui.Signal[string], folder bool, exts ...string) {
	ui.Button(L.Browse()).OnClick(func() {
		go func() {
			ps := a.host.PickFiles(title, folder, exts...)
			if len(ps) > 0 {
				a.update(func() { v.Set(ps[0]) })
			}
		}()
	})
}

// pathField is a labeled path input with Browse.
func (a *App) pathField(label string, v *ui.Signal[string], folder bool, exts ...string) {
	field(label, func() {
		ui.Row().Style(fill, s.Gap(sp2)).Children(func() {
			ui.TextInput(v).Label(label).Style(grow)
			a.browse(label, v, folder, exts...)
		})
	})
}
