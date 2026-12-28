// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A terminal has one size of letters, so the logo is drawn with blocks. A window
// with room for that has a header of two rows instead of one.
var bannerLogo = [][2]string{
	{"█▀▀ █▄█ █▄ █ █▀▀ ", "█▀▀ █ █ █▀▀ █   █  "},
	{"▄▄█  █  █ ▀█ █▄▄ ", "▄▄█ █▀█ ██▄ █▄▄ █▄▄"},
}

// logoText has the two halves of the name in two colors, as the desktop app.
func (m Model) logoText(halves [2]string) string {
	return m.styles.strong(m.styles.text).Render(halves[0]) + m.styles.accent.Render(halves[1])
}

const (
	bannerWidth  = 84 // the logo with a long state, and with the device and the rates
	bannerHeight = 30
)

// bannerShift is how many rows the banner takes from everything below it.
func (m Model) bannerShift() int {
	if m.width >= bannerWidth && m.height >= bannerHeight {
		return len(bannerLogo) - 1
	}
	return 0
}

// rows is the height of the window without the additional rows of the banner.
func (m Model) rows() int { return m.height - m.bannerShift() }

// bannerView has the logo and the device on the left, the state and the rates on
// the right, and the uptime between them.
func (m Model) bannerView(width int) string {
	state := m.syncStateText()
	if extra := m.syncStateExtra(); extra != "" {
		state += "  " + extra
	}
	logo := func(row int) string { return " " + m.logoText(bannerLogo[row]) }
	rates, ratesRoom := "", 0
	if m.trafficKnown() {
		rates = m.ratesText()
		ratesRoom = ansi.StringWidth(rates + m.ratesGap())
	}
	left := logo(1) + m.styles.muted.Render("  @")
	left += m.deviceTitle(width - ansi.StringWidth(left) - ratesRoom - len("H  ") - 3)
	if total := m.totalText(); total != "" && ansi.StringWidth(left+total)+ratesRoom+4 <= width {
		left += " " + total
	}
	left = m.withUptime(left, "", ratesRoom, width)
	top := logo(0)
	full := len(m.uptimeTexts()) > 0 && strings.HasSuffix(left, m.uptimeTexts()[0]) // else something more useful is short of room
	if backend := m.backendText(); full && ansi.StringWidth(top+backend+state)+len("  ")+len("   ")+1 <= width {
		top += "  " + backend // above the device
	}
	return edgeCell(top, state+" ", width) + "\n" + edgeCell(left, rates+" ", width)
}

// backendText is as in the desktop app and the plugin. It says the least here, so
// it only takes room that nothing else needs.
func (m Model) backendText() string { return m.styles.muted.Render("(BACKEND: SYNCTHING)") }

// withUptime puts the uptime in the middle of a row, or as close to it as what
// stands on both sides leaves room. extra comes before it, but only into space
// that is free anyway.
func (m Model) withUptime(left, extra string, rightRoom, width int) string {
	for _, uptime := range m.uptimeTexts() {
		length := ansi.StringWidth(uptime)
		first, last := ansi.StringWidth(left)+2, width-1-rightRoom-2-length
		if first <= last {
			at := min(max((width-length)/2, first), last)
			if ansi.StringWidth(left+extra)+3 <= at {
				left += extra
			}
			return left + strings.Repeat(" ", at-ansi.StringWidth(left)) + uptime
		}
	}
	return left
}

func (m Model) deviceTitle(room int) string {
	gap := " "
	if m.icons.profile == IconNerd {
		gap = "  " // this house is almost two cells wide
	}
	return m.styles.success.Render(m.icons.glyph("this-device")) + gap +
		m.styles.text.Bold(true).Render(truncate(m.instanceName(), max(8, room-ansi.StringWidth(m.readOnlyMark())))) + m.readOnlyMark()
}

// totalText is how much this computer has of all folders. It is empty until each
// one that is not paused has been read: a part would look like all of it.
func (m Model) totalText() string {
	for _, folder := range m.snapshot.Config.Folders {
		if _, read := m.snapshot.FolderStatus[folder.ID]; !read && !folder.Paused {
			return ""
		}
	}
	_, bytes := m.localTotal()
	if bytes == 0 {
		return ""
	}
	return m.styles.info.Render("(" + formatShortly(bytes) + ")")
}

func (m Model) trafficKnown() bool {
	return m.link == linkOnline && !m.snapshot.System.StartTime.IsZero()
}

// uptimeTexts are the long and the short form, or none while nobody knows.
func (m Model) uptimeTexts() []string {
	if !m.trafficKnown() {
		return nil
	}
	value := m.styles.text.Render(shortDuration(m.uptime()))
	return []string{m.styles.muted.Render("Uptime: ") + value, m.styles.muted.Render("Up: ") + value}
}

// uptime does not compare the clocks of two computers.
func (m Model) uptime() time.Duration {
	return time.Duration(m.snapshot.System.Uptime)*time.Second + time.Since(m.updatedAt)
}

// ratesGap is what the rates leave of their room, so that nothing beside them
// moves.
func (m Model) ratesGap() string {
	const room = 2*(len("v ")+rateWidth) + len("  ")
	return strings.Repeat(" ", max(0, room-ansi.StringWidth(m.ratesText())))
}

func (m Model) ratesText() string {
	if !m.ratesKnown {
		return ""
	}
	one := func(icon string, style lipgloss.Style, rate int64) string {
		return style.Render(m.icons.glyph(icon)) + " " + m.styles.text.Render(formatRate(rate))
	}
	return one("download", m.styles.success, m.rates.Download) + "  " + one("upload", m.styles.magenta, m.rates.Upload)
}

func shortDuration(since time.Duration) string {
	days, hours, minutes := int(since.Hours())/24, int(since.Hours())%24, int(since.Minutes())%60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", max(0, minutes))
}

// readOnlyMark stands beside the name and stays as long as it.
func (m Model) readOnlyMark() string {
	if !m.readOnly {
		return ""
	}
	return " " + m.styles.strong(m.styles.warning).Render("READ ONLY")
}
