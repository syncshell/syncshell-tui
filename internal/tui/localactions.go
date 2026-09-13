// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/omarchy-QOL/syncshell-tui/internal/conflicts"
	"github.com/omarchy-QOL/syncshell-tui/internal/localfiles"
	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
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

func verifyHostCmd(ctx context.Context, client client, generation int64) tea.Cmd {
	return func() tea.Msg {
		verifyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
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
		entries = append(entries, actionEntry{"Open containing directory", "open-conflict-folder"})
	}
	if m.host.Restore && group.Current == nil {
		for index, file := range group.Copies {
			if file.Available {
				entries = append(entries, actionEntry{
					"Restore " + file.Name,
					"restore-conflict-" + strconv.Itoa(index),
				})
			}
		}
	}
	if len(entries) == 0 {
		m.feedback = m.host.Reason
		if m.feedback == "" {
			m.feedback = "No local action is available for this conflict"
		}
		return m
	}
	m.setTaskSurface(surfaceMenu)
	m.menu = &actionMenu{title: group.Path, entries: entries}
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

func (m Model) restoreConflictAction(action string) (Model, tea.Cmd) {
	index, err := strconv.Atoi(strings.TrimPrefix(action, "restore-conflict-"))
	group, ok := m.selectedConflict()
	if err != nil || !ok || index < 0 || index >= len(group.Copies) ||
		group.Current != nil || !group.Copies[index].Available || !m.host.Restore {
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
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Minute)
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

func (m Model) confirmConflictRestore(action string) (Model, tea.Cmd) {
	index, err := strconv.Atoi(strings.TrimPrefix(action, "restore-conflict-"))
	group, ok := m.selectedConflict()
	if err != nil || !ok || index < 0 || index >= len(group.Copies) {
		m.err = errors.New("selected conflict copy is no longer available")
		return m, nil
	}
	file := group.Copies[index]
	m.setTaskSurface(surfaceConfirm)
	m.confirm = &confirmState{
		title: "Restore original name?",
		detail: "From: " + group.Root + "/" + file.Path +
			"\nTo: " + group.Root + "/" + group.Path +
			"\nAn existing destination is never replaced.",
		action: action,
		target: group.ID,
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
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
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
		m.feedback = msg.action
	}
	return m, nil
}
