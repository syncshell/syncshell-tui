// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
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
			return []actionEntry{
				{label: "Open in file tree", kind: actionOpenTree}, {label: "Open in file manager", kind: actionOpenFolder},
			}
		}
	case filesFocus:
		row, ok := m.chosenFile()
		switch {
		case !ok:
			return nil
		case row.top:
			return []actionEntry{
				{label: "Open folder details", kind: actionFolderDetails}, {label: "Open in file manager", kind: actionOpenFile},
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

// otherView is what enter does in the list of a folder: it goes back and forth
// between the tree and the folder. A file or a device has no second view.
func (m Model) otherView() (actionEntry, bool) {
	if actions := m.detailActions(); len(actions) > 0 && switchesView(actions[0]) {
		return actions[0], true
	}
	return actionEntry{}, false
}

func switchesView(action actionEntry) bool {
	return action.kind == actionOpenTree || action.kind == actionFolderDetails
}

// outside is which of the actions leaves the TUI with ctrl+enter, or -1.
func outside(actions []actionEntry) int {
	return slices.IndexFunc(actions, func(action actionEntry) bool { return !switchesView(action) })
}

func (m Model) detailActionLines() []string {
	var lines []string
	actions, widest := m.detailActions(), 0
	if _, both := m.otherView(); both {
		for _, action := range actions {
			widest = max(widest, len(action.label))
		}
	}
	for index, action := range actions {
		line, key := " "+m.icons.glyph("open")+" "+action.label, ""
		if switchesView(action) {
			key = "enter"
		} else if index == outside(actions) {
			key = m.openKey()
		}
		if key != "" {
			line += strings.Repeat(" ", max(0, widest-len(action.label))) + "  (" + key + ")"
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

// openSelected leaves the TUI: a folder opens in the file manager and a file in
// its program.
func (m Model) openSelected() (Model, tea.Cmd) {
	actions := m.detailActions()
	first := outside(actions)
	if first < 0 {
		return m, nil
	}
	if at := m.detailSection; m.activeTab == conflictsTab && m.region == focusDetail && at < len(actions) &&
		actions[at].kind == actionOpenConflictFile {
		return m.dispatchAction(actions[at]) // the version that is chosen
	}
	return m.dispatchAction(actions[first])
}

func (m Model) openTree() (Model, tea.Cmd) {
	folder, ok := m.selectedFolder()
	if !ok {
		return m, nil
	}
	return m.showInTree(fileKey{folder: folder.ID}, true), nil
}

// openFolder opens the folder of the list, not the one that the tree is at.
func (m Model) openFolder() (Model, tea.Cmd) {
	folder, ok := m.selectedFolder()
	if !ok {
		return m, nil
	}
	return m.openLocal(folder, "")
}

// showCode opens the code beside the tree: right goes deeper there and enter to
// the folder, so no key leads to it.
func (m Model) showCode() Model {
	if row, ok := m.chosenFile(); m.onFiles() && ok && row.top {
		m.region, m.detailSection = focusDetail, len(m.detailActions())+treeCodeOpen
	}
	return m
}

// showFolder goes from the tree to the folder that is chosen there.
func (m Model) showFolder() Model {
	if row, ok := m.chosenFile(); ok {
		m.folderID = row.key.folder
	}
	if !slices.ContainsFunc(m.filteredFolders(), func(folder syncthing.Folder) bool { return folder.ID == m.folderID }) {
		m.overviewFilter.SetValue("") // it hides the folder
	}
	m.focus, m.region, m.detailSection = foldersFocus, focusDetail, 0
	return m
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

// openLocal opens files or a directory of a folder in the program for them.
func (m Model) openLocal(folder syncthing.Folder, target string, more ...string) (Model, tea.Cmd) {
	client, ctx, generation := m.client, m.ctx, m.generation
	home, name := m.snapshot.System.Tilde, path.Base(target)
	if target == "" {
		name = folderName(folder)
	}
	if len(more) > 0 {
		name = "both versions of " + name
	}
	m.feedback = footerNote{text: "Opening " + sanitize(name), role: roleMuted}
	return m, func() tea.Msg {
		openCtx, cancel := context.WithTimeout(ctx, openLimit)
		defer cancel()
		capabilities := localfiles.CanOpen(openCtx, client)
		if !capabilities.Open {
			return fileOpenedMsg{generation, name, errors.New(capabilities.Reason)}
		}
		for _, one := range append([]string{target}, more...) {
			if err := localfiles.Open(openCtx, folder.Path, home, one); err != nil {
				return fileOpenedMsg{generation, name, err}
			}
		}
		return fileOpenedMsg{generation, name, nil}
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
	if row.top {
		entries = append(entries, actionEntry{label: "Show QR code", kind: actionShowCode})
	}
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
