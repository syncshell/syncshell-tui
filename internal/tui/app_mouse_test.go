// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestMouseTogglesDetailSectionHeading(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.width, model.height = 120, 29
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "Documents"}}
	model.keepSelections()
	if !model.sectionOpen("folder", 0) {
		t.Fatal("current activity should start open")
	}
	updated, _ := model.updateMouseClick(tea.MouseClickMsg{
		X: 80, Y: 10, Button: tea.MouseLeft,
	})
	model = updated
	if model.sectionOpen("folder", 0) || model.detailSection != 2 ||
		model.region != focusDetail {
		t.Fatalf("section click state = open %t, section %d, region %d",
			model.sectionOpen("folder", 0), model.detailSection, model.region)
	}
}

func TestMouseSelectsTabsCategoriesAndRows(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.width, model.height = 120, 29
	model.snapshot.Config.Folders = []syncthing.Folder{
		{ID: "alpha", Label: "Alpha"},
		{ID: "beta", Label: "Beta"},
	}
	model.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}}
	model.snapshot.System.MyID = "LOCAL"
	model.keepSelections()

	updated, _ := model.updateMouseClick(tea.MouseClickMsg{
		X: 34, Y: 4, Button: tea.MouseLeft,
	})
	model = updated
	if model.focus != devicesFocus || model.region != focusMaster {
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
		X: 18, Y: 2, Button: tea.MouseLeft,
	})
	model = updated
	if model.activeTab != notificationsTab || model.region != focusMaster {
		t.Fatalf("tab click state = tab %d, region %d", model.activeTab, model.region)
	}
}

func TestMouseSelectsFormTabsAndControls(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.width, model.height = 120, 29
	model.task = &editorState{title: "Edit folder", loading: true, requestID: 1}
	model.editor().loading = false
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"docs","path":"/data","devices":[]}`, formContext{
		devices: []syncthing.Device{{DeviceID: "REMOTE", Name: "Remote"}},
	})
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
	assertFrameGeometry(t, model.View().Content, 120, 29)
}

// Clicks edited a form while it was saving.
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

// A narrow terminal shows either the list or the details. A click on the
// details selected an item in the list behind them.
func TestClickOnNarrowDetailsStaysInTheDetails(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.width, m.height = wideWidth-1, 24
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}, {ID: "music"}, {ID: "photos"}}
	click := func(y int) tea.Msg { return tea.MouseClickMsg{X: 10, Y: y, Button: tea.MouseLeft} }
	if m = sendAll(m, click(7)); m.folderID != "music" || m.region != focusMaster {
		t.Fatalf("a click in the list: folder %q, region %d", m.folderID, m.region)
	}
	m = sendAll(m, keyPress('l'))
	open := m.sectionOpen("folder", 0)
	if m = sendAll(m, click(10)); m.sectionOpen("folder", 0) == open {
		t.Error("a click on a heading does not open or close its section")
	}
	for y := 4; y < 22; y++ {
		if y == 7 {
			continue // "Open in file tree"
		}
		if clicked := sendAll(m, click(y)); clicked.folderID != "music" || clicked.focus != foldersFocus || clicked.region != focusDetail {
			t.Fatalf("a click on row %d of the details: folder %q, list %d, region %d", y, clicked.folderID, clicked.focus, clicked.region)
		}
	}
}

// After a click on a tab or on "Devices", j and k did nothing.
func TestKeysMoveInTheListAfterAClick(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}, {ID: "music"}}
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}}
	m.deviceID = "LOCAL"
	click := func(x, y int) tea.Msg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }
	if tab := sendAll(m, click(14, 2), click(2, 2), keyPress('j')); tab.activeTab != overviewTab || tab.folderID != "music" {
		t.Errorf("after a click on a tab: tab %d, folder %q", tab.activeTab, tab.folderID)
	}
	if devices := sendAll(m, click(34, 4), keyPress('j')); devices.focus != devicesFocus || devices.deviceID != "REMOTE" {
		t.Errorf("after a click on Devices: list %d, device %q", devices.focus, devices.deviceID)
	}
}

func TestClickOnATabEndsTheSearch(t *testing.T) {
	t.Parallel()
	for _, from := range []int{overviewTab, conflictsTab} {
		m := clientModel(&fakeClient{})
		m.updatedAt = time.Now()
		m.width, m.height = 120, 29
		m.conflicts.loaded = true
		m.activeTab = from
		m, _ = m.updateKey(keyPress('/'))
		if !m.textInputFocused() {
			t.Fatalf("tab %d: / does not start the search", from)
		}
		for x := 0; m.activeTab == from && x < m.width; x++ {
			if tab, ok := m.tabAt(x); ok && tab == notificationsTab {
				m, _ = m.updateMouseClick(tea.MouseClickMsg{X: x, Y: 2, Button: tea.MouseLeft})
			}
		}
		if m.activeTab != notificationsTab {
			t.Fatalf("tab %d: the click did not choose the other tab", from)
		}
		if m, _ = m.updateKey(keyPress('q')); !m.quitting {
			t.Errorf("tab %d: q still goes into the search that is no longer on the screen", from)
		}
	}
}

// The field of the view before went on taking the keys: q did not quit, and a
// paste into a form that was still loading ended the TUI.
func TestAClickOnAnotherViewLeavesTheFilter(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.updatedAt, m.width, m.height = time.Now(), 120, 24
	m = sendAll(m, keyPress('/'))
	if !m.textInputFocused() {
		t.Fatal("/ does not lead to the filter")
	}
	column := strings.Index(strings.Split(screen(m), "\n")[4], "Devices")
	m = sendAll(m, tea.MouseClickMsg{X: column + 1, Y: 4, Button: tea.MouseLeft})
	if m.focus != devicesFocus || m.textInputFocused() {
		t.Fatalf("view %d, the filter has the keys: %t", m.focus, m.textInputFocused())
	}
	loading, _ := m.dispatchAction(actionEntry{kind: actionAddFolder})
	loading.overviewFilter.Focus() // however it came to that
	if after := sendAll(loading, tea.PasteMsg{Content: "x"}); after.editor() == nil || after.overviewFilter.Value() != "" {
		t.Error("the paste went somewhere")
	}
	if quits := sendAll(m, keyPress('q')); !quits.quitting {
		t.Error("q does not quit")
	}
}
