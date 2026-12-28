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
	bannerWidth  = wideWidth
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

// bannerView has the logo and the device on the left, and on the right the state
// and below it what goes on.
func (m Model) bannerView(width int) string {
	right := []string{m.syncStateText(), m.trafficText()}
	if extra := m.syncStateExtra(); extra != "" {
		right[0] += "  " + extra
	}
	logo := func(row int) string { return " " + m.logoText(bannerLogo[row]) }
	room := width - ansi.StringWidth(logo(1)+right[1]) - 8
	device := m.styles.muted.Render("  @") + m.deviceTitle(room)
	return edgeCell(logo(0), right[0]+" ", width) + "\n" + edgeCell(logo(1)+device, right[1]+" ", width)
}

func (m Model) deviceTitle(room int) string {
	gap := " "
	if m.icons.profile == IconNerd {
		gap = "  " // this house is almost two cells wide
	}
	return m.styles.success.Render(m.icons.glyph("this-device")) + gap +
		m.styles.text.Bold(true).Render(truncate(m.instanceName(), max(8, room)))
}

// trafficText is empty while nobody knows.
func (m Model) trafficText() string {
	if m.link != linkOnline || m.snapshot.System.StartTime.IsZero() {
		return ""
	}
	text := m.uptimeText()
	if rates := m.ratesText(); rates != "" {
		text += "   " + m.ratesGap() + rates
	}
	return text
}

func (m Model) uptimeText() string {
	return m.styles.muted.Render("Uptime: ") + m.styles.text.Render(shortDuration(m.uptime()))
}

// uptime does not compare the clocks of two computers.
func (m Model) uptime() time.Duration {
	return time.Duration(m.snapshot.System.Uptime)*time.Second + time.Since(m.updatedAt)
}

// ratesGap is what the rates leave of their room. It goes beside the uptime,
// which then stays where it is.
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
