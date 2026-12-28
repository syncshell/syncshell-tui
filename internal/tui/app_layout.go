// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

const (
	minimumWidth  = 60
	minimumHeight = 16
	wideWidth     = 90
)

type layoutMode uint8

const (
	layoutTooSmall layoutMode = iota
	layoutCompact
	layoutWide
)

type screenLayout struct {
	mode        layoutMode
	width       int
	height      int
	bodyHeight  int
	masterWidth int
	detailWidth int
}

func computeLayout(width, height int, tabs, tree bool, views int) screenLayout {
	layout := screenLayout{width: max(1, width), height: max(1, height)}
	if width < minimumWidth || height < minimumHeight {
		layout.mode = layoutTooSmall
		layout.bodyHeight = max(1, height)
		return layout
	}
	chromeHeight := 3 + footerRows(tabs)
	if tabs {
		chromeHeight += 2
	}
	layout.bodyHeight = max(1, height-chromeHeight)
	if width < wideWidth {
		layout.mode = layoutCompact
		layout.masterWidth = width
		layout.detailWidth = width
		return layout
	}
	layout.mode = layoutWide
	layout.masterWidth = width / 3
	if tree {
		layout.masterWidth = width * 11 / 20 // names, states and sizes side by side
	}
	layout.masterWidth = max(layout.masterWidth, views)
	layout.detailWidth = max(1, width-layout.masterWidth-1)
	return layout
}

// tooSmall reports a terminal below the minimum, where only a notice shows.
// A size not yet known is not too small.
func (m Model) tooSmall() bool {
	return m.width > 0 && m.height > 0 &&
		computeLayout(m.width, m.height, m.task == nil, false, 0).mode == layoutTooSmall
}

func (m Model) screenLayout(tabs bool) screenLayout {
	views := 0
	if tabs && m.activeTab == overviewTab {
		views = max(m.viewsWidth(), min(m.width/2, m.deviceListWidth()))
	} else if tabs && m.activeTab == conflictsTab {
		views = conflictHeadWidth
	}
	layout := computeLayout(m.width, m.height, tabs, tabs && m.onFiles(), views)
	if layout.mode != layoutTooSmall {
		layout.bodyHeight = max(1, layout.bodyHeight-m.bannerShift())
	}
	if moved := m.moved[m.paneKind()]; tabs && moved != 0 && layout.mode == layoutWide {
		layout.masterWidth = m.splitAt(layout.masterWidth + moved)
		layout.detailWidth = layout.width - layout.masterWidth - 1
	}
	return layout
}

// The line between the panes is remembered for each kind of list, as the file
// tree needs more room than the others.
const (
	treePanes = iota
	listPanes
	conflictPanes
	noticePanes
	paneKinds
)

func (m Model) paneKind() int {
	switch {
	case m.onFiles():
		return treePanes
	case m.activeTab == conflictsTab:
		return conflictPanes
	case m.activeTab == notificationsTab:
		return noticePanes
	}
	return listPanes
}

// splitAt keeps both panes usable: the views are never cut off, and the details
// keep room for a name and a value.
func (m Model) splitAt(column int) int {
	least, leastDetail := 30, 40
	if m.activeTab == overviewTab {
		least = m.viewsWidth()
	}
	return max(least, min(column, m.width-1-leastDetail))
}

// resizePanes moves the line between the panes.
func (m Model) resizePanes(delta int) Model {
	layout := m.screenLayout(true)
	if layout.mode != layoutWide {
		m.feedback = footerNote{text: "This window shows one pane at a time", role: roleMuted}
		return m
	}
	kind := m.paneKind()
	m.moved[kind] += m.splitAt(layout.masterWidth+delta) - layout.masterWidth
	m.resizeFilters()
	return m
}

// resizeFilters gives every filter the room its line has. Without a width an
// empty one shows only the first letter of its hint.
func (m *Model) resizeFilters() {
	m.overviewFilter.SetWidth(max(12, m.width/3))
	m.files.search.SetWidth(max(12, m.width/3))
	conflicts := *m
	conflicts.activeTab = conflictsTab
	m.conflicts.filter.SetWidth(max(12, conflicts.screenLayout(true).masterWidth-len(conflictHeadRest)-1)) // and the cursor
	if m.versions() != nil {
		m.versions().filter.SetWidth(max(12, m.width-10))
	}
}
