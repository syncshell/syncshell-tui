// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

// Package conflicts discovers Syncthing conflict copies in the indexed tree.
package conflicts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

const maxCandidates = 10000

var marker = regexp.MustCompile(`^(.*)\.sync-conflict-\d{8}-\d{6}-[A-Z2-7]{7}(\..*)?$`)

// Client is the narrow index API needed for conflict discovery.
type Client interface {
	Browse(context.Context, string, string) ([]syncthing.BrowseEntry, error)
	FileInfo(context.Context, string, string) (syncthing.FileInfo, error)
	FolderItems(context.Context, syncthing.ItemKind, string, string, int, int) (syncthing.ItemPage, error)
}

// File is one current file or conflict copy.
type File struct {
	Path      string
	Name      string
	Bytes     int64
	Modified  time.Time
	Available bool
	Digest    string
}

// Group collects conflict copies for one original relative path.
type Group struct {
	ID         string
	FolderID   string
	FolderName string
	Root       string
	Path       string
	Name       string
	Copies     []File
	Current    *File
}

// Result contains discovered groups and independent folder failures.
type Result struct {
	Groups []Group
	Errors []string
}

// OriginalPath returns the unmarked relative path for one conflict filename.
func OriginalPath(value string) string {
	directory, name := path.Split(value)
	match := marker.FindStringSubmatch(name)
	if match == nil {
		return ""
	}
	original := match[1] + match[2]
	if marker.MatchString(original) {
		return ""
	}
	return directory + original
}

// List discovers conflicts across folders with bounded concurrent index reads.
func List(ctx context.Context, client Client, folders []syncthing.Folder) Result {
	type folderResult struct {
		index  int
		groups []Group
		err    error
	}
	workers := min(4, len(folders))
	jobs := make(chan int)
	results := make(chan folderResult, len(folders))
	var wait sync.WaitGroup
	wait.Add(workers)
	for range workers {
		go func() {
			defer wait.Done()
			for index := range jobs {
				groups, err := listFolder(ctx, client, folders[index])
				results <- folderResult{index: index, groups: groups, err: err}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for index := range folders {
			select {
			case jobs <- index:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wait.Wait()
		close(results)
	}()

	var result Result
	for value := range results {
		if value.err != nil {
			name := folders[value.index].Label
			if name == "" {
				name = folders[value.index].ID
			}
			result.Errors = append(result.Errors, name+": "+value.err.Error())
			continue
		}
		result.Groups = append(result.Groups, value.groups...)
	}
	slices.SortFunc(result.Groups, func(left, right Group) int {
		return cmp.Or(
			cmp.Compare(left.FolderName, right.FolderName),
			cmp.Compare(left.Path, right.Path),
		)
	})
	return result
}

func listFolder(ctx context.Context, client Client, folder syncthing.Folder) ([]Group, error) {
	if folder.Paused {
		// Syncthing answers "no such folder" for it.
		return nil, errors.New("the folder is paused")
	}
	tree, err := client.Browse(ctx, folder.ID, "")
	if err != nil {
		return nil, err
	}
	candidates := conflictPaths(tree, "")
	localOnly := map[string]bool{}
	if folder.Type == "receiveonly" {
		// There a conflict copy holds this device's own edit, a local change
		// that the global index does not list.
		local, err := localConflictPaths(ctx, client, folder.ID)
		if err != nil {
			return nil, err
		}
		for _, candidate := range local {
			localOnly[candidate] = true
			if !slices.Contains(candidates, candidate) {
				candidates = append(candidates, candidate)
			}
		}
	}
	if len(candidates) > maxCandidates {
		return nil, errors.New("conflict index exceeds the safe candidate limit")
	}
	groups := make(map[string]*Group)
	for _, conflictPath := range candidates {
		copy, err := record(ctx, client, folder.ID, conflictPath, localOnly[conflictPath])
		if err != nil {
			return nil, err
		}
		if copy == nil {
			continue
		}
		original := OriginalPath(conflictPath)
		group := groups[original]
		if group == nil {
			name := folder.Label
			if name == "" {
				name = folder.ID
			}
			group = &Group{
				ID:         fmt.Sprintf("%q", []string{folder.ID, original}),
				FolderID:   folder.ID,
				FolderName: name,
				Root:       folder.Path,
				Path:       original,
				Name:       path.Base(original),
			}
			groups[original] = group
		}
		group.Copies = append(group.Copies, *copy)
	}
	result := make([]Group, 0, len(groups))
	for _, group := range groups {
		current, err := record(ctx, client, folder.ID, group.Path, false)
		if err != nil {
			return nil, err
		}
		group.Current = current
		slices.SortFunc(group.Copies, func(left, right File) int {
			return cmp.Compare(right.Name, left.Name)
		})
		result = append(result, *group)
	}
	return result, nil
}

// localConflictPaths pages through a folder's local changes for conflict names.
func localConflictPaths(ctx context.Context, client Client, folderID string) ([]string, error) {
	const perPage = 1000
	var result []string
	for page := 1; page*perPage <= maxCandidates+perPage; page++ {
		items, err := client.FolderItems(ctx, syncthing.ItemsLocalChanges, folderID, "", page, perPage)
		if err != nil {
			return nil, err
		}
		files := items.Items(syncthing.ItemsLocalChanges)
		for _, file := range files {
			if OriginalPath(file.Name) != "" {
				result = append(result, file.Name)
			}
		}
		if len(files) < perPage {
			break
		}
	}
	return result, nil
}

func conflictPaths(entries []syncthing.BrowseEntry, parent string) []string {
	var result []string
	for _, entry := range entries {
		entryPath := entry.Name
		if parent != "" {
			entryPath = parent + "/" + entry.Name
		}
		if entry.Type == "FILE_INFO_TYPE_DIRECTORY" {
			result = append(result, conflictPaths(entry.Children, entryPath)...)
		} else if entry.Type == "FILE_INFO_TYPE_FILE" && OriginalPath(entryPath) != "" {
			result = append(result, entryPath)
		}
	}
	return result
}

// record reads one file. A local change of a receive-only folder is marked
// invalid in the index, but the file is on the disk all the same.
func record(ctx context.Context, client Client, folderID, name string, localChange bool) (*File, error) {
	info, err := client.FileInfo(ctx, folderID, name)
	if syncthing.IsHTTPStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	available := usable(info.Local)
	if localChange && info.Local != nil {
		local := *info.Local
		local.Invalid = false
		available = usable(&local)
	}
	if !usable(info.Global) && !available {
		return nil, nil
	}
	file := info.Global
	if available {
		file = info.Local
	}
	return &File{
		Path:      name,
		Name:      path.Base(name),
		Bytes:     file.Size,
		Modified:  file.Modified,
		Available: available,
		Digest:    file.BlocksHash,
	}, nil
}

func usable(file *syncthing.IndexFile) bool {
	return file != nil && file.Type == "FILE_INFO_TYPE_FILE" &&
		!file.Deleted && !file.Ignored && !file.Invalid && !file.MustRescan
}

// Parent returns the relative parent directory for a path.
func Parent(value string) string {
	directory := strings.TrimSuffix(path.Dir(value), ".")
	return strings.TrimSuffix(directory, "/")
}
