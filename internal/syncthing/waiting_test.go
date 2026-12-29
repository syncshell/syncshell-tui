// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package syncthing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type errorList struct {
	items []FileItem
	err   error
}

func (l errorList) FolderItems(context.Context, ItemKind, string, string, int, int) (ItemPage, error) {
	return ItemPage{Errors: l.items}, l.err
}

func TestCountWaiting(t *testing.T) {
	t.Parallel()
	list := errorList{items: []FileItem{
		{Error: "syncing: no connected device has the required version of this file"},
		{Error: "syncing: finishing: pull: peers who had this file went away, or the file has changed while syncing. will retry later"},
		{Error: "syncing: finishing: pull: no connection to device"},
		{Error: "syncing: finishing: pull: connection closed"},
		{Error: "syncing: finishing: pull: read timeout"},
		{Error: "syncing: permission denied"},
		{Error: "connection closed: no such file"},
	}}
	if got := CountWaiting(t.Context(), list, "docs", FolderStatus{Errors: 7}); got != 5 {
		t.Errorf("%d wait, want 5", got)
	}
	if got := CountWaiting(t.Context(), list, "docs", FolderStatus{}); got != 0 {
		t.Errorf("%d wait in a folder without errors", got)
	}
	if got := CountWaiting(t.Context(), errorList{err: errors.New("gone")}, "docs", FolderStatus{Errors: 1}); got != 0 {
		t.Errorf("%d wait, though nothing could be read", got)
	}
}

// Ubuntu 24.04 brings Syncthing 1.27, and its numbers kept the log from opening.
func TestLogLevelsOfOldVersions(t *testing.T) {
	t.Parallel()
	for sent, want := range map[string]LogLevel{`"INFO"`: "INFO", `2`: "INFO", `3`: "WARN", `7`: "7"} {
		var entry LogEntry
		if err := json.Unmarshal([]byte(`{"level":`+sent+`,"message":"ready"}`), &entry); err != nil || entry.Level != want || entry.Message != "ready" {
			t.Errorf("%s: %+v, %v, want %s", sent, entry, err, want)
		}
	}
}
