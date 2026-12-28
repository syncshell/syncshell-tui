// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	conflictdomain "github.com/syncshell/syncshell-tui/internal/conflicts"
	"github.com/syncshell/syncshell-tui/internal/filetree"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// fileKey is an item of a folder; without a path it is the folder itself.
type fileKey struct{ folder, path string }

func (k fileKey) parent() fileKey {
	if above := path.Dir(k.path); above != "." {
		return fileKey{k.folder, above}
	}
	return fileKey{k.folder, ""}
}

// filesState is the file tree: what is unfolded, chosen and read.
type filesState struct {
	open   map[fileKey]bool
	lists  map[fileKey]fileList
	chosen fileKey
	info   fileInfo // of the chosen file
	source *fileSource
	rows   []fileRow // what fileRows gave after the last message

	search    textinput.Model
	hits      []filetree.Hit
	searched  string // what hits belong to
	searchErr error
	searchID  int64
}

type fileList struct {
	filetree.Listing
	of      string // the folder's totals when it was read
	loading bool
	loaded  bool
	err     error
}

type fileInfo struct {
	key  fileKey
	of   string // the folder's totals when it was asked for
	id   int64
	done bool
	syncthing.FileInfo
	local filetree.Entry // a file that Syncthing does not know
	text  string
	err   error
}

// How long the tree waits before it asks about a file that the cursor may only
// pass, and before it searches for a word that may go on.
const (
	fileInfoDelay   = 120 * time.Millisecond
	fileSearchDelay = 200 * time.Millisecond
	exceptionsAge   = 10 * time.Second // one look at a folder opens several directories
	namesAge        = 5 * time.Minute
	searchLimit     = 100
)

func newFilesState() filesState {
	search := newInput(lipgloss.Style{})
	search.Placeholder = "name of a file"
	return filesState{open: map[fileKey]bool{}, lists: map[fileKey]fileList{}, search: search,
		source: &fileSource{special: map[string]*folderExceptions{}}}
}

// searching reports that the tree shows hits instead of folders.
func (s filesState) searching() bool { return len(strings.TrimSpace(s.search.Value())) >= 2 }

func (m Model) onFiles() bool { return m.activeTab == overviewTab && m.focus == filesFocus }

// folderTotals changes whenever other files may be in a folder.
func (m Model) folderTotals(folder syncthing.Folder) string {
	status := m.snapshot.FolderStatus[folder.ID]
	return fmt.Sprint(m.folderStatus(folder).label, status.NeedTotalItems, status.Errors, status.PullErrors, status.Waiting,
		status.ReceiveOnlyTotalItems, status.LocalFiles, status.LocalDirectories, status.LocalBytes, folder.Path, folder.Type, m.unscanned(folder.ID))
}

func (m Model) allTotals() map[string]string {
	totals := make(map[string]string, len(m.snapshot.Config.Folders))
	for _, folder := range m.snapshot.Config.Folders {
		totals[folder.ID] = m.folderTotals(folder)
	}
	return totals
}

func (m Model) folderByID(id string) (syncthing.Folder, bool) {
	index := slices.IndexFunc(m.snapshot.Config.Folders, func(folder syncthing.Folder) bool { return folder.ID == id })
	if index < 0 {
		return syncthing.Folder{}, false
	}
	return m.snapshot.Config.Folders[index], true
}

type fileListMsg struct {
	generation int64
	key        fileKey
	list       fileList
}

type fileInfoDueMsg struct{ id int64 }

type fileInfoMsg struct {
	generation int64
	info       fileInfo
}

type fileSearchDueMsg struct{ id int64 }

type fileSearchMsg struct {
	generation int64
	id         int64
	text       string
	hits       []filetree.Hit
	err        error
}

// followFiles reads what the tree shows and does not know yet, or what is older
// than the folder's totals. Everything that changes the tree only changes its
// state; this runs after every message.
func (m Model) followFiles() (Model, tea.Cmd) {
	m.files.rows = nil
	if !m.onFiles() || m.snapshot.FolderStatus == nil && !m.link.ended() && m.updatedAt.IsZero() {
		return m, nil
	}
	var commands []tea.Cmd
	for key := range m.files.open {
		folder, ok := m.folderByID(key.folder)
		if !ok {
			delete(m.files.open, key)
			delete(m.files.lists, key)
			continue
		}
		list, totals := m.files.lists[key], m.folderTotals(folder)
		if list.loading || list.loaded && list.of == totals {
			continue
		}
		list.loading, list.of = true, totals
		m.files.lists[key] = list
		commands = append(commands, m.listFilesCmd(folder, key, totals))
	}
	m.files.rows = m.fileRows()
	if folder, ok := m.folderByID(m.files.chosen.folder); ok {
		row, found := m.chosenFile()
		totals := m.folderTotals(folder)
		if found && !row.entry.Dir && (m.files.info.key != row.key || m.files.info.of != totals) {
			m.files.info = fileInfo{key: row.key, of: totals, id: m.nextRequestID()}
			id := m.files.info.id
			commands = append(commands, tea.Tick(fileInfoDelay, func(time.Time) tea.Msg { return fileInfoDueMsg{id} }))
		}
	}
	return m, tea.Batch(commands...)
}

func (m Model) listFilesCmd(folder syncthing.Folder, key fileKey, totals string) tea.Cmd {
	source, client, ctx, generation := m.files.source, m.client, m.ctx, m.generation
	home, status := m.snapshot.System.Tilde, m.snapshot.FolderStatus[folder.ID]
	state, unscanned := treeState(folder, status), m.unscanned(folder.ID)
	if m.snapshot.FolderStatus == nil {
		state = loadingStatus.label
	}
	return func() tea.Msg {
		listing, err := source.list(ctx, client, folder, home, state, status, unscanned, key.path)
		return fileListMsg{generation, key, fileList{Listing: listing, of: totals, loaded: true, err: err}}
	}
}

func (m Model) updateFileList(msg fileListMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		return m, nil
	}
	if m.files.open[msg.key] {
		m.files.lists[msg.key] = msg.list
	}
	return m, nil
}

func (m Model) updateFileInfoDue(msg fileInfoDueMsg) (Model, tea.Cmd) {
	info := m.files.info
	folder, ok := m.folderByID(info.key.folder)
	if msg.id != info.id || !ok {
		m.unchanged = true
		return m, nil
	}
	source, client, ctx, generation, home := m.files.source, m.client, m.ctx, m.generation, m.snapshot.System.Tilde
	return m, func() tea.Msg {
		info.FileInfo, info.err = client.FileInfo(ctx, folder.ID, info.key.path)
		info.done = true
		if syncthing.IsHTTPStatus(info.err, 404) {
			var ignored bool
			ignored, info.local = source.unknown(ctx, client, folder, home, info.key.path)
			info.text, info.err = filetree.NotKnown(ignored, folder.Paused), nil
		} else if info.err == nil {
			info.text = filetree.Compare(info.FileInfo)
		}
		return fileInfoMsg{generation, info}
	}
}

func (m Model) updateFileInfo(msg fileInfoMsg) (Model, tea.Cmd) {
	if msg.generation == m.generation && msg.info.id == m.files.info.id {
		m.files.info = msg.info
	}
	return m, nil
}

// searchSoon looks for the typed name a moment after the last key.
func (m Model) searchSoon() (Model, tea.Cmd) {
	id := m.nextRequestID()
	m.files.searchID = id
	if !m.files.searching() {
		m.files.hits, m.files.searched, m.files.searchErr = nil, "", nil
		return m, nil
	}
	return m, tea.Tick(fileSearchDelay, func(time.Time) tea.Msg { return fileSearchDueMsg{id} })
}

func (m Model) updateFileSearchDue(msg fileSearchDueMsg) (Model, tea.Cmd) {
	if msg.id != m.files.searchID {
		m.unchanged = true
		return m, nil
	}
	source, client, ctx, generation := m.files.source, m.client, m.ctx, m.generation
	home, text := m.snapshot.System.Tilde, m.files.search.Value()
	folders, totals := slices.Clone(m.snapshot.Config.Folders), m.allTotals()
	return m, func() tea.Msg {
		hits, err := source.find(ctx, client, folders, home, totals, text)
		return fileSearchMsg{generation, msg.id, text, hits, err}
	}
}

func (m Model) updateFileSearch(msg fileSearchMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.id != m.files.searchID {
		return m, nil
	}
	m.files.hits, m.files.searched, m.files.searchErr = msg.hits, msg.text, msg.err
	if len(msg.hits) > 0 {
		m.files.chosen = fileKey{msg.hits[0].Folder, msg.hits[0].Path}
	}
	return m, nil
}

// fileSource reads files and what is wrong with them. Commands share it.
type fileSource struct {
	mu      sync.Mutex
	special map[string]*folderExceptions

	naming  sync.Mutex
	names   *filetree.Index
	totals  map[string]string
	readAll time.Time
}

type folderExceptions struct {
	mu    sync.Mutex // one question per folder at a time
	state string
	read  time.Time
	found filetree.Exceptions
}

// forget makes the next look read everything again.
func (s *fileSource) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.special = map[string]*folderExceptions{}
}

// visibleRoot is where a folder is on this disk, or empty if Syncthing runs on
// another computer or in a container that has other paths.
func visibleRoot(client Client, folder syncthing.Folder, home string) string {
	if !client.Local() || client.ConfigPath() == "" {
		return ""
	}
	root := folder.Path
	if root == "~" || strings.HasPrefix(root, "~/") {
		root = filepath.Join(home, strings.TrimPrefix(root, "~"))
	}
	if about, err := os.Stat(root); err != nil || !about.IsDir() {
		return ""
	}
	return root
}

func patternsOf(ctx context.Context, client Client, folder syncthing.Folder, root string) filetree.Patterns {
	if root != "" {
		return filetree.ReadPatterns(root)
	}
	answer, err := client.IgnorePatterns(ctx, folder.ID)
	if err != nil {
		return nil // a paused folder has no answer
	}
	return filetree.ParsePatterns(answer.Ignore)
}

func (s *fileSource) list(ctx context.Context, client Client, folder syncthing.Folder, home, state string,
	status syncthing.FolderStatus, unscanned bool, directory string,
) (filetree.Listing, error) {
	root := visibleRoot(client, folder, home)
	var entries []filetree.Entry
	if root != "" {
		var err error
		if entries, err = filetree.ReadDirectory(root, directory); err != nil {
			return filetree.Listing{}, err
		}
	} else {
		found, err := client.BrowseDirectory(ctx, folder.ID, directory)
		if err != nil {
			return filetree.Listing{}, err
		}
		entries = filetree.FromIndex(found)
	}
	var special filetree.Exceptions
	if compared, _ := filetree.Compared(state); compared && !unscanned {
		var err error
		if special, err = s.exceptions(ctx, client, folder.ID, state, status); err != nil {
			return filetree.Listing{}, err
		}
	}
	return filetree.List(filetree.Folder{Root: root, Type: folder.Type, State: state, Unscanned: unscanned,
		Patterns: patternsOf(ctx, client, folder, root)}, directory, entries, special), nil
}

// exceptions asks only for the lists whose counter is above zero: the need list
// takes seconds on a large folder even if nothing is in it.
func (s *fileSource) exceptions(ctx context.Context, client Client, folderID, state string,
	status syncthing.FolderStatus,
) (filetree.Exceptions, error) {
	s.mu.Lock()
	known := s.special[folderID]
	if known == nil {
		known = &folderExceptions{}
		s.special[folderID] = known
	}
	s.mu.Unlock()
	known.mu.Lock()
	defer known.mu.Unlock()
	totals := fmt.Sprint(state, status.NeedTotalItems > 0, status.ReceiveOnlyTotalItems > 0, status.Errors+status.PullErrors, status.Waiting)
	if known.state == totals && time.Since(known.read) < exceptionsAge {
		return known.found, nil
	}
	found := filetree.Exceptions{}
	page := func(kind syncthing.ItemKind) (syncthing.ItemPage, error) {
		return client.FolderItems(ctx, kind, folderID, "", 1, filetree.ListLimit)
	}
	if status.NeedTotalItems > 0 {
		need, err := page(syncthing.ItemsNeeded)
		if err != nil {
			return found, err
		}
		found.Need = slices.Concat(need.Progress, need.Queued, need.Rest)
		found.Loading, found.Queued = len(need.Progress), len(need.Queued)
	}
	if status.ReceiveOnlyTotalItems > 0 {
		changed, err := page(syncthing.ItemsLocalChanges)
		if err != nil {
			return found, err
		}
		found.Changed = changed.Files
	}
	if status.Errors > 0 || status.PullErrors > 0 {
		failed, err := page(syncthing.ItemsFailed)
		if err != nil {
			return found, err
		}
		found.Failed = failed.Errors
	}
	found.Complete = len(found.Need) < filetree.ListLimit && len(found.Changed) < filetree.ListLimit
	known.state, known.read, known.found = totals, time.Now(), found
	return found, nil
}

// unknown looks at a file that Syncthing has no record of.
func (s *fileSource) unknown(ctx context.Context, client Client, folder syncthing.Folder, home, file string) (bool, filetree.Entry) {
	root := visibleRoot(client, folder, home)
	entry := filetree.Entry{Name: path.Base(file)}
	if root != "" && filepath.IsLocal(filepath.FromSlash(file)) {
		if about, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file))); err == nil {
			entry.Here, entry.Size, entry.Modified = filetree.Latest, about.Size(), about.ModTime()
		}
	}
	return patternsOf(ctx, client, folder, root).Ignore(file), entry
}

// index has the names of all files on this disk, or is nil if there are none to
// see. The first time takes a while; later only folders that changed are read
// again, or all of them with again.
func (s *fileSource) index(ctx context.Context, client Client, folders []syncthing.Folder, home string,
	totals map[string]string, again bool,
) (*filetree.Index, error) {
	s.naming.Lock()
	defer s.naming.Unlock()
	var places []filetree.Place
	for _, folder := range folders {
		if root := visibleRoot(client, folder, home); root != "" {
			places = append(places, filetree.Place{ID: folder.ID, Root: root})
		}
	}
	if len(places) == 0 {
		return nil, nil
	}
	all := again || s.names == nil || time.Since(s.readAll) > namesAge // a new name alone changes no totals
	names, old, started := cmp.Or(s.names, &filetree.Index{}), s.totals, time.Now()
	names = names.Update(ctx, places, func(id string) bool { return all || old[id] != totals[id] })
	if ctx.Err() != nil {
		return nil, ctx.Err() // some are missing
	}
	s.names, s.totals = names, totals
	if all {
		s.readAll = started
	}
	return names, nil
}

// find searches the names of all files.
func (s *fileSource) find(ctx context.Context, client Client, folders []syncthing.Folder, home string,
	totals map[string]string, text string,
) ([]filetree.Hit, error) {
	names, err := s.index(ctx, client, folders, home, totals, false)
	if err != nil {
		return nil, err
	}
	if names == nil {
		return nil, fmt.Errorf("search needs the files on this computer")
	}
	return names.Search(text, "", searchLimit), nil
}

// conflicts finds the conflict copies by their names on this disk. Folders that
// cannot be seen here are missing in the answer.
func (s *fileSource) conflicts(ctx context.Context, client Client, folders []syncthing.Folder, home string,
	totals map[string]string, again bool,
) (map[string][]string, error) {
	names, err := s.index(ctx, client, folders, home, totals, again)
	if names == nil {
		return nil, err
	}
	return names.Conflicts(), nil
}

// comingConflicts adds the copies that a folder still needs. Syncthing can take
// seconds to list those. The answer has only folders with such copies.
func (s *fileSource) comingConflicts(ctx context.Context, client Client, folders []syncthing.Folder,
	statuses map[string]syncthing.FolderStatus, known map[string][]string,
) map[string][]string {
	all := make(map[string][]string)
	for _, folder := range folders {
		status := statuses[folder.ID]
		if _, seen := known[folder.ID]; !seen || folder.Paused || status.NeedTotalItems == 0 {
			continue
		}
		special, err := s.exceptions(ctx, client, folder.ID, treeState(folder, status), status)
		if err != nil {
			continue // the files on this disk are more than nothing
		}
		for _, file := range special.Need {
			if !file.Deleted && conflictdomain.OriginalPath(file.Name) != "" && !slices.Contains(known[folder.ID], file.Name) {
				if all[folder.ID] == nil {
					all[folder.ID] = slices.Clone(known[folder.ID])
				}
				all[folder.ID] = append(all[folder.ID], file.Name)
			}
		}
	}
	return all
}

// fileRow is one line of the tree. A note cannot be chosen.
type fileRow struct {
	key   fileKey
	entry filetree.Entry
	depth int
	open  bool
	note  string
	top   bool   // a folder of Syncthing
	files int    // in it
	where string // the place of a hit
}

// fileRows is every line of the tree, also those outside the window. They are
// kept until the next message, as one key press needs them several times.
func (m Model) fileRows() []fileRow {
	if m.files.rows != nil {
		return m.files.rows
	}
	if m.files.searching() {
		return m.hitRows()
	}
	var rows []fileRow
	for _, folder := range orderedFolders(m.snapshot.Config.Folders) {
		row := m.topRow(folder)
		rows = append(rows, row)
		if row.open {
			rows = m.addFileRows(rows, row.key, 1)
		}
	}
	return rows
}

// unscanned is about a folder that Syncthing has not looked into yet.
func (m Model) unscanned(folder string) bool {
	return m.snapshot.FolderStats != nil && m.snapshot.FolderStats[folder].LastScan.Unix() <= 0
}

func (m Model) topRow(folder syncthing.Folder) fileRow {
	status, shown := m.snapshot.FolderStatus[folder.ID], m.folderStatus(folder)
	state := treeState(folder, status)
	if m.snapshot.FolderStatus == nil && !folder.Paused {
		state = loadingStatus.label
	}
	key := fileKey{folder: folder.ID}
	here := filetree.FolderHere(status)
	entry := filetree.Entry{Name: folderName(folder), Dir: true, Size: status.LocalBytes, Here: here,
		Sync: filetree.FolderSync(state, status, !m.unscanned(folder.ID)), Help: filetree.FolderHelp(state, folder.Type, status, formatBytes)}
	if shown.role != roleSuccess {
		entry.State, entry.Role = state, treeRole(shown.role)
	}
	return fileRow{key: key, entry: entry, open: m.files.open[key], top: true, files: status.LocalFiles}
}

func (m Model) addFileRows(rows []fileRow, directory fileKey, depth int) []fileRow {
	list := m.files.lists[directory]
	note := func(text string) { rows = append(rows, fileRow{key: directory, depth: depth, note: text}) }
	switch {
	case list.err != nil:
		note(list.err.Error())
		return rows
	case !list.loaded:
		note("Reading")
		return rows
	}
	if list.Note != "" {
		note(list.Note)
	}
	if len(list.Entries) == 0 && list.Note == "" {
		note("Empty")
	}
	for _, entry := range list.Entries {
		key := fileKey{directory.folder, path.Join(directory.path, entry.Name)}
		if progress, ok := m.downloadProgress[key.folder][key.path]; ok && progress.BytesTotal > 0 && entry.Sync == filetree.Warning {
			entry.State, entry.Role = fmt.Sprintf("Syncing %d%%", 100*progress.BytesDone/progress.BytesTotal), filetree.Warning
		}
		row := fileRow{key: key, entry: entry, depth: depth, open: entry.Dir && m.files.open[key]}
		rows = append(rows, row)
		if row.open {
			rows = m.addFileRows(rows, key, depth+1)
		}
	}
	if list.More > 0 {
		note(fmt.Sprintf("%d more are not shown; search finds them", list.More))
	}
	return rows
}

func (m Model) hitRows() []fileRow {
	switch {
	case m.files.searchErr != nil:
		return []fileRow{{note: m.files.searchErr.Error()}}
	case m.files.searched != m.files.search.Value() && len(m.files.hits) == 0:
		return []fileRow{{note: "Searching; the first time reads all file names"}}
	case len(m.files.hits) == 0:
		return []fileRow{{note: "No file has a name like this"}}
	}
	var rows []fileRow
	for _, hit := range m.files.hits {
		folder, ok := m.folderByID(hit.Folder)
		if !ok {
			continue
		}
		where := folderName(folder)
		if above := path.Dir(hit.Path); above != "." {
			where += "/" + above
		}
		rows = append(rows, fileRow{key: fileKey{hit.Folder, hit.Path}, where: where,
			entry: filetree.Entry{Name: path.Base(hit.Path), Here: filetree.Latest}})
	}
	return rows
}

func treeRole(role statusRole) filetree.Role {
	return map[statusRole]filetree.Role{roleSuccess: filetree.Success, roleWarning: filetree.Warning,
		roleDanger: filetree.Danger}[role]
}

// chosenRow is where the cursor is: the chosen item, or what is left of the way
// to it if it is gone or not read yet.
func chosenRow(rows []fileRow, chosen fileKey) int {
	for {
		index := slices.IndexFunc(rows, func(row fileRow) bool { return row.note == "" && row.key == chosen })
		if index >= 0 || chosen.path == "" {
			return max(index, slices.IndexFunc(rows, func(row fileRow) bool { return row.note == "" }))
		}
		chosen = chosen.parent()
	}
}

func (m Model) chosenFile() (fileRow, bool) {
	rows := m.fileRows()
	index := chosenRow(rows, m.files.chosen)
	if index < 0 {
		return fileRow{}, false
	}
	return rows[index], true
}

// chooseFile also keeps the folder chosen for the list of folders.
func (m *Model) chooseFile(key fileKey) {
	m.files.chosen = key
	m.folderID = cmp.Or(key.folder, m.folderID)
	m.detailSection = 0
}

// showInTree unfolds the way to an item, and the item if it is a directory.
func (m Model) showInTree(key fileKey, unfold bool) Model {
	m.files.rows = nil
	m.activeTab, m.focus, m.region = overviewTab, filesFocus, focusMaster
	m.overviewFilter.Blur()
	m.files.search.SetValue("")
	m.files.search.Blur()
	m.files.hits, m.files.searched = nil, ""
	if unfold {
		m.files.open[key] = true
	}
	for above := key; above.path != ""; {
		above = above.parent()
		m.files.open[above] = true
	}
	m.chooseFile(key)
	return m
}

// updateFilesKey moves in the tree. Right goes deeper and left goes out, and at
// the edge of the tree on to the view beside it.
func (m Model) updateFilesKey(key tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	if !m.onFiles() {
		return m, nil, false
	}
	value := key.String()
	if m.files.search.Focused() {
		switch value {
		case "esc":
			m.files.search.SetValue("")
			m.files.search.Blur()
		case "enter", "down", "up":
			m.files.search.Blur()
			return m, nil, true
		default:
			var command tea.Cmd
			m.files.search, command = m.files.search.Update(key)
			updated, search := m.searchSoon()
			return updated, tea.Batch(command, search), true
		}
		updated, search := m.searchSoon()
		return updated, search, true
	}
	if value == "/" {
		m.region = focusMaster
		return m, m.files.search.Focus(), true
	}
	if m.region != focusMaster {
		return m, nil, false
	}
	rows := m.fileRows()
	at := chosenRow(rows, m.files.chosen)
	if at < 0 {
		return m, nil, false
	}
	row := rows[at]
	switch value {
	case "down", "j":
		m.moveInTree(rows, at, 1)
	case "up", "k":
		m.moveInTree(rows, at, -1)
	case "pgdown":
		m.moveInTree(rows, at, max(1, m.rows()-12))
	case "pgup":
		m.moveInTree(rows, at, -max(1, m.rows()-12))
	case "home", "g":
		m.moveInTree(rows, at, -len(rows))
	case "end", "G":
		m.moveInTree(rows, at, len(rows))
	case "space":
		if row.entry.Dir {
			m.foldFile(row.key, row.open)
		}
	case "right", "l":
		switch {
		case !row.entry.Dir:
			m.region = focusDetail
		case !row.open:
			m.foldFile(row.key, false)
		case at+1 < len(rows) && rows[at+1].depth > row.depth:
			m.moveInTree(rows, at, 1)
		}
	case "left", "h":
		switch {
		case row.open:
			m.foldFile(row.key, true)
		case row.top || row.where != "":
			// this is as far out as it goes
		default:
			m.chooseFile(row.key.parent())
		}
	case "esc":
		if !m.files.searching() {
			return m, nil, false
		}
		m.files.search.SetValue("") // the hit stays chosen, as far as it is unfolded
		m.files.hits, m.files.searched = nil, ""
	default:
		return m, nil, false
	}
	return m, nil, true
}

// moveInTree goes to a row, over notes, and stops at both ends.
func (m *Model) moveInTree(rows []fileRow, at, delta int) {
	step := 1
	if delta < 0 {
		step = -1
	}
	target := at
	for index := at + step; index >= 0 && index < len(rows) && delta != 0; index += step {
		if rows[index].note == "" {
			target = index
			delta -= step
		}
	}
	m.chooseFile(rows[target].key)
}

func (m *Model) foldFile(key fileKey, open bool) {
	if open {
		delete(m.files.open, key)
		return
	}
	m.files.open[key] = true
	m.chooseFile(key)
}
