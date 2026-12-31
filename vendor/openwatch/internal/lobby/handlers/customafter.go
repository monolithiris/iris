// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// What comes after a custom game's match, by its room's lobby rules (lobbyRules): the game server reports the match over
// by its rules (gamehost.Finished), and the room shuffles or swaps its teams, moves its map on, and goes back to the
// room, makes the match again in place, or plays its next map (through the room, since the games load it).

// GameFinished handles the end of a custom game or a competitive rejoin. The caller holds the state lock.
func GameFinished(s *lobby.Server, ev gamehost.Finished) {
	if ev.RejoinsClosed {
		for _, drop := range s.Rejoins {
			if drop.Match == ev.Match {
				finishDrop(s, drop)
			}
		}
		return
	}
	for _, party := range s.Social.CustomRooms() {
		if party.Custom.Match == [2]int64(ev.Match) {
			afterMatch(s, party)
			return
		}
	}
}

// afterMatch applies the room's lobby rules to the match that is over. A room with a Restart or Back to Lobby under way,
// or with no member online to act for it, leaves it to the game server, which sends the players home.
func afterMatch(s *lobby.Server, party *services.Party) {
	room := party.Custom
	mm, ok := s.Matchmaker.(*matchmaker.Matchmaker)
	sess := roomSession(s, party)
	if !ok || sess == nil || len(room.Returning) > 0 {
		return
	}
	rules := roomRules(room)
	if room.MapsPlayed == nil {
		room.MapsPlayed = map[uint64]int{}
	}
	room.MapsPlayed[room.PlayingMap]++
	room.MapMatches++
	mapDone := room.MapMatches >= matchesPerMap(room)
	if mapDone {
		room.MapMatches = 0
	}
	switch {
	case room.FFASeats() > 0:
		// Both seat lanes are one list in free-for-all. Do not swap or shuffle them as teams.
	case rules.shuffle == EveryMatchPerformRule || (rules.shuffle == OnMapFinishPerformRule && mapDone):
		shuffleTeams(room, mm.Pick)
	case rules.swapTeams:
		swapTeams(room)
		room.SetLayout(room.TeamLimits(), 0)
	}
	publishRoster(s, party)
	if rules.mapChange == EveryMapChangeRule || (rules.mapChange == OnMapFinishMapChangeRule && mapDone) {
		next := nextMap(room, rules.nextMap, mm.Pick)
		room.MapGUID, room.MapMode = next[0], next[1]
	}
	back := rules.backToRoom != NeverBackToLobbyRule && (rules.backToRoom != OnMapFinishBackToLobbyRule || mapDone)
	q := &queueHandlers{mm: mm}
	sess.Logf("[custom] The match is over (%s; map done %v): back to the room %v, next map 0x%X", rules, mapDone, back,
		jamcodec.UintAt(roomMap(room), "+0x138"))
	if back {
		q.returnCustomRoom(sess, party, false)
		return
	}
	q.restartCustomGame(sess, party) // the next match, on this map or another, as a Restart makes it

}

// roomSession is the session that acts for the room: its owner's, else any member's online; nil when none is.
func roomSession(s *lobby.Server, party *services.Party) *lobby.Session {
	if sess := s.SessionOf(party.RoomOwner().ID); sess != nil {
		return sess
	}
	for _, member := range party.RoomMembers() {
		if sess := s.SessionOf(member.ID); sess != nil {
			return sess
		}
	}
	return nil
}

// twoSidedModes are the modes whose match one team attacks and the other defends (mode graph 0xF4A): Assault, Escort,
// Hybrid and Assault Test.
var twoSidedModes = []uint64{guidname.ModeAssault, guidname.ModeEscort, guidname.ModeHybrid, guidname.ModeAssaultTest}

// competitiveRulesKey is the mode setting Competitive Rules (0x2548): its match plays both sides itself.
const competitiveRulesKey = 0x2548 // HYPOTHESIS (main's value)

// matchesPerMap is how many matches make the room's map done (the lobby rules' "on map finish", the mirror): two in a
// two-sided mode, the teams taking the other side in the second (swapTeamsIfNoShuffle), unless Competitive Rules play
// both sides in one; one in any other mode.
func matchesPerMap(room *services.CustomRoom) int {
	_, mode, setup, ok := roomChoice(room)
	if !ok || !slices.Contains(twoSidedModes, mode) {
		return 1
	}
	for _, s := range setup.ModeRules {
		if s.ID == competitiveRulesKey && s.Bits != 0 {
			return 1
		}
	}
	return 2
}

// seated are the room's members and AI on its two teams, in a stable order.
func seated(room *services.CustomRoom) []uint64 {
	var out []uint64
	for id, place := range room.Slots {
		if place.Section == services.SectionTeams && (place.Team == 0 || place.Team == 1) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// swapTeams puts every player and AI on a team on the other one, in the same seat.
func swapTeams(room *services.CustomRoom) {
	for _, id := range seated(room) {
		place := room.Slots[id]
		place.Team = 1 - place.Team
		room.Slots[id] = place
	}
}

// shuffleTeams deals the players and AI on the teams out to them again at random (the rule RandomShuffleRule), each
// team keeping how many it has.
func shuffleTeams(room *services.CustomRoom, pick func(n int) int) {
	ids := seated(room)
	first := 0
	for _, id := range ids {
		if room.Slots[id].Team == 0 {
			first++
		}
	}
	for i := len(ids) - 1; i > 0; i-- {
		j := pick(i + 1)
		ids[i], ids[j] = ids[j], ids[i]
	}
	for i, id := range ids {
		team, slot := 0, i
		if i >= first {
			team, slot = 1, i-first
		}
		room.Slots[id] = services.CustomSlot{Section: services.SectionTeams, Team: team, Slot: slot}
	}
}

// nextMap is the map entry that follows the room's in its map list, as its key (mapEntryKey): the next one in order
// (InOrderNextMapRule), another one at random (RandomNextMapRule), or the one whose map the room played least, the first
// after its own among those (CalculateNextMapRule: INFERRED, the client computes nothing of it that is known). The
// room's own entry when its list has no other. A map in two modes has two entries, so the next one may be the same map in
// its other mode.
func nextMap(room *services.CustomRoom, rule uint32, pick func(n int) int) [2]uint64 {
	maps := roomMaps(room)
	current := roomMap(room)
	if len(maps) < 2 || current == nil {
		return [2]uint64{room.MapGUID, room.MapMode}
	}
	at := 0
	for i, raw := range maps {
		if entry, ok := raw.(jamcodec.Message); ok && mapEntryKey(entry) == mapEntryKey(current) {
			at = i
		}
	}
	key := func(i int) [2]uint64 {
		entry, _ := maps[i%len(maps)].(jamcodec.Message)
		return mapEntryKey(entry)
	}
	next := (at + 1) % len(maps)
	switch rule {
	case RandomNextMapRule:
		next = (at + 1 + pick(len(maps)-1)) % len(maps)
	case CalculateNextMapRule:
		for step := 2; step < len(maps); step++ {
			if i := (at + step) % len(maps); room.MapsPlayed[key(i)[0]] < room.MapsPlayed[key(next)[0]] {
				next = i
			}
		}
	}
	return key(next)
}
