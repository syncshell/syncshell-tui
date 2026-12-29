// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package syncthing

import (
	"encoding/json"
	"strconv"
	"time"
)

// ResourceKind identifies a configurable Syncthing resource.
type ResourceKind string

const (
	ResourceFolder ResourceKind = "folder"
	ResourceDevice ResourceKind = "device"
)

// ConfigSection identifies one independently writable configuration section.
type ConfigSection string

const (
	SectionOptions        ConfigSection = "options"
	SectionGUI            ConfigSection = "gui"
	SectionLDAP           ConfigSection = "ldap"
	SectionDefaultFolder  ConfigSection = "defaults/folder"
	SectionDefaultDevice  ConfigSection = "defaults/device"
	SectionDefaultIgnores ConfigSection = "defaults/ignores"
)

// IgnorePatterns is the daemon's active folder ignore file.
type IgnorePatterns struct {
	Ignore []string `json:"ignore"`
}

// ItemKind identifies a paged folder item collection.
type ItemKind string

const (
	ItemsNeeded       ItemKind = "need"
	ItemsFailed       ItemKind = "failed"
	ItemsLocalChanges ItemKind = "local"
	ItemsRemoteNeeded ItemKind = "remote"
)

// FileItem is one indexed, queued, failed, or changed path.
type FileItem struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Type     string    `json:"type"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Error    string    `json:"error"`
	Deleted  bool      `json:"deleted"`
	Category string    `json:"-"`
}

// ItemPage is one page of folder items.
type ItemPage struct {
	Progress []FileItem `json:"progress"`
	Queued   []FileItem `json:"queued"`
	Rest     []FileItem `json:"rest"`
	Errors   []FileItem `json:"errors"`
	Files    []FileItem `json:"files"`
}

// Items returns all records represented by this endpoint response.
func (p ItemPage) Items(kind ItemKind) []FileItem {
	switch kind {
	case ItemsNeeded:
		result := make([]FileItem, 0, len(p.Progress)+len(p.Queued)+len(p.Rest))
		for _, group := range []struct {
			name  string
			items []FileItem
		}{{"progress", p.Progress}, {"queued", p.Queued}, {"rest", p.Rest}} {
			for _, item := range group.items {
				item.Category = group.name
				result = append(result, item)
			}
		}
		return result
	case ItemsFailed:
		return p.Errors
	default:
		return p.Files
	}
}

// Completion describes one peer's remaining work for a folder.
type Completion struct {
	Completion  float64 `json:"completion"`
	GlobalBytes int64   `json:"globalBytes"`
	NeedBytes   int64   `json:"needBytes"`
	NeedItems   int     `json:"needItems"`
	NeedDeletes int     `json:"needDeletes"`
	// RemoteState is the folder's state on that device: valid, paused,
	// notSharing or unknown.
	RemoteState string `json:"remoteState"`
}

// FileVersion is one archived revision of a path.
type FileVersion struct {
	VersionTime time.Time `json:"versionTime"`
}

// Versions groups archived revisions by relative path.
type Versions map[string][]FileVersion

// RestoreSelection maps paths to selected version timestamps.
type RestoreSelection map[string]time.Time

// RestoreFailures maps paths to daemon error messages.
type RestoreFailures map[string]string

// BrowseEntry is one indexed directory tree node.
type BrowseEntry struct {
	Name     string        `json:"name"`
	Type     string        `json:"type"`
	Size     int64         `json:"size"`
	Modified time.Time     `json:"modTime"`
	Children []BrowseEntry `json:"children"`
}

// FileInfo contains local and global index records for a path.
type FileInfo struct {
	Local  *IndexFile `json:"local"`
	Global *IndexFile `json:"global"`
	// Availability names the connected devices that can send the file now.
	Availability []struct {
		ID string `json:"id"`
	} `json:"availability"`
}

// IndexFile is one version of a file: the local or the global one.
type IndexFile struct {
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	Version    []string  `json:"version"`
	ModifiedBy string    `json:"modifiedBy"`
	Size       int64     `json:"size"`
	Modified   time.Time `json:"modified"`
	Deleted    bool      `json:"deleted"`
	Ignored    bool      `json:"ignored"`
	Invalid    bool      `json:"invalid"`
	MustRescan bool      `json:"mustRescan"`
}

// LogResponse contains daemon log entries since a timestamp.
type LogResponse struct {
	Messages []LogEntry `json:"messages"`
}

// LogEntry is one daemon log line.
type LogEntry struct {
	When    time.Time `json:"when"`
	Level   LogLevel  `json:"level"`
	Message string    `json:"message"`
}

// LogLevel is a word such as INFO. Syncthing 1.x sends a number instead.
type LogLevel string

func (l *LogLevel) UnmarshalJSON(data []byte) error {
	var number int
	if json.Unmarshal(data, &number) != nil {
		return json.Unmarshal(data, (*string)(l))
	}
	*l = LogLevel(strconv.Itoa(number))
	if names := []LogLevel{"DEBUG", "VERBOSE", "INFO", "WARN"}; number >= 0 && number < len(names) {
		*l = names[number]
	}
	return nil
}

// RestartStatus reports whether saved configuration needs a restart.
type RestartStatus struct {
	RequiresRestart bool `json:"requiresRestart"`
}

// BulkFailures maps resource identities to independent mutation failures.
type BulkFailures map[string]string

// IgnoredDevice is one persistently ignored pending peer.
type IgnoredDevice struct {
	DeviceID string `json:"deviceID"`
	Name     string `json:"name"`
	Address  string `json:"address"`
}

// IgnoredFolder is one persistently ignored offer from a configured peer.
type IgnoredFolder struct {
	DeviceID   string
	DeviceName string
	ID         string `json:"id"`
	Label      string `json:"label"`
}

// IgnoredEntries contains all persisted ignored offers.
type IgnoredEntries struct {
	Devices []IgnoredDevice
	Folders []IgnoredFolder
}

// ThemeList contains browser GUI themes served by the selected daemon.
type ThemeList struct {
	Themes []string `json:"themes"`
}
