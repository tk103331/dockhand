package app

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

const (
	// maxFilePreviewBytes caps inline file previews so large binaries never stall the UI.
	maxFilePreviewBytes = 256 * 1024
)

// containerListScript lists one directory in a running container in the
// "link|type|size|mtime|name" format used by Dockhand's container file tree.
const containerListScript = `cd -- "$1" || exit 2
for f in .* *; do
  case "$f" in .|..) continue;; esac
  [ -e "$f" ] || [ -L "$f" ] || continue
  if [ -L "$f" ]; then l=L; else l=-; fi
  if s=$(stat -L -c '%F|%s|%Y' -- "$f" 2>/dev/null || stat -c '%F|%s|%Y' -- "$f" 2>/dev/null); then
    printf '%s|%s|%s\n' "$l" "$s" "$f"
  else
    if [ -d "$f" ]; then k=directory; else k="regular file"; fi
    printf '%s|%s|0|0|%s\n' "$l" "$k" "$f"
  fi
done`

// fileEntry is one row of a container directory listing.
type fileEntry struct {
	Name  string
	Dir   bool
	Link  bool
	Size  int64
	Mtime int64
}

// fileTreeRow is one flattened visible row in the expandable file tree.
type fileTreeRow struct {
	Index    int
	Entry    fileEntry
	FullPath string
	Depth    int
	Expanded bool
	Loading  bool
}

// filesState holds the container Files tab state, including inline expandable
// tree nodes, directory caches, filter query, and file preview.
type filesState struct {
	Path        *ui.Signal[string]
	Entries     *ui.Signal[[]fileEntry]
	Filter      *ui.Signal[string]
	Expanded    *ui.Signal[map[string]bool]
	Children    *ui.Signal[map[string][]fileEntry]
	LoadingDirs *ui.Signal[map[string]bool]
	State       *ui.Signal[LoadState]
	Err         *ui.Signal[string]
	Selected    *ui.Signal[string] // full path of previewed file
	Preview     *ui.Signal[string]
	PreviewNote *ui.Signal[string] // non-empty for binary or oversized files
	PreviewLoad *ui.Signal[LoadState]
	PreviewErr  *ui.Signal[string]
	Seq         int
	PreviewSeq  int
	cancel      context.CancelFunc
	previewCan  context.CancelFunc
}

func newFilesState() filesState {
	return filesState{
		Path:        ui.NewSignal("/"),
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

func (a *App) stopFiles() {
	f := &a.detail.files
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

// cleanContainerPath normalizes a POSIX path inside a container to an absolute
// path without ".." traversal.
func cleanContainerPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/"
	}
	c := path.Clean("/" + p)
	if !strings.HasPrefix(c, "/") {
		return "/"
	}
	return c
}

// breadcrumbParts splits an absolute POSIX path into clickable ancestor segments.
func breadcrumbParts(dir string) []struct{ Label, Path string } {
	dir = cleanContainerPath(dir)
	parts := []struct{ Label, Path string }{{Label: "/", Path: "/"}}
	if dir == "/" {
		return parts
	}
	cur := ""
	for _, seg := range strings.Split(strings.TrimPrefix(dir, "/"), "/") {
		if seg == "" {
			continue
		}
		cur += "/" + seg
		parts = append(parts, struct{ Label, Path string }{Label: seg, Path: cur})
	}
	return parts
}

// flattenFileTree builds the visible tree rows from rootDir, recursing into
// expanded subdirectories and optionally filtering by filename substring.
func flattenFileTree(
	rootDir string,
	rootEntries []fileEntry,
	expanded map[string]bool,
	children map[string][]fileEntry,
	loading map[string]bool,
	filter string,
) []fileTreeRow {
	rootDir = cleanContainerPath(rootDir)
	q := strings.ToLower(strings.TrimSpace(filter))
	var out []fileTreeRow

	var walk func(parent string, entries []fileEntry, depth int)
	walk = func(parent string, entries []fileEntry, depth int) {
		for _, e := range entries {
			full := path.Join(parent, e.Name)
			isExp := e.Dir && expanded[full]
			isLoad := e.Dir && loading[full]
			match := q == "" || strings.Contains(strings.ToLower(e.Name), q) || strings.Contains(strings.ToLower(full), q)
			if match {
				out = append(out, fileTreeRow{
					Index:    len(out),
					Entry:    e,
					FullPath: full,
					Depth:    depth,
					Expanded: isExp,
					Loading:  isLoad,
				})
			}
			if isExp {
				if sub, ok := children[full]; ok {
					walk(full, sub, depth+1)
				}
			}
		}
	}
	walk(rootDir, rootEntries, 0)
	return out
}

// parseContainerListing parses output from containerListScript into sorted
// entries (directories first, then alphabetical by name).
func parseContainerListing(out string) []fileEntry {
	var entries []fileEntry
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		parts := strings.SplitN(line, "|", 5)
		if len(parts) != 5 {
			continue
		}
		linkFlag, kind, sizeStr, mtimeStr, name := parts[0], parts[1], parts[2], parts[3], parts[4]
		if (linkFlag != "L" && linkFlag != "-") || name == "" {
			continue
		}
		sz, err := strconv.ParseInt(sizeStr, 10, 64)
		if err != nil {
			sz = 0
		}
		mt, _ := strconv.ParseInt(mtimeStr, 10, 64)
		entries = append(entries, fileEntry{
			Name:  name,
			Dir:   strings.EqualFold(kind, "directory"),
			Link:  linkFlag == "L",
			Size:  sz,
			Mtime: mt,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries
}

// loadFiles fetches the directory listing for dir inside the open container.
func (a *App) loadFiles(dir string) {
	d := &a.detail
	f := &d.files
	id := d.ID.Get()
	if id == "" {
		return
	}
	dir = cleanContainerPath(dir)
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.Seq++
	seq := f.Seq
	gen := a.detailGen
	f.Path.Set(dir)
	f.Expanded.Set(map[string]bool{})
	f.Children.Set(map[string][]fileEntry{})
	f.LoadingDirs.Set(map[string]bool{})
	f.Err.Set("")
	if a.engine == nil {
		f.State.Set(LoadError)
		f.Err.Set("Docker is not configured: no engine is available.")
		return
	}
	if ins := d.Inspect.Get(); ins.State != nil && !ins.State.Running {
		f.Entries.Set(nil)
		f.State.Set(LoadError)
		f.Err.Set("Start the container to browse its files.")
		return
	}
	f.State.Set(LoadLoading)
	ctx, cancel := context.WithTimeout(context.Background(), a.timeout)
	f.cancel = cancel
	engine := a.engine
	a.runAsync(func() {
		defer cancel()
		res, err := engine.Exec(ctx, id, []string{"sh", "-c", containerListScript, "sh", dir}, false)
		a.post(func() {
			if a.closed || gen != a.detailGen || seq != a.detail.files.Seq {
				return
			}
			a.detail.files.cancel = nil
			if err != nil {
				a.detail.files.Entries.Set(nil)
				a.detail.files.State.Set(LoadError)
				a.detail.files.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			if res.ExitCode != 0 {
				msg := strings.TrimSpace(res.Output)
				if msg == "" {
					msg = a.trf("Could not list %s (exit code %d).", dir, res.ExitCode)
				}
				a.detail.files.Entries.Set(nil)
				a.detail.files.State.Set(LoadError)
				a.detail.files.Err.Set(msg)
				return
			}
			a.detail.files.Entries.Set(parseContainerListing(res.Output))
			a.detail.files.State.Set(LoadLoaded)
			a.detail.files.Err.Set("")
		})
	})
}

// toggleContainerTreeDir expands or collapses a subdirectory inline in the
// container file tree, lazy-loading its children via Exec on first expand.
func (a *App) toggleContainerTreeDir(dir string) {
	d := &a.detail
	f := &d.files
	dir = cleanContainerPath(dir)
	if f.Expanded.Peek()[dir] {
		updateMap(f.Expanded, func(m map[string]bool) { delete(m, dir) })
		return
	}
	updateMap(f.Expanded, func(m map[string]bool) { m[dir] = true })
	if _, cached := f.Children.Peek()[dir]; cached {
		return
	}
	if f.LoadingDirs.Peek()[dir] {
		return
	}
	id := d.ID.Peek()
	if id == "" || a.engine == nil {
		return
	}
	seq := f.Seq
	gen := a.detailGen
	updateMap(f.LoadingDirs, func(m map[string]bool) { m[dir] = true })
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := engine.Exec(ctx, id, []string{"sh", "-c", containerListScript, "sh", dir}, false)
		a.post(func() {
			if a.closed || gen != a.detailGen || seq != a.detail.files.Seq {
				return
			}
			updateMap(a.detail.files.LoadingDirs, func(m map[string]bool) { delete(m, dir) })
			if err != nil || res.ExitCode != 0 {
				updateMap(a.detail.files.Expanded, func(m map[string]bool) { delete(m, dir) })
				if err != nil {
					a.notice.Set(notice{text: a.trf("Could not expand %s: %s", dir, docker.UserMessage(err)), err: true})
				}
				return
			}
			entries := parseContainerListing(res.Output)
			updateMap(a.detail.files.Children, func(m map[string][]fileEntry) { m[dir] = entries })
		})
	})
}

// previewFile reads a single file from the container via CopyFromContainer and
// renders its text preview when it is UTF-8 and within maxFilePreviewBytes.
func (a *App) previewFile(filePath string) {
	d := &a.detail
	f := &d.files
	id := d.ID.Get()
	if id == "" {
		return
	}
	filePath = cleanContainerPath(filePath)
	if f.previewCan != nil {
		f.previewCan()
		f.previewCan = nil
	}
	f.PreviewSeq++
	seq := f.PreviewSeq
	gen := a.detailGen
	f.Selected.Set(filePath)
	f.Preview.Set("")
	f.PreviewNote.Set("")
	f.PreviewErr.Set("")
	if a.engine == nil {
		f.PreviewLoad.Set(LoadError)
		f.PreviewErr.Set("Docker is not configured: no engine is available.")
		return
	}
	f.PreviewLoad.Set(LoadLoading)
	ctx, cancel := context.WithTimeout(context.Background(), a.timeout)
	f.previewCan = cancel
	engine := a.engine
	a.runAsync(func() {
		defer cancel()
		rc, err := engine.CopyFromContainer(ctx, id, filePath)
		if err != nil {
			a.post(func() {
				if a.closed || gen != a.detailGen || seq != a.detail.files.PreviewSeq {
					return
				}
				a.detail.files.previewCan = nil
				a.detail.files.PreviewLoad.Set(LoadError)
				a.detail.files.PreviewErr.Set(docker.UserMessage(err))
			})
			return
		}
		text, note, readErr := readTarFilePreview(rc, maxFilePreviewBytes)
		_ = rc.Close()
		a.post(func() {
			if a.closed || gen != a.detailGen || seq != a.detail.files.PreviewSeq {
				return
			}
			a.detail.files.previewCan = nil
			if readErr != nil {
				a.detail.files.PreviewLoad.Set(LoadError)
				a.detail.files.PreviewErr.Set(readErr.Error())
				return
			}
			a.detail.files.Preview.Set(text)
			a.detail.files.PreviewNote.Set(note)
			a.detail.files.PreviewLoad.Set(LoadLoaded)
			a.detail.files.PreviewErr.Set("")
		})
	})
}

// readTarFilePreview extracts the first regular file from a Docker archive
// stream, returning a note instead of text if the file is binary or exceeds max.
func readTarFilePreview(r io.Reader, max int64) (text string, note string, err error) {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return "", "File archive contained no readable file.", nil
		}
		if err != nil {
			return "", "", fmt.Errorf("could not read file archive: %w", err)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			return "", "Selected path is a directory.", nil
		case tar.TypeSymlink, tar.TypeLink:
			return "", "Symlink to " + hdr.Linkname, nil
		case tar.TypeReg, 0:
			if hdr.Size > max {
				return "", fmt.Sprintf("File is too large to preview (%s; limit %s).", formatBytes(hdr.Size), formatBytes(max)), nil
			}
			data, err := io.ReadAll(io.LimitReader(tr, max+1))
			if err != nil {
				return "", "", fmt.Errorf("could not read file contents: %w", err)
			}
			if int64(len(data)) > max {
				return "", fmt.Sprintf("File is too large to preview (limit %s).", formatBytes(max)), nil
			}
			if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
				return "", fmt.Sprintf("Binary file (%s) cannot be previewed as text.", formatBytes(int64(len(data)))), nil
			}
			return string(data), "", nil
		}
	}
}

// fileTreeBreadcrumb renders clickable ancestor segments for the current directory.
func fileTreeBreadcrumb(keyPrefix, curDir string, onNav func(string)) {
	parts := breadcrumbParts(curDir)
	ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Overflow(s.ClipX), s.Grow(1), s.Basis(0)).Children(func() {
		for i, seg := range parts {
			p := seg.Path
			if i > 0 {
				ui.Icon(icon.Must("chevron-right")).Style(s.Size(12, 12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
			isLast := i == len(parts)-1
			txtColor := s.Palette.TextMuted
			if isLast {
				txtColor = s.Palette.Text
			}
			button.Ghost(seg.Label, func() { onNav(p) }).
				Key(keyPrefix+"-bc:"+p).
				Style(s.Height(22), s.Padding(1, 5), s.Font("monospace"), s.FontSize(12), s.TextColor(txtColor), s.NoShrink(true)).
				Tooltip(p)
		}
	})
}

// renderFileTreeRow renders one OrbStack/Finder-style flush-left tree row with
// indentation, expand/collapse chevron, icon, name, modified date, size and kind.
func renderFileTreeRow(
	keyPrefix string,
	lang string,
	row fileTreeRow,
	selectedPath *ui.Signal[string],
	trailingSlash bool, wide *ui.Memo[bool],
	onToggleDir func(string),
	onOpenDir func(string),
	onSelectFile func(string),
) {
	fullPath := row.FullPath
	e := row.Entry
	// Selection only changes row styling. Reading it in the tree builder
	// would remount the list and reset its scroll position on every preview.
	selected := func() bool { return selectedPath.Get() == fullPath }
	rowBg := s.Transparent
	if row.Index%2 == 1 {
		rowBg = s.Palette.Background.Alpha(0.55)
	}
	rowStyle := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(3, 8), s.Radius(5), s.Dynamic(func() s.Attr {
		if selected() {
			return s.Background(s.Palette.Accent.Alpha(0.14))
		}
		return s.Of(s.Background(rowBg), s.Hover(s.Background(s.Palette.SurfaceHover)))
	}))
	ui.Row().Style(rowStyle).Children(func() {
		// Left section: indent + disclosure chevron + icon + left-aligned filename.
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Start), s.Gap(4)).Children(func() {
			if row.Depth > 0 {
				ui.Box().Style(s.Width(float32(min(row.Depth, 5)*13)), s.NoShrink(true))
			}
			if e.Dir {
				chev := "chevron-right"
				if row.Expanded {
					chev = "chevron-down"
				}
				button.IconButton("Toggle "+fullPath, chev, func() { onToggleDir(fullPath) }).
					Key(keyPrefix+"-exp:"+fullPath).
					Style(s.Size(18, 18), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.NoShrink(true)).
					Tooltip("Expand or collapse " + e.Name)
			} else {
				ui.Box().Style(s.Width(18), s.NoShrink(true))
			}

			glyph := "file-text"
			iconCol := s.Palette.TextMuted
			switch {
			case e.Dir && row.Expanded:
				glyph = "folder-open"
				iconCol = s.Palette.Accent
			case e.Dir:
				glyph = "folder"
				iconCol = s.Palette.Accent
			case e.Link:
				glyph = "link"
				iconCol = s.Palette.TextMuted
			}

			label := e.Name
			if e.Dir && trailingSlash {
				label += "/"
			}
			if row.Loading {
				label += " …"
			}

			// ButtonBase with Justify(Start) keeps icon + label flush left
			// instead of centered in the middle of the column.
			ui.ButtonBase().OnClick(func() {
				if e.Dir {
					onOpenDir(fullPath)
				} else {
					onSelectFile(fullPath)
				}
			}).Key(keyPrefix+":"+fullPath).Label(label).
				Style(
					s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(22),
					s.Padding(0, 4), s.Radius(4),
					s.Justify(s.Start), s.Align(s.Center), s.Gap(6),
					s.Background(s.Transparent),
				).Tooltip(fullPath).Children(func() {
				ui.Icon(icon.Must(glyph)).Style(s.Size(14, 14), s.TextColor(iconCol), s.NoShrink(true))
				nameStyle := s.Of(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0), s.TextAlign(s.Start))
				if e.Dir {
					nameStyle = s.Of(nameStyle, s.FontWeight(550))
				}
				ui.Text(label).Style(nameStyle, s.Dynamic(func() s.Attr {
					if selected() {
						return s.Of(s.TextColor(s.Palette.Accent), s.FontWeight(600))
					}
					return s.Attr{}
				}))
			})
		})

		// Right metadata columns: Date Modified, Size, Kind.
		ui.Show(wide, func() {
			ui.Text(formatFileMtime(e.Mtime)).Style(s.Width(112), s.NoShrink(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
		})
		sizeStr := ""
		if !e.Dir && !e.Link {
			sizeStr = formatBytes(e.Size)
		}
		ui.Text(sizeStr).Style(s.Width(62), s.NoShrink(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.TextAlign(s.End), s.SingleLine(true))
		ui.Show(wide, func() {
			ui.Text(tr(lang, fileEntryKind(e))).Style(s.Width(50), s.NoShrink(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

func (a *App) fileToolbar(key, title string, dir, filter *ui.Signal[string], state *ui.Signal[LoadState], load func(string), upload func()) {
	lang := a.lang.Peek()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
		a.sectionHeading(title, "folder-open")
		ui.Dynamic(func() { fileTreeBreadcrumb(key, dir.Get(), load) })
		filterField(filter, tr(lang, "Filter files")).Key(key+"-filter").Style(s.Width(155), s.MinWidth(105))
		command := func(label, glyph, suffix string, run func()) ui.Element {
			text := tr(lang, label)
			return toolbarAt(1220, text, glyph, run).Key(key + suffix)
		}
		atRoot := func() bool { return cleanContainerPath(dir.Get()) == "/" }
		command("Root", "folder", "-root", func() { load("/") }).Disabled(atRoot)
		command("Up", "arrow-up", "-up", func() { load(path.Dir(cleanContainerPath(dir.Peek()))) }).Disabled(atRoot)
		if upload != nil {
			command("Upload", "upload", "-upload", upload)
		}
		command("Refresh files", "refresh-cw", "-refresh", func() { load(dir.Peek()) }).Disabled(func() bool { return state.Get() == LoadLoading })
	})
}

// Measure the file pane itself so dragging the preview never squeezes out filenames.
func fileTreeHeader(lang string) *ui.Memo[bool] {
	header := ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Padding(2, 8, 4, 8), s.NoShrink(true), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0))
	size := header.Size()
	wide := ui.NewMemo(func() bool { return size.Get().Width >= 460 })
	header.Children(func() {
		typography.Caption(tr(lang, "Name")).Style(s.Grow(1), s.Basis(0), s.FontWeight(600))
		ui.Show(wide, func() {
			typography.Caption(tr(lang, "Date Modified")).Style(s.Width(112), s.NoShrink(true), s.FontWeight(600))
		})
		typography.Caption(tr(lang, "Size")).Style(s.Width(62), s.NoShrink(true), s.TextAlign(s.End), s.FontWeight(600))
		ui.Show(wide, func() { typography.Caption(tr(lang, "Kind")).Style(s.Width(50), s.NoShrink(true), s.FontWeight(600)) })
	})
	return wide
}

// filesSection draws the OrbStack/Finder-style container file tree and text preview pane.
func (a *App) filesSection() {
	lang := a.lang.Peek()
	f := &a.detail.files
	a.fileToolbar("files", "Container files", f.Path, f.Filter, f.State, a.loadFiles, a.uploadFileToContainer)
	leftPane := func() {
		layout.Panel(func() {
			ui.Dynamic(func() {
				switch f.State.Get() {
				case LoadIdle, LoadLoading:
					ui.Text(tr(lang, "Loading files…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				case LoadError:
					ui.Text(tr(lang, f.Err.Get())).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
					button.Solid(tr(lang, "Retry files"), func() { a.loadFiles(f.Path.Peek()) })
					return
				}
				entries := f.Entries.Get()
				if len(entries) == 0 {
					ui.Text(tr(lang, "This directory is empty.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				curDir := cleanContainerPath(f.Path.Get())
				rows := flattenFileTree(curDir, entries, f.Expanded.Get(), f.Children.Get(), f.LoadingDirs.Get(), f.Filter.Get())
				wide := fileTreeHeader(lang)
				if len(rows) == 0 {
					ui.Text(tr(lang, "No files match the filter.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Padding(8))
					return
				}
				ui.List(rows, func(r fileTreeRow) string { return r.FullPath }, func(r fileTreeRow, _ ui.ListRow) {
					renderFileTreeRow("file", lang, r, f.Selected, true, wide, a.toggleContainerTreeDir, a.loadFiles, a.previewFile)
				}).Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Label("Files")
			})
		}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8, 10), s.Gap(4))
	}

	rightPane := func() {
		layout.Panel(func() {
			ui.Dynamic(func() {
				sel := f.Selected.Get()
				if sel == "" {
					ui.Text(tr(lang, "Select a file to preview its contents.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				prevLoad := f.PreviewLoad.Get()
				prevErr := f.PreviewErr.Get()
				prevNote := f.PreviewNote.Get()
				prevText := f.Preview.Get()
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.NoShrink(true), s.Padding(0, 0, 4, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					typography.Caption(sel).Selectable().Style(s.Font("monospace"), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(sel)
					toolbarButton(tr(lang, "Download"), "download", func() { a.downloadContainerFile(sel) }).Key("files-download")
					if prevLoad == LoadLoaded && prevNote == "" {
						toolbarCopy(lang, "Copy", "copy", func() string { return prevText })
					}
				})
				switch prevLoad {
				case LoadLoading:
					ui.Text(tr(lang, "Loading file…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				case LoadError:
					ui.Text(trPreviewError(lang, prevErr)).Selectable().Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
				case LoadLoaded:
					if prevNote != "" {
						ui.Text(trPreviewNote(lang, prevNote)).Selectable().Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.35))
						return
					}
					if prevText == "" {
						ui.Text(tr(lang, "(empty file)")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						return
					}
					renderCodePreview(prevText)
				}
			})
		}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8, 10), s.Gap(6))
	}

	ui.SplitPercent(a.filePreviewPercent, leftPane, rightPane).
		Second().
		Gap(10).
		Handle(10).
		Limits(ui.SplitLimits{FirstMin: 260, SecondMin: 200}).
		Reset(40).
		Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0))
}

// renderCodePreview displays a text file with subtle right-aligned line numbers
// and unified multi-line text selection (excluding the line numbers).
func renderCodePreview(text string) {
	lines := strings.Split(text, "\n")
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Selectable().Label("File preview content").Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
			for i, ln := range lines {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
					ui.Text(strconv.Itoa(i+1)).Unselectable().Style(s.Width(32), s.NoShrink(true), s.Font("monospace"), s.FontSize(11), s.TextAlign(s.End), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
					ui.Text(ln).Style(s.Font("monospace"), s.FontSize(11.5), s.Grow(1), s.Basis(0))
				})
			}
		})
	})
}

// downloadContainerFile saves a container file to a user-selected host path by
// streaming the first regular file out of the Docker tar archive.
func (a *App) downloadContainerFile(containerPath string) {
	id := a.detail.ID.Get()
	if id == "" || a.engine == nil {
		return
	}
	clean := cleanContainerPath(containerPath)
	leaf := path.Base(clean)
	if leaf == "" || leaf == "/" || leaf == "." {
		leaf = "file"
	}
	engine := a.engine
	a.runDaemonTask(func(task daemonTask) {
		dst, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       a.tr("Download file from container"),
			DefaultPath: leaf,
		})
		if err != nil {
			task.post(func() {
				a.notice.Set(notice{text: a.trf("Could not open save dialog: %s", err), err: true})
			})
			return
		}
		if strings.TrimSpace(dst) == "" {
			return
		}
		rc, err := engine.CopyFromContainer(task.ctx, id, clean)
		if err != nil {
			task.post(func() {
				a.notice.Set(notice{text: a.trf("Could not download %s: %s", clean, docker.UserMessage(err)), err: true})
			})
			return
		}
		defer func() { _ = rc.Close() }()
		written, saveErr := extractFirstRegularFile(task.ctx, rc, dst)
		task.post(func() {
			if saveErr != nil {
				a.notice.Set(notice{text: a.trf("Could not save %s: %s", clean, saveErr), err: true})
			} else {
				a.notice.Set(notice{text: a.trf("Downloaded %s (%s) to %s.", leaf, formatBytes(written), dst)})
			}
		})
	})
}

func extractFirstRegularFile(ctx context.Context, r io.Reader, dstPath string) (int64, error) {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return 0, fmt.Errorf("archive contained no regular file")
		}
		if err != nil {
			return 0, err
		}
		if hdr.Typeflag == tar.TypeReg || hdr.Typeflag == 0 {
			return saveExport(ctx, dstPath, tr)
		}
	}
}

// Write beside the destination so a failed transfer, canceled task or full
// disk cannot truncate or remove an existing user file.
func saveExport(ctx context.Context, dst string, src io.Reader) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), ".dockhand-export-*")
	if err != nil {
		return 0, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	n, err := io.Copy(f, src)
	if err == nil {
		_ = f.Chmod(0o644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, err
	}
	if err = ctx.Err(); err != nil {
		return 0, err
	}
	if err = os.Rename(tmp, dst); err != nil {
		return 0, err
	}
	return n, nil
}

// uploadFileToContainer prompts for a local file, wraps it in a single-file
// tar stream, and uploads it to the currently open container directory.
func (a *App) uploadFileToContainer() {
	id := a.detail.ID.Get()
	if id == "" || a.engine == nil {
		return
	}
	dir := cleanContainerPath(a.detail.files.Path.Get())
	gen := a.detailGen
	engine := a.engine
	a.runDaemonTask(func(task daemonTask) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title: a.trf("Upload file to %s", dir),
		})
		if err != nil {
			task.post(func() {
				a.notice.Set(notice{text: a.trf("Could not open file dialog: %s", err), err: true})
			})
			return
		}
		if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		srcPath := paths[0]
		data, readErr := os.ReadFile(srcPath)
		if readErr != nil {
			task.post(func() {
				a.notice.Set(notice{text: a.trf("Could not read %s: %s", srcPath, readErr), err: true})
			})
			return
		}
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		base := filepath.Base(srcPath)
		if err := tw.WriteHeader(&tar.Header{
			Name: base,
			Mode: 0o644,
			Size: int64(len(data)),
		}); err != nil {
			task.post(func() {
				a.notice.Set(notice{text: a.trf("Could not prepare upload archive: %s", err), err: true})
			})
			return
		}
		_, _ = tw.Write(data)
		_ = tw.Close()

		upErr := engine.CopyToContainer(task.ctx, id, dir, &buf)
		task.post(func() {
			if upErr != nil {
				a.notice.Set(notice{text: a.trf("Could not upload %s: %s", base, docker.UserMessage(upErr)), err: true})
				return
			}
			a.notice.Set(notice{text: a.trf("Uploaded %s to %s.", base, dir)})
			if gen == a.detailGen && a.detail.files.Path.Peek() == dir {
				a.loadFiles(dir)
			}
		})
	})
}
