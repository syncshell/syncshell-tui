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
