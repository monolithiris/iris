// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"fmt"
	"openwatch/internal/services"
	"slices"
	"strings"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lineup"
	"openwatch/internal/progression"
)

// Leaving a match: "Leave" and "Leave as group" from the in-match leave dialog, and the match lobby messages they use.
//
// Wire behavior:
// - With a match lobby ID, both buttons send 52902 {+0x78 lobby id, +0x88 as group, +0x89 0} and wait for the server.
// "Leave as group" is refused during an active competitive match (downgraded to a solo leave).
// - Without a match lobby ID, "Leave" sends 21801 {} and leaves locally after 3 s; "Leave as group" only sends 44102.
// - Leaving alone also removes the player from their party on the server; leaving as a group keeps the party intact.
//
// Every match connection receives a match lobby (53000 with lobby id = match id) and 53003 on exit. On 52902, the
// server removes either the leader's party in that match or the solo player via 20304 on the game link.

const (
	leaveMatchLobby = 52902 // {+0x78 lobby id, +0x88 as group, +0x89 bool}
	leavingGame     = 21801 // {}: client leaves locally 3 s later
	lobbyState      = 53000
	lobbyLeft       = 53003
	// lobbyType 0 (UNKNOWN) allows 52902 leaves without keeping the menu's "Game Found!" play state (type 4).
	lobbyType = 0
)

func registerLeaving(s *lobby.Server) {
	s.Router.AddFanOut(jamgroups.MatchLobbyOut, leaveMatchLobby, leaveMatchLobbyHandler)
	s.Router.AddFanOut(jamgroups.OutConnect, leavingGame, leavingGameHandler)
}

// matchPair is a match id as the client's messages carry it.
func matchPair(m gamehost.MatchID) []any { return []any{uint64(m[0]), uint64(m[1])} }

// lobbyStateMessage builds 53000 for an active match. Omitting a queue card ensures the client resets its match lobby
// after sending 52902; +0x24 and +0x28 allow the post-match screen to locate the player's rating record.
func lobbyStateMessage(m gamehost.MatchID) content.Message {
	return content.Message{
		"+0x78": content.Message{
			"+0x0":  content.Message{"+0x24": content.PCPlatform, "+0x28": content.PCPool},
			"+0x30": content.Message{"+0x0": matchPair(m)}, "+0x60": lobbyType,
		},
		"+0xE0": false, "+0xE8": 0,
	}
}

// lobbyLeftMessage builds 53003 to exit the match lobby without displaying a status banner (+0x88 = 0, reason = 0).
func lobbyLeftMessage(m gamehost.MatchID) content.Message {
	return content.Message{
		"+0x78": content.Message{"+0x0": matchPair(m)}, "+0x88": 0,
		"+0x90": content.Message{"+0x0": []any{uint64(0), uint64(0)}}, "+0xA0": 0,
	}
}

// GameJoined: a player's game connected to its match, so its client gets the match lobby. The caller holds the
// state lock.
func GameJoined(s *lobby.Server, ev gamehost.Joined) {
	delete(s.NoShows, ev.Account)
	if drop, ok := s.Rejoins[ev.Account]; ok {
		if drop.Match == ev.Match {
			delete(s.Rejoins, ev.Account)
		} else {
			finishDrop(s, drop)
		}
	}
	noteTeam(s, ev.Account, matchKey(ev.Match), ev.Team) // the team its match has it on as its game connects
	noteMet(s, ev.Account, matchKey(ev.Match), ev.Team)
	sess := s.SessionOf(ev.Account)
	if sess == nil {
		return
	}
	state := lobbyStateMessage(ev.Match)
	if party := roomParty(s, sess.Account()); party != nil {
		joinedCustomMatch(party, ev, state)
		ev.Custom = ev.Custom || gamehost.MatchID(party.Custom.Match) == ev.Match
	}
	if sess.Send(jamgroups.MatchLobby, lobbyState, state) {
		s.MatchLobbies[ev.Account] = ev.Match
		sess.SetFriendMatch(ev)
		sess.Logf("[>>>] Match lobby of %s (53000)", ev.Match.Label())
	}
	s.NotifyFriendGame(sess.Account())
}

// GameLeft: a player's game left its match, or never reached it: back in the menu, it leaves its team's chat and the
// match chat (else its "Match" channel stays in the menu), joins General again and gets its party state again. The match lobby
// goes too, unless the client reset it itself (52902). A competitive match left early is a leave (competitiveLeft). The
// caller holds the state lock.
func GameLeft(s *lobby.Server, ev gamehost.Left) {
	if drop, pending := s.Rejoins[ev.Account]; ev.Dropped && pending && drop.Match == ev.Match {
		return
	}
	if ev.NoShow {
		s.NoShows[ev.Account] = true
	}
	leftWaitingRoom := s.Matchmaker != nil && s.Matchmaker.LeftWaitingRoom(ev.Account, ev.Match)
	neverSent := s.Matchmaker != nil && s.Matchmaker.SeatLeft(ev.Account, ev.Match, ev.Conn)
	s.Social.LeaveMatchTeam(matchKey(ev.Match), ev.Account) // its team there is no one's to go by
	sess := s.SessionOf(ev.Account)
	if s.MatchLobbies[ev.Account] == ev.Match {
		delete(s.MatchLobbies, ev.Account)
		if sess != nil {
			sess.SetFriendMatch(gamehost.Joined{})
			sess.Send(jamgroups.MatchLobby, lobbyLeft, lobbyLeftMessage(ev.Match))
		}
	}
	if !keepDrop(s, sess, ev) {
		competitiveLeft(s, ev, nil)
		leftEarly(s, ev)
	}
	id := [2]uint64{uint64(ev.Match[0]), uint64(ev.Match[1])}
	team := s.Social.LeaveTeamChat(ev.Account, &id) // with no session too: the seat does not outlive the match
	channel := s.Social.LeaveMatchChat(ev.Account, &id)
	if sess == nil {
		roomBack(s, nil, ev)
		return
	}
	account := sess.Account()
	if neverSent && ev.Cancelled && ev.Card != 0 { // a queue's match; the notice of a cheat or of an admin's has told its players
		sess.Send(jamgroups.ChatIn, 20400, services.ServerLine("Your match was cancelled before it began. Please search again."))
	}
	if party := s.Social.PartyOf(account); ev.NoShow && searches(s, party) && noShowRefused(s, party) { // it searched before the wait was over
		endPartySearch(sess, party)
	}
	if team != nil {
		sess.Send(jamgroups.ChatIn, 20404, content.Message{"+0x78": team})
	}
	if channel != nil {
		sess.Send(jamgroups.ChatIn, 20404, content.Message{"+0x78": channel})
		if s.Social.GeneralEnabled(ev.Account) {
			sess.Send(jamgroups.ChatIn, 20402, content.Message{"+0x78": s.Social.General})
		}
	}
	if leftWaitingRoom || channel != nil && ev.Card == 0 {
		refreshActiveQueue(sess)
	}
	if ev.Ranked { // its VERSUS roster goes
		sess.Send(jamgroups.MatchLobby, 53002, lineup.NoRoster())
	}
	s.NotifyParty(s.Social.PartyOf(account))
	roomBack(s, sess, ev)
	// one who joined a group from another match goes to the group's room's match now that its game is out (joinParty)
	if party := roomParty(s, account); party != nil && party.Custom.Match != [2]int64(ev.Match) && !ev.Dropped {
		joinRunningMatch(s, party, sess)
	}
	s.NotifyFriendGame(account)
}

// leftEarly records an early queue match leave in the profile's leave history and sends an updated leaver meter
// (20813, accounts.LeaverWindow). Non-queue matches (Practice Range, Tutorial, custom games) and post-result leaves
// are not counted. Disconnected accounts still have their saved profile updated for the next login.
func leftEarly(s *lobby.Server, ev gamehost.Left) {
	if ev.Card == 0 || ev.Cancelled { // a cancelled match counts for no one the server sent home
		return
	}
	t, ok := takeReport(s, ev.Account, progression.OfLeave(ev), s.Now())
	if !ok || !t.out.Left {
		return
	}
	p := t.account.Profile
	t.logf("[MM] Left %s before its result: leave rate %.2f of %d (%s)", ev.Match.Label(), p.LeaveRate(), accounts.LeaverWindow,
		t.sent("20813"))
	if t.out.EndorsementChanged && t.sess != nil {
		t.sess.Send(jamgroups.Endorsements, 52004, content.EndorsementLevel(p))
		t.logf("[MM] Endorsement level %d -> %d after leave (52004)", t.out.EndorsementBefore, t.out.EndorsementAfter)
	}
}

// roomBack tells the custom game room whose match the player left that the player is back (customRoomBack), whether
// or not the player still has a session or a place in the room: a Restart that waits for a player who left would wait
// for ever.
func roomBack(s *lobby.Server, sess *lobby.Session, ev gamehost.Left) {
	for _, party := range s.Social.CustomRooms() {
		if party.Custom.Match == [2]int64(ev.Match) {
			customRoomBack(s, sess, party, ev)
			return
		}
	}
}

// leaveFromParty takes the player out of their party, as 22107 does; nothing for a party of one.
func leaveFromParty(sess *lobby.Session, why string) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	if len(party.Members) < 2 {
		return
	}
	endPartySearch(sess, party)
	s.Social.Leave(sess.Account())
	s.NotifyParty(party)
	roomLeft(s, party, sess)
	sess.SendAll(sess.PartyMessages())
	sess.Logf("[<<<] Left the party (%s)", why)
}

// playerIn is the account's player in a match, or nil when it has none or there is no game server.
func playerIn(ctx context.Context, s *lobby.Server, account uint64) *gamehost.PlayerInfo {
	if s.Game == nil {
		return nil
	}
	info, err := s.Game.PlayerOf(ctx, account)
	if err != nil {
		return nil
	}
	return info
}

// leaveMatchLobbyHandler is "Leave" or "Leave as group" in the leave dialog, with the match lobby the client has.
func leaveMatchLobbyHandler(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	account := sess.Account()
	asGroup, _ := value["+0x88"].(bool)
	var lobbyID gamehost.MatchID
	if pair := jamcodec.ListAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"); len(pair) == 2 {
		lo, _ := jamcodec.Uint(pair[0])
		hi, _ := jamcodec.Uint(pair[1])
		lobbyID = gamehost.MatchID{int64(lo), int64(hi)}
	}
	if id, ok := s.MatchLobbies[account.ID]; ok && id == lobbyID {
		delete(s.MatchLobbies, account.ID) // the client resets its lobby itself
	}
	if waiting, _ := value["+0x89"].(bool); waiting {
		// +0x89 is set when cancelling a pending menu match-lobby request (52900), not when leaving an active match.
		sess.Logf("[<<<] Leave match lobby (52902) for a waiting request: nothing to leave")
		return
	}
	if drop, ok := s.Rejoins[account.ID]; ok && drop.Match == lobbyID {
		finishDrop(s, drop)
		if drop.Joining && s.Game != nil {
			ctx, cancel := hostContext(s)
			defer cancel()
			_, _ = s.Game.TakeOut(ctx, account.ID, lobbyID, "forfeited the rejoin")
		}
		return
	}
	// A room has no player on the game server while it is set up: its Leave leaves the room.
	if room := roomParty(s, account); room != nil && [2]uint64{uint64(lobbyID[0]), uint64(lobbyID[1])} == room.Custom.ID {
		leaveRoomMatch(s, room.Custom, account.ID, "left the custom game") // a client that names the room in its match
		leaveCustomRoom(s, sess, room, asGroup)
		return
	}
	ctx, cancel := hostContext(sess.Server)
	defer cancel()
	player := playerIn(ctx, s, account.ID)
	if player == nil {
		sess.Logf("[<<<] Leave match lobby (52902, as group %v): not in a match", titleBool(asGroup))
		return
	}
	if player.Match != lobbyID {
		sess.Logf("[<<<] Leave match lobby (52902): lobby %v is not %s", lobbyID, player.Match.Label())
	}
	party := s.Social.PartyOf(account)
	if asGroup && party.Leader == account && len(party.Members) > 1 && competitiveMatch(ctx, s, account, player.Match) {
		// In a competitive match in play a group leave is the leader's own Leave, so no member is taken out, nor counted a
		// leave, by a leader's choice. After the game over the end screen offers it (competitiveMatch): the party leaves.
		sess.Logf("[<<<] Leave as group (52902) refused in a competitive match: the leader leaves alone")
		asGroup = false
	}
	// Leave as group in a custom game's match leaves the custom game, as Leave does: the party's room closes. A room
	// with players outside the party (guests, or the player's own guest place) stays for them, so the leader leaves alone.
	room := roomParty(s, account)
	inRoomMatch := room != nil && room.Custom.Match == [2]int64(player.Match)
	if asGroup && inRoomMatch && (room != party || len(room.Custom.Guests) > 0) {
		sess.Logf("[<<<] Leave as group (52902) in a custom game with players outside the party: the leader leaves alone")
		asGroup = false
	}
	if asGroup && party.Leader == account && len(party.Members) > 1 {
		var done []string
		for _, member := range party.Members {
			other := playerIn(ctx, s, member.ID)
			if other == nil || other.Match != player.Match {
				continue
			}
			result, _ := s.Game.TakeOut(ctx, other.Account, other.Match, "left with the group")
			done = append(done, fmt.Sprintf("%s %s", other.Name, result))
		}
		sess.Logf("[<<<] Leave as group (52902), %s: %s", player.Match.Label(), strings.Join(done, ", "))
		if inRoomMatch {
			leaveCustomRoom(s, sess, room, true)
		}
		return
	}
	askedToLeave(s, account.ID, player.Match)
	result, _ := s.Game.TakeOut(ctx, account.ID, player.Match, "left")
	sess.Logf("[<<<] Leave (52902), %s: %s", player.Match.Label(), result)
	// Leave Game in a custom game's match leaves the custom game, not only its match.
	if inRoomMatch {
		leaveCustomRoom(s, sess, room, false)
		return
	}
	if (s.Matchmaker == nil || !s.Matchmaker.InWaitingRoom(account.ID, player.Match)) &&
		s.Social.PartyOf(account).Custom == nil && s.Social.GuestRoom(account) == nil {
		leaveFromParty(sess, "left the match alone")
	}
}

// leaveCustomRoom takes the player out of the custom game room. A guest leaves the room. The last one in the room,
// or its party's leader leaving as a group with no guests, closes it; anyone else leaves the room and its party, and
// a party left empty hands the room to a guest's (roomLeft).
func leaveCustomRoom(s *lobby.Server, sess *lobby.Session, party *services.Party, asGroup bool) {
	account := sess.Account()
	room := party.Custom
	if slices.Contains(room.Guests, account) {
		guestLeft(s, party, sess)
		return
	}
	guests := len(room.Guests) > 0
	if !guests && (len(party.Members) < 2 || asGroup && party.Leader == account) {
		leaveRoomAsParty(s, sess, party)
		return
	}
	endPartySearch(sess, party)
	s.Social.Leave(account)
	room.RemoveGuest(account) // Leave keeps a member who leaves the room's match a guest; this one leaves the room
	s.NotifyParty(party)
	roomLeft(s, party, sess)
	sess.SendAll(sess.PartyMessages())
	sess.Logf("[custom] Left the custom game room")
}

// titleBool writes a bool the way the Python log did.
func titleBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// leavingGameHandler is 21801: the client leaves its game by itself 3 s later (a leave without a match lobby, the
// loot box dialog, the Esc menu's direct leave). Leaving alone takes the player out of the party, but not after
// the server sent the game home (TakeOut, SendHome), as the client may send 21801 on its way out.
func leavingGameHandler(sess *lobby.Session, _ jamcodec.Message) {
	s := sess.Server
	ctx, cancel := hostContext(sess.Server)
	defer cancel()
	player := playerIn(ctx, s, sess.Account().ID)
	if player != nil {
		if home, _ := s.Game.GoingHome(ctx, player.Account, player.Match); home {
			player = nil
		}
	}
	if player == nil {
		sess.Logf("[<<<] Leaving the game (21801)")
		return
	}
	sess.Logf("[<<<] Leaving the game (21801), %s", player.Match.Label())
	askedToLeave(s, player.Account, player.Match)
	if s.Matchmaker == nil || !s.Matchmaker.InWaitingRoom(player.Account, player.Match) {
		leaveFromParty(sess, "left the match alone")
	}
}

// GameResult is gamehost.Result: the match's result goes into the profile in one step (progression.Apply: the career of its
// card, the experience with a box per level gained, the leave history, then the achievements), the profile is saved once, and
// the client gets what changed: 24304, whose rows the summary step of the end draws as the bar filling, the leaver meter
// (20813), the priority passes a role queue's All Roles earned (58501), then each achievement (28002) and reward. A
// Tutorial result only marks the Tutorial done (24300 and 20812 again), and a leaver's result (Left) files its career and
// earns its achievements, without experience or passes. A player whose session is gone keeps the result in its saved
// profile. The match's players are filed for the endorsements after it (endorse.go). The caller holds the state lock.
func GameResult(s *lobby.Server, ev gamehost.Result, now time.Time) {
	t, ok := takeReport(s, ev.Account, progression.OfResult(ev), now)
	if !ok {
		return
	}
	o := t.out
	if !ev.Tutorial && !ev.Left && !o.Repeat && ev.Team != gamehost.SpectatorTeam {
		matchPlayed(s, ev, now)
	}
	switch {
	case o.Repeat:
		t.logf("[MM] The result of %s was taken already: nothing changes", ev.Match.Label())
		return
	case o.TutorialAgain:
		t.logf("[MM] Tutorial finished again")
		return
	case o.Tutorial:
		t.logf("[MM] Tutorial finished: the account has done the tutorial (%s)", t.sent("24300 and 20812 sent again"))
		return
	case ev.Left:
		t.logf("[MM] Left the match after %.0f s: its career numbers are filed (no experience)", ev.Played)
	default:
		t.logf("[MM] Match result %d after %.0f s: +%d XP (first win %v, notices %+v), level %d -> %d, %d boxes (%s)",
			ev.Outcome, ev.Played, o.Gain, o.FirstWin, o.Notices, o.LevelBefore, t.account.Profile.Level, len(o.Boxes), t.sent("24304"))
	}
	if o.Passes > 0 {
		t.logf("[MM] Priority passes: +%d for playing All Roles (%s)", o.Passes, t.sent("58501"))
	}
	if o.EndorsementChanged && t.sess != nil {
		t.sess.Send(jamgroups.Endorsements, 52004, content.EndorsementLevel(t.account.Profile))
		t.logf("[MM] Endorsement level %d -> %d (52004)", o.EndorsementBefore, o.EndorsementAfter)
	}
	logEarned(t, o.Earned, "28002")
}

// passesEarned is the priority pass pool the player's result of the match pays into (progression.Context.PassPool): a role
// queue took them into it as All Roles. It is taken once.
func passesEarned(s *lobby.Server, ev gamehost.Result) (uint64, bool) {
	if s.Matchmaker == nil {
		return 0, false
	}
	return s.Matchmaker.PassesEarned(ev.Account, ev.Match)
}
