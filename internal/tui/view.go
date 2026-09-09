// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

var (
	accentStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true)
	dimStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true)
	warningStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	selectedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true)
)

// View renders the current terminal state.
func (m Model) View() tea.View {
	content := m.header() + "\n" + m.tabs() + "\n\n"
	if m.editor != nil {
		content += m.editorView()
	} else if m.items != nil {
		content += m.itemsView()
	} else if m.versions != nil {
		content += m.versionsView()
	} else if m.viewer != nil {
		content += m.viewerView()
	} else if m.support != nil {
		content += m.supportView()
	} else if m.ignored != nil {
		content += m.ignoredView()
	} else if m.confirm != nil {
		content += m.confirmView()
	} else if m.menu != nil {
		content += m.menuView()
	} else if m.help {
		content += m.helpView()
	} else {
		switch m.activeTab {
		case overviewTab:
			content += m.overviewView()
		case conflictsTab:
			content += m.conflictsView()
		case notificationsTab:
			content += m.notificationsView()
		}
	}
	content += "\n\n" + m.footer()
	view := tea.NewView(fitLines(content, m.width, m.height))
	view.AltScreen = true
	return view
}

func (m Model) header() string {
	endpoint := sanitize(m.client.Endpoint())
	if m.snapshot.System.MyID != "" {
		endpoint += "  " + shortID(m.snapshot.System.MyID)
	}
	state := "Connecting"
	stateStyle := dimStyle
	if m.shutdownComplete {
		state = "Shutdown complete | stale data"
		stateStyle = accentStyle
	} else if m.reconnectRequired {
		state = "Reconnect required | stale data"
		stateStyle = warningStyle
	} else if m.online {
		state = "Connected"
		stateStyle = accentStyle
	} else if m.stale {
		state = "Disconnected | stale data"
		stateStyle = warningStyle
	} else if m.err != nil {
		state = "Disconnected"
		stateStyle = errorStyle
	}
	updated := ""
	if !m.updatedAt.IsZero() {
		updated = " | Updated " + relativeTime(m.updatedAt)
	}
	return accentStyle.Render("Syncshell") + "  " + endpoint +
		strings.Repeat(" ", max(1, m.width-lipgloss.Width(endpoint)-
			lipgloss.Width(state)-lipgloss.Width(updated)-13)) +
		stateStyle.Render(state) + dimStyle.Render(updated)
}

func (m Model) tabs() string {
	labels := []string{"Overview", "Resolve sync conflicts", "Notifications"}
	notices := m.notices()
	if len(notices) > 0 {
		indicator := "i"
		for _, item := range notices {
			if item.severity == "danger" {
				indicator = "!!"
				break
			}
			if item.severity == "warning" {
				indicator = "!"
			}
		}
		labels[2] += fmt.Sprintf(" [%d %s]", len(notices), indicator)
	}
	for index := range labels {
		if index == m.activeTab {
			labels[index] = selectedStyle.Render("[" + labels[index] + "]")
		} else {
			labels[index] = dimStyle.Render(labels[index])
		}
	}
	return strings.Join(labels, "  ")
}

func (m Model) overviewView() string {
	if m.loading && m.updatedAt.IsZero() {
		return "Loading folders and devices..."
	}
	if m.updatedAt.IsZero() && m.err != nil {
		return errorStyle.Render("Connection failed: ") + sanitize(m.err.Error()) +
			"\n\nCheck the target, credential file, and expected device identity."
	}
	if m.width < 100 {
		if m.focus == devicesFocus {
			return m.deviceList() + "\n\n" + m.deviceDetails()
		}
		return m.folderList() + "\n\n" + m.folderDetails()
	}
	columnWidth := max(32, (m.width-3)/2)
	lists := lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(columnWidth).Render(m.folderList()),
		"   ",
		lipgloss.NewStyle().Width(columnWidth).Render(m.deviceList()),
	)
	details := m.folderDetails()
	if m.focus == devicesFocus {
		details = m.deviceDetails()
	}
	return lists + "\n\n" + details
}

func (m Model) folderList() string {
	title := "Folders"
	if m.focus == foldersFocus {
		title = selectedStyle.Render(title)
	}
	lines := []string{title}
	if len(m.snapshot.Config.Folders) == 0 {
		return title + "\n  No configured folders"
	}
	selected := 0
	for index, folder := range m.snapshot.Config.Folders {
		if folder.ID == m.folderID {
			selected = index
		}
	}
	limit := max(3, m.height/3)
	if m.width < 100 {
		limit = max(3, m.height-18)
	}
	folders, start := visibleSlice(m.snapshot.Config.Folders, selected, limit)
	if start > 0 {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	for _, folder := range folders {
		marker := "  "
		if folder.ID == m.folderID {
			marker = "> "
		}
		name := folder.Label
		if name == "" {
			name = folder.ID
		}
		line := fmt.Sprintf("%s%-24s %s", marker, truncate(sanitize(name), 24),
			folderState(folder, m.snapshot.FolderStatus[folder.ID]))
		if folder.ID == m.folderID && m.focus == foldersFocus {
			line = selectedStyle.Render(line)
		}
		lines = append(lines, line)
	}
	if start+len(folders) < len(m.snapshot.Config.Folders) {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	return strings.Join(lines, "\n")
}

func (m Model) deviceList() string {
	title := "Devices"
	if m.focus == devicesFocus {
		title = selectedStyle.Render(title)
	}
	lines := []string{title}
	if len(m.snapshot.Config.Devices) == 0 {
		return title + "\n  No configured devices"
	}
	selected := 0
	for index, device := range m.snapshot.Config.Devices {
		if device.DeviceID == m.deviceID {
			selected = index
		}
	}
	limit := max(3, m.height/3)
	if m.width < 100 {
		limit = max(3, m.height-21)
	}
	devices, start := visibleSlice(m.snapshot.Config.Devices, selected, limit)
	if start > 0 {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	for _, device := range devices {
		marker := "  "
		if device.DeviceID == m.deviceID {
			marker = "> "
		}
		name := device.Name
		if device.DeviceID == m.snapshot.System.MyID {
			name = "This device"
		} else if name == "" {
			name = shortID(device.DeviceID)
		}
		state := "Disconnected"
		if device.DeviceID == m.snapshot.System.MyID {
			state = fmt.Sprintf("Down %s/s | Up %s/s",
				formatBytes(m.snapshot.Rates.Download), formatBytes(m.snapshot.Rates.Upload))
		} else if device.Paused {
			state = "Paused"
		} else if m.snapshot.Connections.Connections[device.DeviceID].Connected {
			completion, _, _ := deviceCompletion(m.snapshot.Completion[device.DeviceID])
			if completion < 100 {
				state = fmt.Sprintf("Syncing %.0f%%", completion)
			} else {
				state = "Up to Date"
			}
		} else if deviceInactive(m.snapshot.DeviceStats[device.DeviceID].LastSeen) {
			state = "Disconnected (Inactive)"
		}
		line := fmt.Sprintf("%s%-24s %s", marker, truncate(sanitize(name), 24), state)
		if device.DeviceID == m.deviceID && m.focus == devicesFocus {
			line = selectedStyle.Render(line)
		}
		lines = append(lines, line)
	}
	if start+len(devices) < len(m.snapshot.Config.Devices) {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	return strings.Join(lines, "\n")
}

func (m Model) folderDetails() string {
	folder, ok := m.selectedFolder()
	if !ok {
		return "Select a folder to see details"
	}
	status := m.snapshot.FolderStatus[folder.ID]
	name := folder.Label
	if name == "" {
		name = folder.ID
	}
	lastScan := "Unknown"
	if value := m.snapshot.FolderStats[folder.ID].LastScan; !value.IsZero() {
		lastScan = value.Local().Format("2006-01-02 15:04:05")
	}
	return strings.Join([]string{
		selectedStyle.Render(sanitize(name)) + " / Current activity",
		fmt.Sprintf("  Global state   %d files, %d directories | %s | %s",
			status.GlobalFiles, status.GlobalDirectories, formatBytes(status.GlobalBytes), folderState(folder, status)),
		fmt.Sprintf("  Local state    %d files, %d directories | %s",
			status.LocalFiles, status.LocalDirectories, formatBytes(status.LocalBytes)),
		fmt.Sprintf("  Pending        %d items | %s", status.NeedTotalItems, formatBytes(status.NeedBytes)),
		"  Last scan      " + lastScan,
		"  Path           " + sanitize(folder.Path),
		"  Folder ID      " + sanitize(folder.ID),
		fmt.Sprintf("  Shared with    %d devices", m.remoteMemberCount(folder)),
	}, "\n")
}

func (m Model) remoteMemberCount(folder syncthing.Folder) int {
	count := 0
	for _, member := range folder.Devices {
		if member.DeviceID != m.snapshot.System.MyID {
			count++
		}
	}
	return count
}

func (m Model) deviceDetails() string {
	device, ok := m.selectedDevice()
	if !ok {
		return "Select a device to see details"
	}
	name := device.Name
	if device.DeviceID == m.snapshot.System.MyID {
		name = "This device"
	} else if name == "" {
		name = device.DeviceID
	}
	connection := m.snapshot.Connections.Connections[device.DeviceID]
	state := "Disconnected"
	if device.DeviceID == m.snapshot.System.MyID {
		state = "Local"
	} else if device.Paused {
		state = "Paused"
	} else if connection.Connected {
		state = "Connected"
	}
	completion, needItems, needBytes := deviceCompletion(m.snapshot.Completion[device.DeviceID])
	rates := m.snapshot.ConnectionRates[device.DeviceID]
	lastSeen := formatTimestamp(m.snapshot.DeviceStats[device.DeviceID].LastSeen)
	configured := strings.Join(device.Addresses, ", ")
	discovered := strings.Join(m.snapshot.Discovery[device.DeviceID].Addresses, ", ")
	trust := "trusted"
	if device.Untrusted {
		trust = "untrusted"
	}
	shared := m.sharedFolderNames(device.DeviceID)
	lines := []string{
		selectedStyle.Render(sanitize(name)) + " / Current activity",
		"  State          " + state,
		"  Device ID      " + sanitize(device.DeviceID),
		"  Trust          " + trust,
	}
	if configured != "" {
		lines = append(lines, "  Configured     "+sanitize(configured))
	}
	if discovered != "" {
		lines = append(lines, "  Discovered     "+sanitize(discovered))
	}
	if connection.Address != "" {
		lines = append(lines, "  Address        "+sanitize(connection.Address))
	}
	if connection.Type != "" {
		lines = append(lines, "  Connection     "+sanitize(connection.Type))
	}
	if connection.ClientVersion != "" {
		lines = append(lines, "  Client         "+sanitize(connection.ClientVersion))
	}
	if len(shared) > 0 {
		lines = append(lines, "  Shared folders "+sanitize(strings.Join(shared, ", ")))
	}
	lines = append(lines,
		fmt.Sprintf("  Transferred    down %s | up %s",
			formatBytes(connection.InBytesTotal), formatBytes(connection.OutBytesTotal)),
		fmt.Sprintf("  Current rate   down %s/s | up %s/s",
			formatBytes(rates.Download), formatBytes(rates.Upload)),
		fmt.Sprintf("  Completion     %.1f%% | %d items | %s needed",
			completion, needItems, formatBytes(needBytes)),
		"  Last seen      "+lastSeen,
	)
	return strings.Join(lines, "\n")
}

func (m Model) sharedFolderNames(deviceID string) []string {
	var names []string
	for _, folder := range m.snapshot.Config.Folders {
		for _, member := range folder.Devices {
			if member.DeviceID == deviceID {
				name := folder.Label
				if name == "" {
					name = folder.ID
				}
				names = append(names, name)
				break
			}
		}
	}
	return names
}

func (m Model) conflictsView() string {
	filter := m.conflicts.filter.View()
	if !m.conflicts.filter.Focused() && m.conflicts.filter.Value() == "" {
		filter = dimStyle.Render("press / to filter")
	}
	lines := []string{"Filter: " + filter}
	if m.conflicts.loading {
		lines = append(lines, "", "Loading conflict index...")
	} else if len(m.filteredConflicts()) == 0 {
		message := "No sync conflicts found"
		if !m.conflicts.loaded {
			message = "Conflict index has not been loaded"
		} else if m.conflicts.filter.Value() != "" {
			message = "No conflicts match the filter"
		}
		lines = append(lines, "", message)
	} else {
		lines = append(lines, "", "Folder              Original                       Current   Copies")
		groups := m.filteredConflicts()
		selected := 0
		for index, group := range groups {
			if group.ID == m.conflicts.selected {
				selected = index
			}
		}
		visible, start := visibleSlice(groups, selected, max(3, m.height/3))
		if start > 0 {
			lines = append(lines, dimStyle.Render("  ..."))
		}
		for _, group := range visible {
			marker := "  "
			current := "Present"
			if group.Current == nil {
				current = "Missing"
			}
			if group.ID == m.conflicts.selected {
				marker = "> "
			}
			line := fmt.Sprintf("%s%-18s  %-29s  %-7s   %d", marker,
				truncate(sanitize(group.FolderName), 18),
				truncate(sanitize(group.Path), 29), current, len(group.Copies))
			if group.ID == m.conflicts.selected {
				line = selectedStyle.Render(line)
			}
			lines = append(lines, line)
		}
		if start+len(visible) < len(groups) {
			lines = append(lines, dimStyle.Render("  ..."))
		}
	}
	if group, ok := m.selectedConflict(); ok {
		lines = append(lines, "", selectedStyle.Render(sanitize(group.FolderName)+" / "+sanitize(group.Path)))
		if group.Current == nil {
			lines = append(lines, warningStyle.Render("  Original is missing from the latest index"))
		} else {
			lines = append(lines, fmt.Sprintf("  Current   %s | %s",
				formatBytes(group.Current.Bytes), formatTimestamp(group.Current.Modified)))
		}
		for _, copy := range group.Copies {
			availability := "remote index only"
			if copy.Available {
				availability = "available locally"
			}
			lines = append(lines, fmt.Sprintf("  Copy      %s | %s | %s",
				truncate(sanitize(copy.Name), 34), formatBytes(copy.Bytes), availability))
		}
	}
	if len(m.conflicts.errors) > 0 {
		lines = append(lines, "", warningStyle.Render("Partial discovery failures:"))
		for _, value := range m.conflicts.errors {
			lines = append(lines, "  "+sanitize(value))
		}
	}
	local := m.host.Reason
	if m.host.Restore {
		local = "restore available"
		if m.host.Open {
			local += "; open directory available"
		}
	}
	if local == "" {
		local = "verification pending"
	}
	lines = append(lines, "", "Local file actions: "+local)
	return strings.Join(lines, "\n")
}

func (m Model) notificationsView() string {
	notices := m.notices()
	if len(notices) == 0 {
		return "No actionable notifications"
	}
	lines := []string{"Severity  Notice"}
	selectedIndex := 0
	for index, item := range notices {
		if item.id == m.noticeID {
			selectedIndex = index
		}
	}
	visible, start := visibleSlice(notices, selectedIndex, max(3, m.height/3))
	if start > 0 {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	for _, item := range visible {
		marker := "  "
		if item.id == m.noticeID {
			marker = "> "
		}
		severity := strings.ToUpper(item.severity)
		line := fmt.Sprintf("%s%-8s  %s", marker, severity,
			truncate(sanitize(item.title), max(20, m.width-16)))
		if item.id == m.noticeID {
			line = selectedStyle.Render(line)
		} else if item.severity == "danger" {
			line = errorStyle.Render(line)
		} else if item.severity == "warning" {
			line = warningStyle.Render(line)
		}
		lines = append(lines, line)
	}
	if start+len(visible) < len(notices) {
		lines = append(lines, dimStyle.Render("  ..."))
	}
	if selected, ok := m.selectedNotice(); ok {
		lines = append(lines, "", selectedStyle.Render(sanitize(selected.title)),
			"  "+sanitize(selected.detail))
		if selected.id == "errors" {
			for _, item := range m.snapshot.Errors {
				lines = append(lines, "  "+item.When.Local().Format(time.RFC3339)+"  "+
					truncate(sanitize(item.Message), max(20, m.width-24)))
			}
		}
		if len(selected.actions) > 0 {
			lines = append(lines, "  Actions: "+strings.Join(selected.actions, ", "))
		}
	}
	return strings.Join(lines, "\n")
}
