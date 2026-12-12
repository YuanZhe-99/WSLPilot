package gui

import (
	"context"
	"strconv"
	"strings"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/YuanZhe-99/WSLPilot/internal/configdoc"
	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// confSource is where a form's file comes from and goes to: its path, how
// to read and save it, what saving takes effect on, and an extra action
// after saving ("Save and restart Debian").
type confSource struct {
	path   string
	read   func(ctx context.Context) (configdoc.Snapshot, error)
	save   func(ctx context.Context, text string) error
	effect string
	extra  string
	after  func()
}

// confForm edits one configuration file: common settings as rows, the raw
// file in an editor. It never applies an invalid draft and saves only the
// changed lines (configdoc).
type confForm struct {
	fields []configdoc.Field
	yaml   bool // settings.yaml; INI otherwise
	source confSource

	loaded  bool
	loading bool
	err     error
	snap    configdoc.Snapshot
	// rev changes as the file loads or saves: the form's rows follow it.
	rev *ui.Signal[int]

	// values are the form's values per field path (formChoice() or "" =
	// not set); bools the switches of Bool fields; orig the file's values.
	values map[string]*ui.Signal[string]
	bools  map[string]*ui.Signal[bool]
	orig   map[string]string

	advanced *ui.Signal[bool]
	raw      *editor.State

	saving  *ui.Signal[bool]
	saveErr *ui.Signal[string]
}

// init makes the form's signals for its fields.
func (f *confForm) init(fields []configdoc.Field, yaml bool) {
	f.fields, f.yaml = fields, yaml
	f.rev, f.advanced, f.saving, f.saveErr = ui.NewSignal(0), ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")
	f.values, f.bools, f.orig = map[string]*ui.Signal[string]{}, map[string]*ui.Signal[bool]{}, map[string]string{}
	for _, fd := range fields {
		f.values[fd.Path()] = ui.NewSignal("")
		if fd.Kind == configdoc.Bool {
			f.bools[fd.Path()] = ui.NewSignal(false)
		}
	}
	f.raw = &editor.State{Buffer: editor.NewBuffer("")}
}

// formChoice is the select label meaning "not set: WSL's default".
func formChoice() string { return L.CfgDefault() }

// language is the raw editor's highlighting.
func (f *confForm) language() *editor.Language {
	if f.yaml {
		return editor.LanguageFor("settings.yaml")
	}
	return editor.LanguageFor("wsl.ini")
}

// reset fills the form from a freshly read file.
// Notes: call it on the UI thread (it sets the fields' signals).
func (f *confForm) reset(snap configdoc.Snapshot) {
	f.snap, f.loaded, f.loading, f.err = snap, true, false, nil
	for _, fd := range f.fields {
		v, ok := f.get(fd)
		if ok {
			v = fd.Decode(v)
			if v == "default" && f.yaml {
				v = ""
			}
		}
		f.orig[fd.Path()] = v
		shown := v
		if shown == "" && (fd.Kind == configdoc.Bool || fd.Kind == configdoc.Enum) {
			shown = formChoice()
		}
		f.values[fd.Path()].Set(shown)
		if b := f.bools[fd.Path()]; b != nil {
			b.Set(f.effective(fd) == "true")
		}
	}
	f.raw.Buffer.Reset(snap.Text)
	f.raw.Buffer.SetLanguage(f.language())
	f.saveErr.Set("")
	f.rev.Set(f.rev.Peek() + 1)
}

// load reads the file unless it is loaded or loading.
func (f *confForm) load(a *App) {
	if f.loaded || f.loading || f.source.read == nil {
		return
	}
	f.loading = true
	read := f.source.read
	a.async(func(ctx context.Context) func() {
		snap, err := read(ctx)
		return func() {
			if err != nil {
				f.err, f.loading = err, false
				f.rev.Set(f.rev.Peek() + 1)
				return
			}
			f.reset(snap)
		}
	})
}

// reload reads the file again.
func (f *confForm) reload(a *App) {
	f.loaded, f.loading, f.err = false, false, nil
	f.load(a)
}

func (f *confForm) get(fd configdoc.Field) (string, bool) {
	if f.yaml {
		return configdoc.ParseYAML(f.snap.Text).Get(fd.Path())
	}
	return configdoc.ParseINI(f.snap.Text).Get(fd.Section, fd.Key)
}

// value returns the normalized form value of a field ("" = not set); a
// binding reading it follows the field.
func (f *confForm) value(p string) string {
	v := strings.TrimSpace(f.values[p].Get())
	if v == formChoice() {
		return ""
	}
	return v
}

// changes lists the fields whose value differs from the file.
func (f *confForm) changes() []configdoc.Change {
	var cs []configdoc.Change
	for _, fd := range f.fields {
		p := fd.Path()
		if v := f.value(p); v != f.orig[p] {
			cs = append(cs, configdoc.Change{Field: fd, Old: f.orig[p], New: v})
		}
	}
	return cs
}

// buildDraft applies the form (or the raw editor) to the file text.
func (f *confForm) buildDraft() (string, error) {
	if f.advanced.Peek() {
		text := f.raw.Buffer.String()
		if f.yaml {
			if err := configdoc.ParseYAML(text).Validate(); err != nil {
				return "", err
			}
		} else if bad := configdoc.ParseINI(text).Problems(); len(bad) > 0 {
			return "", &lineProblems{lines: bad}
		}
		return text, nil
	}
	return f.formDraft()
}

// formDraft is the file as the form would write it.
func (f *confForm) formDraft() (string, error) {
	if f.yaml {
		d := configdoc.ParseYAML(f.snap.Text)
		if err := configdoc.ApplyYAML(d, f.changes()); err != nil {
			return "", err
		}
		return d.String(), nil
	}
	d := configdoc.ParseINI(f.snap.Text)
	if err := configdoc.ApplyINI(d, f.changes()); err != nil {
		return "", err
	}
	return d.String(), nil
}

// lineProblems reports INI lines that are not key=value.
type lineProblems struct{ lines []int }

func (p *lineProblems) Error() string {
	v := make([]string, len(p.lines))
	for i, l := range p.lines {
		v[i] = itoa(l)
	}
	return L.CfgBadLines(strings.Join(v, ", "))
}

// unknownKeys lists keys in an INI file that the form does not show.
func (f *confForm) unknownKeys() []string {
	if f.yaml {
		return nil
	}
	var ks []string
	for _, e := range configdoc.ParseINI(f.snap.Text).Entries() {
		if !configdoc.Known(f.fields, e.Section, e.Key) {
			ks = append(ks, e.Section+"."+e.Key)
		}
	}
	return ks
}

// fieldText returns a field's localized label and help.
func fieldText(fd configdoc.Field) (label, help string) {
	loc := i18n.Locale()
	label = L.Catalog.Format(loc, "Cfg"+fd.ID, nil)
	help = L.Catalog.Format(loc, "Cfg"+fd.ID+"Help", nil)
	return
}

// effective is the value a field has: the one in the form, else its
// documented default.
func (f *confForm) effective(fd configdoc.Field) string {
	if v := strings.TrimSpace(f.values[fd.Path()].Peek()); v != "" && v != formChoice() {
		return v
	}
	return fd.Default
}

// groupName names an INI section or YAML parent for people.
func groupName(sec string) string {
	switch sec {
	case "boot":
		return L.CfgGroupBoot()
	case "user":
		return L.CfgGroupUser()
	case "network":
		return L.CfgGroupNetwork()
	case "interop", "automount":
		return L.CfgGroupWindows()
	case "time", "gpu":
		return L.CfgGroupSystem()
	case "wsl2":
		return L.CfgGroupVM()
	case "general":
		return L.CfgGroupGeneral()
	case "experimental":
		return L.CfgGroupExperimental()
	case "session":
		return L.CfgGroupSession()
	}
	return L.CfgGroupOther()
}

// fieldGroup is a group of fields under one name.
type fieldGroup struct {
	name   string
	fields []configdoc.Field
}

// groups are the form's fields grouped as groupName does.
func (f *confForm) groups() []fieldGroup {
	var gs []fieldGroup
	for _, fd := range f.fields {
		n := groupName(fd.Section)
		if len(gs) == 0 || gs[len(gs)-1].name != n {
			gs = append(gs, fieldGroup{name: n})
		}
		gs[len(gs)-1].fields = append(gs[len(gs)-1].fields, fd)
	}
	return gs
}

// fieldRows draws a group's fields as setting rows: a changed one tinted
// with a "Changed" pill, an invalid one in red.
func (f *confForm) fieldRows(g fieldGroup) {
	for _, fd := range g.fields {
		label, help := fieldText(fd)
		if fd.Default != "" && fd.Kind != configdoc.Bool {
			help += " " + L.CfgDefaultIs(fd.Default)
		}
		p := fd.Path()
		changed := func() bool { return f.value(p) != f.orig[p] }
		invalid := func() bool { return fd.Validate(f.value(p)) != nil }
		settingRow(nil, label, help, func() tone {
			switch {
			case invalid():
				return toneBad
			case changed():
				return toneAccent
			}
			return toneNeutral
		}, func() {
			ui.Show(invalid, func() { pill(L.CfgInvalid(), toneBad) })
			ui.Show(func() bool { return changed() && !invalid() }, func() { pill(L.CfgChanged(), toneAccent) })
			f.control(fd, label)
		})
	}
}

// control is a field's input.
func (f *confForm) control(fd configdoc.Field, label string) {
	p := fd.Path()
	switch fd.Kind {
	case configdoc.Bool:
		on := f.bools[p]
		ui.Switch(on, "").Label(label).OnChange(func() {
			v := strconv.FormatBool(on.Peek())
			if f.orig[p] == "" && v == fd.Default {
				v = formChoice() // back to "not set"
			}
			f.values[p].Set(v)
		})
	case configdoc.Enum:
		opts := append([]string{formChoice()}, fd.Choices...)
		ui.Select(f.values[p], opts).Label(label).Style(s.Width(200))
	default:
		in := ui.TextInput(f.values[p])
		if fd.Default != "" {
			in.Placeholder(fd.Default)
		}
		in.Label(label).Style(s.Width(rowControlW))
	}
}

// draftState is what the change bar shows: the lines that change, or why
// the draft cannot be saved.
type draftState struct {
	lines int
	err   string
}

// draft computes the draft's state; a binding reading it follows the form.
func (f *confForm) draft() draftState {
	f.rev.Get()
	if f.advanced.Get() {
		return draftState{lines: -1}
	}
	text, err := f.formDraft()
	if err != nil {
		return draftState{err: friendlyError(err)}
	}
	return draftState{lines: len(configdoc.DiffLines(f.snap.Text, text))}
}

// save writes the draft: conflict-checked and backed up by the source.
func (f *confForm) save(a *App, then func()) {
	text, err := f.buildDraft()
	if err != nil {
		f.saveErr.Set(friendlyError(err))
		return
	}
	f.saving.Set(true)
	f.saveErr.Set("")
	save := f.source.save
	a.async(func(ctx context.Context) func() {
		serr := save(ctx, text)
		return func() {
			f.saving.Set(false)
			switch {
			case serr == configdoc.ErrConflict:
				f.saveErr.Set(L.CfgConflict())
			case serr != nil:
				f.saveErr.Set(friendlyError(serr))
			default:
				a.notify(L.CfgSaved(), false)
				f.advanced.Set(false)
				f.reload(a)
				if then != nil {
					then()
				}
			}
		}
	})
}

// discard puts the form back as the file is.
func (f *confForm) discard() {
	if f.loaded {
		f.reset(f.snap)
	}
	f.advanced.Set(false)
}

// toggleRaw switches between the rows and the raw editor; the editor starts
// from the form's draft, so form edits are not lost.
func (f *confForm) toggleRaw() {
	if !f.advanced.Peek() {
		text, err := f.formDraft()
		if err != nil {
			text = f.snap.Text
		}
		f.raw.Buffer.Reset(text)
		f.raw.Buffer.SetLanguage(f.language())
	}
	f.advanced.Set(!f.advanced.Peek())
}

// loadingOr draws the load error or a spinner until the form has loaded.
// Returns: whether the form is loaded.
func (a *App) loadingOr(f *confForm) bool {
	if f.loaded {
		return true
	}
	if f.err != nil {
		callout(toneBad, iconAlert, friendlyError(f.err), func() {
			ui.Button(L.Retry()).OnClick(func() { f.reload(a) })
		})
	} else {
		spinnerLine(L.Loading())
	}
	return false
}

// changeBar is the bar under a form while it has changes: how many, what
// saving does, Discard and Save (or the source's extra action).
func (a *App) changeBar(f *confForm) {
	ui.Show(func() bool {
		d := f.draft()
		return d.lines != 0 || d.err != "" || f.saveErr.Get() != ""
	}, func() {
		ui.Row().Style(fill, s.Gap(sp3), s.Padding(sp3, sp4), s.Radius(radiusCard), s.Background(colPane), s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: colShadow}), s.Align(s.Center)).Children(func() {
			ui.Column().Style(grow, s.Gap(2)).Children(func() {
				ui.Text(func() string {
					d := f.draft()
					switch {
					case d.err != "":
						return L.CfgCannotSave()
					case d.lines < 0:
						return L.CfgEditingRaw()
					}
					return L.CfgUnsaved(d.lines)
				}).Style(textBold)
				ui.Text(func() string {
					if e := f.saveErr.Get(); e != "" {
						return e
					}
					if d := f.draft(); d.err != "" {
						return d.err
					}
					note := L.CfgBackupNote()
					if f.source.effect != "" {
						note += " " + f.source.effect
					}
					return note
				}).Style(textSmall)
			})
			ui.Button(L.CfgDiscard()).OnClick(f.discard)
			bad := func() bool { return f.saving.Get() || f.draft().err != "" }
			if f.source.extra != "" {
				ui.Button(L.CfgSave()).Disabled(bad).OnClick(func() { f.save(a, nil) })
				ui.PrimaryButton(f.source.extra).Disabled(bad).OnClick(func() { f.save(a, f.source.after) })
			} else {
				ui.PrimaryButton(L.CfgSave()).Disabled(bad).OnClick(func() { f.save(a, nil) })
			}
		})
	})
}

// rawEditor is the raw file with the keys the form does not show.
func (f *confForm) rawEditor(height float32) {
	if ks := f.unknownKeys(); len(ks) > 0 {
		small(L.CfgOtherKeys(strings.Join(ks, ", ")))
	}
	editor.View(f.raw).Style(s.Width(s.Fill), s.Height(height), s.Radius(radiusCard), s.BorderWidth(1), s.BorderColor(colBorder))
}

// confRows is the whole form in one column (the Settings sheet): its
// groups (or the raw editor), the file's path with "Edit the file
// directly", and the change bar.
func (a *App) confRows(f *confForm) {
	f.load(a)
	ui.Dynamic(func() {
		f.rev.Get()
		if !a.loadingOr(f) {
			return
		}
		ui.Row().Style(rowGap, fill).Children(func() {
			ui.Text(f.source.path).Style(mono, textMuted, grow, oneLine).Selectable()
			link(L.CfgEditRaw(), f.toggleRaw)
		})
		ui.DynamicOn(f.advanced.Get, func(raw bool) {
			if raw {
				f.rawEditor(editorHeight)
				return
			}
			if !f.snap.Exists {
				small(L.CfgMissing())
			}
			for _, g := range f.groups() {
				rowGroup(g.name, func() { f.fieldRows(g) })
			}
		})
	})
	a.changeBar(f)
}

// confPage is the form as a page (a distribution's settings, all of WSL):
// an index of its groups on the left with the file and "Edit the file
// directly", the groups beside it, and the change bar at the bottom.
func (a *App) confPage(f *confForm) {
	f.load(a)
	ui.Dynamic(func() {
		f.rev.Get()
		if !f.loaded {
			body(false, func() { a.loadingOr(f) })
			return
		}
		groups := map[string]ui.Element{}
		ui.Row().Style(fill, growY, s.Align(s.Stretch), s.Padding(0, panePadX, 0, panePadX), s.Gap(sp6)).Children(func() {
			ui.Column().Style(s.Width(200), s.NoShrink(true), s.Gap(2), s.Padding(sp2, 0)).Children(func() {
				eyebrowText(L.CfgSections()).Style(s.Padding(0, 10, 6, 10))
				for _, g := range f.groups() {
					ui.ButtonBase().Label(g.name).OnClick(func() {
						f.advanced.Set(false)
						if el, ok := groups[g.name]; ok {
							el.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					}).Style(navLook, s.Height(30)).Children(func() {
						ui.Text(g.name).Style(grow, oneLine)
					})
				}
				ui.Column().Style(insetLook, s.Margin(sp4, 0, 0, 0)).Children(func() {
					small(L.CfgFileNote())
					ui.Text(f.source.path).Style(mono, s.FontSize(11), textMuted).Selectable()
					link(L.CfgEditRaw(), f.toggleRaw)
					if !f.snap.Exists {
						small(L.CfgMissing())
					}
				})
			})
			ui.Column().Style(grow, s.Height(s.Fill), s.Gap(sp3)).Children(func() {
				ui.ScrollView().Style(growY, s.Gap(sp5), s.Padding(sp2, 0, sp4, 0)).Children(func() {
					ui.DynamicOn(f.advanced.Get, func(raw bool) {
						if raw {
							f.rawEditor(520)
							return
						}
						for _, g := range f.groups() {
							groups[g.name] = rowGroup(g.name, func() { f.fieldRows(g) })
						}
					})
				})
				ui.Column().Style(fill, s.Padding(0, 0, sp4, 0)).Children(func() { a.changeBar(f) })
			})
		})
	})
}
