// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"math/rand/v2"
	"slices"

	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

// addRoomAI handles 24003's hero, team and difficulty selections: room rows, which Start sends to the match as AI
// players the game server plays (match/ai.go) when they sit on a team.
func addRoomAI(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil || roomStarting(party.Custom) || sess.Server.GameHeroes == nil {
		return
	}
	room := party.Custom
	for _, raw := range jamcodec.ListAt(value, "+0x78") {
		entry, ok := raw.(jamcodec.Message)
		if !ok {
			continue
		}
		team, difficulty := jamcodec.UintAt(entry, "+0x8"), jamcodec.UintAt(entry, "+0xC")
		if team > services.CustomFreeForAllTeam || difficulty < 1 || difficulty > 3 {
			continue
		}
		hero := jamcodec.UintAt(entry, "+0x0")
		if hero == 0 {
			choices := sess.Server.GameHeroes.All()
			if len(choices) == 0 {
				continue
			}
			hero = choices[rand.IntN(len(choices))].GUID
		}
		if _, ok := sess.Server.GameHeroes.Get(hero); !ok {
			continue
		}
		place, free := teamSeat(room, 0, int(team))
		if !free {
			continue
		}
		room.NextAI++
		id := uint64(0x7A00000000000000) + room.NextAI
		room.AI = append(room.AI, services.CustomAI{ID: id, Hero: hero, Difficulty: uint8(difficulty)})
		room.Slots[id] = place
	}
	syncRoomMatch(sess, party)
	publishRoster(sess.Server, party)
}

// removeRoomAI handles 24004's room identity. IDs are monotonic within the room and never reused after removal.
func removeRoomAI(sess *lobby.Session, value jamcodec.Message) {
	removeAI(sess, jamcodec.UintAt(jamcodec.MessageAt(value, "+0x88"), "+0x0"))
}

// kickRoomAI handles 24002 {id16}: the roster's Remove on an AI row and Remove All AI, one message per AI (a capture
// of Remove All with eleven AI held eleven 24002), and Remove From Game on a player's row.
func kickRoomAI(sess *lobby.Session, value jamcodec.Message) {
	id := jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	party := editableRoom(sess)
	if party == nil {
		return
	}
	if slices.ContainsFunc(party.Custom.AI, func(ai services.CustomAI) bool { return ai.ID == id }) {
		removeAI(sess, id)
		return
	}
	removeCustomPlayer(sess, party, id)
}

func removeAI(sess *lobby.Session, id uint64) {
	party := editableRoom(sess)
	if party == nil || roomStarting(party.Custom) {
		return
	}
	room := party.Custom
	index := slices.IndexFunc(room.AI, func(ai services.CustomAI) bool { return ai.ID == id })
	if index < 0 {
		return
	}
	room.AI = slices.Delete(room.AI, index, index+1)
	delete(room.Slots, id)
	syncRoomMatch(sess, party)
	publishRoster(sess.Server, party)
}

// roomStarting reports whether the room's Start is under way and its match not yet made: AI added or removed then
// would miss it. Once the match is on, its AI players follow the room's (syncRoomMatch).
func roomStarting(room *services.CustomRoom) bool {
	return room.Starting && room.Match == [2]int64{}
}
