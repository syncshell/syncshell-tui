// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

const (
	minimumWidth  = 44
	minimumHeight = 16
	leastPane     = 29 // the names of the views, or a state in the details
	leastRows     = 6  // of the list or the details, with their heads
	wideWidth     = 60 // below, only one above the other or one at a time
	stackWidth    = 82 // below, a list beside its details has no room for sizes
	stackHeight   = 26 // from here on there is room for one above the other
)

type layoutMode uint8

const (
	layoutTooSmall layoutMode = iota
	layoutCompact             // one pane at a time
	layoutStacked             // the list above its details
	layoutWide                // side by side
)

type screenLayout struct {
	mode         layoutMode
	width        int
	height       int
	bodyHeight   int
	masterWidth  int
	detailWidth  int
	masterHeight int
	detailHeight int
}

// computeLayout puts the line between the panes in the middle, in every tab.
func computeLayout(width, height int, tabs bool) screenLayout {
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
	if width < stackWidth && height >= stackHeight || width < wideWidth {
		layout.mode = layoutCompact
		if height >= stackHeight {
			layout.mode = layoutStacked
		}
		layout.masterWidth = width
		layout.detailWidth = width
		return layout
	}
	layout.mode = layoutWide
	layout.masterWidth = width / 2
	layout.detailWidth = max(1, width-layout.masterWidth-1)
	return layout
}

// tooSmall reports a terminal below the minimum, where only a notice shows.
// A size not yet known is not too small.
func (m Model) tooSmall() bool {
	return m.width > 0 && m.height > 0 &&
		computeLayout(m.width, m.height, m.task == nil).mode == layoutTooSmall
}

func (m Model) screenLayout(tabs bool) screenLayout {
	layout := computeLayout(m.width, m.height, tabs)
	if layout.mode != layoutTooSmall {
		layout.bodyHeight = max(1, layout.bodyHeight-m.bannerShift())
	}
	kind := m.paneKind()
	if tabs && layout.mode == layoutWide {
		layout.masterWidth = m.splitAt(m.width*m.split/100 + m.moved[kind])
		layout.detailWidth = layout.width - layout.masterWidth - 1
	}
	layout.masterHeight, layout.detailHeight = layout.bodyHeight, layout.bodyHeight
	if layout.mode == layoutStacked {
		layout.masterHeight = max(leastRows, min(layout.bodyHeight*m.split/100+m.movedRows[kind], layout.bodyHeight-1-leastRows))
		layout.detailHeight = layout.bodyHeight - 1 - layout.masterHeight
	}
	return layout
}

// The line between the panes starts in the middle. Where one moves it is
// remembered for each kind of list.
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

// splitAt keeps both panes usable.
func (m Model) splitAt(column int) int {
	return max(leastPane, min(column, m.width-1-leastPane))
}

// resizePanes moves the line between the panes.
func (m Model) resizePanes(delta int) Model {
	layout := m.screenLayout(true)
	if layout.mode == layoutStacked {
		moved := m
		moved.movedRows[m.paneKind()] = layout.masterHeight - layout.bodyHeight*m.split/100 + delta/2
		m.movedRows[m.paneKind()] = moved.screenLayout(true).masterHeight - layout.bodyHeight*m.split/100
		return m
	}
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
	m.conflicts.filter.SetWidth(max(12, conflicts.screenLayout(true).masterWidth-len(" [Filter]    999 "))) // the view and the count beside it
	if m.versions() != nil {
		m.versions().filter.SetWidth(max(12, m.width-10))
	}
}
