// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"slices"

	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
)

// 20306, the answer to the game's 21610 ping:
//
//	+0x78 the ping's index
//	+0x80 five stamps, in ns:
//	    [0] the game made the ping [1] the game sent it (the ping's own two)
//	    [2] the server got it [3] the server got it
//	    [4] the server sent the pong: written when the datagram that carries it is built
//
// The game appends the time the pong came and its handler takes
// hold = [4] - [2], total = [5] - [1] and shows PNG = total - hold (total when hold > total), in units of 1e-9 s. Only
// differences of the server's stamps count, so any epoch will do: they are match time in ns, which makes a replay stamp what the live
// server stamped. The ping's stamps [2] and [3] are when the server took it off the socket: of the values it has, the
// time it was got is what fits it. A pong that waited in the queue, or in a lost datagram, must not count the wait as
// the server's: so its send stamp is written anew in every frame that carries it.

// pong is 20306 for a 21610 ping the server got at receivedNS, its send stamp still receivedNS. The game's pings carry two
// stamps; the pong echoes what the ping has.
func pong(ping jamcodec.Message, receivedNS int64) jamcodec.Message {
	stamps := append(slices.Clone(jamcodec.ListAt(ping, "+0x80")), uint64(receivedNS), uint64(receivedNS), uint64(receivedNS))
	return jamcodec.Message{"+0x78": jamcodec.UintAt(ping, "+0x78"), "+0x80": stamps}
}

// stampPongs writes the send stamp of the pongs that may go in this frame: now.
func (c *Client) stampPongs() error {
	if len(c.pongs) == 0 {
		return nil
	}
	now := uint64(c.server.clock.atNS(c.server.now()))
	for k, m := range c.reliable[:min(len(c.reliable), messages.MaxPerKind)] {
		value, ok := c.pongs[m.Seq]
		if !ok {
			continue
		}
		stamps := slices.Clone(jamcodec.ListAt(value, "+0x80"))
		stamps[len(stamps)-1] = now
		encoded, err := c.server.cfg.Messages.Encode(messages.PongID, jamcodec.Message{"+0x78": value["+0x78"], "+0x80": stamps})
		if err != nil {
			return err
		}
		c.reliable[k].Message = encoded
	}
	return nil
}
