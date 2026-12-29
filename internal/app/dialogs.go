package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// confirmDialog shows the pending confirmation alert, if any. The last
// button is the confirming action and is marked destructive when the
// confirmation deletes data. DialogFor shows a dialog for as long as the
// confirm is non-nil and rebuilds its content each time a new confirm is
// set; Escape or a click outside dismisses it (running nothing), which is
// the "Cancel" behavior.
func (a *App) confirmDialog() {
	ui.DialogFor(a.confirm, func(cf *Confirm, panel ui.Element) {
		panel.Style(s.Width(420))
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Text(cf.Title).Style(s.FontSize(15), s.FontWeight(600), s.SingleLine(true))
			ui.Text(cf.Body).Style(s.FontSize(12.5), s.LineHeight(1.35))
			ui.Row().Style(s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
				for i, label := range cf.Buttons {
					last := i == len(cf.Buttons)-1
					btn := ui.Button(label)
					if last && cf.Destructive {
						btn.Style(s.TextColor(s.Palette.Danger))
					}
					btn.OnClick(func() {
						onConfirm := cf.OnConfirm
						a.confirm.Set(nil)
						if last && onConfirm != nil {
							onConfirm()
						}
					})
				}
			})
		})
	})
}
