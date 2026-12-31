// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
)

func TestAnEndorsementRefreshesTheRecentPeerBadges(t *testing.T) {
	f, _ := newReplayFixture(t)
	giver, target, priorPeer := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	const icon = 0x0250000000000865
	const hero = 0x02E0000000000002
	f.h.Server.LockState()
	target.account.Profile.Level = 42
	target.account.Profile.IconGUID = icon
	target.account.Profile.EndorsementScore = accounts.EndorsementScoreOf(2) - 0.25
	f.h.Server.UnlockState()

	finish := func(match gamehost.MatchID, end time.Time, viewer *player) {
		playedAt(f, match, 180, end, viewer, target)
		file := filepath.Join(t.TempDir(), "match.reel")
		if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
			t.Fatal(err)
		}
		f.h.Server.LockState()
		handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{
			Match: match, Card: guidname.CardQuickPlay, Map: guidname.MapHanamura, Mode: guidname.ModeAssault,
			Start: end.Add(-180 * time.Second), Seconds: 180, Winner: 1, File: file, Players: []gamehost.ReplayPlayer{
				{Account: viewer.account.ID, Name: viewer.account.Name, Team: 1},
				{Account: target.account.ID, Name: target.account.Name, Team: 1, Hero: hero},
				{Name: "AI", Team: 2, Hero: hero, Bot: true},
			},
		})
		f.h.Server.UnlockState()
	}
	badgeFromRow := func(c *player, match gamehost.MatchID) jamcodec.Message {
		row := c.Expect(jamgroups.Replays, 51800).Value
		summary := jamcodec.MessageAt(row, "+0x78")
		if uuidOf(jamcodec.MessageAt(summary, "+0x0")) != match || !jamcodec.BoolAt(summary, "+0x58") || !jamcodec.BoolAt(row, "+0xF0") {
			t.Fatalf("%s received an ineligible or different row: %v", c.account.Name, row)
		}
		players := jamcodec.ListAt(row, "+0xD8")
		peer, bot := players[1].(jamcodec.Message), players[2].(jamcodec.Message)
		card := jamcodec.MessageAt(peer, "+0x0")
		if uuidOf(jamcodec.MessageAt(card, "+0x0")) != uuidOf(id16(target.account)) || jamcodec.UintAt(card, "+0x20") != icon ||
			jamcodec.UintAt(card, "+0x28") == 0 || jamcodec.UintAt(card, "+0x38") != 42 || jamcodec.UintAt(peer, "+0xB8") != hero {
			t.Fatalf("%s's player card or hero is missing: %v", c.account.Name, peer)
		}
		if jamcodec.UintAt(bot, "+0xB8") != hero || jamcodec.UintAt(jamcodec.MessageAt(bot, "+0x68"), "+0x18") != 0 {
			t.Fatalf("the AI row must carry its hero and no account badge: %v", bot)
		}
		return jamcodec.MessageAt(peer, "+0x68")
	}

	prior, latest := gamehost.MatchID{1, 2}, gamehost.MatchID{3, 4}
	now := f.h.Server.Now()
	finish(prior, now.Add(-time.Minute), priorPeer)
	if got := jamcodec.UintAt(badgeFromRow(priorPeer, prior), "+0x18"); got != 1 {
		t.Fatalf("earlier match badge = %d, want 1", got)
	}
	finish(latest, now, giver)
	if got := jamcodec.UintAt(badgeFromRow(giver, latest), "+0x18"); got != 1 {
		t.Fatalf("latest match badge = %d, want 1", got)
	}

	if !endorseOf(giver, target, latest, guidname.IdentifierEndorsementGoodTeammate) {
		t.Fatal("the endorsement was refused")
	}
	if got := jamcodec.UintAt(target.Expect(jamgroups.Endorsements, 52004).Value, "+0x78"); got != 2 {
		t.Fatalf("the recipient level notification = %d, want 2", got)
	}
	record := jamcodec.MessageAt(target.Expect(jamgroups.Endorsements, 52002).Value, "+0x88")
	if got := jamcodec.UintAt(record, "+0x18"); got != 2 {
		t.Fatalf("the recipient endorsement record level = %d, want 2", got)
	}
	for _, c := range []struct {
		player *player
		match  gamehost.MatchID
	}{{giver, latest}, {priorPeer, prior}} {
		if badge := badgeFromRow(c.player, c.match); !reflect.DeepEqual(badge, record) {
			t.Errorf("%s sees badge %v, want the recipient's current record %v", c.player.account.Name, badge, record)
		}
	}
	if !endorseOf(priorPeer, target, prior, guidname.IdentifierEndorsementShotCaller) {
		t.Fatal("the second endorsement was refused")
	}
	record = jamcodec.MessageAt(target.Expect(jamgroups.Endorsements, 52002).Value, "+0x88")
	if got := jamcodec.UintAt(record, "+0x18"); got != 2 {
		t.Fatalf("the second endorsement changed the level to %d", got)
	}
	if badge := badgeFromRow(giver, latest); !reflect.DeepEqual(badge, record) {
		t.Errorf("the other player sees stale category counts %v, want %v", badge, record)
	}
}
