package main

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"noduno/internal/protocol"
)

func TestWindowsDesktopLabel(t *testing.T) {
	b := &dashboard{}
	b.data.Groups = []protocol.Group{{Name: "Lab", Manage: true}}
	d := protocol.Device{Machine: protocol.Machine{Host: "PC", OS: "windows"}, Group: "Lab", Online: true}
	check := func(want string) {
		t.Helper()
		if got := b.deviceRecords([]protocol.Device{d})[0].cells[3].text; got != want {
			t.Fatalf("OS label = %q, want %q", got, want)
		}
	}
	check("Windows")
	d.Report = &protocol.Report{Capabilities: []string{"terminal"}}
	check("Windows")
	d.Report.Capabilities = append(d.Report.Capabilities, "screen")
	check("Windows Desktop")
	d.Online = false
	check("Windows")
	d.Online = true
	b.data.Groups[0].Manage = false
	check("Windows")
}

func TestDeviceNavigation(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &dashboard{Window: a.NewWindow("Noduno"), details: map[int64]*computerWindow{}}
	b.tabs = container.NewAppTabs(container.NewTabItem("Devices", b.devicePage()), container.NewTabItem("Groups", b.groupPage()))
	b.SetContent(b.tabs)
	b.Resize(fyne.NewSize(1080, 680))
	b.Show()
	b.data.Groups = []protocol.Group{{Name: "Lab"}, {Name: "Office"}}
	b.data.Devices = []protocol.Device{
		{ID: 1, Machine: protocol.Machine{Host: "Library", OS: "darwin"}, Group: "Lab", Online: true},
		{ID: 2, Machine: protocol.Machine{Host: "Desktop", OS: "windows"}, Group: "Office"},
	}
	b.updateGroups()
	b.updateDevices()
	b.search.SetText("macOS")
	if len(b.devices.rows) != 1 || b.devices.rows[0].Host != "Library" {
		t.Fatal("platform search failed")
	}
	b.tabs.SelectIndex(1)
	b.groups.rows[1][3].action()
	if b.tabs.SelectedIndex() != 0 || len(b.devices.rows) != 1 || b.devices.rows[0].Host != "Desktop" {
		t.Fatal("group selection failed")
	}
	row := b.devices.list.CreateItem().(*recordRow)
	b.devices.list.UpdateItem(0, row)
	row.Tapped(nil)
	if b.devices.selected != 2 || len(b.details) != 0 {
		t.Fatal("single click should only select")
	}
	row.DoubleTapped(nil)
	first := b.details[2]
	tabTitles := map[string]bool{}
	for _, it := range first.tabs.Items {
		tabTitles[it.Text] = true
	}
	if len(first.tabs.Items) < 8 || !tabTitles["Terminal"] || !tabTitles["Files"] || !tabTitles["Remote Desktop"] || !tabTitles["Camera"] {
		t.Fatal("session tabs must belong to the computer window")
	}
	first.tabs.SelectIndex(3)
	updated := first.device
	updated.Report = &protocol.Report{Audio: protocol.AudioState{Outputs: []protocol.Output{{ID: "headset", Name: "Headset"}}}}
	b.updateWindow(first, updated)
	if first.tabs.SelectedIndex() != 3 || first.Canvas().Size().Width <= first.Canvas().Size().Height {
		t.Fatal("device refresh lost tab or landscape layout")
	}
	row.DoubleTapped(nil)
	b.deviceDetails(b.data.Devices[0])
	if first == nil || b.details[2] != first || len(b.details) != 2 {
		t.Fatal("expected one window per device")
	}
}

func TestWindowsTerminalLabel(t *testing.T) {
	zero, session := uint32(0), uint32(4)
	for _, tc := range []struct {
		context *protocol.WindowsTerminalContext
		want    string
	}{
		{nil, "Windows terminal, Execution identity unconfirmed"},
		{&protocol.WindowsTerminalContext{Account: "SYSTEM", SessionID: &zero}, "Service session 0, SYSTEM"},
		{&protocol.WindowsTerminalContext{Account: "LabUser", SessionID: &session}, "Interactive session 4, LabUser"},
		{&protocol.WindowsTerminalContext{Account: "LabUser"}, "Windows session unknown, LabUser"},
	} {
		if got := windowsTerminalLabel(tc.context); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestMobileMinWidthFitsPhone(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	rl := newRecordList([]string{"Computer", "Group", "Status", "User", "OS", "IP", "Version", "State"}, "Empty")
	if w := rl.MinSize().Width; w > 340 {
		t.Fatalf("recordList MinSize.Width = %.1f, exceeds phone width 340", w)
	}
	b := &dashboard{Window: a.NewWindow("Noduno"), details: map[int64]*computerWindow{}}
	page := b.devicePage()
	if w := page.MinSize().Width; w > 340 {
		t.Logf("devicePage MinSize.Width = %.1f (desktop mode)", w)
	}
}
