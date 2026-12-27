// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

type localActionMsg struct {
	generation int64
	action     string
	err        error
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
// program, and then what can be done with them.
func (m Model) conflictActions() []actionEntry {
	group, ok := m.selectedConflict()
	if !ok {
		return nil
	}
	var versions, actions []actionEntry
	if group.Current != nil {
		versions = append(versions, actionEntry{label: "Open current file", kind: actionOpenConflictFile, target: group.Path})
	}
	for index, file := range group.Copies {
		which := "" // only one is just the copy
		if len(group.Copies) > 1 {
			which = fmt.Sprintf(" copy %d", index+1)
		}
		versions = append(versions, actionEntry{label: "Open" + cmp.Or(which, " copy"), kind: actionOpenConflictFile, target: file.Path})
		switch {
		case !file.Available:
		case group.Current != nil && group.Current.Available:
			actions = append(actions, actionEntry{label: "Compare" + which, kind: actionCompareConflict, target: file.Path})
		case group.Current == nil && m.host.Restore:
			actions = append(actions, actionEntry{label: "Rename back" + which, kind: actionRestoreConflict, target: file.Path})
		}
	}
	return append(append(versions, actions...), actionEntry{label: "Open containing folder", kind: actionOpenConflictFolder})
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
	m.operation = conflictRestore
	return m, func() tea.Msg {
		result := conflictRestoredMsg{generation: m.generation, groupID: groupID, path: path}
		ctx, cancel := context.WithTimeout(m.ctx, localActionTimeout)
		defer cancel()
		if result.err = m.restoreConflictCopy(ctx, group, file); result.err != nil {
			return result
		}
		result.restored = true
		if err := requestScan(m.ctx, m.client, group.FolderID, conflictdomain.Parent(group.Path)); err != nil {
			result.err = &savedPartly{done: "conflict copy restored, but Syncthing did not scan it", err: err}
		}
		return result
	}
}

func (m Model) restoreConflictCopy(ctx context.Context, group conflictdomain.Group, file conflictdomain.File) error {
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
	return localfiles.Restore(group.Root, m.snapshot.System.Tilde, group, file)
}

func (m Model) updateConflictRestored(msg conflictRestoredMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	m.operation = ""
	if msg.restored {
		m.moveRestoredCopy(msg.groupID, msg.path)
	}
	if msg.err != nil {
		m.err = msg.err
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

func (m Model) startLocalAction(
	success string,
	action func(context.Context) error,
) (Model, tea.Cmd) {
	name := "local file action"
	m.operation = name
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, localActionTimeout)
		defer cancel()
		return localActionMsg{m.generation, success, action(ctx)}
	}
}

func (m Model) updateLocalAction(msg localActionMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || m.operation != "local file action" {
		return m, nil
	}
	m.operation = ""
	m.err = msg.err
	if msg.err == nil {
		m.feedback = footerNote{text: msg.action, role: roleSuccess}
	}
	return m, nil
}
