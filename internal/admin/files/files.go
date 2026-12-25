package files

import (
	"fmt"
	"noduno/internal/admin/state"
	"noduno/internal/admin/ui"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

type fileBrowser struct {
	fyne.Window
	env        *state.Env
	device     int64
	generation uint64
	path       *widget.Entry
	list       *ui.RecordList
	scope      *state.ViewScope
	entries    []protocol.FileEntry
	status     *widget.Label
	ctrlMu     sync.Mutex
	ctrlStream *client.Stream
}

func NewView(env *state.Env, d protocol.Device) state.SessionView {
	return NewViewAt(env, d, "")
}

func NewViewAt(env *state.Env, d protocol.Device, initialPath string) state.SessionView {
	parent := env.DeviceWindow(d.ID)
	f := &fileBrowser{Window: parent, env: env, device: d.ID, scope: state.NewScope(), path: widget.NewEntry(), status: widget.NewLabel("")}
	if initialPath != "" {
		f.path.SetText(initialPath)
	}

	f.scope.Add(func() {
		f.ctrlMu.Lock()
		st := f.ctrlStream
		f.ctrlStream = nil
		f.ctrlMu.Unlock()
		if st != nil {
			_ = st.Close()
		}
	})

	f.list = ui.NewRecordList([]string{"Name", "Size", "Permissions", "Modified"}, "No files to display")
	f.path.SetPlaceHolder("Filesystem roots")
	f.path.OnSubmitted = func(string) { f.refresh() }
	search := ui.NewSearch("Search files", func(text string) { f.list.Filter(text) })
	path := container.NewBorder(nil, nil, container.NewHBox(widget.NewButton("Up", func() { f.path.SetText(RemoteParent(f.path.Text)); f.refresh() }), widget.NewButton("Roots", func() { f.path.SetText(""); f.refresh() })), widget.NewButton("Go", f.refresh), f.path)
	actions := container.NewHBox(widget.NewButton("Open Local", f.openSelected), widget.NewButton("Open Remote", f.openRemote), widget.NewButton("Upload", f.upload), widget.NewButton("Upload folder", f.uploadFolder), widget.NewButton("New file", f.newFile), widget.NewButton("Edit", f.edit), widget.NewButton("Download", f.download), widget.NewButton("New folder", func() {
		f.prompt("New folder", func(name string) { f.operation(protocol.FilesFrame{Op: "mkdir", Path: RemoteJoin(f.path.Text, name)}) })
	}),
		widget.NewButton("Rename", func() {
			f.single(func(src string) {
				f.prompt("Rename to", func(name string) {
					f.operation(protocol.FilesFrame{Op: "rename", Path: src, Destination: RemoteJoin(f.path.Text, name)})
				})
			})
		}),
		widget.NewButton("Delete", func() {
			paths := f.selection()
			if len(paths) == 0 {
				return
			}
			dialog.ShowConfirm("Delete", "Permanently delete the selected files and folders?", func(ok bool) {
				if ok {
					f.operation(protocol.FilesFrame{Op: "delete", Paths: paths})
				}
			}, f)
		}), widget.NewButton("Copy", func() {
			paths := f.selection()
			if len(paths) == 1 {
				f.prompt("Full destination path", func(dst string) { f.operation(protocol.FilesFrame{Op: "copy", Path: paths[0], Destination: dst}) })
			} else if len(paths) > 1 {
				f.prompt("Destination folder", func(dst string) { f.operation(protocol.FilesFrame{Op: "copy", Paths: paths, Destination: dst}) })
			}
		}),
		widget.NewButton("Move", func() {
			paths := f.selection()
			if len(paths) == 1 {
				f.prompt("Full destination path", func(dst string) { f.operation(protocol.FilesFrame{Op: "move", Path: paths[0], Destination: dst}) })
			} else if len(paths) > 1 {
				f.prompt("Destination folder", func(dst string) { f.operation(protocol.FilesFrame{Op: "move", Paths: paths, Destination: dst}) })
			}
		}),
		widget.NewButton("ZIP", func() {
			paths := f.selection()
			if len(paths) > 0 {
				f.prompt("Archive filename", func(name string) {
					f.operation(protocol.FilesFrame{Op: "zip", Paths: paths, Destination: RemoteJoin(f.path.Text, name)})
				})
			}
		}),
		widget.NewButton("Extract", func() {
			f.single(func(src string) {
				f.prompt("New extraction directory", func(dst string) { f.operation(protocol.FilesFrame{Op: "extract", Path: src, Destination: dst}) })
			})
		}))
	allActions := append([]fyne.CanvasObject{}, actions.Objects...)
	if len(actions.Objects) > 7 {
		var items []*fyne.MenuItem
		for _, object := range actions.Objects[7:] {
			button := object.(*widget.Button)
			items = append(items, fyne.NewMenuItem(button.Text, button.OnTapped))
		}
		actions.Objects = actions.Objects[:7]
		var more *widget.Button
		more = widget.NewButton("More", func() {
			menu := widget.NewPopUpMenu(fyne.NewMenu("", items...), f.Canvas())
			menu.ShowAtPosition(fyne.CurrentApp().Driver().AbsolutePositionForObject(more).Add(fyne.NewPos(0, more.Size().Height)))
		})
		actions.Add(more)
	}
	f.list.Menu = func() []*fyne.MenuItem {
		var items []*fyne.MenuItem
		sel := f.selection()
		if len(sel) == 1 {
			for _, e := range f.entries {
				if e.Path == sel[0] {
					if e.Dir {
						p := e.Path
						items = append(items, fyne.NewMenuItem("Open folder", func() { f.path.SetText(p); f.refresh() }))
						items = append(items, fyne.NewMenuItem("Open Remote", f.openRemote))
					} else {
						items = append(items, fyne.NewMenuItem("Open Local", f.openSelected))
						items = append(items, fyne.NewMenuItem("Open Remote", f.openRemote))
						items = append(items, fyne.NewMenuItem("Edit", f.edit))
					}
					items = append(items, fyne.NewMenuItemSeparator())
					break
				}
			}
		}
		for _, object := range allActions {
			if button, ok := object.(*widget.Button); ok {
				items = append(items, fyne.NewMenuItem(button.Text, button.OnTapped))
			}
		}
		items = append(items, fyne.NewMenuItemSeparator(), fyne.NewMenuItem("Refresh", f.refresh))
		return items
	}
	content := container.NewPadded(container.NewBorder(container.NewVBox(path, search, actions), f.status, nil, nil, f.list.Container))
	f.refresh()
	return state.SessionView{Scope: f.scope, Content: content}
}

func (f *fileBrowser) prompt(title string, done func(string)) {
	field := widget.NewEntry()
	dialog.ShowForm(title, "Continue", "Cancel", []*widget.FormItem{widget.NewFormItem("Path", field)}, func(ok bool) {
		if ok && field.Text != "" {
			done(field.Text)
		}
	}, f)
}
func (f *fileBrowser) selection() []string {
	return f.list.Selection.Selected(f.list.SourceKeys())
}
func (f *fileBrowser) single(done func(string)) {
	paths := f.selection()
	if len(paths) != 1 {
		dialog.ShowInformation("Select a file", "Select exactly one item.", f)
		return
	}
	done(paths[0])
}
func (f *fileBrowser) connect(run func(*client.Stream) error, done func()) {
	go func() {
		f.ctrlMu.Lock()
		var err error
		for attempt := 0; attempt < 2; attempt++ {
			if f.scope.Closed() {
				f.ctrlMu.Unlock()
				return
			}
			if f.ctrlStream == nil {
				st, openErr := f.env.API.OpenSession(f.device, "files")
				if openErr != nil {
					err = openErr
					break
				}
				f.ctrlStream = st
			}
			err = run(f.ctrlStream)
			if err == nil {
				break
			}
			_ = f.ctrlStream.Close()
			f.ctrlStream = nil
		}
		f.ctrlMu.Unlock()
		f.scope.Update(func() {
			if err != nil {
				f.status.SetText(err.Error())
				dialog.ShowError(err, f)
			} else if done != nil {
				done()
			}
		})
	}()
}
func (f *fileBrowser) refresh() {
	f.generation++
	generation := f.generation
	path := f.path.Text
	f.status.SetText("Loading…")
	var entries []protocol.FileEntry
	f.connect(func(stream *client.Stream) error {
		stream.SetReadDeadline(time.Now().Add(20 * time.Second))
		if err := stream.WriteJSON(protocol.FilesFrame{Op: "list", Path: path}); err != nil {
			return err
		}
		for {
			var response protocol.FilesFrame
			if err := stream.ReadJSON(&response); err != nil {
				return err
			}
			if response.Error != "" {
				return fmt.Errorf("%s", response.Error)
			}
			entries = append(entries, response.Entries...)
			if response.Done {
				return nil
			}
		}
	}, func() {
		if generation != f.generation {
			return
		}
		f.entries = entries
		var rows []ui.Record
		for _, entry := range entries {
			bytes := TransferSize(entry.Size)
			if entry.Dir {
				bytes = "Folder"
			}
			modified := ""
			if entry.ModTime > 0 {
				modified = time.Unix(entry.ModTime, 0).Format("2006-01-02 15:04")
			}
			activate := func() { f.edit() }
			if entry.Dir {
				activate = func() { f.path.SetText(entry.Path); f.refresh() }
			}
			displayName := entry.Name
			if entry.Dir {
				displayName = "[DIR] " + entry.Name
			}
			rows = append(rows, ui.Record{Key: entry.Path, Cells: []ui.Cell{ui.Value(displayName), {Text: bytes, SortValue: fmt.Sprintf("%020d", entry.Size)}, ui.Value(entry.Mode), ui.Value(modified)}, Activate: activate})
		}
		f.list.Set(rows)
		f.status.SetText(fmt.Sprintf("%d items", len(entries)))
	})
}
func (f *fileBrowser) operation(req protocol.FilesFrame) {
	f.status.SetText("Working…")
	f.connect(func(stream *client.Stream) error {
		if err := stream.WriteJSON(req); err != nil {
			return err
		}
		var response protocol.FilesFrame
		if err := stream.ReadJSON(&response); err != nil {
			return err
		}
		if response.Error != "" {
			return fmt.Errorf("%s", response.Error)
		}
		return nil
	}, f.refresh)
}
