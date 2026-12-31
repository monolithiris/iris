// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
)

// Custom game rooms.
//
// The leader makes a room with Create Game (24000 with kind 1), edits its settings, seats the members and starts its
// match; the room stays the party's, through any number of matches, until Leave (52902 naming the room). customroom.go
// builds what the client is sent about the room.

// What the client sends about its room. The message ids and their field layouts below are the client's: each id and
// offset is in data/schemas_174.json (A6E53896 24000-24019, 1CA9B786 40800-40812, AA91BE18 40901-40915; checked cg1b).
// The values that are no id or offset are HYPOTHESIS unless marked otherwise.
const (
	customKind    = 1     // the create-game request's kind for a custom game room (24000 +0x78 u8; HYPOTHESIS: value 1 from main, 2 is the Practice Range)
	customStartID = 24018 // {action}: Start, Restart or back to the room
	customMoveID  = 24017 // {account id16, section, team, slot}: a member to a place (an empty one, or a swap)
	customOwnerID = 24014 // {account id16, u8}: Make Owner on a player's row
	// anySlot is a move's slot from the roster's menu (Swap To Blue Team, Swap To Spectators): the first free one.
	// The menu's spectator move names team 3, which the room takes as the spectators' team 2.
	anySlot           = 255   // HYPOTHESIS (main's value)
	customSwapID      = 24005 // {account id16, account id16}: two seated members change places
	customSettingsID  = 24008 // {settings, Workshop part, more}: the room's settings, maps and modes inline
	customMapID       = 24009 // {map entry, more}: one map of the room's list
	customModeID      = 24010 // {mode entry, more}: one mode of the room's list
	customHeroID      = 24011 // {hero item, entry index, team index, more}: one hero's settings on a team (putHeroItem)
	customRulesID     = 24012 // {rule tree, ..., more}: the editor's rules (docs/WORKSHOP.md 3h), echoed as editorRulesID
	customWorkshopID  = 24013 // {Workshop configuration, more}
	customTextID      = 24019 // {kind, text, value}: the room's name (kind 1) and other texts and values (renameCustomRoom)
	customLaunchID    = 40802 // {upload, settings, more}: the settings Start uploads; maps and modes follow
	customLaunchMaps  = 40803 // {map entry, more}
	customLaunchModes = 40804 // {mode entry, more}
	customLaunchHero  = 40805 // {hero item, entry index, team index, more}, as customHeroID
	customLaunchRule  = 40806 // {rule (the 40905 layout), +0x1D1 more}: one Workshop rule of the upload, after its heroes
	customLaunchPart  = 40807 // {Workshop part lists +0x78, text +0x168, kind +0x190, more +0x191}, as 40906
	presetRuleID      = 40905 // a rule of a sent preset, the layout of 40806
	// maxRoomEntries is the most entries a room's map list or mode list holds: the 1.74 data has 132 maps
	// (data/game_maplist_174.json) and fewer modes, so a list past it is no client's. An edit or an upload that would
	// make it longer is dropped.
	maxRoomEntries = 256 // HYPOTHESIS: a server bound, no client limit cited
)

// The actions of customStartID.
const (
	startAction = 1 // HYPOTHESIS (main's value; 24018 +0x78 is a u8)
	// endAction is End Match (INFERRED): the in-match lobby graph 0BCE sends it (pos 8) on UI command 0x61C3, the
	// command beside Restart's 0x6658 in the lobby model 116/01E6, as END MATCH (text 0x2D0A) is beside RESTART MATCH
	// (0x2D09). No layout of the client's data was found to bind the command, so a 1.74 client may never send it.
	endAction     = 2
	restartAction = 3 // HYPOTHESIS (main's value): the players go back to the room, then the room starts again
	returnAction  = 4 // HYPOTHESIS (main's value): the players go back to the room
	// gameModeAction is Start Game Mode in a match that waits for players: a press of the in-match menu's button sent
	// action 5 (seen in game). The button shows while the mode graph holds its waiting message 0x700 (0BCE pos 50 sets
	// #6792, which the menu's property 0x6384 reads).
	gameModeAction = 5
)

func registerCustom(s *lobby.Server, q *queueHandlers) {
	// A room's player whose lobby connection ends leaves the room, so its match too, as a leave of the party does.
	s.RoomLeaving = func(account uint64, room *services.Party) {
		leaveRoomMatch(s, room.Custom, account, "its lobby connection ended")
	}
	s.RoomChanged = func(room *services.Party) { refreshRoomFriendAvailability(s, room) }
	s.RoomHandedOver = func(owner *services.Party, before []*accounts.Account) { roomHandedOver(s, owner, before) }
	// A ticket takes its whole group. Leave the room once and keep the group together.
	s.QueueFound = func(account uint64) {
		sess := s.SessionOf(account)
		if sess == nil {
			return
		}
		party := roomParty(s, sess.Account())
		if party == nil {
			return
		}
		if !party.HasMember(sess.Account()) {
			guestLeft(s, party, sess)
			return
		}
		leaveRoomAsParty(s, sess, party)
	}
	r := s.Router
	r.AddFanOut(jamgroups.GameRequest, 24002, kickRoomAI)
	r.AddFanOut(jamgroups.GameRequest, 24003, addRoomAI)
	r.AddFanOut(jamgroups.GameRequest, 24004, removeRoomAI)
	r.AddFanOut(jamgroups.GameRequest, customStartID, q.startCustomGame)
	r.AddFanOut(jamgroups.GameRequest, customMoveID, moveCustomPlayer)
	r.AddFanOut(jamgroups.GameRequest, customSwapID, swapCustomPlayers)
	r.AddFanOut(jamgroups.GameRequest, customSettingsID, customSettings)
	// An edit sends a part per map, mode and hero item after its 24008, as Start's upload does, more than the fan-out
	// bound takes in a second; a part dropped there is lost from the room. Only the room's owner's parts are taken. They
	// are bulk: edits in a row send every map each time, and eight in 10 s passed the request bound (live 2026-11-28).
	r.AddBulk(jamgroups.GameRequest, customMapID, customEntry(roomMapList, mapEntryKey, "+0x1B8", editorMapID, markMapEnabled))
	r.AddBulk(jamgroups.GameRequest, customModeID, customEntry(roomModeList, modeEntryKey, "+0x1B0", editorModeID, fillModeTeams))
	r.AddBulk(jamgroups.GameRequest, customHeroID, customHeroItem)
	r.AddBulk(jamgroups.GameRequest, customRulesID, customRules)
	r.AddFanOut(jamgroups.GameRequest, customWorkshopID, customWorkshop)
	// Start uploads a part per map and mode, more than the fan-out bound takes in a second; only the last part
	// reaches the other players, and a part goes only to an upload that its settings (40802, which is bounded) began
	// and that is not longer than maxRoomEntries.
	r.AddFanOut(jamgroups.CustomLaunch, customLaunchID, q.customLaunch)
	r.AddBulk(jamgroups.CustomLaunch, customLaunchMaps, q.customLaunchEntry(roomMapList, "+0x1B8"))
	r.AddBulk(jamgroups.CustomLaunch, customLaunchModes, q.customLaunchEntry(roomModeList, "+0x1B0"))
	r.AddBulk(jamgroups.CustomLaunch, customLaunchHero, q.customLaunchHero)
	// a room's rules come one a part, some hundred at once (the parkour's 102): bulk, as the editor's own (customRulesID)
	r.AddBulk(jamgroups.CustomLaunch, customLaunchRule, customLaunchRuleHandler)
	r.Add(jamgroups.CustomLaunch, customLaunchPart, customLaunchWorkshop)
	r.AddFanOut(jamgroups.GameRequest, customOwnerID, makeCustomOwner)
	r.AddFanOut(jamgroups.GameRequest, customTextID, renameCustomRoom)
	r.AddFanOut(jamgroups.GameRequest, roomInviteRequest, inviteToRoom)
	r.AddFanOut(jamgroups.GameRequest, roomInviteAccept, joinListedRoom)
	r.Add(jamgroups.GameRequest, roomInviteDecline, declineRoomInvite)
	r.Add(jamgroups.CustomLaunch, presetFetchID, fetchPreset)
	r.Add(jamgroups.CustomLaunch, presetDeleteID, deletePreset)
	r.Add(jamgroups.CustomLaunch, presetNameID, namePreset)
	r.AddFanOut(jamgroups.CustomLaunch, importCodeID, q.importCode) // an import into a room goes to its members
	r.Add(jamgroups.CustomLaunch, reportCodeID, reportSettings)
}

// The kinds of 24019: the room name, Team 1/Team 2 names (teamNameKind + team), and their colors
// (teamColorKind + team). roomNameLength is the maximum character length allowed by the client.
const (
	// HYPOTHESIS (main's values): the kinds 1, 2+team, 4+team; 24019's layout {+0x78 u8, +0x80 string, +0xA8 u64} is the client's.
	roomNameKind   = 1
	teamNameKind   = 2
	teamColorKind  = 4
	roomNameLength = 64
)

// teamColorType is bits 48 to 59 of an STUTeamColor GUID: asset type 0CE, which a GUID keeps bit-reversed less one
// (0xB30, as 0x0DE is type 07C's and 0xA88 type 116's).
const teamColorType = 0xB30

// renameCustomRoom handles 24019 {+0x78 kind, +0x80 text, +0xA8 value}. Kind 1 updates the room name (up to 64
// characters), kinds 2 and 3 update Team 1 and Team 2 names, and kinds 4 and 5 update team color GUIDs (type 0CE).
func renameCustomRoom(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	kind, text := jamcodec.UintAt(value, "+0x78"), strings.TrimSpace(jamcodec.StringAt(value, "+0x80"))
	switch {
	case kind == roomNameKind:
		if text == "" || utf8.RuneCountInString(text) > roomNameLength {
			sess.Logf("[custom] Room name refused: %d characters, want 1 to %d", utf8.RuneCountInString(text), roomNameLength)
			return
		}
		text = masked(sess.Server, text)
		jamcodec.MessageAt(party.Custom.Settings, "+0x128")["+0x48"] = text
		sess.Logf("[custom] Room named %q", text)
	case kind == teamNameKind || kind == teamNameKind+1:
		team := kind - teamNameKind
		if utf8.RuneCountInString(text) > roomNameLength {
			sess.Logf("[custom] Team %d name refused: %d characters, want at most %d", team+1, utf8.RuneCountInString(text), roomNameLength)
			return
		}
		text = masked(sess.Server, text)
		party.Custom.Teams[team].Name = text
		sess.Logf("[custom] Team %d named %q", team+1, text)
	case kind == teamColorKind || kind == teamColorKind+1:
		team, color := kind-teamColorKind, jamcodec.UintAt(value, "+0xA8")
		if color != 0 && color>>48&0xFFF != teamColorType {
			sess.Logf("[custom] Team %d color refused: 0x%X is not a team color", team+1, color)
			return
		}
		party.Custom.Teams[team].Color = color
		sess.Logf("[custom] Team %d color 0x%X", team+1, color)
	default:
		sess.Logf("[custom] Room text %d not kept (%d characters, value 0x%X)", kind, utf8.RuneCountInString(text), jamcodec.UintAt(value, "+0xA8"))
		return
	}
	publishRoom(sess.Server, party)
}

// editableRoom is the room the session's player may change: the room the player owns (the party's leader, or Make
// Owner's choice). Nil otherwise.
func editableRoom(sess *lobby.Session) *services.Party {
	party := roomParty(sess.Server, sess.Account())
	if party == nil || party.Custom.Settings == nil || party.RoomOwner() != sess.Account() {
		return nil
	}
	return party
}

// createCustomRoom makes the party's room, sends it to the members and fills it with the Quick Play maps. Only the
// party's leader makes it, and only while the party has none.
func (q *queueHandlers) createCustomRoom(sess *lobby.Session, name string) {
	s := sess.Server
	if party := s.Social.PartyOf(sess.Account()); party.Leader != sess.Account() || party.Custom != nil {
		sess.Logf("[custom] Create Game refused: only the party's leader makes a room, and only while it has none")
		return
	}
	choice, err := q.mm.ChooseCustomDefault()
	if err != nil {
		sess.Warnf("[custom] Cannot make a room: %v", err)
		return
	}
	packet, err := s.Schemas.Empty(jamgroups.CustomGames, roomCreatedID)
	if err != nil {
		sess.Warnf("[custom] Cannot make a room: %v", err)
		return
	}
	party := s.Social.PartyOf(sess.Account())
	party.Custom = services.NewCustomRoom(party)
	room := party.Custom
	settings := jamcodec.MessageAt(packet, "+0x140")
	setValidationHeads(settings)
	metadata := jamcodec.MessageAt(settings, "+0x128")
	metadata["+0x0"] = jamcodec.ID16Hi(room.ID[0], room.ID[1])
	metadata["+0x10"] = jamcodec.ID16(sess.Account().ID)
	name = masked(s, lobby.CutText(name, roomNameLength))
	metadata["+0x48"] = name
	room.Settings = jamcodec.Clone(settings).(jamcodec.Message)
	setRoomWorkshop(room, jamcodec.Clone(jamcodec.MessageAt(packet, "+0x380")).(jamcodec.Message))
	if err := fillDefaultRoom(s, room.Settings, choice, q.mm.CustomDefaults()); err != nil {
		party.Custom = nil
		sess.Warnf("[custom] Cannot fill the room: %v", err)
		return
	}
	for _, member := range party.RoomMembers() {
		if player := s.SessionOf(member.ID); player != nil {
			sendRoomContext(player, room)
			player.RefreshFriendGames()
		}
	}
	s.NotifyParty(party)
	sendRoom(s, party, jamgroups.CustomGames, roomCreatedID, roomCreatedMessage(party, packet), 0)
	sendSettingsSnapshot(s, party, roomMaps(room), roomModes(room), false)
	sendHostable(s, party, q.mm)
	publishActiveRoom(s, party)
	publishRoom(s, party)
	sess.Logf("[custom] Made room %q for %d members; %d maps, modes %s", name, len(party.Members), len(roomMaps(room)),
		modesText(roomModes(room)))
}

// roomCreatedMessage fills an empty 23304 with the room: its info, its teams, its settings without the map and mode
// lists, and its Workshop part.
func roomCreatedMessage(party *services.Party, packet jamcodec.Message) jamcodec.Message {
	room := party.Custom
	settings := jamcodec.Clone(room.Settings).(jamcodec.Message)
	// The room's maps go after the room itself: a 23304 that carries maps makes the client drop the room.
	settings[roomMapList] = []any{}
	settings[roomModeList] = []any{}
	packet["+0x78"] = roomInfo(party, roomName(room))
	packet["+0x128"] = roomTeams(room)
	packet["+0x140"] = settings
	packet["+0x380"] = jamcodec.Clone(room.Workshop())
	packet["+0x498"] = true
	return packet
}

// startCustomGame is customStartID: Start sends the seated members to a match of the room's map and mode; Restart
// and back to the room take the players out of that match first.
func (q *queueHandlers) startCustomGame(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	room := party.Custom
	sess.Logf("[custom] Start action %d", jamcodec.UintAt(value, "+0x78"))
	switch jamcodec.UintAt(value, "+0x78") {
	case endAction:
		q.endCustomGame(sess, party)
		return
	case restartAction:
		if q.restartCustomGame(sess, party) {
			roomNotice(sess.Server, party, guidname.TextRestarted)
		}
		return
	case returnAction:
		q.returnCustomRoom(sess, party, false)
		return
	case gameModeAction:
		sess.Logf("[custom] Start Game Mode: %s", startGameMode(sess).reply)
		return
	case startAction:
	default:
		sess.Logf("[custom] Start action %d is not known", jamcodec.UintAt(value, "+0x78"))
		return
	}
	if q.mm.Placing(party) || room.Starting && roomPlaying(sess.Server, party) {
		return
	}
	defer refreshRoomFriendAvailability(sess.Server, party)
	room.Starting = false
	rollRoomMap(sess.Server, room)
	mapGUID, mode, setup, ok := roomChoice(room)
	if !ok {
		sess.Warnf("[custom] Start: the room has no map")
		return
	}
	err, skipped := workshopHold(room)
	if err == nil && room.Launch != nil && room.LaunchConn == sess.ConnID && startUpload(room) {
		err = errors.New("the settings upload has not finished")
	}
	if err == nil {
		err = q.mm.StartCustom(party, mapGUID, mode, setup)
	}
	if err != nil {
		sess.Logf("[custom] Start failed: %v", err)
		sess.Send(jamgroups.ChatIn, 20400, services.ServerLine("Cannot start the custom game: "+err.Error()))
		return
	}
	tellWorkshopNotRun(sess, skipped, true)
	room.Starting, room.PlayingMap, room.PlayingSetup = true, mapGUID, setupKey(setup)
	if code := roomCode(room); code != "" {
		for _, member := range party.RoomMembers() {
			if session := sess.Server.SessionOf(member.ID); session != nil {
				playedCode(session, code) // the browser's Recent
			}
		}
	}
	sess.Logf("[custom] Started map 0x%X in mode 0x%X, teams of %v; %d mode settings %v; hero settings for every hero: "+
		"%d and %d, for one hero: %d and %d heroes; rosters %s and %s",
		mapGUID, mode, setup.TeamSizes, len(setup.ModeRules), settingIDs(setup.ModeRules), len(setup.HeroSettings[0].General),
		len(setup.HeroSettings[1].General), len(setup.HeroSettings[0].Heroes), len(setup.HeroSettings[1].Heroes),
		rosterText(setup.HeroSettings[0]), rosterText(setup.HeroSettings[1]))
	sess.Logf("[custom] Lobby settings: %s", roomRules(room))
	sess.Logf("[custom] Client Workshop rules: %s, prepared script %d bytes",
		clientRulesText(room), len(setup.WorkshopNative))
	// Log remaining custom-game lobby option fields.
	sess.Logf("[custom] Lobby fields: difficultyGUID 0x%X, minimumLatencyNS %v, matchVoiceChatEnabled %v, "+
		"useBalanceTestIfAvailable %v, allowSkirmishers %v, description %q", jamcodec.UintAt(room.Settings, "+0x1C0"),
		room.Settings[minimumLatencyField], room.Settings["+0x1EC"], room.Settings["+0x1ED"], room.Settings[allowQueuedField],
		jamcodec.StringAt(room.Settings, "+0x218"))
}

// Room chat notices: 23319 {text id, account} posts a localized notice line in the room chat.
const (
	roomNoticeID = 23319
	// HYPOTHESIS: the two text ids above are main's (not in kb or data); 23319 {+0x78 u64, +0x80 16 bytes} is the client's.
	noticeGap = 1.0 // HYPOTHESIS: seconds within which a second settings notice is not sent
)

// roomNotice puts one of the client's texts in the chat of every member of the room.
func roomNotice(s *lobby.Server, party *services.Party, text uint64) {
	sendRoom(s, party, jamgroups.CustomGames, roomNoticeID, jamcodec.Message{
		"+0x78": text, "+0x80": jamcodec.Message{"+0x0": uint64(0), "+0x8": uint64(0)},
	}, 0)
}

// settingsChanged tells the room's members, once an edit, that its settings changed while its match is on: they take
// effect at the next match or a restart (restartCustomGame). Not while the room takes its players back for a restart,
// when the editor sends its settings again.
func settingsChanged(s *lobby.Server, party *services.Party) {
	room := party.Custom
	room.SettingsVersion++
	now := float64(time.Now().UnixNano()) / 1e9
	if room.Match == [2]int64{} || room.Restart || len(room.Returning) > 0 || now-room.NoticedAt < noticeGap ||
		!roomPlaying(s, party) {
		return
	}
	room.NoticedAt = now
	roomNotice(s, party, guidname.TextSettingsLater)
}

// setupKey is what of a setup reaches the games in the match's 20300 (its teams' sizes, hero settings and rosters, and
// the mode settings, and its Workshop script), as one comparable text.
func setupKey(setup matchmaker.CustomSetup) string {
	return fmt.Sprintf("%v %d %X %v %v %x", setup.TeamSizes, setup.FreeForAllSeats, setup.PremadeRuleset,
		setup.HeroSettings, setup.ModeRules, sha256.Sum256(setup.WorkshopNative))
}

// settingIDs are the settings as id:kind:bits, for the log.
func settingIDs(list []gamehost.HeroSetting) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = fmt.Sprintf("%X:%d:%X", s.ID, s.Kind, s.Bits)
	}
	return out
}

// rosterText is a team's hero roster for the log: the heroes it lists, as enabled or disabled ones.
func rosterText(t gamehost.TeamSettings) string {
	kind := "disabled"
	if t.RosterEnabled {
		kind = "enabled"
	}
	return fmt.Sprintf("%s %X", kind, t.Roster)
}

// roomChoice is what the room plays now: its map, the map's mode and that mode's entry's setup (customSetup). False for a
// room without a map.
func roomChoice(room *services.CustomRoom) (mapGUID, mode uint64, setup matchmaker.CustomSetup, ok bool) {
	mapEntry := roomMap(room)
	if mapEntry == nil {
		return 0, 0, matchmaker.CustomSetup{}, false
	}
	mode = jamcodec.UintAt(jamcodec.MessageAt(mapEntry, "+0x0"), "+0xB0")
	setup = customSetup(mapMode(room, mapEntry))
	setup.PauseOnDisconnect = roomRules(room).pauseOnDrop
	setup.MinimumLatencyNS, _ = room.Settings[minimumLatencyField].(int64)
	setup.WorkshopNative, _ = room.PreparedWorkshop()
	return jamcodec.UintAt(mapEntry, "+0x138"), mode, setup, true
}

// workshopHold is what of the room's Workshop rules holds a Start or Restart: only an editor update not yet finished. A
// script that cannot be prepared (text the parser refuses, one past the size bound, an upload not read whole) does not
// hold it: the match goes without the script, as on main, and as a rule that does not bind is skipped
// (tellSkippedWorkshop); skipped is that prepare error, for the owner's warning.
func workshopHold(room *services.CustomRoom) (hold, skipped error) {
	_, err := room.PreparedWorkshop()
	if room.WorkshopEditing {
		return err, nil
	}
	return nil, err
}

// tellWorkshopNotRun tells the room's owner in the lobby chat that the match goes without its Workshop script, in a fixed
// line: the error chain (internal prefixes, any length, a newline from errors.Join) goes to the server log only. A Restart
// (told false) logs it alone: the owner was told at Start.
func tellWorkshopNotRun(sess *lobby.Session, err error, told bool) {
	if err == nil {
		return
	}
	sess.Warnf("[custom] the match goes without its Workshop script: %v", err)
	if told {
		sess.Send(jamgroups.ChatIn, 20400, services.ServerLine("Workshop: the game goes without its rules: the server cannot prepare them (details in the server log)."))
	}
}

// restartCustomGame is Restart: the game server makes the room's match again in place, and its seated players stay in
// it, with no trip to the room (RestartCustom). The games keep the game setup of the match's 20300, which a restart in
// place cannot send again (a second 20300 made the client quit), so the client's own reading of the rules stays as Start
// left it. So a restart whose team sizes, hero settings or mode settings changed since Start goes through the room, as
// does one the game server cannot make in place (another map or mode than the match's, which the games would have to
// load): the games load the map again with the new setup.
func (q *queueHandlers) restartCustomGame(sess *lobby.Session, party *services.Party) bool {
	if party.Custom.Match == [2]int64{} {
		return false
	}
	err, skipped := workshopHold(party.Custom)
	if err != nil {
		sess.Logf("[custom] Restart failed: %v", err)
		sess.Send(jamgroups.ChatIn, 20400, services.ServerLine("Cannot restart the custom game: "+err.Error()))
		return false
	}
	tellWorkshopNotRun(sess, skipped, false)
	if !restartInPlace(sess.Server) {
		party.Custom.RestartAfter = restartWait(sess.Server)
		sess.Logf("[custom] Restart: the games leave the match and get the new one %v after they are back", party.Custom.RestartAfter)
		q.returnCustomRoom(sess, party, true)
		return true
	}
	mapGUID, mode, setup, ok := roomChoice(party.Custom)
	if !ok {
		return false
	}
	if setupKey(setup) != party.Custom.PlayingSetup {
		sess.Logf("[custom] Restart: the settings changed since Start, which the games hold from its 20300: through the room")
		q.returnCustomRoom(sess, party, true)
		return true
	}
	if err := q.mm.RestartCustom(party, mapGUID, mode, setup); err != nil {
		sess.Logf("[custom] Restart in place failed (%v): through the room", err)
		q.returnCustomRoom(sess, party, true)
		return true
	}
	party.Custom.PlayingMap = mapGUID
	sess.Logf("[custom] Restarted map 0x%X in mode 0x%X in place, teams of %v; %d mode settings; rosters %s and %s",
		mapGUID, mode, setup.TeamSizes, len(setup.ModeRules), rosterText(setup.HeroSettings[0]), rosterText(setup.HeroSettings[1]))
	return true
}

// endCustomGame is End Match: the game server ends the room's match with no winner, and when it is finished the room's
// lobby rules apply (GameFinished), as after a match its rules ended.
func (q *queueHandlers) endCustomGame(sess *lobby.Session, party *services.Party) {
	if party.Custom.Match == [2]int64{} || sess.Server.Game == nil {
		return
	}
	ctx, cancel := hostContext(sess.Server)
	defer cancel()
	if err := endMatch(ctx, sess.Server.Game, gamehost.MatchID(party.Custom.Match)); err != nil {
		sess.Logf("[custom] End Match: %v", err)
		return
	}
	sess.Logf("[custom] End Match: the match is over")
}

// returnCustomRoom takes the room's players out of its match; the room waits until each is back (GameLeft) and then
// starts again when restart is set.
func (q *queueHandlers) returnCustomRoom(sess *lobby.Session, party *services.Party, restart bool) {
	room := party.Custom
	if len(room.Returning) > 0 || sess.Server.Game == nil {
		return
	}
	room.Restart = restart
	room.Returning = map[uint64]bool{}
	ctx, cancel := hostContext(sess.Server)
	defer cancel()
	for _, member := range party.RoomMembers() {
		if p := playerIn(ctx, sess.Server, member.ID); p != nil && [2]int64(p.Match) == room.Match {
			room.Returning[member.ID] = true
		}
	}
	for account := range room.Returning {
		if _, err := sess.Server.Game.TakeOut(ctx, account, gamehost.MatchID(room.Match), "back to the custom game room"); err != nil {
			delete(room.Returning, account)
			sess.Logf("[custom] Cannot take %X back to the room: %v", account, err)
		}
	}
	sess.Logf("[custom] Back to the room; restart %v, waiting for %d players", restart, len(room.Returning))
	if len(room.Returning) > 0 {
		refreshRoomFriendAvailability(sess.Server, party)
		return
	}
	room.Starting = false
	sendRoomContext(sess, room)
	publishRoom(sess.Server, party)
	if restart {
		room.Restart = false
		q.startCustomGame(sess, jamcodec.Message{"+0x78": uint64(startAction)})
	}
}

// customRoomBack is told that a player of the room's match is back in the menu (GameLeft); sess is nil for a player
// whose lobby session is gone. When the last one the room waited for is back, a Restart starts the room again.
func customRoomBack(s *lobby.Server, sess *lobby.Session, party *services.Party, ev gamehost.Left) {
	defer refreshRoomFriendAvailability(s, party)
	room := party.Custom
	delete(room.Returning, ev.Account)
	rejoin := room.Rejoining[ev.Account] == [2]int64(ev.Match) && !ev.Dropped // a dropped game may still hold the old world
	delete(room.Rejoining, ev.Account)
	ctx, cancel := hostContext(s)
	players, _ := s.Game.Lineup(ctx, ev.Match) // an error leaves the room waiting for the next player's return
	cancel()
	if len(players) == 0 {
		room.Starting = false
	}
	if sess != nil && roomParty(s, sess.Account()) == party {
		sendRoomContext(sess, room)
	}
	publishRoom(s, party)
	if rejoin && sess != nil {
		joinRunningMatch(s, party, sess) // in its seat (rejoinRoomMatch)
	}
	if len(room.Returning) > 0 || !room.Restart {
		return
	}
	room.Restart, room.Starting = false, false
	mm, ok := s.Matchmaker.(*matchmaker.Matchmaker)
	if !ok {
		return
	}
	// A game that just left its match connects to no new one until it is back in the menu: a handoff sent at its
	// leave went unanswered in a live test, so the new match waits.
	after := restartDelay
	if room.RestartAfter > 0 {
		after, room.RestartAfter = room.RestartAfter, 0
	}
	time.AfterFunc(after, func() {
		s.LockState()
		defer s.UnlockState()
		leader := s.SessionOf(party.RoomOwner().ID)
		if leader == nil || party.Custom != room {
			return
		}
		tasks.Contain(leader, "the custom game restart", func() {
			(&queueHandlers{mm: mm}).startCustomGame(leader, jamcodec.Message{"+0x78": uint64(startAction)})
		})
	})
}

// restartDelay is how long a Restart waits after the last player left the old match.
const restartDelay = 3 * time.Second // HYPOTHESIS (main's value)

// RestartSwitch is OW174_RESTART (bodyscript.EnvRestart), which the lobby reads (restartInPlace, restartWait).
const RestartSwitch = "OW174_RESTART"

// restartLeaveWait is how long a Restart's new match waits after the last game left the old one (restartWait). The
// retail Restart goes black and loads the match again, so a Restart takes the games out of the match (20304) and hands
// them to a new one, built from the room's settings as Start builds it: another map or changed settings come with it.
// In game (2026-10-23) 1, 300, 600 and 1000 ms all loaded the new match; 1000 showed the room's screen first, 300 and
// 600 for a glimpse, 1 none. The wait counts from the game server's taking the game's close of the old link (its FIN,
// gamehost.Left), so the old world is on its way out. A handoff taken in the old match loaded and played, but the old
// link's close, answered or timed out ten seconds later, deleted the world the new link was in; a second 20300 on the
// old link crashed the client.
const restartLeaveWait = time.Millisecond

// restartWait is OW174_RESTART=leave:MS, 1 to 5000 milliseconds, else restartLeaveWait.
func restartWait(s *lobby.Server) time.Duration {
	if s.Switches == nil {
		return restartLeaveWait
	}
	text, ok := strings.CutPrefix(s.Switches(RestartSwitch), "leave:")
	if !ok {
		return restartLeaveWait
	}
	ms, err := strconv.Atoi(text)
	if err != nil || ms < 1 || ms > 5000 {
		return restartLeaveWait
	}
	return time.Duration(ms) * time.Millisecond
}

// restartInPlace is OW174_RESTART=inplace: a Restart makes the match again under its id on the map the games keep
// (gamehost.GameHost.RestartMatch), with no load; one whose settings changed since Start goes through the room.
func restartInPlace(s *lobby.Server) bool {
	return s.Switches != nil && s.Switches(RestartSwitch) == "inplace"
}

// roomPlaying reports whether anyone of the room is in a match of the game server.
func roomPlaying(s *lobby.Server, party *services.Party) bool {
	ctx, cancel := hostContext(s)
	defer cancel()
	for _, a := range party.RoomMembers() {
		if playerIn(ctx, s, a.ID) != nil {
			return true
		}
	}
	return false
}

// customLaunch is customLaunchID: Start (kind 1), a preset's Save (kind 0, custompreset.go) and Share Code (kind 2,
// customcode.go) upload the room's settings first. The maps and modes follow in their own messages; the upload is taken once the last part arrived.
// An upload never starts the match by itself.
func (q *queueHandlers) customLaunch(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	// A 40802 begins a new upload: what an earlier one left, ended or not, is not this one's, and the parts of a
	// refused one go to no upload.
	clearCustomLaunch(party.Custom)
	kind := jamcodec.UintAt(value, "+0x78")
	if kind > shareUpload || kind == launchUpload && party.Custom.Starting {
		return
	}
	if kind == presetUpload && jamcodec.UintAt(value, "+0x7C") >= maxPresets {
		sess.Logf("[custom] Preset save refused: id %d, the client keeps %d", jamcodec.UintAt(value, "+0x7C"), maxPresets)
		return
	}
	party.Custom.Launch = jamcodec.Clone(jamcodec.MessageAt(value, "+0xB0")).(jamcodec.Message)
	upload := jamcodec.Clone(value).(jamcodec.Message)
	delete(upload, "+0xB0")
	if part := jamcodec.MessageAt(upload, "+0x2F0"); jamcodec.StringAt(part, "+0xF0") == "" {
		delete(part, "+0xF0") // an empty header field does not replace the room's text
	}
	party.Custom.LaunchUpload = upload
	party.Custom.LaunchConn = sess.ConnID
	party.Custom.LaunchDropped = sess.CustomLaunchDropped()
	if value["+0x408"] != true {
		finishCustomLaunch(sess, party)
	}
}

func customUploadRoom(sess *lobby.Session) *services.Party {
	party := editableRoom(sess)
	if party == nil {
		return nil
	}
	room := party.Custom
	if room.Launch == nil || room.LaunchConn != sess.ConnID || startUpload(room) && room.Starting {
		return nil
	}
	return party
}

// customLaunchEntry adds one map or mode to the uploaded settings.
func (q *queueHandlers) customLaunchEntry(list, more string) lobby.Handler {
	return func(sess *lobby.Session, value jamcodec.Message) {
		party := customUploadRoom(sess)
		if party == nil {
			return
		}
		launch := party.Custom.Launch
		if len(jamcodec.ListAt(launch, list)) >= maxRoomEntries {
			clearCustomLaunch(party.Custom)
			sess.Logf("[custom] Start upload dropped: more than %d entries in one list", maxRoomEntries)
			return
		}
		launch[list] = append(jamcodec.ListAt(launch, list), jamcodec.Clone(value["+0x78"]))
		if value[more] != true {
			finishCustomLaunch(sess, party)
		}
	}
}

// customLaunchHero is customLaunchHero: one hero's settings on a team of the uploaded settings (putHeroItem).
func (q *queueHandlers) customLaunchHero(sess *lobby.Session, value jamcodec.Message) {
	party := customUploadRoom(sess)
	if party == nil {
		return
	}
	if !putHeroItem(party.Custom.Launch, value) {
		clearCustomLaunch(party.Custom)
		sess.Logf("[custom] Start upload dropped: hero settings for entry %d, team %d, which it does not have",
			jamcodec.UintAt(value, "+0x98"), jamcodec.UintAt(value, "+0x9C"))
		return
	}
	if value["+0xA0"] != true {
		finishCustomLaunch(sess, party)
	}
}

// customLaunchRuleHandler is customLaunchRule: one Workshop rule of the uploaded settings; the last (+0x1D1 false) ends the
// upload. Share Code and Save Preset waited for ever (live 2026-11-09): with the room's rules the last mode entry says more
// follows, the rules came as 40806, which nothing took, and the upload never ended, so no 40913 went.
func customLaunchRuleHandler(sess *lobby.Session, value jamcodec.Message) {
	party := customUploadRoom(sess)
	if party == nil {
		return
	}
	if len(party.Custom.LaunchRules) >= maxUploadRules {
		clearCustomLaunch(party.Custom)
		sess.Logf("[custom] Upload dropped: more than %d rules", maxUploadRules)
		return
	}
	rule := jamcodec.Clone(value).(jamcodec.Message)
	rule["+0x1D1"] = true
	party.Custom.LaunchRules = append(party.Custom.LaunchRules, rule)
	if value["+0x1D1"] != true {
		finishCustomLaunch(sess, party)
	}
}

// customLaunchWorkshop is customLaunchPart: the upload's Workshop part (lists or text, as 24013's); the last ends the upload.
func customLaunchWorkshop(sess *lobby.Session, value jamcodec.Message) {
	party := customUploadRoom(sess)
	if party == nil {
		return
	}
	upload := party.Custom.LaunchUpload
	upload["+0x2F0"] = mergeWorkshopPart(jamcodec.MessageAt(upload, "+0x2F0"), value)
	if value["+0x191"] != true {
		finishCustomLaunch(sess, party)
	}
}

// maxUploadRules bounds the rules one upload keeps. HYPOTHESIS: a server bound (the Workshop's own limit is lower).
const maxUploadRules = 2048

// encodeRules are an upload's rules as the profile keeps them: each an encoded 40905.
func encodeRules(sess *lobby.Session, rules []jamcodec.Message) [][]byte {
	var out [][]byte
	for _, r := range rules {
		data, err := sess.Server.Schemas.Encode(jamgroups.CustomPresets, presetRuleID, r)
		if err != nil {
			sess.Warnf("[custom] Cannot keep a Workshop rule: %v", err)
			continue
		}
		out = append(out, data)
	}
	return out
}

// startUpload reports whether the room's upload in progress is Start's (kind 1), not a preset's save.
func startUpload(room *services.CustomRoom) bool {
	return jamcodec.UintAt(room.LaunchUpload, "+0x78") == launchUpload
}

func clearCustomLaunch(room *services.CustomRoom) {
	room.Launch, room.LaunchUpload, room.LaunchRules = nil, nil, nil
	room.LaunchConn, room.LaunchDropped = 0, 0
}

// finishCustomLaunch takes a complete upload: Start's becomes the room's settings and the player's last settings, a
// save the player's preset, a share a Game Settings Code.
func finishCustomLaunch(sess *lobby.Session, party *services.Party) {
	room := party.Custom
	settings, upload, launchRules := room.Launch, room.LaunchUpload, room.LaunchRules
	rules := encodeRules(sess, launchRules)
	complete := len(rules) == len(launchRules) && room.LaunchDropped == sess.CustomLaunchDropped()
	clearCustomLaunch(room)
	sess.Logf("[custom] Upload kind %d: %d maps (%s), modes %s, %d rules", jamcodec.UintAt(upload, "+0x78"),
		len(jamcodec.ListAt(settings, roomMapList)), mapsText(jamcodec.ListAt(settings, roomMapList)),
		modesText(jamcodec.ListAt(settings, roomModeList)), len(rules))
	if len(jamcodec.ListAt(settings, roomMapList)) == 0 {
		return
	}
	switch jamcodec.UintAt(upload, "+0x78") {
	case presetUpload:
		if complete {
			savePreset(sess, room, upload, settings, rules, launchRules)
		}
		return
	case shareUpload:
		maskDescription(sess.Server, settings)
		shareSettings(sess, party, upload, settings, rules, launchRules, complete)
		return
	}
	part := jamcodec.MessageAt(upload, "+0x2F0")
	_, hasText := part["+0xF0"]
	if hasText {
		setRoomWorkshop(room, part)
		room.Rules, room.RulesDropped = launchRules, 0
	} else if len(launchRules) > 0 {
		room.Rules, room.RulesDropped = launchRules, 0
	}
	var nativeErr error
	if !complete {
		nativeErr = errors.New("could not read the complete settings upload")
	}
	if hasText || len(launchRules) > 0 || nativeErr != nil {
		prepareRoomWorkshop(sess, room, launchRules, nativeErr, hasText, nil)
	}
	anyDataCenter(settings)
	if complete {
		saveLastCustom(sess, room, upload, settings, rules, launchRules)
	}
	settings["+0x128"] = jamcodec.Clone(room.Settings["+0x128"]) // the room's own identity stays
	if was, sent := privacyText(room.Settings), privacyText(settings); was != sent {
		sess.Logf("[custom] Open Custom Game To: the upload carries %s, the room keeps %s", sent, was)
	}
	keepRoomPrivacy(settings, room.Settings)
	maskDescription(sess.Server, settings)
	was := room.Settings
	room.Settings = settings
	roomMatchVoiceOff(sess.Server, room, was)
	publishActiveRoom(sess.Server, party)
	publishRoom(sess.Server, party)
}

// customSettings is customSettingsID: the editor sends the whole settings. The room keeps them and sends them back as
// a snapshot.
func customSettings(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	room := party.Custom
	if startUpload(room) {
		clearCustomLaunch(room)
	}
	settings := jamcodec.Clone(jamcodec.MessageAt(value, "+0x78")).(jamcodec.Message)
	fillOptionEnums(settings)
	anyDataCenter(settings)
	settings["+0x128"] = jamcodec.Clone(room.Settings["+0x128"])
	maskDescription(sess.Server, settings)
	if was, now := privacyText(room.Settings), privacyText(settings); was != now {
		sess.Logf("[custom] Open Custom Game To: %s -> %s (24008: %d maps inline)", was, now, len(jamcodec.ListAt(settings, roomMapList)))
	}
	was := room.Settings
	room.Settings = settings
	roomMatchVoiceOff(sess.Server, room, was)
	if setRoomWorkshop(room, keepWorkshopText(room, jamcodec.Clone(jamcodec.MessageAt(value, "+0x2B8")).(jamcodec.Message))) {
		prepareRoomWorkshop(sess, room, nil, nil, true, nil)
	}
	room.Rules, room.RulesDropped = nil, 0 // an edit's rule parts follow (customRules)
	sess.TakeRulePartsDropped()
	sess.Logf("[custom] Settings from the editor: %d maps, modes %s", len(roomMaps(room)), modesText(roomModes(room)))
	s := sess.Server
	settingsChanged(s, party)
	if len(roomMaps(room)) == 0 {
		refreshRoomFriendAvailability(s, party)
		sendRoom(s, party, jamgroups.CustomGames, editorSettingsID, jamcodec.Message{
			"+0x78": settings, "+0x2B8": room.Workshop(), "+0x3D0": value["+0x3D0"],
		}, 0)
		return
	}
	for _, entry := range roomMaps(room) {
		if m, ok := entry.(jamcodec.Message); ok {
			markMapEnabled(m)
		}
	}
	for _, entry := range roomModes(room) {
		if m, ok := entry.(jamcodec.Message); ok {
			fillModeTeams(m)
		}
	}
	sendSettingsSnapshot(s, party, roomMaps(room), roomModes(room), value["+0x3D0"])
	publishActiveRoom(s, party)
	publishRoom(s, party)
}

// customEntry is customMapID or customModeID: one entry of the room's map or mode list, put in place of the entry
// with the same key (mapEntryKey, modeEntryKey) or added. The answer goes to the editor's queue only; the room's copy
// is sent once the last entry arrived (more false).
func customEntry(list string, key func(jamcodec.Message) [2]uint64, more string, answer uint32, mark func(jamcodec.Message)) lobby.Handler {
	return func(sess *lobby.Session, value jamcodec.Message) {
		party := editableRoom(sess)
		if party == nil {
			return
		}
		room := party.Custom
		entry := jamcodec.Clone(jamcodec.MessageAt(value, "+0x78")).(jamcodec.Message)
		switch list {
		case roomModeList:
			sess.Logf("[custom] Mode entry from the editor: %s, more %v", modesText([]any{entry}), value[more] == true)
		case roomMapList:
			sess.Logf("[custom] Map entry from the editor: map %X, its mode %s, on %v, more %v", jamcodec.UintAt(entry, "+0x138"),
				modesText([]any{jamcodec.MessageAt(entry, "+0x0")}), jamcodec.UintAt(entry, "+0x108")&1 != 0, value[more] == true)
		}
		mark(entry)
		entries := jamcodec.ListAt(room.Settings, list)
		replaced := false
		for i, old := range entries {
			if m, ok := old.(jamcodec.Message); ok && key(m) == key(entry) {
				entries[i], replaced = entry, true
				break
			}
		}
		if !replaced {
			if len(entries) >= maxRoomEntries {
				sess.Logf("[custom] Entry dropped: the room's list has %d entries already", len(entries))
				return
			}
			entries = append(entries, entry)
		}
		room.Settings[list] = entries
		reply := jamcodec.Clone(value).(jamcodec.Message)
		reply["+0x78"] = entry
		// An entry copied onto the room's queue (23305, 23306) as well would reopen it with the client's "more" bit
		// set, and that queue would never close: the room's map stays 0 and Start answers "Not in a custom game".
		sendRoom(sess.Server, party, jamgroups.CustomGames, answer, reply, 0)
		if value[more] != true {
			publishActiveRoom(sess.Server, party)
			publishRoom(sess.Server, party)
		}
	}
}

// customHeroItem is customHeroID: one hero's settings on a team of an entry of the room (putHeroItem). The answer goes
// to the editor's queue, as customEntry's do; the room's copy is sent once the last part arrived (more false).
func customHeroItem(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	if !putHeroItem(party.Custom.Settings, value) {
		sess.Logf("[custom] Hero settings dropped: entry %d, team %d is not one the room has",
			jamcodec.UintAt(value, "+0x98"), jamcodec.UintAt(value, "+0x9C"))
		return
	}
	sendRoom(sess.Server, party, jamgroups.CustomGames, editorHeroID, jamcodec.Clone(value).(jamcodec.Message), 0)
	if value["+0xA0"] != true {
		publishActiveRoom(sess.Server, party)
		publishRoom(sess.Server, party)
		settingsChanged(sess.Server, party)
	}
}

// customRules is customRulesID: one part of the editor's rule tree (every part says more follows; 24008 begins an edit's
// parts, the 24013 after them ends it). The room keeps the edit's parts in order and echoes each; without the echo (and the
// parts in every snapshot) the editor came back empty after a back-out (seen in game, 2026-11-08). A 121-rule paste sent
// some 2,500 parts, so the route is bulk (lobby.Router.AddBulk) and the room keeps at most maxRuleParts.
func customRules(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	room := party.Custom
	if startUpload(room) {
		clearCustomLaunch(room)
	}
	room.WorkshopEditing = true
	if jamcodec.UintAt(value, "+0x1D0") == 0 {
		room.WorkshopEditRules = true
	}
	if len(room.Rules) >= maxRuleParts {
		if room.RulesDropped++; room.RulesDropped&(room.RulesDropped-1) == 0 {
			sess.Warnf("[custom] the editor sent more than %d rule parts: %d not kept", maxRuleParts, room.RulesDropped)
		}
		return
	}
	part := jamcodec.Clone(value).(jamcodec.Message)
	room.Rules = append(room.Rules, part)
	// The echo goes to a member only while its connection has room (sendRoomRun): the bulk route takes thousands of parts
	// at once, past what a member's connection holds, and a member they backed up was dropped.
	if sess.Server.SendRun(roomSessions(sess.Server, party), jamgroups.CustomGames, editorRulesID, []jamcodec.Message{part}) > 0 {
		if room.EchoesWithheld++; room.EchoesWithheld&(room.EchoesWithheld-1) == 0 {
			sess.Warnf("[custom] rule parts come faster than a member's connection takes them: %d echoes not sent", room.EchoesWithheld)
		}
	}
}

// maxRuleParts bounds the rule-tree parts a room keeps. HYPOTHESIS: a server bound, some ten times the largest paste seen.
const maxRuleParts = 32768

// customWorkshop is customWorkshopID: the room's Workshop configuration. The last part also closes the editor's
// snapshot with the room's map.
func customWorkshop(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	room := party.Custom
	if startUpload(room) {
		clearCustomLaunch(room)
	}
	putWorkshopPart(room, value)
	if jamcodec.UintAt(value, "+0x190") == workshopTextPart {
		room.WorkshopEditText = true
	}
	sendRoom(sess.Server, party, jamgroups.CustomGames, editorWorkshopID, jamcodec.Clone(value).(jamcodec.Message), 0)
	if value["+0x191"] == true {
		room.WorkshopEditing = true
		return
	}
	text, _ := room.WorkshopExport()
	missed := sess.TakeRulePartsDropped()
	switch {
	case (room.WorkshopEditRules || missed > 0) && (!room.WorkshopEditText || room.WorkshopScript() == ""):
		// The client sends all its rules but no text while it holds its own settings for invalid: the
		// rules are the edit, and the room's text is an older one.
		var err error
		if room.RulesDropped > 0 {
			err = fmt.Errorf("the editor sent more than %d rule parts", maxRuleParts)
		} else if missed > 0 {
			err = fmt.Errorf("could not read %d of the editor's rule parts", missed)
		}
		prepareRoomWorkshop(sess, room, room.Rules, err, false, nil)
	case !room.WorkshopEditRules && text != "" && room.PreparedWorkshopForExport(workshopExportKey(text)):
		room.WorkshopEditing, room.WorkshopEditText = false, false
	case room.WorkshopEditText:
		prepareRoomWorkshop(sess, room, nil, nil, true, nil)
	default:
		room.WorkshopEditing = false
	}
	publishActiveRoom(sess.Server, party)
	publishRoom(sess.Server, party)
	// The client's map entries set +0x1B8 true (more follows), so send a complete settings snapshot ending with +0x1B8
	// false and the next map first so the editor commits all maps for enabled modes.
	if mapEntry := roomMap(room); mapEntry != nil {
		if !sendSettingsSnapshot(sess.Server, party, nextMapFirst(roomMaps(room), mapEntry), roomModes(room), false) {
			warnRulesWithheld(sess, room)
		}
	}
}

// warnRulesWithheld logs a snapshot that went without the room's rule parts, at each power of two of their count.
func warnRulesWithheld(sess *lobby.Session, room *services.CustomRoom) {
	if room.RulesWithheld&(room.RulesWithheld-1) == 0 {
		sess.Warnf("[custom] snapshots asked for faster than the room's %d rule parts may go (its budget, or a member's "+
			"connection without room for them): %d sent without them", len(room.Rules), room.RulesWithheld)
	}
}

// nextMapFirst is the map list with the entry given first and the others in their order; the map's entries in its other
// modes stay (mapEntryKey).
func nextMapFirst(maps []any, first jamcodec.Message) []any {
	out := []any{first}
	for _, e := range maps {
		if m, ok := e.(jamcodec.Message); !ok || mapEntryKey(m) != mapEntryKey(first) {
			out = append(out, e)
		}
	}
	return out
}

// swapCustomPlayers is customSwapID: the first member takes the second's place, and the second the first's.
func swapCustomPlayers(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	first := jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	second := jamcodec.UintAt(jamcodec.MessageAt(value, "+0x88"), "+0x0")
	place, ok := party.Custom.Slots[second]
	if first == second || !ok {
		return
	}
	place = party.Custom.WireSlot(place)
	moveCustomPlayer(sess, jamcodec.Message{
		"+0x78": jamcodec.ID16(first), "+0x88": uint8(place.Section), "+0x89": uint8(place.Team), "+0x8A": uint8(place.Slot),
	})
}

// moveCustomPlayer is customMoveID: a member to a place; a member already there takes the mover's old place. A match
// that is on takes the move at once (syncRoomMatch).
func moveCustomPlayer(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	room := party.Custom
	account := jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	to := services.CustomSlot{
		Section: services.Section(jamcodec.UintAt(value, "+0x88")),
		Team:    int(jamcodec.UintAt(value, "+0x89")),
		Slot:    int(jamcodec.UintAt(value, "+0x8A")),
	}
	if to.Section == services.SectionSpectators {
		to.Team = int(services.SectionSpectators) // the spectators' section is the client's team 2
	}
	if to.Slot == anySlot {
		free, ok := room.FreeSlot(to.Section, to.Team)
		if !ok {
			sess.Logf("[custom] Move of %X: no free place in %+v", account, to)
			return
		}
		to = free
	} else {
		to = room.SlotFromWire(to)
	}
	if !room.HasSlot(to) {
		sess.Logf("[custom] Move of %X to a place the room does not have: %+v", account, to)
		return
	}
	from, member := room.Slots[account]
	if !member {
		return
	}
	for other, place := range room.Slots {
		if other != account && place == to {
			room.Slots[other] = from
			break
		}
	}
	room.Slots[account] = to
	syncRoomMatch(sess, party)
	publishRoster(sess.Server, party)
	sess.Logf("[custom] Moved %X to %+v", account, to)
}

// syncRoomMatch takes the room's roster into its match while the match plays: a member seated on a team plays on it, one
// seated with the spectators watches, and one out of the match joins it as a join of the room does; a member seated
// nowhere leaves it. The match's AI players are the room's (SetAI): new ones join, removed ones leave, moved ones change
// team.
func syncRoomMatch(sess *lobby.Session, party *services.Party) {
	s, room := sess.Server, party.Custom
	if s.Game == nil || !room.Starting || room.Match == [2]int64{} || !roomPlaying(s, party) {
		return
	}
	match := gamehost.MatchID(room.Match)
	ctx, cancel := hostContext(s)
	defer cancel()
	for _, member := range party.RoomMembers() {
		place, seated := room.Slots[member.ID]
		team := place.Team
		switch {
		case !seated || place.Section == services.SectionUnassigned:
			leaveRoomMatch(s, room, member.ID, "moved off the teams")
			continue
		}
		var err error
		on, in := s.Social.MatchTeam(matchKey(match), member.ID)
		switch spectator := place.Section == services.SectionSpectators; {
		case in && spectator != (on < 0):
			// the game server moves no one between a team and the spectators (Server.ChangeTeam): the player leaves the
			// match to join it again in its seat
			rejoinRoomMatch(s, room, member.ID)
			continue
		case in && spectator:
			continue // it watches already
		case spectator:
			err = gamehost.ErrNotPlaying // out of the match: it joins it below
		default:
			if err = s.Game.ChangeTeam(ctx, member.ID, team); err == nil { // ours moves the account in the one match it plays
				noteTeam(s, member.ID, matchKey(match), team) // its team chat follows the new team
			}
		}
		if !errors.Is(err, gamehost.ErrNotPlaying) {
			continue
		}
		if p := playerIn(ctx, s, member.ID); p != nil && [2]int64(p.Match) == room.Match {
			continue // its game is not connected yet: it plays where its seat was when it joined
		}
		if mm, ok := s.Matchmaker.(*matchmaker.Matchmaker); ok {
			if err := mm.JoinCustom(party, member.ID, match); err != nil {
				sess.Logf("[custom] %s cannot join the room's match: %v", member.Name, err)
			}
		}
	}
	if err := setAI(ctx, s.Game, match, matchmaker.RoomAI(room)); err != nil {
		sess.Logf("[custom] The room's AI players did not reach its match: %v", err)
	}
}

// leaveRoomMatch takes the account out of the room's match when it plays there: a player the room no longer has does
// not stay in its match, and a later join of the room's match does not add the account a second time.
// rejoinRoomMatch takes a player the room moved between a team and the spectators out of the room's match, once: the match
// takes no such move live (a spectator bit set live would list the player in team 0's hero select, docs/CUSTOM-GAMES.md
// Spectators; a spectator put on a team live had no hero to pick, game check 2026-11-22). Its game goes back to the room,
// and customRoomBack has it join again in its seat, as a late joiner (joinRunningMatch).
func rejoinRoomMatch(s *lobby.Server, room *services.CustomRoom, account uint64) {
	if room.Rejoining[account] == room.Match {
		return // on its way out already
	}
	if room.Rejoining == nil {
		room.Rejoining = map[uint64][2]int64{}
	}
	room.Rejoining[account] = room.Match
	leaveRoomMatch(s, room, account, "moved between a team and the spectators: it joins again in its seat")
}

func leaveRoomMatch(s *lobby.Server, room *services.CustomRoom, account uint64, why string) {
	if s.Game == nil || room.Match == [2]int64{} {
		return
	}
	ctx, cancel := hostContext(s)
	defer cancel()
	if p := playerIn(ctx, s, account); p != nil && [2]int64(p.Match) == room.Match {
		_, _ = s.Game.TakeOut(ctx, account, p.Match, why) // the result is only for the log
	}
}

// A party whose queue pops leaves together. Guests keep the room and its match.
func leaveRoomAsParty(s *lobby.Server, sess *lobby.Session, party *services.Party) {
	before := party.RoomMembers()
	id := roomLobby(party.Custom)
	left := before
	if owner := s.Social.PassRoomToGuests(party); owner != nil {
		left = party.Members
		s.NotifyParty(owner)
		if !roomHandedOver(s, owner, before) {
			publishRoom(s, owner)
		}
	} else {
		withdrawRoomInvites(s, party)
		party.Custom = nil
	}
	for _, member := range left {
		other := s.SessionOf(member.ID)
		if other != nil {
			other.Send(jamgroups.CustomGames, roomClosedID, jamcodec.Message{})
			other.Send(jamgroups.MatchLobby, lobbyLeft, lobbyLeftMessage(id))
		}
		s.NotifyFriendGame(member)
		if other != nil {
			other.RefreshFriendGames()
		}
	}
	s.NotifyParty(party)
	sess.Logf("[custom] Left the room as a group")
}

// makeCustomOwner is customOwnerID: the owner gives the room to another player in it, who may then change it.
func makeCustomOwner(sess *lobby.Session, value jamcodec.Message) {
	party := editableRoom(sess)
	if party == nil {
		return
	}
	s := sess.Server
	target, err := s.Accounts.ByID(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"))
	if err != nil || target == sess.Account() || !slices.Contains(party.RoomMembers(), target) {
		return
	}
	party.Custom.Owner = target
	publishRoom(s, party)
	sess.Logf("[custom] Made %s the owner of the room", target.Name)
}

// removeCustomPlayer is Remove From Game on a player's row (24002, which the AI rows' Remove sends too): the owner
// takes the player out of the room and out of the room's match. A guest leaves the room; a member of the room's party
// leaves the party, and with it the room.
func removeCustomPlayer(sess *lobby.Session, party *services.Party, id uint64) {
	s := sess.Server
	target, err := s.Accounts.ByID(id)
	if err != nil || target == sess.Account() {
		return
	}
	removed := s.SessionOf(target.ID)
	if slices.Contains(party.RoomMembers(), target) {
		leaveRoomMatch(s, party.Custom, target.ID, "removed from the custom game")
	}
	switch {
	case slices.Contains(party.Custom.Guests, target):
		if removed != nil {
			guestLeft(s, party, removed)
			return
		}
		party.Custom.RemoveGuest(target)
		publishRoom(s, party)
	case party.HasMember(target):
		endPartySearch(sess, party)
		s.Social.Leave(target)
		party.Custom.RemoveGuest(target) // Leave keeps a member who leaves the room's match a guest; this one is removed
		s.NotifyParty(party)
		roomLeft(s, party, removed)
		if removed != nil {
			removed.SendAll(removed.PartyMessages())
		}
	default:
		return
	}
	sess.Logf("[custom] Removed %s from the room", target.Name)
}

// endMatch is the host's EndMatch, or gamehost.ErrNoCustom while the game server runs no custom game controls.
func endMatch(ctx context.Context, h gamehost.GameHost, id gamehost.MatchID) error {
	custom, err := gamehost.Custom(h)
	if err != nil {
		return err
	}
	return custom.EndMatch(ctx, id)
}

// setAI is the host's SetAI, or gamehost.ErrNoCustom while the game server runs no custom game controls.
func setAI(ctx context.Context, h gamehost.GameHost, id gamehost.MatchID, ai []gamehost.AISpec) error {
	custom, err := gamehost.Custom(h)
	if err != nil {
		return err
	}
	return custom.SetAI(ctx, id, ai)
}
