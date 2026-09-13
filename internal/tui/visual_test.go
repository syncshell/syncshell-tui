// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/omarchy-QOL/syncshell-tui/internal/conflicts"
	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

func TestIconProfilesAreCompleteAndBounded(t *testing.T) {
	t.Parallel()
	for _, profile := range []IconProfile{IconUnicode, IconNerd, IconASCII} {
		profile := profile
		t.Run(string(profile), func(t *testing.T) {
			t.Parallel()
			set := newIconSet(profile)
			for _, name := range iconNames() {
				glyph := set.glyph(name)
				if glyph == "" {
					t.Errorf("icon %q is missing", name)
				}
				if width := ansi.StringWidth(glyph); width < 1 || width > 3 {
					t.Errorf("icon %q width = %d", name, width)
				}
			}
		})
	}
	if glyph := newIconSet(IconUnicode).glyph("missing"); glyph != "?" {
		t.Fatalf("missing icon = %q", glyph)
	}
}

func TestParseIconProfile(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"", "unicode", "nerd", "ascii"} {
		if _, err := ParseIconProfile(value); err != nil {
			t.Errorf("ParseIconProfile(%q): %v", value, err)
		}
	}
	if _, err := ParseIconProfile("emoji"); err == nil {
		t.Fatal("invalid icon profile was accepted")
	}
}

func TestSemanticIconsUseThemeRoles(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	tests := []struct {
		name string
		want string
	}{
		{"folder", defaultStyles.warning.Render(model.icons.glyph("folder"))},
		{"lan", defaultStyles.success.Render(model.icons.glyph("lan"))},
		{"internet", defaultStyles.info.Render(model.icons.glyph("internet"))},
		{"relay", defaultStyles.magenta.Render(model.icons.glyph("relay"))},
		{"remote", defaultStyles.muted.Render(model.icons.glyph("remote"))},
		{"circle-alert", defaultStyles.danger.Render(model.icons.glyph("circle-alert"))},
	}
	for _, test := range tests {
		if got := model.icon(test.name); got != test.want {
			t.Errorf("icon %q = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestHeaderStatusMarkerIsReadable(t *testing.T) {
	t.Parallel()
	set := newIconSet(IconUnicode)
	if marker := set.glyph("status-small"); marker != "●" || ansi.StringWidth(marker) != 1 {
		t.Fatalf("status marker = %q", marker)
	}
}

func TestDisclosureMarkersAreFullSizeAndProfileAware(t *testing.T) {
	t.Parallel()
	tests := []struct {
		profile IconProfile
		closed  string
		open    string
	}{
		{IconUnicode, "▶", "▼"},
		{IconNerd, "▶", "▼"},
		{IconASCII, ">", "v"},
	}
	for _, test := range tests {
		model := New(context.Background(), &fakeClient{}, Options{Icons: test.profile})
		closed := ansi.Strip(model.sectionTitle("Configuration", false, false))
		open := ansi.Strip(model.sectionTitle("Configuration", true, false))
		if !strings.Contains(closed, test.closed) || !strings.Contains(open, test.open) {
			t.Errorf("%s markers = %q, %q", test.profile, closed, open)
		}
	}
}

func TestDetailRowsExposeTheirHierarchyThroughIndentation(t *testing.T) {
	t.Parallel()
	ordinary := ansi.Strip(fieldRow("i", "Field", "value", 30))
	nested := ansi.Strip(fieldRow("  i", "Nested", "value", 30))
	topLevel := ansi.Strip(topLevelFieldRow("i", "Field", "value", 30))
	if !strings.HasPrefix(ordinary, "   i Field") {
		t.Fatalf("ordinary detail row = %q", ordinary)
	}
	if !strings.HasPrefix(nested, "     i Nested") {
		t.Fatalf("nested detail row = %q", nested)
	}
	if !strings.HasPrefix(topLevel, " i Field") {
		t.Fatalf("top-level row = %q", topLevel)
	}
}

func TestComputeLayout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		width       int
		height      int
		mode        layoutMode
		bodyHeight  int
		masterWidth int
	}{
		{"wide", 120, 40, layoutWide, 34, 40},
		{"wide threshold", 100, 24, layoutWide, 18, 33},
		{"compact", 80, 24, layoutCompact, 18, 80},
		{"minimum", 60, 16, layoutCompact, 10, 60},
		{"too narrow", 59, 24, layoutTooSmall, 24, 0},
		{"too short", 80, 15, layoutTooSmall, 15, 0},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			layout := computeLayout(test.width, test.height, true)
			if layout.mode != test.mode || layout.bodyHeight != test.bodyHeight ||
				layout.masterWidth != test.masterWidth {
				t.Fatalf("layout = %#v", layout)
			}
			if layout.mode == layoutWide &&
				layout.masterWidth+layout.detailWidth+1 != test.width {
				t.Fatalf("pane widths = %#v", layout)
			}
		})
	}
}

func TestVisualPrimitivesKeepCellGeometry(t *testing.T) {
	t.Parallel()
	if value := fitCell("界abc", 4); ansi.StringWidth(value) != 4 {
		t.Fatalf("fitCell width = %d for %q", ansi.StringWidth(value), value)
	}
	if value := centerCell("sync", 10); ansi.StringWidth(value) != 10 {
		t.Fatalf("centerCell width = %d for %q", ansi.StringWidth(value), value)
	}
	layout := computeLayout(120, 40, true)
	content := joinPanes("left", "right", layout)
	lines := strings.Split(content, "\n")
	if len(lines) != layout.bodyHeight {
		t.Fatalf("pane height = %d", len(lines))
	}
	for index, line := range lines {
		if width := ansi.StringWidth(line); width != layout.width {
			t.Fatalf("line %d width = %d", index, width)
		}
	}
}

func TestShellRendersInitialAndConnectedStates(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.width, model.height = 80, 24
	loading := ansi.Strip(model.View().Content)
	if !strings.Contains(loading, "Loading folders and devices") ||
		strings.Contains(loading, "OVERVIEW") {
		t.Fatalf("loading frame:\n%s", loading)
	}

	model.loading = false
	model.err = errors.New("authentication failed")
	failure := ansi.Strip(model.View().Content)
	if !strings.Contains(failure, "Connection failed") ||
		!strings.Contains(failure, "r retry") {
		t.Fatalf("failure frame:\n%s", failure)
	}

	model.online = true
	model.err = nil
	model.updatedAt = time.Now()
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "Documents"}}
	model.keepSelections()
	connected := model.View().Content
	plain := ansi.Strip(connected)
	if !strings.Contains(plain, "OVERVIEW") ||
		!strings.Contains(plain, "View: [Folders] (1) Devices (0)") ||
		!strings.Contains(plain, "Documents") {
		t.Fatalf("connected frame:\n%s", connected)
	}
	assertFrameGeometry(t, connected, 80, 24)
}

func TestOverviewFilterAndSpatialNavigation(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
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
	model = updated.(Model)
	if model.focus != devicesFocus {
		t.Fatal("horizontal navigation did not select devices")
	}
	updated, _ = model.updateKey(keyPress('h'))
	model = updated.(Model)
	if model.focus != foldersFocus {
		t.Fatal("horizontal navigation did not return to folders")
	}

	updated, _ = model.updateKey(keyPress('/'))
	model = updated.(Model)
	updated, _ = model.updateKey(keyPress('b'))
	model = updated.(Model)
	filtered := model.filteredFolders()
	if len(filtered) != 1 || filtered[0].ID != "beta" {
		t.Fatalf("filtered folders = %#v", filtered)
	}
	if model.folderID != "beta" {
		t.Fatalf("selected folder = %q", model.folderID)
	}

	model.overviewFilter.Blur()
	model.region = focusTabs
	updated, _ = model.updateKey(keyPress('l'))
	if updated.(Model).activeTab != conflictsTab {
		t.Fatal("horizontal tab navigation did not select conflicts")
	}
}

func TestOverviewSelectorUsesWarningBrackets(t *testing.T) {
	t.Parallel()
	selector := segmented("View", []string{"Folders", "Devices"},
		[]string{"2/4", "3"}, 0, false)
	if !strings.Contains(selector, defaultStyles.warning.Render("[")) ||
		!strings.Contains(selector, defaultStyles.warning.Render("]")) {
		t.Fatalf("selector brackets are not warning-colored: %q", selector)
	}
	if !strings.Contains(selector, defaultStyles.info.Bold(true).Render("(2/4)")) ||
		!strings.Contains(selector, defaultStyles.info.Bold(true).Render("(3)")) {
		t.Fatalf("selector counts are not info-colored: %q", selector)
	}
}

func TestOverviewMasterStatesLeaveDividerPadding(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "LOCAL"
	model.snapshot.Config.Devices = []syncthing.Device{{
		DeviceID: "LOCAL", Name: "Local",
	}}
	for _, row := range model.deviceMasterRows(40) {
		if row.id != "LOCAL" {
			continue
		}
		plain := ansi.Strip(row.text)
		if ansi.StringWidth(plain) != 40 || !strings.HasSuffix(plain, "LOCAL  ") {
			t.Fatalf("local device row = %q", plain)
		}
		return
	}
	t.Fatal("local device row is missing")
}

func TestTabCyclesMainWorkspaces(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	updated, _ := model.updateKey(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	model = updated.(Model)
	if model.activeTab != conflictsTab {
		t.Fatalf("tab selected workspace %d", model.activeTab)
	}
	updated, _ = model.updateKey(tea.KeyPressMsg(tea.Key{
		Code: tea.KeyTab, Mod: tea.ModShift,
	}))
	if updated.(Model).activeTab != overviewTab {
		t.Fatalf("shift-tab selected workspace %d", updated.(Model).activeTab)
	}
}

func TestDeviceGroupsHaveBlankSeparator(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "LOCAL"
	model.snapshot.Config.Devices = []syncthing.Device{
		{DeviceID: "LOCAL", Name: "Local"},
		{DeviceID: "REMOTE", Name: "Remote"},
	}
	rows := model.deviceMasterRows(40)
	if len(rows) < 4 || rows[2] != (masterRow{}) {
		t.Fatalf("device rows = %#v", rows)
	}
}

func TestFooterHighlightsBracketedKeys(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	plain := ansi.Strip(model.footerView(120))
	for _, wanted := range []string{
		"[tab/S-tab] tabs", "[h/l] folders/devices", "[j/k] select",
		"[/] filter", "[enter] details", "[a] actions", "[?] help", "[q] quit",
	} {
		if !strings.Contains(plain, wanted) {
			t.Errorf("footer does not contain %q: %s", wanted, plain)
		}
	}
	styled := model.footerView(120)
	if !strings.Contains(styled, defaultStyles.accent.Render("[h/l]")) ||
		!strings.Contains(styled, defaultStyles.text.Render("folders/devices")) {
		t.Fatalf("footer styles = %q", styled)
	}
	if !strings.Contains(ansi.Strip(styled), "tabs   [h/l]") {
		t.Fatalf("footer hint spacing = %q", ansi.Strip(styled))
	}
}

func TestFooterWrapsHintsAndReservesScreenRows(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.width, model.height = 80, 24
	model.online = true
	model.updatedAt = time.Now()
	footer := model.footerView(model.width)
	lines := strings.Split(ansi.Strip(footer), "\n")
	if len(lines) < 2 {
		t.Fatalf("footer did not wrap: %q", ansi.Strip(footer))
	}
	for index, line := range lines {
		if width := ansi.StringWidth(line); width != model.width {
			t.Fatalf("footer line %d width = %d", index, width)
		}
	}
	for _, wanted := range []string{"[tab] tabs", "[?] help", "[q] quit"} {
		if !strings.Contains(ansi.Strip(footer), wanted) {
			t.Fatalf("wrapped footer lost %q: %q", wanted, ansi.Strip(footer))
		}
	}
	base := computeLayout(model.width, model.height, true)
	layout := model.screenLayout(true)
	if layout.bodyHeight != base.bodyHeight-len(lines)+1 {
		t.Fatalf("wrapped layout = %#v, footer lines = %d", layout, len(lines))
	}
	assertFrameGeometry(t, model.View().Content, model.width, model.height)
}

func TestQQuitsOutsideTextAndTypesInsideFilter(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.surface = surfaceMenu
	model.menu = &actionMenu{title: "Actions", entries: []actionEntry{{"One", "one"}}}
	updated, command := model.updateKey(keyPress('q'))
	if command == nil {
		t.Fatal("q did not quit from an action menu")
	}
	if _, ok := command().(tea.QuitMsg); !ok {
		t.Fatal("q did not return a quit message")
	}
	if updated.(Model).ctx.Err() == nil {
		t.Fatal("q did not cancel the application context")
	}

	model = New(context.Background(), &fakeClient{}, Options{})
	model.activeTab = overviewTab
	model.overviewFilter.Focus()
	updated, _ = model.updateKey(keyPress('q'))
	model = updated.(Model)
	if model.overviewFilter.Value() != "q" || model.ctx.Err() != nil {
		t.Fatalf("filter q state = value %q, error %v", model.overviewFilter.Value(), model.ctx.Err())
	}
}

func TestDeviceIconsDescribeConnectionPath(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.snapshot.System.MyID = "LOCAL"
	model.snapshot.Connections.Connections = map[string]syncthing.Connection{
		"LAN":     {Connected: true, Type: "tcp-client", IsLocal: true},
		"WAN":     {Connected: true, Type: "quic-client"},
		"RELAY":   {Connected: true, Type: "relay-client"},
		"OFFLINE": {},
	}
	tests := []struct {
		id   string
		want string
	}{
		{"LOCAL", "house"},
		{"LAN", "lan"},
		{"WAN", "internet"},
		{"RELAY", "relay"},
		{"OFFLINE", "remote"},
	}
	for _, test := range tests {
		device := syncthing.Device{DeviceID: test.id}
		if got := model.deviceIconName(device); got != test.want {
			t.Errorf("device %s icon = %q", test.id, got)
		}
	}
}

func TestRemoteGUIAddressRequiresDirectConnection(t *testing.T) {
	t.Parallel()
	device := syncthing.Device{RemoteGUIPort: 8384}
	direct := syncthing.Connection{
		Connected: true, Type: "tcp-client", Address: "tcp://192.0.2.10:22000",
	}
	if got := remoteGUIAddress(device, direct); got != "http://192.0.2.10:8384" {
		t.Fatalf("remote GUI address = %q", got)
	}
	direct.Type = "relay-client"
	if got := remoteGUIAddress(device, direct); got != "" {
		t.Fatalf("relayed remote GUI address = %q", got)
	}
}

func TestNotificationCountUsesHighestSemanticSeverity(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	tests := []struct {
		name    string
		notices []notice
		want    string
	}{
		{"success", []notice{{severity: "info"}}, defaultStyles.success.Render("(1)")},
		{"warning", []notice{{severity: "info"}, {severity: "warning"}},
			defaultStyles.warning.Bold(true).Render("(2)")},
		{"danger", []notice{{severity: "warning"}, {severity: "danger"}},
			defaultStyles.danger.Render("(2)")},
	}
	for _, test := range tests {
		if got := model.noticeCountBadge(test.notices); got != test.want {
			t.Errorf("%s badge = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestCompactCountsTruncateAtOneDecimal(t *testing.T) {
	t.Parallel()
	tests := map[int]string{
		999:       "999",
		1_033:     "1.0k",
		109_274:   "109.2k",
		999_999:   "999.9k",
		1_250_000: "1.2M",
	}
	for value, want := range tests {
		if got := formatCount(value); got != want {
			t.Errorf("formatCount(%d) = %q, want %q", value, got, want)
		}
	}
}

func TestOverviewDetailDisclosuresUseSpatialKeys(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.snapshot.Config.Folders = []syncthing.Folder{{
		ID: "docs", Label: "Documents", RescanIntervalS: 3600,
	}}
	model.keepSelections()
	model.region = focusDetail
	model.detailSection = 1

	before := ansi.Strip(model.View().Content)
	if strings.Contains(before, "watch disabled") {
		t.Fatalf("closed section rendered its fields:\n%s", before)
	}
	updated, _ := model.updateKey(keyPress('l'))
	model = updated.(Model)
	after := ansi.Strip(model.View().Content)
	if !strings.Contains(after, "Rescans") || !strings.Contains(after, "watch disabled") {
		t.Fatalf("opened section did not render its fields:\n%s", after)
	}
	updated, _ = model.updateKey(keyPress('h'))
	if strings.Contains(ansi.Strip(updated.(Model).View().Content), "watch disabled") {
		t.Fatal("left did not close the focused section")
	}
}

func TestMouseTogglesDetailSectionHeading(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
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
	model = updated.(Model)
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
	model.online = true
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
	model = updated.(Model)
	if model.focus != devicesFocus || model.region != focusSelector {
		t.Fatalf("selector click state = focus %d, region %d", model.focus, model.region)
	}

	model.focus = foldersFocus
	updated, _ = model.updateMouseClick(tea.MouseClickMsg{
		X: 4, Y: 7, Button: tea.MouseLeft,
	})
	model = updated.(Model)
	if model.folderID != "beta" || model.region != focusMaster {
		t.Fatalf("row click state = folder %q, region %d", model.folderID, model.region)
	}

	updated, _ = model.updateMouseClick(tea.MouseClickMsg{
		X: 14, Y: 2, Button: tea.MouseLeft,
	})
	model = updated.(Model)
	if model.activeTab != conflictsTab || model.region != focusTabs {
		t.Fatalf("tab click state = tab %d, region %d", model.activeTab, model.region)
	}
}

func TestMouseSelectsFormTabsAndControls(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.surface = surfaceEditor
	model.editor = newEditor("Edit folder")
	model.editor.loading = false
	form, err := newDocumentFormWithContext(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, []byte(`{"id":"docs","path":"/data","devices":[]}`), formContext{
		devices: []syncthing.Device{{DeviceID: "REMOTE", Name: "Remote"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	model.editor.form = form

	updated, _ := model.updateMouseClick(tea.MouseClickMsg{
		X: 12, Y: 4, Button: tea.MouseLeft,
	})
	model = updated.(Model)
	if form.tabs[form.tab].name != "Sharing" {
		t.Fatalf("selected form tab = %q", form.tabs[form.tab].name)
	}
	updated, _ = model.updateMouseClick(tea.MouseClickMsg{
		X: 4, Y: 6, Button: tea.MouseLeft,
	})
	model = updated.(Model)
	if !findFormField(t, form, "devices").boolValue {
		t.Fatal("membership control was not toggled")
	}
	assertFrameGeometry(t, model.View().Content, 120, 40)
}

func TestPopulatedFormAndConfirmationFramesKeepGeometry(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40
	model.surface = surfaceEditor
	model.editor = newEditor("Edit folder")
	model.editor.loading = false
	form, err := newDocumentForm(editorState{
		resourceKind: syncthing.ResourceFolder,
	}, []byte(`{"id":"docs","label":"Documents","path":"/data"}`))
	if err != nil {
		t.Fatal(err)
	}
	model.editor.form = form
	content := model.View().Content
	if plain := ansi.Strip(content); !strings.Contains(plain, "Folder Label") ||
		!strings.Contains(plain, "[h/l] tabs") {
		t.Fatalf("form frame:\n%s", plain)
	}
	assertFrameGeometry(t, content, 120, 40)

	model.editor = nil
	model.surface = surfaceConfirm
	model.confirm = &confirmState{
		title:  "Remove folder Documents?",
		detail: "The Syncthing folder record will be removed. Files remain on disk.",
	}
	content = model.View().Content
	if !strings.Contains(ansi.Strip(content), "Press y to confirm") {
		t.Fatalf("confirmation frame:\n%s", ansi.Strip(content))
	}
	assertFrameGeometry(t, content, 120, 40)
}

func TestAboutAndIdentificationSurfaces(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.snapshot.Version.Version = "v2.1.0"
	model, command := model.openViewer("about")
	message := command().(viewerMsg)
	if !strings.Contains(message.content, "Syncshell TUI") ||
		!strings.Contains(message.content, "v2.1.0") {
		t.Fatalf("about content = %q", message.content)
	}
	model, _ = model.updateViewer(message)
	model, command = model.updateViewerKey(keyPress('l'))
	message = command().(viewerMsg)
	if !strings.Contains(message.content, "License") {
		t.Fatalf("license content = %q", message.content)
	}

	model, _ = model.openViewer("identification")
	model.viewer.target = "DEVICE-ID"
	message = model.loadViewerCmd()().(viewerMsg)
	if !strings.Contains(message.content, "DEVICE-ID") {
		t.Fatalf("identification content = %q", message.content)
	}
}

func TestConflictAndNotificationWorkspacesUseMasterDetail(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.loading = false
	model.online = true
	model.updatedAt = time.Now()
	model.width, model.height = 120, 40

	model.activeTab = conflictsTab
	model.conflicts.loaded = true
	model.conflicts.groups = []conflictdomain.Group{{
		ID: "docs:file", FolderID: "docs", FolderName: "Documents",
		Path: "notes/file.txt", Copies: []conflictdomain.File{{
			Name: "file.sync-conflict.txt", Bytes: 42, Available: true,
		}},
	}}
	model.keepConflictSelection()
	conflicts := model.View().Content
	plain := ansi.Strip(conflicts)
	if !strings.Contains(plain, "Documents") ||
		!strings.Contains(plain, "notes/file.txt") ||
		!strings.Contains(plain, "Conflict details") ||
		!strings.Contains(plain, "Original is missing") {
		t.Fatalf("conflict frame:\n%s", plain)
	}
	assertFrameGeometry(t, conflicts, 120, 40)

	model.activeTab = notificationsTab
	model.snapshot.Config.Options = []byte(
		`{"unackedNotificationIDs":["channelNotification"]}`)
	model.keepNoticeSelection()
	notifications := model.View().Content
	plain = ansi.Strip(notifications)
	if !strings.Contains(plain, "NOTIFICATIONS (1)") ||
		!strings.Contains(plain, "Notification details") ||
		!strings.Contains(plain, "Automatic upgrades") {
		t.Fatalf("notification frame:\n%s", plain)
	}
	assertFrameGeometry(t, notifications, 120, 40)
}

func assertFrameGeometry(t *testing.T, content string, width, height int) {
	t.Helper()
	lines := strings.Split(content, "\n")
	if len(lines) != height {
		t.Fatalf("frame height = %d, want %d", len(lines), height)
	}
	for index, line := range lines {
		if got := ansi.StringWidth(line); got != width {
			t.Fatalf("line %d width = %d, want %d", index, got, width)
		}
	}
}
