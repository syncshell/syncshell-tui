// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func (m Model) folderDetailView(width int) string {
	folder, ok := m.selectedFolder()
	if !ok {
		return m.styles.muted.Render(" Select a folder to see details")
	}
	key := m.detailKey()
	rows := m.folderSections(folder, width)
	lines := []string{" " + m.styles.strong(m.styles.warning).Render(
		sanitize(folderName(folder)))}
	lines = append(append(lines, m.detailActionLines(width)...), "")
	lines = m.appendDetailSection(lines, key, 0, "Current activity", rows[0])
	lines = m.appendDetailSection(lines, key, 1, "Configuration", rows[1])
	lines = m.appendDetailSection(lines, key, 2, "Folder information", rows[2])
	return strings.Join(append(lines, m.codeLines(width)...), "\n")
}

func (m Model) folderSections(folder syncthing.Folder, width int) [sectionCount][]string {
	return [sectionCount][]string{
		m.folderActivityRows(folder, m.snapshot.FolderStatus[folder.ID], width),
		m.folderConfigurationRows(folder, width),
		m.folderInformationRows(folder, width),
	}
}

func (m Model) folderActivityRows(
	folder syncthing.Folder,
	status syncthing.FolderStatus,
	width int,
) []string {
	lines := []string{m.folderStateRow(status, folder, width)}
	if help := m.topRow(folder).entry.Help; help != "" { // what the state means, as beside the tree
		for paragraph := range strings.SplitSeq(help, "\n") {
			for _, line := range wrappedLines(sanitize(paragraph), max(10, width-6)) {
				lines = append(lines, "     "+m.styles.text.Render(line))
			}
		}
	}
	if folderStateDetails(folder, status) {
		lines = append(lines,
			m.fieldRow("  "+m.icon("globe"), "Global State",
				stateCounts(status.GlobalFiles, status.GlobalBytes), width),
			m.fieldRow("  "+m.icon("local-state"), "Local State",
				stateCounts(status.LocalFiles, status.LocalBytes), width),
		)
	}
	if status.NeedTotalItems > 0 {
		lines = append(lines, m.fieldRow(m.icon("cloud-download"),
			"Out of Sync Items", fmt.Sprintf("%s · %s",
				formatCount(status.NeedTotalItems), formatBytes(status.NeedBytes)), width))
	}
	if folder.IgnoreDelete {
		lines = append(lines, m.styles.warning.Render(
			"   "+m.icon("triangle-alert")+" Altered by ignoring deletes"))
	}
	if lastScan := m.snapshot.FolderStats[folder.ID].LastScan; !lastScan.IsZero() {
		lines = append(lines, m.fieldRow(m.icon("clock"), "Last Scan",
			lastScan.Local().Format("2006-01-02 15:04"), width))
	}
	if status.Error != "" {
		lines = append(lines, m.fieldRow(m.icon("circle-alert"), "Error",
			m.styles.danger.Render(sanitize(status.Error)), width))
	}
	if failed := status.Failed(); failed > 0 {
		lines = append(lines, m.fieldRow(m.icon("circle-alert"), "Failed Items", formatCount(failed), width))
	}
	if status.Waiting > 0 {
		lines = append(lines, m.fieldRow(m.icon("clock"), "Waiting for a Device", formatCount(status.Waiting), width))
	}
	if status.ReceiveOnlyTotalItems > 0 {
		lines = append(lines, m.fieldRow(m.icon("arrow-down-up"),
			"Locally Changed Items", fmt.Sprintf("%s · %s",
				formatCount(status.ReceiveOnlyTotalItems),
				formatBytes(status.ReceiveOnlyChangedBytes)), width))
	}
	if change := m.snapshot.FolderStats[folder.ID].LastFile; change != nil && change.Filename != "" {
		lines = append(lines, m.lastReceivedRow(*change, width))
	}
	return lines
}

func (m Model) folderConfigurationRows(folder syncthing.Folder, width int) []string {
	rows := []string{m.fieldRow(m.icon("clock"), "Rescans",
		rescanDescription(folder, m.snapshot.FolderStatus[folder.ID]), width)}
	if folder.Versioning.Type != "" {
		rows = append(rows, m.fieldRow(m.icon("archive"), "File Versioning",
			versioningText(folder.Versioning), width))
	}
	if folder.IgnorePerms {
		rows = append(rows, m.fieldRow(m.icon("shield-user"),
			"Ignore Permissions", "Yes", width))
	}
	return rows
}

func (m Model) folderInformationRows(folder syncthing.Folder, width int) []string {
	types := map[string]string{
		"sendreceive":      "Send & Receive",
		"sendonly":         "Send Only",
		"receiveonly":      "Receive Only",
		"receiveencrypted": "Receive Encrypted",
	}
	rows := []string{
		m.fieldRow(m.icon("folder-open"), "Folder Path", sanitize(folder.Path), width),
		m.fieldRow(m.icon("arrow-left-right"), "Folder Type", types[folder.Type], width),
	}
	rows = append(rows, m.sharedWithRows(folder, width)...)
	if folder.Label != "" {
		rows = append(rows, m.fieldRow(m.icon("tag"), "Folder ID",
			sanitize(folder.ID), width))
	}
	rows = append(rows, m.fieldRow(m.icon("archive"), "Block Indexing",
		yesNo(folder.BlockIndexing), width))
	if folder.Type != "sendonly" {
		rows = append(rows, m.fieldRow(m.icon("shuffle"), "File Pull Order",
			pullOrderLabel(folder.Order), width))
	}
	return rows
}

func (m Model) folderStateRow(status syncthing.FolderStatus, folder syncthing.Folder, width int) string {
	state := m.folderStatus(folder)
	value, dot := state.label, m.roleStyle(m.knownRole(state.role)).Render(m.icons.glyph("dot"))
	if m.snapshot.FolderStatus != nil {
		value = stateCounts(status.GlobalFiles, status.GlobalBytes) + " · " + value
	}
	return m.fieldRow(dot, "Global/local State", value, width)
}

func folderStateDetails(folder syncthing.Folder, status syncthing.FolderStatus) bool {
	return !folder.Paused && (status.GlobalFiles != status.LocalFiles ||
		status.GlobalDirectories != status.LocalDirectories ||
		status.GlobalBytes != status.LocalBytes)
}

func (m Model) sectionTitle(title string, open, selected bool) string {
	marker := m.icons.glyph("disclosure-closed")
	if open {
		marker = m.icons.glyph("disclosure-open")
	}
	line := " " + marker + " " + title
	if selected {
		return m.styles.selected.Render(line)
	}
	switch title {
	case "Current activity":
		return m.styles.success.Render(line)
	case "Configuration", "Connectivity":
		return m.styles.strong(m.styles.warning).Render(line)
	default:
		return m.styles.info.Render(line)
	}
}

func (m Model) fieldRow(icon, label, value string, width int) string {
	return m.fieldCell("   "+icon+" "+m.styles.info.Render(label), value, width)
}

// fieldCell cuts a value that is too long, not the label that says what it is.
// Of a path the end says the most.
func (m Model) fieldCell(left, value string, width int) string {
	room := max(8, width-ansi.StringWidth(left)-2)
	if over := ansi.StringWidth(value) - room; over > 0 {
		if strings.ContainsAny(value, `/\`) && !strings.Contains(value, " · ") && !strings.Contains(value, ": ") {
			value = "…" + ansi.TruncateLeft(value, over+1, "")
		} else {
			value = truncate(value, room)
		}
	}
	return edgeCell(left, value+" ", width)
}

func stateCounts(files int, bytes int64) string {
	return countFiles(files) + " · " + formatBytes(bytes)
}

func countFiles(files int) string {
	if files == 1 {
		return "1 file"
	}
	return formatCount(files) + " files"
}

// shortCount rounds to four characters at most. It changes to the next unit a
// little early: 0.9M is easier to grasp than 912k.
func shortCount(value int) string {
	if value < 1000 {
		return strconv.Itoa(value)
	}
	amount, unit := float64(value)/1000, 0
	for ; amount >= 900 && unit < 2; unit++ {
		amount /= 1000
	}
	digits := 0
	if amount < 9.95 {
		digits = 1
	}
	return strings.TrimSuffix(strconv.FormatFloat(amount, 'f', digits, 64), ".0") + "kMB"[unit:unit+1]
}

func formatCount(value int) string {
	if value < 1000 {
		return fmt.Sprintf("%d", value)
	}
	amount := float64(value)
	unit := "k"
	divisor := 1000.0
	if value >= 1_000_000_000 {
		unit, divisor = "B", 1_000_000_000
	} else if value >= 1_000_000 {
		unit, divisor = "M", 1_000_000
	}
	truncated := float64(int(amount/divisor*10)) / 10
	return fmt.Sprintf("%.1f%s", truncated, unit)
}

// watcherFailed reports that changes are not noticed although they should be.
func watcherFailed(folder syncthing.Folder, status syncthing.FolderStatus) bool {
	return folder.FSWatcherEnabled && !folder.Paused && status.WatchError != ""
}

func rescanDescription(folder syncthing.Folder, status syncthing.FolderStatus) string {
	interval := "Disabled"
	if folder.RescanIntervalS > 0 {
		interval = (time.Duration(folder.RescanIntervalS) * time.Second).String()
	}
	watcher := "watch disabled"
	switch {
	case watcherFailed(folder, status):
		watcher = "watch failed, retrying" // the notification says why
	case folder.FSWatcherEnabled:
		watcher = "watch enabled"
	}
	return interval + " · " + watcher
}

func yesNo(value bool) string {
	if value {
		return "Yes"
	}
	return "No"
}

func pullOrderLabel(value string) string {
	labels := map[string]string{
		"smallestFirst": "Smallest First",
		"largestFirst":  "Largest First",
		"oldestFirst":   "Oldest First",
		"newestFirst":   "Newest First",
	}
	if label := labels[value]; label != "" {
		return label
	}
	return titleCase(value)
}

// lastReceivedRow is not about changes made here: Syncthing only remembers what
// came from another device.
func (m Model) lastReceivedRow(change syncthing.LastFileChange, width int) string {
	const label = "Last Received"
	when := " · " + ago(time.Since(change.At))
	if change.Deleted {
		when = " deleted" + when
	}
	name := sanitize(change.Filename)
	if over := ansi.StringWidth("   i "+label+"  "+name+when) + 1 - width; over > 0 {
		name = "…" + ansi.TruncateLeft(name, over+1, "") // the file, rather than the way there
	}
	return m.fieldRow(m.icon("shuffle"), label, name+when, width)
}

func ago(since time.Duration) string {
	if since < time.Minute {
		return "just now"
	}
	first, _, _ := strings.Cut(shortDuration(since), " ")
	return first + " ago"
}

// sharedWithRows names the other devices, in as many rows as they need.
func (m Model) sharedWithRows(folder syncthing.Folder, width int) []string {
	var names []string
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID != m.snapshot.System.MyID && slices.ContainsFunc(folder.Devices, func(member syncthing.FolderDevice) bool {
			return member.DeviceID == device.DeviceID
		}) {
			names = append(names, sanitize(deviceName(device, false)))
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	const label = "Shared With"
	room := max(10, width-len("   i "+label)-3)
	var rows []string
	for index, line := range wrappedLines(strings.Join(names, ", "), room) {
		line = strings.TrimRight(line, " ")
		if index == 0 {
			rows = append(rows, m.fieldRow(m.icon("lan"), label, line, width))
		} else {
			rows = append(rows, edgeCell("", line+" ", width))
		}
	}
	return rows
}

// versioningText adds how long old versions stay, with the values that
// Syncthing takes for missing ones.
func versioningText(versioning syncthing.FolderVersioning) string {
	number := func(name string, missing int) int {
		if value, err := strconv.Atoi(versioning.Params[name]); err == nil {
			return value
		}
		return missing
	}
	limits := ""
	days := number("cleanoutDays", 0)
	switch versioning.Type {
	case "staggered":
		days = number("maxAge", 365*24*3600) / (24 * 3600)
	case "simple":
		limits = countNoun(number("keep", 5), "version") + " · "
	case "trashcan":
	default:
		return versioningLabel(versioning.Type)
	}
	if limits += countNoun(days, "day"); days <= 0 {
		limits = strings.TrimSuffix(limits, countNoun(days, "day")) + "no time limit"
	}
	return versioningLabel(versioning.Type) + " · " + limits
}

func versioningLabel(value string) string {
	if value == "trashcan" {
		return "Trash Can"
	}
	return titleCase(value)
}
