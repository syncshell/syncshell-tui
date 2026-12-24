// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type conflictState struct {
	filter    textinput.Model
	groups    []conflictdomain.Group
	errors    []string
	selected  string
	loaded    bool
	loading   bool
	requestID int64
	action    string
}

type conflictsMsg struct {
	generation int64
	requestID  int64
	result     conflictdomain.Result
	err        error
}

func newConflictState() conflictState {
	filter := textinput.New()
	filter.Prompt = ""
	filter.Placeholder = "name or folder"
	return conflictState{filter: filter}
}

func (m Model) loadConflicts(scanScope string) (Model, tea.Cmd) {
	// Before the first read there are no folders to look in yet; the list
	// would count as loaded and say "none". The first read loads it.
	if m.conflicts.loading || m.updatedAt.IsZero() {
		return m, nil
	}
	m.beginViewContext()
	m.conflicts.loading = true
	m.conflicts.requestID++
	requestID := m.conflicts.requestID
	folders := append([]syncthing.Folder(nil), m.snapshot.Config.Folders...)
	selected, _ := m.selectedConflict()
	viewCtx := m.currentViewContext()
	// A check for local actions that failed, for example on a passing
	// HTTP 500, is repeated with each load instead of holding for the session.
	var recheck tea.Cmd
	if m.hostCheckStarted && !m.host.Open && !m.host.Restore {
		recheck = verifyHostCmd(m.ctx, m.client, m.generation)
	}
	return m, tea.Batch(recheck, func() tea.Msg {
		ctx, cancel := context.WithTimeout(viewCtx, longOperation)
		defer cancel()
		if scanScope != "" {
			folderID, subdirectory := "", ""
			if scanScope == "selected" && selected.ID != "" {
				folderID = selected.FolderID
				subdirectory = conflictdomain.Parent(selected.Path)
			}
			if err := m.client.Scan(ctx, folderID, subdirectory); err != nil {
				return conflictsMsg{generation: m.generation, requestID: requestID, err: err}
			}
		}
		result := conflictdomain.List(ctx, m.client, folders)
		return conflictsMsg{generation: m.generation, requestID: requestID, result: result}
	})
}

func (m Model) updateConflicts(msg conflictsMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.requestID != m.conflicts.requestID {
		return m, nil
	}
	m.conflicts.loading = false
	m.closeViewContext()
	if msg.err != nil {
		m.err = msg.err
		// The restore failed; a later reload must not report it as done.
		m.conflicts.action = ""
		return m, nil
	}
	m.conflicts.groups = msg.result.Groups
	m.conflicts.errors = msg.result.Errors
	m.conflicts.loaded = true
	m.keepConflictSelection()
	if m.conflicts.action != "" {
		m.feedback = footerNote{text: m.conflicts.action, role: roleSuccess}
		m.conflicts.action = ""
	}
	return m, nil
}

func (m Model) updateConflictKey(message tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	if m.activeTab != conflictsTab {
		return m, nil, false
	}
	value := message.String()
	if m.conflicts.filter.Focused() {
		switch value {
		case "esc", "enter":
			m.conflicts.filter.Blur()
			m.keepConflictSelection()
			return m, nil, true
		default:
			var command tea.Cmd
			m.conflicts.filter, command = m.conflicts.filter.Update(message)
			m.keepConflictSelection()
			return m, command, true
		}
	}
	switch value {
	case "/":
		return m, m.conflicts.filter.Focus(), true
	case "up", "k":
		if m.region == focusMaster {
			m.moveConflict(-1)
			return m, nil, true
		}
	case "down", "j":
		if m.region == focusMaster {
			m.moveConflict(1)
			return m, nil, true
		}
	case "r":
		updated, command := m.loadConflicts("")
		return updated, command, true
	case "s":
		updated, command := m.loadConflicts("selected")
		return updated, command, true
	case "S":
		updated, command := m.loadConflicts("all")
		return updated, command, true
	}
	return m, nil, false
}

func (m Model) filteredConflicts() []conflictdomain.Group {
	query := strings.ToLower(strings.TrimSpace(m.conflicts.filter.Value()))
	if query == "" {
		return m.conflicts.groups
	}
	result := make([]conflictdomain.Group, 0, len(m.conflicts.groups))
	for _, group := range m.conflicts.groups {
		if strings.Contains(strings.ToLower(group.FolderName), query) ||
			strings.Contains(strings.ToLower(group.Path), query) {
			result = append(result, group)
		}
	}
	return result
}

func (m *Model) moveConflict(delta int) {
	m.conflicts.selected = moveSelected(m.filteredConflicts(), m.conflicts.selected, delta,
		func(group conflictdomain.Group) string { return group.ID })
}

func (m *Model) keepConflictSelection() {
	groups := m.filteredConflicts()
	for _, group := range groups {
		if group.ID == m.conflicts.selected {
			return
		}
	}
	if len(groups) == 0 {
		m.conflicts.selected = ""
		return
	}
	m.conflicts.selected = groups[0].ID
}

func (m Model) selectedConflict() (conflictdomain.Group, bool) {
	for _, group := range m.filteredConflicts() {
		if group.ID == m.conflicts.selected {
			return group, true
		}
	}
	return conflictdomain.Group{}, false
}
