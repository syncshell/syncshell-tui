// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestHeaderReportsLinkState(t *testing.T) {
	t.Parallel()
	tests := []struct {
		link    linkState
		updated bool
		err     error
		want    string
	}{
		{linkDown, false, nil, "CONNECTING"},
		{linkDown, false, errors.New("refused"), "OFFLINE"},
		{linkDown, true, errors.New("refused"), "STALE"},
		{linkOnline, true, nil, "CONNECTED"},
		{linkReconnect, true, nil, "RECONNECT"},
		{linkShutdown, true, nil, "SHUTDOWN"},
	}
	for _, test := range tests {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.link, model.linkErr = test.link, test.err
		if test.updated {
			model.updatedAt = time.Now()
		}
		if header := model.headerView(120); !strings.Contains(header, test.want) {
			t.Errorf("link %d updated %v err %v: header %q lacks %s",
				test.link, test.updated, test.err, header, test.want)
		}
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

// The numbers are the keys. Where there is no room they go first, before the
// count of notifications gets cut off.
func TestTabsShowTheirKeys(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		width int
		want  string
	}{
		{120, " [1] OVERVIEW │ [2] RESOLVE SYNC CONFLICTS 0 (beta) │ [3] NOTIFICATIONS (1)"},
		{80, " [1] OVERVIEW │ [2] RESOLVE SYNC CONFLICTS 0 (beta) │ [3] NOTIFICATIONS (1)"},
		{70, " OVERVIEW │ RESOLVE SYNC CONFLICTS 0 (beta) │ NOTIFICATIONS (1)"},
	} {
		m := slotModel()
		m.conflicts.loaded = true
		m.width = test.width
		if got := strings.Split(screen(m), "\n")[2]; strings.TrimRight(got, " ") != test.want {
			t.Errorf("%d columns: %q, want %q", test.width, got, test.want)
		}
		for x := range m.width { // a click hits the tab whose name is there
			tab, ok := m.tabAt(x)
			for index, name := range []string{"OVERVIEW", "RESOLVE", "NOTIFICATIONS"} {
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
		"one of two":    {[]syncthing.Folder{folder(true), folder(false)}, nil, "1 FOLDER PAUSED", false},
		"all folders":   {[]syncthing.Folder{folder(true), folder(true)}, nil, "ALL FOLDERS PAUSED", true},
		"this device":   {[]syncthing.Folder{folder(false)}, []syncthing.Device{device("LOCAL", true)}, "", false},
		"every device":  {[]syncthing.Folder{folder(false)}, []syncthing.Device{device("A", true)}, "ALL DEVICES PAUSED", true},
		"some of both":  {[]syncthing.Folder{folder(true), folder(false)}, []syncthing.Device{device("A", true), device("B", false)}, "1 FOLDER, 1 DEVICE PAUSED", false},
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
				!strings.Contains(plain, "CONNECTED") || !strings.Contains(plain, "HOME") || ansi.StringWidth(header) > width {
				t.Errorf("%s at %d columns: %q", name, width, plain)
			}
		}
		if got := strings.Contains(m.pausedBadge(), m.styles.alert.Render(" "+m.icons.glyph("pause")+" "+test.want+" ")); test.want != "" && got != test.loud {
			t.Errorf("%s: stands out %v, want %v", name, got, test.loud)
		}
	}
}
