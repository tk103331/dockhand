package app

import (
	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/typography"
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
	lang := a.lang.Peek()
	ui.DialogFor(a.confirm, func(cf *Confirm, panel ui.Element) {
		// CrychicUI ConfirmDialog always uses a primary button. Keep the
		// typed dialog so the destructive action and its target stay together.
		panel.Label(cf.Title).Style(s.Width(420), s.Padding(20), s.Gap(12))
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			if cf.Destructive {
				ui.Icon(icon.Must("triangle-alert")).Style(s.Size(18, 18), s.TextColor(s.Palette.Danger), s.NoShrink(true))
			}
			typography.Heading(tr(lang, cf.Title), 4).Style(s.Grow(1), s.Basis(0))
		})
		typography.Subtitle(tr(lang, cf.Body)).Style(s.Width(s.Fill), s.LineHeight(1.35))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			for i, label := range cf.Buttons {
				last := i == len(cf.Buttons)-1
				btnLabel := tr(lang, label)
				handle := func() {
					a.confirm.Set(nil)
					if last && cf.OnConfirm != nil {
						cf.OnConfirm()
					}
				}
				switch {
				case !last:
					button.Ghost(btnLabel, handle)
				case cf.Destructive:
					button.Destructive(btnLabel, handle)
				default:
					button.Solid(btnLabel, handle)
				}
			}
		})
	})
}
