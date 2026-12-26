// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestFormPreservesUnknownAndAbsentFields(t *testing.T) {
	t.Parallel()
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{
		"id":"folder","path":"/data","future":{"enabled":true}
	}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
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
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{
		"id":"folder","path":"/data","fsWatcherEnabled":false,
		"type":"sendreceive"
	}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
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
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{"id":"folder","path":"/data"}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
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
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{"id":"folder","path":"/data"}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
	field := findFormField(t, form, "rescanIntervalS")
	field.input.SetValue("many")
	field.changed = true
	_, err = form.document()
	if err == nil || !strings.Contains(err.Error(), "Full Rescan Interval") {
		t.Fatalf("error = %v", err)
	}
}

func TestFormPasswordPlaceholderRestoresSecret(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{
		"gui":{"user":"me","password":"secret","address":"127.0.0.1:8384"}
	}`)
	form, err := newDocumentForm(editorState{
		settings: true,
	}, baseline, formContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := findFormField(t, form, "gui.password").displayValue(); got != secretPlaceholder {
		t.Fatalf("password display = %q", got)
	}
	masked, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := restoreSecrets(masked, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(restored, baseline) {
		t.Fatalf("restored = %s", restored)
	}
}

func TestFolderSharingPreservesSecretsByDeviceIdentity(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{
		"id":"folder","path":"/data","devices":[
			{"deviceID":"LOCAL"},
			{"deviceID":"FIRST","encryptionPassword":"first-secret"},
			{"deviceID":"SECOND","encryptionPassword":"second-secret"}
		]
	}`)
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, baseline, formContext{
		myID: "LOCAL",
		devices: []syncthing.Device{
			{DeviceID: "LOCAL"}, {DeviceID: "FIRST"}, {DeviceID: "SECOND"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	first := findFormField(t, form, "devices")
	first.boolValue = false
	first.changed = true
	masked, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := restoreSecrets(masked, baseline)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Devices []syncthing.FolderDevice `json:"devices"`
	}
	if err := json.Unmarshal(restored, &decoded); err != nil {
		t.Fatal(err)
	}
	if hasMember(decoded.Devices, "FIRST") || !hasMember(decoded.Devices, "SECOND") {
		t.Fatalf("members = %#v", decoded.Devices)
	}
	for _, member := range decoded.Devices {
		if member.DeviceID == "SECOND" && member.EncryptionPassword != "second-secret" {
			t.Fatalf("second member = %#v", member)
		}
	}
}

func TestFolderFormUsesWebUITabOrder(t *testing.T) {
	t.Parallel()
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{"id":"folder","path":"/data","devices":[]}`),
		formContext{
			devices:        []syncthing.Device{{DeviceID: "REMOTE"}},
			includeIgnores: true,
		})
	if err != nil {
		t.Fatal(err)
	}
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
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{"id":"folder","path":"/data"}`), formContext{
		ignorePatterns: []string{"*.tmp", "(?d)cache"},
		includeIgnores: true,
	})
	if err != nil {
		t.Fatal(err)
	}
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
	form, err := newDocumentForm(editorState{settings: true}, json.RawMessage(`{
		"devices":[{"deviceID":"LOCAL","name":"Old"}],
		"options":{"minHomeDiskFree":{"value":1,"unit":"%"},"urAccepted":-1},
		"gui":{"address":"127.0.0.1:8384","theme":"default"}
	}`), formContext{myID: "LOCAL", themes: []string{"default", "dark"}})
	if err != nil {
		t.Fatal(err)
	}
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
	form, err := newDocumentForm(editorState{settings: true}, json.RawMessage(`{
		"remoteIgnoredDevices":[
			{"deviceID":"FIRST","name":"First"},{"deviceID":"SECOND","name":"Second"}
		],
		"devices":[{"deviceID":"REMOTE","ignoredFolders":[
			{"id":"alpha"},{"id":"beta"}
		]}],"options":{},"gui":{}
	}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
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

func TestDeviceSharingWritesOneCompleteConfig(t *testing.T) {
	t.Parallel()
	baseline := json.RawMessage(`{
		"future":"keep",
		"devices":[{"deviceID":"REMOTE","name":"Old"}],
		"folders":[
			{"id":"alpha","devices":[{"deviceID":"REMOTE","encryptionPassword":"secret"}]},
			{"id":"beta","devices":[]}
		]
	}`)
	maskedConfig, err := transformSecrets(baseline, nil)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(maskedConfig, &config); err != nil {
		t.Fatal(err)
	}
	device := json.RawMessage(`{"deviceID":"REMOTE","name":"Old"}`)
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceDevice,
	}, device, formContext{config: config})
	if err != nil {
		t.Fatal(err)
	}
	alpha := findFolderMembership(t, form, "alpha")
	alpha.boolValue = false
	alpha.changed = true
	beta := findFolderMembership(t, form, "beta")
	beta.boolValue = true
	beta.input.SetValue("new-secret")
	beta.changed = true
	name := findFormField(t, form, "name")
	name.input.SetValue("New")
	name.changed = true
	maskedDevice, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	document, err := form.deviceConfigDocument(baseline, maskedDevice, "REMOTE")
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(document, &decoded); err != nil {
		t.Fatal(err)
	}
	folders := anySlice(decoded["folders"])
	alphaFolder, _ := folders[0].(map[string]any)
	betaFolder, _ := folders[1].(map[string]any)
	devices := anySlice(decoded["devices"])
	updatedDevice, _ := devices[0].(map[string]any)
	betaPassword := memberEntry(betaFolder, "REMOTE")["encryptionPassword"]
	if decoded["future"] != "keep" || updatedDevice["name"] != "New" ||
		len(anySlice(alphaFolder["devices"])) != 0 || betaPassword != "new-secret" {
		t.Fatalf("configuration = %s", document)
	}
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

func TestSharedDeviceWithoutPasswordStaysClean(t *testing.T) {
	t.Parallel()
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{"id":"folder","path":"/data","devices":[
		{"deviceID":"LOCAL"},{"deviceID":"REMOTE"}
	]}`), formContext{
		myID:    "LOCAL",
		devices: []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	member := findFormField(t, form, "devices")
	if member.input.Value() != "" || member.displayValue() != "[x]" || form.dirty() {
		t.Fatalf("password = %q, display = %q, dirty = %t",
			member.input.Value(), member.displayValue(), form.dirty())
	}
	document, err := form.document()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(document), "nil") {
		t.Fatalf("missing password became text: %s", document)
	}
}

func TestPasswordEditingShowsTheRowAndHowToFinish(t *testing.T) {
	t.Parallel()
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, json.RawMessage(`{"id":"folder","path":"/data","devices":[
		{"deviceID":"LOCAL"},{"deviceID":"REMOTE","encryptionPassword":""}
	]}`), formContext{
		myID:    "LOCAL",
		devices: []syncthing.Device{{DeviceID: "LOCAL"}, {DeviceID: "REMOTE", Name: "remote"}},
	})
	if err != nil {
		t.Fatal(err)
	}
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

// A-18: the ignore editor opened at line 1 with the cursor behind line 14,
// so typing went where nobody looked; in a small terminal lines beyond the
// shown ones were typed blind.
func TestTextAreaShowsWhereTypingGoes(t *testing.T) {
	t.Parallel()
	patterns := make([]any, 14)
	for index := range patterns {
		patterns[index] = fmt.Sprintf("pattern-%02d", index+1)
	}
	for _, size := range [][2]int{{120, 40}, {60, 16}} {
		field := newFormField(fieldSpec{path: "ignore", label: "Ignore patterns", kind: fieldMultiline}, patterns, true)
		form := &formState{tabs: []formTab{{name: "Ignore Patterns", fields: []*formField{field}}}, editing: true}
		form.resize(max(24, size[0]-4), max(5, size[1]-9))
		field.focusArea()
		view := ansi.Strip(form.view(newStyleSet(palette{}), size[0]-2, max(5, size[1]-9)))
		if !strings.Contains(view, "pattern-14") {
			t.Errorf("%dx%d: the line with the cursor is not shown:\n%s", size[0], size[1], view)
		}
	}
}

// A click on a checkbox ends the editing of another field. The form took no
// more keys, as if the checkbox were being edited.
func TestClickOnACheckboxEndsEditing(t *testing.T) {
	t.Parallel()
	form, err := newDocumentForm(editorState{resourceKind: syncthing.ResourceFolder},
		json.RawMessage(`{"id":"folder","path":"/data","rescanIntervalS":60,"fsWatcherEnabled":true}`), formContext{})
	if err != nil {
		t.Fatal(err)
	}
	form.selectTab("Advanced")
	row := func(path string) int {
		return slices.IndexFunc(form.activeFields(), func(field *formField) bool { return field.spec.path == path })
	}
	interval, watcher := row("rescanIntervalS"), row("fsWatcherEnabled")
	form.click(4, interval+2)
	if !form.inputFocused() {
		t.Fatal("the click did not start editing the interval")
	}
	form.click(4, watcher+2)
	if form.editing || form.activeFields()[interval].input.Focused() || form.activeFields()[watcher].boolValue {
		t.Fatalf("after a click on the checkbox: editing %v, checked %v", form.editing, form.activeFields()[watcher].boolValue)
	}
	form.update(keyPress('j'))
	if form.selected == watcher {
		t.Fatal("the form takes no more keys")
	}
}
