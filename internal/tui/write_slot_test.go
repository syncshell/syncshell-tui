// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// slotModel is online with one folder and a pending "Restart needed" notice.
func slotModel() Model {
	m := New(context.Background(), &fakeClient{}, Options{})
	m.loading = false
	m.link = linkOnline
	m.updatedAt = time.Now()
	m.width, m.height = 120, 36
	m.snapshot.System.MyID = "LOCAL"
	m.snapshot.System.StartTime = time.Now().Add(-time.Hour).Round(time.Second)
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "docs"}}
	m.folderID = "docs"
	m.snapshot.RestartRequired = true
	return m
}

func sendAll(m Model, messages ...tea.Msg) Model {
	for _, message := range messages {
		next, _ := m.Update(message)
		m = next.(Model)
	}
	return m
}

// restartFromNotice opens the "Restart needed" notice, picks Restart and
// presses y.
func restartFromNotice(t *testing.T, m Model) Model {
	t.Helper()
	m.activeTab = notificationsTab
	m.noticeID = "restart"
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m = sendAll(m, enter)
	if m.menu() == nil {
		t.Fatalf("notice menu did not open: task %#v", m.task)
	}
	m = sendAll(m, enter)
	if m.confirm() == nil {
		t.Fatalf("restart confirm did not open: task %#v", m.task)
	}
	return sendAll(m, keyPress('y'))
}

// O1: a second restart while the first is awaited left a busy confirm that
// no result could close.
func TestSecondRestartIsRefusedWhileTheFirstIsAwaited(t *testing.T) {
	t.Parallel()
	m := restartFromNotice(t, slotModel())
	m = sendAll(m, operationMsg{generation: m.generation, name: "confirm restart",
		success: "restart requested", kind: actionRestart})
	if m.restart == nil {
		t.Fatal("the first restart is not awaited")
	}
	m = restartFromNotice(t, m)
	if m.confirm() != nil {
		t.Fatalf("a second restart confirm stays open: %#v", m.confirm())
	}
	m.restart.deadline = time.Now().Add(-time.Second)
	m.expireRestart()
	if m.task != nil || m.operation != "" {
		t.Fatalf("after the wait ran out: task %T, operation %q", m.task, m.operation)
	}
}

// savingEditorModel has an editor with unsaved changes whose save is running.
func savingEditorModel(discardAsked bool) Model {
	m := New(context.Background(), &fakeClient{}, Options{})
	m.task = &editorState{saving: true, discardConfirm: discardAsked, form: &formState{
		baseline: map[string]any{"edited": true},
		initial:  json.RawMessage(`{"edited":false}`),
	}}
	return m
}

// T1: ctrl+c and y during a save cancelled it halfway; one change landed and
// the user was told nothing.
func TestDiscardIsRefusedWhileTheSaveRuns(t *testing.T) {
	t.Parallel()
	for _, key := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		m, command := savingEditorModel(false).updateKey(key)
		if command != nil || m.editor() == nil || m.editor().discardConfirm {
			t.Fatalf("%s during a save: command %v, editor %#v", key, command, m.editor())
		}
		if m.feedback != savingFeedback {
			t.Fatalf("%s during a save was refused without a word: %q", key, m.feedback.text)
		}
	}
}

// O5: a save that ends the connection dropped a running pause's result, and
// its spinner, now also the write slot, stayed for good.
func TestConnectionSaveFreesTheSlotOfAWriteItOrphans(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	oldGeneration := m.generation
	m.task = &editorState{requestID: 1, saving: true}
	m = sendAll(m, editorSavedMsg{generation: m.generation, requestID: 1, reconnect: true})
	m = sendAll(m, operationMsg{generation: oldGeneration, name: pausing, success: "Folder paused"})
	if m.operation != "" {
		t.Fatalf("spinner %q stays with no write running", m.operation)
	}
}

// O4: a pause result closed a restart confirm the user had not answered.
func TestUnrelatedResultKeepsAnOpenConfirm(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	m.activeTab = notificationsTab
	m.noticeID = "restart"
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m = sendAll(m, enter, enter)
	if m.confirm() == nil || m.confirm().busy {
		t.Fatalf("restart confirm not open: %#v", m.task)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: pausing, success: "Folder paused"})
	if m.confirm() == nil {
		t.Fatal("the pause result closed the unanswered restart confirm")
	}
}

// The confirm's own result still closes it.
func TestConfirmClosesOnItsOwnResult(t *testing.T) {
	t.Parallel()
	m := restartFromNotice(t, slotModel())
	if m.confirm() == nil || !m.confirm().busy {
		t.Fatalf("restart confirm is not working: %#v", m.task)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: m.operation, success: "restart requested", kind: actionRestart})
	if m.confirm() != nil {
		t.Fatal("the restart result left its confirm open")
	}
}

// A restore answers wherever the user is by then: its failure was lost after a
// change of tabs and later reported as "Conflict copy restored".
func TestConflictRestoreReportsItsOwnResult(t *testing.T) {
	t.Parallel()
	group := conflictdomain.Group{ID: "docs/a", FolderID: "docs", Path: "a.txt",
		Copies: []conflictdomain.File{{Path: "a.copy.txt", Available: true}}}
	other := conflictdomain.Group{ID: "other/b", FolderID: "other", Path: "b.txt"}
	start := slotModel()
	start.activeTab, start.host.Restore = conflictsTab, true
	start.setConflicts(conflictdomain.Result{Groups: []conflictdomain.Group{group, other}})
	start, command := start.restoreConflictAction(group.ID, "a.copy.txt")
	if command == nil || start.operation == "" {
		t.Fatal("the restore does not hold the write slot")
	}
	if second, again := start.restoreConflictAction(group.ID, "a.copy.txt"); again != nil || !strings.Contains(second.feedback.text, "still running") {
		t.Fatal("a second restore started beside the first")
	}
	left, _ := start.selectTab(overviewTab)

	failed := sendAll(left, conflictRestoredMsg{generation: left.generation, err: errors.New("folder path changed")})
	if failed.err == nil || failed.operation != "" {
		t.Fatalf("the failure was lost: err %v, operation %q", failed.err, failed.operation)
	}
	failed = sendAll(failed, conflictsMsg{generation: failed.generation, requestID: failed.conflicts.requestID})
	if strings.Contains(failed.feedback.text, "restored") {
		t.Fatalf("a failed restore is reported as %q", failed.feedback.text)
	}

	done := sendAll(left, conflictRestoredMsg{generation: left.generation, result: conflictdomain.Result{Groups: []conflictdomain.Group{other}}})
	if done.feedback.text != "Conflict copy restored" || len(done.conflicts.groups) != 1 || done.operation != "" {
		t.Fatalf("after the restore: %q, %d conflicts, operation %q", done.feedback.text, len(done.conflicts.groups), done.operation)
	}
}

// C5: a failed change's error was wiped by the next background refresh,
// which now comes within seconds of any event.
func TestChangeErrorSurvivesARefreshUntilTheNextKey(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	m = sendAll(m, operationMsg{generation: m.generation, name: m.operation,
		err: errors.New("folder pause refused")})
	m, _ = m.startHydration()
	m = sendAll(m, hydrationMsg{generation: m.generation, id: m.hydrationID, snapshot: m.snapshot})
	if m.err == nil || !strings.Contains(m.footerView(120), "refused") {
		t.Fatalf("the error is gone after a refresh: err %v", m.err)
	}
	m = sendAll(m, keyPress('j'))
	if m.err != nil {
		t.Fatal("the error stays after the user moved on")
	}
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

// A-04: behind "Terminal too small" keys still paused and moved folders.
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

// B-21: the notifications tab offered "[/] filter", which does not exist there.
func TestNotificationsOfferNoFilter(t *testing.T) {
	t.Parallel()
	m := slotModel()
	for tab, want := range map[int]bool{notificationsTab: false, conflictsTab: true, overviewTab: true} {
		m.activeTab = tab
		if got := strings.Contains(m.footerView(120), "filter"); got != want {
			t.Errorf("tab %d: filter offered %v, want %v", tab, got, want)
		}
	}
}

// B-05: "Discard unsaved changes?" showed the form's keys, which do nothing there.
func TestDiscardQuestionShowsItsOwnKeys(t *testing.T) {
	t.Parallel()
	m := savingEditorModel(true)
	m.editor().saving = false
	footer := m.footerView(120)
	if !strings.Contains(footer, "discard") || !strings.Contains(footer, "keep editing") ||
		strings.Contains(footer, "ctrl-s") || strings.Contains(footer, "tabs") {
		t.Fatalf("footer during the discard question: %q", footer)
	}
}

// A-09, B-07: a filter that matched nothing said "No configured folders".
func TestFilterWithoutMatchSaysSo(t *testing.T) {
	t.Parallel()
	m := slotModel()
	if got := m.emptyListText("folders"); got != "No configured folders" {
		t.Errorf("without a filter: %q", got)
	}
	m.overviewFilter.SetValue("zzz")
	for _, noun := range []string{"folders", "devices"} {
		if got := m.emptyListText(noun); got != "No "+noun+" match the filter" {
			t.Errorf("with a filter: %q", got)
		}
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "No folders match the filter") {
		t.Errorf("screen:\n%s", view)
	}
}

// A-06: s on a paused folder did nothing and did not say why.
func TestScanOfAPausedFolderSaysWhy(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Folders[0].Paused = true
	m = sendAll(m, keyPress('s'))
	if m.operation != "" || !strings.Contains(m.feedback.text, "is paused") {
		t.Fatalf("operation %q, feedback %q", m.operation, m.feedback.text)
	}
}

// B-11: "Edit folder sharing: ..." opened the folder form on "General".
func TestEditFolderSharingOpensTheSharingTab(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{
		resource: json.RawMessage(`{"id":"docs","label":"docs","path":"/data/docs","devices":[]}`),
	}, Options{})
	m.loading = false
	m, command := m.dispatchAction(actionEntry{kind: actionEditFolderSharing, target: "docs"})
	m, _ = m.updateEditorLoaded(command().(editorLoadedMsg))
	form := m.editor().form
	if form == nil {
		t.Fatalf("no form: %v", m.editor().err)
	}
	if name := form.tabs[form.tab].name; name != "Sharing" {
		t.Fatalf("opened on tab %q", name)
	}
}

// B-16, A-30: a folder offer named a known device by a piece of its ID.
func TestFolderOfferNamesTheKnownDevice(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "PEERLAPTOPID", Name: "peer-laptop"}}
	m.snapshot.PendingFolders = map[string]syncthing.PendingFolder{
		"incoming": {OfferedBy: map[string]syncthing.FolderOffer{
			"PEERLAPTOPID": {Label: "Incoming Docs"}, "UNKNOWNDEVICE": {Label: "Incoming Docs"}}}}
	var details []string
	for _, item := range m.notices() {
		if item.folderID == "incoming" {
			details = append(details, item.detail)
		}
	}
	if len(details) != 2 || !strings.HasPrefix(details[0], "peer-laptop offers") ||
		!strings.HasPrefix(details[1], shortID("UNKNOWNDEVICE")+" offers") {
		t.Fatalf("offer details %q", details)
	}
}

// A-27 and T11 (from the GUI): when the peer paused a shared folder, the
// device stayed "Syncing 91%" for ever.
func TestFolderPausedOnThePeerDoesNotKeepItSyncing(t *testing.T) {
	t.Parallel()
	completion, _, _ := deviceCompletion(map[string]syncthing.Completion{
		"docs":   {GlobalBytes: 100, NeedBytes: 9, NeedItems: 1, RemoteState: "paused"},
		"photos": {GlobalBytes: 100, RemoteState: "valid"},
	})
	if completion != 100 {
		t.Fatalf("completion %.0f with only a folder paused on the peer behind", completion)
	}
}

// goneVersionClient has no version of report.txt any more; a restore would
// delete the current file on every device.
type goneVersionClient struct {
	*fakeClient
	restored bool
}

func (c *goneVersionClient) Versions(context.Context, string) (syncthing.Versions, error) {
	return syncthing.Versions{"other.txt": {{VersionTime: time.Unix(30, 0)}}}, nil
}

func (c *goneVersionClient) RestoreVersions(context.Context, string, syncthing.RestoreSelection) (syncthing.RestoreFailures, error) {
	c.restored = true
	return nil, nil
}

// C-10: a pick from a stale list was sent, and Syncthing deleted the file.
func TestRestoreOfAGoneVersionSendsNothing(t *testing.T) {
	t.Parallel()
	client := &goneVersionClient{fakeClient: &fakeClient{}}
	m := New(context.Background(), client, Options{})
	m.task = &versionsState{folderID: "docs", requestID: 1,
		files:     []versionFile{{path: "report.txt", versions: []syncthing.FileVersion{{VersionTime: time.Unix(10, 0)}}}},
		selection: syncthing.RestoreSelection{"report.txt": time.Unix(10, 0)}}
	m.beginViewContext()
	m, command := m.restoreSelectedVersions()
	m, _ = m.updateVersionsRestored(command().(versionsRestoredMsg))
	if client.restored {
		t.Fatal("a version that is gone was sent for restore")
	}
	if m.versions().err == nil || len(m.versions().selection) != 0 || m.versions().files[0].path != "other.txt" {
		t.Fatalf("after the check: err %v, picks %v, files %v", m.versions().err, m.versions().selection, m.versions().files)
	}
}

// C-08: a reload that shortened the list left the cursor behind its end, and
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

// C-07: a pick hidden by the filter was restored, while the question said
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

// B-14: a device added elsewhere while the add form was open was replaced
// by the form's defaults; Syncthing's add overwrites one of the same ID.
func TestAddDoesNotReplaceOneAddedMeanwhile(t *testing.T) {
	t.Parallel()
	client := &countingAddClient{fakeClient: &fakeClient{
		resource: json.RawMessage(`{"deviceID":"NEW-DESKTOP","name":"added-outside","maxSendKbps":5}`)}}
	m := New(context.Background(), client, Options{})
	save := editorSave{identity: "NEW-DESKTOP", document: json.RawMessage(`{"deviceID":"NEW-DESKTOP","name":"new-desktop"}`),
		editor: editorState{add: true, resourceKind: syncthing.ResourceDevice}}
	if err := m.writeEditorDocument(context.Background(), save); err == nil || client.added > 0 {
		t.Fatalf("err %v, adds %d", err, client.added)
	}
}

type countingAddClient struct {
	*fakeClient
	added int
}

func (c *countingAddClient) AddResource(context.Context, syncthing.ResourceKind, json.RawMessage) error {
	c.added++
	return nil
}

// A-22: a deleted file was listed as "0 B", like an empty one, right before
// "Revert local changes" or "Override remote changes".
func TestDeletedItemsSayDeleted(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &itemsState{kind: syncthing.ItemsLocalChanges, folderIDs: []string{"docs"}, page: 1, perPage: 5}
	var page syncthing.ItemPage
	if err := json.Unmarshal([]byte(`{"files":[{"name":"report-2.txt","size":0,"deleted":true}]}`), &page); err != nil {
		t.Fatal(err)
	}
	m.items().items = page.Items(syncthing.ItemsLocalChanges)
	if view := m.itemsView(); !strings.Contains(view, "deleted") {
		t.Fatalf("view:\n%s", view)
	}
}

// B-25: at 80x24 Enter on a notice opened its menu, and no screen named the
// device or folder that Ignore or Dismiss would act on.
func TestNarrowNoticeEnterShowsDetails(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.width, m.height = 80, 24
	m.activeTab, m.region = notificationsTab, focusMaster
	m.snapshot.PendingDevices = map[string]syncthing.PendingDevice{"NEW-DESKTOP": {Name: "new-desktop"}}
	m.keepNoticeSelection()
	m, _, _ = m.updateNoticeKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.region != focusDetail || m.task != nil {
		t.Fatalf("region %v, task %T", m.region, m.task)
	}
	m, _, _ = m.updateNoticeKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := m.task.(*actionMenu); !ok {
		t.Fatalf("Enter in the details opened %T", m.task)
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

// One write at a time: while a pause runs, p, s, a bulk pause and a restart
// from a notice wait and say why, and the pause's own result still shows.
func TestSecondWriteWaitsForTheFirst(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	if pausing == "" {
		t.Fatal("p did not start a pause")
	}
	for _, key := range []rune{'p', 's'} {
		m.feedback = footerNote{}
		if next, command := m.updateKey(keyPress(key)); command != nil || next.operation != pausing ||
			!strings.Contains(next.feedback.text, "still running") {
			t.Errorf("%c while %q runs: operation %q, feedback %q", key, pausing, next.operation, next.feedback.text)
		}
	}
	if next, command := m.pauseAllFolders(true); command != nil || next.operation != pausing {
		t.Fatalf("bulk write started beside %q", pausing)
	}
	if m = restartFromNotice(t, m); m.operation != pausing || m.task != nil {
		t.Fatalf("restart took the slot: operation %q, task %T", m.operation, m.task)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: pausing, err: errors.New("folder pause refused")})
	if m.err == nil || !strings.Contains(m.err.Error(), "refused") {
		t.Fatalf("pause failure was not shown: err %v", m.err)
	}
}

// Syncthing gives the Unix epoch for a device it never met.
func TestNeverSeenDeviceSaysNever(t *testing.T) {
	t.Parallel()
	m := slotModel()
	device := syncthing.Device{DeviceID: "NEW"}
	m.snapshot.DeviceStats = map[string]syncthing.DeviceStats{"NEW": {LastSeen: time.Unix(0, 0)}}
	m.snapshot.Connections.Connections = map[string]syncthing.Connection{}
	if rows := ansi.Strip(strings.Join(m.remoteConnectivityRows(device, 60), "\n")); !strings.Contains(rows, "never") {
		t.Errorf("rows:\n%s", rows)
	}
	if got := m.deviceStatus(device).label; got != "Disconnected" {
		t.Errorf("status %q", got)
	}
}

// Before the first load no folders are known; the conflicts tab opened then
// said "No sync conflicts found" for good.
func TestConflictsTabWaitsForTheFirstLoad(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{}, Options{})
	if m, _ = m.updateKey(keyPress('2')); m.activeTab != overviewTab || m.conflicts.loading {
		t.Fatalf("tab %d, conflicts loading %v", m.activeTab, m.conflicts.loading)
	}
	m.updatedAt = time.Now()
	if m, _ = m.updateKey(keyPress('2')); m.activeTab != conflictsTab || !m.conflicts.loading {
		t.Fatalf("after the first load: tab %d, conflicts loading %v", m.activeTab, m.conflicts.loading)
	}
}

// The list kept its total from when it was opened, and paging stopped there:
// nine items showed as "1 total" with four of them out of reach.
func TestItemsTotalAndPagingFollowTheFolder(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &itemsState{kind: syncthing.ItemsNeeded, folderIDs: []string{"docs"}, page: 1, perPage: 5, requestID: 1}
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {NeedTotalItems: 9}}
	m, _ = m.updateItems(itemsMsg{generation: m.generation, requestID: 1,
		page: syncthing.ItemPage{Rest: make([]syncthing.FileItem, 5)}})
	if view := ansi.Strip(m.itemsView()); !strings.Contains(view, "Page 1 | 9 total") {
		t.Errorf("view:\n%s", view)
	}
	if m, _ = m.updateItemsKey(keyPress('l')); m.items().page != 2 {
		t.Error("a full page offered no next one")
	}
	m.items().loading, m.items().items = false, m.items().items[:4]
	if m, _ = m.updateItemsKey(keyPress('l')); m.items().page != 2 {
		t.Error("paging went past the last page")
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
