// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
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
	lines = append(append(lines, m.detailActionLines()...), "")
	lines = m.appendDetailSection(lines, key, 0, "Current activity", rows[0])
	lines = m.appendDetailSection(lines, key, 1, "Configuration", rows[1])
	lines = m.appendDetailSection(lines, key, 2, "Folder information", rows[2])
	return strings.Join(lines, "\n")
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
	if status.PullErrors > 0 || status.Errors > 0 {
		lines = append(lines, m.fieldRow(m.icon("circle-alert"), "Failed Items",
			formatCount(max(status.PullErrors, status.Errors)), width))
	}
	if status.ReceiveOnlyTotalItems > 0 {
		lines = append(lines, m.fieldRow(m.icon("arrow-down-up"),
			"Locally Changed Items", fmt.Sprintf("%s · %s",
				formatCount(status.ReceiveOnlyTotalItems),
				formatBytes(status.ReceiveOnlyChangedBytes)), width))
	}
	if change := m.snapshot.FolderStats[folder.ID].LastFile; change != nil {
		lines = append(lines, m.fieldRow(m.icon("shuffle"), "Latest Change",
			sanitize(change.Filename), width))
	}
	return lines
}

func (m Model) folderConfigurationRows(folder syncthing.Folder, width int) []string {
	rows := []string{m.fieldRow(m.icon("clock"), "Rescans",
		rescanDescription(folder, m.snapshot.FolderStatus[folder.ID]), width)}
	if folder.Versioning.Type != "" {
		rows = append(rows, m.fieldRow(m.icon("archive"), "File Versioning",
			versioningLabel(folder.Versioning.Type), width))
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

func (m Model) topLevelFieldRow(icon, label, value string, width int) string {
	return m.fieldCell(" "+icon+" "+m.styles.info.Render(label), value, width)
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
	noun := " files"
	if files == 1 {
		noun = " file"
	}
	return formatCount(files) + noun + " · " + formatBytes(bytes)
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

func versioningLabel(value string) string {
	if value == "trashcan" {
		return "Trash Can"
	}
	return titleCase(value)
}
