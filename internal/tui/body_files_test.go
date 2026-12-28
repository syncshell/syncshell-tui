// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/filetree"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

const (
	aFile      = "FILE_INFO_TYPE_FILE"
	aDirectory = "FILE_INFO_TYPE_DIRECTORY"
)

// filesModel shows two folders. docs has work/plan.txt, work/old and notes.txt.
func filesModel() (Model, *fakeClient) {
	client := &fakeClient{tree: map[string][]syncthing.BrowseEntry{
		"":     {{Name: "work", Type: aDirectory}, {Name: "notes.txt", Type: aFile, Size: 2048}},
		"work": {{Name: "old", Type: aDirectory}, {Name: "plan.txt", Type: aFile, Size: 10}},
	}}
	m := slotModel()
	m.client = client
	shared := []syncthing.FolderDevice{{DeviceID: "LOCAL"}, {DeviceID: "LAPTOP"}}
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs", Label: "docs", Devices: shared}, {ID: "music", Label: "music", Devices: shared}}
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL", Name: "here"}, {DeviceID: "LAPTOP", Name: "laptop"}}
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle", LocalFiles: 2}, "music": {State: "idle"}}
	m.keepSelections()
	return m, client
}

// press sends keys and lets every answer come. Timers run in simulated time.
func press(m Model, keys ...string) Model {
	named := map[string]tea.KeyPressMsg{"enter": {Code: tea.KeyEnter}, "ctrl+enter": {Code: tea.KeyEnter, Mod: tea.ModCtrl},
		"esc": {Code: tea.KeyEscape}, "space": {Code: tea.KeySpace, Text: " "},
		"tab": {Code: tea.KeyTab}, "shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}}
	for _, key := range keys {
		message, ok := named[key]
		if !ok {
			message = keyPress([]rune(key)[0])
		}
		m = settle(m, message)
	}
	return m
}

func settle(m Model, message tea.Msg) Model {
	next, command := m.Update(message)
	m = next.(Model)
	for pending := []tea.Cmd{command}; len(pending) > 0; pending = pending[1:] {
		if pending[0] == nil {
			continue
		}
		switch answer := pending[0]().(type) {
		case tea.BatchMsg:
			pending = append(pending, answer...)
		case fileListMsg, fileInfoDueMsg, fileInfoMsg, fileSearchDueMsg, fileSearchMsg, fileOpenedMsg:
			next, command := m.Update(answer)
			m = next.(Model)
			pending = append(pending, command)
		}
	}
	return m
}

func TestTreeMovesInAndOut(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, _ := filesModel()
		for _, step := range []struct{ key, chosen, view string }{
			{"shift+tab", "docs:", "[Files]"},
			{"l", "docs:", "[Files]"},              // unfolds docs
			{"l", "docs:work", "[Files]"},          // to the first in it
			{"l", "docs:work", "[Files]"},          // unfolds work
			{"l", "docs:work/old", "[Files]"},      // deeper
			{"j", "docs:work/plan.txt", "[Files]"}, // down
			{"l", "docs:work/plan.txt", "[Details]"},
			{"h", "docs:work/plan.txt", "[Files]"},
			{"h", "docs:work", "[Files]"}, // to the parent
			{"h", "docs:work", "[Files]"}, // folds it
			{"h", "docs:", "[Files]"},
			{"h", "docs:", "[Files]"}, // folds docs
			{"h", "docs:", "[Files]"}, // and stays
			{"tab", "docs:", "[Folders]"}, {"shift+tab", "docs:", "[Files]"},
			{"G", "music:", "[Files]"}, {"j", "music:", "[Files]"}, {"g", "docs:", "[Files]"},
			{"space", "docs:", "[Files]"}, {"j", "docs:work", "[Files]"}, {"enter", "docs:work", "[Details]"},
			{"shift+tab", "docs:work", "[Files]"}, {"shift+tab", "docs:work", "[Devices]"},
		} {
			m = press(m, step.key)
			shown := screen(m)
			if got := m.files.chosen.folder + ":" + m.files.chosen.path; got != step.chosen || !strings.Contains(shown, step.view) {
				t.Fatalf("after %s: chosen %s, want %s in %s\n%s", step.key, got, step.chosen, step.view, shown)
			}
		}
	})
}

// From the list or from the details, a folder opens in the tree unfolded.
func TestFolderOpensInTheTree(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{
		"enter twice": {"j", "enter", "enter"}, "from the details": {"j", "l", "enter"},
		"there and back": {"j", "enter", "enter", "enter", "enter", "enter", "enter"},
	} {
		synctest.Test(t, func(t *testing.T) {
			m, _ := filesModel()
			m = press(m, keys...)
			if !m.onFiles() || m.region != focusMaster || m.files.chosen != (fileKey{folder: "music"}) || !strings.Contains(screen(m), "notes.txt") {
				t.Errorf("%s: chosen %v\n%s", name, m.files.chosen, screen(m))
			}
			if m = press(m, "tab"); m.folderID != "music" {
				t.Errorf("%s: the list went back to %s", name, m.folderID)
			}
		})
	}
}

// Beside a folder and its files stand the way to the other view and the way out.
// Ctrl+Enter leaves the TUI from everywhere and never changes the view.
func TestEnterStaysAndCtrlEnterLeaves(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, _ := filesModel()
		m.ctrlEnter = true
		m = press(m, "j")
		folders := screen(m)
		for _, want := range []string{"Open in [Files] view  (enter)", "Open in file manager  (ctrl+enter)"} {
			if !strings.Contains(folders, want) {
				t.Errorf("no %q in\n%s", want, folders)
			}
		}
		tree := press(m, "enter", "enter")
		shown := screen(tree)
		first, second := strings.Index(shown, "Open in [Folders] view  (enter)"), strings.Index(shown, "Open in file manager    (ctrl+enter)")
		if first < 0 || second < first {
			t.Errorf("the actions of a folder in the tree:\n%s", shown)
		}
		if view := ansi.Strip(tree.fileDetailView(60)); !regexp.MustCompile(`file manager.*\n\s*\n.*Local State`).MatchString(view) {
			t.Errorf("no blank line behind the actions:\n%s", view)
		}
		for name, start := range map[string]Model{"folders": m, "tree": tree, "details": press(m, "l")} {
			for _, key := range []string{"ctrl+enter", "o"} {
				left := press(start, key)
				if left.focus != start.focus || left.region != start.region || !strings.Contains(left.feedback.text, "music") {
					t.Errorf("%s in %s: view %d, note %q", key, name, left.focus, left.feedback.text)
				}
			}
		}
		// A filter of the folders must not hide the one that the tree is at.
		tree.overviewFilter.SetValue("docs")
		if back := press(tree, "enter", "enter"); back.focus != foldersFocus || back.folderID != "music" || !strings.Contains(screen(back), "music") {
			t.Errorf("back at %q:\n%s", back.folderID, screen(back))
		}
		tree.snapshot.System.MyID, tree.height = "MFZWI3D-BONSGYC-YLTMRWG-C43ENR5-QXGZDMM-FZWI3DP-BONSGYY-LTMRWAD", 45
		folder := press(tree, "enter", "enter")
		for name, start := range map[string]Model{"files": tree, "folders": folder} {
			code, _ := chooseEntry(t, press(start, "a"), "Show QR code")
			byKeys := press(start, "enter", "k") // around the end, the code stays closed
			if !strings.Contains(screen(code), "██ ▄▄▄▄▄ ██") || strings.Contains(screen(byKeys), "██ ▄▄▄▄▄ ██") ||
				!strings.Contains(screen(press(byKeys, "enter")), "██ ▄▄▄▄▄ ██") || strings.Contains(screen(press(code, "h")), "██ ▄▄▄▄▄ ██") {
				t.Errorf("the code in %s:\n%s", name, screen(code))
			}
		}
		// A file and a device have no second view.
		file := press(tree, "l", "j", "enter")
		device := press(m, "tab", "enter")
		if !file.onFiles() || file.region != focusDetail || device.focus != devicesFocus || device.region != focusDetail {
			t.Errorf("enter on a file: view %d, on a device: view %d", file.focus, device.focus)
		}
	})
}

func TestTreeShowsStatesAndBothVersions(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, client := filesModel()
		client.needed = []syncthing.FileItem{{Name: "work/plan.txt", Type: aFile, Size: 11}}
		m.snapshot.FolderStatus["docs"] = syncthing.FolderStatus{State: "idle", NeedTotalItems: 1}
		client.files = map[string]syncthing.FileInfo{"work/plan.txt": {
			Local:  &syncthing.IndexFile{Name: "work/plan.txt", Size: 10, Version: []string{"A:1"}, ModifiedBy: "LOCAL"},
			Global: &syncthing.IndexFile{Name: "work/plan.txt", Size: 11, Version: []string{"A:1", "B:1"}, ModifiedBy: "LAPTOP"},
			Availability: []struct {
				ID string `json:"id"`
			}{{"LAPTOP"}},
		}}
		m = press(m, "enter", "enter", "l")
		if shown := screen(m); !strings.Contains(shown, "1 item out of sync") || strings.Contains(shown, "Up to Date  ") {
			t.Fatalf("the directory does not lead to the file:\n%s", shown)
		}
		m = press(m, "l", "l", "j")
		shown := screen(m)
		for _, want := range []string{"Out of Sync", "Open in default app", "This computer", "All devices", "≠", "11 B", "Can be fetched from", "laptop"} {
			if !strings.Contains(shown, want) {
				t.Errorf("no %q in\n%s", want, shown)
			}
		}
	})
}

// A held key passes many files; Syncthing is asked only about the last.
func TestPassingFilesAsksOnlyAboutTheLast(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, client := filesModel()
		client.tree[""] = nil
		for _, name := range []string{"a", "b", "c", "d", "e"} {
			client.tree[""] = append(client.tree[""], syncthing.BrowseEntry{Name: name, Type: aFile})
		}
		m = press(m, "enter", "enter")
		var commands []tea.Cmd
		for range 5 {
			next, command := m.Update(keyPress('j'))
			m = next.(Model)
			commands = append(commands, command)
		}
		for _, command := range commands {
			m = settleCommand(m, command)
		}
		if !slices.Equal(client.asked, []string{"e"}) {
			t.Errorf("asked about %q", client.asked)
		}
	})
}

func settleCommand(m Model, command tea.Cmd) Model {
	if command == nil {
		return m
	}
	return settle(m, command())
}

// Totals that change mean other files: what is unfolded is read again.
func TestTreeFollowsTheFolder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, client := filesModel()
		m = press(m, "enter", "enter", "j", "j")
		client.tree[""] = client.tree[""][:1] // notes.txt is gone
		m.snapshot.FolderStatus["docs"] = syncthing.FolderStatus{State: "idle", LocalFiles: 1}
		m = settle(m, tea.WindowSizeMsg{Width: 120, Height: 36})
		row, _ := m.chosenFile()
		if shown := screen(m); strings.Contains(shown, "notes.txt") || row.key != (fileKey{folder: "docs"}) {
			t.Errorf("chosen %v in\n%s", row.key, shown)
		}
	})
}

func TestSearchFindsAFileAndShowsItsPlace(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"work/deep/holiday-plan.txt", "work/other.txt", "notes.txt"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, client := filesModel()
	client.config = filepath.Join(root, "config.xml")
	m.snapshot.Config.Folders[0].Path, m.snapshot.Config.Folders[1].Path = root, t.TempDir()
	m = press(m, "enter", "enter", "/", "h", "l", "d", "y")
	if len(m.files.hits) != 1 || m.files.chosen.path != "work/deep/holiday-plan.txt" || !strings.Contains(screen(m), "docs/work/deep") {
		t.Fatalf("hits %v\n%s", m.files.hits, screen(m))
	}
	m = press(m, "enter", "enter", "j", "j", "enter") // details, "Show in file tree"
	if m.files.searching() || m.region != focusMaster || !strings.Contains(screen(m), "holiday-plan.txt") ||
		!m.files.open[fileKey{"docs", "work/deep"}] {
		t.Errorf("not shown in the tree:\n%s", screen(m))
	}
	if m = press(m, "/", "z", "z", "z", "esc"); m.files.searching() || m.textInputFocused() {
		t.Error("esc does not end the search")
	}
	time.Sleep(0)
}

func TestTreeKeepsTheScreenInShape(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, client := filesModel()
		client.tree[""] = append(client.tree[""], syncthing.BrowseEntry{Name: strings.Repeat("a very long name ", 20), Type: aFile},
			syncthing.BrowseEntry{Name: "evil\x1b[31m\nname", Type: aFile}, syncthing.BrowseEntry{Name: "日本語のとても長い名前のファイル.txt", Type: aFile})
		client.needed = []syncthing.FileItem{{Name: strings.Repeat("a very long name ", 20)}}
		m.snapshot.FolderStatus["docs"] = syncthing.FolderStatus{State: "idle", NeedTotalItems: 1}
		m = press(m, "enter", "enter")
		for range 7 {
			m = press(m, "j")
			for _, size := range [][2]int{{60, 16}, {79, 24}, {100, 20}, {120, 36}, {220, 60}} {
				for _, region := range []focusRegion{focusMaster, focusDetail} {
					m.width, m.height, m.region = size[0], size[1], region
					m.screen.current = false
					lines := strings.Split(m.View().Content, "\n")
					for _, line := range lines {
						if got := width(line); got != size[0] || len(lines) != size[1] {
							t.Fatalf("%v: %d lines, %d columns: %q", size, len(lines), got, line)
						}
					}
				}
			}
			m.width, m.height, m.region = 120, 36, focusMaster
		}
	})
}

// Five unfolded directories of a thousand files each.
func BenchmarkTreeKey(b *testing.B) {
	m, client := filesModel()
	for _, directory := range []string{"", "d0", "d1", "d2", "d3", "d4"} {
		client.tree[directory] = nil
		for index := range 1000 {
			client.tree[directory] = append(client.tree[directory], syncthing.BrowseEntry{Name: fmt.Sprintf("file-%04d.txt", index), Type: aFile})
		}
	}
	for index := range 5 {
		name := fmt.Sprintf("d%d", index)
		client.tree[""] = append(client.tree[""], syncthing.BrowseEntry{Name: name, Type: aDirectory})
		m.files.open[fileKey{"docs", name}] = true
	}
	m = press(m, "enter", "enter")
	for b.Loop() {
		next, _ := m.Update(keyPress('j'))
		m = next.(Model)
		_ = m.View()
	}
}

// The dot of a folder means the same as those of its files: a yellow one above
// green files looked wrong while the folder was only scanned.
func TestDotOfAFolderSaysWhetherItIsInSync(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		status syncthing.FolderStatus
		paused bool
		state  string
		dot    filetree.Role
	}{
		"scanning":           {syncthing.FolderStatus{State: "scanning"}, false, "Scanning", filetree.Success},
		"scanning and needs": {syncthing.FolderStatus{State: "scanning", NeedTotalItems: 1}, false, "Scanning", filetree.Warning},
		"up to date":         {syncthing.FolderStatus{State: "idle"}, false, "", filetree.Success},
		"failed":             {syncthing.FolderStatus{State: "idle", Errors: 1}, false, "Failed Items", filetree.Danger},
		"paused":             {syncthing.FolderStatus{State: "idle"}, true, "Paused", filetree.Muted},
		"paused and failed":  {syncthing.FolderStatus{State: "idle", Errors: 1}, true, "Paused", filetree.Muted},
		"syncing and failed": {syncthing.FolderStatus{State: "syncing", Errors: 1, NeedTotalItems: 9}, false, "Syncing", filetree.Danger},
		"only waits":         {syncthing.FolderStatus{State: "idle", Errors: 2, Waiting: 2, NeedTotalItems: 2}, false, "Waiting for a Device", filetree.Warning},
		"waits and syncs":    {syncthing.FolderStatus{State: "syncing", Errors: 2, Waiting: 2, NeedTotalItems: 2}, false, "Syncing", filetree.Warning},
		"waits and failed":   {syncthing.FolderStatus{State: "idle", Errors: 3, Waiting: 2, NeedTotalItems: 3}, false, "Failed Items", filetree.Danger},
	} {
		m, _ := filesModel()
		m.snapshot.Config.Folders[0].Paused = test.paused
		m.snapshot.FolderStatus["docs"] = test.status
		if row := m.topRow(m.snapshot.Config.Folders[0]); row.entry.State != test.state || row.entry.Sync != test.dot {
			t.Errorf("%s: %q with dot %d, want %q with %d", name, row.entry.State, row.entry.Sync, test.state, test.dot)
		}
	}
}

// The folder that a file is in stands behind its name, without the way there.
func TestDetailsSayWhereAFileIs(t *testing.T) {
	t.Parallel()
	m, _ := filesModel()
	m.snapshot.Config.Folders[0].Path = "/home/docs"
	folder := m.snapshot.Config.Folders[0]
	for _, test := range []struct {
		path  string
		width int
		want  []string
	}{
		{"plan.txt", 60, []string{" plan.txt  ■ docs"}},
		{"work/taxes/plan.txt", 60, []string{" plan.txt  ■ taxes"}},
		{"work/a-folder-with-a-long-name/plan.txt", 34, []string{" plan.txt", " ■ a-folder-with-a-long-name"}},
		{"", 60, []string{" .  ■ home"}},
		{"work/taxes/a-very-long-name-of-a-file.txt", 40, []string{" a-very-long-name-of-a-file.txt", " ■ taxes"}},
	} {
		row := fileRow{key: fileKey{folder: folder.ID, path: test.path}, entry: filetree.Entry{Name: path.Base(test.path)}}
		var got []string
		for _, line := range m.fileHead(row, test.width) {
			if ansi.StringWidth(line) > test.width {
				t.Errorf("%s: %q is wider than %d", test.path, ansi.Strip(line), test.width)
			}
			got = append(got, ansi.Strip(line))
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s in %d columns: %q, want %q", test.path, test.width, got, test.want)
		}
	}
}

// The sign compares the versions, not only their sizes.
func TestSignStandsBetweenTheVersions(t *testing.T) {
	t.Parallel()
	m, _ := filesModel()
	for width := 44; width <= 120; width++ {
		for _, line := range m.versionLines(width) {
			line = ansi.Strip(line)
			if strings.ContainsAny(line, "=≠") != strings.Contains(line, "All devices") || ansi.StringWidth(line) > width {
				t.Fatalf("%d columns: %q", width, line)
			}
		}
	}
}

// The numbers come first and are underlined. A state with an amount below it
// stands in line, and the amount is not in the color of a state.
func TestDetailsOfAFolderInTheTree(t *testing.T) {
	t.Parallel()
	m, _ := filesModel()
	m = sendAll(m, tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	m.focus, m.snapshot.Config.Folders[0].Type = filesFocus, "sendonly"
	m.chooseFile(fileKey{folder: "docs"})
	m.snapshot.FolderStatus["docs"] = syncthing.FolderStatus{State: "idle", Errors: 8, NeedTotalItems: 1, NeedBytes: 2150, LocalFiles: 3}
	view := m.fileDetailView(70)
	underlined := lipgloss.NewStyle().Inherit(m.styles.text).Underline(true)
	for _, want := range []string{"Failed: 8 items", "Out of sync: 1 item, 2.1 KiB"} {
		if !strings.Contains(view, underlined.Render(want)) {
			t.Errorf("%q is no heading in %q", want, view)
		}
	}
	plain := strings.Split(ansi.Strip(view), "\n")
	var order []string
	for _, line := range plain {
		for _, start := range []string{" ⌂ Local State", "   ◕ Failed Items", "   Failed: 8", "   Out of sync: 1", "   Some items could", "   Send only:", "   3 files", "   ", " ⊞ QR code"} {
			if strings.HasPrefix(line, start) {
				order = append(order, start)
			}
		}
	}
	if strings.Join(slices.DeleteFunc(slices.Clone(order), func(start string) bool { return start == "   " }), "") !=
		" ⌂ Local State   ◕ Failed Items   Failed: 8   Out of sync: 1   Some items could   Send only:   3 files ⊞ QR code" {
		t.Errorf("lines %q in\n%s", order, strings.Join(plain, "\n"))
	}
	if strings.Contains(view, m.styles.success.Render("●")) || strings.Contains(view, m.styles.success.Render("⌂")) {
		t.Error("something is green in a folder with failed items")
	}
}

func TestUnscannedFolderClaimsNothing(t *testing.T) {
	t.Parallel()
	m, _ := filesModel()
	folder := m.snapshot.Config.Folders[0]
	m.snapshot.FolderStatus["docs"] = syncthing.FolderStatus{State: "idle"}
	for name, test := range map[string]struct {
		stats map[string]syncthing.FolderStats
		dot   filetree.Role
	}{
		"not read yet":  {nil, filetree.Success},
		"never scanned": {map[string]syncthing.FolderStats{"docs": {}}, filetree.Muted},
		"scanned":       {map[string]syncthing.FolderStats{"docs": {LastScan: time.Now()}}, filetree.Success},
	} {
		m.snapshot.FolderStats = test.stats
		if got := m.topRow(folder).entry.Sync; got != test.dot {
			t.Errorf("%s: dot %d, want %d", name, got, test.dot)
		}
	}
}

// The code opens with another step down or with enter, and is gone as soon as
// one goes anywhere else.
func TestCodeOpensAndClosesByItself(t *testing.T) {
	t.Parallel()
	const id = "MFZWI3D-BONSGYC-YLTMRWG-C43ENR5-QXGZDMM-FZWI3DP-BONSGYY-LTMRWAD"
	synctest.Test(t, func(t *testing.T) {
		m, _ := filesModel()
		m.width, m.height, m.focus = 120, bannerHeight, filesFocus
		m.snapshot.System.MyID = id
		m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: id, Name: "laptop"}}
		m.chooseFile(fileKey{folder: "docs"})
		m.region = focusDetail
		shows := func(m Model) bool { return strings.Contains(screen(m), ansi.Strip(qrLines(id)[3])) }
		for _, step := range []struct {
			key  string
			row  int
			open bool
		}{
			{"j", -1, false}, {"j", treeLocal, false}, {"j", treeCode, false}, {"j", treeCodeOpen, true},
			{"k", treeLocal, false}, {"j", treeCode, false}, {"enter", treeCodeOpen, true}, {"enter", treeCode, false},
			{"j", treeCodeOpen, true}, {"j", -2, false}, {"k", treeCode, false}, {"j", treeCodeOpen, true}, {"h", -1, false},
		} {
			m = press(m, step.key)
			if got := m.treeStep(); got != step.row || shows(m) != step.open {
				t.Fatalf("after %s: row %d, open %v, want %d and %v\n%s", step.key, got, shows(m), step.row, step.open, screen(m))
			}
		}
		m.region, m.detailSection, m.height = focusDetail, len(m.detailActions())+treeCodeOpen, 20
		if shown := screen(m); shows(m) || !strings.Contains(shown, "does not fit") || !strings.Contains(shown, "LTMRWAD") {
			t.Errorf("in a low window:\n%s", shown)
		}
	})
}

func TestTimeOfAVersionIsNotCutOff(t *testing.T) {
	t.Parallel()
	m, _ := filesModel()
	changed := time.Date(2026, 12, 28, 22, 37, 27, 0, time.Local)
	file := &syncthing.IndexFile{Name: "a", Modified: changed}
	m.files.info.FileInfo = syncthing.FileInfo{Local: file, Global: file}
	for width, want := range map[int]string{60: "2026-12-28 22:37:27", 48: "2026-12-28 22:37", 40: "2026-12-28"} {
		for _, line := range m.versionLines(width) {
			if line = ansi.Strip(line); strings.Contains(line, "Changed") && strings.Join(strings.Fields(line), " ") != "Changed "+want+" "+want {
				t.Errorf("%d columns: %q, want %s twice", width, line, want)
			}
		}
	}
}
