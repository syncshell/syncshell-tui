// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	pathpkg "path"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type hostVerifiedMsg struct {
	generation   int64
	capabilities localfiles.Capabilities
}

// Local actions touch the daemon host's filesystem, which the daemon client's
// request deadline does not cover.
const (
	hostVerifyTimeout  = 10 * time.Second
	localActionTimeout = 30 * time.Second
)

func verifyHostCmd(ctx context.Context, client localfiles.Instance, generation int64) tea.Cmd {
	return func() tea.Msg {
		verifyCtx, cancel := context.WithTimeout(ctx, hostVerifyTimeout)
		defer cancel()
		return hostVerifiedMsg{generation, localfiles.Verify(verifyCtx, client)}
	}
}

// conflictActions are the versions of the selected conflict, which open in their
// program, and then what can be done with them. That stays short however many
// copies there are: with more than one, a list asks which.
func (m Model) conflictActions() []actionEntry {
	group, ok := m.selectedConflict()
	if !ok {
		return nil
	}
	var actions []actionEntry
	if group.Current != nil {
		actions = append(actions, actionEntry{label: "Open current file", kind: actionOpenConflictFile, target: group.Path})
	}
	for index, file := range group.Copies {
		actions = append(actions, actionEntry{label: "Open " + copyName(group, index), kind: actionOpenConflictFile, target: file.Path})
	}
	offer := func(one, several actionEntry) {
		copies := m.copiesFor(one.kind, group)
		switch {
		case len(copies) == 0:
		case len(group.Copies) == 1:
			one.target = group.Copies[0].Path
			actions = append(actions, one)
		default:
			several.then = one.kind
			actions = append(actions, several)
		}
	}
	name := pathpkg.Base(group.Path)
	offer(actionEntry{label: "Compare", kind: actionCompareConflict},
		actionEntry{label: "Compare with a copy …", kind: actionChooseCopy})
	offer(actionEntry{label: "Rename the copy to " + name, kind: actionRestoreConflict},
		actionEntry{label: "Rename a copy to " + name + " …", kind: actionChooseCopy})
	if m.canKeepVersion(group) {
		actions = append(actions, actionEntry{label: "Keep the current file", kind: actionKeepVersion, target: group.Path})
	}
	offer(actionEntry{label: "Keep the copy", kind: actionKeepVersion},
		actionEntry{label: "Keep a copy …", kind: actionChooseCopy})
	return append(actions, actionEntry{label: "Open containing folder", kind: actionOpenConflictFolder})
}

func copyName(group conflictdomain.Group, index int) string {
	if len(group.Copies) == 1 {
		return "copy"
	}
	return fmt.Sprintf("copy %d", index+1)
}

// copiesFor are the copies that an action can be done with.
func (m Model) copiesFor(kind actionKind, group conflictdomain.Group) []int {
	var fit []int
	for index, file := range group.Copies {
		if map[actionKind]bool{
			actionCompareConflict: file.Available && !file.NoText && group.Current != nil && group.Current.Available && !group.Current.NoText,
			actionRestoreConflict: file.Available && group.Current == nil && m.host.Restore,
			actionKeepVersion:     m.canKeepVersion(group),
		}[kind] {
			fit = append(fit, index)
		}
	}
	return fit
}

// chooseCopy asks which copy an action is for.
func (m Model) chooseCopy(action actionEntry) Model {
	group, ok := m.selectedConflict()
	if !ok {
		return m
	}
	menu := &actionMenu{title: strings.TrimSuffix(action.label, " …"), subject: "conflict:" + group.ID}
	for _, index := range m.copiesFor(action.then, group) {
		file := group.Copies[index]
		menu.entries = append(menu.entries, actionEntry{label: m.versionText(fmt.Sprintf("Copy %d", index+1), file), kind: action.then, target: file.Path})
	}
	if len(menu.entries) > 0 {
		m.task = menu
	}
	return m
}

// canKeepVersion needs all versions here: one that comes later is a conflict again.
func (m Model) canKeepVersion(group conflictdomain.Group) bool {
	return m.host.Restore && group.Current != nil && group.Current.Available &&
		!slices.ContainsFunc(group.Copies, func(file conflictdomain.File) bool { return !file.Available })
}

func (m Model) openConflictMenu() Model {
	if group, ok := m.selectedConflict(); ok {
		m.task = &actionMenu{title: group.Path, entries: m.conflictActions(), subject: "conflict:" + group.ID}
	}
	return m
}

// openConflict shows a version, or the directory that it is in.
func (m Model) openConflict(target string) (Model, tea.Cmd) {
	group, ok := m.selectedConflict()
	if !ok {
		return m, nil
	}
	return m.openLocal(syncthing.Folder{ID: group.FolderID, Label: group.FolderName, Path: group.Root}, target)
}

// conflictCopy finds a copy by its group and path; a refresh may have moved
// the selection or reordered the copies since the user confirmed.
func (m Model) conflictCopy(groupID, path string) (conflictdomain.Group, int, bool) {
	for _, group := range m.conflicts.groups {
		if group.ID == groupID {
			index := slices.IndexFunc(group.Copies, func(file conflictdomain.File) bool {
				return file.Path == path
			})
			return group, index, index >= 0
		}
	}
	return conflictdomain.Group{}, -1, false
}

type conflictRestoredMsg struct {
	generation int64
	groupID    string
	path       string
	restored   bool // even with an error, which then came after it
	kept       bool // one version was kept, which ends the conflict
	err        error
}

// conflictRestore names the restore while it runs; quitting waits for it.
const conflictRestore = "conflict restore"

// restoreConflictAction restores a copy as a tracked write, so that its result
// arrives wherever the user is by then.
func (m Model) restoreConflictAction(groupID, path string) (Model, tea.Cmd) {
	if refused, busy := m.slotTaken(); busy {
		return refused, nil
	}
	group, index, ok := m.conflictCopy(groupID, path)
	if !ok || group.Current != nil || !group.Copies[index].Available || !m.host.Restore {
		m.err = errors.New("selected conflict copy is no longer restorable")
		return m, nil
	}
	file := group.Copies[index]
	return m.changeConflict(group, conflictRestoredMsg{path: path}, func(home string) error {
		return localfiles.Restore(group.Root, home, group, file)
	})
}

// keepVersionAction ends a conflict with the files that the question named; a
// copy that came since stays.
func (m Model) keepVersionAction(group conflictdomain.Group, path string) (Model, tea.Cmd) {
	if refused, busy := m.slotTaken(); busy {
		return refused, nil
	}
	return m.changeConflict(group, conflictRestoredMsg{path: path, kept: true}, func(home string) error {
		trash, err := localfiles.TrashDirectory()
		if err != nil {
			return err
		}
		return localfiles.Keep(group.Root, home, trash, group, path)
	})
}

// changeConflict runs one change of the files of a conflict in the write slot.
func (m Model) changeConflict(group conflictdomain.Group, result conflictRestoredMsg, change func(home string) error) (Model, tea.Cmd) {
	m.operation = conflictRestore
	result.generation, result.groupID = m.generation, group.ID
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, localActionTimeout)
		defer cancel()
		if result.err = m.checkedConflictChange(ctx, group, change); result.err != nil {
			return result
		}
		result.restored = true
		if err := requestScan(m.ctx, m.client, group.FolderID, conflictdomain.Parent(group.Path)); err != nil {
			result.err = &savedPartly{done: "files changed, but Syncthing did not scan them", err: err}
		}
		return result
	}
}

func (m Model) checkedConflictChange(ctx context.Context, group conflictdomain.Group, change func(home string) error) error {
	if capabilities := localfiles.Verify(ctx, m.client); !capabilities.Restore {
		return errors.New(capabilities.Reason)
	}
	current, err := m.client.Resource(ctx, syncthing.ResourceFolder, group.FolderID)
	if err != nil {
		return err
	}
	var config struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(current, &config); err != nil || config.Path != group.Root {
		return errors.New("folder path changed; recheck the conflict list")
	}
	return change(m.snapshot.System.Tilde)
}

func (m Model) updateConflictRestored(msg conflictRestoredMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	m.operation = ""
	switch {
	case msg.restored && msg.kept:
		m.dropConflict(msg.groupID)
	case msg.restored:
		m.moveRestoredCopy(msg.groupID, msg.path)
	}
	if msg.err != nil {
		m.err = msg.err
		if msg.kept && !msg.restored { // some of its files may have moved
			m.stopConflictSearch()
			m.conflicts.partial = true
			if m.activeTab == conflictsTab && m.task == nil {
				return m.loadConflicts("")
			}
		}
		return m, nil
	}
	if msg.kept {
		m.feedback = footerNote{text: "Conflict resolved, the rest is in the trash", role: roleSuccess}
		return m, nil
	}
	m.feedback = footerNote{text: "Conflict copy restored", role: roleSuccess}
	return m, nil
}

// moveRestoredCopy makes a copy the current file of its conflict, as a restore
// did on disk. Another search would take as long as the scan before it.
func (m *Model) moveRestoredCopy(groupID, path string) {
	m.stopConflictSearch() // it may have seen the copy under its old name
	group, index, ok := m.conflictCopy(groupID, path)
	if !ok {
		return
	}
	restored := group.Copies[index]
	restored.Path = group.Path
	group.Current = &restored
	group.Copies = slices.Delete(slices.Clone(group.Copies), index, index+1)
	groups := slices.Clone(m.conflicts.groups)
	at := slices.IndexFunc(groups, func(other conflictdomain.Group) bool { return other.ID == groupID })
	groups[at] = group
	if len(group.Copies) == 0 {
		groups = slices.Delete(groups, at, at+1)
	}
	m.conflicts.groups = groups
	m.keepConflictSelection()
}

// dropConflict takes a conflict from the list that has only one version left.
func (m *Model) dropConflict(groupID string) {
	m.stopConflictSearch() // it may have seen the files before
	m.conflicts.groups = slices.DeleteFunc(slices.Clone(m.conflicts.groups),
		func(group conflictdomain.Group) bool { return group.ID == groupID })
	m.keepConflictSelection()
	if m.activeTab == conflictsTab {
		m.region, m.detailSection = focusMaster, 0 // the keys must not act on the next conflict
	}
}

// confirmKeepVersion asks before all versions but the one at kept go to the trash.
func (m Model) confirmKeepVersion(kept string) (Model, tea.Cmd) {
	group, ok := m.selectedConflict()
	if !ok || !m.canKeepVersion(group) {
		m.err = errors.New("selected conflict is no longer available")
		return m, nil
	}
	name := pathpkg.Base(group.Path)
	title, lines := "Keep the current file?", []string{name + " stays as it is.", "", "To the trash of this computer:"}
	if kept != group.Path {
		title, lines[0] = "Keep the copy?", pathpkg.Base(kept)+" becomes "+name+"."
		lines = append(lines, "  the current "+name)
	}
	for _, file := range group.Copies {
		if file.Path != kept {
			lines = append(lines, "  "+pathpkg.Base(file.Path))
		}
	}
	follow := "Your other devices follow."
	if folder, _ := m.folderByID(group.FolderID); folder.Type == "receiveonly" {
		follow = "This folder only receives, so nothing changes on your other devices."
	}
	m.task = &confirmState{title: title, detail: strings.Join(append(lines, "", follow), "\n"),
		kind: actionKeepVersion, group: group, path: kept}
	return m, nil
}

// confirmConflictRestore asks before restoring the copy at path.
func (m Model) confirmConflictRestore(path string) (Model, tea.Cmd) {
	selected, _ := m.selectedConflict()
	group, index, ok := m.conflictCopy(selected.ID, path)
	if !ok {
		m.err = errors.New("selected conflict copy is no longer available")
		return m, nil
	}
	file := group.Copies[index]
	m.task = &confirmState{
		title: "Restore original name?",
		detail: "From: " + group.Root + "/" + file.Path +
			"\nTo: " + group.Root + "/" + group.Path +
			"\nAn existing destination is never replaced.",
		kind:   actionRestoreConflict,
		target: group.ID,
		path:   file.Path,
	}
	return m, nil
}
