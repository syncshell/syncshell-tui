// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Events and configuration sections come from the daemon. Whatever their
// type and data, applying them, deriving notices and the tab status never
// panics.
func FuzzEventsAndNotices(f *testing.F) {
	f.Add("FolderSummary", []byte(`{"folder":"docs","summary":{"state":"idle"}}`), []byte(`{}`), []byte(`{}`), true)
	f.Add("StateChanged", []byte(`{"folder":"docs","to":"syncing"}`), []byte(`{"user":"a"}`), []byte(`{"unackedNotificationIDs":["x"]}`), false)
	f.Add("FolderCompletion", []byte(`{"folder":"docs","device":"D","completion":50}`), []byte(`null`), []byte(`[]`), true)
	f.Add("DownloadProgress", []byte(`{"docs":{"a":{"total":1}}}`), []byte(`{"authMode":"ldap"}`), []byte(`{"urAccepted":-1,"urSeen":2}`), true)
	f.Add("SomethingNew", []byte(`[1,2,3]`), []byte(`"text"`), []byte(`7`), false)
	f.Fuzz(func(t *testing.T, kind string, data, gui, options []byte, maps bool) {
		m := New(context.Background(), &fakeClient{}, Options{})
		m.link = linkOnline
		m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "docs"}}
		m.snapshot.Config.GUI, m.snapshot.Config.Options = json.RawMessage(gui), json.RawMessage(options)
		if maps {
			m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {}}
			m.snapshot.Completion = map[string]map[string]syncthing.Completion{}
		}
		m.applyEvents([]syncthing.Event{{ID: 1, Type: kind, Data: json.RawMessage(data)}})
		_ = m.notices()
		_ = m.programStatus().sequence()
	})
}
