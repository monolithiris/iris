// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package reel

import (
	"fmt"

	"openwatch/internal/jamcodec"
)

// Sender is a connection a reel goes to: ordered messages and raw piece datagrams (nibble 15, server.Client.QueuePiece).
type Sender interface {
	QueueReliable(msgID uint32, value jamcodec.Message)
	// QueuePiece sends one piece. An urgent one is shown as soon as it is there (a kill cam); the others go at a lower rate.
	QueuePiece(body []byte, urgent bool)
}

// SendKillCam sends a kill cam to the victim's connection: one 25010 (kind 1, a fresh transfer id, replayID), the pieces,
// then one 25011 naming the killer's entity. The client takes pieces before or after their announcement (makes the
// entry), so the order is free; this one is the stock death script's (n3 send, then n4 play reads 25011's viewpoint).
func SendKillCam(to Sender, ids *IDs, replayID int32, view Viewpoint, reel []byte) (uint16, error) {
	return send(to, ids, Announcement{Kind: KindKillCam, ReplayID: replayID}, reel, func() { to.QueueReliable(ViewpointID, view.Message()) })
}

// SendPOTG sends a Play of the Game reel to one connection: 25010 (kind 2), the pieces, then 25012 with the candidate.
func SendPOTG(to Sender, ids *IDs, c Candidate, reel []byte) (uint16, error) {
	m, err := c.Message()
	if err != nil {
		return 0, err
	}
	return send(to, ids, Announcement{Kind: KindPOTG, ReplayID: c.ReplayID}, reel, func() { to.QueueReliable(CandidateID, m) })
}

// ClearPOTG replaces the client's candidates with an empty slot. Saved highlights also fill this list.
func ClearPOTG(to Sender) {
	to.QueueReliable(CandidateID, Candidate{ReplayID: -1}.wireMessage())
}

// SendGoal gives the client a kind 4 reel and the script and message that start its camera.
func SendGoal(to Sender, ids *IDs, replayID int32, script uint64, message, reel []byte) (uint16, error) {
	return send(to, ids, Announcement{Kind: KindGoal, ReplayID: replayID, Extra: script, Blob: message}, reel, nil)
}

func send(to Sender, ids *IDs, metadata Announcement, reel []byte, after func()) (uint16, error) {
	id, ok := ids.Next()
	if !ok {
		return 0, fmt.Errorf("reel: the match has used every transfer id")
	}
	a, bodies, err := Announce(id, metadata.Kind, metadata.ReplayID, reel)
	if err != nil {
		return 0, err
	}
	a.Extra, a.Blob = metadata.Extra, metadata.Blob
	m, err := a.Message()
	if err != nil {
		return 0, err
	}
	to.QueueReliable(AnnouncementID, m)
	for _, b := range bodies {
		to.QueuePiece(b, metadata.Kind != KindPOTG)
	}
	if after != nil {
		after()
	}
	return id, nil
}
