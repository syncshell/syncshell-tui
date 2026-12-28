// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package syncthing

import (
	"context"
	"regexp"
)

// Syncthing also counts a file as failed if no connected device can send it. A
// connection that breaks off is named until the next try.
var missingDevice = regexp.MustCompile(
	`no connected device has the required version|peers who had this file went away|no connection to device|(connection closed|read timeout)$`)

// WaitsForDevice tells whether the error of a file only means that another
// device has to come back.
func WaitsForDevice(message string) bool { return missingDevice.MatchString(message) }

// mostErrors is also what Syncthing sends without being asked for a number.
const mostErrors = 1 << 16

// CountWaiting tells how many of a folder's errors only wait for a device. The
// status has just their number. What cannot be read counts as failed.
func CountWaiting(ctx context.Context, client interface {
	FolderItems(context.Context, ItemKind, string, string, int, int) (ItemPage, error)
}, folderID string, status FolderStatus,
) int {
	errors := max(status.Errors, status.PullErrors)
	if errors == 0 {
		return 0
	}
	page, err := client.FolderItems(ctx, ItemsFailed, folderID, "", 1, mostErrors)
	if err != nil {
		return 0
	}
	waiting := 0
	for _, item := range page.Errors {
		if WaitsForDevice(item.Error) {
			waiting++
		}
	}
	return min(waiting, errors)
}
