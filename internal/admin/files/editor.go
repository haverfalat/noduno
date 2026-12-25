package files

import (
	"bytes"
	"fmt"
	"noduno/internal/admin/ui"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func (f *fileBrowser) newFile() {
	f.prompt("New file", func(name string) { f.editor(RemoteJoin(f.path.Text, name), "") })
}
func (f *fileBrowser) edit() {
	f.single(func(path string) {
		var content bytes.Buffer
		f.connect(func(stream *client.Stream) error {
			if err := stream.WriteJSON(protocol.FilesFrame{Op: "download", Path: path}); err != nil {
				return err
			}
			for {
				var part protocol.FilesFrame
				if err := stream.ReadJSON(&part); err != nil {
					return err
				}
				if part.Error != "" {
					return fmt.Errorf("%s", part.Error)
				}
				if part.Total > 1<<20 {
					return fmt.Errorf("editor supports text files up to 1 MiB")
				}
				content.Write(part.Data)
				if len(part.Data) > 0 {
					if err := stream.WriteJSON(protocol.FilesFrame{Op: "ack", Offset: int64(content.Len())}); err != nil {
						return err
					}
				}
				if part.Done {
					break
				}
			}
			if !utf8.Valid(content.Bytes()) || bytes.ContainsRune(content.Bytes(), 0) {
				return fmt.Errorf("file is not UTF-8 text")
			}
			return nil
		}, func() { f.editor(path, content.String()) })
	})
}
func (f *fileBrowser) editor(path, text string) {
	window := fyne.CurrentApp().NewWindow(path + ", Editor, Noduno")
	window.SetIcon(ui.AppIcon)
	entry := widget.NewMultiLineEntry()
	entry.SetText(text)
	entry.TextStyle.Monospace = true
	status := widget.NewLabel("")
	save := widget.NewButton("Save", func() {
		if len(entry.Text) > 1<<20 {
			dialog.ShowInformation("File too large", "Editor limit is 1 MiB.", window)
			return
		}
		data := []byte(entry.Text)
		status.SetText("Saving…")
		f.connect(func(stream *client.Stream) error {
			if err := stream.WriteJSON(protocol.FilesFrame{Op: "write", Path: path, Data: data}); err != nil {
				return err
			}
			var reply protocol.FilesFrame
			if err := stream.ReadJSON(&reply); err != nil {
				return err
			}
			if reply.Error != "" {
				return fmt.Errorf("%s", reply.Error)
			}
			return nil
		}, func() { status.SetText("Saved"); f.refresh() })
	})
	window.SetContent(container.NewPadded(container.NewBorder(nil, container.NewBorder(nil, nil, status, save), nil, nil, entry)))
	window.Resize(fyne.NewSize(800, 600))
	window.Show()
}
