package app

import (
	"github.com/egoist/mygo/ui"
)

// confirmDialog shows the pending confirmation alert, if any. The last
// button is the confirming action and is marked destructive when the
// confirmation deletes data.
func (a *App) confirmDialog(c *ui.Context) {
	cf := a.confirm
	if cf == nil {
		return
	}
	open := true
	btns := make([]ui.AlertButton, len(cf.Buttons))
	for i, b := range cf.Buttons {
		btns[i] = ui.AlertButton{Label: b, Destructive: cf.Destructive && i == len(cf.Buttons)-1}
	}
	res := ui.AlertDialogWith(c, &open, cf.Title, cf.Body, btns...)
	if res == -1 {
		return
	}
	a.confirm = nil
	if res == len(cf.Buttons)-1 && cf.OnConfirm != nil {
		cf.OnConfirm()
	}
}
