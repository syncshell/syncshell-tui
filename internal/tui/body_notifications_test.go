// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"slices"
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

// Enter on a notice shows whom Ignore or Dismiss would act on, before anything
// can be answered.
func TestEnterOnANoticeShowsItsAnswersFirst(t *testing.T) {
	t.Parallel()
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	for _, width := range []int{80, 120} {
		m := slotModel()
		m.width, m.height = width, 24
		m.activeTab, m.region = notificationsTab, focusMaster
		m.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"NEW-DESKTOP": {Name: "new-desktop"}, "OTHER": {Name: "other"}}
		m.noticeID = m.notices()[slices.IndexFunc(m.notices(), func(item notice) bool { return item.deviceID == "OTHER" })].id
		if m = sendAll(m, enter); m.region != focusDetail || m.task != nil || !strings.Contains(screen(m), "› Add device") {
			t.Fatalf("%d columns: region %v, task %T\n%s", width, m.region, m.task, screen(m))
		}
		if answered := sendAll(m, enter); answered.editor() == nil {
			t.Errorf("%d columns: Enter on Add device opened %T", width, answered.task)
		}
		// The notice goes away, and another one takes its place under the cursor.
		item, _ := m.selectedNotice()
		delete(m.snapshot.PendingDevices, item.deviceID)
		if m.keepNoticeSelection(); m.region != focusMaster {
			t.Errorf("%d columns: enter would answer another notice", width)
		}
		// o leaves the TUI elsewhere. Here is nothing to open, and no answer to give.
		if left, command := m.openSelected(); command != nil || left.task != nil {
			t.Errorf("%d columns: o answered a notice", width)
		}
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

// A click in the list only chooses. An answer is given beside it.
func TestClickChoosesANoticeAndAnswersIt(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.width, m.height, m.activeTab = 120, 24, notificationsTab
	m.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"NEW-DESKTOP": {Name: "new-desktop"}}
	m.keepNoticeSelection()
	click := func(m Model, x int, text string) Model {
		for y, line := range strings.Split(screen(m), "\n") {
			if strings.Contains(line, text) {
				return sendAll(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			}
		}
		t.Fatalf("no %q in\n%s", text, screen(m))
		return m
	}
	m = click(m, 5, "New device")
	if item, _ := m.selectedNotice(); item.deviceID != "NEW-DESKTOP" || m.region != focusMaster || m.task != nil {
		t.Fatalf("a click in the list chose %q, task %T", item.title, m.task)
	}
	if m = click(m, 90, "› Add device"); m.editor() == nil {
		t.Errorf("a click on Add device opened %T", m.task)
	}
}
