// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func bannerModel(name string) Model {
	m := slotModel()
	m.link, m.updatedAt = linkOnline, time.Now()
	m.width, m.height = 120, 40
	m.snapshot.System.Uptime = 50 * 3600
	m.snapshot.Config.Devices = []syncthing.Device{{DeviceID: "LOCAL", Name: name}}
	m.ratesKnown, m.rates = true, syncthing.TransferRates{Download: 2048}
	return m
}

func TestBannerHasLogoDeviceAndState(t *testing.T) {
	t.Parallel()
	m := bannerModel("xps")
	m.snapshot.Config.Folders = append(m.snapshot.Config.Folders, syncthing.Folder{ID: "music", Paused: true})
	rows := strings.Split(ansi.Strip(m.headerView(120)), "\n")
	if len(rows) != len(bannerLogo) {
		t.Fatalf("%d rows", len(rows))
	}
	if want := " " + bannerLogo[1][0] + bannerLogo[1][1] + "  @☗ xps "; !strings.HasPrefix(rows[1], want) || !strings.HasPrefix(rows[0], " "+bannerLogo[0][0]+bannerLogo[0][1]) {
		t.Errorf("left side:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.HasSuffix(strings.TrimRight(rows[1], " "), "   ↓ 2.0 KiB/s  ↑ 0 B/s") || !strings.Contains(rows[0], "●") {
		t.Errorf("right side:\n%s", strings.Join(rows, "\n"))
	}
	if strings.Contains(strings.Join(rows, ""), "PAUSED") {
		t.Error("one paused folder takes room in the header")
	}
	if view := ansi.Strip(bannerModel("a-rather-long-name-of-a-device").headerView(120)); !strings.Contains(view, "a-rather-long-name…") && !strings.Contains(view, "a-rather-long-name-of-a-device") {
		t.Errorf("a long name:\n%s", view)
	}
	for width := minimumWidth; width <= 180; width += 5 {
		for _, m.height = range []int{16, bannerHeight - 1, bannerHeight, 60} {
			m.width, m.screen.current = width, false
			assertFrameGeometry(t, m.View().Content, width, m.height)
			if header := m.headerView(width); strings.Count(header, "\n") != m.bannerShift() {
				t.Errorf("%d by %d: %d rows, room for %d", width, m.height, strings.Count(header, "\n")+1, m.bannerShift()+1)
			}
		}
	}
	m.link = linkDown
	if view := ansi.Strip(m.headerView(m.width)); strings.Contains(view, "Uptime") || strings.Contains(view, "B/s") {
		t.Errorf("without a connection nobody knows that:\n%s", view)
	}
}

// Everything below the banner is two rows further down, also for the mouse.
func TestMouseHitsBelowTheBanner(t *testing.T) {
	t.Parallel()
	for _, height := range []int{bannerHeight - 1, 40} {
		m := bannerModel("xps")
		m.height = height
		for y, line := range strings.Split(screen(m), "\n") {
			for name, right := range map[string]func(Model) bool{
				"NOTIFICATIONS":     func(m Model) bool { return m.activeTab == notificationsTab },
				"Devices":           func(m Model) bool { return m.focus == devicesFocus },
				"Open in file tree": func(m Model) bool { return m.onFiles() },
			} {
				before, _, found := strings.Cut(line, name)
				if !found {
					continue
				}
				if clicked := sendAll(m, tea.MouseClickMsg{X: ansi.StringWidth(before) + 1, Y: y, Button: tea.MouseLeft}); !right(clicked) {
					t.Errorf("%d rows: a click on %q went somewhere else", height, name)
				}
			}
		}
	}
}

func TestShortDuration(t *testing.T) {
	t.Parallel()
	for since, want := range map[time.Duration]string{0: "0m", 59 * time.Second: "0m", 12 * time.Minute: "12m", 3*time.Hour + 5*time.Minute: "3h 5m", 49 * time.Hour: "2d 1h"} {
		if got := shortDuration(since); got != want {
			t.Errorf("%v: %s, want %s", since, got, want)
		}
	}
}

// The rates were up to 30 seconds old. Now they are asked for every two
// seconds, also after an answer failed, but only while there is a connection.
func TestRatesAreCurrent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := slotModel()
		client := m.client.(*fakeClient)
		m.link = linkOnline
		answer := func(in int64) {
			client.snapshot.Connections = syncthing.Connections{Total: syncthing.ConnectionTotals{At: time.Now(), InBytesTotal: in}}
		}
		turn := func() bool { // one request with its answer; false if none was made
			due, ask := m.updateRatesDue(ratesDueMsg{m.generation})
			message := ask()
			if _, ok := message.(ratesMsg); !ok {
				m = due
				return false
			}
			m, _ = due.updateRates(message.(ratesMsg))
			time.Sleep(ratesInterval)
			return true
		}
		answer(1000)
		if turn(); m.ratesKnown || m.ratesText() != "" {
			t.Error("one answer is not enough for a rate")
		}
		answer(5000)
		if turn(); !m.ratesKnown || m.rates.Download != 2000 || m.unchanged {
			t.Errorf("rate %+v, known %v, drawn %v", m.rates, m.ratesKnown, !m.unchanged)
		}
		answer(9000)
		if turn(); m.rates.Download != 2000 || !m.unchanged {
			t.Errorf("the same rate %+v was drawn again: %v", m.rates, !m.unchanged)
		}
		m, _ = m.updateRates(ratesMsg{m.generation, syncthing.Connections{}, errors.New("refused")})
		if m.ratesKnown || m.link != linkOnline {
			t.Errorf("after an error: known %v, link %d", m.ratesKnown, m.link)
		}
		m.link = linkDown
		if turn() {
			t.Error("asked without a connection")
		}
		m.link = linkShutdown
		if _, command := m.updateRatesDue(ratesDueMsg{m.generation}); command != nil {
			t.Error("goes on after the end of the link")
		}
	})
}

func TestTheUptimeStaysWhereItIs(t *testing.T) {
	t.Parallel()
	for value, want := range map[int64]string{
		0: "0 B/s", 999: "999 B/s", 1000: "1.0 KiB/s", 23040: "22.5 KiB/s", 102348: "99.9 KiB/s", 102400: "100 KiB/s",
		1022976: "999 KiB/s", 1023500: "1.0 MiB/s", 235929600: "225 MiB/s", 3 << 30: "3.0 GiB/s", 1<<63 - 1: "8.0 EiB/s",
	} {
		if got := formatRate(value); got != want {
			t.Errorf("%d is %q, want %q", value, got, want)
		}
	}
	m := bannerModel("xps")
	for _, height := range []int{bannerHeight, bannerHeight - 1} { // two rows and one
		m.width, m.height = 120, height
		at := -1
		for value := int64(1); value > 0; value += value/3 + 1 {
			m.rates = syncthing.TransferRates{Download: value, Upload: value / 900}
			view := ansi.Strip(m.headerView(m.width))
			lines := strings.Split(view, "\n")
			line := lines[len(lines)-1]
			now := ansi.StringWidth(line[:strings.Index(line, "Uptime")])
			if at < 0 {
				at = now
			}
			if now != at || !strings.Contains(line, "↓ "+formatRate(value)+"  ↑ "+formatRate(value/900)) {
				t.Fatalf("the uptime moved from %d to %d, or the rates have gaps:\n%s", at, now, view)
			}
		}
	}
}

func TestHeaderHasTheTotalAndTheUptimeInTheMiddle(t *testing.T) {
	t.Parallel()
	m := bannerModel("xps")
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}, {ID: "music"}, {ID: "old", Paused: true}}
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {LocalBytes: 100 << 30}}
	last := func(width, height int) string {
		m.width, m.height = width, height
		lines := strings.Split(ansi.Strip(m.headerView(width)), "\n")
		return lines[len(lines)-1]
	}
	if line := last(200, 40); strings.Contains(line, "GiB)") {
		t.Errorf("a part of the total: %q", line)
	}
	m.snapshot.FolderStatus["music"] = syncthing.FolderStatus{LocalBytes: 17 << 30}
	line := last(200, 40)
	before, after, _ := strings.Cut(line, "Uptime: 2d 2h")
	if !strings.Contains(before, "☗ xps (117 GiB) ") || ansi.StringWidth(before) != (200-len("Uptime: 2d 2h"))/2 || !strings.Contains(after, "↓ 2.0 KiB/s") {
		t.Errorf("not in the middle: %q", line)
	}
	for width := bannerWidth; width <= 220; width++ {
		line := last(width, 40)
		total, uptime, rates := strings.Index(line, "(117 GiB)"), max(strings.Index(line, "Uptime: 2d 2h"), strings.Index(line, "Up: 2d 2h")), strings.Index(line, "↓ 2.0 KiB/s  ↑ 0 B/s")
		if !strings.Contains(line, "xps") || rates < 0 || uptime < 0 && width >= 97 || total < 0 && width >= 84 || uptime >= 0 && (uptime < total || uptime > rates) {
			t.Fatalf("%d columns: %q", width, line)
		}
	}
	for width := 50; width < bannerWidth; width++ { // the total stays longer than anything else beside the name and the state
		if line := last(width, 40); !strings.Contains(line, "☗ xps (117 GiB)") || !strings.Contains(line, "● UNKNOWN") {
			t.Fatalf("%d columns: %q", width, line)
		}
	}
	// A low window has one row for all of it, in the same order.
	for _, height := range []int{40, bannerHeight - 1} {
		line := last(200, height)
		at := ansi.StringWidth(line[:strings.Index(line, "Uptime: 2d 2h")])
		if at != (200-len("Uptime: 2d 2h"))/2 || strings.Index(line, "(117 GiB)") > strings.Index(line, "Uptime") || strings.Index(line, "↓ 2.0 KiB/s") < strings.Index(line, "Uptime") {
			t.Errorf("%d rows: %q", height, line)
		}
	}
}

// The backend says the least, so it goes first and never moves anything.
func TestBackendOnlyTakesRoomThatIsLeft(t *testing.T) {
	t.Parallel()
	const backend = "(BACKEND: SYNCTHING)"
	m := bannerModel("xps")
	m.snapshot.Config.Folders = []syncthing.Folder{{ID: "docs"}}
	m.snapshot.FolderStatus = map[string]syncthing.FolderStatus{"docs": {State: "idle", LocalBytes: 117 << 30}}
	for _, m.height = range []int{bannerHeight - 1, bannerHeight} {
		shownAt := 0
		for m.width = minimumWidth; m.width <= 220; m.width++ {
			header := ansi.Strip(m.headerView(m.width))
			if !strings.Contains(header, backend) {
				if shownAt > 0 {
					t.Fatalf("%d rows: there at %d columns, but not at %d", m.height, shownAt, m.width)
				}
				continue
			}
			if shownAt == 0 {
				shownAt = m.width
			}
			for _, other := range []string{"xps (117 GiB)", "Uptime: 2d 2h", "↓ 2.0 KiB/s  ↑ 0 B/s", "●"} {
				if !strings.Contains(header, other) {
					t.Fatalf("%d columns: the backend is there, %q is not:\n%s", m.width, other, header)
				}
			}
			rows := strings.Split(header, "\n")
			place := func(row, text string) int { return ansi.StringWidth(row[:strings.Index(row, text)]) }
			if len(rows) == 2 && place(rows[0], backend) != place(rows[1], "@") {
				t.Fatalf("not above the device:\n%s", header)
			}
			if at := place(rows[len(rows)-1], "Uptime"); m.width >= 160 && at != (m.width-len("Uptime: 2d 2h"))/2 {
				t.Fatalf("%d columns: the uptime moved to %d", m.width, at)
			}
		}
		if shownAt == 0 {
			t.Errorf("%d rows: never there", m.height)
		}
	}
}
