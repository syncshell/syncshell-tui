// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// The corner says how syncing stands, not only that a program answers. While
// Syncthing was off, "STALE  updated now" stood there above green folders.
func TestHeaderSaysHowSyncingStands(t *testing.T) {
	t.Parallel()
	refused := errors.New("refused")
	idle := syncthing.FolderStatus{State: "idle"}
	for name, test := range map[string]struct {
		change func(*Model)
		want   string
		extra  string
		role   statusRole
	}{
		"up to date":     {func(*Model) {}, "UP TO DATE", "1/2 devices", roleSuccess},
		"connecting":     {func(m *Model) { m.link, m.updatedAt = linkDown, time.Time{} }, "CONNECTING", "", roleMuted},
		"never reached":  {func(m *Model) { m.link, m.linkErr, m.updatedAt = linkDown, refused, time.Time{} }, "NOT CONNECTED TO SYNCTHING", "", roleDanger},
		"lost":           {func(m *Model) { m.link, m.linkErr = linkDown, refused }, "NOT CONNECTED TO SYNCTHING", "as of 16:05", roleDanger},
		"restarting":     {func(m *Model) { m.link, m.linkErr, m.restart = linkDown, refused, &restartWait{} }, "RESTARTING", "as of 16:05", roleWarning},
		"shut down":      {func(m *Model) { m.link = linkShutdown }, "SYNCTHING IS SHUT DOWN", "as of 16:05", roleWarning},
		"access changed": {func(m *Model) { m.link = linkReconnect }, "RESTART THE TUI TO RECONNECT", "as of 16:05", roleWarning},
		"no news":        {func(m *Model) { m.updatedAt = m.updatedAt.Add(-time.Hour) }, "UP TO DATE", "as of 15:05", roleSuccess},
		"loading":        {func(m *Model) { m.snapshot.FolderStatus = nil }, "LOADING", "1/2 devices", roleMuted},
		"nobody there":   {func(m *Model) { m.snapshot.Connections.Connections = map[string]syncthing.Connection{} }, "NO DEVICE CONNECTED", "0/2 devices", roleWarning},
		"stopped":        {func(m *Model) { m.snapshot.FolderStatus["b"] = syncthing.FolderStatus{State: "error"} }, "1 FOLDER STOPPED", "1/2 devices", roleDanger},
		"failed":         {func(m *Model) { m.snapshot.FolderStatus["b"] = syncthing.FolderStatus{State: "idle", Errors: 3} }, "FAILED ITEMS IN 1 FOLDER", "1/2 devices", roleDanger},
		"syncing": {func(m *Model) {
			m.snapshot.FolderStatus["b"] = syncthing.FolderStatus{State: "syncing", GlobalBytes: 200, NeedBytes: 50}
		}, "SYNCING 75%", "1/2 devices", roleWarning},
		"scanning":    {func(m *Model) { m.snapshot.FolderStatus["b"] = syncthing.FolderStatus{State: "scanning"} }, "SCANNING", "1/2 devices", roleWarning},
		"a new state": {func(m *Model) { m.snapshot.FolderStatus["b"] = syncthing.FolderStatus{State: "dreaming"} }, "UNKNOWN", "1/2 devices", roleMuted},
		"alone":       {func(m *Model) { m.snapshot.Config.Devices = m.snapshot.Config.Devices[:1] }, "NO OTHER DEVICES", "", roleMuted},
		"waiting":     {func(m *Model) { m.snapshot.FolderStatus["b"] = syncthing.FolderStatus{State: "scan-waiting"} }, "WAITING TO SCAN", "1/2 devices", roleWarning},
		"out of sync": {func(m *Model) {
			m.snapshot.FolderStatus["b"] = syncthing.FolderStatus{State: "idle", NeedTotalItems: 5}
		}, "OUT OF SYNC (5)", "1/2 devices", roleWarning},
		"paused is no one": {func(m *Model) { m.snapshot.Config.Devices[2].Paused = true }, "UP TO DATE", "1/1 devices", roleSuccess},
		"no folders":       {func(m *Model) { m.snapshot.Config.Folders = nil }, "NO FOLDERS", "1/2 devices", roleMuted},
	} {
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(time.Until(time.Date(2026, 12, 27, 16, 5, 0, 0, time.Local)))
			m := coloredModel()
			m.link, m.updatedAt = linkOnline, time.Now()
			m.snapshot.System.MyID = "LOCAL"
			shared := []syncthing.FolderDevice{{DeviceID: "LOCAL"}, {DeviceID: "A"}}
			m.snapshot.Config.Folders = []syncthing.Folder{{ID: "a", Devices: shared}, {ID: "b", Devices: shared}}
			m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "A"}, {DeviceID: "B"}}
			m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"a": idle, "b": idle}
			m.snapshot.Connections.Connections = map[string]syncthing.Connection{"A": {Connected: true}, "B": {}}
			test.change(&m)
			header := ansi.Strip(m.headerView(120))
			if !strings.HasSuffix(strings.TrimRight(header, " "), strings.TrimSpace("● "+test.want+"  "+test.extra)) {
				t.Errorf("%s: %q, want %q and %q", name, header, test.want, test.extra)
			}
			if got := m.syncState().role; got != test.role {
				t.Errorf("%s: color %d, want %d", name, got, test.role)
			}
			if narrow := ansi.Strip(m.headerView(60)); !strings.Contains(narrow, test.want) || ansi.StringWidth(narrow) > 60 {
				t.Errorf("%s: in 60 columns %q", name, narrow)
			}
		})
	}
}

// Nobody knows how a folder is after the connection was lost.
func TestStatesLoseTheirColorWithTheConnection(t *testing.T) {
	t.Parallel()
	m := coloredModel()
	m.link = linkOnline
	state := resourceStatus{"Up to Date", roleSuccess}
	if got := m.styleResourceState(state); got != m.styles.success.Render("UP TO DATE") {
		t.Errorf("online: %q", got)
	}
	m.link = linkDown
	if got := m.styleResourceState(state); got != m.styles.muted.Render("UP TO DATE") {
		t.Errorf("after the connection was lost: %q", got)
	}
}

func TestNotificationCountUsesHighestSemanticSeverity(t *testing.T) {
	t.Parallel()
	model := coloredModel()
	tests := []struct {
		name    string
		notices []notice
		want    string
	}{
		{"success", []notice{{severity: severityInfo}}, model.styles.success.Render("(1)")},
		{"warning", []notice{{severity: severityInfo}, {severity: severityWarning}},
			model.styles.strong(model.styles.warning).Render("(2)")},
		{"danger", []notice{{severity: severityWarning}, {severity: severityDanger}},
			model.styles.danger.Render("(2)")},
	}
	for _, test := range tests {
		if got := model.noticeCountBadge(test.notices); got != test.want {
			t.Errorf("%s badge = %q, want %q", test.name, got, test.want)
		}
	}
}

// reverse matches an SGR sequence that turns on reverse video.
var reverse = regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?7(?:;[0-9;]*)?m`)

// Without colors all tabs were only bold, so the active one could not be seen.
func TestActiveTabStaysVisibleWithoutColors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		profile colorprofile.Profile
		reverse bool
	}{
		{colorprofile.ASCII, true},
		{colorprofile.NoTTY, true},
		{colorprofile.ANSI, true},
		{colorprofile.TrueColor, false},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.terminal.background = rgb("#202020")
		next, _ := model.Update(tea.ColorProfileMsg{Profile: test.profile})
		model = next.(Model)
		active := model.tabLabel(" OVERVIEW ", true)
		inactive := model.tabLabel(" NOTIFICATIONS ", false)
		if reverse.MatchString(active) != test.reverse || reverse.MatchString(inactive) {
			t.Errorf("%v: active %q, inactive %q", test.profile, active, inactive)
		}
		if !strings.Contains(active, "OVERVIEW") {
			t.Errorf("%v: label lost: %q", test.profile, active)
		}
	}
}

// The numbers are the keys. They stay until no shorter name is left, and the
// counts always do.
func TestTabsShowTheirKeys(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		width int
		want  string
	}{
		{120, " [1] OVERVIEW │ [2] NOTIFICATIONS (1) │ [3] RESOLVE SYNC CONFLICTS 0 (beta)"},
		{80, " [1] OVERVIEW │ [2] NOTIFICATIONS (1) │ [3] RESOLVE SYNC CONFLICTS 0 (beta)"},
		{70, " [1] OVERVIEW │ [2] NOTIFICATIONS (1) │ [3] RESOLVE SYNC CONFLICTS 0"},
		{62, " [1] OVERVIEW │ [2] NOTIFICATIONS (1) │ [3] SYNC CONFLICTS 0"},
		{56, " [1] OVERVIEW │ [2] NOTIFICATIONS (1) │ [3] CONFLICTS 0"},
		{44, " OVERVIEW │ NOTIFICATIONS (1) │ CONFLICTS 0"},
	} {
		m := slotModel()
		m.conflicts.loaded = true
		m.width = test.width
		if got := strings.Split(screen(m), "\n")[2]; strings.TrimRight(got, " ") != test.want {
			t.Errorf("%d columns: %q, want %q", test.width, got, test.want)
		}
		for x := range m.width { // a click hits the tab whose name is there
			tab, ok := m.tabAt(x)
			for index, name := range []string{"OVERVIEW", "NOTIFICATIONS", "CONFLICTS"} {
				at := ansi.StringWidth(test.want[:strings.Index(test.want, name)])
				if x == at && (!ok || tab != index) {
					t.Errorf("%d columns: a click on %s chooses tab %d, %t", test.width, name, tab, ok)
				}
			}
		}
	}
}

// A pause stays until somebody ends it, so every tab shows it. p is easily hit.
func TestHeaderShowsWhatIsPaused(t *testing.T) {
	t.Parallel()
	folder := func(paused bool) syncthing.Folder { return syncthing.Folder{Paused: paused} }
	device := func(id string, paused bool) syncthing.Device {
		return syncthing.Device{DeviceID: id, Paused: paused}
	}
	for name, test := range map[string]struct {
		folders []syncthing.Folder
		devices []syncthing.Device
		want    string
		loud    bool
	}{
		"nothing":       {[]syncthing.Folder{folder(false)}, nil, "", false},
		"no folders":    {nil, nil, "", false},
		"one of two":    {[]syncthing.Folder{folder(true), folder(false)}, nil, "", false},
		"all folders":   {[]syncthing.Folder{folder(true), folder(true)}, nil, "ALL FOLDERS PAUSED", true},
		"this device":   {[]syncthing.Folder{folder(false)}, []syncthing.Device{device("LOCAL", true)}, "", false},
		"every device":  {[]syncthing.Folder{folder(false)}, []syncthing.Device{device("A", true)}, "ALL DEVICES PAUSED", true},
		"some of both":  {[]syncthing.Folder{folder(true), folder(false)}, []syncthing.Device{device("A", true), device("B", false)}, "", false},
		"folders first": {[]syncthing.Folder{folder(true)}, []syncthing.Device{device("A", true)}, "ALL FOLDERS PAUSED", true},
	} {
		m := coloredModel()
		m.link, m.updatedAt = linkOnline, time.Now()
		m.snapshot.System.MyID = "LOCAL"
		m.snapshot.Config.Folders, m.snapshot.Config.Devices = test.folders, test.devices
		for _, width := range []int{60, 80, 120} {
			header := m.headerView(width)
			plain := ansi.Strip(header)
			if strings.Contains(plain, "PAUSED") != (test.want != "") || !strings.Contains(plain, test.want) ||
				strings.Contains(plain, "●") == test.loud || !strings.Contains(plain, m.icons.glyph("this-device")) || ansi.StringWidth(header) > width {
				t.Errorf("%s at %d columns: %q", name, width, plain)
			}
		}
		if got := strings.Contains(m.pausedBadge(), m.styles.alert.Render(" "+m.icons.glyph("pause")+" "+test.want+" ")); test.want != "" && got != test.loud {
			t.Errorf("%s: stands out %v, want %v", name, got, test.loud)
		}
	}
}
