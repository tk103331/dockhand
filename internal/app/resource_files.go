package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/input"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// resourceFilesState drives the OrbStack-style expandable file tree in Volume
// Detail and Image Detail, backed by either a running container mounting the
// resource or a locally accessible host mountpoint.
type resourceFilesState struct {
	ContainerID *ui.Signal[string] // running container backing Exec/CopyFromContainer, or ""
	RootPath    *ui.Signal[string] // mount root inside container (e.g. "/var/lib/clickhouse" or "/")
	LocalRoot   *ui.Signal[string] // optional direct host path when no running container is available
	RelPath     *ui.Signal[string] // current relative path under root ("/" for root)
	Entries     *ui.Signal[[]fileEntry]
	Filter      *ui.Signal[string]
	Expanded    *ui.Signal[map[string]bool]
	Children    *ui.Signal[map[string][]fileEntry]
	LoadingDirs *ui.Signal[map[string]bool]
	State       *ui.Signal[LoadState]
	Err         *ui.Signal[string]
	Selected    *ui.Signal[string] // relative path of previewed file
	Preview     *ui.Signal[string]
	PreviewNote *ui.Signal[string]
	PreviewLoad *ui.Signal[LoadState]
	PreviewErr  *ui.Signal[string]
	Seq         int
	PreviewSeq  int
	cancel      context.CancelFunc
	previewCan  context.CancelFunc
}

func newResourceFilesState() resourceFilesState {
	return resourceFilesState{
		ContainerID: ui.NewSignal(""),
		RootPath:    ui.NewSignal("/"),
		LocalRoot:   ui.NewSignal(""),
		RelPath:     ui.NewSignal("/"),
		Entries:     ui.NewSignalFunc([]fileEntry(nil), nil),
		Filter:      ui.NewSignal(""),
		Expanded:    ui.NewSignalFunc(map[string]bool{}, nil),
		Children:    ui.NewSignalFunc(map[string][]fileEntry{}, nil),
		LoadingDirs: ui.NewSignalFunc(map[string]bool{}, nil),
		State:       ui.NewSignal(LoadIdle),
		Err:         ui.NewSignal(""),
		Selected:    ui.NewSignal(""),
		Preview:     ui.NewSignal(""),
		PreviewNote: ui.NewSignal(""),
		PreviewLoad: ui.NewSignal(LoadIdle),
		PreviewErr:  ui.NewSignal(""),
	}
}

func (f *resourceFilesState) stop() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	if f.previewCan != nil {
		f.previewCan()
		f.previewCan = nil
	}
	f.Seq++
	f.PreviewSeq++
}

func (f *resourceFilesState) reset(containerID, rootPath, localRoot string) {
	f.stop()
	f.ContainerID.Set(containerID)
	if rootPath == "" {
		rootPath = "/"
	}
	f.RootPath.Set(cleanContainerPath(rootPath))
	f.LocalRoot.Set(localRoot)
	f.RelPath.Set("/")
	f.Entries.Set(nil)
	f.Filter.Set("")
	f.Expanded.Set(map[string]bool{})
	f.Children.Set(map[string][]fileEntry{})
	f.LoadingDirs.Set(map[string]bool{})
	f.State.Set(LoadIdle)
	f.Err.Set("")
	f.Selected.Set("")
	f.Preview.Set("")
	f.PreviewNote.Set("")
	f.PreviewLoad.Set(LoadIdle)
	f.PreviewErr.Set("")
}

func fileEntryKind(e fileEntry) string {
	switch {
	case e.Link:
		return "Symlink"
	case e.Dir:
		return "Folder"
	default:
		return "File"
	}
}

func formatFileMtime(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	return time.Unix(sec, 0).UTC().Format("Jan 2, 2006 15:04")
}

func joinUnderRoot(root, rel string) string {
	rel = cleanContainerPath(rel)
	if root == "" || root == "/" {
		return rel
	}
	if rel == "/" {
		return cleanContainerPath(root)
	}
	return cleanContainerPath(path.Join(root, strings.TrimPrefix(rel, "/")))
}

func listLocalDirEntries(absLocal string) ([]fileEntry, error) {
	dirEntries, err := os.ReadDir(absLocal)
	if err != nil {
		return nil, err
	}
	out := make([]fileEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		info, infoErr := de.Info()
		var sz, mt int64
		isLink := de.Type()&os.ModeSymlink != 0
		isDir := de.IsDir()
		if infoErr == nil {
			sz = info.Size()
			mt = info.ModTime().Unix()
		}
		out = append(out, fileEntry{
			Name:  de.Name(),
			Dir:   isDir,
			Link:  isLink,
			Size:  sz,
			Mtime: mt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// loadResourceFiles lists relDir inside the backing container or local directory.
func (a *App) loadResourceFiles(f *resourceFilesState, relDir string) {
	relDir = cleanContainerPath(relDir)
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.Seq++
	seq := f.Seq
	f.RelPath.Set(relDir)
	f.Expanded.Set(map[string]bool{})
	f.Children.Set(map[string][]fileEntry{})
	f.LoadingDirs.Set(map[string]bool{})
	f.Err.Set("")

	cid := f.ContainerID.Peek()
	root := f.RootPath.Peek()
	localRoot := f.LocalRoot.Peek()

	if cid == "" && localRoot == "" {
		f.Entries.Set(nil)
		f.State.Set(LoadLoaded)
		return
	}

	if cid != "" {
		if a.engine == nil {
			f.State.Set(LoadError)
			f.Err.Set("Docker is not configured: no engine is available.")
			return
		}
		absDir := joinUnderRoot(root, relDir)
		f.State.Set(LoadLoading)
		ctx, cancel := context.WithTimeout(context.Background(), a.timeout)
		f.cancel = cancel
		engine := a.engine
		a.runAsync(func() {
			defer cancel()
			res, err := engine.Exec(ctx, cid, []string{"sh", "-c", containerListScript, "sh", absDir}, false)
			a.post(func() {
				if a.closed || seq != f.Seq {
					return
				}
				f.cancel = nil
				if err != nil {
					f.Entries.Set(nil)
					f.State.Set(LoadError)
					f.Err.Set(docker.UserMessage(err))
					a.noteDaemonError(err)
					return
				}
				if res.ExitCode != 0 {
					msg := strings.TrimSpace(res.Output)
					if msg == "" {
						msg = fmt.Sprintf("Could not list %s (exit code %d).", absDir, res.ExitCode)
					}
					f.Entries.Set(nil)
					f.State.Set(LoadError)
					f.Err.Set(msg)
					return
				}
				f.Entries.Set(parseContainerListing(res.Output))
				f.State.Set(LoadLoaded)
				f.Err.Set("")
			})
		})
		return
	}

	// Local directory fallback.
	absLocal := filepath.Join(localRoot, filepath.FromSlash(strings.TrimPrefix(relDir, "/")))
	f.State.Set(LoadLoading)
	a.runAsync(func() {
		out, err := listLocalDirEntries(absLocal)
		a.post(func() {
			if a.closed || seq != f.Seq {
				return
			}
			if err != nil {
				f.Entries.Set(nil)
				f.State.Set(LoadError)
				f.Err.Set(err.Error())
				return
			}
			f.Entries.Set(out)
			f.State.Set(LoadLoaded)
			f.Err.Set("")
		})
	})
}

// toggleResourceTreeDir expands or collapses a subdirectory inline in a Volume
// or Image file tree, lazy-loading its entries on first expand.
func (a *App) toggleResourceTreeDir(f *resourceFilesState, relDir string) {
	relDir = cleanContainerPath(relDir)
	if f.Expanded.Peek()[relDir] {
		updateMap(f.Expanded, func(m map[string]bool) { delete(m, relDir) })
		return
	}
	updateMap(f.Expanded, func(m map[string]bool) { m[relDir] = true })
	if _, cached := f.Children.Peek()[relDir]; cached {
		return
	}
	if f.LoadingDirs.Peek()[relDir] {
		return
	}

	seq := f.Seq
	cid := f.ContainerID.Peek()
	root := f.RootPath.Peek()
	localRoot := f.LocalRoot.Peek()
	updateMap(f.LoadingDirs, func(m map[string]bool) { m[relDir] = true })

	if cid != "" && a.engine != nil {
		absDir := joinUnderRoot(root, relDir)
		engine := a.engine
		timeout := a.timeout
		a.runAsync(func() {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			res, err := engine.Exec(ctx, cid, []string{"sh", "-c", containerListScript, "sh", absDir}, false)
			a.post(func() {
				if a.closed || seq != f.Seq {
					return
				}
				updateMap(f.LoadingDirs, func(m map[string]bool) { delete(m, relDir) })
				if err != nil || res.ExitCode != 0 {
					updateMap(f.Expanded, func(m map[string]bool) { delete(m, relDir) })
					return
				}
				entries := parseContainerListing(res.Output)
				updateMap(f.Children, func(m map[string][]fileEntry) { m[relDir] = entries })
			})
		})
		return
	}

	if localRoot != "" {
		absLocal := filepath.Join(localRoot, filepath.FromSlash(strings.TrimPrefix(relDir, "/")))
		a.runAsync(func() {
			out, err := listLocalDirEntries(absLocal)
			a.post(func() {
				if a.closed || seq != f.Seq {
					return
				}
				updateMap(f.LoadingDirs, func(m map[string]bool) { delete(m, relDir) })
				if err != nil {
					updateMap(f.Expanded, func(m map[string]bool) { delete(m, relDir) })
					return
				}
				updateMap(f.Children, func(m map[string][]fileEntry) { m[relDir] = out })
			})
		})
	}
}

func (a *App) previewResourceFile(f *resourceFilesState, relPath string) {
	relPath = cleanContainerPath(relPath)
	if f.previewCan != nil {
		f.previewCan()
		f.previewCan = nil
	}
	f.PreviewSeq++
	seq := f.PreviewSeq
	f.Selected.Set(relPath)
	f.Preview.Set("")
	f.PreviewNote.Set("")
	f.PreviewErr.Set("")

	cid := f.ContainerID.Peek()
	root := f.RootPath.Peek()
	localRoot := f.LocalRoot.Peek()

	if cid != "" {
		if a.engine == nil {
			f.PreviewLoad.Set(LoadError)
			f.PreviewErr.Set("Docker is not configured: no engine is available.")
			return
		}
		absPath := joinUnderRoot(root, relPath)
		f.PreviewLoad.Set(LoadLoading)
		ctx, cancel := context.WithTimeout(context.Background(), a.timeout)
		f.previewCan = cancel
		engine := a.engine
		a.runAsync(func() {
			defer cancel()
			rc, err := engine.CopyFromContainer(ctx, cid, absPath)
			if err != nil {
				a.post(func() {
					if a.closed || seq != f.PreviewSeq {
						return
					}
					f.previewCan = nil
					f.PreviewLoad.Set(LoadError)
					f.PreviewErr.Set(docker.UserMessage(err))
				})
				return
			}
			text, note, readErr := readTarFilePreview(rc, maxFilePreviewBytes)
			_ = rc.Close()
			a.post(func() {
				if a.closed || seq != f.PreviewSeq {
					return
				}
				f.previewCan = nil
				if readErr != nil {
					f.PreviewLoad.Set(LoadError)
					f.PreviewErr.Set(readErr.Error())
					return
				}
				f.Preview.Set(text)
				f.PreviewNote.Set(note)
				f.PreviewLoad.Set(LoadLoaded)
				f.PreviewErr.Set("")
			})
		})
		return
	}

	if localRoot == "" {
		return
	}
	absLocal := filepath.Join(localRoot, filepath.FromSlash(strings.TrimPrefix(relPath, "/")))
	f.PreviewLoad.Set(LoadLoading)
	a.runAsync(func() {
		fi, err := os.Stat(absLocal)
		var text, note string
		if err == nil {
			if fi.IsDir() {
				note = "Selected path is a directory."
			} else if fi.Size() > maxFilePreviewBytes {
				note = fmt.Sprintf("File is too large to preview (%s; limit %s).", formatBytes(fi.Size()), formatBytes(maxFilePreviewBytes))
			} else {
				data, rErr := os.ReadFile(absLocal)
				err = rErr
				if err == nil {
					if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
						note = fmt.Sprintf("Binary file (%s) cannot be previewed as text.", formatBytes(int64(len(data))))
					} else {
						text = string(data)
					}
				}
			}
		}
		a.post(func() {
			if a.closed || seq != f.PreviewSeq {
				return
			}
			if err != nil {
				f.PreviewLoad.Set(LoadError)
				f.PreviewErr.Set(err.Error())
				return
			}
			f.Preview.Set(text)
			f.PreviewNote.Set(note)
			f.PreviewLoad.Set(LoadLoaded)
			f.PreviewErr.Set("")
		})
	})
}

func (a *App) downloadResourceFile(f *resourceFilesState, relPath string) {
	cid := f.ContainerID.Peek()
	if cid == "" || a.engine == nil {
		return
	}
	absPath := joinUnderRoot(f.RootPath.Peek(), relPath)
	leaf := path.Base(absPath)
	if leaf == "" || leaf == "/" || leaf == "." {
		leaf = "file"
	}
	engine := a.engine
	a.runAsync(func() {
		dst, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "Download file",
			DefaultPath: leaf,
		})
		if err != nil || strings.TrimSpace(dst) == "" {
			if err != nil {
				a.post(func() {
					if !a.closed {
						a.notice.Set(notice{text: "Could not open save dialog: " + err.Error(), err: true})
					}
				})
			}
			return
		}
		rc, err := engine.CopyFromContainer(context.Background(), cid, absPath)
		if err != nil {
			a.post(func() {
				if !a.closed {
					a.notice.Set(notice{text: "Could not download " + leaf + ": " + docker.UserMessage(err), err: true})
				}
			})
			return
		}
		defer func() { _ = rc.Close() }()
		written, saveErr := extractFirstRegularFile(rc, dst)
		a.post(func() {
			if a.closed {
				return
			}
			if saveErr != nil {
				a.notice.Set(notice{text: "Could not save " + leaf + ": " + saveErr.Error(), err: true})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Downloaded %s (%s) to %s.", leaf, formatBytes(written), dst)})
			}
		})
	})
}

// resourceFilesView renders the OrbStack-style split expandable file tree
// (Name, Date Modified, Size, Kind + line-numbered preview pane) for a Volume
// or Image.
func (a *App) resourceFilesView(keyPrefix string, f *resourceFilesState, emptyTitle, emptyBody, emptyAction string, onEmptyAction func()) {
	lang := a.lang.Peek()
	ui.Dynamic(func() {
		cid := f.ContainerID.Get()
		localRoot := f.LocalRoot.Get()
		if cid == "" && localRoot == "" {
			feedback.EmptyState("folder-open", emptyTitle, emptyBody, emptyAction, onEmptyAction)
			return
		}
		cur := f.RelPath.Get()
		state := f.State.Get()
		errMsg := f.Err.Get()
		entries := f.Entries.Get()
		expanded := f.Expanded.Get()
		children := f.Children.Get()
		loadingDirs := f.LoadingDirs.Get()
		filterQ := f.Filter.Get()
		sel := f.Selected.Get()
		prevLoad := f.PreviewLoad.Get()
		prevErr := f.PreviewErr.Get()
		prevNote := f.PreviewNote.Get()
		prevText := f.Preview.Get()

		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			a.sectionHeading("Files", "folder-open")
			fileTreeBreadcrumb(keyPrefix, cur, func(dir string) { a.loadResourceFiles(f, dir) })
			input.SearchInput(f.Filter, input.SearchInputOptions{Placeholder: tr(lang, "Filter files")}).Key(keyPrefix+"-filter").Style(s.Width(160), s.MinWidth(100))
			button.IconLabel(tr(lang, "Root"), "folder", func() { a.loadResourceFiles(f, "/") }).Key(keyPrefix+"-root").Style(s.Height(26), s.Padding(2, 8))
			button.IconLabel(tr(lang, "Up"), "arrow-up", func() {
				c := cleanContainerPath(f.RelPath.Peek())
				if c != "/" {
					a.loadResourceFiles(f, path.Dir(c))
				}
			}).Key(keyPrefix+"-up").Disabled(func() bool { return cleanContainerPath(f.RelPath.Get()) == "/" }).Style(s.Height(26), s.Padding(2, 8))
			button.RefreshButton(tr(lang, "Refresh files"), func() bool { return f.State.Get() == LoadLoading }, func() { a.loadResourceFiles(f, f.RelPath.Peek()) }).Key(keyPrefix+"-refresh").Style(s.Height(26), s.Padding(2, 8))
		})

		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(10)).Children(func() {
			// Left pane: expandable Finder-style file tree.
			layout.Panel(func() {
				switch state {
				case LoadIdle, LoadLoading:
					ui.Text(tr(lang, "Loading files…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				case LoadError:
					ui.Text(errMsg).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
					button.Solid(tr(lang, "Retry"), func() { a.loadResourceFiles(f, f.RelPath.Peek()) })
					return
				}
				if len(entries) == 0 {
					ui.Text(tr(lang, "This directory is empty.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				rows := flattenFileTree(cur, entries, expanded, children, loadingDirs, filterQ)
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Padding(2, 8, 4, 8), s.NoShrink(true), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					typography.Caption(tr(lang, "Name")).Style(s.Grow(1), s.Basis(0), s.FontWeight(600))
					typography.Caption(tr(lang, "Date Modified")).Style(s.Width(112), s.NoShrink(true), s.FontWeight(600))
					typography.Caption(tr(lang, "Size")).Style(s.Width(62), s.NoShrink(true), s.TextAlign(s.End), s.FontWeight(600))
					typography.Caption(tr(lang, "Kind")).Style(s.Width(50), s.NoShrink(true), s.FontWeight(600))
				})
				if len(rows) == 0 {
					ui.Text(tr(lang, "No files match the filter.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Padding(8))
					return
				}
				ui.List(rows, func(r fileTreeRow) string { return r.FullPath }, func(r fileTreeRow, _ ui.ListRow) {
					renderFileTreeRow(
						keyPrefix+"-entry",
						lang,
						r,
						sel,
						false,
						func(dir string) { a.toggleResourceTreeDir(f, dir) },
						func(dir string) { a.loadResourceFiles(f, dir) },
						func(file string) { a.previewResourceFile(f, file) },
					)
				}).Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Label("Resource files")
			}).Style(s.Grow(3), s.Basis(0), s.MinWidth(280), s.Height(s.Fill), s.Padding(8, 10), s.Gap(4))

			// Right pane: line-numbered file preview.
			layout.Panel(func() {
				if sel == "" {
					ui.Text(tr(lang, "Select a file to preview its contents.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.NoShrink(true), s.Padding(0, 0, 4, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					typography.Caption(sel).Style(s.Font("monospace"), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(sel)
					if cid != "" {
						button.IconLabel(tr(lang, "Download"), "download", func() { a.downloadResourceFile(f, sel) }).Key(keyPrefix+"-download").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
					}
					if prevLoad == LoadLoaded && prevNote == "" {
						button.CopyButton(tr(lang, "Copy"), prevText, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
					}
				})
				switch prevLoad {
				case LoadLoading:
					ui.Text(tr(lang, "Loading file…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				case LoadError:
					ui.Text(prevErr).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
				case LoadLoaded:
					if prevNote != "" {
						ui.Text(prevNote).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.35))
						return
					}
					if prevText == "" {
						ui.Text(tr(lang, "(empty file)")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						return
					}
					renderCodePreview(prevText)
				}
			}).Style(s.Grow(2), s.Basis(0), s.MinWidth(220), s.Height(s.Fill), s.Padding(8, 10), s.Gap(6))
		})
	})
}
