// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lineup"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/replays"
	"openwatch/internal/tasks"
)

// The Replays tab (Career Profile > Replays): the rows of the player's recent matches, the ones it pinned and the ones it
// found by a link code, each with VIEW (the replay viewer, which fetches the stream from a 51804 root, package replays),
// SHARE, PIN, UNPIN, and private notes. Requests use group CAE25D1B (51900-51908) and replies use 5894D085 (51800-51819).
//
// Wire behavior:
// - 51800 creates a recent match row (M96); 51802 fills the match and saved-entry records (R312) by UUID (+0x98).
// - Compatibility requires K128 +0xC in {1, 2}, K128 +0x0 equal to the client build, and an all-zero 32-byte version.
// - 51807 lists pinned replays ({uuid, expiry}); expired entries trigger a 51906 unpin.
// - The list stays hidden while any entry awaits 51802, so 51902 must be answered with a 51802 for each pending row.
// - MatchType comes from R312 +0x100 / R248 +0xC8 (1 Unranked, 2 Custom Game, 7 VS AI, 9 Ranked, 11 Ruleset);
// result kinds are 0 Undecided, 1 Loss, 2 Tie, 3 Win, 4 Incomplete; link code is at R312 +0x110.
// - SHARE sends 51903 -> 51805; PIN sends 51905 -> 51808; UNPIN sends 51906 -> 51809.
// - Import sends 51904 -> 51806 with status 0 and the typed code at R248 +0xD0 (client folds I/L->1, O->0).
// - 51812 lists imported codes (filled by 51813); 51817 lists codes created by the player.
//
// All lists and rows are built directly from the schema codec.

// The messages of the Replays tab (data/schemas_174.json).
const (
	replayRow      = 51800 // {M96, [player], bool, bool}: a played match for the recent list
	replayRemoved  = 51801 // {uuid}: drops a recent row
	replayRecord   = 51802 // {R312}
	replayRoots    = 51804 // [{i32 region, [{i32 root id, str URL}]}]
	replayCodeMade = 51805 // {uuid, i32 error, str code}
	replayLookup   = 51806 // {str code, i32 status, R248}
	replaySaved    = 51807 // [{uuid, u64 expiry}]
	replayPinned   = 51808 // {uuid, i32 error, {uuid, u64 expiry}, R312}
	replayUnpinned = 51809 // {uuid, i32 error}
	replayNotes    = 51810 // [{uuid, str}]
	replayNoteSet  = 51811 // {{uuid, str}, i32 error}
	replayImported = 51812 // [{uuid, u64 time, u64, str code}]
	replayFound    = 51813 // {str code, R248}
	replayNotFound = 51814 // {str code, i32 status}
	replayCodeAdd  = 51815 // {{uuid, u64, u64, str code}, R248}
	replayShared   = 51817 // [{uuid, u64 time, str code}]
	replayReported = 51819 // {str code, u8}

	replayRefresh  = 51900 // {}
	replayShareRow = 51901 // {i32, i32, M96}
	replayStale    = 51902 // {}
	replayShare    = 51903 // {uuid}
	replayImport   = 51904 // {str code}
	replayPin      = 51905 // {uuid}
	replayUnpin    = 51906 // {uuid}
	replaySetNote  = 51907 // {{uuid, str}}
	replayReport   = 51908 // {str code, str reason}
)

const removeNearbyPlayer = lobby.NearbyPlayerGone

const (
	// replayFailed is the error of an answer that did not work: 1 reads "Internal Error" (MEASURED), and every failure family
	// of the game's texts runs Internal Error, Replay not found, ..., so 2 is "Replay not found" (INFERRED).
	replayFailed = 2
	// replayBranch is the client's branch, which a highlight file carries beside the build (MEASURED in its highlights).
	replayBranch = 358
	// replaySummaryExpiry is the interval from match end shown on a shared replay's summary.
	replaySummaryExpiry = 365 * 24 * time.Hour
	// replayRootIDs is the number of storage roots of the retail 51804: ids 0 to 8, one per region 0 to 8 (asia, eu, us, three
	// CDN roots, two China roots, us_west2). Every region lists every root here, all at the View route, so a key resolves to
	// it whichever region or root the client picks.
	replayRootIDs = 9
)

// InstanceType values for replay rows.
const (
	instanceUnranked = 1
	instanceCustom   = 2
	instanceVersusAI = 7
	instanceRuleset  = 11
)

// Result kinds for R312 +0xE8.
const (
	resultLoss       = 1
	resultTie        = 2
	resultWin        = 3
	resultIncomplete = 4
)

func registerReplays(s *lobby.Server) {
	r := s.Router
	r.Add(jamgroups.ReplaysOut, replayRefresh, replayRefreshRequest)
	r.Add(jamgroups.ReplaysOut, replayStale, replayStaleRequest)
}

// --- the layouts --------------------------------------------------------------------------------------------------------

func matchUUID(match [2]uint64) content.Message { return jamcodec.ID16Hi(match[0], match[1]) }

func unixOf(t time.Time) uint64 {
	if t.IsZero() {
		return 0
	}
	return uint64(t.Unix())
}

func wholeSeconds(e replays.Entry) uint64 { return uint64(e.Seconds + 0.5) }

// replayKey builds K128 {u64 build, i32 root, u16 format, u16 flags, u8[32] version, str basePath, str code}
// with ClientBuild, root 0, format 1, +0xE = 1 (required for validity), zero version, and StreamPath (ending in '/').
func replayKey(e replays.Entry) content.Message {
	return content.Message{"+0x0": uint64(replays.ClientBuild), "+0x8": int32(0), "+0xC": uint16(1), "+0xE": uint16(1),
		"+0x10": []any{}, "+0x30": replays.StreamPath(e.Match), "+0x58": e.Code}
}

// teamResults is R312 +0xE8: one {team, kind, score} per team of the match. A match with a winner gives it Win and the
// other teams Loss, a draw Tie to all, a match the mode never ended Incomplete (which still lets the row be viewed and
// shared). Scores are not kept: 0.
func teamResults(e replays.Entry) []any {
	var teams []int
	for _, p := range e.Players {
		if !slices.Contains(teams, p.Team) {
			teams = append(teams, p.Team)
		}
	}
	slices.Sort(teams)
	out := []any{}
	for _, t := range teams {
		kind := resultLoss
		switch {
		case e.Winner < 0:
			kind = resultIncomplete
		case e.Winner == 0:
			kind = resultTie
		case e.Winner == t:
			kind = resultWin
		}
		out = append(out, content.Message{"+0x0": int32(t), "+0x4": int32(kind), "+0x8": int32(0)})
	}
	return out
}

func instanceOf(e replays.Entry) int32 {
	if e.Instance == 0 {
		return instanceUnranked
	}
	return int32(e.Instance)
}

// replayRecordOf is R312: the key, the players {account, {hero, 0}, team, team (+0x24, which the row matches), 0}, the match
// uuid (+0x98, which joins the record to its row), map, mode, card, start, length in seconds (+0xC8; +0xD0 + +0xD8 is the
// end), start, length, the team results, InstanceType, branch and build, and the link code.
func replayRecordOf(e replays.Entry) content.Message {
	players := make([]any, 0, len(e.Players))
	for _, p := range e.Players {
		players = append(players, content.Message{"+0x0": jamcodec.ID16(p.Account), "+0x10": jamcodec.ID16Hi(p.Hero, 0),
			"+0x20": int32(p.Team), "+0x24": int32(p.Team), "+0x28": uint32(0)})
	}
	v := content.Message{"+0x0": replayKey(e), "+0x80": players, "+0x98": matchUUID(e.Match), "+0xE8": teamResults(e),
		"+0x100": instanceOf(e), "+0x104": uint32(replayBranch), "+0x108": uint32(replays.ClientBuild), "+0x110": e.Code}
	for k, t := range []uint64{e.Map, e.Mode, e.Card, unixOf(e.Start), wholeSeconds(e), unixOf(e.Start), wholeSeconds(e), 0} {
		v[fmt.Sprintf("+0x%X", 0xA8+8*k)] = t
	}
	return v
}

// replaySummary is R248: the key, the match uuid, map, mode, card, start, length in seconds, expiry ("Expires In"), the end
// (the client subtracts it from now), InstanceType and, at +0xD0, the link code.
func replaySummary(e replays.Entry) content.Message {
	v := content.Message{"+0x0": replayKey(e), "+0x80": matchUUID(e.Match), "+0xC8": instanceOf(e), "+0xD0": e.Code}
	for k, t := range []uint64{e.Map, e.Mode, e.Card, unixOf(e.Start), wholeSeconds(e), unixOf(e.End.Add(replaySummaryExpiry)), unixOf(e.End)} {
		v[fmt.Sprintf("+0x%X", 0x90+8*k)] = t
	}
	return v
}

// viewerOutcome is the viewer's result at M96 +0x40: 1 a win, 2 a loss, 3 a draw, 0 none (INFERRED; the row's shown result
// comes from R312 +0xE8).
func viewerOutcome(e replays.Entry, account uint64) int32 {
	for _, p := range e.Players {
		if p.Bot || p.Account != account {
			continue
		}
		switch {
		case e.Winner < 0:
			return 0
		case e.Winner == 0:
			return 3
		case e.Winner == p.Team:
			return 1
		}
		return 2
	}
	return 0
}

func matchSummary(e replays.Entry, account uint64, finished lobby.FinishedMatch) content.Message {
	duration := playedMS(e.Seconds)
	var team int32
	for _, p := range e.Players {
		if !p.Bot && p.Account == account {
			team = int32(p.Team)
			break
		}
	}
	// Recent Players reads the queue at +0x18. Endorse Players reads the mode at +0x20 to group opponents.
	summary := content.Message{"+0x0": matchUUID(e.Match), "+0x10": e.Map, "+0x18": e.Card, "+0x20": e.Mode,
		"+0x28": duration, "+0x30": unixOf(e.End), "+0x38": uint32(wholeSeconds(e)), "+0x3C": team,
		"+0x40": viewerOutcome(e, account), "+0x4C": uint32(replayBranch), "+0x50": uint32(replays.ClientBuild),
		"+0x58": false, "+0x59": e.FreeForAll}
	if !finished.NoEndorsements && duration > minEndorsementPlayedMS && playedMS(finished.Players[account].Played) > minEndorsementPlayedMS && e.Winner >= 0 {
		// Endorsements require +0x58 true and outcome type 3 or 4 (4 also works before leaving the match).
		summary["+0x40"] = int32(4)
		summary["+0x58"] = true
	}
	return summary
}

// replayRowOf builds 51800. At login it fills the cache for the Recent Players and endorsement cards.
func replayRowOf(sess *lobby.Session, e replays.Entry, own content.Message, finished lobby.FinishedMatch, latestReplay bool, loginCards map[uint64]content.Message) []content.Msg {
	account := sess.Account().ID
	recent := len(finished.Players) > 0 // a match still open to endorse
	summary := matchSummary(e, account, finished)
	fillCache := loginCards != nil && (latestReplay || jamcodec.BoolAt(summary, "+0x58"))
	var messages []content.Msg
	players := make([]any, 0, len(e.Players))
	for _, p := range e.Players {
		card := content.Message{"+0x0": jamcodec.ID16(p.Account), "+0x10": jamcodec.ID16(p.Account),
			"+0x30": unixOf(e.End), "+0x38": int32(1), "+0x3C": int32(1), "+0x40": p.Name}
		endorsement := content.Message{"+0x0": []any{}}
		if !p.Bot && p.Account != 0 {
			if p.Account == account && own != nil {
				card, endorsement = own, content.Endorsement(sess.Profile())
			} else if p.Account != account && (recent || fillCache) {
				peer, loaded := loginCards[p.Account]
				if !loaded {
					peer = replayPeerCard(sess.Server, p.Account)
					if fillCache {
						loginCards[p.Account] = peer
					}
				}
				if peer != nil {
					record := jamcodec.MessageAt(peer, "+0x0")
					if recent {
						endorsement = jamcodec.MessageAt(peer, "+0x68")
					}
					if _, played := finished.Players[p.Account]; played || fillCache {
						card = record
					}
					if fillCache && !loaded {
						// Seed the player cache for the Last Match card, then remove the Nearby Players entry.
						messages = append(messages,
							content.Msg{CRC: jamgroups.Lobby, ID: playerRecord, Value: content.Message{"+0x78": record}},
							content.Msg{CRC: jamgroups.Lobby, ID: removeNearbyPlayer, Value: content.Message{"+0x78": jamcodec.ID16(p.Account)}},
						)
					}
				}
			}
		}
		heroes := []any{}
		if p.Hero != 0 {
			heroes = append(heroes, content.Message{"+0x0": p.Hero, "+0x8": float32(e.Seconds)})
		}
		// Include both account and hero in +0x88 so the client rebuilds the portrait when the hero changes.
		players = append(players, content.Message{"+0x0": card, "+0x68": endorsement,
			"+0x88": jamcodec.ID16Hi(p.Account, p.Hero), "+0x98": heroes,
			"+0xB0": playedMS(finished.Players[p.Account].Played), "+0xB8": p.Hero, "+0xC0": int32(p.Team)})
	}
	// +0xF0 true copies each player's endorsement (+0x68) into the player cache for the endorse card badge;
	// keep it false for rows without populated endorsements.
	return append(messages, replayMsg(replayRow, content.Message{"+0x78": summary, "+0xD8": players, "+0xF0": recent}))
}

func replayPeerCard(s *lobby.Server, id uint64) content.Message {
	if s.Content == nil || s.Content.Player == nil {
		return nil
	}
	if other := s.SessionOf(id); other != nil {
		return s.Content.Player.FriendCard(other.Profile(), other.Ident())
	}
	if s.Accounts != nil {
		if account, _ := s.Accounts.ByID(id); account != nil && !account.Virtual {
			return s.Content.Player.FriendCard(account.Profile, content.IdentityFor(id))
		}
	}
	return nil
}

// refreshRecentEndorsementBadges replaces rows the client already has. 52000 increments a category count but leaves the level.
func refreshRecentEndorsementBadges(s *lobby.Server, account, skip uint64, now time.Time) {
	store := replayStore(s)
	if store == nil {
		return
	}
	for match, finished := range s.Finished {
		if _, present := finished.Players[account]; !present || finished.NoEndorsements {
			continue
		}
		e, ok := store.Get(matchKey(match))
		if !ok || e.Training() || !e.Has(account) {
			continue
		}
		for peer := range finished.Players {
			if peer == account || peer == skip {
				continue
			}
			viewer := s.SessionOf(peer)
			if viewer == nil || !viewer.LoggedIn() {
				continue
			}
			if _, sent := viewer.ReplaysSent[e.Match]; !sent {
				continue
			}
			if recent, _, ok := lastMatch(s, peer, now); ok && recent == match && jamcodec.BoolAt(matchSummary(e, peer, finished), "+0x58") {
				viewer.SendAll(replayRowOf(viewer, e, ownCard(viewer), finished, false, nil))
			}
		}
	}
}

// replayCodeEntry is a 51812 / 51815 entry: the match uuid, when the code was made, 0, the code.
func replayCodeEntry(e replays.Entry) content.Message {
	return content.Message{"+0x0": matchUUID(e.Match), "+0x10": unixOf(e.CodeAt), "+0x18": uint64(0), "+0x20": e.Code}
}

// replayRootsOf is 51804: every root id in every region, all at root.
func replayRootsOf(root string) content.Message {
	regions := make([]any, replayRootIDs)
	for region := range replayRootIDs {
		roots := make([]any, replayRootIDs)
		for id := range replayRootIDs {
			roots[id] = content.Message{"+0x0": int32(id), "+0x8": root}
		}
		regions[region] = content.Message{"+0x0": int32(region), "+0x8": roots}
	}
	return content.Message{"+0x78": regions}
}

func replayMsg(id uint32, value content.Message) content.Msg {
	return content.Msg{CRC: jamgroups.Replays, ID: id, Value: value}
}

// --- the lists ----------------------------------------------------------------------------------------------------------

// replayStore is the server's replay store, nil when it keeps none.
func replayStore(s *lobby.Server) *replays.Store { return s.Replays.Store }

// recentReplays is the session's player's replays: its recent matches and pinned ones.
func recentReplays(sess *lobby.Session) []replays.Entry {
	store := replayStore(sess.Server)
	if store == nil {
		return nil
	}
	return store.Recent(sess.Account().ID, sess.Server.Now())
}

// ownCard is the viewer's own player card.
func ownCard(sess *lobby.Session) content.Message {
	c := sess.Server.Content
	if c == nil || c.Player == nil {
		return nil
	}
	return c.Player.Record(sess.Profile(), sess.Ident())
}

// savedList is 51807 of these replays: only the ones the player pinned (the saved list; the others are rows with PIN).
func savedList(sess *lobby.Session, entries []replays.Entry) content.Msg {
	account := sess.Account().ID
	list := []any{}
	sess.ReplayPinsSent = map[[2]uint64]bool{}
	for _, e := range entries {
		if e.Pinned(account) {
			list = append(list, content.Message{"+0x0": matchUUID(e.Match), "+0x10": unixOf(e.PinExpiry(account))})
			sess.ReplayPinsSent[e.Match] = true
		}
	}
	return replayMsg(replaySaved, content.Message{"+0x78": list})
}

// rowsOf sends recent match rows and the saved list. Training replays use only the saved list because 51800 feeds Recent Players.
// ReplaysSent records whether the client is known to show the match's 51800 row: true when the rows are part of the login or
// were rebuilt for an explicit tab refresh (confirmed), false for a row first sent at match end, which the client may ignore
// while it is still in the match and so 51902 sends again. The caller holds the state lock.
func rowsOf(sess *lobby.Session, add, all []replays.Entry, atLogin, confirmed bool) []content.Msg {
	account, own := sess.Account().ID, ownCard(sess)
	if sess.ReplaysSent == nil {
		sess.ReplaysSent = map[[2]uint64]bool{}
	}
	var out, savedOnly []content.Msg
	last, finished, ok := lastMatch(sess.Server, account, sess.Server.Now())
	key := matchKey(last)
	var loginCards map[uint64]content.Message
	if atLogin {
		loginCards = make(map[uint64]content.Message)
	}
	latestReplay := true // The first 51800 is the newest match the client can show.
	for _, e := range add {
		record := replayMsg(replayRecord, content.Message{"+0x78": replayRecordOf(e)})
		sess.ReplaysSent[e.Match] = confirmed
		if e.Training() {
			savedOnly = append(savedOnly, record)
			continue
		}
		var completion lobby.FinishedMatch
		if ok && e.Match == key {
			completion = finished
		}
		out = append(out, replayRowOf(sess, e, own, completion, latestReplay, loginCards)...)
		latestReplay = false
		out = append(out, record)
	}
	out = append(out, savedList(sess, all))
	return append(out, savedOnly...)
}

// codeLists are 51810 (the player's notes), 51812 (the codes the player imported) with a 51813 for
// each, and 51817 (the codes it made).
func codeLists(sess *lobby.Session) (notes content.Msg, imported []content.Msg, shared content.Msg) {
	noteList, importedList, sharedList := []any{}, []any{}, []any{}
	var found []content.Msg
	if store := replayStore(sess.Server); store != nil {
		account := sess.Account().ID
		for _, note := range store.NotesOf(account) {
			noteList = append(noteList, replayNote(note.Match, note.Text))
		}
		for _, e := range store.ImportsOf(account) {
			importedList = append(importedList, replayCodeEntry(e))
			found = append(found, replayMsg(replayFound, content.Message{"+0x78": e.Code, "+0xA0": replaySummary(e)}))
		}
		for _, e := range store.Shared(account) {
			sharedList = append(sharedList, content.Message{"+0x0": matchUUID(e.Match), "+0x10": unixOf(e.CodeAt), "+0x18": e.Code})
		}
	}
	return replayMsg(replayNotes, content.Message{"+0x78": noteList}),
		append([]content.Msg{replayMsg(replayImported, content.Message{"+0x78": importedList})}, found...),
		replayMsg(replayShared, content.Message{"+0x78": sharedList})
}

// withReplayLists fills the login's Replays lists in their places (retail's order 51804, 51807, 51810, 51817, 51812): the
// roots at the View route of this sign-in, the rows of the recent replays before 51807, and the code lists. Without a store the login keeps
// its empty lists. The caller holds the state lock.
func withReplayLists(sess *lobby.Session, messages []content.Msg) []content.Msg {
	s := sess.Server
	if replayStore(s) == nil {
		return messages
	}
	all := recentReplays(sess)
	notes, imported, shared := codeLists(sess)
	out := make([]content.Msg, 0, len(messages)+2*len(all)+len(imported))
	for _, m := range messages {
		if m.CRC != jamgroups.Replays {
			out = append(out, m)
			continue
		}
		switch m.ID {
		case replayRoots:
			root := s.Replays.Root
			if s.Replays.RootFor != nil {
				if referred := s.Replays.RootFor(sess.SignIn()); referred != "" {
					root = referred
				}
			}
			if root != "" {
				m.Value = replayRootsOf(root)
			}
			out = append(out, m)
		case replaySaved:
			out = append(out, rowsOf(sess, all, all, true, true)...)
		case replayNotes:
			out = append(out, notes)
		case replayImported:
			out = append(out, imported...)
		case replayShared:
			out = append(out, shared)
		default:
			out = append(out, m)
		}
	}
	return out
}

// sendReplays sends messages and logs them in one line.
func sendReplays(sess *lobby.Session, why string, messages []content.Msg) {
	ids := make([]string, 0, len(messages))
	for _, m := range messages {
		if sess.SendMsg(m) {
			ids = append(ids, fmt.Sprint(m.ID))
		}
	}
	sess.Logf("[>>>] Replays, %s: %s", why, strings.Join(ids, " "))
}

// pruneReplays removes saved entries no longer pinned and recent rows no longer kept, returning their removal notices.
// The caller holds the state lock.
func pruneReplays(sess *lobby.Session, all []replays.Entry) []content.Msg {
	account := sess.Account().ID
	var out []content.Msg
	for match := range sess.ReplayPinsSent {
		if !slices.ContainsFunc(all, func(e replays.Entry) bool { return e.Match == match && e.Pinned(account) }) {
			delete(sess.ReplayPinsSent, match)
			out = append(out, replayMsg(replayUnpinned, content.Message{"+0x78": matchUUID(match), "+0x88": int32(0)}))
		}
	}
	for match := range sess.ReplaysSent {
		if !slices.ContainsFunc(all, func(e replays.Entry) bool { return e.Match == match }) {
			delete(sess.ReplaysSent, match)
			out = append(out, replayMsg(replayRemoved, content.Message{"+0x78": matchUUID(match)}))
		}
	}
	return out
}

// sendNewReplays updates the rows and saved entries held by this connection. Entries never sent get both a 51800 row and a
// 51802 record; an explicit refresh (confirmed) also resends match-end rows not yet confirmed by it (ReplaysSent false).
// confirmed marks the rows as held by the client (true for 51900/51902, false for match end, which 51902 will confirm).
// The caller holds the state lock.
func sendNewReplays(sess *lobby.Session, why string, confirmed bool) {
	all := recentReplays(sess)
	out := pruneReplays(sess, all)
	var add []replays.Entry
	for _, e := range all {
		if _, sent := sess.ReplaysSent[e.Match]; !sent || (confirmed && !sess.ReplaysSent[e.Match]) {
			add = append(add, e)
		}
	}
	if len(add) != 0 {
		out = append(out, rowsOf(sess, add, all, false, confirmed)...)
	}
	if len(out) != 0 {
		sendReplays(sess, fmt.Sprintf("%s, %d new", why, len(add)), out)
	}
}

// replayRefreshRequest answers 51900 with a row and record for every recent replay the connection has not had or has not
// had confirmed by an explicit refresh, and the saved list.
func replayRefreshRequest(sess *lobby.Session, _ jamcodec.Message) {
	if replayStore(sess.Server) != nil {
		sendNewReplays(sess, "51900", true)
	}
}

// replayStaleRequest answers 51902, which the client sends when it opens the tab after a match of its own: first a 51802
// for every row this connection holds (51902 put them in state 1, and the list shows nothing until each is filled again),
// then the saved list and complete rows+records for new entries and for match-end rows that were never confirmed by a tab
// refresh (which the client may have missed while still in the match).
func replayStaleRequest(sess *lobby.Session, _ jamcodec.Message) {
	if replayStore(sess.Server) == nil {
		return
	}
	var held []content.Msg
	for _, e := range recentReplays(sess) {
		if sess.ReplaysSent[e.Match] {
			held = append(held, replayMsg(replayRecord, content.Message{"+0x78": replayRecordOf(e)}))
		}
	}
	if len(held) > 0 {
		sendReplays(sess, fmt.Sprintf("51902, %d held record(s)", len(held)), held)
	}
	sendNewReplays(sess, "51902", true)
}

// --- the end of a match -------------------------------------------------------------------------------------------------

// GameReplaySaved files a match's finished recording in the replay store and gives its players their new row. The file is
// moved on a goroutine of its own, off the state lock, which it takes again to send the rows. A broken recording is logged
// and dropped, and so is one that no account played or that the server keeps no replays for. The caller holds the state lock.
func GameReplaySaved(s *lobby.Server, mm *matchmaker.Matchmaker, ev gamehost.ReplaySaved) {
	label := ev.Match.Label()
	store := replayStore(s)
	if ev.Broken || ev.File == "" {
		s.Log.Warnf("[replays] The recording of %s broke off while the match played: no replay", label)
		removeLater(s, ev.File)
		return
	}
	e := replays.Entry{Match: [2]uint64{uint64(ev.Match[0]), uint64(ev.Match[1])}, Card: ev.Card, Map: ev.Map, Mode: ev.Mode,
		Start: ev.Start.UTC(), Seconds: ev.Seconds, End: ev.Start.Add(time.Duration(ev.Seconds * float64(time.Second))).UTC(),
		Winner: ev.Winner}
	if e.Training() {
		removeLater(s, ev.File)
		return
	}
	e.Instance, e.FreeForAll = cardInstance(mm, ev.Card, ev.Mode)
	real := 0
	for _, p := range ev.Players {
		e.Players = append(e.Players, replays.Player{Account: p.Account, Name: p.Name, Team: p.Team, Hero: p.Hero, Bot: p.Bot})
		if !p.Bot && p.Account != 0 {
			real++
		}
	}
	if store == nil || real == 0 {
		s.Log.Infof("[replays] %s: no replay kept (%d players, replays on: %v)", label, real, store != nil)
		removeLater(s, ev.File)
		return
	}
	go tasks.Contain(s.Log, "filing a replay", func() {
		started := time.Now()
		stored, dropped, err := store.File(e, ev.File, s.Now())
		if err != nil {
			s.Log.Warnf("[replays] The replay of %s could not be kept: %v", label, err)
			return
		}
		count, bytes := store.Usage()
		s.Log.Infof("[replays] %s kept: %d bytes, %.0f s, %d players, %d dropped, filed in %s; %d replays, %d bytes in all",
			label, stored.Bytes, stored.Seconds, len(stored.Players), len(dropped), time.Since(started).Round(time.Millisecond),
			count, bytes)
		s.LockState()
		defer s.UnlockState()
		for _, p := range stored.Players {
			if p.Bot {
				continue
			}
			if sess := s.SessionOf(p.Account); sess != nil && sess.LoggedIn() {
				sendNewReplays(sess, "match end", false)
			}
		}
	})
}

// removeLater removes a recording the store does not take, off the state lock.
func removeLater(s *lobby.Server, file string) {
	if file == "" {
		return
	}
	go func() {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			s.Log.Warnf("[replays] Could not remove the recording %s: %v", file, err)
		}
	}()
}

// cardInstance is the client's InstanceType of a match of the card, and whether the card plays the mode free for all:
// Versus AI for a card with AI teams, Ranked for a competitive card, Unranked for Quick Play and the cards the matchmaker
// does not know (they play like Quick Play), Custom Game without a card, and Ruleset (INFERRED: an Arcade card is a ruleset)
// for the others.
func cardInstance(mm *matchmaker.Matchmaker, card, mode uint64) (int, bool) {
	if card == 0 {
		return instanceCustom, false
	}
	if mm == nil {
		return instanceUnranked, false
	}
	rules, ok := mm.Rules(card)
	if !ok {
		return instanceUnranked, false
	}
	ffa := slices.ContainsFunc(rules.Rulesets, func(r matchmaker.Ruleset) bool { return r.Mode == mode && r.FreeForAll })
	switch {
	case len(rules.AI) > 0:
		return instanceVersusAI, ffa
	case rules.Competitive:
		return lineup.Ranked, ffa
	case content.QueueMode(card, false, false) == catalog.ModeQuickPlay:
		return instanceUnranked, ffa
	}
	return instanceRuleset, ffa
}
