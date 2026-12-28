// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"path"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/filetree"
	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func (m Model) entryStyle(role filetree.Role) lipgloss.Style {
	return m.roleStyle(m.knownRole(map[filetree.Role]statusRole{filetree.Success: roleSuccess, filetree.Warning: roleWarning,
		filetree.Danger: roleDanger}[role]))
}

// hereMark shows by its shape what is on this device and by its color whether it
// is in sync, so nobody has to tell colors apart.
func (m Model) hereMark(entry filetree.Entry) string {
	return m.entryStyle(entry.Sync).Render(m.hereGlyph(entry.Here))
}

func (m Model) hereGlyph(here filetree.Here) string {
	return m.icons.glyph(map[filetree.Here]string{filetree.Nothing: "here-nothing", filetree.Latest: "here-latest",
		filetree.Another: "here-another"}[here])
}

func (m Model) filesMasterRows(width, height int) []string {
	rows := m.fileRows()
	at := chosenRow(rows, m.files.chosen)
	visible, start := visibleSlice(rows, max(0, at), height)
	lines := make([]string, len(visible))
	for index, row := range visible {
		lines[index] = m.fileLine(row, start+index == at, width)
	}
	if len(rows) == 0 {
		lines = []string{m.styles.muted.Render("  No configured folders")}
	}
	return lines
}

// fileLine is "name   state  size  mark"; the name gives way last.
func (m Model) fileLine(row fileRow, selected bool, width int) string {
	indent := strings.Repeat("  ", row.depth)
	if row.note != "" {
		return m.styles.muted.Render(fitCell("   "+indent+"  "+sanitize(row.note), width))
	}
	fold, icon := " ", "file"
	if row.entry.Dir {
		fold, icon = m.icons.glyph("fold-closed"), "folder"
		if row.open {
			fold, icon = m.icons.glyph("fold-open"), "folder-open"
		}
	}
	const markWidth, sizeWidth, gap = 3, 11, 2
	size := ""
	if !row.entry.Dir || row.top {
		size = formatBytes(row.entry.Size)
	}
	if row.where != "" || row.top && m.snapshot.FolderStatus == nil {
		size = "" // not known yet, or no room for it
	}
	room := width - 3 - markWidth - 1
	right := ""
	if row.where == "" && room >= 34 {
		right = strings.Repeat(" ", max(0, sizeWidth-ansi.StringWidth(size))) + size
	}
	name := indent + fold + " " + m.icons.glyph(icon) + " " + sanitize(row.entry.Name)
	state := sanitize(row.entry.State)
	if row.where != "" {
		state = sanitize(row.where)
	}
	nameRoom := room - ansi.StringWidth(right)
	if state != "" {
		// The state may take what the name leaves, but at least a third.
		state = truncate(state, max(nameRoom/3, nameRoom-ansi.StringWidth(name)-gap))
		nameRoom -= ansi.StringWidth(state) + gap
	}
	name = truncate(name, nameRoom)
	name += strings.Repeat(" ", max(0, nameRoom-ansi.StringWidth(name)))
	mark := " "
	if row.where == "" {
		mark = m.hereGlyph(row.entry.Here)
	}
	if state != "" {
		state = strings.Repeat(" ", gap) + state
	}
	if selected {
		return m.styles.marker.Render(" "+m.icons.glyph("selected")+" ") +
			m.styles.selected.Render(fitCell(name+state+right+"  "+mark+" ", width-3))
	}
	stateStyle := m.entryStyle(row.entry.Role)
	if row.where != "" {
		stateStyle = m.styles.muted
	}
	at := ansi.StringWidth(indent + fold + " ")
	styled := m.styles.muted.Render(ansi.Cut(name, 0, at)) + m.fileIcon(row, icon) + ansi.Cut(name, at+1, ansi.StringWidth(name))
	return fitCell("   "+styled+stateStyle.Render(state)+m.styles.muted.Render(right)+"  "+
		m.entryStyle(row.entry.Sync).Render(mark), width)
}

func (m Model) fileIcon(row fileRow, icon string) string {
	if row.entry.Dir {
		return m.styles.warning.Render(m.icons.glyph(icon))
	}
	return m.styles.muted.Render(m.icons.glyph(icon))
}

// fileDetailView shows what the desktop app shows beside its tree.
// fileHead is the name and behind it the folder that it is in. It goes
// to the next line before anything of it is cut off.
func (m Model) fileHead(row fileRow, width int) []string {
	folder, _ := m.folderByID(row.key.folder)
	where := folderName(folder)
	if above := path.Dir(row.key.path); row.key.path == "" {
		where = path.Base(path.Dir(strings.ReplaceAll(folder.Path, `\`, "/"))) // Windows
	} else if above != "." {
		where = path.Base(above)
	}
	place := ansi.Strip(m.icon("folder")) + " " + sanitize(where)
	title := " " + m.styles.strong(m.styles.warning).Render(truncate(sanitize(row.entry.Name), width-2))
	if ansi.StringWidth(title+"  "+place) < width {
		return []string{title + "  " + m.styles.muted.Render(place)}
	}
	return []string{title, " " + m.styles.muted.Render(truncate(place, width-2))}
}

func (m Model) fileDetailView(width int) string {
	lines, _ := m.fileDetails(width)
	return strings.Join(lines, "\n")
}

// The rows of a folder of Syncthing after its actions. The code has one more
// step: it opens with enter or with another step down, and closes behind one.
const (
	treeLocal = iota
	treeCode
	treeCodeOpen
	treeSteps
)

// treeStep is where the choice is in the details of a folder of Syncthing. It is
// below zero for the actions and anything else.
func (m Model) treeStep() int {
	if row, ok := m.chosenFile(); m.onFiles() && ok && row.top && m.region == focusDetail {
		return m.detailSection - len(m.detailActions())
	}
	return -1
}

// fileDetails are the lines and the rows among them that can be chosen.
func (m Model) fileDetails(width int) ([]string, []lineSpan) {
	row, ok := m.chosenFile()
	if !ok {
		return []string{m.styles.muted.Render(" Choose a file to see details")}, nil
	}
	lines := m.fileHead(row, width)
	var spans []lineSpan
	for _, action := range m.detailActionLines() {
		spans = append(spans, lineSpan{len(lines), len(lines) + 1})
		lines = append(lines, action)
	}
	if !row.top {
		return append(append(lines, ""), m.fileStateLines(row, " ", width)...), spans
	}
	lines = append(lines, "")
	title := func(step int, icon, name string) string {
		if at := m.treeStep(); at == step || step == treeCode && at == treeCodeOpen {
			return m.styles.selected.Render(" " + m.icons.glyph(icon) + " " + name)
		}
		return " " + m.icon(icon) + " " + m.styles.info.Render(name)
	}
	var counts []string // not known before the state is
	if m.snapshot.FolderStatus != nil {
		counts = []string{countFiles(row.files), formatBytes(row.entry.Size)}
	}
	local := append([]string{title(treeLocal, "local-state", "Local State")}, m.fileStateLines(row, "   ", width)...)
	for _, count := range counts {
		local = append(local, "   "+m.styles.text.Render(count))
	}
	spans = append(spans, lineSpan{len(lines), len(lines) + len(local)})
	lines = append(lines, local...)
	code := []string{title(treeCode, "qr", "QR code")}
	spans = append(spans, lineSpan{len(lines), len(lines) + 1})
	if m.treeStep() == treeCodeOpen {
		code = append(code, m.deviceCode(width)...)
		code[0] += m.styles.muted.Render("  device ID of " + m.instanceName())
	}
	spans = append(spans, lineSpan{len(lines), len(lines) + len(code)})
	return append(lines, code...), spans
}

// deviceCode is the code that another device scans to add this one.
func (m Model) deviceCode(width int) []string {
	id := m.snapshot.System.MyID
	code := qrLines(id)
	height := m.screenLayout(true).bodyHeight - overviewHeadRows - 2 // the title, and what is cut above
	if len(code) > 0 && len(code) <= height && ansi.StringWidth(code[0]) < width {
		for index := range code {
			code[index] = " " + code[index]
		}
		return code
	}
	lines := wrappedLines("The code does not fit into this window. The ID is "+sanitize(id), max(10, width-4))
	for index := range lines {
		lines[index] = "   " + m.styles.text.Render(lines[index])
	}
	return lines
}

// fileStateLines say how the item is, and for a file also what the versions are.
func (m Model) fileStateLines(row fileRow, indent string, width int) []string {
	var lines []string
	room := max(10, width-len(indent)-1)
	// lead stands before the first line, and as much space before the others.
	add := func(style lipgloss.Style, lead, text string) {
		gap := strings.Repeat(" ", ansi.StringWidth(lead))
		for paragraph := range strings.SplitSeq(text, "\n") {
			style := style.Underline(filetree.Counted(paragraph))
			for _, line := range wrappedLines(sanitize(paragraph), room-len(gap)) {
				lines = append(lines, indent+lead+style.Render(line))
				lead = gap
			}
		}
	}
	entry, info := row.entry, m.files.info
	known := info.key == row.key && info.done
	explained := entry.Dir || entry.State != "" || entry.Sync == filetree.Muted
	mark := m.hereMark(entry) + " "
	switch {
	case row.where != "": // a hit of the search has no state yet
		mark = ""
	case entry.State != "":
		add(m.styles.strong(m.entryStyle(entry.Role)), mark, entry.State)
		mark = ""
	case entry.Sync == filetree.Muted:
		add(m.styles.strong(m.entryStyle(entry.Sync)), mark, "Not compared")
		mark = ""
	}
	switch {
	case explained:
		add(m.styles.text, mark, entry.Help)
	case known && info.text != "":
		add(m.styles.text, mark, info.text)
	case mark != "":
		add(m.styles.text, mark, filetree.Meaning("Up to Date"))
	}
	if entry.Dir {
		return lines
	}
	switch {
	case !known:
		return append(lines, "", " "+m.styles.muted.Render("Reading both versions"))
	case info.err != nil:
		lines = append(lines, "")
		add(m.styles.danger, "", info.err.Error())
		return lines
	}
	if entry.State != "" && info.Local == nil && info.Global == nil {
		add(m.styles.text, "", info.text)
	}
	return append(append(lines, ""), m.versionLines(width)...)
}

type fileVersion struct {
	there          bool
	size, when, by string
}

// versionLines puts the local and the global version side by side.
func (m Model) versionLines(width int) []string {
	info := m.files.info
	version := func(file *syncthing.IndexFile) fileVersion {
		result := fileVersion{there: filetree.Exists(file)}
		if file != nil {
			result.by = m.deviceByShortID(file.ModifiedBy)
		}
		if result.there {
			result.size, result.when = formatBytes(file.Size), fileTime(file.Modified)
		}
		return result
	}
	local, global := version(info.Local), version(info.Global)
	if info.Local == nil && info.Global == nil && info.local.Here == filetree.Latest {
		local = fileVersion{true, formatBytes(info.local.Size), fileTime(info.local.Modified), ""}
	}
	sign, signRole := "≠", filetree.Warning
	if filetree.Same(info.FileInfo) {
		sign, signRole = "=", filetree.Success
	}
	const label = 9
	column := max(12, min(24, (width-label-5)/2))
	line := func(name, left, right string, style lipgloss.Style) string {
		return " " + m.styles.info.Render(fitCell(name, label)) + style.Render(fitCell(left, column)) +
			"   " + style.Render(fitCell(right, column))
	}
	// The sign is about the versions as a whole, so it stands between the two.
	here := truncate("This computer", column)
	gap := column + 2 - ansi.StringWidth(here)
	size := func(one fileVersion) string {
		if !one.there {
			return "Not there"
		}
		return one.size
	}
	lines := []string{
		line("", "Local", "Global", m.styles.strong(m.styles.text)),
		" " + strings.Repeat(" ", label) + m.styles.muted.Render(here) + strings.Repeat(" ", gap/2) +
			m.styles.strong(m.entryStyle(signRole)).Render(sign) + strings.Repeat(" ", gap-gap/2) + m.styles.muted.Render("All devices"),
		line("Size", size(local), size(global), m.styles.text),
		line("Changed", local.when, global.when, m.styles.text),
		line("By", local.by, global.by, m.styles.text),
		"", " " + m.styles.strong(m.styles.text).Render("Can be fetched from"),
	}
	var from []string
	for _, device := range info.Availability {
		if name := m.deviceByShortID(device.ID); device.ID != m.snapshot.System.MyID && !slices.Contains(from, name) {
			from = append(from, name)
			lines = append(lines, "   "+m.icon("remote-source")+" "+name)
		}
	}
	if len(from) == 0 {
		lines = append(lines, "   "+m.styles.muted.Render("No connected device has this version"))
	}
	return lines
}

func fileTime(when time.Time) string {
	if when.IsZero() {
		return "not known"
	}
	return when.Local().Format(time.DateTime)
}

// deviceByShortID finds the name for the first letters of an ID, which is all
// that a version says.
func (m Model) deviceByShortID(short string) string {
	for _, device := range m.snapshot.Config.Devices {
		if short != "" && strings.HasPrefix(device.DeviceID, short) {
			return sanitize(deviceName(device, device.DeviceID == m.snapshot.System.MyID))
		}
	}
	return sanitize(short)
}
