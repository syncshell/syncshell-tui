// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// Program Status Protocol (OSC 7501): terminals such as Rex show on a tab
// whether the program is idle, working, waiting for the user or failed.
// https://www.superlogical.com/rex/docs/build/program-status.md
//
// The TUI keeps exactly one record, the root, and sends it only on change.
// Terminals ignore unknown OSC sequences, so no capability query is needed.
const (
	programStatusApp = "syncshell-tui"
	// programStatusClear removes the record; error would otherwise outlive
	// the TUI in the tab.
	programStatusClear = "\x1b]7501;state=clear\x1b\\"
	// programStatusNameLimit keeps an untrusted folder or device name short;
	// the protocol allows 2048 decoded bytes for the whole message.
	programStatusNameLimit = 64
)

// programStatus is one root record. progress < 0 means indeterminate.
type programStatus struct {
	state    string // idle, working, blocked or error
	kind     string // question, only with blocked
	progress int
	msg      string
}

// sequence encodes the record. Every report replaces the whole record, so
// app is repeated each time.
func (s programStatus) sequence() string {
	parts := []string{"state=" + s.state, "app=" + programStatusApp}
	if s.state == "blocked" && s.kind != "" {
		parts = append(parts, "kind="+s.kind)
	}
	if (s.state == "working" || s.state == "blocked") && s.progress >= 0 {
		parts = append(parts, "progress="+strconv.Itoa(min(100, s.progress)))
	}
	if message := statusText(s.msg); message != "" {
		parts = append(parts, "msg="+base64.StdEncoding.EncodeToString([]byte(message)))
	}
	return "\x1b]7501;" + strings.Join(parts, ":") + "\x1b\\"
}

// statusText makes one printable line. Terminals drop a whole report whose
// message holds a control character, and names come from remote devices, so
// invisible formatting such as bidirectional overrides is removed as well.
func statusText(value string) string {
	value = strings.Map(func(character rune) rune {
		switch {
		case unicode.IsControl(character):
			return ' '
		case unicode.Is(unicode.Cf, character):
			return -1
		}
		return character
	}, value)
	return strings.Join(strings.Fields(value), " ")
}

// statusName shortens an untrusted name to a fixed number of characters.
func statusName(value string) string {
	value = statusText(value)
	if runes := []rune(value); len(runes) > programStatusNameLimit {
		return string(runes[:programStatusNameLimit-1]) + "…"
	}
	return value
}

// programStatus derives the record from what the header and lists show.
// Conflicts are not reported: they wait for the user but block no sync.
func (m Model) programStatus() programStatus {
	if m.first != nil {
		return m.firstStartStatus()
	}
	idle := func(msg string) programStatus {
		return programStatus{state: "idle", progress: -1, msg: msg}
	}
	working := func(msg string, progress int) programStatus {
		return programStatus{state: "working", progress: progress, msg: msg}
	}
	failed := func(msg string) programStatus {
		return programStatus{state: "error", progress: -1, msg: msg}
	}
	switch {
	case m.restart != nil:
		return working("Restarting Syncthing", -1)
	case m.link == linkShutdown:
		return idle("Syncthing is shut down")
	case m.link == linkReconnect:
		return programStatus{state: "blocked", progress: -1,
			msg: "Connection settings changed; restart Syncshell TUI to reconnect"}
	case m.link != linkOnline && !m.updatedAt.IsZero():
		return failed("Lost the connection to Syncthing")
	case m.link != linkOnline && m.linkErr != nil:
		return failed("Cannot reach Syncthing")
	case m.link != linkOnline:
		return working("Connecting to Syncthing", -1)
	}
	if status, ok := m.folderErrorStatus(); ok {
		return status
	}
	if status, ok := m.offerStatus(); ok {
		return status
	}
	if status, ok := m.activityStatus(); ok {
		return status
	}
	return m.restingStatus()
}

func (m Model) folderErrorStatus() (programStatus, bool) {
	var names []string
	for _, folder := range m.snapshot.Config.Folders {
		switch folderStateCode(folder, m.snapshot.FolderStatus[folder.ID]) {
		case "stopped", "faileditems":
			names = append(names, folderName(folder))
		}
	}
	if len(names) == 0 {
		return programStatus{}, false
	}
	msg := fmt.Sprintf("%d folders have errors", len(names))
	if len(names) == 1 {
		msg = "Folder " + statusName(names[0]) + " has errors"
	}
	return programStatus{state: "error", progress: -1, msg: msg}, true
}

// offerStatus reports device and folder offers, the questions only the user
// can answer. Other notices are informational and do not stop syncing.
func (m Model) offerStatus() (programStatus, bool) {
	var offers []string
	for _, deviceID := range sortedKeys(m.snapshot.PendingDevices) {
		pending := m.snapshot.PendingDevices[deviceID]
		name := pending.Name
		if name == "" {
			name = shortID(deviceID)
		}
		offers = append(offers, "Device "+statusName(name)+" wants to connect")
	}
	for _, folderID := range sortedKeys(m.snapshot.PendingFolders) {
		for _, deviceID := range sortedKeys(m.snapshot.PendingFolders[folderID].OfferedBy) {
			offer := m.snapshot.PendingFolders[folderID].OfferedBy[deviceID]
			label := offer.Label
			if label == "" {
				label = folderID
			}
			offers = append(offers, m.offeringDevice(deviceID)+" offers folder "+statusName(label))
		}
	}
	if len(offers) == 0 {
		return programStatus{}, false
	}
	msg := offers[0]
	if len(offers) > 1 {
		msg = fmt.Sprintf("%d offers wait for an answer", len(offers))
	}
	return programStatus{state: "blocked", kind: "question", progress: -1, msg: msg}, true
}

func (m Model) offeringDevice(deviceID string) string {
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == deviceID {
			return statusName(deviceName(device, false))
		}
	}
	return shortID(deviceID)
}

// activityStatus reports folders in motion. Progress is shown only when every
// active folder is syncing with known sizes, so it is a real percentage.
func (m Model) activityStatus() (programStatus, bool) {
	var syncing, scanning, cleaning []string
	var globalBytes, needBytes int64
	for _, folder := range m.snapshot.Config.Folders {
		status := m.snapshot.FolderStatus[folder.ID]
		switch folderStateCode(folder, status) {
		case "syncing", "sync-preparing", "sync-waiting":
			syncing = append(syncing, folderName(folder))
			globalBytes += status.GlobalBytes
			needBytes += status.NeedBytes
		case "scanning", "scan-waiting":
			scanning = append(scanning, folderName(folder))
		case "cleaning", "clean-waiting":
			cleaning = append(cleaning, folderName(folder))
		}
	}
	verb, names := "Syncing", syncing
	switch {
	case len(syncing) > 0:
	case len(scanning) > 0:
		verb, names = "Scanning", scanning
	case len(cleaning) > 0:
		verb, names = "Cleaning versions of", cleaning
	default:
		return programStatus{}, false
	}
	progress := -1
	if len(scanning) == 0 && len(cleaning) == 0 && needBytes > 0 && needBytes <= globalBytes {
		progress = int(100 * (globalBytes - needBytes) / globalBytes)
	}
	msg := fmt.Sprintf("%s %d folders", verb, len(names))
	if len(names) == 1 {
		msg = verb + " " + statusName(names[0])
	}
	return programStatus{state: "working", progress: progress, msg: msg}, true
}

func (m Model) restingStatus() programStatus {
	paused, outOfSync := 0, 0
	for _, folder := range m.snapshot.Config.Folders {
		switch folderStateCode(folder, m.snapshot.FolderStatus[folder.ID]) {
		case "paused":
			paused++
		case "outofsync":
			outOfSync++
		}
	}
	total := len(m.snapshot.Config.Folders)
	msg := "Up to date"
	switch {
	case total > 0 && paused == total:
		msg = "All folders paused"
	case outOfSync > 0:
		msg = fmt.Sprintf("%s out of sync", countNoun(outOfSync, "folder"))
	case paused > 0:
		msg = fmt.Sprintf("Up to date, %s paused", countNoun(paused, "folder"))
	}
	return programStatus{state: "idle", progress: -1, msg: msg}
}

func countNoun(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

// reportProgramStatus adds the status report to an update's command when the
// record changed, and clears the record before the program quits.
func (m Model) reportProgramStatus(command tea.Cmd) (Model, tea.Cmd) {
	if m.quitting {
		if m.statusSent == "" || m.statusSent == programStatusClear {
			return m, command
		}
		m.statusSent = programStatusClear
		// In order: the clear must reach the output before the program ends.
		return m, tea.Sequence(tea.Raw(programStatusClear), command)
	}
	sequence := m.programStatus().sequence()
	if sequence == m.statusSent {
		return m, command
	}
	m.statusSent = sequence
	return m, tea.Batch(command, tea.Raw(sequence))
}
