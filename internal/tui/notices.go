// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

type notice struct {
	id       string
	title    string
	severity string
	detail   string
	actions  []string
	deviceID string
	folderID string
	device   syncthing.PendingDevice
	offer    syncthing.FolderOffer
}

type noticeDefinition struct {
	title    string
	severity string
	detail   string
	actions  []string
}

var notificationDefinitions = map[string]noticeDefinition{
	"channelNotification": {
		title: "Automatic upgrades", severity: "info",
		detail:  "Choose stable or release-candidate upgrades in general settings.",
		actions: []string{"Settings", "OK"},
	},
	"fsWatcherNotification": {
		title: "Watching for changes", severity: "info",
		detail:  "Enable native filesystem watching for all folders and increase full rescan intervals?",
		actions: []string{"Yes", "No"},
	},
	"crAutoEnabled": {
		title: "Automatic crash reporting", severity: "info",
		detail:  "Syncthing enabled automatic crash reporting.",
		actions: []string{"Disable crash reporting", "OK"},
	},
	"crAutoDisabled": {
		title: "Automatic crash reporting", severity: "info",
		detail:  "Syncthing left automatic crash reporting disabled based on existing preferences.",
		actions: []string{"Enable crash reporting", "OK"},
	},
	"authenticationUserAndPassword": {
		title: "GUI authentication", severity: "info",
		detail:  "Set a GUI user and password to prevent other local users from controlling Syncthing.",
		actions: []string{"Settings", "OK"},
	},
}

func (m Model) notices() []notice {
	var gui noticeGUI
	_ = json.Unmarshal(m.snapshot.Config.GUI, &gui)
	var options noticeOptions
	_ = json.Unmarshal(m.snapshot.Config.Options, &options)
	result := m.securityNotices(gui)
	result = append(result, m.persistedNotices(gui.authenticated(), options)...)
	result = append(result, m.pendingNotices()...)
	result = append(result, m.runtimeNotices()...)
	return result
}

type noticeGUI struct {
	User                string `json:"user"`
	Password            string `json:"password"`
	AuthMode            string `json:"authMode"`
	InsecureAdminAccess bool   `json:"insecureAdminAccess"`
}

func (g noticeGUI) authenticated() bool {
	return g.AuthMode == "ldap" || g.User != "" && g.Password != ""
}

type noticeOptions struct {
	UnackedNotificationIDs []string `json:"unackedNotificationIDs"`
	URAccepted             int      `json:"urAccepted"`
	URSeen                 int      `json:"urSeen"`
}

func (m Model) securityNotices(gui noticeGUI) []notice {
	var result []notice
	address := m.snapshot.System.GUIAddressUsed
	if address != "" && !strings.HasPrefix(address, "127.") &&
		!strings.HasPrefix(address, "[::1]:") && !strings.HasPrefix(address, "/") &&
		!gui.authenticated() && !gui.InsecureAdminAccess {
		result = append(result, notice{
			id:       "openNoAuth",
			title:    "Remote administration has no authentication",
			severity: "danger",
			detail:   "Set a GUI authentication user and password before exposing this address.",
			actions:  []string{"Settings"},
		})
	}
	return result
}

func (m Model) persistedNotices(authenticated bool, options noticeOptions) []notice {
	var result []notice
	if m.snapshot.RestartRequired {
		result = append(result, notice{
			id: "restart", title: "Restart needed", severity: "warning",
			detail:  "Saved configuration is not active until Syncthing restarts.",
			actions: []string{"Restart"},
		})
	}
	for _, id := range options.UnackedNotificationIDs {
		if id == "authenticationUserAndPassword" && authenticated {
			continue
		}
		definition, ok := notificationDefinitions[id]
		if !ok {
			definition = noticeDefinition{
				title: notificationTitle(id), severity: "info",
				detail:  "Syncthing has an informational notice that requires acknowledgement.",
				actions: []string{"Acknowledge"},
			}
		}
		result = append(result, notice{id: id, title: definition.title,
			severity: definition.severity, detail: definition.detail, actions: definition.actions})
	}
	if options.URAccepted > -1 && options.URSeen < m.snapshot.System.URVersionMax &&
		options.URAccepted < m.snapshot.System.URVersionMax {
		result = append(result, notice{
			id: "usage-report", title: "Allow anonymous usage reporting?", severity: "info",
			detail:  "Preview the report before deciding. No report is uploaded by the TUI.",
			actions: []string{"Preview", "Yes", "No"},
		})
	}
	return result
}

func (m Model) pendingNotices() []notice {
	var result []notice
	deviceIDs := sortedKeys(m.snapshot.PendingDevices)
	for _, deviceID := range deviceIDs {
		pending := m.snapshot.PendingDevices[deviceID]
		name := pending.Name
		if name == "" {
			name = shortID(deviceID)
		}
		result = append(result, notice{
			id: "device-" + deviceID, title: "New device", severity: "warning",
			detail: fmt.Sprintf("%s (%s at %s) wants to connect.",
				name, shortID(deviceID), pending.Address),
			actions:  []string{"Add device", "Ignore", "Dismiss"},
			deviceID: deviceID, device: pending,
		})
	}
	folderIDs := sortedKeys(m.snapshot.PendingFolders)
	for _, folderID := range folderIDs {
		pending := m.snapshot.PendingFolders[folderID]
		for _, deviceID := range sortedKeys(pending.OfferedBy) {
			offer := pending.OfferedBy[deviceID]
			title, primary := "New folder", "Add"
			if m.folderConfigured(folderID) {
				title, primary = "Share folder", "Share"
			}
			name := offer.Label
			if name == "" {
				name = folderID
			}
			result = append(result, notice{
				id:    "folder-" + folderID + "-" + deviceID,
				title: title, severity: "warning",
				detail:   shortID(deviceID) + " offers " + name + " (" + folderID + ").",
				actions:  []string{primary, "Ignore", "Dismiss"},
				deviceID: deviceID, folderID: folderID, offer: offer,
			})
		}
	}
	return result
}

func (m Model) runtimeNotices() []notice {
	var result []notice
	if len(m.snapshot.Warnings) > 0 {
		result = append(result, notice{
			id: "partial-hydration", title: "Some status details are unavailable", severity: "warning",
			detail: strings.Join(m.snapshot.Warnings, "; "),
		})
	}
	if len(m.snapshot.Errors) > 0 {
		result = append(result, notice{
			id: "errors", title: "Syncthing errors", severity: "warning",
			detail: fmt.Sprintf("%d current daemon errors require acknowledgement.",
				len(m.snapshot.Errors)),
			actions: []string{"OK"},
		})
	}
	var watcherNames []string
	for _, folder := range m.snapshot.Config.Folders {
		status := m.snapshot.FolderStatus[folder.ID]
		if folder.FSWatcherEnabled && !folder.Paused && status.WatchError != "" {
			name := folder.Label
			if name == "" {
				name = folder.ID
			}
			watcherNames = append(watcherNames, name+": "+status.WatchError)
		}
	}
	if len(watcherNames) > 0 {
		result = append(result, notice{
			id: "watchers", title: "Filesystem watcher errors", severity: "warning",
			detail: strings.Join(watcherNames, "; "),
		})
	}
	return result
}

func notificationTitle(id string) string {
	words := strings.ReplaceAll(id, "Notification", "")
	var output []rune
	for index, character := range words {
		if index > 0 && character >= 'A' && character <= 'Z' {
			output = append(output, ' ')
		}
		output = append(output, character)
	}
	return titleCase(string(output))
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (m Model) folderConfigured(folderID string) bool {
	for _, folder := range m.snapshot.Config.Folders {
		if folder.ID == folderID {
			return true
		}
	}
	return false
}

func (m *Model) keepNoticeSelection() {
	notices := m.notices()
	for _, item := range notices {
		if item.id == m.noticeID {
			return
		}
	}
	if len(notices) == 0 {
		m.noticeID = ""
	} else {
		m.noticeID = notices[0].id
	}
}

func (m Model) selectedNotice() (notice, bool) {
	for _, item := range m.notices() {
		if item.id == m.noticeID {
			return item, true
		}
	}
	return notice{}, false
}

func (m *Model) moveNotice(delta int) {
	notices := m.notices()
	if len(notices) == 0 {
		m.noticeID = ""
		return
	}
	index := 0
	for candidate, item := range notices {
		if item.id == m.noticeID {
			index = candidate
			break
		}
	}
	index = wrapIndex(index+delta, len(notices))
	m.noticeID = notices[index].id
}

func (m Model) updateNoticeKey(message tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	if m.activeTab != notificationsTab {
		return m, nil, false
	}
	switch message.String() {
	case "up", "k":
		if m.region == focusMaster {
			m.moveNotice(-1)
			return m, nil, true
		}
	case "down", "j":
		if m.region == focusMaster {
			m.moveNotice(1)
			return m, nil, true
		}
	case "enter":
		m = m.openNoticeMenu()
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) openNoticeMenu() Model {
	item, ok := m.selectedNotice()
	if !ok || len(item.actions) == 0 {
		return m
	}
	entries := make([]actionEntry, 0, len(item.actions))
	for _, action := range item.actions {
		entries = append(entries, actionEntry{
			label: action, action: "notice-" + strings.ToLower(strings.ReplaceAll(action, " ", "-")),
		})
	}
	m.setTaskSurface(surfaceMenu)
	m.menu = &actionMenu{title: item.title, entries: entries}
	return m
}
