// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// severity ranks a notice; its text is shown in the notification list.
type severity string

const (
	severityInfo    severity = "info"
	severityWarning severity = "warning"
	severityDanger  severity = "danger"
)

// Answers offered on notices.
var (
	answerSettings     = actionEntry{label: "Settings", kind: actionNoticeSettings}
	answerOK           = actionEntry{label: "OK", kind: actionNoticeAcknowledge}
	answerAcknowledge  = actionEntry{label: "Acknowledge", kind: actionNoticeAcknowledge}
	answerYes          = actionEntry{label: "Yes", kind: actionNoticeYes}
	answerNo           = actionEntry{label: "No", kind: actionNoticeNo}
	answerRestart      = actionEntry{label: "Restart", kind: actionNoticeRestart}
	answerAddDevice    = actionEntry{label: "Add device", kind: actionNoticeAddDevice}
	answerAddFolder    = actionEntry{label: "Add", kind: actionNoticeAddFolder}
	answerShare        = actionEntry{label: "Share", kind: actionNoticeShare}
	answerIgnore       = actionEntry{label: "Ignore", kind: actionNoticeIgnore}
	answerDismiss      = actionEntry{label: "Dismiss", kind: actionNoticeDismiss}
	answerEnableCrash  = actionEntry{label: "Enable crash reporting", kind: actionNoticeEnableCrashReporting}
	answerDisableCrash = actionEntry{label: "Disable crash reporting", kind: actionNoticeDisableCrashReporting}
)

type notice struct {
	id       string
	title    string
	severity severity
	detail   string
	actions  []actionEntry
	deviceID string
	folderID string
	device   syncthing.PendingDevice
	offer    syncthing.FolderOffer
}

type noticeDefinition struct {
	title    string
	severity severity
	detail   string
	actions  []actionEntry
}

var notificationDefinitions = map[string]noticeDefinition{
	"channelNotification": {
		title: "Automatic upgrades", severity: severityInfo,
		detail:  "Syncshell leaves Syncthing updates to your package manager or the Syncthing web GUI.",
		actions: []actionEntry{answerOK},
	},
	"fsWatcherNotification": {
		title: "Watching for changes", severity: severityInfo,
		detail:  "Enable native filesystem watching for all folders and increase full rescan intervals?",
		actions: []actionEntry{answerYes, answerNo},
	},
	"crAutoEnabled": {
		title: "Automatic crash reporting", severity: severityInfo,
		detail:  "Syncthing enabled automatic crash reporting.",
		actions: []actionEntry{answerDisableCrash, answerOK},
	},
	"crAutoDisabled": {
		title: "Automatic crash reporting", severity: severityInfo,
		detail:  "Syncthing left automatic crash reporting disabled based on existing preferences.",
		actions: []actionEntry{answerEnableCrash, answerOK},
	},
	"authenticationUserAndPassword": {
		title: "GUI authentication", severity: severityInfo,
		detail:  "Set a GUI user and password to prevent other local users from controlling Syncthing.",
		actions: []actionEntry{answerSettings, answerOK},
	},
}

func (m Model) notices() []notice {
	gui := decodeSection[noticeGUI](m.snapshot.Config.GUI)
	options := decodeSection[noticeOptions](m.snapshot.Config.Options)
	result := m.securityNotices(gui)
	result = append(result, m.persistedNotices(gui.authenticated(), options)...)
	result = append(result, m.pendingNotices()...)
	result = append(result, m.runtimeNotices()...)
	return result
}

// decodeSection reads a best-effort view of one configuration section. Notices
// derived from a malformed section are simply absent; hydration has already
// reported the daemon as reachable.
func decodeSection[T any](document json.RawMessage) T {
	var section T
	if err := json.Unmarshal(document, &section); err != nil {
		var empty T
		return empty
	}
	return section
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
			severity: severityDanger,
			detail:   "Set a GUI authentication user and password before exposing this address.",
			actions:  []actionEntry{answerSettings},
		})
	}
	return result
}

func (m Model) persistedNotices(authenticated bool, options noticeOptions) []notice {
	var result []notice
	if m.snapshot.RestartRequired {
		result = append(result, notice{
			id: "restart", title: "Restart needed", severity: severityWarning,
			detail:  "Saved configuration is not active until Syncthing restarts.",
			actions: []actionEntry{answerRestart},
		})
	}
	for _, id := range options.UnackedNotificationIDs {
		if id == "authenticationUserAndPassword" && authenticated {
			continue
		}
		definition, ok := notificationDefinitions[id]
		if !ok {
			definition = noticeDefinition{
				title: notificationTitle(id), severity: severityInfo,
				detail:  "Syncthing has an informational notice that requires acknowledgement.",
				actions: []actionEntry{answerAcknowledge},
			}
		}
		result = append(result, notice{id: id, title: definition.title,
			severity: definition.severity, detail: definition.detail, actions: definition.actions})
	}
	if options.URAccepted > -1 && options.URSeen < m.snapshot.System.URVersionMax &&
		options.URAccepted < m.snapshot.System.URVersionMax {
		result = append(result, notice{
			id: "usage-report", title: "Allow anonymous usage reporting?", severity: severityInfo,
			detail:  "Preview the report in the Syncthing web GUI before deciding.",
			actions: []actionEntry{answerYes, answerNo},
		})
	}
	return result
}

func (m Model) pendingNotices() []notice {
	var result []notice
	deviceIDs := sortedKeys(m.snapshot.PendingDevices)
	for _, deviceID := range deviceIDs {
		pending := m.snapshot.PendingDevices[deviceID]
		name := cmp.Or(pending.Name, shortID(deviceID))
		result = append(result, notice{
			id: "device-" + deviceID, title: "New device", severity: severityWarning,
			detail: fmt.Sprintf("%s (%s at %s) wants to connect.",
				name, shortID(deviceID), pending.Address),
			actions:  []actionEntry{answerAddDevice, answerIgnore, answerDismiss},
			deviceID: deviceID, device: pending,
		})
	}
	folderIDs := sortedKeys(m.snapshot.PendingFolders)
	for _, folderID := range folderIDs {
		pending := m.snapshot.PendingFolders[folderID]
		for _, deviceID := range sortedKeys(pending.OfferedBy) {
			offer := pending.OfferedBy[deviceID]
			title, primary := "New folder", answerAddFolder
			if m.folderConfigured(folderID) {
				title, primary = "Share folder", answerShare
			}
			name := cmp.Or(offer.Label, folderID)
			result = append(result, notice{
				id:    "folder-" + folderID + "-" + deviceID,
				title: title, severity: severityWarning,
				detail:   m.offeringDevice(deviceID) + " offers " + name + " (" + folderID + ").",
				actions:  []actionEntry{primary, answerIgnore, answerDismiss},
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
			id: "partial-hydration", title: "Some status details are unavailable", severity: severityWarning,
			detail: strings.Join(m.snapshot.Warnings, "; "),
		})
	}
	if len(m.snapshot.Errors) > 0 {
		result = append(result, notice{
			id: "errors", title: "Syncthing errors", severity: severityWarning,
			detail: fmt.Sprintf("%d current daemon errors require acknowledgement.",
				len(m.snapshot.Errors)),
			actions: []actionEntry{answerOK},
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
			id: "watchers", title: "Filesystem watcher errors", severity: severityWarning,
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
	return slices.Sorted(maps.Keys(values))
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
	m.noticeID = moveSelected(m.notices(), m.noticeID, delta,
		func(item notice) string { return item.id })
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
		// Where the details do not fit beside the list, Enter shows them
		// first, as on the Overview: the list names no device or folder.
		if m.region == focusMaster && m.screenLayout(true).mode != layoutWide {
			m.region = focusDetail
			return m, nil, true
		}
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
	m.task = &actionMenu{title: item.title, entries: item.actions, subject: "notice:" + item.id}
	return m
}

// offeringDevice names a device by its configured name where it has one.
func (m Model) offeringDevice(deviceID string) string {
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == deviceID {
			return deviceName(device, false)
		}
	}
	return shortID(deviceID)
}
