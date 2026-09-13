// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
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
		return joinPanes(master, detail, layout)
	}
	if m.region == focusDetail {
		return fillBlock(detail, layout.width, layout.bodyHeight)
	}
	return fillBlock(master, layout.width, layout.bodyHeight)
}

func (m Model) overviewMasterView(width, height int) string {
	selector := segmented("View", []string{"Folders", "Devices"},
		m.overviewCountLabels(), m.focus, m.region == focusSelector)
	filter := ""
	if m.overviewFilter.Focused() || m.overviewFilter.Value() != "" {
		filter = defaultStyles.muted.Render("Filter: ") + m.overviewFilter.View()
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
			line = selectedStyle.Render(fitCell(selectedLine, width))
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
				rows = append(rows, masterRow{text: defaultStyles.magenta.Render(
					" " + strings.ToUpper(sanitize(group)))})
			}
		}
		name := folderName(folder)
		state := folderState(folder, m.snapshot.FolderStatus[folder.ID])
		left := "   " + m.icon("folder") + " " + sanitize(name)
		plainLeft := "   " + m.icons.glyph("folder") + " " + sanitize(name)
		rows = append(rows, masterRow{
			id:    folder.ID,
			text:  masterStatusCell(left, styleResourceState(state), width),
			plain: masterStatusCell(plainLeft, strings.ToUpper(state), width),
		})
	}
	if len(folders) == 0 {
		rows = append(rows, masterRow{text: defaultStyles.muted.Render(
			"  No configured folders")})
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
			rows = append(rows, masterRow{text: defaultStyles.success.Render(" THIS DEVICE")})
		} else if !remoteHeading {
			remoteHeading = true
			if localShown {
				rows = append(rows, masterRow{})
			}
			rows = append(rows, masterRow{text: defaultStyles.magenta.Render(" REMOTE DEVICES")})
		}
		if !local && device.Group != group {
			group = device.Group
			if group != "" {
				rows = append(rows, masterRow{text: defaultStyles.magenta.Render(
					" " + strings.ToUpper(sanitize(group)))})
			}
		}
		state := m.deviceState(device)
		iconName := m.deviceIconName(device)
		left := "   " + m.icon(iconName) + " " +
			sanitize(deviceName(device, local))
		plainLeft := "   " + m.icons.glyph(iconName) + " " +
			sanitize(deviceName(device, local))
		rows = append(rows, masterRow{
			id:    device.DeviceID,
			text:  masterStatusCell(left, styleResourceState(state), width),
			plain: masterStatusCell(plainLeft, strings.ToUpper(state), width),
		})
	}
	if len(devices) == 0 {
		rows = append(rows, masterRow{text: defaultStyles.muted.Render(
			"  No configured devices")})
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
	result := append([]syncthing.Folder(nil), items...)
	sort.SliceStable(result, func(left, right int) bool {
		if result[left].Group != result[right].Group {
			return result[left].Group < result[right].Group
		}
		return folderName(result[left]) < folderName(result[right])
	})
	return result
}

func orderedDevices(items []syncthing.Device, localID string) []syncthing.Device {
	result := append([]syncthing.Device(nil), items...)
	sort.SliceStable(result, func(left, right int) bool {
		leftLocal := result[left].DeviceID == localID
		rightLocal := result[right].DeviceID == localID
		if leftLocal != rightLocal {
			return leftLocal
		}
		if result[left].Group != result[right].Group {
			return result[left].Group < result[right].Group
		}
		return deviceName(result[left], leftLocal) < deviceName(result[right], rightLocal)
	})
	return result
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
	if folder.Label != "" {
		return folder.Label
	}
	return folder.ID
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

func styleResourceState(state string) string {
	switch {
	case state == "Up to Date" || state == "Connected" || state == "Local":
		return defaultStyles.success.Render(strings.ToUpper(state))
	case strings.HasPrefix(state, "Syncing"):
		return defaultStyles.accent.Render(strings.ToUpper(state))
	case strings.Contains(state, "Error") || strings.Contains(state, "Failed"):
		return defaultStyles.danger.Render(strings.ToUpper(state))
	case strings.Contains(state, "Disconnected"):
		return defaultStyles.warning.Render(strings.ToUpper(state))
	default:
		return defaultStyles.muted.Render(strings.ToUpper(state))
	}
}

func (m Model) deviceState(device syncthing.Device) string {
	if device.DeviceID == m.snapshot.System.MyID {
		return "Local"
	}
	if device.Paused {
		return "Paused"
	}
	connection := m.snapshot.Connections.Connections[device.DeviceID]
	if !connection.Connected {
		if deviceInactive(m.snapshot.DeviceStats[device.DeviceID].LastSeen) {
			return "Disconnected (Inactive)"
		}
		return "Disconnected"
	}
	completion, _, _ := deviceCompletion(m.snapshot.Completion[device.DeviceID])
	if completion < 100 {
		return fmt.Sprintf("Syncing %.0f%%", completion)
	}
	return "Up to Date"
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
