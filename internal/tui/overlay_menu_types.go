// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

// actionKind identifies one menu command. Display labels stay free to change
// because no behavior depends on them.
type actionKind uint8

const (
	_ actionKind = iota // the zero value is not a command

	// Editors and pickers.
	actionTUITheme
	actionIcons
	actionOpenTree
	actionOpenFile
	actionOpenFileFolder
	actionShowFile
	actionFolderDetails
	actionOpenFolder
	actionShowCode
	actionRescanFiles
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
	actionOpenConflictFile
	actionOpenConflictFolder
	actionCompareConflict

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
	actionKeepVersion
	actionChooseCopy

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

// actionEntry is one menu row. target names the resource or conflict copy.
type actionEntry struct {
	label  string
	kind   actionKind
	target string
	then   actionKind // of actionChooseCopy: what to do with the chosen one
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
