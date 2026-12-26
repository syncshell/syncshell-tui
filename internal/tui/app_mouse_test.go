// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestMouseTogglesDetailSectionHeading(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "Documents"}}
	model.keepSelections()
	if !model.sectionOpen("folder:docs", 0) {
		t.Fatal("current activity should start open")
	}
	updated, _ := model.updateMouseClick(tea.MouseClickMsg{
		X: 80, Y: 5, Button: tea.MouseLeft,
	})
	model = updated
	if model.sectionOpen("folder:docs", 0) || model.detailSection != 0 ||
		model.region != focusDetail {
		t.Fatalf("section click state = open %t, section %d, region %d",
			model.sectionOpen("folder:docs", 0), model.detailSection, model.region)
	}
}

func TestMouseSelectsTabsCategoriesAndRows(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.snapshot.Config.Folders = []syncthing.Folder{
		{ID: "alpha", Label: "Alpha"},
		{ID: "beta", Label: "Beta"},
	}
	model.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}}
	model.snapshot.System.MyID = "LOCAL"
	model.keepSelections()

	updated, _ := model.updateMouseClick(tea.MouseClickMsg{
		X: 22, Y: 4, Button: tea.MouseLeft,
	})
	model = updated
	if model.focus != devicesFocus || model.region != focusSelector {
		t.Fatalf("selector click state = focus %d, region %d", model.focus, model.region)
	}

	model.focus = foldersFocus
	updated, _ = model.updateMouseClick(tea.MouseClickMsg{
		X: 4, Y: 7, Button: tea.MouseLeft,
	})
	model = updated
	if model.folderID != "beta" || model.region != focusMaster {
		t.Fatalf("row click state = folder %q, region %d", model.folderID, model.region)
	}

	updated, _ = model.updateMouseClick(tea.MouseClickMsg{
		X: 14, Y: 2, Button: tea.MouseLeft,
	})
	model = updated
	if model.activeTab != conflictsTab || model.region != focusTabs {
		t.Fatalf("tab click state = tab %d, region %d", model.activeTab, model.region)
	}
}

func TestMouseSelectsFormTabsAndControls(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.link = linkOnline
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.task = &editorState{title: "Edit folder", loading: true, requestID: 1}
	model.editor().loading = false
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, []byte(`{"id":"docs","path":"/data","devices":[]}`), formContext{
		devices: []syncthing.Device{{DeviceID: "REMOTE", Name: "Remote"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	model.editor().form = form

	updated, _ := model.updateMouseClick(tea.MouseClickMsg{
		X: 12, Y: 4, Button: tea.MouseLeft,
	})
	model = updated
	if form.tabs[form.tab].name != "Sharing" {
		t.Fatalf("selected form tab = %q", form.tabs[form.tab].name)
	}
	updated, _ = model.updateMouseClick(tea.MouseClickMsg{
		X: 4, Y: 6, Button: tea.MouseLeft,
	})
	model = updated
	if !findFormField(t, form, "devices").boolValue {
		t.Fatal("membership control was not toggled")
	}
	assertFrameGeometry(t, model.View().Content, 120, 40)
}

// T6: clicks edited a form while it was saving.
func TestClicksDoNotEditAFormWhileItSaves(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{configDocument: json.RawMessage(`{
		"folders":[], "devices":[{"deviceID":"LOCAL","name":"Old"}],
		"options":{"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":-1},
		"gui":{"address":"127.0.0.1:8384","apiKey":"secret"}
	}`)}, Options{})
	m.loading, m.link, m.width, m.height = false, linkOnline, 120, 36
	m.updatedAt = time.Now()
	m.snapshot.System.MyID = "LOCAL"
	m, command := m.openSettingsEditor("General")
	m, _ = m.updateEditorLoaded(command().(editorLoadedMsg))
	setFormField(t, m.editor().form, "devices.0.name", "Local")
	setFormField(t, m.editor().form, "options.minHomeDiskFree.value", "2")
	if m, command = m.saveEditor(); command == nil || !m.editor().saving {
		t.Fatalf("the settings are not saving: %v", m.editor().err)
	}
	document := func() string { raw, _ := m.editor().form.document(); return string(raw) }
	before := document()
	// The tab bar is screen row 4; the GUI tab holds checkboxes.
	m = sendAll(m, tea.MouseClickMsg(tea.Mouse{X: 12, Y: 4, Button: tea.MouseLeft}))
	for y := 6; y < 16; y++ {
		m = sendAll(m, tea.MouseClickMsg(tea.Mouse{X: 60, Y: y, Button: tea.MouseLeft}))
	}
	if document() != before {
		t.Fatal("a click changed the form while it was saving")
	}
}
