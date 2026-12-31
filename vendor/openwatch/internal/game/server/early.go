// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/link"
)

// CommandHolder is a match whose players' commands run at their frame's tick: a datagram that comes before the tick of its newest
// command waits for it (Client.waits). A match that is not one takes each datagram when it comes.
type CommandHolder interface {
	// CommandLead is how many frames the clients' newest commands are kept past the packet frame; 0: none waits.
	CommandLead() int
	// CommandsWait is told the newest command frame of a player's waiting datagrams, 0 when none waits: the player's clock is
	// steered by it (Match.TimeDilation).
	CommandsWait(p Player, frame uint32)
}

// earlyMost is the most ticks a datagram waits. One further ahead (a client whose clock is not steered yet, a tick held back by a
// stall) runs when it comes, with all that wait before it.
const earlyMost = 4

// earlyDatagram is a datagram of the game that waits for its tick.
type earlyDatagram struct {
	due    uint32 // the tick it is handled before: its newest command's frame
	packet link.Packet
}

// waits keeps a datagram back until just before the tick of its newest command, and says whether it did. What the match gets of it then
// (the acknowledgements, the commands) is what it would have got had it come at that moment, so nothing in the match knows of the
// wait. The round trip is measured when it comes (received). One with a message (a ping, a hero pick) does not wait: it is handled when
// it comes, after those that wait.
//
// Retail keeps the client's commands a frame ahead and runs each at its frame (Tim Ford, GDC 2017). Run when it comes, a command is
// a tick early or late by the network's jitter: of 1.16 million commands of live matches (2026-12-29) 90.8 % of the ticks had one a player;
// held with a lead of one frame, 99.0 %.
func (c *Client) waits(p link.Packet) bool {
	h, ok := c.match.(CommandHolder)
	if !ok || h.CommandLead() <= 0 || !c.open || c.restart != nil || p.Flags&(link.SYN|link.FIN) != 0 || c.player.Gone() || !c.player.Spawned() {
		return false
	}
	next, due := uint32(c.runner.tick+1), uint32(0)
	if p.Kind == link.KindFrame && len(p.Payload) > 0 {
		newest, plain := c.newestCommand(p.Payload)
		if !plain {
			return false
		}
		due = newest
	}
	if n := len(c.early); n > 0 {
		due = max(due, c.early[n-1].due) // behind those that wait
	}
	if due <= next || due > next+earlyMost {
		return false
	}
	p.Payload = slices.Clone(p.Payload) // the caller's buffer
	c.early = append(c.early, earlyDatagram{due, p})
	h.CommandsWait(c.player, due)
	return true
}

// newestCommand is the newest command frame of a payload (0: it has none); false when it carries a message or cannot be read, so it is
// handled when it comes.
func (c *Client) newestCommand(payload []byte) (uint32, bool) {
	reader := bits.NewReader(payload)
	reliable, unreliable, err := c.server.cfg.Messages.ReadChannel(reader)
	if err != nil || len(reliable) > 0 || len(unreliable) > 0 {
		return 0, false
	}
	input, err := commands.ReadInto(reader, c.runner.commandScratch[:0])
	if err != nil {
		return 0, false
	}
	if len(input) == 0 {
		return 0, true
	}
	return input[len(input)-1].Frame, true
}

// takeEarly handles the waiting datagrams due before the tick, oldest first (all: every one).
func (c *Client) takeEarly(tick int, all bool) {
	n := 0
	for ; n < len(c.early) && (all || c.early[n].due <= uint32(tick)); n++ {
		p := c.early[n].packet
		c.acked(p.Ack, p.AckBits)
		if p.Kind == link.KindFrame && len(p.Payload) > 0 && !c.player.Gone() {
			c.payloadIn(p.Payload, c.server.now())
		}
	}
	if n == 0 {
		return
	}
	c.early = slices.Delete(c.early, 0, n)
	if h, ok := c.match.(CommandHolder); ok && len(c.early) == 0 {
		h.CommandsWait(c.player, 0)
	}
}
