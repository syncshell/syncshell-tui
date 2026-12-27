// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"maps"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// ratesInterval is short enough for a rate that is called current. It costs one
// small request; everything else is read when Syncthing reports a change.
const ratesInterval = 2 * time.Second

// ratesLimit ends a request that hangs; the next one may get through.
const ratesLimit = 10 * time.Second

type ratesDueMsg struct{ generation int64 }

type ratesMsg struct {
	generation  int64
	connections syncthing.Connections
	err         error
}

func ratesAfterCmd(generation int64, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg { return ratesDueMsg{generation} })
}

func (m Model) updateRatesDue(msg ratesDueMsg) (Model, tea.Cmd) {
	m.unchanged = true
	if msg.generation != m.generation || m.link.ended() {
		return m, nil
	}
	if m.link != linkOnline {
		return m, ratesAfterCmd(m.generation, ratesInterval) // the reload finds the way back
	}
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, ratesLimit)
		defer cancel()
		connections, err := m.client.Connections(ctx)
		return ratesMsg{m.generation, connections, err}
	}
}

func (m Model) updateRates(msg ratesMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation {
		m.unchanged = true
		return m, nil
	}
	next := ratesAfterCmd(m.generation, ratesInterval)
	if msg.err != nil || m.link != linkOnline {
		m.ratesKnown, m.ratesFrom = false, syncthing.Connections{}
		return m, next // whether the link is lost is for the reload to say
	}
	known := !m.ratesFrom.Total.At.IsZero()
	rates, each := syncthing.RatesBetween(m.ratesFrom, msg.connections)
	same := known == m.ratesKnown && rates == m.rates && maps.Equal(each, m.connectionRates) &&
		maps.EqualFunc(m.snapshot.Connections.Connections, msg.connections.Connections, func(a, b syncthing.Connection) bool {
			return a.Connected == b.Connected && a.Paused == b.Paused && a.Address == b.Address
		})
	m.ratesKnown, m.rates, m.connectionRates, m.ratesFrom = known, rates, each, msg.connections
	m.snapshot.Connections = msg.connections
	m.unchanged = same // nothing to draw
	return m, next
}
