// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type focusRegion uint8

const (
	focusTabs focusRegion = iota
	focusSelector
	focusMaster
	focusDetail
)

type masterRow struct {
	id    string
	text  string
	plain string
}

func (m Model) overviewView(layout screenLayout) string {
	master := m.overviewMasterView(layout.masterWidth, layout.bodyHeight)
	detail := m.overviewDetailView(layout.detailWidth, layout.bodyHeight)
	if layout.mode == layoutWide {
		return joinPanes(m.styles, master, detail, layout)
	}
	if m.region == focusDetail {
		return fillBlock(detail, layout.width, layout.bodyHeight)
	}
	return fillBlock(master, layout.width, layout.bodyHeight)
}

func (m Model) overviewMasterView(width, height int) string {
	selector := segmented(m.styles, "View", []string{"Folders", "Devices"},
		m.overviewCountLabels(), m.focus, m.region == focusSelector)
	filter := ""
	if m.overviewFilter.Focused() || m.overviewFilter.Value() != "" {
		filter = m.styles.muted.Render("Filter: ") + m.overviewFilter.View()
	}
	rows := m.folderMasterRows(width)
	selected := m.folderID
	if m.focus == devicesFocus {
		rows = m.deviceMasterRows(width)
		selected = m.deviceID
	}
	visible := visibleMasterRows(rows, selected, max(1, height-2))
	lines := []string{fitCell(" "+selector, width), fitCell(" "+filter, width)}
	for _, row := range visible {
		line := row.text
		if row.id != "" && row.id == selected {
			selectedLine := " " + m.icons.glyph("selected") + " " +
				strings.TrimLeft(row.plain, " ")
			line = m.styles.selected.Render(fitCell(selectedLine, width))
		} else {
			line = fitCell(line, width)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func visibleMasterRows(rows []masterRow, selected string, limit int) []masterRow {
	if len(rows) <= limit {
		return rows
	}
	selectedIndex := 0
	for index, row := range rows {
		if row.id == selected {
			selectedIndex = index
			break
		}
	}
	visible, _ := visibleSlice(rows, selectedIndex, limit)
	return visible
}

func filteredCount(visible, total int, filtered bool) string {
	if filtered {
		return fmt.Sprintf("%d/%d", visible, total)
	}
	return fmt.Sprintf("%d", total)
}

func (m Model) overviewCountLabels() []string {
	filtered := m.overviewFilter.Value() != ""
	return []string{
		filteredCount(len(m.filteredFolders()), len(m.snapshot.Config.Folders), filtered),
		filteredCount(len(m.filteredDevices()), len(m.snapshot.Config.Devices), filtered),
	}
}

func (m Model) folderMasterRows(width int) []masterRow {
	folders := m.filteredFolders()
	var rows []masterRow
	group := "\x00"
	for _, folder := range folders {
		if folder.Group != group {
			group = folder.Group
			if group != "" {
				rows = append(rows, masterRow{text: m.styles.magenta.Render(
					" " + strings.ToUpper(sanitize(group)))})
			}
		}
		name := folderName(folder)
		state := m.folderStatus(folder)
		left := "   " + m.icon("folder") + " " + sanitize(name)
		plainLeft := "   " + m.icons.glyph("folder") + " " + sanitize(name)
		rows = append(rows, masterRow{
			id:    folder.ID,
			text:  masterStatusCell(left, m.styleResourceState(state), width),
			plain: masterStatusCell(plainLeft, strings.ToUpper(state.label), width),
		})
	}
	if len(folders) == 0 {
		rows = append(rows, masterRow{text: m.styles.muted.Render("  " + m.emptyListText("folders"))})
	}
	return rows
}

func (m Model) deviceMasterRows(width int) []masterRow {
	devices := m.filteredDevices()
	remoteHeading := false
	localShown := false
	group := "\x00"
	var rows []masterRow
	for _, device := range devices {
		local := device.DeviceID == m.snapshot.System.MyID
		if local {
			localShown = true
			rows = append(rows, masterRow{text: m.styles.success.Render(" THIS DEVICE")})
		} else if !remoteHeading {
			remoteHeading = true
			if localShown {
				rows = append(rows, masterRow{})
			}
			rows = append(rows, masterRow{text: m.styles.magenta.Render(" REMOTE DEVICES")})
		}
		if !local && device.Group != group {
			group = device.Group
			if group != "" {
				rows = append(rows, masterRow{text: m.styles.magenta.Render(
					" " + strings.ToUpper(sanitize(group)))})
			}
		}
		state := m.deviceStatus(device)
		iconName := m.deviceIconName(device)
		left := "   " + m.icon(iconName) + " " +
			sanitize(deviceName(device, local))
		plainLeft := "   " + m.icons.glyph(iconName) + " " +
			sanitize(deviceName(device, local))
		rows = append(rows, masterRow{
			id:    device.DeviceID,
			text:  masterStatusCell(left, m.styleResourceState(state), width),
			plain: masterStatusCell(plainLeft, strings.ToUpper(state.label), width),
		})
	}
	if len(devices) == 0 {
		rows = append(rows, masterRow{text: m.styles.muted.Render("  " + m.emptyListText("devices"))})
	}
	return rows
}

func masterStatusCell(left, right string, width int) string {
	return edgeCell(left, right+"  ", width)
}

func (m Model) overviewDetailView(width, height int) string {
	if m.focus == devicesFocus {
		return m.deviceDetailView(width, height)
	}
	return m.folderDetailView(width, height)
}

func orderedFolders(items []syncthing.Folder) []syncthing.Folder {
	result := slices.Clone(items)
	slices.SortStableFunc(result, func(left, right syncthing.Folder) int {
		return cmp.Or(
			cmp.Compare(left.Group, right.Group),
			cmp.Compare(folderName(left), folderName(right)),
		)
	})
	return result
}

func orderedDevices(items []syncthing.Device, localID string) []syncthing.Device {
	result := slices.Clone(items)
	slices.SortStableFunc(result, func(left, right syncthing.Device) int {
		leftLocal := left.DeviceID == localID
		rightLocal := right.DeviceID == localID
		switch {
		case leftLocal && !rightLocal:
			return -1
		case rightLocal && !leftLocal:
			return 1
		}
		return cmp.Or(
			cmp.Compare(left.Group, right.Group),
			cmp.Compare(deviceName(left, leftLocal), deviceName(right, rightLocal)),
		)
	})
	return result
}

// emptyListText tells an empty list from a filter that matches nothing.
func (m Model) emptyListText(noun string) string {
	if strings.TrimSpace(m.overviewFilter.Value()) != "" {
		return "No " + noun + " match the filter"
	}
	return "No configured " + noun
}

func (m Model) filteredFolders() []syncthing.Folder {
	items := orderedFolders(m.snapshot.Config.Folders)
	query := strings.ToLower(strings.TrimSpace(m.overviewFilter.Value()))
	if query == "" {
		return items
	}
	result := make([]syncthing.Folder, 0, len(items))
	for _, folder := range items {
		searchable := strings.Join([]string{
			folder.Label, folder.ID, folder.Group, folder.Path,
		}, " ")
		if strings.Contains(strings.ToLower(searchable), query) {
			result = append(result, folder)
		}
	}
	return result
}

func (m Model) filteredDevices() []syncthing.Device {
	items := orderedDevices(m.snapshot.Config.Devices, m.snapshot.System.MyID)
	query := strings.ToLower(strings.TrimSpace(m.overviewFilter.Value()))
	if query == "" {
		return items
	}
	result := make([]syncthing.Device, 0, len(items))
	for _, device := range items {
		searchable := strings.Join([]string{
			device.Name, device.DeviceID, device.Group,
			strings.Join(device.Addresses, " "),
		}, " ")
		if strings.Contains(strings.ToLower(searchable), query) {
			result = append(result, device)
		}
	}
	return result
}

func folderName(folder syncthing.Folder) string {
	return cmp.Or(folder.Label, folder.ID)
}

func deviceName(device syncthing.Device, local bool) string {
	if device.Name != "" {
		return device.Name
	}
	if local {
		return "This device"
	}
	return shortID(device.DeviceID)
}

func (m Model) styleResourceState(state resourceStatus) string {
	return m.roleStyle(state.role).Render(strings.ToUpper(state.label))
}

func (m Model) roleStyle(role statusRole) lipgloss.Style {
	switch role {
	case roleSuccess:
		return m.styles.success
	case roleWarning:
		return m.styles.warning
	case roleDanger:
		return m.styles.danger
	default:
		return m.styles.muted
	}
}

func (m Model) deviceStatus(device syncthing.Device) resourceStatus {
	if device.DeviceID == m.snapshot.System.MyID {
		return resourceStatus{"Local", roleSuccess}
	}
	if device.Paused {
		return resourceStatus{"Paused", roleWarning}
	}
	if m.snapshot.Connections.Connections == nil {
		return loadingStatus
	}
	connection := m.snapshot.Connections.Connections[device.DeviceID]
	if !connection.Connected {
		if deviceInactive(m.snapshot.DeviceStats[device.DeviceID].LastSeen) {
			return resourceStatus{"Disconnected (Inactive)", roleMuted}
		}
		return resourceStatus{"Disconnected", roleMuted}
	}
	if m.snapshot.Completion == nil {
		return loadingStatus
	}
	completion, _, _ := deviceCompletion(m.snapshot.Completion[device.DeviceID])
	if completion < 100 {
		return resourceStatus{fmt.Sprintf("Syncing %.0f%%", completion), roleWarning}
	}
	return resourceStatus{"Up to Date", roleSuccess}
}

func (m Model) deviceIconName(device syncthing.Device) string {
	if device.DeviceID == m.snapshot.System.MyID {
		return "house"
	}
	connection := m.snapshot.Connections.Connections[device.DeviceID]
	if !connection.Connected {
		return "remote"
	}
	kind := strings.ToLower(connection.Type)
	if strings.HasPrefix(kind, "relay") {
		return "relay"
	}
	if connection.IsLocal {
		return "lan"
	}
	if strings.HasPrefix(kind, "tcp") || strings.HasPrefix(kind, "quic") {
		return "internet"
	}
	return "remote"
}
