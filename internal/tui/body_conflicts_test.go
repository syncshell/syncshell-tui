// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func conflictCopy(name string) conflictdomain.File {
	return conflictdomain.File{Path: name, Name: name, Available: true}
}

func conflictModel(groups ...conflictdomain.Group) Model {
	model := New(context.Background(), &fakeClient{}, Options{})
	model.host = localfiles.Capabilities{Restore: true}
	model.activeTab = conflictsTab
	model.conflicts.groups = groups
	model.conflicts.selected = groups[0].ID
	return model
}

// Before the first load no folders are known; the conflicts tab opened then
// said "No sync conflicts found" for good.
func TestConflictsTabWaitsForTheFirstLoad(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{}, Options{})
	if m, _ = m.updateKey(keyPress('3')); m.activeTab != overviewTab || m.conflicts.loading {
		t.Fatalf("tab %d, conflicts loading %v", m.activeTab, m.conflicts.loading)
	}
	m.updatedAt = time.Now()
	if m, _ = m.updateKey(keyPress('3')); m.activeTab != conflictsTab || !m.conflicts.loading {
		t.Fatalf("after the first load: tab %d, conflicts loading %v", m.activeTab, m.conflicts.loading)
	}
}

func TestLeavingConflictTabCancelsTabWork(t *testing.T) {
	t.Parallel()
	model := New(context.Background(), &fakeClient{}, Options{})
	model.updatedAt = time.Now()
	model.loading = false
	model.snapshot.Config.Folders = []syncthing.Folder{{ID: "folder"}}
	updated, command := model.selectTab(conflictsTab)
	model = updated
	if command == nil || model.viewCtx == nil || !model.conflicts.loading {
		t.Fatal("entering conflict tab did not start cancellable work")
	}
	requestID := model.conflicts.requestID
	viewCtx := model.viewCtx
	updated, _ = model.selectTab(overviewTab)
	model = updated
	if viewCtx.Err() == nil || model.conflicts.loading ||
		model.conflicts.requestID == requestID {
		t.Fatal("leaving conflict tab did not cancel and invalidate its work")
	}
}

// A folder that could not be searched, such as a paused one, was passed over
// in silence: "No sync conflicts found", although its conflict was still there.
func TestUncheckedFoldersAreNamed(t *testing.T) {
	t.Parallel()
	for want, folders := range map[string][]syncthing.Folder{
		"Not checked: alpha: paused":                         {{ID: "alpha", Paused: true}},
		"2 folders not checked: alpha: paused, beta: paused": {{ID: "beta", Paused: true}, {ID: "alpha", Paused: true}},
	} {
		m := slotModel()
		m.conflicts.requestID, m.conflicts.loading = 1, true
		m, _ = m.updateConflicts(conflictsMsg{generation: m.generation, requestID: 1,
			result: conflictdomain.List(context.Background(), &fakeClient{}, folders)})
		if view := ansi.Strip(m.conflictMasterView(80, 10)); !strings.Contains(view, want) ||
			strings.Contains(view, "conflicts found") {
			t.Errorf("view:\n%s", view)
		}
	}
}

func TestConfirmedRestoreKeepsItsCopyAfterARefresh(t *testing.T) {
	t.Parallel()
	notes := conflictdomain.Group{ID: "notes", Root: "/data", Path: "notes.txt",
		Copies: []conflictdomain.File{conflictCopy("notes.one.txt"), conflictCopy("notes.two.txt")}}
	other := conflictdomain.Group{ID: "todo", Root: "/data", Path: "todo.txt",
		Copies: []conflictdomain.File{conflictCopy("todo.one.txt")}}
	model := conflictModel(notes, other)
	model, _ = model.confirmConflictRestore("notes.one.txt")
	// Before y, a refresh moves the selection and reorders the copies.
	model.conflicts.selected = "todo"
	group := &model.conflicts.groups[0]
	group.Copies[0], group.Copies[1] = group.Copies[1], group.Copies[0]
	if _, index, ok := model.conflictCopy(model.confirm().target, model.confirm().path); !ok ||
		model.conflicts.groups[0].Copies[index].Path != "notes.one.txt" {
		t.Fatal("the confirmed copy was not found by its path")
	}
	model.conflicts.groups = model.conflicts.groups[1:]
	updated, command := model.updateConfirm(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if command != nil || updated.err == nil {
		t.Fatal("a restore went ahead although its conflict is gone")
	}
}

// A restore answers wherever the user is by then: its failure was lost after a
// change of tabs and later reported as "Conflict copy restored". It leaves all
// other conflicts in the list.
func TestConflictRestoreReportsItsOwnResult(t *testing.T) {
	t.Parallel()
	one := conflictdomain.Group{ID: "one", Path: "one.txt", Copies: []conflictdomain.File{conflictCopy("one.copy.txt")}}
	two := conflictdomain.Group{ID: "two", Path: "two.txt",
		Copies: []conflictdomain.File{conflictCopy("two.a.txt"), conflictCopy("two.b.txt")}}
	start := conflictModel(one, two)
	running, command := start.restoreConflictAction("one", "one.copy.txt")
	if command == nil || running.operation == "" {
		t.Fatal("the restore does not hold the write slot")
	}
	if second, again := running.restoreConflictAction("two", "two.a.txt"); again != nil || !strings.Contains(second.feedback.text, "still running") {
		t.Fatal("a second restore started beside the first")
	}
	running, _ = running.loadConflicts("") // it may see the state before the restore
	stale := conflictsMsg{generation: running.generation, requestID: running.conflicts.requestID,
		result: conflictdomain.Result{Groups: running.conflicts.groups}}

	answer := func(m Model, group, path string, restored bool, err error) Model {
		return sendAll(m, conflictRestoredMsg{generation: m.generation, groupID: group, path: path, restored: restored, err: err})
	}
	failed := sendAll(answer(running, "one", "one.copy.txt", false, errors.New("folder path changed")), stale)
	if failed.err == nil || failed.operation != "" || failed.feedback.text != "" || len(failed.conflicts.groups) != 2 {
		t.Errorf("after a failure: err %v, operation %q, note %q, %d conflicts",
			failed.err, failed.operation, failed.feedback.text, len(failed.conflicts.groups))
	}
	done := sendAll(answer(running, "one", "one.copy.txt", true, nil), stale)
	if done.feedback.text != "Conflict copy restored" || done.operation != "" || done.conflicts.loading ||
		len(done.conflicts.groups) != 1 || done.conflicts.selected != "two" {
		t.Errorf("after the restore: note %q, operation %q, searching %t, %+v",
			done.feedback.text, done.operation, done.conflicts.loading, done.conflicts.groups)
	}
	partly := answer(done, "two", "two.b.txt", true, errors.New("scan refused"))
	if group := partly.conflicts.groups[0]; partly.err == nil || group.Current == nil || len(group.Copies) != 1 || group.Copies[0].Path != "two.a.txt" {
		t.Errorf("after a restore without a scan: err %v, %+v", partly.err, group)
	}
	if len(two.Copies) != 2 || start.conflicts.groups[1].Current != nil {
		t.Error("the restore changed the list of an older model")
	}
}

func TestRReadsTheConflictsAgain(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.activeTab, m.conflicts.loaded = conflictsTab, true
	m.conflicts.groups = []conflictdomain.Group{{ID: "gone", FolderName: "docs", Path: "gone.txt"}}
	m, command := m.updateKey(keyPress('r'))
	if !strings.Contains(screen(m), "Loading conflict index") {
		t.Fatalf("nothing is read:\n%s", screen(m))
	}
	if m = sendAll(m, command()); !strings.Contains(screen(m), "No sync conflicts found") {
		t.Errorf("still shows what is gone:\n%s", screen(m))
	}
}

// twoVersions is a conflict on this disk, chosen in the list.
func twoVersions(t *testing.T, current, copied string) Model {
	t.Helper()
	root, copyName := t.TempDir(), "notes.sync-conflict-20261220-181502-BBBBBBB.txt"
	for name, content := range map[string]string{"notes.txt": current, copyName: copied} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := conflictModel(conflictdomain.Group{ID: "notes", FolderID: "docs", FolderName: "docs", Root: root, Path: "notes.txt",
		Current: &conflictdomain.File{Path: "notes.txt", Name: "notes.txt", Bytes: 9, Available: true, Modified: time.Now(), By: "AAAAAAA"},
		Copies:  []conflictdomain.File{{Path: copyName, Name: copyName, Bytes: 8, Available: true, Modified: time.Now(), By: "BBBBBBB"}},
	})
	m.link, m.updatedAt, m.conflicts.loaded = linkOnline, time.Now(), true
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "docs", Path: root}}
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "AAAAAAA-X", Name: "laptop"}, {DeviceID: "BBBBBBB-X", Name: "desktop"}}
	m.width, m.height = 120, 30
	return m
}

func TestConflictDetailsShowAndChooseVersions(t *testing.T) {
	t.Parallel()
	m := twoVersions(t, "one\n", "two\n")
	shown := screen(m)
	for _, want := range []string{"[Details]", "Changed on two devices", "by laptop", "by desktop", "Compare", "Open containing folder"} {
		if strings.Contains(shown, want) != (want != "[Details]") {
			t.Errorf("%q in\n%s", want, shown)
		}
	}
	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	var kinds []actionKind
	for range 5 {
		kinds = append(kinds, m.detailActions()[m.detailSection].kind)
		m = sendAll(m, keyPress('j'))
	}
	if want := []actionKind{actionOpenConflictFile, actionOpenConflictFile, actionCompareConflict, actionOpenConflictFolder, actionOpenConflictFile}; !slices.Equal(kinds, want) {
		t.Errorf("down goes through %v, want %v", kinds, want)
	}
	if m = sendAll(m, keyPress('h')); m.region != focusMaster || m.activeTab != conflictsTab {
		t.Errorf("h: region %d, tab %d", m.region, m.activeTab)
	}
	// What one clicks on is what gets chosen.
	for y, line := range strings.Split(screen(m), "\n") {
		if strings.Contains(line, "Compare") {
			clicked := sendAll(m, tea.MouseClickMsg{X: 60, Y: y, Button: tea.MouseLeft})
			if clicked.compare() == nil {
				t.Errorf("a click on Compare opened %T", clicked.task)
			}
		}
	}
	m.width = 80
	assertFrameGeometry(t, m.View().Content, 80, 30)

	other := m.conflicts.groups[0]
	other.ID, other.Path = "todo", "todo.txt"
	m.width, m.conflicts.groups = 120, append(m.conflicts.groups, other)
	for y, line := range strings.Split(screen(m), "\n") {
		if strings.Contains(line, "todo.txt") {
			if m = sendAll(m, tea.MouseClickMsg{X: 5, Y: y, Button: tea.MouseLeft}); m.conflicts.selected != "todo" {
				t.Errorf("a click on todo.txt chose %s", m.conflicts.selected)
			}
			return
		}
	}
	t.Error("todo.txt is not in the list")
}

func TestCompareShowsBothVersions(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("same\n", 100)
	for name, test := range map[string]struct {
		current, copied string
		want, never     []string
	}{
		"text":      {long + "mine\n\ttab\n", long + "theirs\n\ttab\nmore\n", []string{"101 mine", "| ", "101 theirs", "> ", "more", "2 changes"}, []string{"  1 same"}},
		"equal":     {"a\n", "a\n", []string{"Both have the same content."}, nil},
		"endings":   {"a\r\n", "a\n", []string{"No line differs", "end differently"}, nil},
		"binary":    {"a\x00", "b", []string{"These are not text files.", "Open both"}, nil},
		"too large": {strings.Repeat("x", compareLimit+1), "b", []string{"are not compared here"}, nil},
		"controls":  {"a\x1b[31mred\n", "b\n", []string{"a [31mred"}, nil},
	} {
		m := twoVersions(t, test.current, test.copied)
		group := m.conflicts.groups[0]
		rows, note, err := compareTexts(group.Root, "", group.Path, group.Copies[0].Path)
		if err != nil {
			t.Fatal(name, err)
		}
		m, _ = m.openCompare(group.Copies[0].Path)
		m, _ = m.updateCompare(compareMsg{m.generation, m.compare().requestID, rows, note, nil})
		for _, width := range []int{60, 80, 121} {
			for _, m.height = range []int{16, 30} {
				m.width, m.screen.current = width, false
				assertFrameGeometry(t, m.View().Content, width, m.height)
			}
		}
		shown := screen(m)
		if name == "text" {
			if first := sendAll(m, keyPress('g')); first.compare().top != 0 || sendAll(first, keyPress('n')).compare().top == 0 {
				t.Error("n does not go to the change")
			}
			for _, back := range []rune{'N', 'p'} {
				m.height = 12 + minimumHeight
				first, second := sendAll(m, keyPress('g'), keyPress('n')), sendAll(m, keyPress('G'), keyPress(back))
				if first.compare().top != second.compare().top {
					t.Errorf("%c goes to line %d, n to %d", back, second.compare().top, first.compare().top)
				}
			}
		}
		for _, want := range test.want {
			if !strings.Contains(shown, want) {
				t.Errorf("%s: no %q in\n%s", name, want, shown)
			}
		}
		if m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEscape}); m.task != nil || m.activeTab != conflictsTab {
			t.Errorf("%s: esc leaves %T", name, m.task)
		}
	}
}
