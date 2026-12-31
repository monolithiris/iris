// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"reflect"
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/matchmaker"
)

func TestAnEndorsementRequestIsAcknowledgedAndAppliedOnlyOnce(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	sender, target := f.login("Alpha"), f.login("Bravo")
	target.Flush()
	match := gamehost.MatchID{101, 202}
	played(f, match, 300, sender, target)
	const category = guidname.IdentifierEndorsementGoodTeammate
	at := f.h.Server.Now().Unix()

	for i, requestedCategory := range []uint64{category, category, guidname.IdentifierEndorsementSportsmanship} {
		sender.Send(jamgroups.EndorsementsOut, 52100, jamcodec.Message{
			"+0x78": id16(target.account), "+0x88": jamcodec.ID16(0), "+0x98": 1,
			"+0xA0": jamcodec.ID16Hi(uint64(match[0]), uint64(match[1])), "+0xB0": requestedCategory, "+0xB8": false,
		})
		answer := sender.Expect(jamgroups.Endorsements, 52000).Value
		if uuidOf(jamcodec.MessageAt(answer, "+0x78")) != uuidOf(id16(target.account)) ||
			jamcodec.UintAt(answer, "+0x88") != 1 || uuidOf(jamcodec.MessageAt(answer, "+0x90")) != match ||
			jamcodec.UintAt(answer, "+0xA0") != requestedCategory || jamcodec.IntAt(answer, "+0xA8") != at ||
			jamcodec.BoolAt(answer, "+0xB0") != (i == 0) {
			t.Errorf("52100 request %d received 52000 %+v", i+1, answer)
		}
	}

	received := target.Flush()
	records := messagesOf(received, jamgroups.Endorsements, 52002)
	notices := messagesOf(received, jamgroups.Endorsements, 52003)
	if len(records) != 1 || len(notices) != 1 {
		t.Fatalf("got %d recipient records and %d notices, want one of each", len(records), len(notices))
	}
	if uuidOf(jamcodec.MessageAt(notices[0], "+0x78")) != uuidOf(id16(sender.account)) || jamcodec.UintAt(notices[0], "+0x88") != category {
		t.Errorf("52003 names the wrong sender or category: %v", notices[0])
	}
	const wantScore = 16.0
	endorsement := jamcodec.MessageAt(records[0], "+0x88")
	if uuidOf(jamcodec.MessageAt(records[0], "+0x78")) != uuidOf(id16(target.account)) ||
		jamcodec.UintAt(endorsement, "+0x18") != 1 || jamcodec.FloatAt(records[0], "+0xAC") != wantScore {
		t.Errorf("52002 has the wrong recipient, endorsement level, or score: %v", records[0])
	}
	counts := jamcodec.ListAt(endorsement, "+0x0")
	if len(counts) != 1 || jamcodec.UintAt(counts[0].(jamcodec.Message), "+0x0") != category ||
		jamcodec.UintAt(counts[0].(jamcodec.Message), "+0x8") != 1 {
		t.Errorf("52002 endorsement counts = %v, want one in category %#x", counts, category)
	}
	target.Send(jamgroups.SocialOut, 22206, jamcodec.Message{"+0x78": jamcodec.ID16(50), "+0x88": id16(target.account)})
	profile := jamcodec.MessageAt(target.Expect(jamgroups.Lobby, 20807).Value, "+0x90")
	if badge := jamcodec.MessageAt(profile, "+0xE0"); !reflect.DeepEqual(badge, endorsement) {
		t.Errorf("career profile endorsement = %v, want %v from 52002", badge, endorsement)
	}

	savedSender, err := accounts.LoadOrCreate(sender.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantGiven := []accounts.EndorsementGiven{{Account: target.account.ID, Match: match, Category: accounts.GUID(category), Time: at}}
	if !slices.Equal(savedSender.EndorsementsGiven, wantGiven) {
		t.Errorf("saved sender history = %+v, want %+v", savedSender.EndorsementsGiven, wantGiven)
	}
	savedTarget, err := accounts.LoadOrCreate(target.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantReceived := []accounts.EndorsedCount{{Category: category, Count: 1}}
	if got := savedTarget.EndorsedCounts(); !slices.Equal(got, wantReceived) || savedTarget.EndorsementScore != wantScore {
		t.Errorf("saved recipient counts and score = %+v, %v, want %+v, %v", got, savedTarget.EndorsementScore, wantReceived, wantScore)
	}
}
