// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"slices"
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
	m.task = &itemsState{
		kind:      kind,
		title:     titles[kind],
		folderIDs: []string{folder.ID},
		page:      1,
		perPage:   max(5, m.rows()-11),
		loading:   true,
		requestID: m.nextRequestID(),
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
		title:     "Out of sync items on " + deviceName(device, false),
		folderIDs: folderIDs,
		deviceID:  device.DeviceID,
		page:      1,
		perPage:   max(5, m.rows()-11),
		loading:   true,
		requestID: m.nextRequestID(),
	}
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

func (m Model) updateItems(msg itemsMsg) (Model, tea.Cmd) {
	if m.items() == nil || msg.generation != m.generation ||
		msg.requestID != m.items().requestID {
		return m, nil
	}
	m.items().loading = false
	m.items().err = msg.err
	if msg.err == nil {
		m.items().items = msg.page.Items(m.items().kind)
		if m.items().selected >= len(m.items().items) {
			m.items().selected = max(0, len(m.items().items)-1)
		}
	}
	return m, nil
}

func (m Model) updateItemsKey(message tea.KeyPressMsg) (Model, tea.Cmd) {
	switch message.String() {
	case "esc":
		m.closeOverlay()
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
		// A full page may have another one after it; Syncthing sends no total.
		if !m.items().loading && len(m.items().items) >= m.items().perPage {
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
	return m.reloadItems()
}

func (m Model) reloadItems() (Model, tea.Cmd) {
	m.items().loading = true
	m.items().requestID = m.nextRequestID()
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
	m.items().loading = true
	m.items().requestID = m.nextRequestID()
	state := *m.items()
	folderID := state.folderIDs[state.folderIndex]
	ctx := m.currentViewContext()
	return m, func() tea.Msg {
		page, err := m.client.Prioritize(ctx, folderID, item.Name,
			state.page, state.perPage)
		return itemsMsg{m.generation, state.requestID, page, err}
	}
}

// itemsTotal is the count in the current status, as the item lists carry none.
func (m Model) itemsTotal(state *itemsState, folderID string) int {
	status := m.snapshot.FolderStatus[folderID]
	switch state.kind {
	case syncthing.ItemsNeeded:
		return status.NeedTotalItems
	case syncthing.ItemsFailed:
		return max(status.Errors, status.PullErrors)
	case syncthing.ItemsLocalChanges:
		return status.ReceiveOnlyTotalItems
	}
	completion := m.snapshot.Completion[state.deviceID][folderID]
	return completion.NeedItems + completion.NeedDeletes
}

// itemStatus says what is with a listed item, in the words that all Syncshell
// programs share. Whether a needed item has an older version here is
// not known: Syncthing may run on another computer.
func (m Model) itemStatus(kind syncthing.ItemKind, folderID string, item syncthing.FileItem) resourceStatus {
	switch kind {
	case syncthing.ItemsFailed:
		if syncthing.WaitsForDevice(item.Error) {
			return resourceStatus{role: roleWarning}
		}
		return resourceStatus{role: roleDanger}
	case syncthing.ItemsLocalChanges:
		encrypted := slices.ContainsFunc(m.snapshot.Config.Folders, func(folder syncthing.Folder) bool {
			return folder.ID == folderID && folder.Type == "receiveencrypted"
		})
		switch {
		case encrypted:
			return resourceStatus{"Unexpected Item", roleWarning}
		case item.Deleted:
			return resourceStatus{"Locally Deleted", roleWarning}
		}
		return resourceStatus{"Locally Changed", roleWarning}
	case syncthing.ItemsNeeded:
		switch {
		case item.Category == "progress":
			return resourceStatus{"Syncing", roleWarning}
		case item.Category == "queued":
			return resourceStatus{"Queued", roleWarning}
		case item.Deleted:
			return resourceStatus{"Deleted Elsewhere", roleWarning}
		}
		return resourceStatus{"Out of Sync", roleWarning}
	}
	if item.Deleted {
		return resourceStatus{"Deleted", roleMuted}
	}
	return resourceStatus{role: roleMuted}
}

func (m Model) itemsView() string {
	state := m.items()
	folderID := state.folderIDs[state.folderIndex]
	lines := []string{
		m.styles.selected.Render(sanitize(state.title)) + " - " + sanitize(folderID),
		fmt.Sprintf("Page %d | %d total", state.page, m.itemsTotal(state, folderID)),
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
			status := m.itemStatus(state.kind, folderID, item)
			detail := formatBytes(item.Size)
			if item.Deleted {
				detail = "" // its size is 0 B, like an empty file's
			}
			if item.Error != "" {
				detail = item.Error
			}
			if progress, ok := m.downloadProgress[folderID][item.Name]; ok && progress.BytesTotal > 0 {
				detail = fmt.Sprintf("%d%% | %s/%s", 100*progress.BytesDone/progress.BytesTotal,
					formatBytes(progress.BytesDone), formatBytes(progress.BytesTotal))
			}
			name = marker + truncate(sanitize(name), max(20, m.width/2)) + "  "
			if detail != "" && status.label != "" {
				detail = " | " + detail
			}
			detail = truncate(sanitize(status.label+detail), max(12, m.width/3))
			if index == state.selected {
				lines = append(lines, m.styles.selected.Render(name+detail))
				continue
			}
			// Only an error is colored as a whole; it has no word before it.
			word, rest := detail, ""
			if status.label != "" && strings.HasPrefix(detail, status.label) {
				word, rest = status.label, detail[len(status.label):]
			}
			lines = append(lines, name+m.roleStyle(status.role).Render(word)+rest)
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
