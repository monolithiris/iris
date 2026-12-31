// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamgroups"
)

// The client's restriction table (jamgroups.Restrictions, read in the 1.74 image and shown in the client 2026-11-20): one
// slot per kind of restriction, STUUXPARSRestriction + 1, with a value, 0 for none. 41604 sets the slots it lists and
// 41605 clears one. The table lives as long as the client's connection, so a login starts it empty.
const (
	// SlotSilence (Silence, 3) puts the client's silence box in place of its chat input, with the time left (07C/6C67)
	// or for ever (6C68). The value is the end in Unix milliseconds, which the client compares with its own clock.
	SlotSilence = 4
	// SlotCompBan (MultipleSuspensionCompBan, 7) locks every competitive card with the text of a ban during three or more
	// seasons (7C8A), and the client refuses to open them.
	SlotCompBan = 8
)

// restrictedForever is the value of a slot that does not end.
const restrictedForever = ^uint64(0)

// restrictions are the slots the server sets and their values for the player now, 0 for a restriction that does not hold.
func (c *Content) restrictions(p *accounts.Profile) [][2]uint64 {
	var silence, compBan uint64
	if p.Silenced(time.Unix(int64(c.clock()), 0)) {
		silence = restrictedForever
		if p.SilencedUntil != accounts.Forever {
			silence = uint64(p.SilencedUntil) * 1000
		}
	}
	if p.CompBanSeason == c.Ranked.Current().Number {
		compBan = restrictedForever
	}
	return [][2]uint64{{SlotSilence, silence}, {SlotCompBan, compBan}}
}

// Restrictions is 41604: the slots of the player's restrictions that hold now.
func (c *Content) Restrictions(p *accounts.Profile) Message {
	slots := []any{}
	for _, r := range c.restrictions(p) {
		if r[1] != 0 {
			slots = append(slots, Message{"+0x0": r[1], "+0x8": r[0]})
		}
	}
	return Message{"+0x78": slots}
}

// restrictionMessages are the player's restrictions sent again: 41604, then a 41605 for each slot that does not hold, so
// a restriction lifted while the client is connected goes.
func (c *Content) restrictionMessages(p *accounts.Profile) []Msg {
	out := []Msg{{jamgroups.Restrictions, 41604, c.Restrictions(p)}}
	for _, r := range c.restrictions(p) {
		if r[1] == 0 {
			out = append(out, Msg{jamgroups.Restrictions, 41605, Message{"+0x78": r[0]}})
		}
	}
	return out
}

// SilenceFlag is 20811: +0x80 is on while the player is silenced. The client then shows its silence popup (07C/6CDC)
// once a game start, at the login or at once for a live silence (shown in the 1.74 client 2026-11-20). +0x81 would make
// the client refuse every line it sends, and is never set.
//
// The client copies the whole message over its lobby status, so every field it carries is set, not only the silence:
// +0x88 off greys out Options > Sound > Voice Chat Mic Volume and push to talk opens no mic (no voice frame leaves the
// client, its voice log never mutes or unmutes the input), and +0x89 off greys out Voice Chat Volume. Both stay on, also
// while silenced: a silence keeps the group's voice, and the lobby refuses the team channel itself.
func (c *Content) SilenceFlag(p *accounts.Profile) Message {
	silenced := p.Silenced(time.Unix(int64(c.clock()), 0))
	return Message{"+0x78": Message{
		"+0x0":  Message{"+0x8": silenced},
		"+0x10": Message{"+0x0": voiceMicOn, "+0x1": voiceChatOn},
	}}
}

// The voice switches of 20811 (+0x88, +0x89): a player may use the mic and hear voice chat.
const (
	voiceMicOn  = true
	voiceChatOn = true
)
