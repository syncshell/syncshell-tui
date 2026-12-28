// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"encoding/base64"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Program Status Protocol (OSC 7501): terminals such as Rex show on a tab
// whether the program is idle, working, waiting for the user or failed.
// https://www.superlogical.com/rex/docs/build/program-status.md
//
// One root record, sent on change; terminals ignore unknown OSC sequences.
// Messages hold counts, never names from other devices, so nothing untrusted
// reaches the terminal.
const programStatusClear = "\x1b]7501;state=clear\x1b\\"

// programStatus is one root record: idle, working, blocked or error.
type programStatus struct {
	state string
	msg   string
}

// sequence encodes the record; each report replaces the whole record.
func (s programStatus) sequence() string {
	parts := []string{"state=" + s.state, "app=syncshell-tui"}
	if s.state == "blocked" {
		parts = append(parts, "kind=question")
	}
	// A control character would make the terminal drop the whole report.
	if msg := strings.Join(strings.Fields(s.msg), " "); msg != "" {
		parts = append(parts, "msg="+base64.StdEncoding.EncodeToString([]byte(msg)))
	}
	return "\x1b]7501;" + strings.Join(parts, ":") + "\x1b\\"
}

// programStatus derives the record from what the header and lists show.
// Conflicts are not reported: they wait for the user but block no sync.
func (m Model) programStatus() programStatus {
	if m.first != nil {
		return m.firstStartStatus()
	}
	switch {
	case m.restart != nil:
		return programStatus{"working", "Restarting Syncthing"}
	case m.link == linkShutdown:
		return programStatus{"idle", "Syncthing is shut down"}
	case m.link == linkReconnect:
		return programStatus{"blocked", "Restart Syncshell TUI to reconnect"}
	case m.link != linkOnline && !m.updatedAt.IsZero():
		return programStatus{"error", "Lost the connection to Syncthing"}
	case m.link != linkOnline && m.linkErr != nil:
		return programStatus{"error", "Cannot reach Syncthing"}
	case m.link != linkOnline:
		return programStatus{"working", "Connecting to Syncthing"}
	}
	if m.snapshot.FolderStatus == nil && len(m.snapshot.Config.Folders) > 0 {
		return programStatus{"working", "Loading folder states"}
	}
	counts := map[string]int{}
	for _, folder := range m.snapshot.Config.Folders {
		counts[folderStateCode(folder, m.snapshot.FolderStatus[folder.ID])]++
	}
	offers := len(m.snapshot.PendingDevices)
	for _, pending := range m.snapshot.PendingFolders {
		offers += len(pending.OfferedBy)
	}
	folders := func(code ...string) int {
		total := 0
		for _, one := range code {
			total += counts[one]
		}
		return total
	}
	switch total := len(m.snapshot.Config.Folders); {
	case folders("stopped", "faileditems") > 0:
		return programStatus{"error", countNoun(folders("stopped", "faileditems"), "folder") + " with errors"}
	case offers > 0:
		return programStatus{"blocked", countNoun(offers, "offer") + " waiting for an answer"}
	case folders("syncing", "sync-preparing", "sync-waiting") > 0:
		return programStatus{"working", "Syncing " + countNoun(folders("syncing", "sync-preparing", "sync-waiting"), "folder")}
	case folders("scanning", "scan-waiting", "cleaning", "clean-waiting") > 0:
		return programStatus{"working", "Scanning " + countNoun(folders("scanning", "scan-waiting", "cleaning", "clean-waiting"), "folder")}
	case total > 0 && counts["paused"] == total:
		return programStatus{"idle", "All folders paused"}
	case counts["device-waiting"] > 0:
		return programStatus{"idle", countNoun(counts["device-waiting"], "folder") + " waiting for a device"}
	case counts["outofsync"] > 0:
		return programStatus{"idle", countNoun(counts["outofsync"], "folder") + " out of sync"}
	}
	return programStatus{"idle", "Up to date"}
}

func countNoun(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

// reportProgramStatus adds the report to an update's command when the record
// changed, and clears it before the program quits so no error outlives it.
func (m Model) reportProgramStatus(command tea.Cmd) (Model, tea.Cmd) {
	if m.quitting {
		if m.statusSent == "" || m.statusSent == programStatusClear {
			return m, command
		}
		m.statusSent = programStatusClear
		// In order: the clear must reach the output before the program ends.
		return m, tea.Sequence(tea.Raw(programStatusClear), command)
	}
	sequence := m.programStatus().sequence()
	if sequence == m.statusSent {
		return m, command
	}
	m.statusSent = sequence
	return m, tea.Batch(command, tea.Raw(sequence))
}
