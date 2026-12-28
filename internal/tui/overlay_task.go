// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
)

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
func (m Model) ignored() *ignoredState   { t, _ := m.task.(*ignoredState); return t }

func (m Model) helpView() string {
	return strings.Join([]string{
		m.styles.accent.Render("Keyboard help"),
		"  1 / 2 / 3     Overview, Notifications, Conflicts",
		"  Tab / S-Tab   next / previous view; both lead from the details to the list",
		"  ] / [         the same",
		"  h / l         to the list / to its details; in forms the tabs",
		"                in the file tree fold and unfold, out and in",
		"  Ctrl-Left / Right, < / >   resize the panes",
		"  j / k         move through vertical choices",
		"  Enter         from the list to its details; there do what is chosen",
		"  Ctrl-Enter, o a folder in the file manager; a file in its program",
		"  Space         unfold or fold a directory",
		"  Esc           return one level",
		"  /             filter the current list; search all files",
		"  p             pause or resume selection; on this device all folders",
		"  s             rescan selected folder or directory",
		"  r             refresh",
		"  a             selected item actions",
		"  Ctrl-P        global commands",
		"  ? / Esc       close help",
		"  q / Ctrl-C    quit",
	}, "\n")
}

func (m *Model) beginViewContext() {
	m.stopConflictSearch()
	m.closeViewContext()
	m.viewCtx, m.viewCancel = context.WithCancel(m.ctx)
}

func (m *Model) closeViewContext() {
	if m.viewCancel != nil {
		m.viewCancel()
	}
	m.viewCtx = nil
	m.viewCancel = nil
}

func (m *Model) nextRequestID() int64 {
	m.requestID++
	return m.requestID
}

// closeOverlay leaves the open task and stops what it still reads.
func (m *Model) closeOverlay() {
	m.closeViewContext()
	m.task = nil
}

func (m Model) currentViewContext() context.Context {
	if m.viewCtx != nil {
		return m.viewCtx
	}
	return m.ctx
}
