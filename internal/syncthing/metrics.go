// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import "time"

func (c *Client) transferRates(current Connections) (TransferRates, map[string]TransferRates) {
	c.rateMu.Lock()
	defer c.rateMu.Unlock()
	previous := c.previousTotals
	c.previousTotals = current.Total
	previousConnections := c.previousConnections
	nextConnections := make(map[string]Connection, len(current.Connections))
	connectionRates := make(map[string]TransferRates, len(current.Connections))
	for deviceID, connection := range current.Connections {
		before := previousConnections[deviceID]
		connectionRates[deviceID] = rate(
			connection.At, connection.InBytesTotal, connection.OutBytesTotal,
			before.At, before.InBytesTotal, before.OutBytesTotal,
		)
		nextConnections[deviceID] = connection
	}
	c.previousConnections = nextConnections
	return rate(
		current.Total.At, current.Total.InBytesTotal, current.Total.OutBytesTotal,
		previous.At, previous.InBytesTotal, previous.OutBytesTotal,
	), connectionRates
}

func rate(
	currentTime time.Time,
	currentIn, currentOut int64,
	previousTime time.Time,
	previousIn, previousOut int64,
) TransferRates {
	seconds := currentTime.Sub(previousTime).Seconds()
	if previousTime.IsZero() || seconds <= 0 {
		return TransferRates{}
	}
	return TransferRates{
		Download: max(0, int64(float64(currentIn-previousIn)/seconds)),
		Upload:   max(0, int64(float64(currentOut-previousOut)/seconds)),
	}
}
