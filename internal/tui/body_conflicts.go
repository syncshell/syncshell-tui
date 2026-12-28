// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	partial   bool // copies that are still to come were not looked for
	requestID int64
}

type conflictsMsg struct {
	generation int64
	requestID  int64
	result     conflictdomain.Result
	err        error
	rest       tea.Cmd // looks for more; the answer has everything
}

func newConflictState() conflictState {
	filter := newInput(lipgloss.Style{})
	filter.Placeholder = "name or folder"
	return conflictState{filter: filter}
}

func (m Model) loadConflicts(scanScope string) (Model, tea.Cmd) {
	if m.conflicts.loading {
		return m, nil
	}
	if scanScope != "" && m.readOnly {
		m.feedback = readOnlyFeedback
		return m, nil
	}
	m.beginViewContext()
	m.conflicts.loading = true
	m.conflicts.requestID++
	requestID := m.conflicts.requestID
	folders := append([]syncthing.Folder(nil), m.snapshot.Config.Folders...)
	source, statuses, home := m.files.source, maps.Clone(m.snapshot.FolderStatus), m.snapshot.System.Tilde
	totals, again := m.allTotals(), m.conflicts.loaded // asked for, as the list is there
	selected, _ := m.selectedConflict()
	viewCtx := m.currentViewContext()
	return m, func() tea.Msg {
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
		// Leaving the tab does not end the reading of names: the next look has them.
		known, err := source.conflicts(m.ctx, m.client, folders, home, totals, again)
		if err != nil {
			return conflictsMsg{generation: m.generation, requestID: requestID, err: err}
		}
		result := conflictdomain.List(ctx, m.client, folders, known)
		markNoText(ctx, m.client, home, result.Groups)
		first := conflictsMsg{generation: m.generation, requestID: requestID, result: result}
		first.rest = func() tea.Msg {
			ctx, cancel := context.WithTimeout(viewCtx, longOperation)
			defer cancel()
			more := first
			more.rest = nil
			coming := source.comingConflicts(ctx, m.client, folders, statuses, known)
			changed := slices.DeleteFunc(slices.Clone(folders), func(folder syncthing.Folder) bool { return coming[folder.ID] == nil })
			if len(changed) > 0 {
				added := conflictdomain.List(ctx, m.client, changed, coming)
				markNoText(ctx, m.client, home, added.Groups)
				more.result = result.Replace(changed, added)
			}
			return more
		}
		return first
	}
}

func (m Model) updateConflicts(msg conflictsMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.requestID != m.conflicts.requestID {
		return m, nil
	}
	if msg.rest == nil {
		m.conflicts.loading = false
		m.closeViewContext()
	}
	if msg.err != nil {
		m.err = msg.err
		return m, nil
	}
	m.conflicts.groups = msg.result.Groups
	m.conflicts.errors = msg.result.Errors
	m.conflicts.loaded, m.conflicts.partial = true, msg.rest != nil
	m.keepConflictSelection()
	return m, msg.rest
}

// stopConflictSearch ends a search that still runs; its result is dropped.
func (m *Model) stopConflictSearch() {
	if m.conflicts.loading {
		m.closeViewContext()
		m.conflicts.loading = false
		m.conflicts.requestID++
	}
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
		m.region = focusMaster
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

func (m *Model) keepConflictSelection() { m.moveConflict(0) }

func (m Model) selectedConflict() (conflictdomain.Group, bool) {
	for _, group := range m.filteredConflicts() {
		if group.ID == m.conflicts.selected {
			return group, true
		}
	}
	return conflictdomain.Group{}, false
}
