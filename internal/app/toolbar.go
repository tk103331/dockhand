package app

import (
	"github.com/ELY-Open-Source/CrychicUI/icon"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Keep the button mounted across resizes so keyboard focus and anchors survive.
func toolbarButton(label, glyph string, run func()) ui.Element {
	return toolbarAt(1050, label, glyph, run)
}

func toolbarAt(minWidth float32, label, glyph string, run func()) ui.Element {
	size := ui.Current().Size()
	wide := func() bool { return size.Get().Width >= minWidth }
	return ui.ButtonBase().Label(label).Tooltip(label).OnClick(run).Style(
		s.Height(28), s.NoShrink(true), s.Radius(6), s.Gap(5), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.Accent.Alpha(0.1))), s.Pressed(s.Background(s.Palette.Accent.Alpha(0.18))),
		s.Dynamic(func() s.Attr {
			if wide() {
				return s.Padding(0, 8)
			}
			return s.Width(28)
		}),
	).Children(func() {
		ui.Icon(icon.Must(glyph)).Style(s.Size(15), s.NoShrink(true))
		ui.Show(wide, func() { ui.Text(label).Style(s.FontSize(12), s.SingleLine(true)) })
	})
}

func toolbarDivider() {
	ui.Box().Style(s.Width(1), s.Height(16), s.NoShrink(true), s.Background(s.Palette.Border))
}

func (a *App) detailAction(label, key string, run func()) ui.Element {
	b := toolbarButton(tr(a.lang.Peek(), label), actionGlyph(label), run).Key(key)
	if label == actionRemove {
		b.Style(s.TextColor(s.Palette.Danger))
	}
	return b
}

func toolbarCopy(lang, label, glyph string, read func() string) ui.Element {
	c := ui.Current()
	return toolbarButton(tr(lang, label), glyph, func() {
		c.WriteClipboard(read())
		c.Toast(tr(lang, "Copied"))
	})
}
