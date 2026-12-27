// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

const (
	minimumWidth  = 60
	minimumHeight = 16
	wideWidth     = 100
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
	chromeHeight := 4
	if tabs {
		chromeHeight = 6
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
	}
	return computeLayout(m.width, m.height, tabs, tabs && m.onFiles(), views)
}

// resizeFilters gives every filter the room its line has. Without a width an
// empty one shows only the first letter of its hint.
func (m *Model) resizeFilters() {
	m.overviewFilter.SetWidth(max(12, m.width/3))
	m.files.search.SetWidth(max(12, m.width/3))
	// " Filter: " before it and "999 conflicts " after it.
	m.conflicts.filter.SetWidth(max(12, m.screenLayout(true).masterWidth-24))
	if m.versions() != nil {
		m.versions().filter.SetWidth(max(12, m.width-10))
	}
}
