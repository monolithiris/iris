// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"encoding/json"
	"math"
	"testing"

	"openwatch/internal/gamehost"
)

// Catches: a profile saved before endorsement scores were kept loading at score 0 (level 0) or failing on its old key.
func TestAnOldProfileLoadsWithTheBaseEndorsementScore(t *testing.T) {
	var p Profile
	if err := json.Unmarshal([]byte(`{"player_name": "Old", "endorsement_level": 1}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.EndorsementScore != EndorsementBaseScore || p.EndorsementLevel() != 1 || len(p.EndorsedCounts()) != 0 {
		t.Fatalf("score %v, level %d, counts %v", p.EndorsementScore, p.EndorsementLevel(), p.EndorsedCounts())
	}
}

func TestLegacyEndorsementScoresLoadAtLevelOneWithoutLosingProgress(t *testing.T) {
	var p Profile
	if err := json.Unmarshal([]byte(`{
		"level": 74, "experience": 4567, "endorsement_score": 0, "last_online": 1700000001,
		"endorsed": {"0x01C0000000001532": 2}, "endorsements_given": [{"account": 25, "time": 1700000003}],
		"endorsement_matches": 7, "last_endorsement_reward": 1700000004,
		"comp_ban_season": 30, "comp_suspended": 1700000005
	}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.EndorsementLevel() != 1 || p.EndorsementScore != 15 {
		t.Errorf("got level %d and score %v, want level 1 and score 15", p.EndorsementLevel(), p.EndorsementScore)
	}
	if p.Level != 74 || p.Experience != 4567 || p.LastOnline != 1700000001 {
		t.Error("loading the profile changed its account progress or last-online time")
	}
	if last, ok := p.LastEndorsed(25); !ok || last != 1700000003 ||
		p.Endorsed["0x01C0000000001532"] != 2 || p.EndorsementMatches != 7 || p.LastEndorsementReward != 1700000004 {
		t.Error("loading the profile changed its endorsement history")
	}
	if p.CompBanSeason != 30 || p.CompSuspended != 1700000005 {
		t.Error("loading the profile changed its competitive sanctions")
	}
}

func TestEndorsementLevelsFromTwoToFiveKeepTheirSavedScores(t *testing.T) {
	for i, score := range []float64{40, 100, 180, 300} {
		level := i + 2
		p := Default()
		p.EndorsementScore = score
		loaded := p.Clone()
		if loaded.EndorsementScore != score || loaded.EndorsementLevel() != level {
			t.Errorf("loaded score %v, level %d, want %v, level %d", loaded.EndorsementScore, loaded.EndorsementLevel(), score, level)
		}
	}
}

func TestEndorsementMatchDecayAtTheLevelBoundary(t *testing.T) {
	p := New()
	for range 25 {
		p.ReceiveEndorsement(0x0D80000000003946)
	}
	p.RecordMatch(false) // 40 - 0.2 = 39.8
	p.RecordMatch(true)  // 39.8 - 1.6 = 38.2
	for range 2 {
		p.ReceiveEndorsement(0x0D80000000003946)
	}
	p.RecordMatch(false) // 40.2 - 0.2 = 40
	if p.EndorsementScore != 40 || p.EndorsementLevel() != 2 {
		t.Fatalf("got score %v, level %d, want score 40, level 2", p.EndorsementScore, p.EndorsementLevel())
	}
}

func TestSavedEndorsementScoreNearLevelTwo(t *testing.T) {
	for _, tt := range []struct {
		input string
		score float64
		level int
	}{
		{"39.99999999999999", 40, 2},
		{"39.96", 39.96, 1},
	} {
		t.Run(tt.input, func(t *testing.T) {
			var p Profile
			if err := json.Unmarshal([]byte(`{"endorsement_score": `+tt.input+`}`), &p); err != nil {
				t.Fatal(err)
			}
			if p.EndorsementScore != tt.score || p.EndorsementLevel() != tt.level {
				t.Fatalf("got score %v, level %d, want score %v, level %d", p.EndorsementScore, p.EndorsementLevel(), tt.score, tt.level)
			}
		})
	}
}

func TestAZeroValueProfileHasEndorsementLevelOne(t *testing.T) {
	var p Profile
	if level := p.EndorsementLevel(); level != 1 {
		t.Fatalf("got level %d, want 1", level)
	}
}

func TestAPlayerWithNoEndorsementsRemainsAtLevelOne(t *testing.T) {
	p := New()
	for range 20 {
		p.RecordMatch(false)
		if p.EndorsementScore != 15 || p.EndorsementLevel() != 1 {
			t.Fatalf("after %d matches, score %v and level %d", p.EndorsementMatches, p.EndorsementScore, p.EndorsementLevel())
		}
	}
	if p.EndorsementMatches != 20 {
		t.Fatalf("got %d completed matches, want 20", p.EndorsementMatches)
	}
}

func TestEndorsementHistoryRetainsCooldownsAfterSixtyFourGifts(t *testing.T) {
	p := Default()
	const start = 1_700_000_000
	closed := func(gamehost.MatchID) bool { return false }
	for i := 1; i <= 70; i++ {
		p.GiveEndorsement(EndorsementGiven{
			Account: uint64(i), Match: gamehost.MatchID{int64(i), 0}, Time: start + int64(i-1)*120,
		}, closed)
	}
	if last, ok := p.LastEndorsed(1); !ok || last != start {
		t.Fatalf("the first gift's cooldown was lost: time %d, found %v", last, ok)
	}
}

func TestEndorsementHistoryDropsExpiredCooldownsAfterTheMatchCloses(t *testing.T) {
	p := Default()
	const start = 1_700_000_000
	closed := func(gamehost.MatchID) bool { return false }
	p.GiveEndorsement(EndorsementGiven{Account: 1, Match: gamehost.MatchID{1, 0}, Time: start}, closed)
	p.GiveEndorsement(EndorsementGiven{Account: 2, Match: gamehost.MatchID{2, 0}, Time: start + 43200}, closed)

	if len(p.EndorsementsGiven) != 1 || p.EndorsementsGiven[0].Account != 2 {
		t.Fatalf("got retained gifts %v, want only the new gift", p.EndorsementsGiven)
	}
}

func TestEndorsementHistoryKeepsAnOpenMatchAfterTheCooldownEnds(t *testing.T) {
	p := Default()
	const start = 1_700_000_000
	match := gamehost.MatchID{1, 0}
	open := func(m gamehost.MatchID) bool { return m == match }
	p.GiveEndorsement(EndorsementGiven{Account: 1, Match: match, Time: start}, open)
	p.GiveEndorsement(EndorsementGiven{Account: 2, Match: gamehost.MatchID{2, 0}, Time: start + 43200}, open)

	if p.GivenInMatch(match) != 1 || !p.HasEndorsedInMatch(1, match) || p.HasEndorsedInMatch(2, match) {
		t.Fatalf("the open match's count or recipients changed: %v", p.EndorsementsGiven)
	}
}

// Catches: a queue match left early not taking its level's leaver penalty with the match's change (0CA/0x168 m_levels.1:
// -0.1 a match, 1.5 for leaving), or dropping below the floor.
func TestALeftMatchTakesTheLeaverPenalty(t *testing.T) {
	p := Default()
	p.EndorsementScore = 17.5
	p.RecordMatch(true)
	if math.Abs(p.EndorsementScore-15.9) > 1e-9 {
		t.Fatalf("score %v after a leave above the floor, want 15.9", p.EndorsementScore)
	}
	p.RecordMatch(true)
	if p.EndorsementScore != 15 || p.EndorsementLevel() != 1 {
		t.Fatalf("score %v, level %d", p.EndorsementScore, p.EndorsementLevel())
	}
}

// Catches: competitive matches not applying m_competitiveDecayRate / m_competitiveLeaverPenalty (0CA/0x168), or a
// left match wrongly incrementing EndorsementMatches toward streak rewards.
func TestACompetitiveMatchUsesCompetitiveRates(t *testing.T) {
	p := Default()
	p.RecordMatchMode(true, true) // level 1: -0.1 - 5.0
	if p.EndorsementScore != 15 || p.EndorsementLevel() != 1 || p.EndorsementMatches != 0 {
		t.Fatalf("score %v, level %d, matches %d", p.EndorsementScore, p.EndorsementLevel(), p.EndorsementMatches)
	}
	p.EndorsementScore = 100 // level 3: comp decay -0.4, comp leaver -15
	p.RecordMatchMode(false, true)
	if math.Abs(p.EndorsementScore-99.6) > 1e-9 || p.EndorsementLevel() != 2 || p.EndorsementMatches != 1 {
		t.Fatalf("after win: score %v, level %d, matches %d", p.EndorsementScore, p.EndorsementLevel(), p.EndorsementMatches)
	}
	p.EndorsementScore = 100
	p.RecordMatchMode(true, true)
	if math.Abs(p.EndorsementScore-84.6) > 1e-9 || p.EndorsementLevel() != 2 || p.EndorsementMatches != 1 {
		t.Fatalf("after comp leave: score %v, level %d, matches %d", p.EndorsementScore, p.EndorsementLevel(), p.EndorsementMatches)
	}
}

// Catches: endorsement streak rewards not enforcing 0CA/0x168 thresholds (level >= 2, m_minNumGamesPlayed = 10,
// interval = 336 h) or granting the wrong count of 0250000000001B09 unlocks / standard boxes.
func TestPeriodicEndorsementStreakRewards(t *testing.T) {
	now := int64(1_700_000_000)
	p := Default()
	for range EndorsementStreakMinGames {
		p.RecordMatch(false)
	}
	if boxes, unlocks := p.ClaimEndorsementReward(now); len(boxes) != 0 || len(unlocks) != 0 {
		t.Fatalf("level < 2 rewarded: boxes=%d unlocks=%d", len(boxes), len(unlocks))
	}

	p.EndorsementScore = EndorsementScoreOf(2)
	p.EndorsementMatches = EndorsementStreakMinGames - 1
	if boxes, unlocks := p.ClaimEndorsementReward(now); len(boxes) != 0 || len(unlocks) != 0 {
		t.Fatalf("below 10 matches rewarded: boxes=%d unlocks=%d", len(boxes), len(unlocks))
	}

	p.EndorsementMatches = EndorsementStreakMinGames
	boxes, unlocks := p.ClaimEndorsementReward(now)
	if len(boxes) != 1 || boxes[0].Type != 0 || len(unlocks) != 1 || unlocks[0] != EndorsementRewardUnlock {
		t.Fatalf("level 2 reward: boxes=%+v unlocks=%X", boxes, unlocks)
	}
	if p.EndorsementMatches != 0 || p.LastEndorsementReward != now {
		t.Fatalf("matches=%d lastReward=%d", p.EndorsementMatches, p.LastEndorsementReward)
	}

	p.EndorsementScore = EndorsementScoreOf(4)
	p.EndorsementMatches = EndorsementStreakMinGames
	if b, u := p.ClaimEndorsementReward(now + EndorsementStreakInterval - 1); len(b) != 0 || len(u) != 0 {
		t.Fatalf("before interval elapsed rewarded: boxes=%d unlocks=%d", len(b), len(u))
	}
	boxes, unlocks = p.ClaimEndorsementReward(now + EndorsementStreakInterval)
	if len(boxes) != 3 || len(unlocks) != 3 {
		t.Fatalf("level 4 reward: boxes=%d unlocks=%d", len(boxes), len(unlocks))
	}
}
