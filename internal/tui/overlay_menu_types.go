// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

// actionKind identifies one menu command. Display labels stay free to change
// because no behavior depends on them.
type actionKind uint8

const (
	_ actionKind = iota // the zero value is not a command

	// Editors and pickers.
	actionTUITheme
	actionSelectTheme
	actionSettings
	actionAdvancedSettings
	actionEditFolder
	actionAddFolder
	actionEditDevice
	actionAddDevice
	actionEditFolderSharing
	actionSettingsLDAP
	actionDefaultFolder
	actionDefaultDevice
	actionDefaultIgnores
	actionIgnores

	// Content views.
	actionNeededItems
	actionFailedItems
	actionLocalChanges
	actionRemoteNeeded
	actionVersions
	actionRecentChanges
	actionDiagnostics
	actionLogs
	actionAbout
	actionIdentification
	actionIgnoredEntries
	actionOpenConflictFolder

	// Immediate writes.
	actionPauseFolders
	actionResumeFolders
	actionPauseDevices
	actionResumeDevices
	actionScanAll

	// Writes behind a confirmation.
	actionRemoveFolder
	actionRemoveDevice
	actionOverride
	actionRevert
	actionRestart
	actionShutdown
	actionRestoreConflict

	// Answers to the selected notice.
	actionNoticeSettings
	actionNoticeRestart
	actionNoticeAddDevice
	actionNoticeAddFolder
	actionNoticeShare
	actionNoticeIgnore
	actionNoticeDismiss
	actionNoticeAcknowledge
	actionNoticeYes
	actionNoticeNo
	actionNoticeEnableCrashReporting
	actionNoticeDisableCrashReporting
)

// actionEntry is one menu row. target and index carry the kinds that act on a
// named resource or a positional conflict copy.
type actionEntry struct {
	label  string
	kind   actionKind
	target string
	index  int
}

type actionMenu struct {
	title   string
	entries []actionEntry
	index   int
	// subject is the selection the menu acts on, such as "folder:<id>". A
	// refresh can move the selection while the menu is open; the menu then
	// refuses rather than act on another item. Empty for global menus.
	subject string
}

type confirmState struct {
	title  string
	detail string
	kind   actionKind
	target string
	path   string // conflict copy to restore, within the target group
	index  int
	busy   bool
}
