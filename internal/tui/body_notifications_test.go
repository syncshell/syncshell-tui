// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// A folder offer named a known device by a piece of its ID.
func TestFolderOfferNamesTheKnownDevice(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "PEERLAPTOPID", Name: "peer-laptop"}}
	m.snapshot.PendingFolders = map[string]syncthing.PendingFolder{
		"incoming": {OfferedBy: map[string]syncthing.FolderOffer{
			"PEERLAPTOPID": {Label: "Incoming Docs"}, "UNKNOWNDEVICE": {Label: "Incoming Docs"}}}}
	var details []string
	for _, item := range m.notices() {
		if item.folderID == "incoming" {
			details = append(details, item.detail)
		}
	}
	if len(details) != 2 || !strings.HasPrefix(details[0], "peer-laptop offers") ||
		!strings.HasPrefix(details[1], shortID("UNKNOWNDEVICE")+" offers") {
		t.Fatalf("offer details %q", details)
	}
}

// At 80x24 Enter on a notice opened its menu, and no screen named the
// device or folder that Ignore or Dismiss would act on.
func TestNarrowNoticeEnterShowsDetails(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.width, m.height = 80, 24
	m.activeTab, m.region = notificationsTab, focusMaster
	m.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"NEW-DESKTOP": {Name: "new-desktop"}}
	m.keepNoticeSelection()
	m, _, _ = m.updateNoticeKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.region != focusDetail || m.task != nil {
		t.Fatalf("region %v, task %T", m.region, m.task)
	}
	m, _, _ = m.updateNoticeKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := m.task.(*actionMenu); !ok {
		t.Fatalf("Enter in the details opened %T", m.task)
	}
}

// Long texts were cut off at the edge, in the middle of what to do.
func TestNoticeDetailsShowTheWholeText(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 40) + strings.Repeat("ID", 60) + " end-of-message"
	whole := func(text string) string { return strings.Join(strings.Fields(text), "") }
	m := slotModel()
	m.snapshot.Errors = []syncthing.SystemError{{When: time.Now(), Message: long}}
	for _, width := range []int{58, 80, 100} {
		for _, item := range m.notices() {
			m.noticeID = item.id
			view, want := ansi.Strip(m.notificationDetailView(width)), item.detail
			if item.id == "errors" {
				want = long
			}
			if !strings.Contains(whole(view), whole(want)) {
				t.Errorf("%s at %d columns is cut off:\n%s", item.id, width, view)
			}
			for line := range strings.SplitSeq(view, "\n") {
				if ansi.StringWidth(line) > width {
					t.Errorf("%s: a line of %d columns in %d: %q", item.id, ansi.StringWidth(line), width, line)
				}
			}
		}
	}
}
