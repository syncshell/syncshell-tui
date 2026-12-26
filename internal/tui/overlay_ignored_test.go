// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Leaving the view right after enter cancelled the request, and nobody said
// whether the device was still ignored.
func TestStopIgnoringSurvivesLeavingTheView(t *testing.T) {
	t.Parallel()
	client := &fakeClient{ignored: syncthing.IgnoredEntries{Devices: []syncthing.IgnoredDevice{{DeviceID: "OLD", Name: "old laptop"}}}}
	m, load := clientModel(client).openIgnored()
	m = sendAll(m, load())
	m, command := m.updateKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if command == nil {
		t.Fatal("enter sent nothing")
	}
	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.ignored() != nil {
		t.Fatal("esc does not leave the view")
	}
	m = sendAll(m, command())
	if len(client.writes) != 1 || client.writes[0] != "unignore device/OLD" {
		t.Errorf("written: %q", client.writes)
	}
	if !strings.Contains(m.feedback.text, "old laptop") {
		t.Errorf("says %q, error %v", m.feedback.text, m.err)
	}
}
