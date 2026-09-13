// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"encoding/json"
	"time"

	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

type sessionClient interface {
	Endpoint() string
	ConfigPath() string
	Local() bool
	SystemPaths(context.Context) (syncthing.SystemPaths, error)
	Hydrate(context.Context) (syncthing.Snapshot, error)
	Events(context.Context, int64, int, int, []string) ([]syncthing.Event, error)
	SetFolderPaused(context.Context, string, bool) error
	SetDevicePaused(context.Context, string, bool) error
	Scan(context.Context, string, string) error
}

type conflictClient interface {
	Browse(context.Context, string, string) ([]syncthing.BrowseEntry, error)
	FileInfo(context.Context, string, string) (syncthing.FileInfo, error)
}

type configClient interface {
	ConfigDocument(context.Context) (json.RawMessage, error)
	ReplaceConfigDocument(context.Context, json.RawMessage) error
	Resource(context.Context, syncthing.ResourceKind, string) (json.RawMessage, error)
	DefaultResource(context.Context, syncthing.ResourceKind) (json.RawMessage, error)
	AddResource(context.Context, syncthing.ResourceKind, json.RawMessage) error
	ReplaceResource(context.Context, syncthing.ResourceKind, string, json.RawMessage) error
	DeleteResource(context.Context, syncthing.ResourceKind, string) error
	Section(context.Context, syncthing.ConfigSection) (json.RawMessage, error)
	ReplaceSection(context.Context, syncthing.ConfigSection, json.RawMessage) error
	ValidateDeviceID(context.Context, string) (string, error)
	RandomString(context.Context, int) (string, error)
	IgnorePatterns(context.Context, string) (syncthing.IgnorePatterns, error)
	ReplaceIgnorePatterns(context.Context, string, []string) error
	Themes(context.Context) ([]string, error)
}

type actionClient interface {
	Override(context.Context, string) error
	Revert(context.Context, string) error
	SystemAction(context.Context, string) error
	DismissPending(context.Context, string, string) error
	IgnorePending(context.Context, string, string, string, string, string) error
	AcknowledgeNotification(context.Context, string) error
	ClearErrors(context.Context) error
	ShareFolder(context.Context, string, string) error
	RecentChanges(context.Context, int) ([]syncthing.Event, error)
	Logs(context.Context, time.Time) (syncthing.LogResponse, error)
	LogFacilities(context.Context) (syncthing.LogFacilities, error)
	ReplaceLogLevels(context.Context, map[string]string) error
	UsageReport(context.Context, int) (json.RawMessage, error)
	SaveSupportBundle(context.Context, string) error
	SetUsageReporting(context.Context, int, bool) error
	SetResourcesPaused(context.Context, syncthing.ResourceKind, []string, bool) syncthing.BulkFailures
	SetNotificationOption(context.Context, string, string, bool) error
	EnableWatchers(context.Context, []syncthing.Folder) syncthing.BulkFailures
	IgnoredEntries(context.Context) (syncthing.IgnoredEntries, error)
	UnignoreDevice(context.Context, string) error
	UnignoreFolder(context.Context, string, string) error
}

type itemClient interface {
	FolderItems(context.Context, syncthing.ItemKind, string, string, int, int) (syncthing.ItemPage, error)
	Prioritize(context.Context, string, string, int, int) (syncthing.ItemPage, error)
	Versions(context.Context, string) (syncthing.Versions, error)
	RestoreVersions(context.Context, string, syncthing.RestoreSelection) (syncthing.RestoreFailures, error)
}

type client interface {
	sessionClient
	conflictClient
	configClient
	actionClient
	itemClient
}
