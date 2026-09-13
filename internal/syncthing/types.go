// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"encoding/json"
	"time"
)

// Config is the current daemon configuration subset used by live views.
type Config struct {
	Folders []Folder        `json:"folders"`
	Devices []Device        `json:"devices"`
	Options json.RawMessage `json:"options"`
	GUI     json.RawMessage `json:"gui"`
}

// Folder is a configured Syncthing folder.
type Folder struct {
	ID               string           `json:"id"`
	Label            string           `json:"label"`
	Group            string           `json:"group"`
	Path             string           `json:"path"`
	Type             string           `json:"type"`
	Paused           bool             `json:"paused"`
	FSWatcherEnabled bool             `json:"fsWatcherEnabled"`
	RescanIntervalS  int              `json:"rescanIntervalS"`
	IgnoreDelete     bool             `json:"ignoreDelete"`
	IgnorePerms      bool             `json:"ignorePerms"`
	BlockIndexing    bool             `json:"blockIndexing"`
	Order            string           `json:"order"`
	Devices          []FolderDevice   `json:"devices"`
	Versioning       FolderVersioning `json:"versioning"`
}

// FolderVersioning contains the configured versioner type.
type FolderVersioning struct {
	Type             string            `json:"type"`
	Params           map[string]string `json:"params"`
	CleanupIntervalS int               `json:"cleanupIntervalS"`
	FSPath           string            `json:"fsPath"`
}

// FolderDevice is one folder-sharing relationship.
type FolderDevice struct {
	DeviceID           string `json:"deviceID"`
	EncryptionPassword string `json:"encryptionPassword,omitempty"`
}

// Device is a configured peer.
type Device struct {
	DeviceID          string   `json:"deviceID"`
	Name              string   `json:"name"`
	Group             string   `json:"group"`
	Paused            bool     `json:"paused"`
	Untrusted         bool     `json:"untrusted"`
	Addresses         []string `json:"addresses"`
	IntroducedBy      string   `json:"introducedBy"`
	Compression       string   `json:"compression"`
	AllowedNetworks   []string `json:"allowedNetworks"`
	Introducer        bool     `json:"introducer"`
	AutoAcceptFolders bool     `json:"autoAcceptFolders"`
	RemoteGUIPort     int      `json:"remoteGUIPort"`
	MaxRecvKbps       int      `json:"maxRecvKbps"`
	MaxSendKbps       int      `json:"maxSendKbps"`
	NumConnections    int      `json:"numConnections"`
}

// SystemStatus contains identity and current aggregate daemon state.
type SystemStatus struct {
	MyID                    string                     `json:"myID"`
	GUIAddressUsed          string                     `json:"guiAddressUsed"`
	GUIAddressOverridden    bool                       `json:"guiAddressOverridden"`
	Tilde                   string                     `json:"tilde"`
	Uptime                  int64                      `json:"uptime"`
	StartTime               time.Time                  `json:"startTime"`
	Alloc                   int64                      `json:"alloc"`
	Sys                     int64                      `json:"sys"`
	Goroutines              int                        `json:"goroutines"`
	URVersionMax            int                        `json:"urVersionMax"`
	ConnectionServiceStatus map[string]json.RawMessage `json:"connectionServiceStatus"`
	DiscoveryStatus         map[string]json.RawMessage `json:"discoveryStatus"`
}

// SystemPaths contains daemon-reported host paths needed for verification.
type SystemPaths struct {
	Config string `json:"config"`
}

// Version contains the selected daemon version and architecture.
type Version struct {
	Version     string `json:"version"`
	LongVersion string `json:"longVersion"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	IsCandidate bool   `json:"isCandidate"`
}

// FolderStatus is the current indexed folder summary.
type FolderStatus struct {
	State                   string `json:"state"`
	Error                   string `json:"error"`
	Errors                  int    `json:"errors"`
	PullErrors              int    `json:"pullErrors"`
	NeedTotalItems          int    `json:"needTotalItems"`
	NeedBytes               int64  `json:"needBytes"`
	GlobalFiles             int    `json:"globalFiles"`
	GlobalDirectories       int    `json:"globalDirectories"`
	GlobalBytes             int64  `json:"globalBytes"`
	LocalFiles              int    `json:"localFiles"`
	LocalDirectories        int    `json:"localDirectories"`
	LocalBytes              int64  `json:"localBytes"`
	InSyncFiles             int    `json:"inSyncFiles"`
	InSyncBytes             int64  `json:"inSyncBytes"`
	ReceiveOnlyTotalItems   int    `json:"receiveOnlyTotalItems"`
	ReceiveOnlyChangedBytes int64  `json:"receiveOnlyChangedBytes"`
	WatchError              string `json:"watchError"`
}

// Connections is the daemon's current peer connection state.
type Connections struct {
	Connections map[string]Connection `json:"connections"`
	Total       ConnectionTotals      `json:"total"`
}

// Connection describes one peer connection.
type Connection struct {
	Connected     bool         `json:"connected"`
	Paused        bool         `json:"paused"`
	IsLocal       bool         `json:"isLocal"`
	Address       string       `json:"address"`
	Type          string       `json:"type"`
	ClientVersion string       `json:"clientVersion"`
	At            time.Time    `json:"at"`
	InBytesTotal  int64        `json:"inBytesTotal"`
	OutBytesTotal int64        `json:"outBytesTotal"`
	Secondary     []Connection `json:"secondary"`
}

// ConnectionTotals is the aggregate traffic counter.
type ConnectionTotals struct {
	At            time.Time `json:"at"`
	InBytesTotal  int64     `json:"inBytesTotal"`
	OutBytesTotal int64     `json:"outBytesTotal"`
}

// FolderStats contains timestamps for one folder.
type FolderStats struct {
	LastScan time.Time       `json:"lastScan"`
	LastFile *LastFileChange `json:"lastFile"`
}

// LastFileChange describes the latest indexed change in a folder.
type LastFileChange struct {
	Filename string    `json:"filename"`
	At       time.Time `json:"at"`
	Deleted  bool      `json:"deleted"`
}

// DeviceStats contains last-seen state for one device.
type DeviceStats struct {
	LastSeen time.Time `json:"lastSeen"`
}

// DiscoveryEntry contains sanitized addresses learned for one peer.
type DiscoveryEntry struct {
	Addresses []string `json:"addresses"`
}

// SystemError is one pending daemon error.
type SystemError struct {
	When    time.Time `json:"when"`
	Message string    `json:"message"`
}

// PendingDevice is an unaccepted device offer.
type PendingDevice struct {
	Name    string    `json:"name"`
	Address string    `json:"address"`
	Time    time.Time `json:"time"`
}

// PendingFolder contains offers grouped by remote device.
type PendingFolder struct {
	OfferedBy map[string]FolderOffer `json:"offeredBy"`
}

// FolderOffer is one unaccepted folder offer.
type FolderOffer struct {
	Label            string    `json:"label"`
	ReceiveEncrypted bool      `json:"receiveEncrypted"`
	RemoteEncrypted  bool      `json:"remoteEncrypted"`
	Time             time.Time `json:"time"`
}

// Event is one bounded event stream record.
type Event struct {
	ID   int64           `json:"id"`
	Time time.Time       `json:"time"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// Snapshot is one coherent hydration result.
type Snapshot struct {
	Config          Config
	System          SystemStatus
	Version         Version
	Connections     Connections
	FolderStatus    map[string]FolderStatus
	FolderStats     map[string]FolderStats
	DeviceStats     map[string]DeviceStats
	PendingDevices  map[string]PendingDevice
	PendingFolders  map[string]PendingFolder
	Errors          []SystemError
	Cursor          int64
	RestartRequired bool
	Completion      map[string]map[string]Completion
	Rates           TransferRates
	ConnectionRates map[string]TransferRates
	Upgrade         *UpgradeInfo
	Warnings        []string
	Discovery       map[string]DiscoveryEntry
}

// TransferRates contains aggregate bytes per second since the previous read.
type TransferRates struct {
	Download int64
	Upload   int64
}
