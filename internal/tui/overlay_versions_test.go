// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// restoringVersionsModel has a versions overlay whose restore of a.txt runs.
func restoringVersionsModel(t *testing.T) Model {
	t.Helper()
	m := slotModel()
	m.task = &versionsState{folderID: "docs", requestID: 1,
		files: []versionFile{
			{path: "a.txt", versions: []syncthing.FileVersion{{VersionTime: time.Unix(100, 0)}}},
			{path: "b.txt", versions: []syncthing.FileVersion{{VersionTime: time.Unix(70, 0)}}},
		},
		selection: syncthing.RestoreSelection{"a.txt": time.Unix(100, 0)}}
	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter}, keyPress('y'))
	if !m.versions().restoring {
		t.Fatal("restore not started")
	}
	return m
}

func TestVersionDateFilterAppliesWithoutPathFilter(t *testing.T) {
	t.Parallel()
	day := func(value int) time.Time { return time.Date(2026, 1, value, 0, 0, 0, 0, time.UTC) }
	older := syncthing.FileVersion{VersionTime: day(1)}
	newer := syncthing.FileVersion{VersionTime: day(20)}
	state := &versionsState{
		filter: textinput.New(),
		from:   day(10),
		files: []versionFile{
			{path: "both.txt", versions: []syncthing.FileVersion{newer, older}},
			{path: "old.txt", versions: []syncthing.FileVersion{older}},
		},
	}
	model := New(context.Background(), &fakeClient{}, Options{})
	model.task = state

	files := model.filteredVersionFiles()
	if len(files) != 1 || files[0].path != "both.txt" || len(files[0].versions) != 1 ||
		!files[0].versions[0].VersionTime.Equal(day(20)) {
		t.Fatalf("from filter = %#v", files)
	}

	state.from, state.to = time.Time{}, day(10)
	if files = model.filteredVersionFiles(); len(files) != 2 ||
		len(files[0].versions) != 1 || !files[0].versions[0].VersionTime.Equal(day(1)) {
		t.Fatalf("to filter = %#v", files)
	}

	state.to = time.Time{}
	if files = model.filteredVersionFiles(); len(files) != 2 || len(files[0].versions) != 2 {
		t.Fatalf("unfiltered = %#v", files)
	}
}

// A reload that shortened the list left the cursor behind its end, and
// the next pick crashed the TUI.
func TestShorterVersionListKeepsTheCursorInside(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &versionsState{folderID: "docs", requestID: 1, selected: 2, selection: syncthing.RestoreSelection{},
		files: []versionFile{{path: "a"}, {path: "b"}, {path: "zz", versions: []syncthing.FileVersion{{VersionTime: time.Unix(1, 0)}}}}}
	m, _ = m.updateVersions(versionsMsg{generation: m.generation, requestID: 1,
		versions: syncthing.Versions{"a": {{VersionTime: time.Unix(2, 0)}}}})
	if m.versions().selected != 0 {
		t.Fatalf("cursor at %d in a list of %d", m.versions().selected, len(m.versions().files))
	}
	m.cycleVersion(1) // crashed before
}

// A pick hidden by the filter was restored, while the question said
// only "Restore 1 selected files?".
func TestRestoreQuestionNamesHiddenPicks(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &versionsState{folderID: "docs", confirm: true,
		files: []versionFile{
			{path: "report-0.txt", versions: []syncthing.FileVersion{{VersionTime: time.Unix(10, 0)}}},
			{path: "report-1.txt", versions: []syncthing.FileVersion{{VersionTime: time.Unix(20, 0)}}},
		},
		selection: syncthing.RestoreSelection{"report-0.txt": time.Unix(10, 0)}}
	m.versions().filter = textinput.New()
	m.versions().filter.SetValue("report-1")
	view := m.versionsView()
	if !strings.Contains(view, "1 of them hidden by the filter") {
		t.Fatalf("question:\n%s", view)
	}
}

// A pick from a stale list was sent, and Syncthing deleted the file.
func TestRestoreOfAGoneVersionSendsNothing(t *testing.T) {
	t.Parallel()
	client := &fakeClient{versions: syncthing.Versions{"other.txt": {{VersionTime: time.Unix(30, 0)}}}}
	m := clientModel(client)
	m.task = &versionsState{folderID: "docs", requestID: 1,
		files:     []versionFile{{path: "report.txt", versions: []syncthing.FileVersion{{VersionTime: time.Unix(10, 0)}}}},
		selection: syncthing.RestoreSelection{"report.txt": time.Unix(10, 0)}}
	m.beginViewContext()
	m, command := m.restoreSelectedVersions()
	m, _ = m.updateVersionsRestored(command().(versionsRestoredMsg))
	if len(client.writes) != 0 {
		t.Fatal("a version that is gone was sent for restore")
	}
	if m.versions().err == nil || len(m.versions().selection) != 0 || m.versions().files[0].path != "other.txt" {
		t.Fatalf("after the check: err %v, picks %v, files %v", m.versions().err, m.versions().selection, m.versions().files)
	}
}

// A running restore holds the versions view still: r, a new pick, esc and q
// would drop its result or cancel it halfway.
func TestRunningRestoreHoldsStill(t *testing.T) {
	t.Parallel()
	m := restoringVersionsModel(t)
	restoreID := m.versions().requestID
	m = sendAll(m, keyPress('r'), keyPress('j'), keyPress('l'), tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.versions() == nil || m.versions().requestID != restoreID {
		t.Fatal("esc or r went ahead during the restore")
	}
	if _, picked := m.versions().selection["b.txt"]; picked {
		t.Fatal("b.txt was picked while the restore ran")
	}
	if next, command := m.updateKey(keyPress('q')); next.quitting || command != nil {
		t.Fatal("q ended the TUI during a restore")
	}
}

func TestVersionRestoreKeepsOnlyPartialFailuresSelected(t *testing.T) {
	t.Parallel()
	picks := syncthing.RestoreSelection{"ok.txt": time.Unix(10, 0), "failed.txt": time.Unix(20, 0)}
	m := clientModel(&fakeClient{
		versions: syncthing.Versions{
			"ok.txt": {{VersionTime: picks["ok.txt"]}}, "failed.txt": {{VersionTime: picks["failed.txt"]}},
		},
		failures: syncthing.RestoreFailures{"failed.txt": "permission denied"},
	})
	m.task = &versionsState{folderID: "folder", selection: picks, requestID: 1}
	m, command := m.restoreSelectedVersions()
	m, _ = m.updateVersionsRestored(command().(versionsRestoredMsg))
	if m.versions() == nil || len(m.versions().selection) != 1 || m.versions().selection["failed.txt"].IsZero() {
		t.Fatalf("after a partial restore: %#v", m.versions())
	}
}

func TestVersionSetsPickOnlyWhatTheFilterShows(t *testing.T) {
	t.Parallel()
	at := func(second int64) time.Time { return time.Unix(second, 0) }
	m := slotModel()
	m.task = &versionsState{filter: textinput.New(), requestID: 1, selection: syncthing.RestoreSelection{}}
	m, _ = m.updateVersions(versionsMsg{generation: m.generation, requestID: 1, versions: syncthing.Versions{
		"a.txt": {{VersionTime: at(10)}, {VersionTime: at(30)}, {VersionTime: at(20)}},
		"b.txt": {{VersionTime: at(5)}, {VersionTime: at(6)}},
	}})
	picks := func(key rune, filter string) syncthing.RestoreSelection {
		m.versions().filter.SetValue(filter)
		m = sendAll(m, keyPress(key))
		return m.versions().selection
	}
	for _, step := range []struct {
		key    rune
		filter string
		want   syncthing.RestoreSelection
	}{
		{'N', "", syncthing.RestoreSelection{"a.txt": at(30), "b.txt": at(6)}},
		{'O', "a.txt", syncthing.RestoreSelection{"a.txt": at(10), "b.txt": at(6)}},
		{'X', "b.txt", syncthing.RestoreSelection{"a.txt": at(10)}},
		{'X', "", syncthing.RestoreSelection{}},
	} {
		if got := picks(step.key, step.filter); !maps.Equal(got, step.want) {
			t.Errorf("%c with filter %q picks %v, want %v", step.key, step.filter, got, step.want)
		}
	}
}
