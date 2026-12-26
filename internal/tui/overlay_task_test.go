// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Leaving a view cancels its request, but an answer can already be on its way.
func TestAnswerForAClosedViewDoesNotLandInTheNext(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(Model) (Model, tea.Cmd){
		"form":     func(m Model) (Model, tea.Cmd) { return m.openResourceEditor(syncthing.ResourceFolder, m.folderID) },
		"items":    func(m Model) (Model, tea.Cmd) { return m.openFolderItems(syncthing.ItemsNeeded) },
		"versions": Model.openVersions,
		"viewer":   func(m Model) (Model, tea.Cmd) { return m.openViewer(viewerLogs, "") },
		"ignored":  Model.openIgnored,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := clientModel(&fakeClient{resource: []byte(`{"id":"docs"}`)})
			m.width, m.height = 120, 40
			m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}, {ID: "music"}}
			m.folderID = "docs"
			m, first := open(m)
			late := first()
			m.closeOverlay()
			m.folderID = "music"
			m, _ = open(m)
			loading := m.View().Content
			if m = sendAll(m, late); m.View().Content != loading {
				t.Errorf("the second view shows the answer for the first:\n%s", m.View().Content)
			}
		})
	}
}
