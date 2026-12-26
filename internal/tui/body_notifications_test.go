// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestOpeningNotificationsDoesNotAcknowledgeThem(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.Config.Options = json.RawMessage(
		`{"unackedNotificationIDs":["firstNotification","secondNotification"]}`)
	model.keepNoticeSelection()
	before := model.notices()
	model.activeTab = notificationsTab
	model = model.openNoticeMenu()
	after := model.notices()
	if len(before) != 2 || len(after) != 2 || model.menu() == nil {
		t.Fatalf("notifications changed on open: before=%#v after=%#v", before, after)
	}
}

// B-16, A-30: a folder offer named a known device by a piece of its ID.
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

// B-25: at 80x24 Enter on a notice opened its menu, and no screen named the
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
