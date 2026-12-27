// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package filetree

import (
	"slices"
	"strings"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Meaning explains a state, close to the words of Syncthing's documentation.
func Meaning(state string) string { return meanings[state] }

var meanings = map[string]string{
	"Loading":           "The state of this folder has not been read yet.",
	"Unknown":           "Syncthing has not said anything about this folder yet.",
	"Unshared":          "This folder is not shared with another device yet.",
	"Paused":            "The folder's activity has been put on hold. Syncthing does not compare its files.",
	"Stopped":           "The folder has experienced an error. Syncthing does not compare its files until that is solved.",
	"Up to Date":        "What is on this computer is the same as the latest version in the cluster.",
	"Starting":          "Syncthing is starting the folder.",
	"Waiting to Scan":   "Waiting for other folders to idle before scanning the folder.",
	"Scanning":          "Syncthing is looking in the folder for local changes.",
	"Waiting to Sync":   "Waiting for other folders to idle before syncing the folder.",
	"Preparing to Sync": "Syncthing is gathering file changes to synchronize.",
	"Syncing":           "This computer is downloading changes from the network.",
	"Waiting to Clean":  "Waiting for the folder to idle before cleaning versions.",
	"Cleaning Versions": "Removing obsolete files from the .stversions folder.",
	"Out of Sync":       "Some items on this computer are not the latest version in the cluster.",
	"Failed Items":      "Some items could not be synchronized.",
	"Local Additions":   "Items were added or changed on this computer. This is a receive only folder, so they are not sent to other devices.",
	"Unexpected Items":  "Unexpected items have been found in this folder. It should only hold encrypted data from other devices.",

	"Ignored":           "The ignore patterns leave it out. It is not synchronized to or from other devices.",
	"Conflict Copy":     "The file was changed on two devices at the same time, and this is the version that lost. It is synced like any other file.",
	"Not Here Yet":      "Out of sync: the latest version in the cluster is not on this computer yet.",
	"Newer Elsewhere":   "Out of sync: the latest version in the cluster is from another device. This computer has another one.",
	"Deleted Elsewhere": "Out of sync: it was deleted in the cluster, but is still on this computer.",
	"Locally Changed":   "It was changed on this computer. This is a receive only folder, so that is not sent to other devices.",
	"Locally Deleted":   "It was deleted on this computer. This is a receive only folder, so that is not sent to other devices.",
	"Unexpected Item":   "It was not expected in this folder, which should only hold encrypted data from other devices.",
}

const notTaken = "This is a send only folder: changes from other devices are received, but not applied."

// FolderHelp explains the state of a folder with its numbers.
func FolderHelp(state, folderType string, status syncthing.FolderStatus, size func(int64) string) string {
	lines := []string{Meaning(state)}
	if state == "Paused" || state == "Unknown" || state == "Loading" {
		return lines[0]
	}
	if status.Error != "" {
		lines = append(lines, status.Error)
	}
	if status.WatchError != "" {
		lines = append(lines, "Changes are only found by a full scan: "+status.WatchError)
	}
	if status.NeedTotalItems > 0 {
		lines = append(lines, "Out of sync: "+items(status.NeedTotalItems)+", "+size(status.NeedBytes)+".")
		if folderType == "sendonly" {
			lines = append(lines, notTaken)
		}
	}
	if failed := max(status.Errors, status.PullErrors); failed > 0 {
		lines = append(lines, "Failed: "+items(failed)+".")
	}
	if status.ReceiveOnlyTotalItems > 0 {
		lines = append(lines, "Changed only here: "+items(status.ReceiveOnlyTotalItems)+".")
	}
	return strings.Join(lines, "\n")
}

// FolderHere tells whether this device has the latest version of all.
func FolderHere(status syncthing.FolderStatus) Here {
	if status.NeedTotalItems > 0 || status.ReceiveOnlyTotalItems > 0 {
		return Another
	}
	return Latest
}

// FolderSync is the color of a folder's mark. It means the same as for the files
// in it: a folder that is being scanned was in sync at the last scan, just like
// they were. That it is scanned is for the word beside it.
func FolderSync(state string, here Here) Role {
	compared, _ := Compared(state)
	switch {
	case state == "Stopped" || state == "Failed Items":
		return Danger
	case !compared:
		return Muted
	case here == Another:
		return Warning
	}
	return Success
}

// Exists tells whether a version is a file that is there.
func Exists(file *syncthing.IndexFile) bool {
	return file != nil && file.Name != "" && !file.Deleted && !file.Invalid && !file.Ignored
}

// Same tells whether this device has the latest version.
func Same(file syncthing.FileInfo) bool {
	return file.Local != nil && file.Global != nil && slices.Equal(file.Local.Version, file.Global.Version)
}

// Compare says what the two versions of a file mean.
func Compare(file syncthing.FileInfo) string {
	switch same := Same(file); {
	case same && Exists(file.Global):
		return "This computer has the newest version."
	case same:
		return "It was deleted on all devices."
	case !Exists(file.Global):
		return "It was deleted on another device and will be deleted here."
	case !Exists(file.Local):
		return "It is not on this computer yet."
	}
	return "Another device has a newer version. This computer still has the old one."
}

// NotKnown says why Syncthing does not know a file.
func NotKnown(ignored, paused bool) string {
	switch {
	case ignored:
		return "The ignore patterns of this folder leave it out. It stays on this computer."
	case paused:
		return "This folder is paused, so Syncthing says nothing about its files."
	}
	return "Syncthing does not know this file yet. It appears after the next scan."
}
