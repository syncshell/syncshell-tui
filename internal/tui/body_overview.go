// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

type focusRegion uint8

const (
	focusMaster focusRegion = iota
	focusDetail
)

// overviewViews are in the order of filesFocus, foldersFocus and devicesFocus.
var overviewViews = []string{"Files", "Folders", "Devices"}

// viewsWidth is what the row of the views needs with everything in it. A filter
// does not count, and the files take their longest number, or the list would
// grow and shrink all the time.
func (m Model) viewsWidth() int {
	counts := []string{"999k", strconv.Itoa(len(m.snapshot.Config.Folders)), strconv.Itoa(len(m.snapshot.Config.Devices))}
	return ansi.StringWidth(segmented(m.styles, "View: ", overviewViews, counts, foldersFocus)) + 2
}

// viewsFor is the label and the counts that fit beside the names of the views
// when a filter makes the counts longer: a view that is cut off cannot be found.
func (m Model) viewsFor(width int) (string, []string) {
	counts := m.overviewCountLabels()
	for _, label := range []string{"View: ", ""} {
		if ansi.StringWidth(segmented(m.styles, label, overviewViews, counts, foldersFocus))+2 <= width {
			return label, counts
		}
	}
	return "", make([]string, len(overviewViews))
}

type masterRow struct {
	id   string
	text string
}

// The overview starts with one row for the views and a rule below it, on both
// sides. A filter takes one more row of the list while it is used.
const overviewHeadRows = 2

func (m Model) overviewView(layout screenLayout) string {
	return m.masterDetail(layout,
		m.overviewMasterView(layout.masterWidth, layout.bodyHeight),
		m.overviewDetailView(layout.detailWidth), overviewHeadRows-1)
}

// overviewFilterView is empty while nothing is filtered.
func (m Model) overviewFilterView() string {
	label, input := "Filter: ", m.overviewFilter
	if m.focus == filesFocus {
		label, input = "Search: ", m.files.search
	}
	if !input.Focused() && input.Value() == "" {
		return ""
	}
	return m.styles.muted.Render(label) + input.View()
}

func (m Model) overviewListRows() int {
	if m.overviewFilterView() != "" {
		return overviewHeadRows + 1
	}
	return overviewHeadRows
}

func (m Model) overviewMasterView(width, height int) string {
	view := m.focus
	if m.region == focusDetail {
		view = detailsView
	}
	label, counts := m.viewsFor(width)
	selector := segmented(m.styles, label, overviewViews, counts, view)
	lines := []string{fitCell(" "+selector, width), divider(m.styles, width)}
	if filter := m.overviewFilterView(); filter != "" {
		lines = append(lines, fitCell(" "+filter, width))
	}
	limit := max(1, height-len(lines))
	if m.focus == filesFocus {
		return strings.Join(append(lines, m.filesMasterRows(width, limit)...), "\n")
	}
	rows := m.folderMasterRows(width)
	selected := m.folderID
	if m.focus == devicesFocus {
		rows = m.deviceMasterRows(width)
		selected = m.deviceID
	}
	for _, row := range visibleMasterRows(rows, selected, limit) {
		line := fitCell(row.text, width)
		if row.id != "" && row.id == selected {
			line = m.selectedRow(row.text, width)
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

// fileCount is how many files are on this computer, empty until it is known.
func (m Model) fileCount() string {
	if m.snapshot.FolderStatus == nil {
		return ""
	}
	files, _ := m.localTotal()
	return shortCount(files)
}

func (m Model) overviewCountLabels() []string {
	filtered := m.overviewFilter.Value() != ""
	return []string{
		m.fileCount(),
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
		rows = append(rows, masterRow{
			id:   folder.ID,
			text: masterStatusCell(left, m.styleResourceState(state), width),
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
	noteWidth := m.deviceNoteWidth()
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
		left := m.deviceRowName(device)
		word, note := stateNote(state)
		right := m.styleResourceState(word)
		if note != "" {
			right += " " + m.styleResourceState(resourceStatus{note, state.role})
		} else {
			right += strings.Repeat(" ", noteWidth)
		}
		rows = append(rows, masterRow{id: device.DeviceID, text: masterStatusCell(left, right, width)})
	}
	if len(devices) == 0 {
		rows = append(rows, masterRow{text: m.styles.muted.Render("  " + m.emptyListText("devices"))})
	}
	return rows
}

func (m Model) deviceRowName(device syncthing.Device) string {
	return "   " + m.icon(m.deviceIconName(device)) + " " +
		sanitize(deviceName(device, device.DeviceID == m.snapshot.System.MyID))
}

// deviceNoteWidth is the column for the notes, if any device has one.
func (m Model) deviceNoteWidth() int {
	width := 0
	for _, device := range m.snapshot.Config.Devices {
		if _, note := stateNote(m.deviceStatus(device)); note != "" {
			width = max(width, len(note)+1)
		}
	}
	return width
}

// deviceListWidth is what names and states need side by side. It takes the
// longest state for granted, or the list would change with every progress.
func (m Model) deviceListWidth() int {
	name := 0
	for _, device := range m.snapshot.Config.Devices {
		name = max(name, ansi.StringWidth(m.deviceRowName(device)))
	}
	return name + len(" Disconnected") + m.deviceNoteWidth() + 2
}

// stateNote takes "(Inactive)" off a state: it gets a column of its own, so that
// the states before it stand in line.
func stateNote(state resourceStatus) (resourceStatus, string) {
	word, note, found := strings.Cut(state.label, " (")
	if !found {
		return state, ""
	}
	return resourceStatus{word, state.role}, "(" + note
}

func masterStatusCell(left, right string, width int) string {
	return edgeCell(left, right+"  ", width)
}

func (m Model) overviewDetailView(width int) string {
	details := ""
	switch m.focus {
	case devicesFocus:
		details = m.deviceDetailView(width)
	case filesFocus:
		details = m.fileDetailView(width)
	default:
		details = m.folderDetailView(width)
	}
	return " " + bracketed(m.styles, "Details", m.region == focusDetail) + "\n" + divider(m.styles, width) + "\n" + details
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
	return m.roleStyle(m.knownRole(state.role)).Render(strings.ToUpper(state.label))
}

// knownRole takes the color from states that may be over: they are from before
// the connection was lost.
func (m Model) knownRole(role statusRole) statusRole {
	if m.link != linkOnline {
		return roleMuted
	}
	return role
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
		if folders, _ := m.paused(); folders > 0 && folders == len(m.snapshot.Config.Folders) {
			return resourceStatus{"Paused", roleWarning}
		}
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

func (m *Model) moveSelection(delta int) {
	if m.activeTab != overviewTab {
		return
	}
	if m.focus == foldersFocus {
		m.folderID = moveSelected(m.filteredFolders(), m.folderID, delta, folderIdentity)
		m.files.chosen = fileKey{folder: m.folderID}
		return
	}
	m.deviceID = moveSelected(m.filteredDevices(), m.deviceID, delta, deviceIdentity)
}

func (m *Model) keepSelections() {
	m.folderID = moveSelected(m.filteredFolders(), m.folderID, 0, folderIdentity)
	m.deviceID = moveSelected(m.filteredDevices(), m.deviceID, 0, deviceIdentity)
	if _, ok := m.folderByID(m.files.chosen.folder); !ok {
		m.files.chosen = fileKey{folder: m.folderID}
	}
}

func folderIdentity(folder syncthing.Folder) string { return folder.ID }

func deviceIdentity(device syncthing.Device) string { return device.DeviceID }

func (m Model) selectedFolder() (syncthing.Folder, bool) {
	index := slices.IndexFunc(m.snapshot.Config.Folders, func(folder syncthing.Folder) bool {
		return folder.ID == m.folderID
	})
	if index < 0 {
		return syncthing.Folder{}, false
	}
	return m.snapshot.Config.Folders[index], true
}

func (m Model) selectedDevice() (syncthing.Device, bool) {
	index := slices.IndexFunc(m.snapshot.Config.Devices, func(device syncthing.Device) bool {
		return device.DeviceID == m.deviceID
	})
	if index < 0 {
		return syncthing.Device{}, false
	}
	return m.snapshot.Config.Devices[index], true
}
