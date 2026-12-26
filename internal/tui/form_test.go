// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestFormPreservesUnknownAndAbsentFields(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{
		"id":"folder","path":"/data","future":{"enabled":true}
	}`, formContext{})
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(document, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["label"]; ok {
		t.Fatalf("absent form field was introduced: %s", document)
	}
	future, _ := decoded["future"].(map[string]any)
	if future["enabled"] != true {
		t.Fatalf("unknown field was not preserved: %s", document)
	}
}

func TestFormSerializesTypedChanges(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{
		"id":"folder","path":"/data","fsWatcherEnabled":false,
		"type":"sendreceive"
	}`, formContext{})
	watcher := findFormField(t, form, "fsWatcherEnabled")
	watcher.boolValue = true
	watcher.changed = true
	folderType := findFormField(t, form, "type")
	folderType.selectIndex = 1
	folderType.changed = true
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(document, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["fsWatcherEnabled"] != true || decoded["type"] != "sendonly" {
		t.Fatalf("typed changes = %s", document)
	}
}

func TestFormNavigationAndInputOwnership(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"folder","path":"/data"}`, formContext{})
	form.update(keyPress('l'))
	if form.tab != 1 {
		t.Fatalf("tab = %d", form.tab)
	}
	form.update(keyPress('h'))
	form.update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	if form.selected != 1 {
		t.Fatalf("selected field = %d", form.selected)
	}
	form.update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if !form.inputFocused() {
		t.Fatal("text field did not take focus")
	}
	before := form.activeFields()[form.selected].input.Value()
	form.update(keyPress('1'))
	if value := form.activeFields()[form.selected].input.Value(); value != before+"1" {
		t.Fatalf("input value = %q", value)
	}
	if form.tab != 0 {
		t.Fatalf("character input changed tab to %d", form.tab)
	}
}

func TestFormRejectsInvalidNumber(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"folder","path":"/data"}`, formContext{})
	field := findFormField(t, form, "rescanIntervalS")
	field.input.SetValue("many")
	field.changed = true
	_, err := form.document()
	if err == nil || !strings.Contains(err.Error(), "Full Rescan Interval") {
		t.Fatalf("error = %v", err)
	}
}

func TestFolderFormUsesWebUITabOrder(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"folder","path":"/data","devices":[]}`, formContext{
		devices:        []syncthing.Device{{DeviceID: "REMOTE"}},
		includeIgnores: true,
	})
	var names []string
	for _, tab := range form.tabs {
		names = append(names, tab.name)
	}
	want := []string{
		"General", "Sharing", "File Versioning", "Ignore Patterns", "Advanced",
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("tabs = %#v", names)
	}
}

func TestIgnorePatternsAreExternalToFolderDocument(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"folder","path":"/data"}`, formContext{
		ignorePatterns: []string{"*.tmp", "(?d)cache"},
		includeIgnores: true,
	})
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(document), "__ignorePatterns") {
		t.Fatalf("external field leaked into folder document: %s", document)
	}
	field := findFormField(t, form, "__ignorePatterns")
	field.area.SetValue("*.tmp\ncache")
	patterns, changed := form.multilineValue("__ignorePatterns")
	if !changed || strings.Join(patterns, ",") != "*.tmp,cache" || !form.dirty() {
		t.Fatalf("patterns = %#v changed = %t dirty = %t", patterns, changed, form.dirty())
	}
}

func TestSettingsFormUsesWebUITabsAndArrayPaths(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{settings: true}, `{
		"devices":[{"deviceID":"LOCAL","name":"Old"}],
		"options":{"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":-1},
		"gui":{"address":"127.0.0.1:8384","theme":"default"}
	}`, formContext{myID: "LOCAL", themes: []string{"default", "dark"}})
	var names []string
	for _, tab := range form.tabs {
		names = append(names, tab.name)
	}
	want := []string{"General", "GUI", "Connections", "Ignored Devices", "Ignored Folders"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("tabs = %#v", names)
	}
	name := findFormField(t, form, "devices.0.name")
	name.input.SetValue("Local")
	name.changed = true
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Devices []syncthing.Device `json:"devices"`
	}
	if err := json.Unmarshal(document, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Devices[0].Name != "Local" {
		t.Fatalf("settings document = %s", document)
	}
}

func TestSettingsFormRemovesOnlySelectedIgnoredEntries(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{settings: true}, `{
		"remoteIgnoredDevices":[
			{"deviceID":"FIRST","name":"First"},{"deviceID":"SECOND","name":"Second"}
		],
		"devices":[{"deviceID":"REMOTE","ignoredFolders":[
			{"id":"alpha"},{"id":"beta"}
		]}],"options":{},"gui":{}
	}`, formContext{})
	for _, tab := range form.tabs {
		for _, field := range tab.fields {
			if field.spec.memberID == "FIRST" || field.spec.folderID == "alpha" {
				field.boolValue = false
				field.changed = true
			}
		}
	}
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(document), "FIRST") || strings.Contains(string(document), "alpha") ||
		!strings.Contains(string(document), "SECOND") || !strings.Contains(string(document), "beta") {
		t.Fatalf("settings document = %s", document)
	}
}

func newForm(t *testing.T, editor editorState, document string, formCtx formContext) *formState {
	t.Helper()
	form, err := newDocumentForm(editor, json.RawMessage(document), formCtx)
	if err != nil {
		t.Fatal(err)
	}
	return form
}

func findFormField(t *testing.T, form *formState, path string) *formField {
	t.Helper()
	for _, tab := range form.tabs {
		for _, field := range tab.fields {
			if field.spec.path == path {
				return field
			}
		}
	}
	t.Fatalf("form field %q not found", path)
	return nil
}

func findFolderMembership(t *testing.T, form *formState, folderID string) *formField {
	t.Helper()
	for _, tab := range form.tabs {
		for _, field := range tab.fields {
			if field.spec.kind == fieldFolderMembership && field.spec.folderID == folderID {
				return field
			}
		}
	}
	t.Fatalf("folder membership %q not found", folderID)
	return nil
}

func TestPasswordEditingShowsTheRowAndHowToFinish(t *testing.T) {
	t.Parallel()
	form := newForm(t, editorState{resourceKind: syncthing.ResourceFolder}, `{"id":"folder","path":"/data","devices":[
		{"deviceID":"LOCAL"},{"deviceID":"REMOTE","encryptionPassword":""}
	]}`, formContext{
		myID:    "LOCAL",
		devices: []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE", Name: "remote"}},
	})
	form.selectTab("Sharing")
	if !hasHint(form.footerHints(), "e") {
		t.Fatalf("shared row hints = %#v", form.footerHints())
	}
	form.update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if !form.editing || !hasHint(form.footerHints(), "enter/esc") || hasHint(form.footerHints(), "e") {
		t.Fatalf("editing = %t, hints = %#v", form.editing, form.footerHints())
	}
	if view := ansi.Strip(form.view(newStyleSet(palette{}), 80, 10)); !strings.Contains(view, "password") {
		t.Fatalf("editing row hides the password prompt:\n%s", view)
	}
	form.update(tea.KeyPressMsg{Code: 's', Text: "s"})
	form.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(document), `"encryptionPassword":"s"`) {
		t.Fatalf("document = %s", document)
	}
}

func hasHint(hints []footerHint, key string) bool {
	for _, hint := range hints {
		if hint.key == key {
			return true
		}
	}
	return false
}

func setFormField(t *testing.T, form *formState, path, value string) {
	t.Helper()
	if form == nil {
		t.Fatal("editor form is unavailable")
	}
	for _, tab := range form.tabs {
		for _, field := range tab.fields {
			if field.spec.path == path {
				field.input.SetValue(value)
				field.changed = true
				return
			}
		}
	}
	t.Fatalf("form field %q not found", path)
}

// A configuration without a theme showed "[<nil>]" as the chosen one.
func TestSettingsWithoutAThemeShowNoNil(t *testing.T) {
	t.Parallel()
	for _, themes := range [][]string{nil, {"default", "dark"}} {
		form := newForm(t, editorState{settings: true}, `{"devices":[],"options":{},"gui":{"address":"127.0.0.1:8384"}}`, formContext{themes: themes})
		for _, tab := range form.tabs {
			for _, field := range tab.fields {
				if shown := field.displayValue(); strings.Contains(shown, "nil") {
					t.Errorf("themes %q: %s shows %q", themes, field.spec.label, shown)
				}
			}
		}
		if form.dirty() {
			t.Errorf("themes %q: untouched settings count as changed", themes)
		}
	}
}

func TestLeftAndRightChangeAChoice(t *testing.T) {
	t.Parallel()
	client := &fakeClient{configDocument: json.RawMessage(
		`{"options":{"minHomeDiskFree":{"value":1,"unit":"%"}},"gui":{"address":"127.0.0.1:8384"},"folders":[],"devices":[]}`)}
	m, command := clientModel(client).openSettingsEditor("General")
	m = loadedEditor(t, m, command)
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	// From % to kB and MB, and one back.
	m = sendAll(m, keyPress('j'), enter, keyPress('l'), tea.KeyPressMsg{Code: tea.KeyRight}, keyPress('h'), enter)
	if _, saved := savedEditor(t, m); saved.err != nil {
		t.Fatal(saved.err)
	}
	if want := []string{`patch options {"minHomeDiskFree":{"unit":"kB","value":1}}`}; !slices.Equal(client.writes, want) {
		t.Fatalf("written: %q, want %q", client.writes, want)
	}
}
