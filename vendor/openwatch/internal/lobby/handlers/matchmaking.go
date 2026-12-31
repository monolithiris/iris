// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"errors"
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// Queueing for a game, and the group finder.
//
// A party that searches goes to the matchmaker (lobby/matchmaker), which puts it into a match on the game server
// once enough players search the same queue.

// What the client sends; see content/queue.go for the role screen.
const (
	enterQueueID  = 44100 // a queue was picked (a role queue opens its role screen at once)
	cancelQueueID = 44102 // {key}: the player left the queue (the client drops its own entry first)
	setRolesID    = 44103 // {role numbers}: Ready on the role screen, with the whole list
	acceptID      = 44104 // Accept on the group banner "pick a role now?"
	declineID     = 44105 // Decline on that banner
	passRoleID    = 44106 // {role numbers}: the role to spend a priority pass on, sent after 44103
	changeRolesID = 44107 // Change Role on the role screen, once the member is ready
	lobbyAnswerID = 52903 // {bool}: the client's answer to the 53000 of a popped queue
	createGameID  = 24000

	practiceKind  = 2 // a create-game request with kind 2 and flags 4
	tutorialKind  = 3 // the Tutorial (graph 0B7F's TUTORIAL card and 0C73's prompt: STUStatescriptActionUXLobbyCreateCustomGame m_customGameType 3), with flags 4
	practiceFlags = 4
)

var roleNames = map[int]string{1: "damage", 2: "tank", 3: "support"}

func registerMatchmaking(s *lobby.Server, mm *matchmaker.Matchmaker) {
	r := s.Router
	q := &queueHandlers{mm: mm}
	s.QueueLeaving = endPartySearch
	mm.NotifyWaits = func(card uint64, waits []content.RoleWait) {
		publishQueueWaits(s, card, waits)
	}
	r.AddFanOut(jamgroups.Matchmake, enterQueueID, q.enterQueue)
	r.AddFanOut(jamgroups.Matchmake, 44101, q.joinWaitingRoom)
	r.AddFanOut(jamgroups.Matchmake, cancelQueueID, q.cancelQueue)
	r.AddFanOut(jamgroups.Matchmake, acceptID, q.accept)
	r.AddFanOut(jamgroups.Matchmake, declineID, q.decline)
	r.AddFanOut(jamgroups.Matchmake, setRolesID, q.setRoles)
	r.AddFanOut(jamgroups.Matchmake, passRoleID, q.passRole)
	r.AddFanOut(jamgroups.Matchmake, changeRolesID, q.changeRoles)
	r.AddFanOut(jamgroups.GameRequest, createGameID, q.createGame)
	r.Add(jamgroups.MatchLobbyOut, lobbyAnswerID, lobbyAnswer)
	registerGroupFinder(s)
	registerCustom(s, q)
	registerRejoin(s, q)
	registerBrowser(s)
}

type queueHandlers struct{ mm *matchmaker.Matchmaker }

func modeGUID(value jamcodec.Message) uint64 {
	return jamcodec.UintAt(jamcodec.MessageAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"), "+0x0")
}

// queueJoined builds 44201 to confirm a requested queue entry so the client transitions from pending to queued.
// +0x50 carries elapsed queue time in seconds.
func queueJoined(key content.Message, elapsed float64) content.Message {
	return content.Message{"+0x78": content.Message{
		"+0x0":  key,
		"+0x30": content.Message{"+0x0": 0, "+0x8": 0, "+0x10": 0},
		"+0x48": 0, "+0x50": elapsed, "+0x54": 0, "+0x55": false, "+0x56": false,
	}}
}

// queueLeft builds 44202 to remove a queue entry (reason 0 = user request).
func queueLeft(key content.Message) content.Message {
	return content.Message{"+0x78": key, "+0xA8": 0}
}

// enterQueue: the whole party joins the queue. A role queue first waits until every member pressed Ready on the
// role screen; the member who picked the queue is on that screen already.
func (q *queueHandlers) enterQueue(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	sess.Logf("[MM] Enter queue (44100) for card 0x%016X", modeGUID(value))
	key := jamcodec.MessageAt(value, "+0x78")
	party := s.Social.PartyOf(sess.Account())
	// Apply the same rule whether the group joined the room or the queue first.
	for _, member := range party.Members {
		if room := roomParty(s, member); room != nil && blocksQueuedPlayers(room.Custom) {
			sendMembers(s, party, jamgroups.Queue, 44202, queueLeft(key), 0)
			return
		}
	}
	if noShowRefused(s, party) || competitiveRefused(s, party, modeGUID(value)) {
		sendMembers(s, party, jamgroups.Queue, 44202, queueLeft(key), 0)
		return
	}
	sendMembers(s, party, jamgroups.Queue, 44201, queueJoined(key, 0), 0)
	if !s.Content.Arcade.HasRoles(modeGUID(value)) {
		q.mm.Search(party, key, modeGUID(value))
		return
	}
	party.Queue = key
	party.QueueState = content.QueuePicking
	// Reset role badges for the new role check.
	party.Roles = map[uint64][]uint64{}
	party.Accepted = map[uint64]bool{sess.Account().ID: true}
	party.Ready = map[uint64]bool{}
	party.PassRoles = map[uint64]uint64{}
	party.PassesTaken = map[uint64]bool{}
	card := modeGUID(value)
	sendMembers(s, party, jamgroups.QueueWaits, 56200, content.WaitTimes(q.mm.RoleWaits(card)), 0)
	s.NotifyParty(party)
	sess.Logf("[MM] Role check started")
}

// publishQueueWaits sends 56200 to parties still picking roles for this card.
func publishQueueWaits(s *lobby.Server, card uint64, waits []content.RoleWait) {
	msg := content.WaitTimes(waits)
	seen := map[*services.Party]bool{}
	for _, a := range s.Social.Online() {
		party := s.Social.PartyIfAny(a)
		if party == nil || party.Queue == nil || party.QueueState == content.QueueSearching || seen[party] {
			continue
		}
		seen[party] = true
		if jamcodec.UintAt(jamcodec.MessageAt(party.Queue, "+0x0"), "+0x0") != card {
			continue
		}
		sendMembers(s, party, jamgroups.QueueWaits, 56200, msg, 0)
	}
}

func (q *queueHandlers) cancelQueue(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	q.leaveQueue(sess, party, jamcodec.MessageAt(value, "+0x78"), sess.Account().ID)
	sess.Logf("[MM] Cancel queue (44102)")
}

func (q *queueHandlers) accept(sess *lobby.Session, _ jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	if party.Queue == nil {
		sess.Logf("[MM] Accept (44104) without a role check")
		return
	}
	party.Accepted[sess.Account().ID] = true
	s.NotifyParty(party)
	sess.Logf("[MM] Accept (44104): on the role screen")
}

func (q *queueHandlers) decline(sess *lobby.Session, _ jamcodec.Message) {
	party := sess.Server.Social.PartyOf(sess.Account())
	if party.Queue == nil {
		sess.Logf("[MM] Decline (44105) without a role check")
		return
	}
	q.leaveQueue(sess, party, party.Queue, 0)
	sess.Logf("[MM] Decline (44105): the party left the queue")
}

// setRoles is Ready with these roles. An empty list (sent after Change Role in a group) takes them back.
func (q *queueHandlers) setRoles(sess *lobby.Session, value jamcodec.Message) {
	party := sess.Server.Social.PartyOf(sess.Account())
	if party.Queue == nil {
		return
	}
	me := sess.Account().ID
	roles := []uint64{}
	for _, v := range jamcodec.ListAt(value, "+0x78") {
		number, _ := jamcodec.Uint(v)
		if _, known := content.RoleGUID(int(number)); known && !slices.Contains(roles, number) {
			roles = append(roles, number)
		}
	}
	if party.QueueState == content.QueueSearching {
		if slices.Equal(party.Roles[me], roles) || q.mm.Placing(party) {
			return
		}
		q.reopenRoles(sess, party)
	}
	party.Roles[me] = roles
	// 44106 follows with the role for a priority pass, if any.
	delete(party.PassRoles, me)
	if len(roles) > 0 {
		party.Ready[me] = true
		party.Accepted[me] = true
	} else {
		delete(party.Ready, me)
	}
	sess.Logf("[MM] Roles (44103): %s", roleList(roles))
	q.updateQueue(sess, party)
}

// passRole is the role to spend a priority pass on (empty for none), sent right after 44103. The client only
// offers it for one chosen role that takes passes, while the player has passes for this queue; a pass is taken only
// then, so its holder is seated in that role. Taking it back during a search gives the pass back.
func (q *queueHandlers) passRole(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	me := sess.Account().ID
	var wanted []uint64
	for _, v := range jamcodec.ListAt(value, "+0x78") {
		number, _ := jamcodec.Uint(v)
		if guid, known := content.RoleGUID(int(number)); known && content.TakesPasses(guid) {
			wanted = append(wanted, number)
		}
	}
	if party.Queue == nil {
		sess.Logf("[MM] Priority pass (44106) without a role check: %v", wanted)
		return
	}
	pool := s.Social.PassPool(party)
	switch {
	case len(wanted) > 0 && slices.Equal(party.Roles[me], wanted[:1]) && (party.PassesTaken[me] || content.PassCount(sess.Profile(), pool) > 0):
		party.PassRoles[me] = wanted[0]
		sess.Logf("[MM] Priority pass (44106) for %s", roleList(wanted[:1]))
	case party.PassesTaken[me] && q.mm.Placing(party):
		// A pop is placing the party with its pass now: the pass stays spent.
		sess.Logf("[MM] Priority pass (44106) taken back while the match is made: kept")
	default:
		delete(party.PassRoles, me)
		if party.PassesTaken[me] {
			delete(party.PassesTaken, me)
			content.ChangePasses(sess.Profile(), pool, 1)
			passesChanged(sess, sess.Account())
			sess.Logf("[MM] Priority pass (44106) taken back: given back")
		}
	}
	if party.QueueState == content.QueueSearching {
		takePasses(sess, party) // the search already started with 44103
		q.mm.PassesChanged(party)
	}
	s.NotifyParty(party)
}

// changeRoles: the member is not ready any more; the party waits for them again.
func (q *queueHandlers) changeRoles(sess *lobby.Session, _ jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	if party.Queue == nil {
		sess.Logf("[MM] Change role (44107) without a role check")
		return
	}
	if q.mm.Placing(party) {
		return
	}
	delete(party.Ready, sess.Account().ID)
	delete(party.PassRoles, sess.Account().ID)
	q.reopenRoles(sess, party)
	s.NotifyParty(party)
	sess.Logf("[MM] Change role (44107)")
}

// reopenRoles releases the waiting ticket and keeps the client's role check.
func (q *queueHandlers) reopenRoles(sess *lobby.Session, party *services.Party) {
	if party.QueueState == content.QueueSearching {
		q.mm.Cancel(party)
		givePassesBack(sess, party)
	}
	party.QueueState = content.QueuePicking
}

// updateQueue starts the search once every member is ready, and sends the party state. The bot has no client to
// press Ready, so it counts as ready.
func (q *queueHandlers) updateQueue(sess *lobby.Session, party *services.Party) {
	s := sess.Server
	everyone := !slices.ContainsFunc(party.Members, func(m *accounts.Account) bool { return !m.Virtual && !party.Ready[m.ID] })
	if everyone && party.QueueState != content.QueueSearching {
		if noShowRefused(s, party) || competitiveRefused(s, party, jamcodec.UintAt(jamcodec.MessageAt(party.Queue, "+0x0"), "+0x0")) {
			q.leaveQueue(sess, party, party.Queue, 0)
			return
		}
		if q.roleRefused(s, party) {
			q.leaveQueue(sess, party, party.Queue, 0)
			return
		}
		party.QueueState = content.QueueSearching
		// The same key updates the client's queue entry, so its search timer starts at 0.
		sendMembers(s, party, jamgroups.Queue, 44201, queueJoined(party.Queue, 0), 0)
		takePasses(sess, party)
		sess.Logf("[MM] Everyone is ready: searching")
		s.NotifyParty(party)
		q.mm.Search(party, party.Queue, jamcodec.UintAt(jamcodec.MessageAt(party.Queue, "+0x0"), "+0x0"))
		return
	}
	s.NotifyParty(party)
}

// noShowRefused refuses a queue to a party with a member whose game never connected to its last match (lobby.Server.NoShows), and
// tells each member why: a search of theirs would leave the next match a player short too. Any match their game connects to, such as
// the Practice Range, shows that it reaches the game server again. A member whose seat in a queue's match still waits for its game is
// refused too: the next match would take the seat before the wait shows that the game does not connect. The caller takes the party out
// of the queue.
func noShowRefused(s *lobby.Server, party *services.Party) bool {
	if !slices.ContainsFunc(party.Members, func(m *accounts.Account) bool { return s.NoShows[m.ID] }) {
		return seatWaits(s, party)
	}
	for _, member := range party.Members {
		text := noShowGroupText
		if s.NoShows[member.ID] {
			text = noShowText
		}
		s.Tell(member.ID, text)
	}
	s.Log.Infof("[MM] %s's party (%d) is refused a queue: a member's game did not connect to its last match", party.Leader.Name, len(party.Members))
	return true
}

// seatWaits refuses a queue to a party with a member whose seat in a queue's match waits for its game to connect.
func seatWaits(s *lobby.Server, party *services.Party) bool {
	waiting := map[uint64]bool{}
	for _, member := range party.Members {
		ctx, cancel := hostContext(s)
		at, err := s.Game.PlayerOf(ctx, member.ID)
		cancel()
		if err == nil && at != nil && at.Waiting {
			waiting[member.ID] = true
		}
	}
	if len(waiting) == 0 {
		return false
	}
	for _, member := range party.Members {
		text := seatWaitsGroupText
		if waiting[member.ID] {
			text = seatWaitsText
		}
		s.Tell(member.ID, text)
	}
	s.Log.Infof("[MM] %s's party (%d) is refused a queue: a member's seat in its last match still waits for its game", party.Leader.Name, len(party.Members))
	return true
}

// roleRefused refuses a group whose picks cannot fit one team: more players locked to one role than its slots (three
// tank-only players). No team would ever take it, so it would wait in the queue with no word; it is told why instead.
func (q *queueHandlers) roleRefused(s *lobby.Server, party *services.Party) bool {
	card := jamcodec.UintAt(jamcodec.MessageAt(party.Queue, "+0x0"), "+0x0")
	var picks [][]int
	for _, member := range party.Members {
		if member.Virtual {
			continue
		}
		var roles []int
		for _, role := range party.Roles[member.ID] {
			roles = append(roles, int(role))
		}
		picks = append(picks, roles)
	}
	if q.mm.FitsATeam(card, picks) {
		return false
	}
	for _, member := range party.Members {
		s.Tell(member.ID, roleRefusedText)
	}
	s.Log.Infof("[MM] %s's party (%d) is refused card 0x%X: its roles do not fit one team", party.Leader.Name, len(party.Members), card)
	return true
}

// takePasses: the search holds one pass of each member who used one.
func takePasses(sess *lobby.Session, party *services.Party) {
	pool := sess.Server.Social.PassPool(party)
	for _, member := range party.Members {
		id := member.ID
		if _, used := party.PassRoles[id]; used && !party.PassesTaken[id] && content.PassCount(member.Profile, pool) > 0 {
			content.ChangePasses(member.Profile, pool, -1)
			party.PassesTaken[id] = true
			passesChanged(sess, member)
		}
	}
}

// givePassesBack refunds the passes of a search that ends without a match.
func givePassesBack(sess *lobby.Session, party *services.Party) {
	pool := sess.Server.Social.PassPool(party)
	for _, member := range party.Members {
		if party.PassesTaken[member.ID] {
			content.ChangePasses(member.Profile, pool, 1)
			passesChanged(sess, member)
		}
	}
	clear(party.PassesTaken)
}

func passesChanged(sess *lobby.Session, member *accounts.Account) {
	if err := member.Save(); err != nil {
		sess.Warnf("[!] Saving %s failed: %v", member.Name, err)
	}
	if memberSession := sess.Server.SessionOf(member.ID); memberSession != nil {
		memberSession.Send(jamgroups.Passes, 58501, content.PassCounts(member.Profile))
	}
}

// leaveQueue takes the party out of the queue. Members get 44202, so their client drops its queue entry and closes
// the role screens; the one who cancelled (skip) dropped it already.
func (q *queueHandlers) leaveQueue(sess *lobby.Session, party *services.Party, key content.Message, skip uint64) {
	s := sess.Server
	sendMembers(s, party, jamgroups.Queue, 44202, queueLeft(key), skip)
	q.mm.Cancel(party)
	if party.Queue != nil {
		givePassesBack(sess, party)
		party.Queue = nil
		party.QueueState = 0
		clear(party.Accepted)
		clear(party.Ready)
		clear(party.PassRoles)
		s.NotifyParty(party)
	}
}

// searches reports whether the party is in a queue or picks its roles for one.
func searches(s *lobby.Server, party *services.Party) bool {
	mm, ok := s.Matchmaker.(*matchmaker.Matchmaker)
	return ok && (party.Queue != nil || mm.PartyQueued(party))
}

// endPartySearch takes the party out of its queue before its members change: a ticket keeps the members it had at
// the search, so a player who left would still search in it. Call it before Join, Leave or MergeInto.
func endPartySearch(sess *lobby.Session, party *services.Party) {
	mm, ok := sess.Server.Matchmaker.(*matchmaker.Matchmaker)
	if !ok || party == nil {
		return
	}
	key := party.Queue
	if key == nil {
		key = mm.PartyQueueKey(party)
	}
	if key != nil {
		(&queueHandlers{mm: mm}).leaveQueue(sess, party, key, 0)
	} else {
		mm.Cancel(party) // release any Game Found seats of members who disconnected
	}
}

// sendMembers sends a message to every member who is online except skip (an account id; 0: none).
func sendMembers(s *lobby.Server, party *services.Party, crc, id uint32, value content.Message, skip uint64) {
	for _, member := range slices.Clone(party.Members) {
		if member.ID == skip {
			continue
		}
		if memberSession := s.SessionOf(member.ID); memberSession != nil {
			memberSession.Send(crc, id, value)
		}
	}
}

func roleList(chosen []uint64) string {
	names := make([]string, 0, len(chosen))
	for _, n := range chosen {
		names = append(names, roleNames[int(n)])
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

func (q *queueHandlers) createGame(sess *lobby.Session, value jamcodec.Message) {
	if jamcodec.UintAt(value, "+0x78") == practiceKind && jamcodec.UintAt(value, "+0xA8") == practiceFlags {
		// The Practice Range request carries a creation kind, not a mode GUID.
		trainingError(sess, q.mm.Practice(sess.MatchPlayer()))
		return
	}
	if jamcodec.UintAt(value, "+0x78") == tutorialKind && jamcodec.UintAt(value, "+0xA8") == practiceFlags {
		sess.Logf("[MM] Tutorial (create-game kind %d)", tutorialKind)
		if profile := sess.Profile(); !profile.TutorialOffered { // 24300 +0x78: reaches the client with the next record
			profile.TutorialOffered = true
			sess.Save()
			// its offer state with it, so a Tutorial left early does not bring the prompt back in the menu (content.UXStates)
			sess.Send(jamgroups.Lobby, 20812, sess.Server.Content.Player.UXStates(profile))
		}
		trainingError(sess, q.mm.Tutorial(sess.MatchPlayer()))
		return
	}
	if jamcodec.UintAt(value, "+0x78") == customKind {
		q.createCustomRoom(sess, jamcodec.StringAt(value, "+0x80"))
		return
	}
	sess.Logf("[MM] Unknown create-game request: kind %d, flags %d", jamcodec.UintAt(value, "+0x78"), jamcodec.UintAt(value, "+0xA8"))
}

func trainingError(sess *lobby.Session, err error) {
	if err == nil || errors.Is(err, gamehost.ErrAtCapacity) {
		return // the matchmaker sends its own capacity notice
	}
	const (
		gameServerDown   = 32
		createGameFailed = 51
	)
	code := createGameFailed
	if sess.Server.Game == nil {
		code = gameServerDown
	}
	sess.Send(jamgroups.Lobby, partyError, content.Message{"+0x78": code})
}

// lobbyAnswer logs the client's 52903 reply to a type-4 53000 match lobby message.
func lobbyAnswer(sess *lobby.Session, value jamcodec.Message) {
	sess.Logf(`[MM] "Game Found!" match lobby answer (52903): %s`, titleBool(value["+0x78"] == true))
}

//
// The client sends 52200-52205 (9529F0ED) and gets its answers in 52300-52302 (BDDBF58A, a u32 in the frame
// header). It only searches once it has latency data, which the empty data center list sent at login (35500)
// gives it.

func registerGroupFinder(s *lobby.Server) {
	r := s.Router
	r.Add(jamgroups.GroupFinder, 52200, findGroups)
	r.Add(jamgroups.GroupFinder, 52204, watchGroups)
	r.Add(jamgroups.GroupFinder, 52205, unwatchGroups)
	r.AddFanOut(jamgroups.GroupFinder, 52201, listGroup)
	r.AddFanOut(jamgroups.GroupFinder, 52202, closeGroup)
	r.AddFanOut(jamgroups.GroupFinder, 52203, groupRoles)
}

// findGroups returns open groups matching the search filters, including the player's own (Join is disabled for it).
func findGroups(sess *lobby.Session, value jamcodec.Message) {
	social := sess.Server.Social
	wanted := jamcodec.MessageAt(value, "+0x78")
	if wanted == nil {
		wanted = jamcodec.Message{}
	}
	mine := social.PartyOf(sess.Account())
	groups := []any{}
	for _, party := range social.ListedGroups() {
		if social.MatchesFilters(party, wanted) && (party == mine || services.CanJoin(party, sess.Account())) {
			groups = append(groups, social.Group(party))
		}
	}
	sess.Send(jamgroups.Groups, 52300, content.Message{"+0x78": groups, "+0x90": []any{}})
	sess.Logf("[group] search: %d groups", len(groups))
}

func partyIDs(value jamcodec.Message) [][2]uint64 {
	var ids [][2]uint64
	for _, v := range jamcodec.ListAt(value, "+0x78") {
		id, _ := v.(jamcodec.Message)
		ids = append(ids, [2]uint64{jamcodec.UintAt(id, "+0x0"), jamcodec.UintAt(id, "+0x8")})
	}
	return ids
}

// maxWatchedGroups is how many group ids a session keeps from the group finder. The id of a group is 128 bits the client
// chooses, so the set would grow with every message; an id new to the set past this many is refused, one in it is kept as before.
const maxWatchedGroups = 4096

// watchGroups records group IDs watched by the group finder (renewed every 2 minutes, cleared on 52205),
// capped at maxWatchedGroups.
func watchGroups(sess *lobby.Session, value jamcodec.Message) {
	refused := 0
	for _, id := range partyIDs(value) {
		if !sess.WatchedGroups[id] && len(sess.WatchedGroups) >= maxWatchedGroups {
			refused++
			continue
		}
		sess.WatchedGroups[id] = true
	}
	if refused > 0 {
		sess.Logf("[group] %d watched groups refused: %d are watched already", refused, len(sess.WatchedGroups))
	}
}

func unwatchGroups(sess *lobby.Session, value jamcodec.Message) {
	for _, id := range partyIDs(value) {
		delete(sess.WatchedGroups, id)
	}
}

// listGroup lists or updates the party in the group finder. Because 52301 only refreshes already-discovered groups,
// the leader receives updated party state marked as searching.
//
// Creating a group sends 52201 followed one tick later by the leader's slot roles (52203); wait for 52203 before
// sending party state so the client does not open a stuck role-selection prompt.
func listGroup(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	created := party.Listing == nil
	party.Listing = jamcodec.MessageAt(value, "+0x78")
	if title := jamcodec.StringAt(party.Listing, "+0xA0"); title != "" {
		party.Listing["+0xA0"] = masked(s, title)
	}
	party.Searching = true
	sess.Logf("[group] listed with %d slots", len(jamcodec.ListAt(party.Listing, "+0x80")))
	if !created {
		s.NotifyParty(party)
		sess.Logf("[group] party state with the listing sent")
	}
}

// closeGroup: the leader stops looking for players ("Done" on the group panel). A group with players in it keeps
// its listing, so the panel offers "Find more players"; a leader who is alone leaves the group finder. Players who
// picked the group get 52302 (NotifyWatchers).
func closeGroup(sess *lobby.Session, _ jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	if party.Listing == nil {
		return
	}
	party.Searching = false
	if len(party.Members) == 1 {
		party.Listing = nil
		clear(party.SlotTypes)
	}
	s.NotifyParty(party)
	if party.Listing != nil {
		sess.Logf("[group] search stopped")
	} else {
		sess.Logf("[group] search stopped, listing closed")
	}
}

// groupRoles are the slot types a member of a listed group takes (AnySlot .. DamageSlot in services), from the
// slots picked on the "choose role(s)" screen. The client sends an empty list right after creating a group; the
// screen stays until the party state gives the member a slot.
func groupRoles(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	slotTypes := []int{}
	for _, v := range jamcodec.ListAt(value, "+0x78") {
		n, _ := jamcodec.Uint(v)
		if n >= services.AnySlot && n <= services.DamageSlot && !slices.Contains(slotTypes, int(n)) {
			slotTypes = append(slotTypes, int(n))
		}
	}
	party.SlotTypes[sess.Account().ID] = slotTypes
	sess.Logf("[group] slot types (52203): %v", slotTypes)
	if party.Listing != nil {
		s.Social.UpdateSearch(party)
		s.NotifyParty(party)
	}
}
