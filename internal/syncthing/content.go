// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package syncthing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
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
		return ItemPage{}, failure("item kind is invalid", nil)
	}
	query := url.Values{
		"folder":  {folderID},
		"page":    {strconv.Itoa(max(1, page))},
		"perpage": {strconv.Itoa(max(1, perPage))},
	}
	if kind == ItemsRemoteNeeded {
		if deviceID == "" {
			return ItemPage{}, failure("remote device is missing", nil)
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

// progressTimeout is for one folder: Syncthing counts all that a device lacks,
// which takes many seconds for a million files.
const progressTimeout = 5 * time.Minute

// DeviceProgress reads how complete a device is, per folder. It has a connection
// of its own, so that everything else goes on meanwhile. A folder without an
// answer, for example a paused one, is left out.
func (c *Client) DeviceProgress(ctx context.Context, deviceID string, folderIDs []string) (map[string]Completion, error) {
	progress, failed := make(map[string]Completion, len(folderIDs)), error(nil)
	for _, folderID := range folderIDs {
		requestCtx, cancel := context.WithTimeout(ctx, progressTimeout)
		var one Completion
		request, err := c.newRequest(requestCtx, http.MethodGet, "db/completion", url.Values{"device": {deviceID}, "folder": {folderID}}, nil)
		if err == nil {
			err = c.send(c.slow, request, &one)
		}
		cancel()
		switch {
		case ctx.Err() != nil:
			return progress, ctx.Err()
		case err == nil:
			progress[folderID] = one
		case !IsHTTPStatus(err, http.StatusNotFound):
			failed = err
		}
	}
	return progress, failed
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
		return nil, failure("could not encode restore selection", err)
	}
	err = c.request(ctx, http.MethodPost, "folder/versions",
		url.Values{"folder": {folderID}}, body, &result)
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
		return classifyNetwork(ctx.Err())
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
	slices.Reverse(events)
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

// BrowseDirectory reads the entries of one directory from the index. On a large
// folder this takes seconds, as Syncthing reads everything below.
func (c *Client) BrowseDirectory(ctx context.Context, folderID, directory string) ([]BrowseEntry, error) {
	query := url.Values{"folder": {folderID}, "levels": {"0"}}
	if directory != "" {
		query.Set("prefix", directory)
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
