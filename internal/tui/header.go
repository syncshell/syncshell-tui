// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func (m Model) tabsView(width int) string {
	labels := m.mainTabLabels()
	for index, label := range labels {
		tab := m.tabOrder[index]
		badge := ""
		if notices := m.notices(); tab == notificationsTab && len(notices) > 0 {
			label = strings.TrimSuffix(label, noticeCount(notices))
			badge = m.noticeCountBadge(notices) + " "
		} else {
			label += " "
		}
		labels[index] = m.tabLabel(" "+label, tab == m.activeTab) + badge
	}
	return fitCell(strings.Join(labels, m.styles.separator.Render("│")), width)
}

func (m Model) tabLabel(label string, active bool) string {
	if active {
		return m.styles.activeTab.Render(label)
	}
	return m.styles.strong(m.styles.muted).Render(label)
}

// mainTabLabels are the tabs with the keys that open them. In a narrow window
// the longest name gets shorter, and the keys go last.
func (m Model) mainTabLabels() []string {
	count, notices := "", ""
	if m.conflicts.loaded {
		count = fmt.Sprintf(" %d", len(m.conflicts.groups))
	} else if m.conflicts.loading {
		count = " " + m.loadingSpinner.View()
	}
	if items := m.notices(); len(items) > 0 {
		notices = " " + noticeCount(items)
	}
	var labels []string
	for _, form := range []struct{ key, conflicts, beta string }{
		{"[%d] ", "RESOLVE SYNC CONFLICTS", " (beta)"}, {"[%d] ", "RESOLVE SYNC CONFLICTS", ""},
		{"[%d] ", "SYNC CONFLICTS", ""}, {"[%d] ", "CONFLICTS", ""}, {"", "CONFLICTS", ""},
	} {
		names := []string{"OVERVIEW", "NOTIFICATIONS" + notices, form.conflicts + count + form.beta}
		labels = make([]string, len(names))
		for index, tab := range m.tabOrder {
			labels[index] = names[tab]
		}
		width := -1
		for index := range labels {
			if form.key != "" {
				labels[index] = fmt.Sprintf(form.key, index+1) + labels[index]
			}
			width += ansi.StringWidth(" " + labels[index] + " │")
		}
		if width <= m.width {
			break
		}
	}
	return labels
}

func noticeCount(notices []notice) string { return fmt.Sprintf("(%d)", len(notices)) }

func (m Model) noticeCountBadge(notices []notice) string {
	value := noticeCount(notices)
	warning := false
	for _, item := range notices {
		switch item.severity {
		case severityDanger:
			return m.styles.danger.Render(value)
		case severityWarning:
			warning = true
		}
	}
	if warning {
		return m.styles.strong(m.styles.warning).Render(value)
	}
	return m.styles.success.Render(value)
}

// instanceName is the name of the device that Syncthing runs on, or its address.
func (m Model) instanceName() string {
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == m.snapshot.System.MyID && device.Name != "" {
			return sanitize(device.Name)
		}
	}
	return sanitize(m.client.Endpoint())
}

func (m Model) headerView(width int) string {
	if m.bannerShift() > 0 {
		return m.bannerView(width)
	}
	// From the most important to the least: what does not fit stays away.
	right, device := m.syncStateText(), m.deviceTitle(width/3)
	room := width - ansi.StringWidth(device+right) - 4
	take := func(text string, gap int) bool {
		if text == "" || ansi.StringWidth(text)+gap > room {
			return false
		}
		room -= ansi.StringWidth(text) + gap
		return true
	}
	if total := m.totalText(); take(total, 1) {
		device += " " + total
	}
	left := " " + device
	if logo := m.logoText([2]string{"SYNC", "SHELL"}); take(logo, 2) {
		left = " " + logo + "  " + device
	}
	if extra := m.syncStateExtra(); take(extra, 2) {
		right += "  " + extra
	}
	rightRoom := ansi.StringWidth(right)
	if rates := m.ratesText(); m.trafficKnown() && rates != "" && take(rates+m.ratesGap(), 3) {
		rightRoom += ansi.StringWidth(rates+m.ratesGap()) + 3
		right = rates + "   " + right
	}
	return edgeCell(m.withUptime(left, "  "+m.backendText(), rightRoom, width), right+" ", width)
}

func (m Model) syncStateText() string {
	state := m.syncState()
	if m.link == linkOnline && m.nothingRuns() && state.role != roleDanger {
		return m.pausedBadge() // it says all there is to say
	}
	return m.roleStyle(state.role).Bold(!m.styles.basic).Render(m.icons.glyph("status-small") + " " + strings.ToUpper(state.label))
}

// known is never a good one.
func (m Model) syncState() resourceStatus {
	switch {
	case m.restart != nil:
		return resourceStatus{"Restarting", roleWarning}
	case m.link == linkShutdown:
		return resourceStatus{"Syncthing is shut down", roleWarning}
	case m.link == linkReconnect:
		return resourceStatus{"Restart the TUI to reconnect", roleWarning}
	case m.link != linkOnline && m.linkErr != nil:
		return resourceStatus{"Not connected to Syncthing", roleDanger}
	case m.link != linkOnline:
		return resourceStatus{"Connecting", roleMuted}
	case len(m.snapshot.Config.Folders) == 0:
		return resourceStatus{"No folders", roleMuted}
	case m.snapshot.FolderStatus == nil:
		return loadingStatus
	}
	counts := map[string]int{}
	var global, need int64
	items := 0
	for _, folder := range m.snapshot.Config.Folders {
		status := m.snapshot.FolderStatus[folder.ID]
		code := folderStateCode(folder, status)
		if code != "unshared" && folderStatus(folder, status).role == roleMuted {
			code = "unknown" // also a state that a newer Syncthing may have
		}
		counts[code]++
		if code == "syncing" || code == "sync-preparing" {
			global, need = global+status.GlobalBytes, need+status.NeedBytes
		}
		if code == "outofsync" {
			items += status.NeedTotalItems
		}
	}
	waits := ""
	for _, code := range []string{"clean-waiting", "cleaning", "starting", "scan-waiting", "sync-waiting"} {
		if counts[code] > 0 {
			waits = code // the last one matters most
		}
	}
	connected, remote := m.connectedDevices()
	switch {
	case counts["stopped"] > 0:
		return resourceStatus{countNoun(counts["stopped"], "folder") + " stopped", roleDanger}
	case counts["faileditems"] > 0:
		return resourceStatus{"Failed items in " + countNoun(counts["faileditems"], "folder"), roleDanger}
	case counts["syncing"]+counts["sync-preparing"] > 0 && global > 0 && need > 0:
		return resourceStatus{fmt.Sprintf("Syncing %d%%", 100*(global-need)/global), roleWarning}
	case counts["syncing"]+counts["sync-preparing"] > 0:
		return resourceStatus{"Syncing", roleWarning}
	case counts["scanning"] > 0:
		return resourceStatus{"Scanning", roleWarning}
	case waits != "":
		return resourceStatus{folderState(syncthing.Folder{}, syncthing.FolderStatus{State: waits}), roleWarning}
	case counts["unknown"] > 0:
		return resourceStatus{"Unknown", roleMuted}
	case len(m.snapshot.Config.Devices) <= 1:
		return resourceStatus{"No other devices", roleMuted}
	case remote > 0 && connected == 0:
		return resourceStatus{"No device connected", roleWarning}
	case counts["device-waiting"] > 0:
		return resourceStatus{"Waiting for a device", roleWarning}
	case counts["outofsync"] > 0:
		return resourceStatus{fmt.Sprintf("Out of sync (%d)", items), roleWarning}
	case counts["localunencrypted"] > 0:
		return resourceStatus{"Unexpected items", roleWarning}
	case counts["localadditions"] > 0:
		return resourceStatus{"Local additions", roleWarning}
	}
	return resourceStatus{"Up to date", roleSuccess}
}

// syncStateExtra is who is there to sync with, or how old all of this is.
func (m Model) syncStateExtra() string {
	if m.link == linkOnline && m.nothingRuns() && m.syncState().role != roleDanger {
		return ""
	}
	if m.link != linkOnline {
		if m.updatedAt.IsZero() {
			return ""
		}
		return m.styles.muted.Render("as of " + m.updatedAt.Local().Format("15:04"))
	}
	if age := time.Since(m.updatedAt); age > staleAfter {
		return m.styles.warning.Render("as of " + m.updatedAt.Local().Format("15:04"))
	}
	connected, remote := m.connectedDevices()
	if remote == 0 || m.snapshot.Connections.Connections == nil {
		return ""
	}
	return m.styles.info.Render(fmt.Sprintf("%d/%d devices", connected, remote))
}

// staleAfter is when a state that should be read every reconcileInterval is
// worth a warning.
const staleAfter = 3 * reconcileInterval

// connectedDevices counts the remote devices that are not paused.
func (m Model) connectedDevices() (connected, remote int) {
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == m.snapshot.System.MyID || device.Paused {
			continue
		}
		remote++
		if m.snapshot.Connections.Connections[device.DeviceID].Connected {
			connected++
		}
	}
	return connected, remote
}

// nothingRuns reports that every folder or every remote device is paused.
func (m Model) nothingRuns() bool {
	folders, devices := m.paused()
	_, remote := m.connectedDevices()
	return folders > 0 && folders == len(m.snapshot.Config.Folders) || devices > 0 && remote == 0
}

// pausedBadge stands out when nothing syncs at all: a pause outlives the TUI, and
// p is easily hit. A single one shows in the lists.
func (m Model) pausedBadge() string {
	what := "ALL DEVICES"
	if folders, _ := m.paused(); folders > 0 && folders == len(m.snapshot.Config.Folders) {
		what = "ALL FOLDERS"
	}
	return m.styles.alert.Render(" " + m.icons.glyph("pause") + " " + what + " PAUSED ")
}
