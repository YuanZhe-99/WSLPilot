package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	L "github.com/YuanZhe-99/WSLPilot/locales"
)

// confirmState is the one confirmation dialog the app shows for danger
// actions (behavior contract: confirm, offer a backup first, log).
type confirmState struct {
	open    *ui.Signal[bool]
	title   string
	message string
	action  string
	// danger draws the action in red, with the alert tile.
	danger bool
	// typeName, when set, must be typed to enable the action (unregister,
	// deleting a volume with data).
	typeName string
	typed    *ui.Signal[string]
	// offerBackup shows "Back up first", on by default.
	offerBackup bool
	backup      *ui.Signal[bool]
	onOK        func(backupFirst bool)
}

// init makes the dialog's signals.
func (cs *confirmState) init() {
	cs.open, cs.typed, cs.backup = ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal(true)
}

// ask opens the confirmation dialog for an action that changes things but
// loses no data (shut down WSL, convert a distribution).
// Notes: call it on the UI thread.
func (a *App) ask(title, message, action string, onOK func(backupFirst bool)) {
	cs := &a.confirm
	cs.title, cs.message, cs.action, cs.onOK = title, message, action, onOK
	cs.danger, cs.typeName, cs.offerBackup = false, "", false
	cs.typed.Set("")
	cs.open.Set(true)
}

// askDanger opens it for an action that destroys data: "Back up first" is
// offered and on, and when typeName is set it must be typed.
// Notes: call it on the UI thread.
func (a *App) askDanger(title, message, action, typeName string, onOK func(backupFirst bool)) {
	a.ask(title, message, action, onOK)
	cs := &a.confirm
	cs.danger, cs.typeName, cs.offerBackup = true, typeName, true
	cs.backup.Set(true)
}

// confirmDialog is the dialog, shown while open.
func (a *App) confirmDialog() {
	cs := &a.confirm
	ui.Dialog(cs.open, func(panel ui.Element) {
		panel.Style(s.Width(dialogWidth), s.Padding(sp5), s.Gap(sp4), s.Radius(radiusSheet))
		ui.Row().Style(fill, s.Gap(sp3), s.Align(s.Start)).Children(func() {
			k := tileNeutral
			icon := iconInfo
			if cs.danger {
				icon = iconAlert
			}
			bg, ink := toneSoft(toneBad), toneInk(toneBad)
			if !cs.danger {
				bg, ink = tileColors(k)
			}
			ui.Row().Style(sq(36), s.Radius(radiusCard), s.Background(bg), s.TextColor(ink), s.Justify(s.Center),
				s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(icon).Style(sq(18))
			})
			ui.Column().Style(grow, s.Gap(6)).Children(func() {
				ui.Text(cs.title).Style(s.FontSize(17), s.FontWeight(650))
				ui.Text(cs.message).Style(textMuted)
			})
		})
		if cs.offerBackup {
			ui.Row().Style(insetLook, fill).Children(func() {
				ui.Checkbox(cs.backup, L.ConfirmBackupFirst())
			})
		}
		if cs.typeName != "" {
			field(L.ConfirmTypeName(cs.typeName), func() {
				ui.TextInput(cs.typed).Label(L.ConfirmTypeName(cs.typeName)).Style(fill).AutoFocus()
			})
		}
		ui.Row().Style(fill, s.Gap(sp2), s.Justify(s.End)).Children(func() {
			ui.Button(L.Cancel()).OnClick(func() { cs.open.Set(false) })
			ok := ui.PrimaryButton(cs.action).Disabled(func() bool {
				return cs.typeName != "" && cs.typed.Get() != cs.typeName
			}).OnClick(func() {
				cs.open.Set(false)
				if cs.onOK != nil {
					cs.onOK(cs.offerBackup && cs.backup.Peek())
				}
			})
			if cs.danger {
				ok.Style(s.Background(colDanger), s.TextColor(colWhite), s.Hover(s.Background(colDanger.Mix(colInk, 0.15))))
			}
		})
	})
}
