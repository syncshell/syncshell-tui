// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package tui

import "strings"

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

func computeLayout(width, height int, tabs bool) screenLayout {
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
	if layout.mode == layoutTooSmall {
		return layout
	}
	footerHeight := strings.Count(m.footerView(layout.width), "\n") + 1
	layout.bodyHeight = max(1, layout.bodyHeight-footerHeight+1)
	return layout
}
