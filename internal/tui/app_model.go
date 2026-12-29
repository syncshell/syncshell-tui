// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

// Package tui is the Bubble Tea terminal interface for one Syncthing daemon.
//
// One Model owns all state, so files are grouped by screen region rather than
// split into packages:
//
//   - app_: the model, loading and events, tracked writes, input, the first
//     start, and the screen around the regions
//   - header, body_overview_, body_conflicts_, body_notifications_, footer:
//     the regions of the main screen, top to bottom
//   - overlay_: tasks drawn over the body, such as menus and viewers
//   - editor and form: the overlay that edits configuration, and its fields
//   - shared_: theme, icons, status colors, and text helpers
package tui

import (
	"context"
	"errors"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/syncshell/syncshell-tui/internal/localfiles"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

const (
	overviewTab = iota
	notificationsTab
	conflictsTab // last, as it is in beta
)

const (
	filesFocus = iota
	foldersFocus
	devicesFocus
)

// Model is the single owner of application and presentation state.
type Model struct {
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
	requestID   int64 // last one of a view, so that the next view cannot take its answer
	refreshDue  bool  // an event asked for a reload that has not started yet

	// Daemon state and connection health.
	snapshot         syncthing.Snapshot
	rates            syncthing.TransferRates
	ratesFrom        syncthing.Connections // what the next rates are counted from
	ratesKnown       bool
	ratesAsked       bool
	progressDue      bool // read all of it, not only what is missing
	progressAsked    map[string]bool
	progressWaits    map[string]bool // devices that nothing is known of yet
	progressID       int64
	progressStop     context.CancelFunc // of a read that runs
	connectionRates  map[string]syncthing.TransferRates
	downloadProgress map[string]map[string]transferProgress
	// unchanged: the last message left the screen as it was, so View returns
	// the one it has. At the start that saves two of three redraws, most of
	// them for the terminal's answers about its colors.
	unchanged bool
	screen    *drawnScreen

	updatedAt time.Time
	loading   bool
	dirty     bool
	polling   bool
	link      linkState
	restart   *restartWait

	// Workspace selection and layout.
	activeTab      int
	focus          int
	region         focusRegion
	overviewFilter textinput.Model
	detailSection  int
	memory         remembered
	memoryPath     string
	folderID       string
	deviceID       string
	noticeID       string
	conflicts      conflictState
	files          filesState
	moved          [paneKinds]int // the line between the panes, in columns
	movedRows      [paneKinds]int // the same for one above the other
	split          int            // where it starts, in percent
	tabOrder       []int          // the tabs from left to right
	viewOrder      []int          // the views of the overview
	noMouse        bool
	readOnly       bool
	settings       Settings
	ctrlEnter      bool // the terminal tells ctrl+enter from enter
	width          int
	height         int

	// Presentation.
	loadingSpinner spinner.Model
	ticking        bool // a tick of the spinner is on its way
	styles         styleSet
	icons          iconSet
	findFont       func(context.Context) bool
	iconsFound     bool // the icons were detected, not asked for
	iconsAuto      bool // the terminal may still say that it has Nerd Font icons
	themes         *ThemeCatalog
	preferredColor colorprofile.Profile
	colorLocked    bool
	outputProfile  colorprofile.Profile // what the terminal gets, from Bubble Tea
	terminal       themeSource          // what the terminal says of its colors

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

	intro *introState

	version string // of Syncshell TUI

	// first is set while Syncthing never ran; client is nil until it is found.
	first *firstStartState
}

// Options controls terminal presentation choices.
type Options struct {
	Version               string
	Icons                 IconProfile
	IconsAuto             bool // Icons was detected, not asked for
	Themes                *ThemeCatalog
	PreferredColorProfile colorprofile.Profile
	ColorLocked           bool
	Intro                 bool                       // show the logo after the start
	Settings              Settings                   // of tui.toml
	Problems              []string                   // what is wrong in there
	FindFont              func(context.Context) bool // looks for Nerd Font icons, or nil
	Memory                string                     // the file for what is remembered, or none
}

// New creates a root model for one selected Syncthing instance.
func New(parent context.Context, selected Client, options Options) Model {
	ctx, cancel := context.WithCancel(parent)
	overviewFilter := newInput(lipgloss.Style{})
	overviewFilter.Placeholder = "folder or device"
	m := Model{
		ctx:              ctx,
		cancel:           cancel,
		client:           selected,
		generation:       1,
		hydrationID:      1,
		loading:          true,
		focus:            filesFocus,
		region:           focusMaster,
		overviewFilter:   overviewFilter,
		memory:           readMemory(options.Memory),
		memoryPath:       options.Memory,
		width:            80,
		height:           24,
		conflicts:        newConflictState(),
		files:            newFilesState(),
		loadingSpinner:   spinner.New(spinner.WithSpinner(spinner.Dot)),
		ticking:          true, // from Init
		icons:            newIconSet(options.Icons),
		findFont:         options.FindFont,
		iconsFound:       options.IconsAuto,
		iconsAuto:        options.IconsAuto && options.Icons != IconNerd,
		themes:           options.Themes,
		version:          options.Version,
		preferredColor:   options.PreferredColorProfile,
		colorLocked:      options.ColorLocked,
		downloadProgress: make(map[string]map[string]transferProgress),
		screen:           &drawnScreen{},
	}
	if options.Intro {
		m.intro = &introState{}
	}
	m.applySettings(options)
	if m.findFont != nil && m.memory.NerdFont != nil && *m.memory.NerdFont {
		m.icons = newIconSet(IconNerd)
	}
	m.resizeFilters()
	m.restyle()
	return m
}

// Init begins hydration without blocking terminal input.
func (m Model) Init() tea.Cmd {
	// Bubble Tea reads the size once and listens for changes only after the
	// first view; a tiling window manager resizes a new window in between.
	terminal := tea.Batch(requestTerminalColors(), tea.RequestWindowSize)
	if m.iconsAuto {
		terminal = tea.Batch(terminal, tea.RequestTerminalVersion)
	}
	if m.findFont != nil {
		terminal = tea.Batch(terminal, m.findFontCmd())
	}
	if m.first != nil {
		return terminal // never start Syncthing by itself
	}
	return tea.Batch(
		func() tea.Msg { return introMsg{} },
		firstHydrationCmd(m.ctx, m.client, m.generation, m.hydrationID),
		m.loadingSpinner.Tick,
		terminal,
	)
}

// Update applies terminal input and asynchronous operation results.
func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	m.unchanged = false
	updated, command := m.update(message)
	updated, follow := updated.followFiles()
	if follow != nil {
		updated.unchanged = false
		command = tea.Batch(command, follow)
	}
	if !updated.unchanged {
		updated.screen.current = false
	}
	if updated.spinning() && !updated.ticking {
		updated.ticking = true
		command = tea.Batch(command, updated.loadingSpinner.Tick)
	}
	return updated.reportProgramStatus(command)
}

// spinning reports that the spinner is on the screen. Otherwise it stands
// still, as each step draws the screen again.
func (m Model) spinning() bool {
	if m.first != nil {
		return false
	}
	return m.loading && m.updatedAt.IsZero() || m.operation != "" || m.conflicts.loading
}

func (m Model) update(message tea.Msg) (Model, tea.Cmd) {
	if updated, command, handled := m.updateTerminalColors(message); handled {
		return updated, command
	}
	if m.first != nil {
		if updated, command, handled := m.updateFirstStart(message); handled {
			return updated, command
		}
	}
	switch msg := message.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg:
		m.intro = nil
	case introMsg:
		return m.updateIntro()
	case tea.KeyboardEnhancementsMsg:
		m.ctrlEnter = msg.SupportsKeyDisambiguation()
		return m, nil
	case fileListMsg:
		return m.updateFileList(msg)
	case fileInfoDueMsg:
		return m.updateFileInfoDue(msg)
	case fileInfoMsg:
		return m.updateFileInfo(msg)
	case fileSearchDueMsg:
		return m.updateFileSearchDue(msg)
	case fileSearchMsg:
		return m.updateFileSearch(msg)
	case fileOpenedMsg:
		return m.updateFileOpened(msg)
	case nerdFontMsg:
		return m.updateNerdFont(msg.found), nil
	case tea.TerminalVersionMsg:
		if m.iconsAuto && bringsNerdFont(msg.Name) {
			m.icons, m.iconsAuto = newIconSet(IconNerd), false // no font can say otherwise
			return m, nil
		}
		m.unchanged = true
		return m, nil
	}
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resizeFilters()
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
	case tea.PasteMsg:
		if m.tooSmall() || !m.textInputFocused() {
			return m, nil
		}
		m.feedback, m.err = footerNote{}, nil
		return m.paste(msg)
	case tea.MouseClickMsg:
		if m.tooSmall() {
			return m, nil
		}
		m.feedback, m.err = footerNote{}, nil
		return m.updateMouseClick(msg)
	case spinner.TickMsg:
		if m.spinning() {
			var command tea.Cmd
			m.loadingSpinner, command = m.loadingSpinner.Update(msg)
			return m, command
		}
		m.ticking = false
		m.unchanged = true
		return m, nil
	case hydrationMsg:
		return m.updateHydration(msg)
	case eventsMsg:
		return m.updateEvents(msg)
	case operationMsg:
		return m.updateOperation(msg)
	case conflictsMsg:
		return m.updateConflicts(msg)
	case conflictRestoredMsg:
		return m.updateConflictRestored(msg)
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
	case bulkMsg:
		return m.updateBulk(msg)
	case ignoredMsg:
		return m.updateIgnored(msg)
	case progressMsg:
		return m.updateProgress(msg)
	case ratesDueMsg:
		return m.updateRatesDue(msg)
	case ratesMsg:
		return m.updateRates(msg)
	case reconcileMsg:
		if msg.generation == m.generation && msg.id == m.reconcileID {
			return m.startHydration()
		}
	}
	m.unchanged = true
	return m, nil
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
