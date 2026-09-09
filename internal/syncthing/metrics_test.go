// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import (
	"testing"
	"time"
)

func TestTransferRatesUseIndependentConnectionSamples(t *testing.T) {
	t.Parallel()
	client := &Client{}
	started := time.Unix(100, 0)
	client.transferRates(Connections{
		Total: ConnectionTotals{At: started, InBytesTotal: 100, OutBytesTotal: 50},
		Connections: map[string]Connection{
			"REMOTE": {At: started, InBytesTotal: 80, OutBytesTotal: 40},
		},
	})
	total, devices := client.transferRates(Connections{
		Total: ConnectionTotals{At: started.Add(2 * time.Second), InBytesTotal: 300, OutBytesTotal: 150},
		Connections: map[string]Connection{
			"REMOTE": {At: started.Add(2 * time.Second), InBytesTotal: 180, OutBytesTotal: 80},
		},
	})
	if total.Download != 100 || total.Upload != 50 ||
		devices["REMOTE"].Download != 50 || devices["REMOTE"].Upload != 20 {
		t.Fatalf("rates = total:%#v devices:%#v", total, devices)
	}
}
