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
		panel.Label(tr(lang, cf.Title)).Style(s.Width(460), s.Padding(20), s.Gap(14))
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			if cf.Destructive {
				ui.Icon(icon.Must("triangle-alert")).Style(s.Size(18, 18), s.TextColor(s.Palette.Danger), s.NoShrink(true))
			}
			ui.Text(tr(lang, cf.Title)).Selectable().Style(s.Grow(1), s.Basis(0), s.FontSize(16), s.FontWeight(650), s.LineHeight(1.3))
		})
		typography.Subtitle(tr(lang, cf.Body)).Style(s.Width(s.Fill), s.LineHeight(1.35))
		if cf.DaemonWide {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(9, 10), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
				ui.Text(tr(lang, "List filters and selections do not limit cleanup.")).Style(s.FontSize(12.5), s.FontWeight(600), s.Width(s.Fill))
				if host := a.Host(); host != "" {
					ui.Text(host).Selectable().Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"), s.Width(s.Fill)).Tooltip(host)
				}
			})
		}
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
					button.Outline(btnLabel, handle).AutoFocus()
				case cf.Destructive:
					button.Destructive(btnLabel, handle)
				default:
					button.Solid(btnLabel, handle)
				}
			}
		})
	})
}

// Keep a snapshot open even if another background action updates the banner.
func (a *App) noticeDetailsDialog() {
	lang := a.lang.Peek()
	ui.DialogFor(a.noticeDetails, func(n *notice, panel ui.Element) {
		title := tr(lang, "Operation details")
		text := n.text
		if n.details != "" {
			text += "\n\n" + n.details
		}
		panel.Label(title).Style(s.Width(540), s.Padding(18), s.Gap(12))
		a.sectionHeading("Operation details", "circle-alert")
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
			ui.Text(text).Selectable().Style(s.Width(s.Fill), s.FontSize(13), s.LineHeight(1.45))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.CopyButton(tr(lang, "Copy details"), text, button.CopyButtonOptions{})
			ui.Spacer()
			button.Solid(tr(lang, "Close"), func() { a.noticeDetails.Set(nil) }).AutoFocus()
		})
	})
}
