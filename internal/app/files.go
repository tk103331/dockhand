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
// "link|type|size|mtime|name" format used by Kiri's container file browser.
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

// filesState holds the container Files tab state.
type filesState struct {
	Path        *ui.Signal[string]
	Entries     *ui.Signal[[]fileEntry]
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
					msg = fmt.Sprintf("Could not list %s (exit code %d).", dir, res.ExitCode)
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

// filesSection draws the container filesystem browser and text preview pane.
func (a *App) filesSection() {
	f := &a.detail.files
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		sectionHeading("Container files", "folder-open")
		ui.Dynamic(func() {
			cur := f.Path.Get()
			ui.Text(cur).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(cur)
		})
		ui.Spacer()
		button.IconLabel("Root", "folder", func() { a.loadFiles("/") }).Key("files-root").Style(s.Height(28), s.Padding(2, 8))
		button.IconLabel("Up", "arrow-up", func() {
			cur := cleanContainerPath(f.Path.Get())
			if cur != "/" {
				a.loadFiles(path.Dir(cur))
			}
		}).Key("files-up").Disabled(func() bool { return cleanContainerPath(f.Path.Get()) == "/" }).Style(s.Height(28), s.Padding(2, 8))
		button.IconLabel("Upload", "upload", a.uploadFileToContainer).Key("files-upload").Style(s.Height(28), s.Padding(2, 8))
		button.RefreshButton("Refresh files", func() bool { return f.State.Get() == LoadLoading }, func() { a.loadFiles(f.Path.Get()) }).Key("files-refresh").Style(s.Height(28), s.Padding(2, 8))
	})

	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(10)).Children(func() {
		// Left pane: directory listing.
		layout.Panel(func() {
			ui.Dynamic(func() {
				switch f.State.Get() {
				case LoadIdle, LoadLoading:
					ui.Text("Loading files…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				case LoadError:
					ui.Text(f.Err.Get()).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
					button.Solid("Retry files", func() { a.loadFiles(f.Path.Get()) })
					return
				}
				entries := f.Entries.Get()
				if len(entries) == 0 {
					ui.Text("This directory is empty.").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				curDir := cleanContainerPath(f.Path.Get())
				ui.List(entries, func(e fileEntry) string { return curDir + "/" + e.Name }, func(e fileEntry, _ ui.ListRow) {
					fullPath := path.Join(curDir, e.Name)
					glyph := "file-text"
					if e.Dir {
						glyph = "folder"
					}
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(2, 4)).Children(func() {
						ui.Icon(icon.Must(glyph)).Style(s.Size(14, 14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						label := e.Name
						if e.Dir {
							label += "/"
						}
						button.Ghost(label, func() {
							if e.Dir {
								a.loadFiles(fullPath)
							} else {
								a.previewFile(fullPath)
							}
						}).Key("file:"+fullPath).Style(s.Height(22), s.Padding(1, 4), s.Grow(1), s.Basis(0), s.TextAlign(s.Start), s.SingleLine(true), s.Ellipsis("…")).Tooltip(fullPath)
						if !e.Dir {
							ui.Text(formatBytes(e.Size)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						}
					})
				}).Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Label("Files")
			})
		}).Style(s.Grow(1), s.Basis(0), s.MinWidth(220), s.Height(s.Fill), s.Padding(8, 10), s.Gap(6))

		// Right pane: file preview.
		layout.Panel(func() {
			ui.Dynamic(func() {
				sel := f.Selected.Get()
				if sel == "" {
					ui.Text("Select a file to preview its contents.").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
					typography.Caption(sel).Style(s.Font("monospace"), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(sel)
					button.IconLabel("Download", "download", func() { a.downloadContainerFile(sel) }).Key("files-download").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
					ui.Show(func() bool { return f.PreviewLoad.Get() == LoadLoaded && f.PreviewNote.Get() == "" }, func() {
						button.CopyButton("Copy", f.Preview, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
					})
				})
				switch f.PreviewLoad.Get() {
				case LoadLoading:
					ui.Text("Loading file…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				case LoadError:
					ui.Text(f.PreviewErr.Get()).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
				case LoadLoaded:
					if note := f.PreviewNote.Get(); note != "" {
						ui.Text(note).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.35))
						return
					}
					text := f.Preview.Get()
					if text == "" {
						ui.Text("(empty file)").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						return
					}
					lines := strings.Split(text, "\n")
					ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
							for _, ln := range lines {
								ui.Text(ln).Style(s.Font("monospace"), s.FontSize(11.5))
							}
						})
					})
				}
			})
		}).Style(s.Grow(1), s.Basis(0), s.MinWidth(220), s.Height(s.Fill), s.Padding(8, 10), s.Gap(6))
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
	a.runAsync(func() {
		dst, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "Download file from container",
			DefaultPath: leaf,
		})
		if err != nil {
			a.post(func() {
				if !a.closed {
					a.notice.Set(notice{text: "Could not open save dialog: " + err.Error(), err: true})
				}
			})
			return
		}
		if strings.TrimSpace(dst) == "" {
			return
		}
		rc, err := engine.CopyFromContainer(context.Background(), id, clean)
		if err != nil {
			a.post(func() {
				if !a.closed {
					a.notice.Set(notice{text: "Could not download " + clean + ": " + docker.UserMessage(err), err: true})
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
				a.notice.Set(notice{text: "Could not save " + clean + ": " + saveErr.Error(), err: true})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Downloaded %s (%s) to %s.", leaf, formatBytes(written), dst)})
			}
		})
	})
}

func extractFirstRegularFile(r io.Reader, dstPath string) (int64, error) {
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
			f, err := os.Create(dstPath)
			if err != nil {
				return 0, err
			}
			n, cpErr := io.Copy(f, tr)
			closeErr := f.Close()
			if cpErr != nil {
				_ = os.Remove(dstPath)
				return 0, cpErr
			}
			if closeErr != nil {
				_ = os.Remove(dstPath)
				return 0, closeErr
			}
			return n, nil
		}
	}
}

// uploadFileToContainer prompts for a local file, wraps it in a single-file
// tar stream, and uploads it to the currently open container directory.
func (a *App) uploadFileToContainer() {
	id := a.detail.ID.Get()
	if id == "" || a.engine == nil {
		return
	}
	dir := cleanContainerPath(a.detail.files.Path.Get())
	engine := a.engine
	a.runAsync(func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title: "Upload file to " + dir,
		})
		if err != nil {
			a.post(func() {
				if !a.closed {
					a.notice.Set(notice{text: "Could not open file dialog: " + err.Error(), err: true})
				}
			})
			return
		}
		if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		srcPath := paths[0]
		data, readErr := os.ReadFile(srcPath)
		if readErr != nil {
			a.post(func() {
				if !a.closed {
					a.notice.Set(notice{text: "Could not read " + srcPath + ": " + readErr.Error(), err: true})
				}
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
			a.post(func() {
				if !a.closed {
					a.notice.Set(notice{text: "Could not prepare upload archive: " + err.Error(), err: true})
				}
			})
			return
		}
		_, _ = tw.Write(data)
		_ = tw.Close()

		upErr := engine.CopyToContainer(context.Background(), id, dir, &buf)
		a.post(func() {
			if a.closed {
				return
			}
			if upErr != nil {
				a.notice.Set(notice{text: "Could not upload " + base + ": " + docker.UserMessage(upErr), err: true})
				return
			}
			a.notice.Set(notice{text: fmt.Sprintf("Uploaded %s to %s.", base, dir)})
			a.loadFiles(dir)
		})
	})
}
