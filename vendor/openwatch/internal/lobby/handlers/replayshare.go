// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"strings"

	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/replays"
)

// Share, Import, Pin and Unpin on the Replays tab (the client's facts are at the top of replays.go). The store's changes are
// made in memory, so these handlers touch no file under the state lock.

func registerReplayShare(s *lobby.Server) {
	r := s.Router
	r.Add(jamgroups.ReplaysOut, replayShareRow, replayShareRowRequest)
	r.Add(jamgroups.ReplaysOut, replayShare, replayShareRequest)
	r.Add(jamgroups.ReplaysOut, replayImport, replayImportRequest)
	r.Add(jamgroups.ReplaysOut, replayPin, replayPinRequest)
	r.Add(jamgroups.ReplaysOut, replayUnpin, replayUnpinRequest)
	r.Add(jamgroups.ReplaysOut, replaySetNote, replaySetNoteRequest)
	r.Add(jamgroups.ReplaysOut, replayReport, replayReportRequest)
}

// replayMatchAt is the match uuid of a request at key ({+0x0 lo, +0x8 hi}).
func replayMatchAt(value jamcodec.Message, key string) [2]uint64 {
	id := jamcodec.MessageAt(value, key)
	return [2]uint64{jamcodec.UintAt(id, "+0x0"), jamcodec.UintAt(id, "+0x8")}
}

func matchLabel(match [2]uint64) string { return fmt.Sprintf("%016X%016X", match[1], match[0]) }

// replayShareRequest answers SHARE, 51903 {uuid}, with 51805 {uuid, 0, code}, the row's record again with the code at
// R312 +0x110, then the code lists as PIN sends them; a replay the player did not play, or none, with 51805 {uuid, error, ""}.
// Seen in a run of the game (2026-11-12, two clients): with 51805 and the record alone the row showed no code badge, neither
// after the dialog nor after reopening the tab; the badge came with the lists a PIN sends (2026-11-08).
func replayShareRequest(sess *lobby.Session, value jamcodec.Message) {
	shareReplay(sess, replayMatchAt(value, "+0x78"), "51903")
}

// replayShareRowRequest answers 51901 {i32, i32, M96} like SHARE, the match being the M96 uuid. HYPOTHESIS: the requests and
// the answers that carry a status pair up by their key's type, which pairs 51901 with 51805; the client was never seen to send it.
func replayShareRowRequest(sess *lobby.Session, value jamcodec.Message) {
	shareReplay(sess, replayMatchAt(jamcodec.MessageAt(value, "+0x80"), "+0x0"), "51901")
}

func shareReplay(sess *lobby.Session, match [2]uint64, why string) {
	fail := func(err error) {
		sess.Logf("[<<<] Replays, %s share of %s refused: %v", why, matchLabel(match), err)
		sendReplays(sess, why+" refused", []content.Msg{replayMsg(replayCodeMade, content.Message{"+0x78": matchUUID(match),
			"+0x88": int32(replayFailed), "+0x90": ""})})
	}
	store := replayStore(sess.Server)
	if store == nil {
		fail(replays.ErrNoReplay)
		return
	}
	e, err := store.Share(match, sess.Account().ID, sess.Server.Now())
	if err != nil {
		fail(err)
		return
	}
	notes, imported, shared := codeLists(sess)
	sendReplays(sess, why+" code "+e.Code, append(append([]content.Msg{
		replayMsg(replayCodeMade, content.Message{"+0x78": matchUUID(match), "+0x88": int32(0), "+0x90": e.Code}),
		replayMsg(replayRecord, content.Message{"+0x78": replayRecordOf(e)}),
		notes,
	}, imported...), shared))
}

// replayLookupKeys are the bounds a session's code lookups count against: its account and its client's address.
// A loopback or unknown address is left out: every game of the server's own PC (`play`, a second instance) comes from it, and
// one account's unknown codes would block the others' imports.
func replayLookupKeys(sess *lobby.Session) []string {
	keys := []string{fmt.Sprintf("account:%X", sess.Account().ID)}
	if a := sess.Address(); a.IsValid() && !a.IsLoopback() && !a.IsUnspecified() {
		keys = append(keys, "address:"+a.String())
	}
	return keys
}

// replayImportRequest answers Import, 51904 {code}. A known code: 51806 {code as typed, 0, R248} then 51815 {code entry, R248},
// each carrying the code as the client sent it (the client folds a typed l to 1, and every code of the answer must be the one
// it waits on); the account may then view and pin the replay. An unknown code, or a lookup past the bound: 51806 {code,
// error} and 51814 {code, error}.
func replayImportRequest(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	typed := jamcodec.StringAt(value, "+0x78")
	code := replays.NormalCode(typed)
	notFound := func(why string) {
		sendReplays(sess, "51904 "+code+" "+why, []content.Msg{
			replayMsg(replayLookup, content.Message{"+0x78": typed, "+0xA0": int32(replayFailed)}),
			replayMsg(replayNotFound, content.Message{"+0x78": typed, "+0xA0": int32(replayFailed)}),
		})
	}
	store, lookups := replayStore(s), s.Replays.Lookups
	if store == nil {
		notFound("not found (no replays)")
		return
	}
	keys, now := replayLookupKeys(sess), s.Now()
	if lookups != nil {
		if why := lookups.Refused(keys, now); why != "" {
			sess.Warnf("[replays] A code lookup refused: %s", why)
			notFound("refused")
			return
		}
	}
	e, ok := store.Lookup(code)
	if !ok || len(code) != replays.CodeLength {
		if lookups != nil {
			if blocked := lookups.Missed(keys, now); len(blocked) > 0 {
				sess.Warnf("[replays] Code lookups blocked for an hour after %d unknown codes: %s", replays.MissesPerHour+1,
					strings.Join(blocked, ", "))
			}
		}
		notFound("not found")
		return
	}
	if e, err := store.Import(e.Match, sess.Account().ID); err == nil {
		e.Code = typed
		summary := replaySummary(e)
		sendReplays(sess, "51904 "+code+" found", []content.Msg{
			replayMsg(replayLookup, content.Message{"+0x78": typed, "+0xA0": int32(0), "+0xA8": summary}),
			replayMsg(replayCodeAdd, content.Message{"+0x78": replayCodeEntry(e), "+0xC0": summary}),
		})
		return
	}
	notFound("not found (dropped)")
}

// replayPinRequest answers PIN, 51905 {uuid}, with 51808 {uuid, 0, {uuid, expiry}, R312}, which adds the replay to the
// client's saved list, then the code lists again; a replay it may not pin with 51808 {uuid, error}.
func replayPinRequest(sess *lobby.Session, value jamcodec.Message) {
	match := replayMatchAt(value, "+0x78")
	store := replayStore(sess.Server)
	answer := content.Message{"+0x78": matchUUID(match), "+0x88": int32(replayFailed)}
	why := "51905 pin refused"
	if store != nil {
		account := sess.Account().ID
		if e, err := store.Pin(match, account, sess.Server.Now()); err != nil {
			sess.Logf("[<<<] Replays, pin of %s refused: %v", matchLabel(match), err)
		} else {
			answer["+0x88"] = int32(0)
			answer["+0x90"] = content.Message{"+0x0": matchUUID(match), "+0x10": unixOf(e.PinExpiry(account))}
			answer["+0xA8"] = replayRecordOf(e)
			if sess.ReplayPinsSent == nil {
				sess.ReplayPinsSent = map[[2]uint64]bool{}
			}
			sess.ReplayPinsSent[match] = true
			why = "51905 pinned " + matchLabel(match)
		}
	}
	notes, imported, shared := codeLists(sess)
	sendReplays(sess, why, append(append([]content.Msg{replayMsg(replayPinned, answer), notes}, imported...), shared))
}

// replayUnpinRequest answers UNPIN, 51906 {uuid} (also sent for an expired saved entry, or one that fails the Compatible
// check), with 51809 {uuid, 0}: the client drops the saved entry and keeps the row. The store forgets the pin; the replay
// itself stays while the retention rules keep it, as it belongs to every player of its match.
func replayUnpinRequest(sess *lobby.Session, value jamcodec.Message) {
	match := replayMatchAt(value, "+0x78")
	if store := replayStore(sess.Server); store != nil {
		if err := store.Unpin(match, sess.Account().ID); err != nil {
			sess.Logf("[<<<] Replays, unpin of %s: %v", matchLabel(match), err)
		}
	}
	delete(sess.ReplayPinsSent, match)
	sendReplays(sess, "51906 unpinned "+matchLabel(match), []content.Msg{replayMsg(replayUnpinned,
		content.Message{"+0x78": matchUUID(match), "+0x88": int32(0)})})
}

func replayNote(match [2]uint64, text string) content.Message {
	return content.Message{"+0x0": matchUUID(match), "+0x10": text}
}

// 51811 updates the replay note and completes the pending request by match ID.
func replaySetNoteRequest(sess *lobby.Session, value jamcodec.Message) {
	note := jamcodec.MessageAt(value, "+0x78")
	match := replayMatchAt(note, "+0x0")
	text := jamcodec.StringAt(note, "+0x10")
	status := int32(replayFailed)
	if store := replayStore(sess.Server); store != nil {
		switch store.SetNote(match, sess.Account().ID, text) {
		case nil:
			status = 0
		case replays.ErrFeedbackText, replays.ErrFeedbackClosed:
			status = 1
		}
	}
	if status != 0 {
		text = ""
	}
	sess.Send(jamgroups.Replays, replayNoteSet, content.Message{"+0x78": replayNote(match, text), "+0xB0": status})
}

// 51819 opens the report confirmation dialog on the client.
func replayReportRequest(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	store := replayStore(s)
	if store == nil {
		return
	}
	typed := strings.TrimSpace(jamcodec.StringAt(value, "+0x78"))
	if len(typed) != replays.CodeLength {
		return
	}
	lookups := s.Replays.Lookups
	keys, now := replayLookupKeys(sess), s.Now()
	if lookups != nil && lookups.Refused(keys, now) != "" {
		return
	}
	err := store.ReportLink(typed, sess.Account().ID, jamcodec.StringAt(value, "+0xA0"), now)
	if err != nil {
		if err == replays.ErrNoReplay && lookups != nil {
			lookups.Missed(keys, now)
		}
		return
	}
	sess.Send(jamgroups.Replays, replayReported, content.Message{"+0x78": typed, "+0xA0": uint8(0)})
}
