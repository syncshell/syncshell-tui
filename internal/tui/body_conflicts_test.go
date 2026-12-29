// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"fmt"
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
			result: conflictdomain.List(context.Background(), &fakeClient{}, folders, nil)})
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
	if !strings.Contains(screen(m), ansi.Strip(m.loadingSpinner.View())+"1 conflict") {
		t.Fatalf("nothing is read:\n%s", screen(m))
	}
	m, rest := m.updateConflicts(command().(conflictsMsg))
	if m = sendAll(m, rest()); !strings.Contains(screen(m), "No sync conflicts found") {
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
	for _, want := range []string{"[Details]", "Changed on two devices", "by laptop", "by desktop", "Open the current file", "Open the copy", "Open containing folder"} {
		if strings.Contains(shown, want) != (want != "[Details]") {
			t.Errorf("%q in\n%s", want, shown)
		}
	}
	m = sendAll(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	var kinds []actionKind
	for range 6 {
		kinds = append(kinds, m.detailActions()[m.detailSection].kind)
		m = sendAll(m, keyPress('j'))
	}
	if want := []actionKind{actionOpenConflictFile, actionOpenConflictFile,
		actionKeepVersion, actionKeepVersion, actionOpenConflictFolder, actionOpenConflictFile}; !slices.Equal(kinds, want) {
		t.Errorf("down goes through %v, want %v", kinds, want)
	}
	if m = sendAll(m, keyPress('h')); m.region != focusMaster || m.activeTab != conflictsTab {
		t.Errorf("h: region %d, tab %d", m.region, m.activeTab)
	}
	// What one clicks on is what gets chosen.
	for y, line := range strings.Split(screen(m), "\n") {
		if strings.Contains(line, "Keep the copy") {
			if clicked := sendAll(m, tea.MouseClickMsg{X: 90, Y: y, Button: tea.MouseLeft}); clicked.confirm() == nil {
				t.Errorf("a click on Keep the copy opened %T", clicked.task)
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

// A picture and a text look the same, and a long path is never cut off.
func TestConflictShowsThePathsOfEveryKindOfFile(t *testing.T) {
	t.Parallel()
	var labels [][]string
	for _, content := range []string{"one\n", "\x89PNG\x00\x01"} {
		m := twoVersions(t, content, content+"more")
		group := m.conflicts.groups[0]
		for _, width := range []int{29, 40, 80} {
			view := strings.Join(strings.Fields(ansi.Strip(m.conflictDetailView(width))), "")
			for _, path := range []string{group.Path, group.Copies[0].Path} {
				if !strings.Contains(view, path) {
					t.Errorf("%d columns: no %s in\n%s", width, path, m.conflictDetailView(width))
				}
			}
		}
		var found []string
		for _, action := range m.conflictActions() {
			found = append(found, action.label)
		}
		labels = append(labels, found)
	}
	if !slices.Equal(labels[0], labels[1]) {
		t.Errorf("a text offers %q, a picture %q", labels[0], labels[1])
	}
}

// browsingClient counts who asks for the list of all files.
type browsingClient struct {
	*fakeClient
	browsed []string
}

func (b *browsingClient) Browse(_ context.Context, folder, _ string) ([]syncthing.BrowseEntry, error) {
	b.browsed = append(b.browsed, folder)
	return []syncthing.BrowseEntry{{Name: "far.sync-conflict-20261220-181502-BBBBBBB.txt", Type: "FILE_INFO_TYPE_FILE"}}, nil
}

// Syncthing had to list all files of all folders for this tab. With a million
// files that ended after two minutes without a result.
func TestConflictsAreFoundByTheNamesOnTheDisk(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	const near, deep, coming = "a.sync-conflict-20261220-181502-BBBBBBB.txt", "sub/deep/b.sync-conflict-20261220-181502-BBBBBBB.txt", "c.sync-conflict-20261220-181502-BBBBBBB.txt"
	write := func(name string) {
		t.Helper()
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{near, deep, "a.txt", ".stversions/" + near, "ignored/" + near, "no.sync-conflict-here.txt"} {
		write(name)
	}
	if err := os.WriteFile(filepath.Join(root, ".stignore"), []byte("ignored\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	there := &syncthing.IndexFile{Name: "x", Type: "FILE_INFO_TYPE_FILE"}
	known := syncthing.FileInfo{Local: there, Global: there}
	client := &browsingClient{fakeClient: &fakeClient{config: "/config.xml", needed: []syncthing.FileItem{{Name: coming}, {Name: "plain.txt"}},
		files: map[string]syncthing.FileInfo{near: known, deep: known, "a.txt": known, coming: {Global: there}, "far.sync-conflict-20261220-181502-BBBBBBB.txt": known}}}
	m := New(context.Background(), client, Options{})
	m.link, m.updatedAt = linkOnline, time.Now()
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Path: root}, {ID: "gone", Path: "/not/mounted/here"}, {ID: "paused", Path: root, Paused: true}}
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle", NeedTotalItems: 1}}
	load := func() []string {
		t.Helper()
		updated, command := m.loadConflicts("")
		var rest tea.Cmd
		m, rest = updated.updateConflicts(command().(conflictsMsg))
		if len(m.conflicts.groups) < 3 || !m.conflicts.loading {
			t.Errorf("what is on the disk has to wait: %d groups", len(m.conflicts.groups))
		}
		m, _ = m.updateConflicts(rest().(conflictsMsg))
		if m.conflicts.loading {
			t.Error("the search does not end")
		}
		var paths []string
		for _, group := range m.conflicts.groups {
			for _, file := range group.Copies {
				paths = append(paths, group.FolderID+" "+file.Path)
			}
		}
		slices.Sort(paths)
		return paths
	}
	want := []string{"docs " + near, "docs " + coming, "docs " + deep, "gone far.sync-conflict-20261220-181502-BBBBBBB.txt"}
	if got := load(); !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	if !slices.Equal(client.browsed, []string{"gone"}) {
		t.Errorf("Syncthing had to list all files of %q", client.browsed)
	}
	if !slices.Equal(m.conflicts.errors, []string{"paused: paused"}) {
		t.Errorf("not checked: %q", m.conflicts.errors)
	}
	// Another look sees what has come since, although no total has changed.
	write("new.sync-conflict-20261221-181502-BBBBBBB.txt")
	client.files["new.sync-conflict-20261221-181502-BBBBBBB.txt"] = known
	if got := load(); len(got) != len(want)+1 {
		t.Errorf("after r: %q", got)
	}
}

func TestAnAbortedReadOfNamesLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "plan.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	source, client := newFilesState().source, &fakeClient{config: "/config.xml"}
	folders, totals := []syncthing.Folder{{ID: "docs", Path: root}}, map[string]string{"docs": "1"}
	aborted, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := source.find(aborted, client, folders, "", totals, "plan"); err == nil {
		t.Error("an aborted read has a result")
	}
	if hits, err := source.find(context.Background(), client, folders, "", totals, "plan"); err != nil || len(hits) != 1 {
		t.Errorf("the next search finds %v, %v", hits, err)
	}
}

// The list can be used while Syncthing is still asked for copies to come.
func TestALateAnswerDoesNotDisturbWhatWasOpened(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.activeTab = conflictsTab
	m, command := m.loadConflicts("")
	m, rest := m.updateConflicts(command().(conflictsMsg))
	late := rest().(conflictsMsg)
	late.result.Groups = []conflictdomain.Group{{ID: "old"}}

	opened := m
	opened.beginViewContext()
	reading := opened.viewCtx
	opened, _ = opened.updateConflicts(late)
	if reading.Err() != nil || len(opened.conflicts.groups) != 0 {
		t.Errorf("the late answer ends what is read (%v) or changes the list: %v", reading.Err(), opened.conflicts.groups)
	}

	m, _ = m.selectTab(overviewTab)
	if m, command = m.selectTab(conflictsTab); command == nil || !m.conflicts.loading {
		t.Error("copies to come are not looked for after a return to the tab")
	}
}

func keepModel() Model {
	current := conflictCopy("notes.txt")
	notes := conflictdomain.Group{ID: "notes", FolderID: "docs", Root: "/data", Path: "notes.txt", Current: &current,
		Copies: []conflictdomain.File{conflictCopy("notes.one.txt"), conflictCopy("notes.two.txt")}}
	other := conflictdomain.Group{ID: "todo", FolderID: "docs", Root: "/data", Path: "todo.txt", Current: &current,
		Copies: []conflictdomain.File{conflictCopy("todo.one.txt")}}
	m := conflictModel(notes, other)
	m.host.Restore = true
	return m
}

func TestKeepingAVersionNamesWhatGoes(t *testing.T) {
	t.Parallel()
	m := keepModel()
	view := ansi.Strip(m.conflictDetailView(80))
	for _, want := range []string{"Keep the current file", "Keep a copy …"} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is missing in\n%s", want, view)
		}
	}
	asked, command := m.confirmKeepVersion("notes.two.txt")
	if command != nil || asked.operation != "" {
		t.Fatal("something is changed before the answer")
	}
	for _, want := range []string{"notes.two.txt becomes notes.txt.", "  the current notes.txt", "  notes.one.txt", "Your other devices follow."} {
		if !strings.Contains(asked.confirm().detail, want) {
			t.Errorf("%q is missing in\n%s", want, asked.confirm().detail)
		}
	}
	if refused, _ := asked.updateConfirm(keyPress('n')); refused.operation != "" || refused.task != nil {
		t.Error("n does not end the question")
	}
	started, command := asked.updateConfirm(keyPress('y'))
	if command == nil || started.operation != conflictRestore {
		t.Error("y does not start the change")
	}

	m.conflicts.groups[0].Copies[1].Available = false
	if view := ansi.Strip(m.conflictDetailView(80)); strings.Contains(view, "Keep") {
		t.Errorf("a version can be kept before all are here:\n%s", view)
	}
	m = keepModel()
	m.host.Restore = false
	if view := ansi.Strip(m.conflictDetailView(80)); strings.Contains(view, "Keep") {
		t.Errorf("files of another computer can be changed:\n%s", view)
	}
}

func TestAKeptVersionEndsItsConflict(t *testing.T) {
	t.Parallel()
	m := keepModel()
	m.activeTab, m.region, m.detailSection = conflictsTab, focusDetail, 5
	m.operation = conflictRestore
	answer := conflictRestoredMsg{generation: m.generation, groupID: "notes", path: "notes.txt", restored: true, kept: true}
	done := sendAll(m, answer)
	if len(done.conflicts.groups) != 1 || done.conflicts.selected != "todo" || done.operation != "" ||
		!strings.Contains(done.feedback.text, "resolved") {
		t.Errorf("%d conflicts, selected %q, note %q", len(done.conflicts.groups), done.conflicts.selected, done.feedback.text)
	}
	if done.region != focusMaster || done.detailSection != 0 {
		t.Error("the keys act on the next conflict")
	}
	answer.restored, answer.err = false, errors.New("it changed")
	failed := sendAll(m, answer)
	if failed.err == nil || len(failed.conflicts.groups) != 2 || !failed.conflicts.loading {
		t.Errorf("after a failure: %v, %d conflicts, reads again %t", failed.err, len(failed.conflicts.groups), failed.conflicts.loading)
	}
}

// Every copy used to bring its own lines, which made a long list of actions.
func TestActionsStayFewWithManyCopies(t *testing.T) {
	t.Parallel()
	current := conflictCopy("notes.txt")
	many := conflictdomain.Group{ID: "notes", FolderID: "docs", Root: "/data", Path: "notes.txt", Current: &current}
	for number := range 8 {
		many.Copies = append(many.Copies, conflictCopy(fmt.Sprintf("notes.%d.txt", number+1)))
	}
	labels := func(m Model) (found []string) {
		for _, action := range m.conflictActions() {
			found = append(found, action.label)
		}
		return found
	}
	m := conflictModel(many)
	m.host.Restore = true
	if got := labels(m); !slices.Equal(got, []string{"Open the current file", "Open a copy …", "Keep the current file", "Keep a copy …", "Open containing folder"}) {
		t.Errorf("actions: %q", got)
	}
	if asked, _ := chooseEntry(t, m.openConflictMenu(), "Open a copy …"); asked.menu() == nil || len(asked.menu().entries) != 8 {
		t.Errorf("no question which copy to open: %+v", asked.menu())
	}
	asked, _ := chooseEntry(t, m.openConflictMenu(), "Keep a copy …")
	if asked.operation != "" || asked.menu() == nil || len(asked.menu().entries) != 8 {
		t.Fatalf("no question which of 8: %+v", asked.menu())
	}
	asked.menu().index = 6
	asked, command := asked.updateMenu(tea.KeyPressMsg{Code: tea.KeyEnter})
	if confirm := asked.confirm(); command != nil || confirm == nil || confirm.path != "notes.7.txt" || !strings.Contains(confirm.detail, "notes.7.txt becomes notes.txt.") {
		t.Errorf("the seventh copy: %+v", asked.confirm())
	}
	m.conflicts.groups[0].Current = nil
	if got := labels(m); !slices.Equal(got, []string{"Open a copy …", "Rename a copy to notes.txt …", "Open containing folder"}) {
		t.Errorf("without the file itself: %q", got)
	}
}

// One version with the time and one with only the day looked like a difference.
func TestVersionsAreShortenedAlike(t *testing.T) {
	t.Parallel()
	m := twoVersions(t, "one\n", "two\n")
	at := fileTime(m.conflicts.groups[0].Copies[0].Modified)
	lengths := map[int]bool{}
	for width := 48; width <= 70; width++ {
		view, found := ansi.Strip(m.conflictDetailView(width)), 0
		for _, length := range []int{19, 16, 10} {
			if strings.Contains(view, at[:length]+" by laptop") && strings.Contains(view, at[:length]+" by desktop") {
				found, lengths[length] = length, true
			}
		}
		if found == 0 {
			t.Errorf("%d columns: cut off, or not alike:\n%s", width, view)
		}
	}
	if len(lengths) != 3 {
		t.Errorf("only the lengths %v were seen", lengths)
	}
}
