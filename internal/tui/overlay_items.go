// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type itemsState struct {
	kind        syncthing.ItemKind
	title       string
	folderIDs   []string
	folderIndex int
	deviceID    string
	page        int
	perPage     int
	items       []syncthing.FileItem
	total       int
	totals      map[string]int
	selected    int
	loading     bool
	requestID   int64
	err         error
}

type itemsMsg struct {
	generation int64
	requestID  int64
	page       syncthing.ItemPage
	err        error
}

func (m Model) openFolderItems(kind syncthing.ItemKind) (Model, tea.Cmd) {
	folder, ok := m.selectedFolder()
	if !ok {
		return m, nil
	}
	m.beginViewContext()
	titles := map[syncthing.ItemKind]string{
		syncthing.ItemsNeeded:       "Out of sync items",
		syncthing.ItemsFailed:       "Failed items",
		syncthing.ItemsLocalChanges: "Locally changed items",
	}
	total := m.statusItemsTotal(kind, folder.ID)
	m.task = &itemsState{
		kind:      kind,
		title:     titles[kind],
		folderIDs: []string{folder.ID},
		page:      1,
		perPage:   max(5, m.height-11),
		loading:   true,
		requestID: 1,
		total:     total,
		totals:    map[string]int{folder.ID: total},
	}
	return m, m.loadItemsCmd()
}

func (m Model) openRemoteItems() (Model, tea.Cmd) {
	device, ok := m.selectedDevice()
	if !ok || device.DeviceID == m.snapshot.System.MyID {
		return m, nil
	}
	var folderIDs []string
	for _, folder := range m.snapshot.Config.Folders {
		for _, member := range folder.Devices {
			if member.DeviceID == device.DeviceID {
				folderIDs = append(folderIDs, folder.ID)
				break
			}
		}
	}
	if len(folderIDs) == 0 {
		m.feedback = footerNote{text: "No folders are shared with this device", role: roleWarning}
		return m, nil
	}
	m.beginViewContext()
	m.task = &itemsState{
		kind:      syncthing.ItemsRemoteNeeded,
		title:     "Remote needed items",
		folderIDs: folderIDs,
		deviceID:  device.DeviceID,
		page:      1,
		perPage:   max(5, m.height-11),
		loading:   true,
		requestID: 1,
		totals:    make(map[string]int),
	}
	for _, folderID := range folderIDs {
		completion := m.snapshot.Completion[device.DeviceID][folderID]
		m.items().totals[folderID] = completion.NeedItems + completion.NeedDeletes
	}
	m.items().total = m.items().totals[folderIDs[0]]
	return m, m.loadItemsCmd()
}

func (m Model) loadItemsCmd() tea.Cmd {
	state := *m.items()
	folderID := state.folderIDs[state.folderIndex]
	ctx := m.currentViewContext()
	return func() tea.Msg {
		page, err := m.client.FolderItems(ctx, state.kind, folderID,
			state.deviceID, state.page, state.perPage)
		return itemsMsg{m.generation, state.requestID, page, err}
	}
}

// statusItemsTotal is the folder status's count of the listed kind of items.
func (m Model) statusItemsTotal(kind syncthing.ItemKind, folderID string) int {
	status := m.snapshot.FolderStatus[folderID]
	switch kind {
	case syncthing.ItemsNeeded:
		return status.NeedTotalItems
	case syncthing.ItemsFailed:
		return max(status.Errors, status.PullErrors)
	case syncthing.ItemsLocalChanges:
		return status.ReceiveOnlyTotalItems
	}
	return 0
}

func (m Model) updateItems(msg itemsMsg) (Model, tea.Cmd) {
	if m.items() == nil || msg.generation != m.generation ||
		msg.requestID != m.items().requestID {
		return m, nil
	}
	m.items().loading = false
	m.items().err = msg.err
	// For a paused folder Syncthing answers "no such folder".
	if folderID := m.items().folderIDs[m.items().folderIndex]; msg.err != nil && m.folderPaused(folderID) {
		m.items().err = errors.New("the folder is paused; Syncthing lists its items again once it is resumed")
	}
	if msg.err == nil {
		m.items().items = msg.page.Items(m.items().kind)
		state := m.items()
		folderID := state.folderIDs[state.folderIndex]
		total := msg.page.Total
		if total == 0 {
			// The needed items carry no count: take what the pages showed and
			// what the folder's current status says, not the count at opening.
			seen := (state.page-1)*state.perPage + len(state.items)
			known := m.statusItemsTotal(state.kind, folderID)
			if state.kind == syncthing.ItemsRemoteNeeded {
				known = state.totals[folderID] // from the device's completion
			}
			total = max(seen, known)
		}
		state.total, state.totals[folderID] = total, total
		if m.items().selected >= len(m.items().items) {
			m.items().selected = max(0, len(m.items().items)-1)
		}
	}
	return m, nil
}

func (m Model) updateItemsKey(message tea.KeyPressMsg) (Model, tea.Cmd) {
	switch message.String() {
	case "esc":
		m.closeViewContext()
		m.task = nil
	case "up", "k":
		m.items().selected = wrapIndex(m.items().selected-1, len(m.items().items))
	case "down", "j":
		m.items().selected = wrapIndex(m.items().selected+1, len(m.items().items))
	case "left", "h", "pgup":
		if m.items().page > 1 && !m.items().loading {
			m.items().page--
			return m.reloadItems()
		}
	case "right", "l", "pgdown":
		if !m.items().loading && (m.items().total == 0 || len(m.items().items) >= m.items().perPage ||
			m.items().page*m.items().perPage < m.items().total) {
			m.items().page++
			return m.reloadItems()
		}
	case "[":
		return m.switchItemsFolder(-1)
	case "]":
		return m.switchItemsFolder(1)
	case "r":
		if !m.items().loading {
			return m.reloadItems()
		}
	case "p":
		return m.prioritizeItem()
	}
	return m, nil
}

func (m Model) switchItemsFolder(delta int) (Model, tea.Cmd) {
	state := m.items()
	if len(state.folderIDs) <= 1 || state.loading {
		return m, nil
	}
	state.folderIndex = wrapIndex(state.folderIndex+delta, len(state.folderIDs))
	state.page = 1
	state.total = state.totals[state.folderIDs[state.folderIndex]]
	return m.reloadItems()
}

func (m Model) reloadItems() (Model, tea.Cmd) {
	m.items().loading = true
	m.items().requestID++
	return m, m.loadItemsCmd()
}

func (m Model) prioritizeItem() (Model, tea.Cmd) {
	if m.items().kind != syncthing.ItemsNeeded || m.items().loading ||
		len(m.items().items) == 0 {
		return m, nil
	}
	item := m.items().items[m.items().selected]
	if item.Category != "queued" {
		return m, nil
	}
	state := *m.items()
	state.requestID++
	m.items().loading = true
	m.items().requestID = state.requestID
	folderID := state.folderIDs[state.folderIndex]
	ctx := m.currentViewContext()
	return m, func() tea.Msg {
		page, err := m.client.Prioritize(ctx, folderID, item.Name,
			state.page, state.perPage)
		return itemsMsg{m.generation, state.requestID, page, err}
	}
}

func (m Model) itemsView() string {
	state := m.items()
	folderID := state.folderIDs[state.folderIndex]
	lines := []string{
		m.styles.selected.Render(state.title) + " - " + sanitize(folderID),
		fmt.Sprintf("Page %d | %d total", state.page, state.total),
		"",
	}
	if state.loading {
		lines = append(lines, "Loading items...")
	} else if state.err != nil {
		lines = append(lines, m.styles.danger.Render(sanitize(state.err.Error())))
	} else if len(state.items) == 0 {
		lines = append(lines, "No items")
	} else {
		for index, item := range state.items {
			marker := "  "
			if index == state.selected {
				marker = "> "
			}
			name := item.Name
			if name == "" {
				name = item.Path
			}
			detail := formatBytes(item.Size)
			if item.Deleted {
				detail = "deleted" // its size is 0 B, like an empty file's
			}
			if item.Error != "" {
				detail = item.Error
			}
			if item.Category != "" {
				detail = item.Category + " | " + detail
			}
			if progress, ok := m.downloadProgress[folderID][item.Name]; ok && progress.BytesTotal > 0 {
				detail = fmt.Sprintf("%d%% | %s/%s", 100*progress.BytesDone/progress.BytesTotal,
					formatBytes(progress.BytesDone), formatBytes(progress.BytesTotal))
			}
			line := marker + truncate(sanitize(name), max(20, m.width/2)) + "  " +
				truncate(sanitize(detail), max(12, m.width/3))
			if index == state.selected {
				line = m.styles.selected.Render(line)
			}
			lines = append(lines, line)
		}
	}
	help := "j/k select  h/l page  r refresh  Esc close"
	if state.kind == syncthing.ItemsNeeded {
		help = "j/k select  p prioritize queued  h/l page  r refresh  Esc close"
	}
	if len(state.folderIDs) > 1 {
		help += "  [/] folder"
	}
	return strings.Join(append(lines, "", m.styles.muted.Render(help)), "\n")
}

func (m Model) folderPaused(folderID string) bool {
	for _, folder := range m.snapshot.Config.Folders {
		if folder.ID == folderID {
			return folder.Paused
		}
	}
	return false
}
