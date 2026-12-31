// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package lineup builds the VERSUS screen a competitive match shows while it loads.
//
// Wire behavior:
// - The loading screen displays the VERSUS view for 7 s when the post-game instance type is Ranked (9),
// Ranked Offseason (13), or Ruleset (11) marked ranked.
// - Only 53001 sets that instance type (+0x2A4), and only while the match lobby has type 4 (53000) and its
// settings ID (+0x278) changed. 53003 leaves it intact; leaving a game clears it (20304).
// - The teams come from the match lobby roster (53002). The screen matches the local player by account ID (+0x0),
// uses their team (+0xA8) as friendly, and requires one opposing team. Each record holds the card (+0x0),
// rating (+0x68), role (+0xB1), and party group (+0x90).
// - 53003 clears the match lobby state, roster, and settings, so 53002 goes after the "Game Found!" 53003.
// A 53000 replaces only the lobby state so the roster persists when the match lobby arrives on connect.
// - Sending an empty roster on leaving a ranked match prevents stale roster data when a game never connects.
package lineup

import (
	"bytes"
	"encoding/json"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Ranked and Unranked are instance types; the game server sends the same in 20300 +0x78.
const (
	Ranked   = 9
	Unranked = 1
)

// NoRoster is 53002 without players.
func NoRoster() content.Message { return content.Message{"+0x78": []any{}} }

func noRating() content.Message {
	return content.Message{"+0x0": []any{}, "+0x18": 0, "+0x20": 0}
}

// Settings builds 53001 with match lobby game settings. While the match lobby has type 4, the client reads the
// settings ID (+0x278, which must change between matches), map GUID (+0x288), and instance type (+0x2A4).
func Settings(match gamehost.MatchID, mapGUID uint64, instanceType int) content.Message {
	return content.Message{"+0x78": content.Message{
		"+0x278": jamcodec.ID16Hi(uint64(match[0]), uint64(match[1])), "+0x288": jamcodec.ID16Hi(mapGUID, 0), "+0x2A4": instanceType,
	}}
}

// Record is one player of the roster (a 184-byte 53002 record). +0xA0 stays 0: the client then adds the card to
// its card cache.
func Record(card content.Message, team, role int, rating content.Message, group [2]uint64, slot int) content.Message {
	if rating == nil {
		rating = noRating()
	}
	return content.Message{
		"+0x0": card, "+0x68": rating, "+0x90": jamcodec.ID16Hi(group[0], group[1]),
		"+0xA8": team, "+0xAF": slot, "+0xB1": role,
	}
}

// Online is what the lobby knows about a player in the match who is connected to it.
type Online struct {
	Profile *accounts.Profile
	Group   [2]uint64 // the party id
}

// Roster is 53002: every player still in the match, with their rating on the queue card and their group.
// online finds a player by account id; false when they are not connected to the lobby.
func Roster(players []gamehost.LineupEntry, ranked *content.Ranked, card uint64, online func(account uint64) (Online, bool)) (content.Message, error) {
	records := make([]any, 0, len(players))
	slots := map[int]int{}
	for _, p := range players {
		var rating content.Message
		group := [2]uint64{p.Account, 0}
		if who, ok := online(p.Account); ok {
			for _, entry := range ranked.PartyRatings(who.Profile) {
				if m, _ := entry.(content.Message); jamcodec.UintAt(m, "+0x18") == card {
					rating = m
					break
				}
			}
			group = who.Group
		}
		cardValue, err := decodeCard(p.Card)
		if err != nil {
			return nil, err
		}
		slot, seen := slots[p.Team]
		if seen {
			slot++
		}
		slots[p.Team] = slot
		records = append(records, Record(cardValue, p.Team, p.Role, rating, group, slot))
	}
	return content.Message{"+0x78": records}, nil
}

// decodeCard reads a card the game server sent back as JSON; numbers stay exact.
func decodeCard(raw json.RawMessage) (content.Message, error) {
	if len(raw) == 0 {
		return content.Message{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var card content.Message
	if err := dec.Decode(&card); err != nil {
		return nil, err
	}
	return card, nil
}
