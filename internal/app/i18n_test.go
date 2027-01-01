package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

func TestActionNoticesAreTranslatedInChinese(t *testing.T) {
	engine := &fakeEngine{
		pruneCtrs: func(context.Context) (docker.PruneResult, error) {
			return docker.PruneResult{Deleted: 2, Reclaimed: 2048}, nil
		},
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		rename: func(context.Context, string, string) error {
			return nil
		},
	}
	a := New(syncOpts(engine))
	t.Cleanup(a.markClosed)
	a.lang.Set(langZH)
	tt := ui.NewTester(a.view, 960, 620)
	tt.Frame()

	a.pruneContainers()
	wantPruned := "已清理 2 个容器，回收 2.0 kB。"
	if got := a.notice.Get().text; got != wantPruned {
		t.Fatalf("prune notice = %q, want %q", got, wantPruned)
	}
	tt.Frame()
	if !tt.HasText(wantPruned) {
		t.Fatalf("prune notice not rendered; texts: %v", tt.Texts())
	}

	rows := viewTestContainers()
	a.rename.ContainerID.Set(rows[0].ID)
	a.rename.NewName.Set("api")
	a.renameContainer()
	wantRenamed := "已将容器重命名为 api。"
	if got := a.notice.Get().text; got != wantRenamed {
		t.Fatalf("rename notice = %q, want %q", got, wantRenamed)
	}
	tt.Frame()
	if !tt.HasText(wantRenamed) {
		t.Fatalf("rename notice not rendered; texts: %v", tt.Texts())
	}

	// Empty prune result and engine errors are localized too.
	engine.pruneCtrs = func(context.Context) (docker.PruneResult, error) {
		return docker.PruneResult{}, nil
	}
	a.pruneContainers()
	if got := a.notice.Get().text; got != "没有可清理的已停止容器。" {
		t.Fatalf("empty prune notice = %q", got)
	}
	engine.pruneCtrs = func(context.Context) (docker.PruneResult, error) {
		return docker.PruneResult{}, errors.New("permission denied")
	}
	a.pruneContainers()
	n := a.notice.Get()
	if !n.err || !strings.HasPrefix(n.text, "无法清理容器：") || !strings.Contains(n.text, "permission denied") {
		t.Fatalf("prune failure notice = %+v", n)
	}
}

func TestActionNoticesStayEnglishByDefault(t *testing.T) {
	engine := &fakeEngine{
		pruneCtrs: func(context.Context) (docker.PruneResult, error) {
			return docker.PruneResult{Deleted: 1, Reclaimed: 1024}, nil
		},
	}
	a := New(syncOpts(engine))
	t.Cleanup(a.markClosed)
	a.pruneContainers()
	if got, want := a.notice.Get().text, "Pruned 1 container, reclaimed 1.0 kB."; got != want {
		t.Fatalf("notice = %q, want %q", got, want)
	}
}

func TestDialogValidationErrorsAreTranslated(t *testing.T) {
	a := New(syncOpts(&fakeEngine{}))
	t.Cleanup(a.markClosed)
	a.lang.Set(langZH)
	tt := ui.NewTester(a.view, 960, 660)
	tt.Frame()

	// Rename validation.
	a.openRenameForm("c1", "web")
	a.rename.NewName.Set("")
	a.renameContainer()
	if got := a.rename.Err.Get(); got != "A container name is required." {
		t.Fatalf("stored validation error changed: %q", got)
	}
	tt.Frame()
	if !tt.HasText("请输入容器名称。") || tt.HasText("A container name is required.") {
		t.Fatalf("rename validation not translated; texts: %v", tt.Texts())
	}
	a.closeRenameForm()

	// Pull validation.
	a.openPullDialog()
	a.pullRef.Set("  ")
	a.pullImage()
	tt.Frame()
	if !tt.HasText("请输入要拉取的镜像引用。") || tt.HasText("Enter an image reference to pull.") {
		t.Fatalf("pull validation not translated; texts: %v", tt.Texts())
	}
}

func TestFilePreviewNotesAreTranslated(t *testing.T) {
	cases := []struct {
		note string
		want string
	}{
		{"File archive contained no readable file.", "归档中没有可预览的文件。"},
		{"Selected path is a directory.", "所选路径是一个目录。"},
		{"Symlink to /etc/hosts", "符号链接指向 /etc/hosts"},
		{"Binary file (12 B) cannot be previewed as text.", "二进制文件（12 B）无法以文本形式预览。"},
		{"File is too large to preview (2.0 kB; limit 1.0 kB).", "文件过大，无法预览（2.0 kB；上限 1.0 kB）。"},
		{"File is too large to preview (limit 1.0 kB).", "文件过大，无法预览（上限 1.0 kB）。"},
		{"Unknown note", "Unknown note"},
	}
	for _, tc := range cases {
		if got := trPreviewNote(langEN, tc.note); got != tc.note {
			t.Errorf("EN note %q changed to %q", tc.note, got)
		}
		if got := trPreviewNote(langZH, tc.note); got != tc.want {
			t.Errorf("ZH note %q = %q, want %q", tc.note, got, tc.want)
		}
	}

	if got := trPreviewError(langZH, "could not read file archive: unexpected EOF"); got != "无法读取文件归档：unexpected EOF" {
		t.Errorf("archive error = %q", got)
	}
	if got := trPreviewError(langZH, "could not read file contents: bad header"); got != "无法读取文件内容：bad header" {
		t.Errorf("contents error = %q", got)
	}
	if got := trPreviewError(langZH, "Docker is not configured: no engine is available."); got != "未配置 Docker，没有可用的引擎。" {
		t.Errorf("configured error = %q", got)
	}
}
