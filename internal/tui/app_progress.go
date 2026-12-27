// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"context"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

// How complete the other devices are is read once and then follows the events
// of Syncthing, as in its own interface: with a million files one device takes
// half a minute, in which Syncthing counts and does little else.

type progressMsg struct {
	generation int64
	id         int64
	device     string
	folders    map[string]syncthing.Completion
	err        error
	rest       tea.Cmd // reads the next device
}

// progressJob is a device with the folders that are not known for it.
type progressJob struct {
	device  string
	folders []string
}

// readProgress reads what is missing: everything after the start, a lost
// connection and r, later only folders and devices that came to it.
func (m Model) readProgress() (Model, tea.Cmd) {
	if m.progressStop != nil && !m.progressDue {
		return m, nil // looks again at its end
	}
	if m.progressStop != nil {
		m.progressStop()
		m.progressStop = nil
	}
	if m.progressDue || m.progressAsked == nil {
		m.progressAsked = make(map[string]bool)
	}
	m.progressDue = false
	jobs := m.progressJobs()
	m.progressWaits = make(map[string]bool)
	if len(jobs) == 0 {
		return m, nil
	}
	for _, job := range jobs {
		if m.snapshot.Completion[job.device] == nil {
			m.progressWaits[job.device] = true
		}
	}
	m.progressID = m.nextRequestID()
	var ctx context.Context
	ctx, m.progressStop = context.WithCancel(m.ctx)
	return m, progressCmd(ctx, m.client, m.generation, m.progressID, jobs)
}

// progressJobs has the connected devices first. It also forgets folders that
// are not shared any more.
func (m *Model) progressJobs() []progressJob {
	shared := make(map[string]map[string]bool)
	for _, folder := range m.snapshot.Config.Folders {
		for _, member := range folder.Devices {
			if member.DeviceID == m.snapshot.System.MyID {
				continue
			}
			if shared[member.DeviceID] == nil {
				shared[member.DeviceID] = make(map[string]bool)
			}
			shared[member.DeviceID][folder.ID] = true
		}
	}
	known := make(map[string]map[string]syncthing.Completion)
	for device, folders := range m.snapshot.Completion {
		for folder, completion := range folders {
			if shared[device][folder] {
				if known[device] == nil {
					known[device] = make(map[string]syncthing.Completion)
				}
				known[device][folder] = completion
			}
		}
	}
	m.snapshot.Completion = known
	var jobs []progressJob
	for _, device := range slices.Sorted(maps.Keys(shared)) {
		job := progressJob{device: device}
		for _, folder := range slices.Sorted(maps.Keys(shared[device])) {
			if pair := device + "\x00" + folder; !m.progressAsked[pair] {
				m.progressAsked[pair] = true
				job.folders = append(job.folders, folder)
			}
		}
		if len(job.folders) > 0 {
			jobs = append(jobs, job)
		}
	}
	slices.SortStableFunc(jobs, func(a, b progressJob) int {
		connected := m.snapshot.Connections.Connections
		switch {
		case connected[a.device].Connected == connected[b.device].Connected:
			return strings.Compare(a.device, b.device)
		case connected[a.device].Connected:
			return -1
		}
		return 1
	})
	return jobs
}

func progressCmd(ctx context.Context, client Client, generation, id int64, jobs []progressJob) tea.Cmd {
	return func() tea.Msg {
		folders, err := client.DeviceProgress(ctx, jobs[0].device, jobs[0].folders)
		msg := progressMsg{generation: generation, id: id, device: jobs[0].device, folders: folders, err: err}
		if len(jobs) > 1 && ctx.Err() == nil {
			msg.rest = progressCmd(ctx, client, generation, id, jobs[1:])
		}
		return msg
	}
}

func (m Model) updateProgress(msg progressMsg) (Model, tea.Cmd) {
	if msg.generation != m.generation || msg.id != m.progressID {
		m.unchanged = true
		return m, nil
	}
	if m.snapshot.Completion[msg.device] == nil {
		m.snapshot.Completion[msg.device] = make(map[string]syncthing.Completion)
	}
	maps.Copy(m.snapshot.Completion[msg.device], msg.folders)
	delete(m.progressWaits, msg.device)
	if msg.rest != nil {
		return m, msg.rest
	}
	m.progressStop()
	m.progressStop = nil
	return m.readProgress()
}

// progressKnown is false until a device was read for the first time.
func (m Model) progressKnown(device string) bool {
	return m.snapshot.Completion != nil && !m.progressWaits[device]
}
