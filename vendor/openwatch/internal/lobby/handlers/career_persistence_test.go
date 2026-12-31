// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
)

func TestCareerKeepsLegacyCountersAndRecordsNewAccuracyBests(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	s := f.h.Server
	const ana, soldier, moira = guidname.HeroAna, guidname.HeroSoldier76, guidname.HeroMoira
	const all = guidname.TypeHero | 0xFFFFFFFF
	const hits, missed = guidname.StatShotsHit, 0x08600000000005F2
	const scopedHits, scopedShots, scopedBest = 0x0860000000000216, 0x0860000000000217, 0x0860000000000378
	const unscopedHits, unscopedShots, unscopedBest = 0x0860000000000410, 0x086000000000040F, 0x0860000000000415
	const beamBest = 0x08600000000005B6
	const heroDamageBest, allDamageBest = 0x08600000000004BB, 0x08600000000004BA
	const old = `{
		"unlocks_reset_v2": true,
		"career": {"1": {
			"0x02E000000000013B": {
				"0x0860000000000031": 3, "0x08600000000005F2": 7,
				"0x0860000000000216": 2, "0x0860000000000217": 5, "0x0860000000000378": 1,
				"0x0860000000000410": 3, "0x086000000000040F": 10, "0x0860000000000415": 69,
				"0x08600000000001BB": 0.7, "0x08600000000004BB": 500
			},
			"0x02E00000000001A2": {"0x08600000000005B6": 27},
			"0x02E00000FFFFFFFF": {"0x08600000000004BA": 1000}
		}}
	}`
	path := filepath.Join(f.h.Dir, "profiles", "Beta.json")
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	account, err := f.h.Registry.Get("Beta")
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != old {
		t.Fatalf("changed the original file when loading it: %s (%v)", raw, err)
	}
	line := func(p *accounts.Profile, mode string, hero uint64) map[string]float64 {
		return p.Career[mode][guid.Format(hero)]
	}
	if before := line(account.Profile, "1", ana); before[guid.Format(scopedBest)] != 0 || before[guid.Format(unscopedBest)] != 0 {
		t.Errorf("the old raw hit counts are still served as best ratios: %v", before)
	}
	if before := line(account.Profile, "1", moira); before[guid.Format(beamBest)] != 0 {
		t.Errorf("the old beam count is still served as a best ratio: %v", before)
	}

	report := func(n int64, card uint64, ranked, ai bool, heroes ...gamehost.HeroResult) gamehost.Result {
		return gamehost.Result{Account: account.ID, Match: gamehost.MatchID{n, 777}, Card: card,
			Ranked: ranked, VersusAI: ai, NoXP: true, Heroes: heroes}
	}
	first := report(1, guidname.CardQuickPlay, false, false,
		gamehost.HeroResult{Hero: ana, Totals: map[uint64]float64{hits: 1, missed: 1, scopedHits: 1,
			scopedShots: 2, unscopedHits: 1, unscopedShots: 1},
			Bests: map[uint64]float64{scopedBest: 0.5, unscopedBest: 1, heroDamageBest: 400}},
		gamehost.HeroResult{Hero: moira, Bests: map[uint64]float64{beamBest: 0.625}},
		gamehost.HeroResult{Hero: soldier, Totals: map[uint64]float64{hits: 2, missed: 3},
			Bests: map[uint64]float64{heroDamageBest: 1800}},
		gamehost.HeroResult{Hero: all, Bests: map[uint64]float64{allDamageBest: 2200}})
	second := report(2, 0x063000000000006D, false, false,
		gamehost.HeroResult{Hero: ana, Totals: map[uint64]float64{hits: 4, missed: 14, scopedHits: 4,
			scopedShots: 6, unscopedHits: 3, unscopedShots: 12},
			Bests: map[uint64]float64{scopedBest: 2.0 / 3, unscopedBest: 0.25, heroDamageBest: 900}},
		gamehost.HeroResult{Hero: all, Bests: map[uint64]float64{allDamageBest: 900}})
	sample := gamehost.HeroResult{Hero: ana, Totals: map[uint64]float64{hits: 41}}
	season := s.Content.Ranked.Current()
	s.LockState()
	for _, result := range []gamehost.Result{first, first, second,
		report(3, unknownCard, false, false, sample),
		report(4, guidname.CardPlayVsAIAILevel1, false, true, sample),
		report(5, season.Card, true, false, sample),
		report(6, 0, false, false, sample)} {
		handlers.GameResult(s, result, s.Now())
	}
	s.UnlockState()
	p, err := accounts.LoadOrCreate(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		mode       string
		hero, stat uint64
		want       float64
	}{
		{"1", ana, hits, 8}, {"1", ana, missed, 22},
		{"1", ana, scopedHits, 7}, {"1", ana, scopedShots, 13}, {"1", ana, scopedBest, 2.0 / 3},
		{"1", ana, unscopedHits, 7}, {"1", ana, unscopedShots, 23}, {"1", ana, unscopedBest, 1}, {"1", moira, beamBest, 0.625},
		{"1", ana, guidname.StatWeaponAccuracyBest, 0.7}, {"1", ana, heroDamageBest, 900},
		{"1", soldier, hits, 2}, {"1", soldier, heroDamageBest, 1800}, {"1", all, allDamageBest, 2200},
		{"2", ana, hits, 41}, {"4", ana, hits, 41},
		{strconv.Itoa(season.Number<<16 | 3), ana, hits, 41}, {"0", ana, hits, 0},
	} {
		if got := line(p, w.mode, w.hero)[guid.Format(w.stat)]; got != w.want {
			t.Errorf("mode %s hero %#x stat %#x = %g, want %g", w.mode, w.hero, w.stat, got, w.want)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted struct {
		Legacy map[string]map[string]map[string]float64 `json:"career_legacy_best_ratios"`
	}
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	archived := persisted.Legacy["1"][guid.Format(ana)]
	if len(archived) != 2 || archived[guid.Format(scopedBest)] != 1 || archived[guid.Format(unscopedBest)] != 69 {
		t.Errorf("legacy bests changed on disk: %v", archived)
	}
	if archived := persisted.Legacy["1"][guid.Format(moira)]; archived[guid.Format(beamBest)] != 27 {
		t.Errorf("legacy beam best was not archived: %v", archived)
	}
}

func TestCareerKeepsRatiosFromEarlierMigration(t *testing.T) {
	const saved = `{
		"career_best_ratios_v2": true,
		"career": {"1": {"0x02E000000000013B": {"0x0860000000000378": 1, "0x08600000000005B6": 27}},
			"2": {"0x02E000000000013B": {"0x08600000000005B6": 1}}}
	}`
	var p accounts.Profile
	if err := json.Unmarshal([]byte(saved), &p); err != nil {
		t.Fatal(err)
	}
	const hero, scoped, beam = "0x02E000000000013B", "0x0860000000000378", "0x08600000000005B6"
	if p.Career["1"][hero][scoped] != 1 || p.Career["2"][hero][beam] != 1 {
		t.Fatalf("migration lost valid ratios: %v", p.Career)
	}
	if _, ok := p.Career["1"][hero][beam]; ok || p.CareerLegacyBestRatios["1"][hero][beam] != 27 {
		t.Fatalf("migration did not archive the invalid beam ratio: %v", p.CareerLegacyBestRatios)
	}
}
