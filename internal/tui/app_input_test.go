// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestQuitKeysConfirmUnsavedEditorChanges(t *testing.T) {
	t.Parallel()
	for _, key := range []tea.KeyPressMsg{
		{Code: 'q', Text: "q"},
		{Code: 'c', Mod: tea.ModCtrl},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.task = &editorState{form: &formState{
			baseline: map[string]any{"edited": true},
			initial:  json.RawMessage(`{"edited":false}`),
		}}
		updated, command := model.updateKey(key)
		if command != nil || updated.editor() == nil || !updated.editor().discardConfirm {
			t.Fatalf("%s left editor %#v with command %v", key, updated.editor(), command)
		}
	}
}

func TestQuitKeys(t *testing.T) {
	t.Parallel()
	interrupt := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	for _, key := range []tea.KeyPressMsg{keyPress('q'), interrupt} {
		for _, open := range []task{nil, &actionMenu{entries: []actionEntry{{label: "One"}}}, &editorState{}} {
			m := slotModel()
			m.task = open
			m, command := m.updateKey(key)
			if command == nil {
				t.Fatalf("%s did not quit with %T open", key, open)
			}
			if _, quit := command().(tea.QuitMsg); !quit || m.ctx.Err() == nil {
				t.Errorf("%s with %T open: quit %t, requests stopped: %v", key, open, quit, m.ctx.Err())
			}
		}
	}
	m := sendAll(slotModel(), keyPress('/'), keyPress('q'))
	if m.overviewFilter.Value() != "q" || m.quitting {
		t.Errorf("q in the filter: value %q, quitting %t", m.overviewFilter.Value(), m.quitting)
	}
}

func TestInputClearsFeedbackSoHintsReturn(t *testing.T) {
	t.Parallel()
	for name, message := range map[string]tea.Msg{
		"key":   tea.KeyPressMsg{Code: 'j', Text: "j"},
		"click": tea.MouseClickMsg{Button: tea.MouseLeft},
	} {
		model := New(context.Background(), &fakeClient{}, Options{})
		model.feedback = footerNote{text: "Configuration saved", role: roleSuccess}
		updated, _ := model.Update(message)
		if got := updated.(Model).feedback.text; got != "" {
			t.Errorf("%s kept feedback %q", name, got)
		}
	}
}

// Behind "Terminal too small" keys still paused and moved folders.
func TestKeysWaitWhileTheTerminalIsTooSmall(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.width, m.height = 50, 12
	m = sendAll(m, keyPress('p'), keyPress('j'))
	if m.operation != "" || m.folderID != "docs" {
		t.Fatalf("keys acted behind the notice: operation %q, folder %q", m.operation, m.folderID)
	}
	if next, _ := m.Update(keyPress('q')); !next.(Model).quitting {
		t.Fatal("q did not quit in a small terminal")
	}
}

func TestOverviewFilterAndSpatialNavigation(t *testing.T) {
	t.Parallel()
	model := clientModel(&fakeClient{})
	model.updatedAt = time.Now()
	model.snapshot.Config.Folders = []syncthing.Folder{
		{ID: "alpha", Label: "Alpha"},
		{ID: "beta", Label: "Beta"},
	}
	model.snapshot.Config.Devices = []syncthing.Device{
		{DeviceID: "LOCAL", Name: "Local"},
		{DeviceID: "REMOTE", Name: "Remote"},
	}
	model.snapshot.System.MyID = "LOCAL"
	model.keepSelections()

	updated, _ := model.updateKey(keyPress('l'))
	model = updated
	if model.focus != foldersFocus || model.region != focusDetail {
		t.Fatal("horizontal navigation did not reach the details")
	}
	updated, _ = model.updateKey(keyPress('h'))
	model = updated
	if model.focus != foldersFocus || model.region != focusMaster {
		t.Fatal("horizontal navigation did not return to folders")
	}

	updated, _ = model.updateKey(keyPress('/'))
	model = updated
	updated, _ = model.updateKey(keyPress('b'))
	model = updated
	filtered := model.filteredFolders()
	if len(filtered) != 1 || filtered[0].ID != "beta" {
		t.Fatalf("filtered folders = %#v", filtered)
	}
	if model.folderID != "beta" {
		t.Fatalf("selected folder = %q", model.folderID)
	}

}

func TestItStartsAtTheLeftmostView(t *testing.T) {
	t.Parallel()
	if m := New(context.Background(), &fakeClient{}, Options{}); m.focus != filesFocus || m.activeTab != overviewTab {
		t.Errorf("starts in view %d of tab %d", m.focus, m.activeTab)
	}
}

// Numbers are for the tabs, tab is for the views in the first one.
func TestTabCyclesTheViews(t *testing.T) {
	t.Parallel()
	m := slotModel()
	back := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	next := tea.KeyPressMsg{Code: tea.KeyTab}
	for index, step := range []struct {
		key  tea.KeyPressMsg
		want int
	}{
		{next, devicesFocus}, {next, filesFocus}, {next, foldersFocus}, {back, filesFocus}, {back, devicesFocus},
		{keyPress('l'), devicesFocus}, {back, devicesFocus}, {keyPress('l'), devicesFocus}, {next, devicesFocus}, {next, filesFocus}, // the details belong to a list
		{keyPress(']'), foldersFocus}, {keyPress('['), filesFocus},
	} {
		m = sendAll(m, step.key)
		if m.focus != step.want || m.activeTab != overviewTab || index != 5 && index != 7 && m.region != focusMaster {
			t.Fatalf("step %d: view %d of tab %d, region %d, want %d", index, m.focus, m.activeTab, m.region, step.want)
		}
	}
	for _, tab := range []int{conflictsTab, notificationsTab} {
		if other := sendAll(m, keyPress(rune('1'+tab)), next); other.activeTab != tab || other.focus != m.focus {
			t.Errorf("tab went from tab %d to %d, view %d", tab, other.activeTab, other.focus)
		}
	}
}

func TestPanesResize(t *testing.T) {
	t.Parallel()
	narrower, wider := tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl}
	times := func(m Model, key tea.KeyPressMsg, count int) Model {
		for range count {
			m = sendAll(m, key)
		}
		return m
	}
	column := func(m Model) int { return m.screenLayout(true).masterWidth }
	for tab := range 3 {
		m := slotModel()
		m.width, m.activeTab = 160, tab
		usual := column(m)
		if got := column(sendAll(m, wider)); got != usual+2 {
			t.Errorf("tab %d: %d after one step from %d", tab, got, usual)
		}
		if got := column(sendAll(m, keyPress('>'), keyPress('>'), keyPress('<'))); got != usual+2 {
			t.Errorf("tab %d: %d after > > < from %d", tab, got, usual)
		}
		// Held at an edge, the line leaves it with the next key the other way.
		for _, held := range []Model{times(m, narrower, 99), times(m, wider, 99)} {
			layout := held.screenLayout(true)
			if layout.masterWidth+layout.detailWidth+1 != m.width || layout.detailWidth < leastPane {
				t.Errorf("tab %d: panes of %d and %d", tab, layout.masterWidth, layout.detailWidth)
			}
			if tab == overviewTab && !strings.Contains(screen(held), "Devices") {
				t.Errorf("a view is cut off:\n%s", screen(held))
			}
			assertFrameGeometry(t, held.View().Content, m.width, m.height)
		}
		if edge := times(m, wider, 99); column(sendAll(edge, narrower)) != column(edge)-2 {
			t.Errorf("tab %d: stuck at the right edge", tab)
		}
	}
	m := sendAll(slotModel(), wider)
	if tree := sendAll(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}); tree.moved[treePanes] != 0 || tree.moved[listPanes] == 0 {
		t.Errorf("the tree moved with the lists: %v", tree.moved)
	}
	m.width, m.height = wideWidth-1, stackHeight-1
	if m = sendAll(m, wider); !strings.Contains(screen(m), "one pane at a time") {
		t.Errorf("no word on why nothing moves:\n%s", screen(m))
	}
}

// In a narrow window "Files" was cut off.
func TestEveryViewShowsAtEveryWidth(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Folders = make([]syncthing.Folder, 91)
	m.snapshot.Config.Devices = make([]syncthing.Device, 107)
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {LocalFiles: 811_234}}
	row := func() string {
		line, _, _ := strings.Cut(ansi.Strip(m.overviewMasterView(m.screenLayout(true).masterWidth, 20)), "\n")
		return line
	}
	for m.width = minimumWidth; m.width <= 200; m.width++ {
		for m.focus = filesFocus; m.focus <= devicesFocus; m.focus++ {
			for _, m.region = range []focusRegion{focusMaster, focusDetail} {
				row := row()
				if m.width >= 90 && (!strings.Contains(row, "(811k)") || !strings.Contains(row, "(91)") || !strings.Contains(row, "(107)")) {
					t.Fatalf("%d columns: %q", m.width, row)
				}
				for view, name := range overviewViews {
					at := strings.Index(row, name)
					if at < 0 {
						t.Fatalf("%d columns, view %d: %q lost %s", m.width, m.focus, row, name)
					}
					if clicked, _ := m.clickOverviewSelector(at + 1); clicked.focus != view {
						t.Fatalf("%d columns: a click on %s in %q chose %d", m.width, name, row, clicked.focus)
					}
				}
			}
		}
	}
}

// Pasted text goes into the focused input and never acts as a key, also when
// it reads like one. Without an input nothing happens.
func TestPasteGoesIntoTheFocusedInput(t *testing.T) {
	t.Parallel()
	paste := func(m Model, text string) Model { return sendAll(m, tea.PasteMsg{Content: text}) }
	for _, test := range []struct {
		kind       fieldKind
		value      any
		text, want string
	}{
		{fieldText, "", "ABC-DEF\n", "ABC-DEF"},
		{fieldText, "", "one\ntwo", "one two"},
		{fieldText, "", "ctrl+s", "ctrl+s"},
		{fieldText, "", "esc", "esc"},
		{fieldPassword, secretPlaceholder, "new secret\r\n", "new secret"},
		{fieldMultiline, []any{}, "*.tmp\n/build\n", "*.tmp\n/build\n"},
	} {
		m := slotModel()
		field := newFormField(fieldSpec{path: "x", kind: test.kind}, test.value, true)
		m.task = &editorState{form: &formState{tabs: []formTab{{fields: []*formField{field}}}}}
		m = paste(m, "too early")
		m = paste(sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter}), test.text)
		if m.editor() == nil || m.editor().saving || !m.textInputFocused() {
			t.Fatalf("pasting %q acted as a key", test.text)
		}
		got := field.input.Value()
		if test.kind == fieldMultiline {
			got = field.area.Value()
		}
		if got != test.want || !field.changed {
			t.Errorf("kind %d: pasted %q, got %q", test.kind, test.text, got)
		}
	}
	m := paste(sendAll(slotModel(), keyPress('/')), "no such folder\n")
	if got := m.overviewFilter.Value(); got != "no such folder" || m.folderID != "" {
		t.Errorf("folder filter %q, selected %q", got, m.folderID)
	}
	m = slotModel()
	m.task = &versionsState{folderID: "docs", filter: textinput.New()}
	if m = paste(sendAll(m, keyPress('/')), "report\n"); m.versions().filter.Value() != "report" {
		t.Errorf("versions filter %q", m.versions().filter.Value())
	}
}

// Quitting cancels every request, so a conflict restore was cut off between
// the file and the scan, without a word about the file.
func TestQuitWaitsForAConflictRestore(t *testing.T) {
	t.Parallel()
	m := conflictModel(conflictdomain.Group{ID: "one", Path: "one.txt", Copies: []conflictdomain.File{conflictCopy("one.copy.txt")}})
	m, _ = m.restoreConflictAction("one", "one.copy.txt")
	for _, key := range []tea.KeyPressMsg{keyPress('q'), {Code: 'c', Mod: tea.ModCtrl}} {
		if next, _ := m.updateKey(key); next.quitting || next.ctx.Err() != nil || next.feedback.text == "" {
			t.Errorf("%s: quitting %t, requests stopped: %v, says %q", key, next.quitting, next.ctx.Err(), next.feedback.text)
		}
	}
}

// Lists and details work alike in every tab and view.
func TestEveryViewHasTheSameKeys(t *testing.T) {
	t.Parallel()
	enter, next, back := tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	copied := conflictCopy("a.txt")
	start := conflictModel(conflictdomain.Group{ID: "a", Path: "a.txt", Current: &copied, Copies: []conflictdomain.File{conflictCopy("a.copy.txt")}})
	start.link, start.updatedAt, start.conflicts.loaded = linkOnline, time.Now(), true
	start.width, start.height = 120, 40
	start.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}}
	start.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "A"}}
	start.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"NEW": {Name: "new"}}
	start.keepSelections()
	start.keepNoticeSelection()
	for name, view := range map[string]struct {
		tab, focus int
		head       string
	}{
		"files": {overviewTab, filesFocus, "View: [Files]"}, "folders": {overviewTab, foldersFocus, "[Folders]"}, "devices": {overviewTab, devicesFocus, "[Devices]"},
		"notifications": {notificationsTab, foldersFocus, "View: [Notifications] (1)"}, "conflicts": {conflictsTab, foldersFocus, "View: [Filter]  / name or folder"},
	} {
		m := start
		m.activeTab, m.focus, m.region = view.tab, view.focus, focusMaster
		if !strings.Contains(screen(m), view.head) || strings.Contains(screen(m), "[Details]") {
			t.Errorf("%s: the head is not %q:\n%s", name, view.head, screen(m))
		}
		in := sendAll(m, enter)
		if in.region != focusDetail || in.focus != view.focus || in.task != nil || !strings.Contains(screen(in), "[Details]") || strings.Contains(screen(in), view.head) {
			t.Fatalf("%s: enter does not lead to the details:\n%s", name, screen(in))
		}
		for key, message := range map[string]tea.Msg{"h": keyPress('h'), "esc": tea.KeyPressMsg{Code: tea.KeyEscape}, "tab": next, "shift+tab": back} {
			if out := sendAll(in, message); out.region != focusMaster || out.focus != view.focus || out.activeTab != view.tab {
				t.Errorf("%s: %s leads to view %d of tab %d, region %d", name, key, out.focus, out.activeTab, out.region)
			}
		}
		if single := view.tab != overviewTab; single && (sendAll(m, next).region != focusDetail || sendAll(m, next, next).region != focusMaster) {
			t.Errorf("%s: tab does not go between the list and the details", name)
		}
		for _, model := range []Model{m, in} {
			footer := ansi.Strip(model.footerView(120))
			for _, hint := range []string{"[1-3] tabs", "[tab] views", "[hjkl] moves", "[enter] ", "[a]ctions", "[?] help", "[q]uit"} {
				if !strings.Contains(footer, hint) || strings.Index(footer, hint) != strings.Index(ansi.Strip(start.footerView(120)), hint) && hint != "[?] help" && hint != "[q]uit" {
					t.Errorf("%s: %q is missing or somewhere else: %q", name, hint, footer)
				}
			}
		}
	}
}

// The line jumped with every change of the tab or the view.
func TestTheLineStartsInTheMiddleEverywhere(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.updatedAt, m.conflicts.loaded = time.Now(), true
	for _, width := range []int{stackWidth, 90, 120, 151, 200} {
		m.width, m.height = width, 40
		for _, tab := range []int{overviewTab, notificationsTab, conflictsTab} {
			for _, focus := range []int{filesFocus, foldersFocus, devicesFocus} {
				m.activeTab, m.focus = tab, focus
				layout := m.screenLayout(true)
				rows := strings.Split(ansi.Strip(m.workspaceBody(layout)), "\n")
				if layout.masterWidth != width/2 || ansi.StringWidth(rows[5][:strings.LastIndex(rows[5], "│")]) != width/2 {
					t.Errorf("%d columns, tab %d, view %d: the line is at %d", width, tab, focus, layout.masterWidth)
				}
			}
		}
	}
}

// In a narrow window the list stands above its details, if both have room there.
func TestListStandsAboveItsDetailsWhenNarrow(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		width, height int
		want          layoutMode
	}{
		{stackWidth, 40, layoutWide}, {stackWidth - 1, 40, layoutStacked}, {stackWidth - 1, stackHeight, layoutStacked}, {stackWidth - 1, stackHeight - 1, layoutWide},
		{wideWidth - 1, stackHeight, layoutStacked}, {wideWidth - 1, stackHeight - 1, layoutCompact}, {minimumWidth, 40, layoutStacked},
	} {
		if got := computeLayout(test.width, test.height, true).mode; got != test.want {
			t.Errorf("%d by %d: mode %d, want %d", test.width, test.height, got, test.want)
		}
	}
	m := slotModel()
	m.updatedAt, m.conflicts.loaded, m.width = time.Now(), true, 60
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}, {ID: "music"}}
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "A"}}
	m.keepSelections()
	for m.height = stackHeight; m.height <= 60; m.height++ {
		for _, tab := range []int{overviewTab, notificationsTab, conflictsTab} {
			for _, m.region = range []focusRegion{focusMaster, focusDetail} {
				m.activeTab = tab
				layout := m.screenLayout(true)
				if apart := layout.masterHeight - layout.detailHeight; apart < 0 || apart > 1 || layout.masterHeight+layout.detailHeight+1 != layout.bodyHeight {
					t.Fatalf("%d rows: %d and %d of %d", m.height, layout.masterHeight, layout.detailHeight, layout.bodyHeight)
				}
				shown := screen(m)
				assertFrameGeometry(t, m.View().Content, m.width, m.height)
				if !strings.Contains(shown, "Details") || strings.Contains(shown, "[Details]") != (m.region == focusDetail) {
					t.Fatalf("%d rows, tab %d: the details are not below:\n%s", m.height, tab, shown)
				}
			}
		}
	}
	m.activeTab, m.region, m.height = overviewTab, focusMaster, 34
	at := func(m Model, text string) int {
		for y, line := range strings.Split(screen(m), "\n") {
			if strings.Contains(line, text) {
				return y
			}
		}
		t.Fatalf("no %q in\n%s", text, screen(m))
		return 0
	}
	click := func(m Model, y int) Model { return sendAll(m, tea.MouseClickMsg{X: 8, Y: y, Button: tea.MouseLeft}) }
	if chosen := click(m, at(m, "■ music")); chosen.folderID != "music" || chosen.region != focusMaster {
		t.Errorf("a click in the list: %q, region %d", chosen.folderID, chosen.region)
	}
	open := m.sectionOpen("folder", 1)
	if folded := click(m, at(m, "Configuration")); folded.sectionOpen("folder", 1) == open || folded.region != focusDetail || folded.folderID != "docs" {
		t.Errorf("a click in the details: open %t, region %d, %q", open, folded.region, folded.folderID)
	}
	click(m, at(m, "Configuration")) // it is shared, so back as it was
	line := at(m, " Details") - 1
	if same := click(m, line); same.region != focusMaster || same.folderID != "docs" {
		t.Error("a click on the line does something")
	}
	m.region, m.detailSection = focusDetail, len(m.detailActions())+sectionCount
	if !strings.Contains(screen(m), "QR code") {
		t.Errorf("the last row of the details is not reached:\n%s", screen(m))
	}
	m.region = focusMaster
	lower := sendAll(m, keyPress('>'), keyPress('>'))
	if at(lower, " Details")-1 != line+2 || at(sendAll(lower, keyPress('<')), " Details")-1 != line+1 {
		t.Errorf("the line went from %d to %d", line, at(lower, " Details")-1)
	}
	for _, key := range []rune{'<', '>'} {
		edge := m
		for range 60 {
			edge = sendAll(edge, keyPress(key))
		}
		layout, back := edge.screenLayout(true), sendAll(edge, keyPress('<'+'>'-key)).screenLayout(true)
		if min(layout.masterHeight, layout.detailHeight) != leastRows || back.masterHeight == layout.masterHeight {
			t.Errorf("%c: %d and %d, then %d", key, layout.masterHeight, layout.detailHeight, back.masterHeight)
		}
	}
}
