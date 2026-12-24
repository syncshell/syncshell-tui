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
		for index, file := range group.Copies {
			if file.Available {
				entries = append(entries, actionEntry{
					label: "Restore " + file.Name, kind: actionRestoreConflict,
					index: index, target: file.Path,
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

func (m Model) restoreConflictAction(groupID, path string) (Model, tea.Cmd) {
	group, index, ok := m.conflictCopy(groupID, path)
	if !ok || group.Current != nil || !group.Copies[index].Available || !m.host.Restore {
		m.err = errors.New("selected conflict copy is no longer restorable")
		return m, nil
	}
	file := group.Copies[index]
	m.conflicts.loading = true
	m.conflicts.requestID++
	m.conflicts.action = "Conflict copy restored"
	requestID := m.conflicts.requestID
	folder := syncthing.Folder{ID: group.FolderID, Label: group.FolderName, Path: group.Root}
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, longOperation)
		defer cancel()
		capabilities := localfiles.Verify(ctx, m.client)
		if !capabilities.Restore {
			return conflictsMsg{generation: m.generation, requestID: requestID,
				err: errors.New(capabilities.Reason)}
		}
		current, err := m.client.Resource(ctx, syncthing.ResourceFolder, group.FolderID)
		if err != nil {
			return conflictsMsg{generation: m.generation, requestID: requestID, err: err}
		}
		var config struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(current, &config); err != nil || config.Path != group.Root {
			return conflictsMsg{generation: m.generation, requestID: requestID,
				err: errors.New("folder path changed; recheck the conflict list")}
		}
		if err := localfiles.Restore(group.Root, m.snapshot.System.Tilde, group, file); err != nil {
			return conflictsMsg{generation: m.generation, requestID: requestID, err: err}
		}
		if err := m.client.Scan(ctx, group.FolderID, conflictdomain.Parent(group.Path)); err != nil {
			return conflictsMsg{generation: m.generation, requestID: requestID, err: err}
		}
		result := conflictdomain.List(ctx, m.client, []syncthing.Folder{folder})
		return conflictsMsg{generation: m.generation, requestID: requestID, result: result}
	}
}

// confirmConflictRestore asks before restoring the copy at path. A refresh
// can reorder the copies, so index is only a hint that must match path.
func (m Model) confirmConflictRestore(index int, path string) (Model, tea.Cmd) {
	group, ok := m.selectedConflict()
	if ok && (index < 0 || index >= len(group.Copies) || group.Copies[index].Path != path) {
		index = slices.IndexFunc(group.Copies, func(file conflictdomain.File) bool { return file.Path == path })
	}
	if !ok || index < 0 || index >= len(group.Copies) {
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
		index:  index,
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
