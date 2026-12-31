// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/progression"
	"openwatch/internal/testutil"
)

func TestDeathmatchStoresTheAuthoredWinnerAndRunnerUpSeparately(t *testing.T) {
	t.Parallel()
	const arcadeDeathmatch = 0x063000000000003B
	a, players := ffaBench(t, deathmatchMode, arcadeDeathmatch, 4, func(d *Deps) {
		d.Settings.Rules = map[int]expr.Value{dmLimitRule: 2}
	})
	first, second := players[2], players[1]
	a.m.combat.Kill(players[0], second)
	a.run(2)
	if dmScore(second) != 1 {
		t.Fatalf("runner-up score %d, want one point", dmScore(second))
	}
	for _, victim := range []*Player{second, players[3]} {
		a.m.combat.Kill(victim, first)
		a.run(1)
	}
	if got := dmScore(first); got != 2 || modeStage(a) != stageRoundEnd {
		t.Fatalf("score %d at stage %d, want the score-limit finish", got, modeStage(a))
	}
	results := a.m.Results()
	if a.m.Finished() || len(results) != 4 {
		t.Fatalf("match results before the end sequence: %d results, finished %v", len(results), a.m.Finished())
	}
	careerStats, err := catalog.LoadCareerStats(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	rules := progression.Rules{Career: content.NewCareerMessages(nil, nil, nil, nil, careerStats)}
	seen := map[uint64]bool{}
	for _, result := range results {
		if seen[result.Account] {
			t.Errorf("account %d got more than one result", result.Account)
		}
		seen[result.Account] = true
		want := accounts.Loss
		if result.Account == first.account {
			want = accounts.Win
		}
		if result.Outcome != int(want) || result.Team != 0 {
			t.Errorf("account %d got outcome %d, team %d, want %d and no team", result.Account, result.Outcome, result.Team, want)
		}
		const gamesWon, runnerUp, allWins = 0x0860000000000039, 0x0860000000000741, 0x0860000000000742
		var wins, places float64
		for _, hero := range result.Heroes {
			wins += hero.Totals[gamesWon]
			places += hero.Totals[runnerUp]
			if _, stored := hero.Totals[allWins]; stored {
				t.Error("stored the derived win total 0742")
			}
		}
		wantWins, wantPlaces := 0.0, 0.0
		if result.Account == first.account {
			wantWins = 1
		}
		if result.Account == second.account {
			wantPlaces = 1
		}
		if wins != wantWins || places != wantPlaces {
			t.Errorf("account %d has %g wins and %g runner-ups, want %g and %g", result.Account, wins, places, wantWins, wantPlaces)
		}
		profile := accounts.Default()
		outcome := rules.Apply(profile, progression.OfResult(result), progression.Context{Now: time.Unix(1_800_000_000, 0)})
		wantXP := accounts.XPCompleted + int(result.Played*accounts.XPPerKSeconds/1000)
		if want == accounts.Win {
			wantXP += accounts.XPWin + accounts.XPFirstWin
		}
		if !outcome.Filed || outcome.Category != 4 || !outcome.Paid || outcome.Gain != wantXP || outcome.FirstWin != (want == accounts.Win) {
			t.Errorf("account %d result did not file in Arcade or paid the wrong XP: filed %v category %d paid %v gain %d first win %v, want %d XP",
				result.Account, outcome.Filed, outcome.Category, outcome.Paid, outcome.Gain, outcome.FirstWin, wantXP)
		}
		line := rules.Career.Before(profile, arcadeDeathmatch, false, false)[strikeHero]
		if line[gamesWon] != wantWins || line[runnerUp] != wantPlaces {
			t.Errorf("account %d profile has %g wins and %g runner-ups, want %g and %g", result.Account, line[gamesWon], line[runnerUp], wantWins, wantPlaces)
		}
	}
}
