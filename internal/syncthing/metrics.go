// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package syncthing

import "time"

// RatesBetween derives aggregate and per-peer rates from two consecutive reads.
// A peer or total without a usable earlier sample reports zero.
func RatesBetween(previous, current Connections) (TransferRates, map[string]TransferRates) {
	connectionRates := make(map[string]TransferRates, len(current.Connections))
	for deviceID, connection := range current.Connections {
		before := previous.Connections[deviceID]
		connectionRates[deviceID] = rate(
			connection.At, connection.InBytesTotal, connection.OutBytesTotal,
			before.At, before.InBytesTotal, before.OutBytesTotal,
		)
	}
	return rate(
		current.Total.At, current.Total.InBytesTotal, current.Total.OutBytesTotal,
		previous.Total.At, previous.Total.InBytesTotal, previous.Total.OutBytesTotal,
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
