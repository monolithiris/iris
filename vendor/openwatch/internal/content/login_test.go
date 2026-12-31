// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
)

// Catches: a login message with other fields than the client's schema, which the client refuses; no end-to-end test covers them.
func TestEveryLoginMessageFitsItsSchema(t *testing.T) {
	f := newFixture(t)
	schemas, err := readSchemas()
	if err != nil {
		t.Fatal(err)
	}
	profiles := map[string]*accounts.Profile{"default": accounts.Default()}
	busy := accounts.Default()
	busy.LobbyHero, busy.UnlockAll, busy.Level, busy.Events = "Reaper", true, 2500, []string{"anniversary", "lunar"}
	busy.Challenge, busy.ChallengeWins, busy.ServerDate = "Tracer's Comic Challenge", 20, "2022-10-03"
	busy.UXStates = map[string]int{"4": 1, "0": 2}
	busy.EndorsementsGiven = []accounts.EndorsementGiven{
		{Account: 42, Match: gamehost.MatchID{100, 200}, Category: accounts.GUID(guidname.IdentifierEndorsementGoodTeammate), Time: 1700000000},
	}
	profiles["busy"] = busy
	for name, p := range profiles {
		for _, set := range LoginSets {
			messages, err := f.content.LoginMessages(p, identity, set)
			if err != nil {
				t.Fatal(err)
			}
			live, err := f.content.LiveMessages(p, identity)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range append(messages, live...) {
				if m.CRC == jamgroups.Endorsements && m.ID == 52005 {
					t.Fatalf("%s %s sends the unused endorsement summary", name, set)
				}
				body, err := schemas.Encode(m.CRC, m.ID, m.Value)
				if err != nil {
					t.Fatalf("%s %s %08X/%d: %v", name, set, m.CRC, m.ID, err)
				}
				back, err := schemas.Decode(m.CRC, m.ID, body, true)
				if err != nil {
					t.Fatalf("%s %s %08X/%d: %v", name, set, m.CRC, m.ID, err)
				}
				again, err := schemas.Encode(m.CRC, m.ID, back)
				if err != nil || string(again) != string(body) {
					t.Fatalf("%s %s %08X/%d does not write back the same", name, set, m.CRC, m.ID)
				}
			}
		}
	}
	for _, reward := range []Message{
		EndorsementRewards(false, nil),
		EndorsementRewards(true, []uint64{accounts.EndorsementRewardUnlock, accounts.EndorsementRewardUnlock}),
	} {
		body, err := schemas.Encode(jamgroups.Endorsements, 52007, reward)
		if err != nil {
			t.Fatalf("%08X/52007: %v", jamgroups.Endorsements, err)
		}
		back, err := schemas.Decode(jamgroups.Endorsements, 52007, body, true)
		if err != nil {
			t.Fatalf("%08X/52007 decode: %v", jamgroups.Endorsements, err)
		}
		again, err := schemas.Encode(jamgroups.Endorsements, 52007, back)
		if err != nil || string(again) != string(body) {
			t.Fatalf("%08X/52007 does not write back the same", jamgroups.Endorsements)
		}
	}
}
