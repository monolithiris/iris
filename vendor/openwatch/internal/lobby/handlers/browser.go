// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// The custom game browser.
//
// The client sends a search (40703) while no search is in flight and waits for 40603, which replaces the result list
// unless +0x85 is 3 (join-by-code lookup). 40702, 40701, and 40700 request the Recent, Favorites, and All Games code
// lists answered by 40602, 40601, and 40600.
//
// Each listed game is a 0x1F8 entry: +0x0 holds the room info (+0x0 game info, +0x98 room ID, +0xA8 join pair, +0xB8
// map header, +0xC0 mode name string ID, +0xC8/+0xC9 occupancy, +0xCA..+0xCD capacity, +0xCF hidden flag, +0x100
// title), followed by two player cards at +0x128 and +0x190.
//
// Join sends 52900 (answered with 53000 type 1 and room messages) or 24020 (answered with 23320 matching the request
// pair). 23320-23325 mirror the 23312-23317 snapshot layouts.

const (
	browserSearchID = 40703
	browserGamesID  = 40603 // the answer to a search
	browserJoinID   = 24020
	// lobbyRequestID is the match lobby request {+0x78 lobby id, +0x88 the pair, ...}.
	lobbyRequestID = 52900
	roomJoinedID   = 23320
	// 20803 lobby error codes for failed room joins.
	roomJoinInAnotherRoom = 47 // 07C/0838
	roomJoinWhileQueued   = 48 // 07C/0837
	roomJoinFull          = 52 // 07C/0C96
	roomJoinUnavailable   = 56 // 07C/0C97
)

func registerBrowser(s *lobby.Server) {
	s.Router.Add(jamgroups.BrowserOut, browserSearchID, browserSearch)
	s.Router.Add(jamgroups.BrowserOut, 40700, allGames)
	s.Router.Add(jamgroups.BrowserOut, 40701, favoriteCodes)
	s.Router.Add(jamgroups.BrowserOut, 40702, recentCodes)
	s.Router.Add(jamgroups.BrowserOut, favoriteID, markFavorite)
	s.Router.AddFanOut(jamgroups.GameRequest, browserJoinID, func(sess *lobby.Session, value jamcodec.Message) {
		joinCustomRoom(sess, value, true)
	})
	s.Router.AddFanOut(jamgroups.MatchLobbyOut, lobbyRequestID, joinMatchLobby)
}

// browserSearch answers a search with the custom game rooms the player may find (mayFind). A search whose texts
// (+0x78 +0x70) are all shared codes lists the rooms that play one of them: a code's Game Lobbies (INFERRED).
func browserSearch(sess *lobby.Session, value jamcodec.Message) {
	var codes []string
	for _, raw := range jamcodec.ListAt(jamcodec.MessageAt(value, "+0x78"), "+0x70") {
		text, _ := raw.(string)
		if code := strings.ToUpper(strings.TrimSpace(text)); code != "" {
			if findCode(sess.Server, code) == nil {
				codes = nil
				break
			}
			codes = append(codes, code)
		}
	}
	search := jamcodec.MessageAt(value, "+0x78")
	mm, _ := sess.Server.Matchmaker.(*matchmaker.Matchmaker)
	games := []any{}
	for _, party := range sess.Server.Social.CustomRooms() {
		if mayFind(party, sess.Account()) && (len(codes) == 0 || slices.Contains(codes, roomCode(party.Custom))) && filtersPass(search, party.Custom, mm) {
			games = append(games, browserEntry(party, mm))
		}
	}
	sess.Send(jamgroups.GameBrowser, browserGamesID, jamcodec.Message{
		"+0x78": int64(0), "+0x80": uint64(0), "+0x84": false, "+0x85": uint64(0), "+0x88": games,
	})
	sess.Logf("[custom] Game browser search: %d games%s", len(games), searchText(jamcodec.MessageAt(value, "+0x78")))
}

// The browser's Filters screen (Game Modes, Maps: texts 0x59B6, 0x59B7) sends the modes and maps it shows as lists of the
// search: +0x18 the game modes' GUIDs, +0x30 the maps' (seen in game: unticking Assault sent the eight other modes, and
// the maps came as 64 GUIDs). An empty list filters nothing.
const (
	filterModes = "+0x18"
	filterMaps  = "+0x30"
)

// Party space filter at +0x68: +0x0 party size, +0x1 enabled (Room In Game or Room In Lobby), +0x2 Room In Lobby
// (any free seat including spectators rather than team seats only).
const (
	filterParty      = "+0x68"
	filterPartySize  = "+0x0"
	filterPartyOn    = "+0x1"
	filterPartyLobby = "+0x2"
)

// Search words (+0x0, word text at +0x78), hero filter (+0x48), and Workshop Games filter (+0x6C).
const (
	filterWords      = "+0x0"
	filterHeroes     = "+0x48"
	filterWorkshop   = "+0x6C" // Workshop Games, property 60CB (0033.114)
	workshopExcluded = 1
	workshopOnly     = 2
)

// filtersPass reports whether the room's map and its mode are among those the search's filters show, it lets a hero
// the filters show be played, it has space for the party when the search asks for that, and the search's words name it.
// mm names the maps and modes (nil: no names).
func filtersPass(search jamcodec.Message, room *services.CustomRoom, mm *matchmaker.Matchmaker) bool {
	switch jamcodec.UintAt(search, filterWorkshop) {
	case workshopExcluded:
		if room.HasWorkshopRules() {
			return false
		}
	case workshopOnly:
		if !room.HasWorkshopRules() {
			return false
		}
	}
	mapEntry := roomMap(room)
	key := mapEntryKey(mapEntry)
	mapGUID, mode := key[0], key[1]
	party := jamcodec.MessageAt(search, filterParty)
	if jamcodec.UintAt(party, filterPartyOn) != 0 {
		free := freeTeamSeats(room) // Room In Game
		if jamcodec.UintAt(party, filterPartyLobby) != 0 {
			free = freeSeats(room) // Room In Lobby
		}
		if uint64(max(free, 0)) < jamcodec.UintAt(party, filterPartySize) {
			return false
		}
	}
	if !inFilter(jamcodec.ListAt(search, filterModes), mode) || !inFilter(jamcodec.ListAt(search, filterMaps), mapGUID) {
		return false
	}
	if heroes := jamcodec.ListAt(search, filterHeroes); len(heroes) != 0 {
		var teams [2]gamehost.TeamSettings
		if mapEntry != nil {
			teams = heroSettings(mapMode(room, mapEntry))
		}
		if !heroesPass(heroes, teams) {
			return false
		}
	}
	words := jamcodec.ListAt(search, filterWords)
	return len(words) == 0 || wordsPass(words, roomTexts(room, mapGUID, mode, mm))
}

// heroesPass reports whether either team's hero roster allows a hero of the list; an empty list filters nothing. A room is
// listed for any ticked hero it allows, not only for all of them (INFERRED: the screen ticks every hero at first, and
// a room whose roster leaves one out would be hidden by that).
func heroesPass(heroes []any, teams [2]gamehost.TeamSettings) bool {
	return len(heroes) == 0 || slices.ContainsFunc(heroes, func(v any) bool {
		hero, ok := jamcodec.Uint(v)
		return ok && (teams[0].Allows(hero) || teams[1].Allows(hero))
	})
}

// roomTexts are what a search word may name of the room, in lower case: its name, its shared code, its map's and its
// mode's names, and its team sizes as 6v6.
func roomTexts(room *services.CustomRoom, mapGUID, mode uint64, mm *matchmaker.Matchmaker) []string {
	sizes := room.TeamLimits()
	texts := []string{roomName(room), roomCode(room), fmt.Sprintf("%dv%d", sizes[0], sizes[1])}
	if n := room.FFASeats(); n > 0 {
		texts[2] = fmt.Sprintf("%d player ffa", n)
	}
	if mm != nil {
		mapName, modeName := mm.Names(mapGUID, mode)
		texts = append(texts, mapName, modeName)
	}
	for i, text := range texts {
		texts[i] = strings.ToLower(text)
	}
	return texts
}

// wordsPass reports whether every word of the search is in one of the room's texts, case aside. The client sends with
// each word the maps and modes whose names hold it, but how the retail server matched a word is not in the client, so
// the server matches the names itself (INFERRED).
func wordsPass(words []any, texts []string) bool {
	for _, raw := range words {
		entry, _ := raw.(jamcodec.Message)
		word := strings.ToLower(strings.TrimSpace(jamcodec.StringAt(entry, "+0x78")))
		if word != "" && !slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(text, word) }) {
			return false
		}
	}
	return true
}

// inFilter reports whether the GUID is in the filter's list; an empty list holds everything.
func inFilter(list []any, guid uint64) bool {
	if len(list) == 0 {
		return true
	}
	return slices.ContainsFunc(list, func(v any) bool { n, ok := jamcodec.Uint(v); return ok && n == guid })
}

// searchText formats the search request's words and non-empty filter fields for logging.
// Search entries carry the word (+0x78), matched map/name/mode IDs (+0x0, +0x18, +0x48), and team sizes (+0x60).
// Filter fields include modes (+0x18), maps (+0x30), heroes (+0x48), party space (+0x68), Workshop filter (+0x6C),
// and platform filter (+0x6D). Max Ping and Show Games are applied client-side.
func searchText(search jamcodec.Message) string {
	var parts []string
	for _, raw := range jamcodec.ListAt(search, "+0x0") {
		word, _ := raw.(jamcodec.Message)
		parts = append(parts, fmt.Sprintf("word %q maps %v names %v modes %v sizes %v", jamcodec.StringAt(word, "+0x78"),
			jamcodec.ListAt(word, "+0x0"), jamcodec.ListAt(word, "+0x18"), jamcodec.ListAt(word, "+0x48"), jamcodec.ListAt(word, "+0x60")))
	}
	for _, key := range slices.Sorted(maps.Keys(search)) {
		if key == "+0x0" || key == "+0x70" || isEmpty(search[key]) {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %v", key, search[key]))
	}
	if len(parts) == 0 {
		return ""
	}
	return "; " + strings.Join(parts, "; ")
}

// isEmpty reports whether a decoded value is its kind's zero: a number 0, false, "", or a struct or list with nothing
// set.
func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case jamcodec.Message:
		for _, inner := range x {
			if !isEmpty(inner) {
				return false
			}
		}
		return true
	}
	n, ok := jamcodec.Uint(v)
	return ok && n == 0
}

// browserEntry is a room as the browser lists it.
func browserEntry(party *services.Party, mm *matchmaker.Matchmaker) jamcodec.Message {
	room := party.Custom
	players, spectators := occupancy(room)
	teamLimits, ffa := room.TeamLimits(), room.FFASeats()
	if ffa > 0 {
		teamLimits = [2]int{}
	}
	card := roomInfo(party, roomName(room))["+0x0"]
	mapGUID := uint64(0)
	if mapEntry := roomMap(room); mapEntry != nil {
		mapGUID = jamcodec.UintAt(mapEntry, "+0x138")
	}
	modes := map[uint64]bool{}
	for _, raw := range roomMaps(room) {
		if entry, ok := raw.(jamcodec.Message); ok {
			modes[jamcodec.UintAt(jamcodec.MessageAt(entry, "+0x0"), "+0xB0")] = true
		}
	}
	var modeLabel uint64
	if len(modes) == 1 && mm != nil {
		for mode := range modes {
			modeLabel = mm.ModeNameGUID(mode)
		}
	}
	return jamcodec.Message{
		"+0x0": jamcodec.Message{
			"+0x0":   jamcodec.Clone(jamcodec.MessageAt(room.Settings, "+0x128")),
			"+0x98":  jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}},
			"+0xB8":  mapGUID,
			"+0xC0":  modeLabel,
			"+0xC8":  int64(players),
			"+0xC9":  int64(spectators),
			"+0xCA":  int64(room.Observers()),
			"+0xCB":  int64(teamLimits[0]),
			"+0xCC":  int64(teamLimits[1]),
			"+0xCD":  int64(ffa),
			"+0xCE":  uint64(len(modes)),
			"+0xCF":  false,
			"+0x100": roomName(room),
		},
		"+0x128": jamcodec.Clone(card),
		"+0x190": jamcodec.Clone(card),
	}
}

// occupancy is how many of the room's seats are players' and how many spectators'.
func occupancy(room *services.CustomRoom) (players, spectators int) {
	for _, place := range room.Slots {
		switch place.Section {
		case services.SectionSpectators:
			spectators++
		case services.SectionTeams:
			players++
		}
	}
	return players, spectators
}

// freeSeats is how many seats the room's browser row shows free: its capacity (+0xCA to +0xCC) less who sits.
func freeSeats(room *services.CustomRoom) int {
	players, spectators := occupancy(room)
	return room.Observers() + playableSeats(room) - players - spectators
}

// freeTeamSeats is how many of the two teams' seats nobody sits in.
func freeTeamSeats(room *services.CustomRoom) int {
	players, _ := occupancy(room)
	return playableSeats(room) - players
}

func playableSeats(room *services.CustomRoom) int {
	if n := room.FFASeats(); n > 0 {
		return n
	}
	teams := room.TeamLimits()
	return teams[0] + teams[1]
}

// joinListedRoom is Join on a listed room, or an accepted invite (24006, whose +0x78 is the room id too): the player
// joins the room as a guest and keeps their own party, and leaves a match the room does not play. A player in another
// room joins none.
func joinListedRoom(sess *lobby.Session, value jamcodec.Message) {
	joinCustomRoom(sess, value, false)
}

func joinCustomRoom(sess *lobby.Session, value jamcodec.Message, expectsResult bool) {
	s := sess.Server
	pair := jamcodec.ListAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	id := lobbyIDAt(value)
	refuse := func(code uint64) {
		if expectsResult && len(pair) == 2 {
			// Any nonzero result clears the matching pending 24020 join request.
			sess.Send(jamgroups.CustomGames, roomJoinedID, jamcodec.Message{
				"+0x78": uint64(1),
				"+0x80": jamcodec.Message{"+0x30": jamcodec.Message{"+0x0": pair}},
			})
		}
		sess.Send(jamgroups.Lobby, partyError, jamcodec.Message{"+0x78": code})
	}
	party := s.Social.RoomByID(uint64(id[0]))
	if party == nil || roomLobby(party.Custom) != id {
		sess.Logf("[custom] Join for room %X, which is gone", uint64(id[0]))
		refuse(roomJoinUnavailable)
		return
	}
	var section *services.Section
	if !expectsResult && jamcodec.IntAt(value, "+0x99") == spectateFriendAction {
		spectators := services.SectionSpectators
		section = &spectators
	}
	admitCustomRoom(sess, party, section, refuse)
}

func admitCustomRoom(sess *lobby.Session, party *services.Party, section *services.Section, refuse func(uint64)) {
	s := sess.Server
	me := sess.Account()
	if !mayFind(party, me) {
		sess.Logf("[custom] Join for %s's room refused: Open Custom Game To leaves the player out", party.Leader.Name)
		refuse(roomJoinUnavailable) // a hidden room looks like a missing room
		return
	}
	if other := roomParty(s, me); other != nil {
		if other != party {
			sess.Logf("[custom] Join for %s's room refused: the player is in %s's room", party.Leader.Name, other.Leader.Name)
			refuse(roomJoinInAnotherRoom)
		}
		return
	}
	room := party.Custom
	if joinsWhileQueued(s, room, me) {
		sess.Logf("[custom] Join for %s's room refused: the player is in a queue and Allow Players Who Are In Queue is off",
			party.Leader.Name)
		refuse(roomJoinWhileQueued)
		return
	}
	var seated bool
	if section == nil {
		seated = room.AddGuest(me)
	} else {
		seated = room.AddGuestAs(me, *section)
	}
	if !seated {
		refuse(roomJoinFull)
		return
	}
	delete(room.Invited, me.ID)
	settings := jamcodec.Clone(room.Settings).(jamcodec.Message)
	settings[roomMapList] = []any{}
	settings[roomModeList] = []any{}
	mm, _ := s.Matchmaker.(*matchmaker.Matchmaker)
	sess.Send(jamgroups.CustomGames, roomJoinedID, jamcodec.Message{
		"+0x78":  uint64(0),
		"+0x80":  jamcodec.Message{"+0x30": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}}, "+0x60": uint64(customLobbyType)},
		"+0xE8":  roomInfo(party, roomName(room)),
		"+0x198": settings,
		"+0x3D8": jamcodec.Clone(room.Workshop()),
		"+0x4F0": rosterRecords(s, party),
		"+0x508": browserEntry(party, mm),
		"+0x700": false,
	})
	// out of a match the room does not play (the Practice Range): else the game stays there, its Leave names the room
	// and leaves only the room, and it waits for a take-out (live 2026-11-28)
	leaveForGroup(s, me, party)
	roomJoined(s, party, sess)
	sess.Logf("[custom] Joined %s's room as a guest", party.Leader.Name)
}
