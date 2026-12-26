// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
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

func (m Model) openConflictMenu() Model {
	group, ok := m.selectedConflict()
	if !ok {
		return m
	}
	var entries []actionEntry
	if m.host.Open {
		entries = append(entries, actionEntry{
			label: "Open containing directory", kind: actionOpenConflictFolder,
		})
	}
	if m.host.Restore && group.Current == nil {
		for _, file := range group.Copies {
			if file.Available {
				entries = append(entries, actionEntry{
					label: "Restore " + file.Name, kind: actionRestoreConflict,
					target: file.Path,
				})
			}
		}
	}
	if len(entries) == 0 {
		m.feedback = footerNote{
			text: cmp.Or(m.host.Reason, "No local action is available for this conflict"),
			role: roleWarning,
		}
		return m
	}
	m.task = &actionMenu{title: group.Path, entries: entries, subject: "conflict:" + group.ID}
	return m
}

func (m Model) openConflictFolder() (Model, tea.Cmd) {
	group, ok := m.selectedConflict()
	if !ok || !m.host.Open {
		return m, nil
	}
	return m.startLocalAction("Opened conflict directory", func(ctx context.Context) error {
		capabilities := localfiles.Verify(ctx, m.client)
		if !capabilities.Open {
			return errors.New(capabilities.Reason)
		}
		return localfiles.OpenDirectory(ctx, group.Root, m.snapshot.System.Tilde, group.Path)
	})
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
	result     conflictdomain.Result
	err        error
}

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
	folders := slices.Clone(m.snapshot.Config.Folders)
	m.operation = "conflict restore"
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, longOperation)
		defer cancel()
		if err := m.restoreConflictCopy(ctx, group, file); err != nil {
			return conflictRestoredMsg{generation: m.generation, err: err}
		}
		// Of all folders, as this replaces the whole list.
		return conflictRestoredMsg{generation: m.generation, result: conflictdomain.List(ctx, m.client, folders)}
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
	if err := localfiles.Restore(group.Root, m.snapshot.System.Tilde, group, file); err != nil {
		return err
	}
	return m.client.Scan(ctx, group.FolderID, conflictdomain.Parent(group.Path))
}

func (m Model) updateConflictRestored(msg conflictRestoredMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	m.operation = ""
	if msg.err != nil {
		m.err = msg.err
		return m, nil
	}
	m.setConflicts(msg.result)
	m.feedback = footerNote{text: "Conflict copy restored", role: roleSuccess}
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
