// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"errors"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

func (q *queueHandlers) joinWaitingRoom(sess *lobby.Session, value jamcodec.Message) {
	if err := q.mm.JoinWaitingRoom(sess.MatchPlayer(), modeGUID(value)); err != nil {
		sess.Logf("[MM] While You Wait refused: %v", err)
		refreshActiveQueue(sess)
		if !errors.Is(err, gamehost.ErrAtCapacity) {
			sess.Send(jamgroups.ChatIn, 20400, services.SystemLine("Could not join While You Wait."))
		}
	}
}

// The client's 44201 update clears the waiting-room flag on the same queue key.
func refreshActiveQueue(sess *lobby.Session) {
	if mm := sess.Server.Matchmaker; mm != nil {
		if key, elapsed := mm.ActiveQueue(sess.Account().ID); key != nil {
			sess.Send(jamgroups.Queue, 44201, queueJoined(key, elapsed))
		}
	}
}
