// Copyright (c) 2026 IlyaZar
// SPDX-License-Identifier: MIT

package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/syncshell/syncshell-tui/internal/syncthing"
)

func TestDeviceSaysWhyItIsNotReached(t *testing.T) {
	t.Parallel()
	at := func(minute int) time.Time { return time.Date(2026, 12, 28, 21, minute, 0, 0, time.Local) }
	m := clientModel(&fakeClient{})
	m.snapshot.Discovery = map[string]syncthing.DiscoveryEntry{"PHONE": {Addresses: []string{"tcp://10.0.0.2:22000"}}}
	m.snapshot.System.LastDialStatus = map[string]syncthing.DialStatus{
		"dynamic":               {When: at(9), Error: "of another device"},
		"tcp://phone.lan:22000": {When: at(5), Error: "dial: lookup phone.lan: no such host"},
		"tcp://10.0.0.2:22000":  {When: at(7), Error: "dial tcp 10.0.0.2:22000: connect: no route to host"},
		"tcp://10.0.0.3:22000":  {When: at(8), Error: "timeout"},
	}
	phone := syncthing.Device{DeviceID: "PHONE", Addresses: []string{"tcp://phone.lan:22000"}}
	rows := func(device syncthing.Device) string {
		return ansi.Strip(strings.Join(m.remoteConnectivityRows(device, 80), "\n"))
	}
	if got := rows(phone); !strings.Contains(got, "no route to host (21:07)") {
		t.Errorf("no reason in\n%s", got)
	}
	phone.Paused = true
	if got := rows(phone); strings.Contains(got, "Last attempt") {
		t.Errorf("a paused device is not tried:\n%s", got)
	}
}
