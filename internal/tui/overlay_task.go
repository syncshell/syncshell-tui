// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import tea "charm.land/bubbletea/v2"

// task is the transient surface that replaces the workspace. Model holds at
// most one, so two surfaces can never be open together.
type task interface {
	view(m Model) string
	updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd)
}

// helpTask shows the keyboard reference.
type helpTask struct{}

func (helpTask) view(m Model) string { return m.helpView() }
func (helpTask) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	if value := key.String(); value == "?" || value == "esc" {
		m.task = nil
	}
	return m, nil
}

func (*actionMenu) view(m Model) string { return m.menuView() }
func (*actionMenu) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateMenu(key)
}

func (*confirmState) view(m Model) string { return m.confirmView() }
func (*confirmState) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateConfirm(key)
}

func (*editorState) view(m Model) string { return m.editorView() }
func (*editorState) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateEditor(key)
}

func (*itemsState) view(m Model) string { return m.itemsView() }
func (*itemsState) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateItemsKey(key)
}

func (*versionsState) view(m Model) string { return m.versionsView() }
func (*versionsState) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateVersionsKey(key)
}

func (*viewerState) view(m Model) string { return m.viewerView() }
func (*viewerState) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateViewerKey(key)
}

func (*supportPrompt) view(m Model) string { return m.supportView() }
func (*supportPrompt) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateSupportKey(key)
}

func (*ignoredState) view(m Model) string { return m.ignoredView() }
func (*ignoredState) updateKey(m Model, key tea.KeyPressMsg) (Model, tea.Cmd) {
	return m.updateIgnoredKey(key)
}

// Accessors for the open task; each returns nil when another task is open.

func (m Model) menu() *actionMenu        { t, _ := m.task.(*actionMenu); return t }
func (m Model) confirm() *confirmState   { t, _ := m.task.(*confirmState); return t }
func (m Model) editor() *editorState     { t, _ := m.task.(*editorState); return t }
func (m Model) items() *itemsState       { t, _ := m.task.(*itemsState); return t }
func (m Model) versions() *versionsState { t, _ := m.task.(*versionsState); return t }
func (m Model) viewer() *viewerState     { t, _ := m.task.(*viewerState); return t }
func (m Model) support() *supportPrompt  { t, _ := m.task.(*supportPrompt); return t }
func (m Model) ignored() *ignoredState   { t, _ := m.task.(*ignoredState); return t }
