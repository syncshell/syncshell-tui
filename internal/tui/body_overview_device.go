// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func (m Model) deviceDetailView(width int) string {
	device, ok := m.selectedDevice()
	if !ok {
		return m.styles.muted.Render(" Select a device to see details")
	}
	local := device.DeviceID == m.snapshot.System.MyID
	key := m.detailKey()
	nameStyle := m.styles.info
	if local {
		nameStyle = m.styles.success
	}
	rows := m.deviceSections(device, width)
	lines := []string{" " + m.styles.strong(nameStyle).Render(
		sanitize(deviceName(device, local)))}
	lines = m.appendDetailSection(lines, key, 0, "Current activity", rows[0])
	lines = m.appendDetailSection(lines, key, 1, "Connectivity", rows[1])
	lines = m.appendDetailSection(lines, key, 2, "Device information", rows[2])
	return strings.Join(lines, "\n")
}

func (m Model) deviceSections(device syncthing.Device, width int) [sectionCount][]string {
	if device.DeviceID == m.snapshot.System.MyID {
		return [sectionCount][]string{
			m.localActivityRows(width), m.localConnectivityRows(width), m.localInformationRows(width),
		}
	}
	return [sectionCount][]string{
		m.remoteActivityRows(device, width),
		m.remoteConnectivityRows(device, width),
		m.remoteInformationRows(device, width),
	}
}

// localTotal is what this computer has of all folders.
func (m Model) localTotal() (files int, bytes int64) {
	for _, status := range m.snapshot.FolderStatus {
		files += status.LocalFiles
		bytes += status.LocalBytes
	}
	return files, bytes
}

func (m Model) localActivityRows(width int) []string {
	files, bytes := m.localTotal()
	total := loadingStatus.label
	if m.snapshot.FolderStatus != nil {
		total = stateCounts(files, bytes)
	}
	return []string{
		m.fieldRow(m.icon("download"), "Download Rate",
			formatBytes(m.rates.Download)+"/s", width),
		m.fieldRow(m.icon("upload"), "Upload Rate",
			formatBytes(m.rates.Upload)+"/s", width),
		m.fieldRow(m.icon("local-state"), "Local State (Total)",
			total, width),
	}
}

func (m Model) remoteActivityRows(device syncthing.Device, width int) []string {
	connection := m.snapshot.Connections.Connections[device.DeviceID]
	completion, needItems, needBytes := deviceCompletion(m.snapshot.Completion[device.DeviceID])
	status := m.deviceStatus(device).label
	if m.progressKnown(device.DeviceID) && !strings.Contains(status, "%") {
		status += fmt.Sprintf(" · %.0f%%", completion)
	}
	rows := []string{m.fieldRow(m.icon(m.deviceIconName(device)), "Sync Status", status, width)}
	if connection.Connected {
		rates := m.connectionRates[device.DeviceID]
		rows = append(rows,
			m.fieldRow(m.icon("download"), "Download Rate",
				formatBytes(rates.Download)+"/s", width),
			m.fieldRow(m.icon("upload"), "Upload Rate",
				formatBytes(rates.Upload)+"/s", width),
		)
	}
	if needItems > 0 {
		rows = append(rows, m.fieldRow(m.icon("arrow-left-right"),
			"Out of Sync Items", fmt.Sprintf("%s · %s",
				formatCount(needItems), formatBytes(needBytes)), width))
	}
	return rows
}

func (m Model) localConnectivityRows(width int) []string {
	listenersRunning, listenersTotal := serviceHealth(m.snapshot.System.ConnectionServiceStatus)
	discoveryRunning, discoveryTotal := serviceHealth(m.snapshot.System.DiscoveryStatus)
	return []string{
		m.fieldRow(m.icon("network"), "Listeners",
			fmt.Sprintf("%d/%d", listenersRunning, listenersTotal), width),
		m.fieldRow(m.icon("globe"), "Discovery",
			fmt.Sprintf("%d/%d", discoveryRunning, discoveryTotal), width),
	}
}

func (m Model) remoteConnectivityRows(device syncthing.Device, width int) []string {
	connection := m.snapshot.Connections.Connections[device.DeviceID]
	if connection.Connected {
		rows := []string{
			m.fieldRow(m.icon(m.deviceIconName(device)), "Address",
				sanitize(connection.Address), width),
			m.fieldRow(m.icon("signal"), "Connection Type",
				connectionLabel(connection), width),
			m.fieldRow(m.icon("network"), "Number of Connections",
				fmt.Sprintf("%d", 1+len(connection.Secondary)), width),
		}
		if address := remoteGUIAddress(device, connection); address != "" {
			rows = append(rows, m.fieldRow(m.icon("monitor"), "Remote GUI",
				address, width))
		}
		return rows
	}
	address := strings.Join(device.Addresses, ", ")
	if address == "" {
		address = strings.Join(m.snapshot.Discovery[device.DeviceID].Addresses, ", ")
	}
	lastSeen := "never" // Syncthing says 1970 for a device it never met
	if m.snapshot.Connections.Connections == nil {
		lastSeen = loadingStatus.label
	}
	if seen := m.snapshot.DeviceStats[device.DeviceID].LastSeen; seen.Unix() > 0 {
		lastSeen = formatTimestamp(seen)
	}
	rows := []string{
		m.fieldRow(m.icon("remote"), "Address", sanitize(address), width),
		m.fieldRow(m.icon("clock"), "Last seen", lastSeen, width),
	}
	if reason := m.whyNotReached(device); reason != "" && !device.Paused {
		rows = append(rows, m.fieldRow(m.icon("circle-alert"), "Last attempt", reason, width))
	}
	return rows
}

// whyNotReached is the reason that the latest attempt to connect failed.
func (m Model) whyNotReached(device syncthing.Device) string {
	var latest syncthing.DialStatus
	for _, address := range slices.Concat(device.Addresses, m.snapshot.Discovery[device.DeviceID].Addresses) {
		if status := m.snapshot.System.LastDialStatus[address]; status.Error != "" && status.When.After(latest.When) {
			latest = status
		}
	}
	if latest.Error == "" {
		return ""
	}
	// Go names every layer, such as "dial tcp 10.0.0.2:22000: connect: no route
	// to host". The last one is the reason.
	reason := latest.Error[strings.LastIndex(latest.Error, ": ")+1:]
	return sanitize(strings.TrimSpace(reason)) + " (" + latest.When.Local().Format("15:04") + ")"
}

func remoteGUIAddress(device syncthing.Device, connection syncthing.Connection) string {
	if device.RemoteGUIPort <= 0 || strings.HasPrefix(strings.ToLower(connection.Type), "relay") {
		return ""
	}
	parsed, err := url.Parse(connection.Address)
	if err != nil {
		return ""
	}
	host := parsed.Hostname()
	if host == "" {
		host, _, _ = net.SplitHostPort(connection.Address)
	}
	if host == "" {
		return ""
	}
	return "http://" + net.JoinHostPort(host, fmt.Sprintf("%d", device.RemoteGUIPort))
}

func (m Model) localInformationRows(width int) []string {
	version := m.snapshot.Version.Version
	if m.snapshot.Version.OS != "" || m.snapshot.Version.Arch != "" {
		version += " (" + strings.TrimSpace(
			m.snapshot.Version.OS+" "+m.snapshot.Version.Arch) + ")"
	}
	return []string{
		m.fieldRow(m.icon("clock"), "Uptime",
			formatDuration(m.snapshot.System.Uptime), width),
		m.fieldRow(m.icon("info"), "Version", sanitize(version), width),
		m.fieldRow(m.icon("folder"), "Folders",
			fmt.Sprintf("%d configured", len(m.snapshot.Config.Folders)), width),
	}
}

func (m Model) remoteInformationRows(device syncthing.Device, width int) []string {
	connection := m.snapshot.Connections.Connections[device.DeviceID]
	rows := make([]string, 0, 7)
	if connection.ClientVersion != "" {
		rows = append(rows, m.fieldRow(m.icon("info"), "Version",
			sanitize(connection.ClientVersion), width))
	}
	if device.IntroducedBy != "" {
		rows = append(rows, m.fieldRow(m.icon("handshake"), "Introduced By",
			shortID(device.IntroducedBy), width))
	}
	if device.Compression != "" {
		rows = append(rows, m.fieldRow(m.icon("archive"), "Compression",
			compressionLabel(device.Compression), width))
	}
	if len(device.AllowedNetworks) > 0 {
		rows = append(rows, m.fieldRow(m.icon("shield-user"), "Allowed Networks",
			sanitize(strings.Join(device.AllowedNetworks, ", ")), width))
	}
	for _, item := range []struct {
		label string
		value bool
	}{
		{"Introducer", device.Introducer},
		{"Auto Accept", device.AutoAcceptFolders},
		{"Untrusted", device.Untrusted},
	} {
		if item.value {
			rows = append(rows, m.fieldRow(m.icon("check"), item.label, "Yes", width))
		}
	}
	shared := 0
	for _, folder := range m.snapshot.Config.Folders {
		for _, member := range folder.Devices {
			if member.DeviceID != device.DeviceID {
				continue
			}
			state := "Shared"
			if member.EncryptionPassword != "" {
				state = "Encrypted"
			}
			rows = append(rows, m.fieldRow(m.icon("folder"),
				folderName(folder), state, width))
			shared++
			break
		}
	}
	if shared == 0 {
		rows = append(rows, m.fieldRow(m.icon("folder"), "Folders", "None", width))
	}
	return rows
}

func serviceHealth(services map[string]json.RawMessage) (int, int) {
	running := 0
	for _, raw := range services {
		var entry struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &entry) == nil && entry.Error == "" {
			running++
		}
	}
	return running, len(services)
}

func connectionLabel(connection syncthing.Connection) string {
	kind := strings.ToLower(connection.Type)
	transport := "Connection"
	switch {
	case strings.HasPrefix(kind, "relay"):
		transport = "Relay"
	case strings.HasPrefix(kind, "quic"):
		transport = "QUIC"
	case strings.HasPrefix(kind, "tcp"):
		transport = "TCP"
	}
	location := "WAN"
	if connection.IsLocal {
		location = "LAN"
	}
	return transport + " " + location
}

func formatDuration(seconds int64) string {
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	minutes := seconds / 60
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	if hours < 24 {
		return fmt.Sprintf("%dh %dm", hours, minutes%60)
	}
	return fmt.Sprintf("%dd %dh", hours/24, hours%24)
}

func compressionLabel(value string) string {
	switch value {
	case "always":
		return "All Data"
	case "metadata":
		return "Metadata Only"
	case "never":
		return "Off"
	default:
		return titleCase(value)
	}
}
