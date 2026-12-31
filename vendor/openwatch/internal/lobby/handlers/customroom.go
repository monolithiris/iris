// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"strings"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lineup"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// What a custom game room's members are sent.
//
// Two message streams carry room state: the editor stream (23312-23317) answers leader edits, while the room stream
// (23300, 23304-23307, 23310) drives the Create Game screen and Start. Settings snapshots send a header with empty
// map/mode lists, followed by per-map/mode/hero parts with continuation flags, and the Workshop part last.

// What the members are sent about the room.
const (
	roomSettingsID   = 23300 // full room settings
	roomCreatedID    = 23304 // room, teams, and empty settings header
	roomMapID        = 23305 // one room map entry
	roomModeID       = 23306 // one room mode entry
	roomHostableID   = 23301 // {maps, training maps}: hostable maps (sendHostable)
	roomHeroID       = 23307 // one hero's settings on a team of the room's mode (heroItemParts)
	roomBindingsID   = 23310 // room metadata and teams read by Start
	roomClosedID     = 23311
	editorSettingsID = 23312
	editorMapID      = 23313
	editorModeID     = 23314
	editorHeroID     = 23315
	editorRulesID    = 23316 // the layout of 24012
	editorWorkshopID = 23317
	matchSettingsID  = 53001 // MatchLobby: the map and teams the Create Game screen shows
	rosterID         = 53002 // MatchLobby: who sits where
)

// The lists of a room's settings.
const (
	roomMapList  = "+0x0"
	roomModeList = "+0x18"
)

// customLobbyType is the 53000 type of a custom game room's match lobby.
const customLobbyType = 1

func roomMaps(room *services.CustomRoom) []any { return jamcodec.ListAt(room.Settings, roomMapList) }

// roomMap is the map entry the room plays next (services.CustomRoom.MapGUID in MapMode, else the map's first entry,
// else the first map); nil for a room without maps.
func roomMap(room *services.CustomRoom) jamcodec.Message {
	maps := roomMaps(room)
	for _, e := range maps {
		if entry, ok := e.(jamcodec.Message); ok && mapEntryKey(entry) == [2]uint64{room.MapGUID, room.MapMode} {
			return entry
		}
	}
	return chosenEntry(maps, "+0x138", room.MapGUID)
}
func roomModes(room *services.CustomRoom) []any { return jamcodec.ListAt(room.Settings, roomModeList) }

// mapMode is the room's mode entry for the mode a map entry plays, or the map's own copy of that mode when the room has
// none (an edit left it out). Before, the room's first mode entry stood in: a match then took another mode's team
// sizes, hero settings and mode settings (Rialto in Escort with the Control entry's, a hosted server, 2026-11-24).
func mapMode(room *services.CustomRoom, mapEntry jamcodec.Message) jamcodec.Message {
	own := jamcodec.MessageAt(mapEntry, "+0x0")
	mode := jamcodec.UintAt(own, "+0xB0")
	for _, e := range roomModes(room) {
		if entry, ok := e.(jamcodec.Message); ok && jamcodec.UintAt(entry, "+0xB0") == mode {
			return entry
		}
	}
	return own
}

// rollRoomMap gives the room a map entry of its list at random (the matchmaker's Pick) when the one it plays next is not in
// it: a new room, or an edit that took it out. Before, such a room played the list's first entry, the alphabetical first
// (user report 2026-11-22). INFERRED: that retail's pick is uniform over the list.
func rollRoomMap(s *lobby.Server, room *services.CustomRoom) {
	var entries []jamcodec.Message
	for _, e := range roomMaps(room) {
		if entry, ok := e.(jamcodec.Message); ok {
			if mapEntryKey(entry) == [2]uint64{room.MapGUID, room.MapMode} {
				return
			}
			entries = append(entries, entry)
		}
	}
	mm, ok := s.Matchmaker.(*matchmaker.Matchmaker)
	if len(entries) == 0 || !ok || mm.Pick == nil {
		return
	}
	key := mapEntryKey(entries[mm.Pick(len(entries))])
	room.MapGUID, room.MapMode = key[0], key[1]
}

// mapEntryKey identifies a map entry by its map GUID and mode GUID (one entry per map-mode pair).
func mapEntryKey(entry jamcodec.Message) [2]uint64 {
	return [2]uint64{jamcodec.UintAt(entry, "+0x138"), jamcodec.UintAt(jamcodec.MessageAt(entry, "+0x0"), "+0xB0")}
}

// modeEntryKey identifies a mode entry by its game mode GUID. Added mode entries have ruleset 0 (+0xA8).
func modeEntryKey(entry jamcodec.Message) [2]uint64 {
	return [2]uint64{jamcodec.UintAt(entry, "+0xB0")}
}

// roomInfo builds room lobby metadata (leader identity and active room ID).
func roomInfo(party *services.Party, name string) jamcodec.Message {
	leader := party.RoomOwner()
	return jamcodec.Message{
		"+0x0": jamcodec.Message{
			"+0x0": jamcodec.ID16(leader.ID), "+0x10": jamcodec.ID16(leader.ID), "+0x20": leader.ID,
			"+0x40": leader.Profile.PlayerName,
		},
		"+0x68": jamcodec.ID16(leader.ID),
		"+0x78": party.Custom.ID[0],
		"+0x80": true,
		"+0x88": name,
	}
}

// roomTeams lists team names and colors for 23304 (+0x128) and 23310 (+0x138): {+0x10 color, +0x18 team, +0x20 name}.
// Missing or empty team names fall back to "Team 1" and "Team 2" on the lobby screen.
func roomTeams(room *services.CustomRoom) []any {
	teams := []any{}
	for i, team := range room.Teams {
		if team != (services.CustomTeam{}) {
			teams = append(teams, jamcodec.Message{"+0x10": team.Color, "+0x18": int64(i), "+0x20": team.Name})
		}
	}
	return teams
}

// roomName returns the leader-supplied room title from link identity (+0x128 +0x48).
// Settings +0x1F0 holds the preferred data center override; empty selects any.
func roomName(room *services.CustomRoom) string {
	return jamcodec.StringAt(jamcodec.MessageAt(room.Settings, "+0x128"), "+0x48")
}

// anyDataCenter sets the settings' data center to any: the server offers none (35500 lists none), so a named one (as
// the rooms made before this kept the room's name there) is one the client does not know.
func anyDataCenter(settings jamcodec.Message) {
	if settings != nil {
		settings["+0x1F0"] = ""
	}
}

// sendRoomContext sends 53000 so the client binds its match lobby context to the room.
func sendRoomContext(sess *lobby.Session, room *services.CustomRoom) {
	sess.Send(jamgroups.MatchLobby, lobbyState, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x30": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}}, "+0x60": uint64(customLobbyType)},
		"+0xE0": false, "+0xE8": uint64(0),
	})
}

// snapshotRulesBurst and lobby.BulkRate bound the rule parts a room's snapshots resend: snapshotRulesBurst at once (the
// most one run to a client holds, lobby.MaxRun: a snapshot of the largest paste seen, some 2,500 parts), then BulkRate a
// second, the bulk route's own rate. Every snapshot sends the whole tree to every member, and the editor's last Workshop
// part (24013) asks for one 50 times a second, so without a bound one owner with a tree of 32,768 parts made the lobby send
// each member some 1.6 million parts a second.
const snapshotRulesBurst = float64(lobby.MaxRun)

// takeRulesBudget spends a snapshot's rule parts (at most lobby.MaxRun, which the caller checked) from the room's budget;
// false when it has not that many, and the snapshot goes without them.
func takeRulesBudget(room *services.CustomRoom, parts int, now time.Time) bool {
	if parts == 0 {
		return true
	}
	if room.RulesBudgetAt.IsZero() {
		room.RulesBudget, room.RulesBudgetAt = snapshotRulesBurst, now
	}
	if dt := now.Sub(room.RulesBudgetAt).Seconds(); dt > 0 {
		room.RulesBudget = min(room.RulesBudget+dt*lobby.BulkRate, snapshotRulesBurst)
		room.RulesBudgetAt = now
	}
	if room.RulesBudget < float64(parts) {
		return false
	}
	room.RulesBudget -= float64(parts)
	return true
}

// sendSettingsSnapshot sends the room's settings to the editor: the header, then the given maps and modes, then the room's
// rule parts, then the Workshop part; workshopMore is the Workshop part's "more follows" bit (+0x191). The rule parts go
// within the room's budget (takeRulesBudget), to each member as one run that its connection has the room
// for: they all come at once, faster than any connection carries them, and a member they would back up past its bound
// was dropped. A tree past lobby.MaxRun parts fits no member's connection and never goes. False when this snapshot went
// without the rule parts, to any member.
func sendSettingsSnapshot(s *lobby.Server, party *services.Party, maps, modes []any, workshopMore any) bool {
	room := party.Custom
	players := roomSessions(s, party)
	send := func(id uint32, value jamcodec.Message) {
		for _, player := range players {
			player.Send(jamgroups.CustomGames, id, value)
		}
	}
	withRules := len(room.Rules) <= lobby.MaxRun && takeRulesBudget(room, len(room.Rules), time.Now())
	header := jamcodec.Clone(room.Settings).(jamcodec.Message)
	header[roomMapList] = []any{}
	header[roomModeList] = []any{}
	send(editorSettingsID, jamcodec.Message{
		"+0x78": header, "+0x2B8": room.Workshop(), "+0x3D0": true,
	})
	for _, entry := range maps {
		send(editorMapID, jamcodec.Message{"+0x78": entry, "+0x1B8": true})
	}
	modes, items := heroItemParts(modes)
	for _, entry := range modes {
		send(editorModeID, jamcodec.Message{"+0x78": entry, "+0x1B0": true})
	}
	for _, item := range items {
		item["+0xA0"] = true
		send(editorHeroID, item)
	}
	if withRules && s.SendRun(players, jamgroups.CustomGames, editorRulesID, room.Rules) > 0 {
		withRules = false
	}
	if !withRules {
		room.RulesWithheld++
	}
	for _, part := range workshopParts(room.Workshop(), workshopMore) {
		send(editorWorkshopID, part)
	}
	return withRules
}

// sendHostable sends 23301 {+0x78 maps, +0x90 training maps} with the maps this server can host in custom games
// so the editor hides maps that Start would refuse.
func sendHostable(s *lobby.Server, party *services.Party, mm *matchmaker.Matchmaker) {
	maps := mm.CustomHostable()
	list := make([]any, len(maps))
	for i, g := range maps {
		list[i] = g
	}
	sendRoom(s, party, jamgroups.CustomGames, roomHostableID, jamcodec.Message{"+0x78": list, "+0x90": []any{}}, 0)
}

// publishActiveRoom streams all maps (next map first), modes, and per-hero settings for the preceding 23304 header,
// terminating with continuation flag false. Sending the complete set preserves all maps and modes across subsequent edits.
func publishActiveRoom(s *lobby.Server, party *services.Party) {
	room := party.Custom
	rollRoomMap(s, room)
	var maps []any
	if mapEntry := roomMap(room); mapEntry != nil {
		maps = nextMapFirst(roomMaps(room), mapEntry)
	}
	modes, items := heroItemParts(roomModes(room))
	for i, entry := range maps {
		more := i < len(maps)-1 || len(modes) > 0
		sendRoom(s, party, jamgroups.CustomGames, roomMapID, jamcodec.Message{"+0x78": entry, "+0x1B8": more}, 0)
	}
	for i, entry := range modes {
		more := i < len(modes)-1 || len(items) > 0
		sendRoom(s, party, jamgroups.CustomGames, roomModeID, jamcodec.Message{"+0x78": entry, "+0x1B0": more}, 0)
	}
	for i, item := range items {
		item["+0xA0"] = i < len(items)-1
		sendRoom(s, party, jamgroups.CustomGames, roomHeroID, item, 0)
	}
}

// publishRoom sends the members everything the Create Game screen and Start read: the shown map and teams, the
// roster, the settings and the room's bindings.
func publishRoom(s *lobby.Server, party *services.Party) {
	room := party.Custom
	publishMatchSettings(s, party)
	publishRoster(s, party)
	sendRoom(s, party, jamgroups.CustomGames, roomSettingsID, jamcodec.Message{
		"+0x78": jamcodec.Clone(room.Settings).(jamcodec.Message),
	}, 0)
	leader := party.RoomOwner()
	sendRoom(s, party, jamgroups.CustomGames, roomBindingsID, jamcodec.Message{
		"+0x78":  jamcodec.Message{"+0x0": []any{leader.ID, uint64(jamcodec.DefaultHigh)}},
		"+0x88":  roomInfo(party, roomName(room)),
		"+0x138": roomTeams(room),
	}, 0)
}

// publishMatchSettings sends 53001 so the Create Game screen displays the room's map and team layout.
func publishMatchSettings(s *lobby.Server, party *services.Party) {
	room := party.Custom
	mapEntry := roomMap(room)
	if mapEntry == nil {
		return
	}
	mode := mapMode(room, mapEntry)
	if mode == nil {
		return
	}
	layout := matchmaker.CustomSetup{TeamSizes: modeTeamSizes(mode)}
	room.SetLayout(layout.TeamLimits(), freeForAllSeats(mode))
	teamPolicy := jamcodec.MessageAt(room.Settings, "+0x1D0")
	sendRoom(s, party, jamgroups.MatchLobby, matchSettingsID, jamcodec.Message{
		"+0x78": jamcodec.Message{
			"+0x0": jamcodec.Message{
				"+0x0":   jamcodec.Clone(mode),
				"+0x138": jamcodec.Clone(room.Workshop()),
				// Mirror teamPolicy at +0x260 because the spectator row count is read from settings +0x0 +0x260 +8.
				"+0x260": jamcodec.Clone(teamPolicy),
			},
			"+0x278": jamcodec.ID16Hi(room.ID[0], room.ID[1]),
			"+0x288": jamcodec.ID16Hi(jamcodec.UintAt(mapEntry, "+0x138"), 0),
			"+0x298": jamcodec.Clone(teamPolicy),
			"+0x2A4": int32(11),
		},
	}, 0)
}

// publishRoster is 53002: who sits where in the room. The roster is not the room's member list (23310).
func publishRoster(s *lobby.Server, party *services.Party) {
	sendRoom(s, party, jamgroups.MatchLobby, rosterID, jamcodec.Message{"+0x78": rosterRecords(s, party)}, 0)
	refreshRoomFriendAvailability(s, party)
}

// rosterRecords are the room's roster records, as 53002 and the join answer (23320 +0x4F0) carry them.
func rosterRecords(s *lobby.Server, party *services.Party) []any {
	room := party.Custom
	records := []any{}
	for _, account := range party.RoomMembers() {
		player := s.SessionOf(account.ID)
		if account.Virtual || player == nil {
			continue
		}
		card := s.Content.Player.Record(player.Profile(), player.Ident())
		place := room.WireSlot(room.Slots[account.ID])
		record := lineup.Record(card, place.Team, 0, nil, party.PartyID, place.Slot)
		record["+0xAC"] = uint8(place.Section)
		records = append(records, record)
	}
	for _, ai := range room.AI {
		place := room.WireSlot(room.Slots[ai.ID])
		card := jamcodec.Message{"+0x0": jamcodec.ID16(ai.ID), "+0x10": jamcodec.ID16(ai.ID)}
		record := lineup.Record(card, place.Team, 0, nil, party.PartyID, place.Slot)
		// +0xA0 carries the AI hero GUID, +0xAD the difficulty level, and +0xAC the section.
		record["+0xA0"], record["+0xAD"], record["+0xAC"] = ai.Hero, ai.Difficulty, uint8(place.Section)
		records = append(records, record)
	}
	return records
}

// fillDefaultRoom gives a new room's settings the Quick Play maps: every map of the pool enabled in its own mode, and
// every ruleset of the pool as a mode. The chosen map and its ruleset come first: they are what the room shows and
// starts.
func fillDefaultRoom(s *lobby.Server, settings jamcodec.Message, choice matchmaker.CustomDefault, pool []matchmaker.CustomDefault) error {
	var maps, modes []any
	seenMaps, seenRules := map[uint64]bool{}, map[uint64]bool{}
	for _, pair := range append([]matchmaker.CustomDefault{choice}, pool...) {
		if !seenMaps[pair.Map] {
			seenMaps[pair.Map] = true
			entry, err := defaultMapEntry(s, pair)
			if err != nil {
				return err
			}
			maps = append(maps, entry)
		}
		if !seenRules[pair.Rules.GUID] {
			seenRules[pair.Rules.GUID] = true
			mode, err := defaultModeEntry(s, pair)
			if err != nil {
				return err
			}
			modes = append(modes, mode)
		}
	}
	settings[roomMapList] = maps
	settings[roomModeList] = modes
	settings[allowQueuedField] = true
	if flags := jamcodec.MessageAt(settings, "+0xD8"); flags != nil {
		flags["+0x49"] = true
		flags["+0x4A"] = true
		flags["+0x4D"] = true
	}
	setValidationHeads(settings)
	return nil
}

// defaultModeEntry is a ruleset of the pool as a mode of the room.
func defaultModeEntry(s *lobby.Server, pair matchmaker.CustomDefault) (jamcodec.Message, error) {
	packet, err := s.Schemas.Empty(jamgroups.GameRequest, customModeID)
	if err != nil {
		return nil, err
	}
	mode := jamcodec.MessageAt(packet, "+0x78")
	setRuleset(mode, pair.Rules)
	return mode, nil
}

// defaultMapEntry is a map of the pool, enabled, with the ruleset it is played in. The map's GUID goes at +0x138,
// never in the mission slot.
func defaultMapEntry(s *lobby.Server, pair matchmaker.CustomDefault) (jamcodec.Message, error) {
	packet, err := s.Schemas.Empty(jamgroups.GameRequest, customMapID)
	if err != nil {
		return nil, err
	}
	entry := jamcodec.MessageAt(packet, "+0x78")
	entry["+0x138"] = pair.Map
	if embedded := jamcodec.MessageAt(entry, "+0x0"); embedded != nil {
		setRuleset(embedded, pair.Rules)
	}
	return entry, nil
}

func setRuleset(m jamcodec.Message, rules matchmaker.Ruleset) {
	m["+0xA8"] = rules.GUID
	m["+0xB0"] = rules.Mode
	m["+0xB8"] = uint64(0)
	m["+0x108"] = uint8(1)
	teams := defaultTeams()
	if rules.Mode == guidname.ModeRecorded {
		teams[1].(jamcodec.Message)["+0x61"] = uint8(0)
	}
	m["+0xC0"] = teams
	if rules.FreeForAll && len(rules.TeamSizes) == 1 && rules.TeamSizes[0] > 0 {
		m["+0xC0"] = []any{jamcodec.Message{"+0x60": uint8(4), "+0x61": uint8(rules.TeamSizes[0])}}
	}
}

// defaultTeams returns two teams of six; the client rejects an empty or zero team list.
func defaultTeams() []any {
	teams := make([]any, 2)
	for i := range teams {
		teams[i] = jamcodec.Message{"+0x60": uint8(i), "+0x61": uint8(6)}
	}
	return teams
}

// markMapEnabled ensures a map entry has teams and bit 0 of +0x108 set so the client treats it as enabled.
func markMapEnabled(entry jamcodec.Message) {
	if embedded := jamcodec.MessageAt(entry, "+0x0"); embedded != nil {
		fillModeTeams(embedded)
		if jamcodec.UintAt(embedded, "+0x108") == 0 {
			embedded["+0x108"] = uint8(1)
		}
	}
	if jamcodec.UintAt(entry, "+0x108") == 0 {
		entry["+0x108"] = uint8(1)
	}
}

// fillModeTeams populates default teams when a mode entry lacks them while preserving bit 0 of +0x108 (enabled state).
func fillModeTeams(entry jamcodec.Message) {
	if len(jamcodec.ListAt(entry, "+0xC0")) == 0 {
		entry["+0xC0"] = defaultTeams()
	}
}

// modesText is a mode list for the log: each entry's game mode (+0xB0), ruleset (+0xA8) and bit 0 of +0x108, on or off.
func modesText(entries []any) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		m, ok := e.(jamcodec.Message)
		if !ok {
			continue
		}
		state := "off"
		if jamcodec.UintAt(m, "+0x108")&1 != 0 {
			state = "on"
		}
		parts = append(parts, fmt.Sprintf("%X/%X %s", jamcodec.UintAt(m, "+0xB0"), jamcodec.UintAt(m, "+0xA8"), state))
	}
	return strings.Join(parts, ", ")
}

// mapsText is a map list for the log: each entry's map (+0x138) and its mode (+0x0 +0xB0).
func mapsText(entries []any) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		if m, ok := e.(jamcodec.Message); ok {
			parts = append(parts, fmt.Sprintf("%X/%X", jamcodec.UintAt(m, "+0x138"), jamcodec.UintAt(jamcodec.MessageAt(m, "+0x0"), "+0xB0")))
		}
	}
	return strings.Join(parts, ", ")
}

// chosenEntry is the entry whose key is prefer, else the first entry; nil for no entry.
func chosenEntry(entries []any, key string, prefer uint64) jamcodec.Message {
	var first jamcodec.Message
	for _, e := range entries {
		item, ok := e.(jamcodec.Message)
		if !ok {
			continue
		}
		if first == nil {
			first = item
		}
		if jamcodec.UintAt(item, key) == prefer {
			return item
		}
	}
	return first
}

// fillOptionEnums replaces unset (0) team and map policy enum fields with 1 so the client accepts the settings.
func fillOptionEnums(settings jamcodec.Message) {
	for field, offsets := range map[string][]string{"+0x1E0": {"+0x0", "+0x4", "+0x8"}, "+0x1D0": {"+0x0", "+0x4"}} {
		policy := jamcodec.MessageAt(settings, field)
		for _, offset := range offsets {
			if jamcodec.UintAt(policy, offset) == 0 {
				policy[offset] = int32(1)
			}
		}
	}
}

// setValidationHeads initializes default non-zero team and map policies: Team Balancing Off, Swap Teams After Match On,
// Map Rotation After A Mirror Match, and Return To Lobby After A Mirror Match.
func setValidationHeads(settings jamcodec.Message) {
	teamPolicy := jamcodec.MessageAt(settings, "+0x1D0")
	teamPolicy["+0x0"], teamPolicy["+0x4"], teamPolicy["+0x8"] = int32(NeverPerformRule), int32(1), int32(6)
	teamPolicy["+0xC"] = true // swapTeamsIfNoShuffle
	mapPolicy := jamcodec.MessageAt(settings, "+0x1E0")
	mapPolicy["+0x0"], mapPolicy["+0x4"], mapPolicy["+0x8"] = int32(InOrderNextMapRule), int32(OnMapFinishMapChangeRule),
		int32(OnMapFinishBackToLobbyRule)
}

// joinedCustomMatch is told that a player of a room joined a match: when it is the room's own (the one Start made,
// StartCustom), the player's match lobby is the room's. Another match a member connects to is not the room's.
func joinedCustomMatch(party *services.Party, ev gamehost.Joined, state jamcodec.Message) {
	if party.Custom == nil || party.Custom.Match != [2]int64(ev.Match) {
		return
	}
	jamcodec.MessageAt(state, "+0x78")["+0x60"] = uint64(customLobbyType)
}

// heroSettings reads per-team hero settings from a mode entry: teams at +0xC0, general hero settings at +0x18,
// per-hero overrides at +0x0 ({+0x0 entries, +0x18 hero index}), and hero roster at +0x48 with enabled flag at +0x62.
func heroSettings(mode jamcodec.Message) [2]gamehost.TeamSettings {
	var out [2]gamehost.TeamSettings
	if mode == nil {
		return out
	}
	for i, raw := range jamcodec.ListAt(mode, "+0xC0") {
		team, ok := raw.(jamcodec.Message)
		if !ok || i >= len(out) {
			continue
		}
		out[i].General = settingEntries(jamcodec.ListAt(team, "+0x18"))
		for _, index := range jamcodec.ListAt(team, "+0x48") {
			if n, ok := jamcodec.Uint(index); ok {
				out[i].Roster = append(out[i].Roster, guidname.TypeHero|n)
			}
		}
		out[i].RosterEnabled = team["+0x62"] == true
		for _, rawItem := range jamcodec.ListAt(team, "+0x0") {
			item, ok := rawItem.(jamcodec.Message)
			if !ok {
				continue
			}
			if out[i].Heroes == nil {
				out[i].Heroes = map[uint64][]gamehost.HeroSetting{}
			}
			hero := guidname.TypeHero | jamcodec.UintAt(item, "+0x18")
			out[i].Heroes[hero] = settingEntries(jamcodec.ListAt(item, "+0x0"))
		}
	}
	return out
}

// customSetup extracts team sizes (+0x61), mode settings (+0xD8), and hero settings from a mode entry.
func freeForAllSeats(mode jamcodec.Message) int {
	for _, raw := range jamcodec.ListAt(mode, "+0xC0") {
		team, _ := raw.(jamcodec.Message)
		if jamcodec.UintAt(team, "+0x60") == 4 {
			return int(jamcodec.UintAt(team, "+0x61"))
		}
	}
	return 0
}

func customSetup(mode jamcodec.Message) matchmaker.CustomSetup {
	return matchmaker.CustomSetup{
		TeamSizes: modeTeamSizes(mode), FreeForAllSeats: freeForAllSeats(mode),
		HeroSettings: heroSettings(mode), ModeRules: settingEntries(jamcodec.ListAt(mode, "+0xD8")),
		PremadeRuleset: jamcodec.UintAt(mode, "+0xA8"),
	}
}

func modeTeamSizes(mode jamcodec.Message) []int {
	var sizes []int
	for _, raw := range jamcodec.ListAt(mode, "+0xC0") {
		if team, ok := raw.(jamcodec.Message); ok {
			sizes = append(sizes, int(jamcodec.UintAt(team, "+0x61")))
		}
	}
	return sizes
}

// lobbyRules holds post-match lobby rules from settings +0x1D0 (team shuffle, max observers, swap teams, pause on
// disconnect) and +0x1E0 (next map, map change, back to lobby).
type lobbyRules struct {
	shuffle     uint32 // performTeamShuffleRule: a CGPerformTeamShuffleRule (cgrules_gen.go)
	swapTeams   bool   // swapTeamsIfNoShuffle
	pauseOnDrop bool   // pauseOnDisconnect
	nextMap     uint32 // nextMapRule: a CGNextMapRule
	mapChange   uint32 // mapChangeRule: a CGMapChangeRule
	backToRoom  uint32 // backToLobbyRule: a CGBackToLobbyRule
}

// roomRules reads the room's lobby rules.
func roomRules(room *services.CustomRoom) lobbyRules {
	team := jamcodec.MessageAt(room.Settings, "+0x1D0")
	maps := jamcodec.MessageAt(room.Settings, "+0x1E0")
	return lobbyRules{
		shuffle: uint32(jamcodec.UintAt(team, "+0x0")), swapTeams: team["+0xC"] == true, pauseOnDrop: team["+0xD"] == true,
		nextMap: uint32(jamcodec.UintAt(maps, "+0x0")), mapChange: uint32(jamcodec.UintAt(maps, "+0x4")),
		backToRoom: uint32(jamcodec.UintAt(maps, "+0x8")),
	}
}

func (r lobbyRules) String() string {
	return fmt.Sprintf("team shuffle %d, swap teams %v, pause on disconnect %v, next map %d, map change %d, back to the room %d",
		r.shuffle, r.swapTeams, r.pauseOnDrop, r.nextMap, r.mapChange, r.backToRoom)
}

// maxHeroItems is the maximum per-hero override entries allowed per team.
const maxHeroItems = 500

// putHeroItem merges one hero's settings ({+0x78 item, +0x98 entry, +0x9C team}) into a mode (or fallback map) team,
// replacing any prior entry for that hero and returning false if the target does not exist or exceeds maxHeroItems.
func putHeroItem(settings, value jamcodec.Message) bool {
	setup, ok := heroItemEntry(settings, int(jamcodec.UintAt(value, "+0x98")))
	if !ok {
		return false
	}
	teams := jamcodec.ListAt(setup, "+0xC0")
	index := int(jamcodec.UintAt(value, "+0x9C"))
	if index >= len(teams) {
		return false
	}
	team, ok := teams[index].(jamcodec.Message)
	item, isItem := jamcodec.Clone(value["+0x78"]).(jamcodec.Message)
	if !ok || !isItem {
		return false
	}
	items := jamcodec.ListAt(team, "+0x0")
	for i, raw := range items {
		if old, ok := raw.(jamcodec.Message); ok && jamcodec.UintAt(old, "+0x18") == jamcodec.UintAt(item, "+0x18") {
			items[i] = item
			return true
		}
	}
	if len(items) >= maxHeroItems {
		return false
	}
	team["+0x0"] = append(items, item)
	return true
}

// heroItemEntry is the game setup an item's entry index names (putHeroItem).
func heroItemEntry(settings jamcodec.Message, index int) (jamcodec.Message, bool) {
	entries, mapList := jamcodec.ListAt(settings, roomModeList), false
	if len(entries) == 0 {
		entries, mapList = jamcodec.ListAt(settings, roomMapList), true
	}
	if index >= len(entries) {
		return nil, false
	}
	entry, ok := entries[index].(jamcodec.Message)
	if ok && mapList {
		entry = jamcodec.MessageAt(entry, "+0x0")
	}
	return entry, ok && entry != nil
}

// heroItemParts strips per-hero items from mode entries and returns them as separate 23307/23315 part messages,
// because sending duplicate hero items in both the mode entry and parts causes snapshot rejection.
func heroItemParts(modes []any) ([]any, []jamcodec.Message) {
	out := make([]any, len(modes))
	var items []jamcodec.Message
	for i, raw := range modes {
		entry, ok := raw.(jamcodec.Message)
		if !ok {
			out[i] = raw
			continue
		}
		entry = jamcodec.Clone(entry).(jamcodec.Message)
		for t, rawTeam := range jamcodec.ListAt(entry, "+0xC0") {
			team, ok := rawTeam.(jamcodec.Message)
			if !ok {
				continue
			}
			for _, item := range jamcodec.ListAt(team, "+0x0") {
				items = append(items, jamcodec.Message{"+0x78": item, "+0x98": uint32(i), "+0x9C": uint32(t)})
			}
			team["+0x0"] = []any{}
		}
		out[i] = entry
	}
	return out, items
}

func settingEntries(list []any) []gamehost.HeroSetting {
	var out []gamehost.HeroSetting
	for _, raw := range list {
		entry, ok := raw.(jamcodec.Message)
		if !ok {
			continue
		}
		out = append(out, gamehost.HeroSetting{
			ID: uint16(jamcodec.UintAt(entry, "+0x4")), Kind: gamehost.SettingKind(jamcodec.UintAt(entry, "+0x6")),
			Bits: uint32(jamcodec.UintAt(entry, "+0x0")),
		})
	}
	return out
}
