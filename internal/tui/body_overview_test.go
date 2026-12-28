// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestOverviewMasterStatesLeaveDividerPadding(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "LOCAL"
	model.snapshot.Config.Devices = []syncthing.Device{{
		DeviceID: "LOCAL", Name: "Local",
	}}
	for _, row := range model.deviceMasterRows(40) {
		if row.id != "LOCAL" {
			continue
		}
		plain := ansi.Strip(row.text)
		if ansi.StringWidth(plain) != 40 || !strings.HasSuffix(plain, "LOCAL  ") {
			t.Fatalf("local device row = %q", plain)
		}
		return
	}
	t.Fatal("local device row is missing")
}

func TestDeviceGroupsHaveBlankSeparator(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "LOCAL"
	model.snapshot.Config.Devices = []syncthing.Device{
		{DeviceID: "LOCAL", Name: "Local"},
		{DeviceID: "REMOTE", Name: "Remote"},
	}
	rows := model.deviceMasterRows(40)
	if len(rows) < 4 || rows[2] != (masterRow{}) {
		t.Fatalf("device rows = %#v", rows)
	}
}

// A filter that matched nothing said "No configured folders".
func TestFilterWithoutMatchSaysSo(t *testing.T) {
	t.Parallel()
	m := slotModel()
	if got := m.emptyListText("folders"); got != "No configured folders" {
		t.Errorf("without a filter: %q", got)
	}
	m.overviewFilter.SetValue("zzz")
	for _, noun := range []string{"folders", "devices"} {
		if got := m.emptyListText(noun); got != "No "+noun+" match the filter" {
			t.Errorf("with a filter: %q", got)
		}
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "No folders match the filter") {
		t.Errorf("screen:\n%s", view)
	}
}

func TestDisclosureMarkersAreFullSizeAndProfileAware(t *testing.T) {
	t.Parallel()
	tests := []struct {
		profile IconProfile
		closed  string
		open    string
	}{
		{IconUnicode, "►", "▼"},
		{IconNerd, "▶", "▼"},
		{IconASCII, ">", "v"},
	}
	for _, test := range tests {
		model := New(context.Background(), &fakeClient{}, Options{Icons: test.profile})
		closed := ansi.Strip(model.sectionTitle("Configuration", false, false))
		open := ansi.Strip(model.sectionTitle("Configuration", true, false))
		if !strings.Contains(closed, test.closed) || !strings.Contains(open, test.open) {
			t.Errorf("%s markers = %q, %q", test.profile, closed, open)
		}
	}
}

func TestDetailRowsExposeTheirHierarchyThroughIndentation(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	ordinary := ansi.Strip(model.fieldRow("i", "Field", "value", 30))
	nested := ansi.Strip(model.fieldRow("  i", "Nested", "value", 30))
	if !strings.HasPrefix(ordinary, "   i Field") {
		t.Fatalf("ordinary detail row = %q", ordinary)
	}
	if !strings.HasPrefix(nested, "     i Nested") {
		t.Fatalf("nested detail row = %q", nested)
	}
}

func TestEnterOpensAndClosesADetailSection(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.snapshot.Config.Folders = []syncthing.Folder{{
		ID: "docs", Label: "Documents", RescanIntervalS: 3600,
	}}
	model.keepSelections()
	model.region = focusDetail
	model.detailSection = 3 // after the two actions and the first heading

	model = sendAll(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if strings.Contains(screen(model), "watch disabled") {
		t.Fatalf("closed section rendered its fields:\n%s", screen(model))
	}
	model = sendAll(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	after := ansi.Strip(model.View().Content)
	if !strings.Contains(after, "Rescans") || !strings.Contains(after, "watch disabled") {
		t.Fatalf("opened section did not render its fields:\n%s", after)
	}
	model = sendAll(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if strings.Contains(screen(model), "watch disabled") {
		t.Fatal("enter did not close the focused section")
	}
}

// "Disconnected" stood further left on the devices that are inactive, too.
func TestDeviceStatesStandInLine(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "a", Name: "chronos"}, {DeviceID: "b", Name: "Chronos (Windows)"}}
	m.snapshot.DeviceStats = map[string]syncthing.DeviceStats{
		"a": {LastSeen: time.Now()}, "b": {LastSeen: time.Now().Add(-30 * 24 * time.Hour)},
	}
	m.snapshot.Connections.Connections = map[string]syncthing.Connection{}
	columns := map[int]bool{}
	for _, row := range m.deviceMasterRows(60) {
		if at := strings.Index(ansi.Strip(row.text), "DISCONNECTED"); at >= 0 {
			columns[ansi.StringWidth(ansi.Strip(row.text)[:at])] = true
		}
	}
	if len(columns) != 1 {
		t.Errorf("the states start in columns %v: %v", columns, m.deviceMasterRows(60))
	}
	m.width, m.height, m.focus = 100, 40, devicesFocus
	m.keepSelections()
	m.snapshot.Config.Devices[0].Name = "syncshell-server"
	m.overviewFilter.SetValue("")
	if shown := screen(m); !regexp.MustCompile(`syncshell-server +DISCONNECTED  `).MatchString(shown) || !strings.Contains(shown, "Chronos (Windows)") {
		t.Errorf("a name was cut although there is room:\n%s", shown)
	}
}

// h and l go between a list and its details, and never to another list.
func TestSidewaysReachesTheDetails(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL", Name: "here"}}
	m.keepSelections()
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	for _, step := range []struct {
		key  tea.KeyPressMsg
		want string
	}{
		{keyPress('h'), "[Folders]"}, {keyPress('l'), "[Details]"}, {keyPress('l'), "[Details]"},
		{keyPress('h'), "[Folders]"}, {enter, "[Details]"}, {keyPress('h'), "[Folders]"},
		{tea.KeyPressMsg{Code: tea.KeyTab}, "[Devices]"}, {keyPress('l'), "[Details]"}, {keyPress('h'), "[Devices]"},
	} {
		m = sendAll(m, step.key)
		shown := regexp.MustCompile(`Open in \[\w+\] view`).ReplaceAllString(screen(m), "") // an action, not where one is
		if !strings.Contains(shown, step.want) || strings.Count(shown, "[Folders]")+strings.Count(shown, "[Devices]")+
			strings.Count(shown, "[Files]")+strings.Count(shown, "[Details]") != 1 {
			t.Fatalf("after %s: want only %s in\n%s", step.key, step.want, shown)
		}
	}
}

func TestDeviceIconsDescribeConnectionPath(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "LOCAL"
	model.snapshot.Connections.Connections = map[string]syncthing.Connection{
		"LAN":     {Connected: true, Type: "tcp-client", IsLocal: true},
		"WAN":     {Connected: true, Type: "quic-client"},
		"RELAY":   {Connected: true, Type: "relay-client"},
		"OFFLINE": {},
	}
	tests := []struct {
		id   string
		want string
	}{
		{"LOCAL", "house"},
		{"LAN", "lan"},
		{"WAN", "internet"},
		{"RELAY", "relay"},
		{"OFFLINE", "remote"},
	}
	for _, test := range tests {
		device := syncthing.Device{DeviceID: test.id}
		if got := model.deviceIconName(device); got != test.want {
			t.Errorf("device %s icon = %q", test.id, got)
		}
	}
}

func TestRemoteGUIAddressRequiresDirectConnection(t *testing.T) {
	t.Parallel()
	device := syncthing.Device{RemoteGUIPort: 8384}
	direct := syncthing.Connection{
		Connected: true, Type: "tcp-client", Address: "tcp://192.0.2.10:22000",
	}
	if got := remoteGUIAddress(device, direct); got != "http://192.0.2.10:8384" {
		t.Fatalf("remote GUI address = %q", got)
	}
	direct.Type = "relay-client"
	if got := remoteGUIAddress(device, direct); got != "" {
		t.Fatalf("relayed remote GUI address = %q", got)
	}
}

func TestDeviceStatusRolesFollowOmarchy(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "local"
	model.snapshot.Connections.Connections = map[string]syncthing.Connection{
		"synced": {Connected: true}, "syncing": {Connected: true},
	}
	model.snapshot.Completion = map[string]map[string]syncthing.Completion{
		"syncing": {"f": {GlobalBytes: 10, NeedBytes: 5}},
	}
	model.snapshot.DeviceStats = map[string]syncthing.DeviceStats{
		"inactive": {LastSeen: time.Now().Add(-30 * 24 * time.Hour)},
	}
	for _, test := range []struct {
		device syncthing.Device
		want   statusRole
	}{
		{syncthing.Device{DeviceID: "local"}, roleSuccess},
		{syncthing.Device{DeviceID: "synced"}, roleSuccess},
		{syncthing.Device{DeviceID: "syncing"}, roleWarning},
		{syncthing.Device{DeviceID: "synced", Paused: true}, roleWarning},
		{syncthing.Device{DeviceID: "gone"}, roleMuted},
		{syncthing.Device{DeviceID: "inactive"}, roleMuted},
	} {
		if got := model.deviceStatus(test.device).role; got != test.want {
			t.Errorf("%+v role = %d, want %d", test.device, got, test.want)
		}
	}
}

// Syncthing gives the Unix epoch for a device it never met.
func TestNeverSeenDeviceSaysNever(t *testing.T) {
	t.Parallel()
	m := slotModel()
	device := syncthing.Device{DeviceID: "NEW"}
	m.snapshot.DeviceStats = map[string]syncthing.DeviceStats{"NEW": {LastSeen: time.Unix(0, 0)}}
	m.snapshot.Connections.Connections = map[string]syncthing.Connection{}
	if rows := ansi.Strip(strings.Join(m.remoteConnectivityRows(device, 60), "\n")); !strings.Contains(rows, "never") {
		t.Errorf("rows:\n%s", rows)
	}
	if got := m.deviceStatus(device).label; got != "Disconnected" {
		t.Errorf("status %q", got)
	}
}

// "watch enabled" stood there although only the notice told that it had failed.
func TestAFailedWatcherIsNotShownAsEnabled(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name            string
		enabled, paused bool
		failure, want   string
	}{
		{"working", true, false, "", "watch enabled"},
		{"failed", true, false, "no space left on device", "watch failed, retrying"},
		{"off", false, false, "", "watch disabled"},
		{"paused with an old error", true, true, "no space left on device", "watch enabled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			m := slotModel()
			m.snapshot.Config.Folders[0].FSWatcherEnabled = test.enabled
			m.snapshot.Config.Folders[0].Paused = test.paused
			m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle", WatchError: test.failure}}
			if view := screen(m); !strings.Contains(view, test.want) {
				t.Errorf("does not say %q:\n%s", test.want, view)
			}
		})
	}
}

func TestShortCountTakesFourCharacters(t *testing.T) {
	t.Parallel()
	for value, want := range map[int]string{
		0: "0", 999: "999", 1000: "1k", 1234: "1.2k", 9949: "9.9k", 9960: "10k", 12345: "12k", 811234: "811k",
		899499: "899k", 912000: "0.9M", 1_000_000: "1M", 1_250_000: "1.2M", 34_000_000: "34M", 950_000_000: "0.9B", 2_100_000_000: "2.1B",
	} {
		if got := shortCount(value); got != want {
			t.Errorf("%d: %s, want %s", value, got, want)
		}
	}
}

// All groups start open. Folding one counts for all folders, also after the
// next start, and not for the devices.
func TestFoldedGroupsAreRemembered(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "not", "there", "state.json")
	start := func() Model {
		m := New(context.Background(), &fakeClient{}, Options{Memory: path})
		m.link, m.updatedAt, m.focus = linkOnline, time.Now(), foldersFocus
		m.width, m.height = 120, 40
		m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}, {ID: "music"}}
		m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "A"}}
		m.keepSelections()
		return m
	}
	const headings, settings = "▼", "Rescans"
	m := start()
	if shown := screen(m); strings.Count(shown, headings) != sectionCount || !strings.Contains(shown, settings) {
		t.Fatalf("not all groups are open:\n%s", shown)
	}
	m = sendAll(m, keyPress('l'))
	m = sendAll(m, keyPress('j'), keyPress('j'), keyPress('j'), tea.KeyPressMsg{Code: tea.KeyEnter})
	next := start()
	next = sendAll(next, keyPress('j'))
	for name, m := range map[string]Model{"now": m, "other folder after a new start": next} {
		if shown := screen(m); strings.Count(shown, headings) != sectionCount-1 || strings.Contains(shown, settings) {
			t.Errorf("%s: the group is not folded:\n%s", name, shown)
		}
	}
	if shown := screen(sendAll(next, tea.KeyPressMsg{Code: tea.KeyTab})); strings.Count(shown, headings) != sectionCount {
		t.Errorf("a device lost a group:\n%s", shown)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if shown := screen(start()); strings.Count(shown, headings) != sectionCount {
		t.Errorf("after a broken file:\n%s", shown)
	}
}

// In a low window the last group could be chosen, but not seen.
func TestDetailsFollowTheChosenRow(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "docs", Type: "receiveonly", IgnoreDelete: true, IgnorePerms: true}}
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle", GlobalFiles: 9, NeedTotalItems: 4, Errors: 2, ReceiveOnlyTotalItems: 3}}
	m.keepSelections()
	groups := map[int]string{2: "Current activity", 3: "Configuration", 4: "Folder information"}
	for m.height = minimumHeight; m.height <= 40; m.height++ {
		m.region = focusDetail
		for m.detailSection = range 6 {
			shown := screen(m)
			assertFrameGeometry(t, m.View().Content, m.width, m.height)
			if !strings.Contains(shown, groups[m.detailSection]) {
				t.Fatalf("%d rows: %q is chosen, but not on the screen:\n%s", m.height, groups[m.detailSection], shown)
			}
			if m.detailSection == 5 && !strings.Contains(shown, "File Pull Order") {
				t.Fatalf("%d rows: the end of the last group is cut:\n%s", m.height, shown)
			}
			// A click on what one sees chooses just that.
			for y, line := range strings.Split(shown, "\n") {
				for index, name := range groups {
					if !strings.Contains(line, "▼ "+name) {
						continue
					}
					if got, ok := m.detailAt(y-4-m.bannerShift()-overviewHeadRows, m.screenLayout(true).detailWidth); !ok || got != index {
						t.Fatalf("%d rows, row %d chosen: a click on %q is on row %d", m.height, m.detailSection, name, got)
					}
				}
			}
		}
	}
	m.height, m.region = 18, focusMaster
	if shown := screen(m); !strings.Contains(shown, " more") {
		t.Errorf("nothing says that rows are cut:\n%s", shown)
	}
}

// The dot at the state was always green, also with failed items.
func TestStateDotHasTheColorOfTheState(t *testing.T) {
	t.Parallel()
	m := coloredModel()
	folder := syncthing.Folder{ID: "docs", Devices: make([]syncthing.FolderDevice, 2)}
	for name, test := range map[string]struct {
		status syncthing.FolderStatus
		role   statusRole
	}{
		"failed": {syncthing.FolderStatus{State: "idle", Errors: 8}, roleDanger}, "needs": {syncthing.FolderStatus{State: "idle", NeedTotalItems: 1}, roleWarning},
		"well": {syncthing.FolderStatus{State: "idle"}, roleSuccess},
	} {
		m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": test.status}
		if row := m.folderStateRow(test.status, folder, 80); !strings.Contains(row, m.roleStyle(test.role).Render("●")) {
			t.Errorf("%s: %q", name, row)
		}
	}
	if m.icon("local-state") == m.styles.success.Render(m.icons.glyph("local-state")) {
		t.Error("an amount of files looks like a healthy state")
	}
}

// A long path cut the end of "Folder Path".
func TestLongValuesKeepTheirLabel(t *testing.T) {
	t.Parallel()
	m := slotModel()
	for value, want := range map[string]string{
		"/home/someone/with/a/long/way/to/Photos": "…ong/way/to/Photos ", "a rather long value without an end": "a rather long val… ", "short": "short ",
		"cannot open: /home/someone/with/a/way": "cannot open: /hom… ",
	} {
		row := ansi.Strip(m.fieldRow("i", "Folder Path", value, 36))
		if !strings.HasPrefix(row, "   i Folder Path ") || !strings.HasSuffix(row, want) || ansi.StringWidth(row) != 36 {
			t.Errorf("%q", row)
		}
	}
}

func TestFolderDetailsSayWhatIsReceivedKeptAndShared(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL", Name: "xps"}, {DeviceID: "B", Name: "optiplex"}, {DeviceID: "A", Name: "a-server-with-a-long-name"}, {DeviceID: "C", Name: "phone"}}
	folder := syncthing.Folder{ID: "docs", Label: "docs", Versioning: syncthing.FolderVersioning{Type: "staggered", Params: map[string]string{"maxAge": "7776000"}},
		Devices: []syncthing.FolderDevice{{DeviceID: "LOCAL"}, {DeviceID: "B"}, {DeviceID: "A"}}}
	m.snapshot.Config.Folders = []syncthing.Folder{folder}
	m.snapshot.FolderStats = map[string]syncthing.FolderStats{"docs": {LastFile: &syncthing.LastFileChange{Filename: "shinygo/.git/index", At: time.Now().Add(-46*24*time.Hour - time.Hour)}}}
	for width, want := range map[int][]string{
		70: {"shinygo/.git/index · 46d ago", "Staggered · 90 days", "a-server-with-a-long-name, optiplex"},
		42: {"….git/index · 46d ago", "Staggered · 90 days", "optiplex"},
	} {
		view := ansi.Strip(m.folderDetailView(width))
		for _, text := range want {
			if !strings.Contains(view, text) {
				t.Errorf("%d columns: no %q in\n%s", width, text, view)
			}
		}
		if strings.Contains(view, "phone") || strings.Contains(view, "xps") {
			t.Errorf("a device that does not have the folder:\n%s", view)
		}
		for line := range strings.SplitSeq(view, "\n") {
			if ansi.StringWidth(line) > width {
				t.Errorf("%d columns: %q", width, line)
			}
		}
	}
	for want, versioning := range map[string]syncthing.FolderVersioning{
		"Staggered · no time limit":           {Type: "staggered", Params: map[string]string{"maxAge": "0"}},
		"Staggered · 365 days":                {Type: "staggered"},
		"Trash Can · 30 days":                 {Type: "trashcan", Params: map[string]string{"cleanoutDays": "30"}},
		"Trash Can · no time limit":           {Type: "trashcan"},
		"Simple · 5 versions · no time limit": {Type: "simple"},
		"Simple · 1 version · 7 days":         {Type: "simple", Params: map[string]string{"keep": "1", "cleanoutDays": "7"}},
		"External":                            {Type: "external", Params: map[string]string{"command": "x"}},
	} {
		if got := versioningText(versioning); got != want {
			t.Errorf("%+v: %q, want %q", versioning, got, want)
		}
	}
	for since, want := range map[time.Duration]string{time.Second: "just now", 5 * time.Minute: "5m ago", 26 * time.Hour: "1d ago"} {
		if got := ago(since); got != want {
			t.Errorf("%v: %q", since, got)
		}
	}
}
