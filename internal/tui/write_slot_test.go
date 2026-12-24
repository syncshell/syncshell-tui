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

// O2: a write from a notice while a pause runs took the slot, and the pause's
// result was then dropped unseen.
func TestNoticeWriteIsRefusedWhilePauseRuns(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	if pausing == "" {
		t.Fatal("p did not start a pause")
	}
	m = restartFromNotice(t, m)
	if m.operation != pausing || m.task != nil {
		t.Fatalf("restart took the slot: operation %q, task %T", m.operation, m.task)
	}
	if !strings.Contains(m.feedback.text, "still running") {
		t.Fatalf("the refusal was not shown: %q", m.feedback.text)
	}
	m = sendAll(m, operationMsg{generation: m.generation, name: pausing,
		err: errors.New("folder pause refused")})
	if m.err == nil || !strings.Contains(m.err.Error(), "refused") {
		t.Fatalf("pause failure was not shown: err %v", m.err)
	}
}

// O2, bulk: "Pause all" started while a pause ran, two writes at once.
func TestBulkWriteIsRefusedWhilePauseRuns(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	m, command := m.pauseAllFolders(true)
	if command != nil || m.operation != pausing {
		t.Fatalf("bulk write started beside %q: operation %q", pausing, m.operation)
	}
}

// O1: a second restart while the first is awaited left a busy confirm that
// no result could close.
func TestSecondRestartIsRefusedWhileTheFirstIsAwaited(t *testing.T) {
	t.Parallel()
	m := restartFromNotice(t, slotModel())
	m = sendAll(m, operationMsg{generation: m.generation, name: "confirm restart",
		success: "restart requested", lifecycle: "restart"})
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
	m, _ := savingEditorModel(true).updateEditor(keyPress('y'))
	if m.editor() == nil || m.feedback != savingFeedback {
		t.Fatal("confirming the discard during a save closed the editor")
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
	if !strings.Contains(m.feedback.text, pausing+" is unknown") {
		t.Fatalf("the lost result was not mentioned: %q", m.feedback.text)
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
	m = sendAll(m, operationMsg{generation: m.generation, name: m.operation, success: "restart requested"})
	if m.confirm() != nil {
		t.Fatal("the restart result left its confirm open")
	}
}

// T4: a failed conflict restore was later reported as "Conflict copy restored".
func TestFailedConflictRestoreIsNotReportedAsDone(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.activeTab = conflictsTab
	m.conflicts.action = "Conflict copy restored"
	m.conflicts.requestID = 1
	m = sendAll(m, conflictsMsg{generation: m.generation, requestID: 1, err: errors.New("folder path changed")})
	m.conflicts.requestID = 2
	m = sendAll(m, conflictsMsg{generation: m.generation, requestID: 2})
	if strings.Contains(m.feedback.text, "restored") {
		t.Fatalf("failed restore reported as %q", m.feedback.text)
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

// T2: r during a restore dropped its result; "Restoring" never cleared.
func TestReloadIsRefusedWhileVersionsRestore(t *testing.T) {
	t.Parallel()
	m := restoringVersionsModel(t)
	restoreID := m.versions().requestID
	m = sendAll(m, keyPress('r'))
	if m.versions().requestID != restoreID || m.feedback.role != roleWarning {
		t.Fatalf("reload went ahead during the restore: request %d -> %d",
			restoreID, m.versions().requestID)
	}
	m = sendAll(m, versionsRestoredMsg{generation: m.generation, requestID: restoreID})
	if m.versions() != nil && m.versions().restoring {
		t.Fatal("the restore result did not end Restoring")
	}
}

// T7: a file selected during a restore was dropped as if restored.
func TestSelectionIsKeptOutOfARunningRestore(t *testing.T) {
	t.Parallel()
	m := sendAll(restoringVersionsModel(t), keyPress('j'), keyPress('l'))
	if _, selected := m.versions().selection["b.txt"]; selected {
		t.Fatal("b.txt was selected while the restore ran")
	}
	if m.versions().selected != 1 {
		t.Fatalf("moving is still allowed: cursor %d", m.versions().selected)
	}
}

// Closing the overlay would cancel the restore halfway.
func TestEscKeepsARunningRestoreOpen(t *testing.T) {
	t.Parallel()
	m := sendAll(restoringVersionsModel(t), tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.versions() == nil {
		t.Fatal("esc closed the overlay while the restore ran")
	}
}

// W2: after a save that landed only partly, the retry was refused as an
// external change although the landed part was the user's own.
func TestRetryAcceptsOnlyTheUsersOwnLandedChanges(t *testing.T) {
	t.Parallel()
	baseline := `{"devices":[{"deviceID":"LOCAL","name":"Old"}],"options":{"limit":1,"other":5}}`
	draft := `{"devices":[{"deviceID":"LOCAL","name":"Local"}],"options":{"limit":2,"other":5}}`
	tests := []struct {
		name    string
		current string
		want    bool
	}{
		{"nothing landed", baseline, true},
		{"the rename landed", `{"devices":[{"deviceID":"LOCAL","name":"Local"}],"options":{"limit":1,"other":5}}`, true},
		{"everything landed", draft, true},
		{"someone changed another field",
			`{"devices":[{"deviceID":"LOCAL","name":"Local"}],"options":{"limit":1,"other":9}}`, false},
		{"someone renamed the device otherwise",
			`{"devices":[{"deviceID":"LOCAL","name":"Theirs"}],"options":{"limit":1,"other":5}}`, false},
		{"someone added a device",
			`{"devices":[{"deviceID":"LOCAL","name":"Old"},{"deviceID":"NEW"}],"options":{"limit":1,"other":5}}`, false},
	}
	for _, test := range tests {
		if got := onlyOwnChanges(json.RawMessage(test.current), json.RawMessage(baseline),
			json.RawMessage(draft)); got != test.want {
			t.Errorf("%s: own changes only = %v, want %v", test.name, got, test.want)
		}
	}
}

// A-01, B-19: p (and s) while another write runs was dropped without a word.
func TestPauseAndScanSayWhyTheyWait(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('p'))
	pausing := m.operation
	m.feedback = footerNote{}
	for _, key := range []rune{'p', 's'} {
		next, command := m.updateKey(keyPress(key))
		if command != nil || next.operation != pausing ||
			!strings.Contains(next.feedback.text, "still running") {
			t.Errorf("%c while %q runs: operation %q, feedback %q", key, pausing, next.operation, next.feedback.text)
		}
	}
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

// A-07: a scan that failed after the 3 s answer wait was never reported.
func TestScanFailureAfterTheWaitIsTold(t *testing.T) {
	t.Parallel()
	m := sendAll(slotModel(), keyPress('s'))
	if m.operation != "folder scan" {
		t.Fatalf("s did not start a scan: %q", m.operation)
	}
	late := make(chan error, 1)
	next, command := m.update(scanAcceptedMsg{
		result: operationMsg{generation: m.generation, name: "folder scan", success: "Folder scan requested"},
		late:   late,
	})
	if next.operation != "" || command == nil {
		t.Fatalf("accepted scan: operation %q, command %v", next.operation, command)
	}
	late <- errors.New("folder marker missing")
	var lateMsg tea.Msg
	for _, message := range flattenBatch(command) {
		if found, ok := message.(lateScanMsg); ok {
			lateMsg = found
		}
	}
	if lateMsg == nil {
		t.Fatal("nothing waits for the scan's late answer")
	}
	next = sendAll(next, lateMsg)
	if next.err == nil || !strings.Contains(next.err.Error(), "folder marker missing") {
		t.Fatalf("late failure not shown: %v", next.err)
	}
}

// flattenBatch runs a command tree and returns the messages it yields.
func flattenBatch(command tea.Cmd) []tea.Msg {
	if command == nil {
		return nil
	}
	message := command()
	if batch, ok := message.(tea.BatchMsg); ok {
		var all []tea.Msg
		for _, child := range batch {
			all = append(all, flattenBatch(child)...)
		}
		return all
	}
	return []tea.Msg{message}
}

// B-22: a device that was never connected showed "Last seen 1970-01-01", and
// counted as inactive; Syncthing gives the Unix epoch for "never".
func TestNeverSeenDeviceSaysNever(t *testing.T) {
	t.Parallel()
	epoch := time.Unix(0, 0).In(time.FixedZone("CET", 3600))
	if got := lastSeenText(epoch); got != "never" {
		t.Errorf("epoch shown as %q", got)
	}
	if deviceInactive(epoch) {
		t.Error("a device never seen counted as inactive")
	}
	if got := lastSeenText(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)); got == "never" {
		t.Error("a real time was shown as never")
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

// While an editor saves, the footer offered esc and q, which do nothing then.
func TestSavingFooterOffersNoKeys(t *testing.T) {
	t.Parallel()
	footer := savingEditorModel(false).footerView(120)
	if strings.Contains(footer, "quit") || strings.Contains(footer, "esc") || !strings.Contains(footer, "Saving") {
		t.Fatalf("footer while saving: %q", footer)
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

// A-05: while a resume waited, the footer said "folder pause".
func TestPauseAndResumeAreNamedForWhatTheyDo(t *testing.T) {
	t.Parallel()
	m := slotModel()
	if m = sendAll(m, keyPress('p')); m.operation != "pausing folder docs" {
		t.Errorf("pause named %q", m.operation)
	}
	m = slotModel()
	m.snapshot.Config.Folders[0].Paused = true
	if m = sendAll(m, keyPress('p')); m.operation != "resuming folder docs" {
		t.Errorf("resume named %q", m.operation)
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

// B-01: a valid device ID was refused when lowercase, without dashes, or with
// spaces around it.
func TestTypedDeviceIDIsTidied(t *testing.T) {
	t.Parallel()
	canonical := "MFZWI3D-BONSGYC-YLTMRWG-C43ENR5-QXGZDMM-FZWI3DP-BONSGYY-LTMRWAD"
	for _, typed := range []string{canonical, strings.ToLower(canonical),
		strings.ReplaceAll(canonical, "-", ""), "  " + canonical + " "} {
		if got := tidyDeviceID(typed); got != canonical {
			t.Errorf("tidyDeviceID(%q) = %q", typed, got)
		}
	}
	if got := tidyDeviceID(" short-id "); got != "short-id" {
		t.Errorf("an ID of another length was changed to %q", got)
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

// A-20: the out of sync list kept the count from when it was opened ("1 total"
// above three items) and stopped paging there.
func TestNeededItemsTotalFollowsTheFolder(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle", NeedTotalItems: 1}}
	m.task = &itemsState{kind: syncthing.ItemsNeeded, folderIDs: []string{"docs"}, page: 1, perPage: 5,
		requestID: 1, total: 1, totals: map[string]int{"docs": 1}}
	m.snapshot.FolderStatus["docs"] = syncthing.FolderStatus{State: "idle", NeedTotalItems: 3}
	items := []syncthing.FileItem{{Name: "one.txt"}, {Name: "two.txt"}, {Name: "three.txt"}}
	m, _ = m.updateItems(itemsMsg{generation: m.generation, requestID: 1, page: syncthing.ItemPage{Rest: items}})
	if m.items().total != 3 {
		t.Fatalf("total %d above %d items", m.items().total, len(m.items().items))
	}
	// A full page has a next one, whatever the count said.
	m.items().items = make([]syncthing.FileItem, 5)
	m.items().total = 5
	if next, _ := m.updateItemsKey(keyPress('l')); next.items().page != 2 {
		t.Fatal("a full page offered no next page")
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
	if !strings.Contains(view, "report-0.txt") || !strings.Contains(view, "hidden by the filter") {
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

// A-25: the items of a paused folder said "HTTP 404: no such folder".
func TestItemsOfAPausedFolderSayWhy(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Paused: true}}
	m.task = &itemsState{kind: syncthing.ItemsNeeded, folderIDs: []string{"docs"}, page: 1, perPage: 5,
		requestID: 1, totals: map[string]int{}}
	m, _ = m.updateItems(itemsMsg{generation: m.generation, requestID: 1,
		err: errors.New("Syncthing returned HTTP 404: no such folder")})
	if m.items().err == nil || !strings.Contains(m.items().err.Error(), "paused") {
		t.Fatalf("error %v", m.items().err)
	}
}

// A-22: a deleted file was listed as "0 B", like an empty one, right before
// "Revert local changes" or "Override remote changes".
func TestDeletedItemsSayDeleted(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &itemsState{kind: syncthing.ItemsLocalChanges, folderIDs: []string{"docs"}, page: 1, perPage: 5,
		totals: map[string]int{}}
	var page syncthing.ItemPage
	if err := json.Unmarshal([]byte(`{"files":[{"name":"report-2.txt","size":0,"deleted":true}]}`), &page); err != nil {
		t.Fatal(err)
	}
	m.items().items = page.Items(syncthing.ItemsLocalChanges)
	if view := m.itemsView(); !strings.Contains(view, "deleted") {
		t.Fatalf("view:\n%s", view)
	}
}

// A-02: with slow reads, "Folder resumed" was followed by a read that had
// started before the write; the list said PAUSED again, and the next p sent
// "resume" once more.
func TestPauseIsNotUndoneByAnOlderRead(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.link = linkOnline
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Paused: true}}
	old := m.snapshot
	m.loading = true // a read is in flight, started before the write
	m.operation = "resuming folder docs"
	m, _ = m.updateOperation(operationMsg{generation: m.generation, name: m.operation, success: "Folder resumed",
		settle: func(snapshot *syncthing.Snapshot) { snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}} }})
	if m.snapshot.Config.Folders[0].Paused {
		t.Fatal("the folder still looks paused after it was resumed")
	}
	m, _ = m.updateHydration(hydrationMsg{generation: m.generation, id: m.hydrationID, snapshot: old})
	if m.snapshot.Config.Folders[0].Paused {
		t.Fatal("a read from before the write showed the folder paused again")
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

// C-13: q during a running restore ended the TUI at once; the files were
// replaced later and nobody learned whether it worked.
func TestQuitWaitsForARestore(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.task = &versionsState{folderID: "docs", restoring: true, selection: syncthing.RestoreSelection{}}
	m, command := m.updateKey(keyPress('q'))
	if m.quitting || command != nil {
		t.Fatal("q ended the TUI during a restore")
	}
}

// C-19: the conflicts tab opened while connecting counted as loaded with no
// folders, said "No sync conflicts found" and stayed so.
func TestConflictsTabOpenedWhileConnectingLoadsLater(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{}, Options{})
	m, _ = m.selectTab(conflictsTab)
	if m.conflicts.loading || m.conflicts.loaded {
		t.Fatal("the conflicts were looked for before any folder was known")
	}
	m, _ = m.updateHydration(hydrationMsg{generation: m.generation, id: m.hydrationID,
		snapshot: syncthing.Snapshot{Config: syncthing.Config{Folders: []syncthing.Folder{{ID: "docs"}}}}})
	if !m.conflicts.loading {
		t.Fatal("the first read did not load the conflicts")
	}
}

// C-03: a folder whose conflicts could not be read (paused, HTTP 500) was
// reported as "No sync conflicts found".
func TestUncheckedFoldersAreNamed(t *testing.T) {
	t.Parallel()
	m := slotModel()
	m.conflicts.requestID = 1
	m.conflicts.loading = true
	m, _ = m.updateConflicts(conflictsMsg{generation: m.generation, requestID: 1,
		result: conflictdomain.List(context.Background(), &fakeClient{}, []syncthing.Folder{{ID: "project-alpha", Paused: true}})})
	view := ansi.Strip(m.conflictMasterView(100, 10))
	if !strings.Contains(view, "Not checked: project-alpha: the folder is paused") {
		t.Fatalf("view:\n%s", view)
	}
}

// C-16: a check for local actions that failed once (HTTP 500) held for the
// whole session; r and S reloaded the list but kept the old reason.
func TestFailedLocalCheckIsRepeatedOnReload(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), &fakeClient{}, Options{})
	m.updatedAt = time.Now()
	m.hostCheckStarted = true
	m.host.Reason = "Syncthing returned HTTP 500"
	_, command := m.loadConflicts("")
	batch, ok := command().(tea.BatchMsg)
	if !ok {
		t.Fatal("the reload asked nothing besides the list")
	}
	for _, part := range batch {
		if part == nil {
			continue
		}
		if _, ok := part().(hostVerifiedMsg); ok {
			return
		}
	}
	t.Fatal("the failed check was not repeated")
}
