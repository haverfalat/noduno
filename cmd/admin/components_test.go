package main

import (
	"io"
	"reflect"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"noduno/internal/protocol"
)

func TestSharedSelectionAndFiltering(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	list := newRecordList([]string{"Name"}, "Empty")
	list.set([]record{{key: "a", cells: []cell{value("Alpha")}}, {key: "b", cells: []cell{value("Beta")}}, {key: "c", cells: []cell{value("Gamma")}}})
	list.selectRow(0, 0)
	list.selectRow(2, fyne.KeyModifierShift)
	if got := list.selection.selected(list.sourceKeys()); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatal(got)
	}
	list.selectRow(1, fyne.KeyModifierControl)
	if got := list.selection.selected(list.sourceKeys()); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatal(got)
	}
	list.filter("Gamma")
	if len(list.rows) != 1 || list.rows[0].key != "c" {
		t.Fatal(list.rows)
	}
	list.filter("")
	if got := list.selection.selected(list.sourceKeys()); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatal("filter lost selection", got)
	}
	list.sortColumn = 0
	list.descending = true
	list.rebuild()
	if list.rows[0].key != "c" {
		t.Fatal("sort failed")
	}
	list.list.TypedShortcut(&fyne.ShortcutSelectAll{})
	if len(list.selection.selected(list.sourceKeys())) != 3 {
		t.Fatal("select all failed")
	}
}
func TestWorkspaceContextAndSessionCleanup(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &dashboard{Window: a.NewWindow("Noduno")}
	b.data.Groups = []protocol.Group{{Name: "Lab", Manage: true}}
	b.data.Devices = []protocol.Device{
		{ID: 1, Machine: protocol.Machine{Host: "Mac"}, Group: "Lab", Online: true, Report: &protocol.Report{Capabilities: []string{"terminal", "files"}}},
		{ID: 2, Machine: protocol.Machine{Host: "Linux"}, Group: "Lab", Online: true, Report: &protocol.Report{Capabilities: []string{"terminal", "files"}}},
	}
	closed := 0
	factory := func(d protocol.Device) sessionView {
		scope := newScope()
		scope.add(func() { closed++ })
		return sessionView{scope: scope, content: widget.NewLabel(d.Host)}
	}
	first := &computerWindow{Window: a.NewWindow("Mac"), device: b.data.Devices[0], tabs: newScrollNav()}
	second := &computerWindow{Window: a.NewWindow("Linux"), device: b.data.Devices[1], tabs: newScrollNav()}
	terminal := b.newWorkspace(first, "terminal", "Terminal", factory)
	files := b.newWorkspace(first, "files", "Files", factory)
	other := b.newWorkspace(second, "terminal", "Terminal", factory)
	first.tabs.Append(terminal.item)
	first.tabs.Append(files.item)
	second.tabs.Append(other.item)
	first.SetContent(first.tabs)
	second.SetContent(second.tabs)
	first.Show()
	second.Show()
	terminal.start()
	terminal.start()
	files.start()
	other.start()
	first.tabs.Select(terminal.item)
	first.tabs.Select(files.item)
	b.selectDevice(2)
	if first.device.ID != 1 || second.device.ID != 2 || len(terminal.views) != 2 || len(files.views) != 1 || closed != 0 {
		t.Fatal("computer contexts or sessions changed")
	}
	item := terminal.documents.Items[0]
	terminal.documents.Remove(item)
	terminal.documents.OnClosed(item)
	if closed != 1 || len(terminal.views) != 1 {
		t.Fatal("tab close did not clean session")
	}
	terminal.close()
	files.close()
	if closed != 3 || len(other.views) != 1 {
		t.Fatal("closing one computer affected another")
	}
	terminal.close()
	if closed != 3 {
		t.Fatal("session cleaned twice")
	}
	other.close()
	if closed != 4 {
		t.Fatal("second computer cleanup failed")
	}

}
func TestScopeLateConnectionCleanup(t *testing.T) {
	scope := newScope()
	scope.close()
	closed := 0
	scope.add(func() { closed++ })
	if closed != 1 {
		t.Fatal("late connection survived closed view")
	}
}

func TestClosedTerminalReaderEnds(t *testing.T) {
	reader, writer := io.Pipe()
	reader.Close()
	writer.Close()
	_, err := (terminalReader{reader}).Read(make([]byte, 16))
	if err != io.EOF {
		t.Fatalf("closed terminal must terminate reader, got %v", err)
	}
}
