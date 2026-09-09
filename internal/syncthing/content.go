// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// FolderItems reads one bounded page of needed, failed, local, or remote items.
func (c *Client) FolderItems(
	ctx context.Context,
	kind ItemKind,
	folderID string,
	deviceID string,
	page int,
	perPage int,
) (ItemPage, error) {
	path := ""
	switch kind {
	case ItemsNeeded:
		path = "db/need"
	case ItemsFailed:
		path = "folder/errors"
	case ItemsLocalChanges:
		path = "db/localchanged"
	case ItemsRemoteNeeded:
		path = "db/remoteneed"
	default:
		return ItemPage{}, failure(ErrorConfig, "items", "item kind is invalid", nil)
	}
	query := url.Values{
		"folder":  {folderID},
		"page":    {strconv.Itoa(max(1, page))},
		"perpage": {strconv.Itoa(max(1, perPage))},
	}
	if kind == ItemsRemoteNeeded {
		if deviceID == "" {
			return ItemPage{}, failure(ErrorConfig, "items", "remote device is missing", nil)
		}
		query.Set("device", deviceID)
	}
	var result ItemPage
	err := c.get(ctx, path, query, &result)
	return result, err
}

// Prioritize moves one needed path to the front of the pull queue.
func (c *Client) Prioritize(
	ctx context.Context,
	folderID string,
	path string,
	page int,
	perPage int,
) (ItemPage, error) {
	query := url.Values{
		"folder":  {folderID},
		"file":    {path},
		"page":    {strconv.Itoa(max(1, page))},
		"perpage": {strconv.Itoa(max(1, perPage))},
	}
	var result ItemPage
	err := c.post(ctx, "db/prio", query, nil, &result)
	return result, err
}

// Completion reads one device/folder synchronization summary.
func (c *Client) Completion(
	ctx context.Context,
	deviceID string,
	folderID string,
) (Completion, error) {
	var result Completion
	err := c.get(ctx, "db/completion", url.Values{
		"device": {deviceID},
		"folder": {folderID},
	}, &result)
	return result, err
}

// Versions reads all archived versions for one folder.
func (c *Client) Versions(ctx context.Context, folderID string) (Versions, error) {
	var result Versions
	err := c.get(ctx, "folder/versions", url.Values{"folder": {folderID}}, &result)
	return result, err
}

// RestoreVersions restores selected archived versions and reports partial failures.
func (c *Client) RestoreVersions(
	ctx context.Context,
	folderID string,
	selection RestoreSelection,
) (RestoreFailures, error) {
	if err := waitPastRestoreTags(ctx, selection); err != nil {
		return nil, err
	}
	var result RestoreFailures
	body, err := json.Marshal(selection)
	if err != nil {
		return nil, failure(ErrorSchema, "restore versions", "could not encode restore selection", err)
	}
	err = c.request(c.longHTTP, ctx, http.MethodPost, "folder/versions",
		url.Values{"folder": {folderID}}, body, true, &result)
	return result, err
}

func waitPastRestoreTags(ctx context.Context, selection RestoreSelection) error {
	var newest time.Time
	for _, versionTime := range selection {
		if versionTime.After(newest) {
			newest = versionTime
		}
	}
	wait := time.Until(newest.Truncate(time.Second).Add(time.Second))
	if wait <= 0 {
		return nil
	}
	// Syncthing version tags have one-second precision. Waiting prevents the
	// current-file archive from replacing the selected version under one tag.
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return classifyNetwork("restore versions", ctx.Err())
	case <-timer.C:
		return nil
	}
}

// Override promotes a send-only folder's local state.
func (c *Client) Override(ctx context.Context, folderID string) error {
	return c.post(ctx, "db/override", url.Values{"folder": {folderID}}, nil, nil)
}

// Revert discards local changes in a receive-only folder.
func (c *Client) Revert(ctx context.Context, folderID string) error {
	return c.post(ctx, "db/revert", url.Values{"folder": {folderID}}, nil, nil)
}

// RecentChanges reads bounded disk events newest first.
func (c *Client) RecentChanges(ctx context.Context, limit int) ([]Event, error) {
	var events []Event
	err := c.get(ctx, "events/disk", url.Values{
		"since":   {"0"},
		"limit":   {strconv.Itoa(max(1, limit))},
		"timeout": {"0"},
	}, &events)
	for left, right := 0, len(events)-1; left < right; left, right = left+1, right-1 {
		events[left], events[right] = events[right], events[left]
	}
	return events, err
}

// Browse reads an indexed directory tree for conflict discovery.
func (c *Client) Browse(ctx context.Context, folderID, prefix string) ([]BrowseEntry, error) {
	query := url.Values{"folder": {folderID}}
	if prefix != "" {
		query.Set("prefix", prefix)
	}
	var entries []BrowseEntry
	err := c.get(ctx, "db/browse", query, &entries)
	return entries, err
}

// FileInfo reads local and global index state for one path.
func (c *Client) FileInfo(ctx context.Context, folderID, path string) (FileInfo, error) {
	var result FileInfo
	err := c.get(ctx, "db/file", url.Values{"folder": {folderID}, "file": {path}}, &result)
	return result, err
}
