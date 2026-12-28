// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// statusRole is the semantic color of a resource state. Omarchy defines what
// each state means in docs/status-colors.md of the plugin repository.
type statusRole uint8

const (
	roleMuted statusRole = iota
	roleSuccess
	roleWarning
	roleDanger
)

// footerNote is feedback shown in place of the footer hints.
type footerNote struct {
	text string
	role statusRole
}

// resourceStatus pairs a state's display text with its color, so changing the
// wording cannot change the color.
type resourceStatus struct {
	label string
	role  statusRole
}

// loadingStatus stands for a state not read yet. Never show a healthy one
// instead: on a slow connection it would stay for seconds.
var loadingStatus = resourceStatus{"Loading", roleMuted}

func (m Model) folderStatus(folder syncthing.Folder) resourceStatus {
	if m.snapshot.FolderStatus == nil && !folder.Paused {
		return loadingStatus
	}
	return folderStatus(folder, m.snapshot.FolderStatus[folder.ID])
}

func folderStatus(folder syncthing.Folder, status syncthing.FolderStatus) resourceStatus {
	role := roleMuted
	switch folderStateCode(folder, status) {
	case "idle":
		role = roleSuccess
	case "paused", "outofsync", "localadditions", "localunencrypted",
		"syncing", "sync-preparing", "sync-waiting",
		"scanning", "scan-waiting", "cleaning", "clean-waiting", "starting", "device-waiting":
		role = roleWarning
	case "stopped", "faileditems":
		role = roleDanger
	}
	return resourceStatus{label: folderState(folder, status), role: role}
}

func deviceInactive(lastSeen time.Time) bool {
	return lastSeen.Unix() > 0 && time.Since(lastSeen) >= 7*24*time.Hour
}

func deviceCompletion(folders map[string]syncthing.Completion) (float64, int, int64) {
	if len(folders) == 0 {
		return 100, 0, 0
	}
	var globalBytes, needBytes int64
	var needItems int
	for _, completion := range folders {
		// A folder paused on that device cannot progress; counting it would
		// show the device as syncing for ever.
		if completion.RemoteState == "paused" {
			continue
		}
		globalBytes += completion.GlobalBytes
		needBytes += completion.NeedBytes
		needItems += completion.NeedItems + completion.NeedDeletes
	}
	if needBytes == 0 && needItems > 0 {
		return 95, needItems, 0
	}
	if globalBytes <= 0 {
		return 100, needItems, needBytes
	}
	percentage := 100 * float64(globalBytes-needBytes) / float64(globalBytes)
	return max(0, min(100, percentage)), needItems, needBytes
}

// folderState uses the words of Syncthing's Web UI.
func folderState(folder syncthing.Folder, status syncthing.FolderStatus) string {
	code := folderStateCode(folder, status)
	switch code {
	case "idle":
		return "Up to Date"
	case "outofsync":
		return fmt.Sprintf("Out of Sync (%d)", status.NeedTotalItems)
	case "faileditems":
		return "Failed Items"
	case "device-waiting":
		return "Waiting for a Device"
	case "localadditions":
		return "Local Additions"
	case "localunencrypted":
		return "Unexpected Items"
	case "sync-preparing":
		return "Preparing to Sync"
	case "sync-waiting":
		return "Waiting to Sync"
	case "scan-waiting":
		return "Waiting to Scan"
	case "clean-waiting":
		return "Waiting to Clean"
	case "cleaning":
		return "Cleaning Versions"
	case "unshared":
		return "Unshared"
	case "stopped":
		return "Stopped"
	}
	return titleCase(code)
}

func folderStateCode(folder syncthing.Folder, status syncthing.FolderStatus) string {
	if folder.Paused {
		return "paused"
	}
	if status.Error != "" || status.State == "error" {
		return "stopped"
	}
	if status.State == "" {
		return "unknown"
	}
	if status.State == "syncing" {
		return status.State // one unreadable file must not hide a whole download
	}
	if status.Failed() > 0 {
		return "faileditems"
	}
	if status.Waiting > 0 {
		return "device-waiting"
	}
	if status.State != "idle" {
		return status.State
	}
	if status.NeedTotalItems > 0 {
		return "outofsync"
	}
	if (folder.Type == "receiveonly" || folder.Type == "receiveencrypted") &&
		status.ReceiveOnlyTotalItems > 0 {
		if folder.Type == "receiveencrypted" {
			return "localunencrypted"
		}
		return "localadditions"
	}
	if len(folder.Devices) <= 1 {
		return "unshared"
	}
	return "idle"
}

// treeState is the word for a folder's state without its number.
func treeState(folder syncthing.Folder, status syncthing.FolderStatus) string {
	word, _, _ := strings.Cut(folderState(folder, status), " (")
	return word
}
