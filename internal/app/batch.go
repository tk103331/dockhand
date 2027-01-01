package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// runBatch takes a snapshot of the targets. Only successful items are removed
// from the current selection. Failed and filtered-out items remain selected.
func (a *App) runBatch(page Page, verb string, ids []string) {
	if len(ids) == 0 {
		return
	}
	engine := a.engine
	if engine == nil {
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	var busy *ui.Signal[bool]
	var selection *ui.Signal[map[string]bool]
	var run func(context.Context, string) error
	var unit, zhUnit string
	names := make(map[string]string)
	switch page {
	case pageContainers:
		busy, selection = a.bulkBusy, a.selectedContainers
		unit, zhUnit = "container", "个容器"
		for _, ct := range a.containers.Peek() {
			names[ct.ID] = displayContainerName(ct)
		}
		run = func(ctx context.Context, id string) error { return performContainerAction(ctx, engine, id, verb) }
	case pageImages:
		busy, selection = a.bulkImgBusy, a.selectedImages
		unit, zhUnit = "image", "个镜像"
		run = func(ctx context.Context, ref string) error {
			return engine.RemoveImage(ctx, ref, docker.ImageRemoveOptions{})
		}
	case pageVolumes:
		busy, selection = a.bulkVolBusy, a.selectedVolumes
		unit, zhUnit = "volume", "个存储卷"
		run = func(ctx context.Context, name string) error { return engine.RemoveVolume(ctx, name, false) }
	case pageNetworks:
		busy, selection = a.bulkNetBusy, a.selectedNetworks
		unit, zhUnit = "network", "个网络"
		for _, n := range a.networks.Peek() {
			names[n.ID] = n.Name
		}
		run = engine.RemoveNetwork
	default:
		return
	}
	if busy.Peek() {
		return
	}
	busy.Set(true)
	a.notice.Set(notice{})
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		var succeeded, failures []string
		var unavailable error
		for _, id := range ids {
			if task.ctx.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(task.ctx, timeout)
			err := run(ctx, id)
			cancel()
			if err == nil {
				succeeded = append(succeeded, id)
				continue
			}
			if docker.KindOf(err) == docker.KindUnavailable {
				unavailable = err
			}
			name := names[id]
			if name == "" {
				name = id
			}
			failures = append(failures, name+" — "+docker.UserMessage(err))
		}
		task.post(func() {
			busy.Set(false)
			updateMap(selection, func(m map[string]bool) {
				for _, id := range succeeded {
					delete(m, id)
				}
			})
			if unavailable != nil {
				a.noteDaemonError(unavailable)
			}
			lang := a.lang.Peek()
			if len(failures) > 0 {
				a.notice.Set(batchFailure(lang, verb, len(succeeded), failures))
			} else {
				count := trPlural(lang, len(ids), unit, unit+"s", zhUnit)
				a.notice.Set(notice{text: actionSuccess(lang, verb, count)})
			}
			a.refreshPage(page)
		})
	})
}

func batchFailure(lang, verb string, success int, failures []string) notice {
	return notice{
		text:    fmt.Sprintf(tr(lang, "%s · %d succeeded, %d failed"), tr(lang, verb), success, len(failures)),
		details: strings.Join(failures, "\n"), err: true,
	}
}

func actionSuccess(lang, verb, name string) string {
	if lang == langZH {
		return "已" + tr(lang, verb) + " " + name + "。"
	}
	return pastTense(verb) + " " + name + "."
}

func performContainerAction(ctx context.Context, engine docker.Engine, id, verb string) error {
	timeout := stopTimeoutSeconds
	switch verb {
	case actionStart:
		return engine.Start(ctx, id)
	case actionStop:
		return engine.Stop(ctx, id, &timeout)
	case actionRestart:
		return engine.Restart(ctx, id, &timeout)
	case actionPause:
		return engine.Pause(ctx, id)
	case actionUnpause:
		return engine.Unpause(ctx, id)
	case actionRemove:
		return engine.Remove(ctx, id, docker.RemoveOptions{Force: true})
	default:
		return fmt.Errorf("unknown container action %q", verb)
	}
}
