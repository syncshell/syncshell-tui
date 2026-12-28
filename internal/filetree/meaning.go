// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package filetree

import (
	"regexp"
	"slices"
	"strings"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// Meaning explains a state in one short line, close to the words of Syncthing's
// documentation. The desktop app uses the same words.
func Meaning(state string) string { return meanings[state] }

var meanings = map[string]string{
	"Loading":              "The state of this folder has not been read yet.",
	"Unknown":              "Syncthing has said nothing about this folder yet.",
	"Unshared":             "Not shared with another device yet.",
	"Paused":               "On hold. Its files are not compared.",
	"Stopped":              "Stopped by an error. Its files are not compared.",
	"Up to Date":           "This computer has the latest version.",
	"Starting":             "Syncthing is starting the folder.",
	"Waiting to Scan":      "Waiting for other folders before scanning.",
	"Scanning":             "Looking for changes on this computer.",
	"Waiting to Sync":      "Waiting for other folders before syncing.",
	"Preparing to Sync":    "Gathering the changes to synchronize.",
	"Syncing":              "Downloading changes from other devices.",
	"Waiting to Clean":     "Waiting to remove old versions of files.",
	"Cleaning Versions":    "Removing old versions of files.",
	"Out of Sync":          "Not everything here is the latest version.",
	"Failed Items":         "Some items could not be synchronized.",
	"Waiting for a Device": "No connected device has the missing files.\nIt goes on when one does.",
	"Local Additions":      "Receive only: changes made here are not sent.",
	"Unexpected Items":     "Only encrypted data belongs here.",

	"Ignored":           "Left out by the ignore patterns, not synchronized.",
	"Conflict Copy":     "Changed on two devices, and this copy lost.\nIt is synced like any other file.",
	"Not Here Yet":      "The latest version is not here yet.",
	"Newer Elsewhere":   "Another device has the latest version.",
	"Deleted Elsewhere": "Deleted on another device, still here.",
	"Locally Changed":   "Changed only here.\nReceive only: this is not sent to others.",
	"Locally Deleted":   "Deleted only here.\nReceive only: this is not sent to others.",
	"Unexpected Item":   "Only encrypted data belongs here.",
}

const notTaken = "Send only: changes from others are not applied."

var counted = regexp.MustCompile(`^(Failed|Waiting for a device|Out of sync|Changed only here|Unexpected): \d`)

// Counted tells whether a line of an explanation is about numbers. Those come
// first and are headings.
func Counted(line string) bool { return counted.MatchString(line) }

// FolderHelp has the numbers of a folder first, and then what they mean.
func FolderHelp(state, folderType string, status syncthing.FolderStatus, size func(int64) string) string {
	if state == "Paused" || state == "Unknown" || state == "Loading" {
		return Meaning(state)
	}
	var lines []string
	add := func(line string) { lines = append(lines, line) }
	if failed := status.Failed(); failed > 0 {
		add("Failed: " + items(failed))
	}
	if status.Waiting > 0 {
		add("Waiting for a device: " + items(status.Waiting))
	}
	if status.NeedTotalItems > 0 {
		add("Out of sync: " + items(status.NeedTotalItems) + ", " + size(status.NeedBytes))
	}
	if status.ReceiveOnlyTotalItems > 0 {
		name := "Changed only here: "
		if folderType == "receiveencrypted" {
			name = "Unexpected: "
		}
		add(name + items(status.ReceiveOnlyTotalItems))
	}
	add(Meaning(state))
	if status.Error != "" {
		add(status.Error)
	}
	if status.WatchError != "" {
		add("Changes are only found by a full scan: " + status.WatchError)
	}
	if status.NeedTotalItems > 0 && folderType == "sendonly" {
		add(notTaken)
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
// they were. That it is scanned is for the word beside it. Before the first scan
// nobody knows. Failed items stay red while others are downloaded.
func FolderSync(state string, status syncthing.FolderStatus, scanned bool) Role {
	compared, _ := Compared(state)
	switch {
	case state == "Stopped" || compared && status.Failed() > 0:
		return Danger
	case !compared || !scanned:
		return Muted
	case FolderHere(status) == Another || status.Waiting > 0:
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
		return Meaning("Up to Date")
	case same:
		return "It was deleted on all devices."
	case !Exists(file.Global):
		return "It was deleted on another device and will be deleted here."
	case !Exists(file.Local):
		return Meaning("Not Here Yet")
	}
	return Meaning("Newer Elsewhere")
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
