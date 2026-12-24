// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

// Package tui is the Bubble Tea terminal interface for one Syncthing daemon.
//
// One Model owns all state, so files are grouped by screen region rather than
// split into packages:
//
//   - app_: the model, message routing, commands, input, and screen layout
//   - header, body_overview_, body_conflicts_, body_notifications_, footer:
//     the regions of the main screen, top to bottom
//   - overlay_: tasks drawn over the body, such as menus and viewers
//   - editor_ and form_: configuration editors and their form engine
//   - shared_: theme, icons, status colors, and text helpers
package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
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
	// staleRead marks the read in flight as started before a write.
	staleRead bool

	// ctx is stored because tea.Model methods take no context, and every command
	// must stop with the program. Commands derive their own deadlines from it.
	ctx        context.Context
	cancel     context.CancelFunc
	viewCtx    context.Context
	viewCancel context.CancelFunc
	client     Client

	// generation invalidates every in-flight result when the connection ends;
	// the IDs supersede results of older requests of the same kind.
	generation  int64
	hydrationID int64
	reconcileID int64

	// Daemon state and connection health.
	snapshot         syncthing.Snapshot
	rates            syncthing.TransferRates
	connectionRates  map[string]syncthing.TransferRates
	downloadProgress map[string]map[string]transferProgress
	updatedAt        time.Time
	loading          bool
	dirty            bool
	polling          bool
	link             linkState
	restart          *restartWait

	// Workspace selection and layout.
	activeTab      int
	focus          int
	region         focusRegion
	overviewFilter textinput.Model
	detailSection  int
	disclosures    map[string]uint8
	folderID       string
	deviceID       string
	noticeID       string
	conflicts      conflictState
	width          int
	height         int

	// Presentation.
	loadingSpinner spinner.Model
	styles         styleSet
	icons          iconSet
	themes         *ThemeCatalog
	preferredColor colorprofile.Profile
	colorLocked    bool
	outputProfile  colorprofile.Profile // what the terminal gets, from Bubble Tea

	// Current work and user-facing results.
	task              task
	operation         string
	feedback          footerNote
	err               error // the user's last failed change; a key clears it
	linkErr           error // the connection's last failure; a refresh clears it
	connectionDetails bool

	// Verified capabilities of the daemon's host.
	host             localfiles.Capabilities
	hostCheckStarted bool

	// Program status (OSC 7501): the last record sent, and whether the user
	// quit, so the record is cleared before the program ends.
	statusSent string
	quitting   bool

	// first is set while Syncthing never ran; client is nil until it is found.
	first *firstStartState
}

// Options controls terminal presentation choices.
type Options struct {
	Icons                 IconProfile
	Themes                *ThemeCatalog
	PreferredColorProfile colorprofile.Profile
	ColorLocked           bool
}

// New creates a root model for one selected Syncthing instance.
func New(parent context.Context, selected Client, options Options) Model {
	ctx, cancel := context.WithCancel(parent)
	theme := autoTheme()
	if options.Themes != nil {
		theme = options.Themes.active
	}
	styles := newStyleSet(theme.palette, theme.paintBackground)
	loadingSpinner := spinner.New(
		spinner.WithSpinner(spinner.Dot),
		spinner.WithStyle(styles.accent),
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
		styles:           styles,
		icons:            newIconSet(options.Icons),
		themes:           options.Themes,
		preferredColor:   options.PreferredColorProfile,
		colorLocked:      options.ColorLocked,
		downloadProgress: make(map[string]map[string]transferProgress),
	}
}

// Init begins hydration without blocking terminal input.
func (m Model) Init() tea.Cmd {
	if m.first != nil {
		return nil // never start Syncthing by itself
	}
	return tea.Batch(
		hydrateCmd(m.ctx, m.client, m.generation, m.hydrationID),
		m.loadingSpinner.Tick,
	)
}

// Update applies terminal input and asynchronous operation results.
func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	updated, command := m.update(message)
	return updated.reportProgramStatus(command)
}

func (m Model) update(message tea.Msg) (Model, tea.Cmd) {
	if m.first != nil {
		if updated, command, handled := m.updateFirstStart(message); handled {
			return updated, command
		}
	}
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.overviewFilter.SetWidth(max(12, msg.Width/3))
		m.resizeEditor()
		m.resizeViewer()
		return m, nil
	case tea.KeyPressMsg:
		// Behind "Terminal too small" nothing can be seen, so only quitting works.
		if m.tooSmall() {
			if value := msg.String(); value != "q" && value != "ctrl+c" {
				return m, nil
			}
		}
		m.feedback, m.err = footerNote{}, nil
		return m.updateKey(msg)
	case tea.MouseClickMsg:
		if m.tooSmall() {
			return m, nil
		}
		m.feedback, m.err = footerNote{}, nil
		return m.updateMouseClick(msg)
	case ThemeReloadMsg:
		m.reloadTheme()
		return m, nil
	case tea.ColorProfileMsg:
		m.outputProfile = msg.Profile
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
	case scanAcceptedMsg:
		updated, command := m.updateOperation(msg.result)
		return updated, tea.Batch(command, waitLateScan(msg.result.generation, msg.late))
	case lateScanMsg:
		if msg.generation == m.generation && msg.err != nil && !errors.Is(msg.err, context.Canceled) {
			m.err = fmt.Errorf("folder scan failed: %w", msg.err)
		}
		return m, nil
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
	case hostVerifiedMsg:
		if msg.generation == m.generation {
			m.host = msg.capabilities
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

// Refresh cadence of the daemon state.
const (
	reconcileInterval   = 30 * time.Second // periodic full reload
	retryInterval       = 2 * time.Second  // after a failed reload or poll
	restartPollInterval = time.Second      // while waiting for a restart
	restartWaitLimit    = 2 * time.Minute
	// eventRefreshInterval spaces event-driven full reloads so a burst of
	// config or connection events costs one hydration, not one per batch.
	eventRefreshInterval = 2 * time.Second
)

// linkState is the daemon connection. Down covers connecting, offline, and
// stale; the header tells them apart by updatedAt and err.
type linkState int

const (
	linkDown linkState = iota
	linkOnline
	linkReconnect // connection settings changed; only a TUI restart reconnects
	linkShutdown
)

// ended reports a connection this TUI session will not re-establish.
func (l linkState) ended() bool { return l == linkReconnect || l == linkShutdown }

// restartWait tracks a requested daemon restart until a new start time shows.
type restartWait struct {
	start    time.Time
	deadline time.Time
}

func (m Model) updateHydration(msg hydrationMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.id != m.hydrationID {
		return m, nil
	}
	m.loading = false
	if m.feedback.text == refreshingFeedback {
		m.feedback = footerNote{}
	}
	if msg.err == nil && m.staleRead {
		m.staleRead, m.dirty = false, false
		return m.startHydration()
	}
	m.staleRead = false
	if msg.err != nil {
		m.link = linkDown
		m.linkErr = msg.err
		m.expireRestart()
		// Also before the first connection: Syncthing may still be starting.
		return m.scheduleReconcile(retryInterval)
	}
	m.rates, m.connectionRates = syncthing.RatesBetween(
		m.snapshot.Connections, msg.snapshot.Connections)
	m.snapshot = msg.snapshot
	m.link = linkOnline
	m.linkErr = nil
	m.updatedAt = time.Now()
	m.keepSelections()
	m.keepNoticeSelection()
	if m.restart != nil {
		if started := m.snapshot.System.StartTime; !started.IsZero() && !started.Equal(m.restart.start) {
			m.feedback = footerNote{text: "Syncthing restart completed", role: roleSuccess}
			m.operation = ""
			m.restart = nil
		} else {
			m.expireRestart()
		}
	}
	var commands []tea.Cmd
	if !m.polling {
		m.polling = true
		commands = append(commands,
			pollEventsCmd(m.ctx, m.client, m.generation, m.snapshot.Cursor))
	}
	reconcileDelay := reconcileInterval
	if m.restart != nil {
		reconcileDelay = restartPollInterval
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
	if !m.hostCheckStarted {
		m.hostCheckStarted = true
		commands = append(commands, verifyHostCmd(m.ctx, m.client, m.generation))
	}
	if m.activeTab == conflictsTab && !m.conflicts.loaded && m.task == nil {
		var load tea.Cmd
		m, load = m.loadConflicts("")
		commands = append(commands, load)
	}
	return m, tea.Batch(commands...)
}

// expireRestart stops waiting for a daemon that never started again, so the
// wait cannot block other actions forever.
func (m *Model) expireRestart() {
	if m.restart == nil || !time.Now().After(m.restart.deadline) {
		return
	}
	m.err = errors.New("restart was requested but a new daemon start was not observed")
	m.operation = ""
	m.restart = nil
}

func (m Model) updateEvents(msg eventsMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	m.polling = false
	if msg.err != nil {
		m.link = linkDown
		m.linkErr = msg.err
		return m.scheduleReconcile(retryInterval)
	}
	cursor := msg.cursor
	if cursor < m.snapshot.Cursor {
		return m.startHydration()
	}
	m.snapshot.Cursor = cursor
	reload := m.applyEvents(msg.events)
	m.polling = true
	poll := pollEventsCmd(m.ctx, m.client, m.generation, cursor)
	var refresh tea.Cmd
	switch {
	case msg.gap:
		m.downloadProgress = make(map[string]map[string]transferProgress)
		m.feedback = footerNote{text: "Event gap detected; rebuilding current state", role: roleWarning}
		m, refresh = m.startHydration()
	case reload:
		m, refresh = m.refreshSoon()
	}
	return m, tea.Batch(poll, refresh)
}

// refreshSoon starts a full reload, or defers it until eventRefreshInterval
// has passed since the last one.
func (m Model) refreshSoon() (Model, tea.Cmd) {
	if wait := time.Until(m.updatedAt.Add(eventRefreshInterval)); wait > 0 {
		return m.scheduleReconcile(wait)
	}
	return m.startHydration()
}

func (m Model) updateOperation(msg operationMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.name != m.operation {
		return m, nil
	}
	m.operation = ""
	// Only the confirm whose write this is closes; one the user has not
	// answered yet stays open.
	if confirm := m.confirm(); confirm != nil && confirm.busy &&
		msg.name == "confirm "+confirmVerbs[confirm.kind] {
		m.task = nil
	}
	if msg.err != nil {
		m.err = msg.err
		m.feedback = footerNote{text: msg.name + " failed", role: roleDanger}
		return m, nil
	}
	switch msg.lifecycle {
	case "shutdown":
		m.link = linkShutdown
		m.feedback = footerNote{text: "Syncthing shutdown completed", role: roleSuccess}
		m.generation++
		return m, nil
	case "restart":
		m.restart = &restartWait{
			start:    m.snapshot.System.StartTime,
			deadline: time.Now().Add(restartWaitLimit),
		}
		m.operation = "waiting for Syncthing restart"
		return m.startHydration()
	}
	m.feedback = footerNote{text: msg.success, role: roleSuccess}
	m.err = nil
	if msg.settle != nil {
		msg.settle(&m.snapshot)
	}
	// A read that started before this write would show the old state.
	m.staleRead = m.staleRead || m.loading
	return m.startHydration()
}

func (m Model) startHydration() (Model, tea.Cmd) {
	if m.link.ended() {
		return m, nil
	}
	if m.loading {
		m.dirty = true
		return m, nil
	}
	// Before the first connection the failure stays on screen during retries,
	// so the start screen does not flicker between loading and failed.
	if !m.updatedAt.IsZero() {
		m.linkErr = nil
	}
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

// pauseOperation names a pause or resume by what it does and to what.
func pauseOperation(paused bool, noun, name string) string {
	verb := "resuming"
	if paused {
		verb = "pausing"
	}
	return verb + " " + noun + " " + sanitize(name)
}

func (m Model) pauseSelected() (Model, tea.Cmd) {
	if m.activeTab != overviewTab || m.link != linkOnline {
		return m, nil
	}
	if refused, busy := m.slotTaken(); busy {
		return refused, nil
	}
	if m.focus == foldersFocus {
		folder, ok := m.selectedFolder()
		if !ok {
			return m, nil
		}
		paused := !folder.Paused
		m.operation = pauseOperation(paused, "folder", folderName(folder))
		return m, pauseCmd(m.ctx, m.generation, m.operation, "Folder", paused,
			func(ctx context.Context) error {
				return m.client.SetFolderPaused(ctx, folder.ID, paused)
			},
			func(snapshot *syncthing.Snapshot) {
				snapshot.Config.Folders = slices.Clone(snapshot.Config.Folders)
				for index := range snapshot.Config.Folders {
					if snapshot.Config.Folders[index].ID == folder.ID {
						snapshot.Config.Folders[index].Paused = paused
					}
				}
			})
	}
	device, ok := m.selectedDevice()
	if !ok || device.DeviceID == m.snapshot.System.MyID {
		return m, nil
	}
	paused := !device.Paused
	m.operation = pauseOperation(paused, "device", deviceName(device, false))
	return m, pauseCmd(m.ctx, m.generation, m.operation, "Device", paused,
		func(ctx context.Context) error {
			return m.client.SetDevicePaused(ctx, device.DeviceID, paused)
		},
		func(snapshot *syncthing.Snapshot) {
			snapshot.Config.Devices = slices.Clone(snapshot.Config.Devices)
			for index := range snapshot.Config.Devices {
				if snapshot.Config.Devices[index].DeviceID == device.DeviceID {
					snapshot.Config.Devices[index].Paused = paused
				}
			}
		})
}

func (m Model) scanSelected() (Model, tea.Cmd) {
	if m.activeTab != overviewTab || m.focus != foldersFocus || m.link != linkOnline {
		return m, nil
	}
	if refused, busy := m.slotTaken(); busy {
		return refused, nil
	}
	folder, ok := m.selectedFolder()
	if !ok {
		return m, nil
	}
	if folder.Paused {
		m.feedback = footerNote{text: sanitize(folderName(folder)) + " is paused; resume it with p to scan", role: roleWarning}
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
		m.folderID = moveSelected(m.filteredFolders(), m.folderID, delta, folderIdentity)
		return
	}
	m.deviceID = moveSelected(m.filteredDevices(), m.deviceID, delta, deviceIdentity)
}

func (m *Model) keepSelections() {
	m.folderID = moveSelected(m.filteredFolders(), m.folderID, 0, folderIdentity)
	m.deviceID = moveSelected(m.filteredDevices(), m.deviceID, 0, deviceIdentity)
}

func folderIdentity(folder syncthing.Folder) string { return folder.ID }
func deviceIdentity(device syncthing.Device) string { return device.DeviceID }

// moveSelected returns the identity delta rows from selected, wrapping around.
// A selection no longer listed moves relative to the first row; an empty list
// selects nothing.
func moveSelected[T any](items []T, selected string, delta int, identity func(T) string) string {
	if len(items) == 0 {
		return ""
	}
	index := max(0, slices.IndexFunc(items, func(item T) bool {
		return identity(item) == selected
	}))
	return identity(items[wrapIndex(index+delta, len(items))])
}

func (m Model) selectedFolder() (syncthing.Folder, bool) {
	index := slices.IndexFunc(m.snapshot.Config.Folders, func(folder syncthing.Folder) bool {
		return folder.ID == m.folderID
	})
	if index < 0 {
		return syncthing.Folder{}, false
	}
	return m.snapshot.Config.Folders[index], true
}

func (m Model) selectedDevice() (syncthing.Device, bool) {
	index := slices.IndexFunc(m.snapshot.Config.Devices, func(device syncthing.Device) bool {
		return device.DeviceID == m.deviceID
	})
	if index < 0 {
		return syncthing.Device{}, false
	}
	return m.snapshot.Config.Devices[index], true
}

// Err returns the last operational error after the program exits.
func (m Model) Err() error {
	for _, err := range []error{m.err, m.linkErr} {
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	return nil
}
