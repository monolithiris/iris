// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

// Only these events go into a shareable report. Normal logs can include
// account names, arguments, server addresses and local paths.
type joinStep uint8

const (
	gameVerified joinStep = iota
	routeNoReply
	routePortBusy
	routeDirect
	routeSelected
	startingGame
	gameStarted
	dialRefused
	localDial
	localClosed
	channelRequested
	channelFailed
	channelOpened
	channelClosed
	gameExited
)

type joinNotice func(joinStep, uint32)

func (n joinNotice) note(step joinStep) {
	if n != nil {
		n(step, 0)
	}
}
