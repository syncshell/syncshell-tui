// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"path"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// openLimit is how long a desktop may take to start a program.
const openLimit = 15 * time.Second

// detailActions are what the top of the details offers.
func (m Model) detailActions() []actionEntry {
	switch m.activeTab {
	case conflictsTab:
		return m.conflictActions()
	case notificationsTab:
		return nil
	}
	switch m.focus {
	case foldersFocus:
		if _, ok := m.selectedFolder(); ok {
			return []actionEntry{{label: "Open in file tree", kind: actionOpenTree}}
		}
	case filesFocus:
		row, ok := m.chosenFile()
		switch {
		case !ok:
			return nil
		case row.top:
			return []actionEntry{
				{label: "Open in file manager", kind: actionOpenFile}, {label: "Folder details", kind: actionFolderDetails},
			}
		case row.entry.Dir:
			return []actionEntry{{label: "Open in file manager", kind: actionOpenFile}}
		}
		actions := []actionEntry{
			{label: "Open in default app", kind: actionOpenFile}, {label: "Open containing folder", kind: actionOpenFileFolder},
		}
		if row.where != "" {
			actions = append(actions, actionEntry{label: "Show in file tree", kind: actionShowFile})
		}
		return actions
	}
	return nil
}

func (m Model) detailActionLines() []string {
	var lines []string
	for index, action := range m.detailActions() {
		line := " " + m.icons.glyph("open") + " " + action.label
		if index == 0 {
			line += "  (" + m.openKey() + ")"
		}
		if m.region == focusDetail && m.detailSection == index {
			line = m.styles.selected.Render(line)
		} else {
			line = m.styles.accent.Render(line)
		}
		lines = append(lines, line)
	}
	return lines
}

// openKey names the key that this terminal can tell apart.
func (m Model) openKey() string {
	if m.ctrlEnter {
		return "ctrl+enter"
	}
	return "o"
}

// openSelected goes one step further than enter: from a folder into its files,
// from a file into its program.
func (m Model) openSelected() (Model, tea.Cmd) {
	actions := m.detailActions()
	if len(actions) == 0 {
		return m, nil
	}
	if at := m.detailSection; m.activeTab == conflictsTab && m.region == focusDetail && at < len(actions) &&
		actions[at].kind == actionOpenConflictFile {
		return m.dispatchAction(actions[at]) // the version that is chosen
	}
	return m.dispatchAction(actions[0])
}

func (m Model) openTree() (Model, tea.Cmd) {
	folder, ok := m.selectedFolder()
	if !ok {
		return m, nil
	}
	return m.showInTree(fileKey{folder: folder.ID}, true), nil
}

type fileOpenedMsg struct {
	generation int64
	name       string
	err        error
}

func (m Model) openFile(directory bool) (Model, tea.Cmd) {
	row, ok := m.chosenFile()
	folder, known := m.folderByID(row.key.folder)
	if !ok || !known {
		return m, nil
	}
	target := row.key.path
	if directory {
		if target = path.Dir(target); target == "." {
			target = ""
		}
	}
	return m.openLocal(folder, target)
}

// openLocal opens a file or a directory of a folder in the program for it.
func (m Model) openLocal(folder syncthing.Folder, target string) (Model, tea.Cmd) {
	client, ctx, generation := m.client, m.ctx, m.generation
	home, name := m.snapshot.System.Tilde, path.Base(target)
	if target == "" {
		name = folderName(folder)
	}
	m.feedback = footerNote{text: "Opening " + sanitize(name), role: roleMuted}
	return m, func() tea.Msg {
		openCtx, cancel := context.WithTimeout(ctx, openLimit)
		defer cancel()
		capabilities := localfiles.CanOpen(openCtx, client)
		if !capabilities.Open {
			return fileOpenedMsg{generation, name, errors.New(capabilities.Reason)}
		}
		return fileOpenedMsg{generation, name, localfiles.Open(openCtx, folder.Path, home, target)}
	}
}

func (m Model) updateFileOpened(msg fileOpenedMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	m.feedback = footerNote{text: "Opened " + sanitize(msg.name), role: roleSuccess}
	if msg.err != nil {
		m.feedback = footerNote{text: sanitize(msg.name) + ": " + sanitize(msg.err.Error()), role: roleWarning}
	}
	return m, nil
}

func (m Model) openFileMenu() Model {
	row, ok := m.chosenFile()
	if !ok {
		return m
	}
	entries := m.detailActions()
	if row.entry.Dir {
		entries = append(entries, actionEntry{label: "Rescan this directory", kind: actionRescanFiles})
	}
	entries = append(entries, actionEntry{label: "Ignore patterns", kind: actionIgnores})
	m.task = &actionMenu{title: row.entry.Name, entries: entries, subject: "file:" + row.key.folder + "\x00" + row.key.path}
	return m
}

// rescanFiles looks for changes in the chosen directory, or beside the file.
func (m Model) rescanFiles() (Model, tea.Cmd) {
	row, ok := m.chosenFile()
	folder, known := m.folderByID(row.key.folder)
	if !ok || !known || m.link != linkOnline {
		return m, nil
	}
	if folder.Paused && m.operation == "" {
		m.feedback = footerNote{text: sanitize(folderName(folder)) + " is paused; resume it with p to rescan", role: roleWarning}
		return m, nil
	}
	directory := row.key.path
	if !row.entry.Dir {
		if directory = path.Dir(directory); directory == "." {
			directory = ""
		}
	}
	return m.startWrite(operationMsg{name: "rescan", success: "Rescan requested"}, func(ctx context.Context) error {
		return requestScan(ctx, m.client, folder.ID, directory)
	})
}
