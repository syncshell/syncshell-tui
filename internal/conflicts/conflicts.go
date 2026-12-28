// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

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

var marker = regexp.MustCompile(`^(.*)\.sync-conflict-\d{8}-\d{6}-([A-Z2-7]{7})(\..*)?$`)

// Client is the narrow index API needed for conflict discovery.
type Client interface {
	Browse(context.Context, string, string) ([]syncthing.BrowseEntry, error)
	FileInfo(context.Context, string, string) (syncthing.FileInfo, error)
}

// File is one current file or conflict copy.
type File struct {
	Path      string
	Name      string
	Bytes     int64
	Modified  time.Time
	By        string // the first letters of the device that changed it last
	Available bool
	NoText    bool // known not to be a text that can be compared line by line
}

// Group collects conflict copies for one original relative path.
type Group struct {
	ID         string
	FolderID   string
	FolderName string
	Root       string
	Path       string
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
	original := match[1] + match[3]
	if marker.MatchString(original) {
		return ""
	}
	return directory + original
}

// List discovers conflicts across folders, reading a few of them at a time. A
// folder that could not be read, also for lack of time, is named in Errors.
// known has the paths of the conflict copies in folders on this disk. For any
// other one Syncthing has to list every file, which can take minutes.
func List(ctx context.Context, client Client, folders []syncthing.Folder, known map[string][]string) Result {
	groups, errs := make([][]Group, len(folders)), make([]error, len(folders))
	slots := make(chan struct{}, 4)
	var wait sync.WaitGroup
	for index, folder := range folders {
		slots <- struct{}{}
		wait.Go(func() {
			defer func() { <-slots }()
			groups[index], errs[index] = listFolder(ctx, client, folder, known)
		})
	}
	wait.Wait()

	var result Result
	for index, folder := range folders {
		if errs[index] != nil {
			result.Errors = append(result.Errors, cmp.Or(folder.Label, folder.ID)+": "+errs[index].Error())
			continue
		}
		result.Groups = append(result.Groups, groups[index]...)
	}
	result.sort()
	return result
}

// Replace returns r with the groups of some folders from a newer result.
func (r Result) Replace(folders []syncthing.Folder, newer Result) Result {
	kept := slices.DeleteFunc(slices.Clone(r.Groups), func(group Group) bool {
		return slices.ContainsFunc(folders, func(folder syncthing.Folder) bool { return folder.ID == group.FolderID })
	})
	result := Result{Groups: append(kept, newer.Groups...), Errors: slices.Concat(r.Errors, newer.Errors)}
	result.sort()
	return result
}

func (r *Result) sort() {
	slices.Sort(r.Errors)
	slices.SortFunc(r.Groups, func(left, right Group) int {
		return cmp.Or(
			cmp.Compare(left.FolderName, right.FolderName),
			cmp.Compare(left.Path, right.Path),
		)
	})
}

func listFolder(ctx context.Context, client Client, folder syncthing.Folder, known map[string][]string) ([]Group, error) {
	if folder.Paused {
		return nil, errors.New("paused") // Syncthing would say "no such folder"
	}
	candidates, ok := known[folder.ID]
	if !ok {
		tree, err := client.Browse(ctx, folder.ID, "")
		if err != nil {
			return nil, err
		}
		candidates = conflictPaths(tree, "")
	}
	if len(candidates) > maxCandidates {
		return nil, errors.New("conflict index exceeds the safe candidate limit")
	}
	groups := make(map[string]*Group)
	for _, conflictPath := range candidates {
		copy, err := record(ctx, client, folder.ID, conflictPath)
		if err != nil {
			return nil, err
		}
		if copy == nil {
			continue
		}
		original := OriginalPath(conflictPath)
		group := groups[original]
		if group == nil {
			group = &Group{
				ID:         fmt.Sprintf("%q", []string{folder.ID, original}),
				FolderID:   folder.ID,
				FolderName: cmp.Or(folder.Label, folder.ID),
				Root:       folder.Path,
				Path:       original,
			}
			groups[original] = group
		}
		group.Copies = append(group.Copies, *copy)
	}
	result := make([]Group, 0, len(groups))
	for _, group := range groups {
		current, err := record(ctx, client, folder.ID, group.Path)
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

func record(ctx context.Context, client Client, folderID, name string) (*File, error) {
	info, err := client.FileInfo(ctx, folderID, name)
	if syncthing.IsHTTPStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !usable(info.Global) {
		return nil, nil
	}
	available := usable(info.Local)
	file := info.Global
	if available {
		file = info.Local
	}
	by := file.ModifiedBy
	if match := marker.FindStringSubmatch(path.Base(name)); match != nil {
		by = match[2] // the index names the device that renamed it
	}
	return &File{
		Path:      name,
		Name:      path.Base(name),
		By:        by,
		Bytes:     file.Size,
		Modified:  file.Modified,
		Available: available,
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
