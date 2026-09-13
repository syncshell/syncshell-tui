// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/omarchy-QOL/syncshell-tui/internal/localfiles"
	"github.com/omarchy-QOL/syncshell-tui/internal/syncthing"
)

const (
	overviewTab = iota
	conflictsTab
	notificationsTab
)

const (
	foldersFocus = iota
	devicesFocus
)

// Model is the single owner of application and presentation state.
type Model struct {
	ctx    context.Context
	cancel context.CancelFunc
	client client

	generation     int64
	hydrationID    int64
	reconcileID    int64
	snapshot       syncthing.Snapshot
	activeTab      int
	focus          int
	region         focusRegion
	overviewFilter textinput.Model
	detailSection  int
	disclosures    map[string]uint8
	folderID       string
	deviceID       string
	width          int
	height         int

	loading           bool
	dirty             bool
	polling           bool
	online            bool
	stale             bool
	loadingSpinner    spinner.Model
	icons             iconSet
	themes            *ThemeCatalog
	preferredColor    colorprofile.Profile
	colorLocked       bool
	operation         string
	feedback          string
	err               error
	updatedAt         time.Time
	surface           taskSurfaceKind
	conflicts         conflictState
	menu              *actionMenu
	editor            *editorState
	confirm           *confirmState
	items             *itemsState
	noticeID          string
	versions          *versionsState
	viewer            *viewerState
	support           *supportPrompt
	host              localfiles.Capabilities
	hostChecked       bool
	hostChecking      bool
	downloadProgress  map[string]map[string]transferProgress
	ignored           *ignoredState
	reconnectRequired bool
	shutdownComplete  bool
	connectionDetails bool
	lifecycle         string
	lifecycleStart    time.Time
	lifecycleDeadline time.Time
	viewCtx           context.Context
	viewCancel        context.CancelFunc
}

// Options controls terminal presentation choices.
type Options struct {
	Icons                 IconProfile
	Themes                *ThemeCatalog
	PreferredColorProfile colorprofile.Profile
	ColorLocked           bool
}

// New creates a root model for one selected Syncthing instance.
func New(parent context.Context, selected client, options Options) Model {
	ctx, cancel := context.WithCancel(parent)
	if options.Themes != nil {
		applyPalette(options.Themes.active.palette)
	}
	loadingSpinner := spinner.New(
		spinner.WithSpinner(spinner.Dot),
		spinner.WithStyle(defaultStyles.accent),
	)
	overviewFilter := textinput.New()
	overviewFilter.Prompt = ""
	overviewFilter.Placeholder = "folder or device"
	return Model{
		ctx:              ctx,
		cancel:           cancel,
		client:           selected,
		generation:       1,
		hydrationID:      1,
		loading:          true,
		region:           focusMaster,
		overviewFilter:   overviewFilter,
		disclosures:      make(map[string]uint8),
		width:            80,
		height:           24,
		conflicts:        newConflictState(),
		loadingSpinner:   loadingSpinner,
		icons:            newIconSet(options.Icons),
		themes:           options.Themes,
		preferredColor:   options.PreferredColorProfile,
		colorLocked:      options.ColorLocked,
		downloadProgress: make(map[string]map[string]transferProgress),
	}
}

// Init begins hydration without blocking terminal input.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		hydrateCmd(m.ctx, m.client, m.generation, m.hydrationID),
		m.loadingSpinner.Tick,
	)
}

// Update applies terminal input and asynchronous operation results.
func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.overviewFilter.SetWidth(max(12, msg.Width/3))
		m.resizeEditor()
		m.resizeViewer()
		return m, nil
	case tea.KeyPressMsg:
		return m.updateKey(msg)
	case tea.MouseClickMsg:
		return m.updateMouseClick(msg)
	case ThemeReloadMsg:
		m.reloadTheme()
		return m, nil
	case spinner.TickMsg:
		if m.loading && m.updatedAt.IsZero() {
			var command tea.Cmd
			m.loadingSpinner, command = m.loadingSpinner.Update(msg)
			return m, command
		}
		return m, nil
	case hydrationMsg:
		return m.updateHydration(msg)
	case eventsMsg:
		return m.updateEvents(msg)
	case operationMsg:
		return m.updateOperation(msg)
	case conflictsMsg:
		return m.updateConflicts(msg)
	case editorLoadedMsg:
		return m.updateEditorLoaded(msg)
	case editorSavedMsg:
		return m.updateEditorSaved(msg)
	case itemsMsg:
		return m.updateItems(msg)
	case versionsMsg:
		return m.updateVersions(msg)
	case versionsRestoredMsg:
		return m.updateVersionsRestored(msg)
	case viewerMsg:
		return m.updateViewer(msg)
	case supportSavedMsg:
		return m.updateSupportSaved(msg)
	case hostVerifiedMsg:
		if msg.generation == m.generation {
			m.host = msg.capabilities
			m.hostChecked = true
			m.hostChecking = false
		}
		return m, nil
	case localActionMsg:
		return m.updateLocalAction(msg)
	case bulkMsg:
		return m.updateBulk(msg)
	case ignoredMsg:
		return m.updateIgnored(msg)
	case unignoredMsg:
		return m.updateUnignored(msg)
	case reconcileMsg:
		if msg.generation == m.generation && msg.id == m.reconcileID {
			return m.startHydration()
		}
	}
	return m, nil
}

func (m Model) updateHydration(msg hydrationMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.generation || msg.id != m.hydrationID {
		return m, nil
	}
	m.loading = false
	if msg.err != nil {
		m.online = false
		m.stale = !m.updatedAt.IsZero()
		m.err = msg.err
		if m.updatedAt.IsZero() {
			return m, nil
		}
		return m.scheduleReconcile(2 * time.Second)
	}
	m.snapshot = msg.snapshot
	m.online = true
	m.stale = false
	m.err = nil
	m.updatedAt = time.Now()
	m.keepSelections()
	m.keepNoticeSelection()
	if m.lifecycle != "" {
		if !m.snapshot.System.StartTime.IsZero() &&
			!m.snapshot.System.StartTime.Equal(m.lifecycleStart) {
			m.feedback = "Syncthing " + m.lifecycle + " completed"
			m.operation = ""
			m.lifecycle = ""
		} else if time.Now().After(m.lifecycleDeadline) {
			m.err = errors.New("restart was requested but a new daemon start was not observed")
			m.operation = ""
			m.lifecycle = ""
		}
	}
	var commands []tea.Cmd
	if !m.polling {
		m.polling = true
		commands = append(commands,
			pollEventsCmd(m.ctx, m.client, m.generation, m.snapshot.Cursor))
	}
	reconcileDelay := 30 * time.Second
	if m.lifecycle != "" {
		reconcileDelay = time.Second
	}
	var reconcile tea.Cmd
	m, reconcile = m.scheduleReconcile(reconcileDelay)
	commands = append(commands, reconcile)
	if m.dirty {
		m.dirty = false
		var refresh tea.Cmd
		m, refresh = m.startHydration()
		commands = append(commands, refresh)
	}
	if !m.hostChecked && !m.hostChecking {
		m.hostChecking = true
		commands = append(commands, verifyHostCmd(m.ctx, m.client, m.generation))
	}
	return m, tea.Batch(commands...)
}

func (m Model) updateEvents(msg eventsMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	m.polling = false
	if msg.err != nil {
		m.online = false
		m.stale = !m.updatedAt.IsZero()
		m.err = msg.err
		return m.scheduleReconcile(2 * time.Second)
	}
	cursor := msg.cursor
	if cursor < m.snapshot.Cursor {
		m.stale = true
		return m.startHydration()
	}
	m.snapshot.Cursor = cursor
	m.applyEvents(msg.events)
	if msg.gap {
		m.stale = true
		m.downloadProgress = make(map[string]map[string]transferProgress)
		m.feedback = "Event gap detected; rebuilding current state"
	}
	m.polling = true
	poll := pollEventsCmd(m.ctx, m.client, m.generation, cursor)
	if len(msg.events) == 0 {
		return m, poll
	}
	m, refresh := m.startHydration()
	return m, tea.Batch(poll, refresh)
}

func (m Model) updateOperation(msg operationMsg) (tea.Model, tea.Cmd) {
	if msg.generation != m.generation || msg.name != m.operation {
		return m, nil
	}
	m.operation = ""
	m.closeTaskSurface(surfaceConfirm)
	if msg.err != nil {
		m.err = msg.err
		m.feedback = msg.name + " failed"
		return m, nil
	}
	if strings.HasPrefix(msg.name, "confirm ") {
		action := strings.TrimPrefix(msg.name, "confirm ")
		if action == "shutdown" {
			m.online = false
			m.stale = true
			m.shutdownComplete = true
			m.feedback = "Syncthing shutdown completed"
			m.generation++
			return m, nil
		}
		if action == "restart" || action == "upgrade" {
			m.lifecycle = action
			m.lifecycleStart = m.snapshot.System.StartTime
			m.lifecycleDeadline = time.Now().Add(2 * time.Minute)
			m.operation = "waiting for Syncthing " + action
			return m.startHydration()
		}
	}
	m.feedback = msg.success
	m.err = nil
	return m.startHydration()
}

func (m Model) startHydration() (Model, tea.Cmd) {
	if m.reconnectRequired {
		return m, nil
	}
	if m.shutdownComplete {
		return m, nil
	}
	if m.loading {
		m.dirty = true
		return m, nil
	}
	m.err = nil
	m.loading = true
	m.hydrationID++
	return m, tea.Batch(
		hydrateCmd(m.ctx, m.client, m.generation, m.hydrationID),
		m.loadingSpinner.Tick,
	)
}

func (m Model) scheduleReconcile(delay time.Duration) (Model, tea.Cmd) {
	m.reconcileID++
	return m, reconcileAfterCmd(m.generation, m.reconcileID, delay)
}

func (m Model) pauseSelected() (tea.Model, tea.Cmd) {
	if m.activeTab != overviewTab || m.operation != "" || !m.online {
		return m, nil
	}
	if m.focus == foldersFocus {
		folder, ok := m.selectedFolder()
		if !ok {
			return m, nil
		}
		m.operation = "folder pause"
		return m, pauseFolderCmd(m.ctx, m.client, m.generation, folder.ID, !folder.Paused)
	}
	device, ok := m.selectedDevice()
	if !ok || device.DeviceID == m.snapshot.System.MyID {
		return m, nil
	}
	m.operation = "device pause"
	return m, pauseDeviceCmd(m.ctx, m.client, m.generation, device.DeviceID, !device.Paused)
}

func (m Model) scanSelected() (tea.Model, tea.Cmd) {
	if m.activeTab != overviewTab || m.focus != foldersFocus ||
		m.operation != "" || !m.online {
		return m, nil
	}
	folder, ok := m.selectedFolder()
	if !ok || folder.Paused {
		return m, nil
	}
	m.operation = "folder scan"
	return m, scanCmd(m.ctx, m.client, m.generation, folder.ID)
}

func (m *Model) moveSelection(delta int) {
	if m.activeTab != overviewTab {
		return
	}
	if m.focus == foldersFocus {
		m.folderID = moveFolder(m.filteredFolders(), m.folderID, delta)
		return
	}
	m.deviceID = moveDevice(
		m.filteredDevices(),
		m.deviceID,
		delta,
	)
}

func (m *Model) keepSelections() {
	m.folderID = moveFolder(m.filteredFolders(), m.folderID, 0)
	m.deviceID = moveDevice(
		m.filteredDevices(),
		m.deviceID,
		0,
	)
}

func moveFolder(items []syncthing.Folder, selected string, delta int) string {
	if len(items) == 0 {
		return ""
	}
	index := 0
	for candidate, item := range items {
		if item.ID == selected {
			index = candidate
			break
		}
	}
	index = (index + delta) % len(items)
	if index < 0 {
		index += len(items)
	}
	return items[index].ID
}

func moveDevice(items []syncthing.Device, selected string, delta int) string {
	if len(items) == 0 {
		return ""
	}
	index := 0
	for candidate, item := range items {
		if item.DeviceID == selected {
			index = candidate
			break
		}
	}
	index = (index + delta) % len(items)
	if index < 0 {
		index += len(items)
	}
	return items[index].DeviceID
}

func (m Model) selectedFolder() (syncthing.Folder, bool) {
	for _, folder := range m.snapshot.Config.Folders {
		if folder.ID == m.folderID {
			return folder, true
		}
	}
	return syncthing.Folder{}, false
}

func (m Model) selectedDevice() (syncthing.Device, bool) {
	for _, device := range m.snapshot.Config.Devices {
		if device.DeviceID == m.deviceID {
			return device, true
		}
	}
	return syncthing.Device{}, false
}

// Err returns the last operational error after the program exits.
func (m Model) Err() error {
	if errors.Is(m.err, context.Canceled) {
		return nil
	}
	return m.err
}
