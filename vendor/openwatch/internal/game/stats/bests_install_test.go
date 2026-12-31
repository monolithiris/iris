// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stats"
	"openwatch/internal/guid"
	"openwatch/internal/paths"
)

// The stored bests the career's lists name (data/lobby_career_stats_174.json "heroes": the heroes', the all-heroes and the roles')
// have their totals in the install (graph.Store.BestOf), the hero ability bests of event 67 among them. MEASURED (build 104319):
// 185 bests of update 1, 139 paired (106 of event 67); the 46 left have no total to pair: the 8 ratio bests (operator 1, Weapon
// Accuracy - Best in Game 0x...1BB and its kin, the record makes 0x...1BB from its shots), the 31 bests of one run (an arcade's
// score, Multikill - Best), Kill Streak - Best 0x...223 and 0x...497, Most Score within one Life 0x...28, Total and Gold Medals
// Earned 0x...37C and 0x...37D (all four kept from their own events, 1, 15, 51, 37), Melee Kills - Most in Game 0x...277 (two alike
// totals) and Turret Damage Done - Most in Game 0x...654 (its total is named Turret Damage).
func TestTheHeroListsBestsHaveTheirTotals(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	for best, total := range map[uint64]uint64{
		0x0860000000000235: 0x0860000000000236, // Helix Rocket Kills - Most in Game, Helix Rocket Kills
		0x086000000000036B: 0x086000000000002D, // Solo Kills - Most in Game (event 0), Solo Kills (event 2)
		0x0860000000000022: 0x086000000000001F, // Eliminations - Most in Life, Eliminations
	} {
		if got, ok := store.BestOf(best); !ok || got != total {
			t.Errorf("%#x is the best of %#x %v, want %#x", best, got, ok, total)
		}
	}
	data, err := paths.FindData()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(data, "lobby_career_stats_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	var lists struct {
		Heroes map[string][]string `json:"heroes"`
	}
	if err := json.Unmarshal(raw, &lists); err != nil {
		t.Fatal(err)
	}
	var bests, unpaired []uint64
	for _, list := range lists.Heroes {
		for _, text := range list {
			stat, _ := strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
			if update, _, ok := store.StatKind(stat); !ok || update != 1 || slices.Contains(bests, stat) {
				continue
			}
			bests = append(bests, stat)
			if _, ok := store.BestOf(stat); !ok {
				unpaired = append(unpaired, stat)
			}
		}
	}
	slices.Sort(unpaired)
	want := []uint64{0x0860000000000028, 0x08600000000001BB, 0x0860000000000223, 0x0860000000000277, 0x0860000000000346,
		0x0860000000000348, 0x0860000000000377, 0x0860000000000378, 0x0860000000000379, 0x086000000000037A, 0x086000000000037C,
		0x086000000000037D, 0x0860000000000415, 0x0860000000000437, 0x0860000000000497, 0x086000000000049C, 0x08600000000004AA,
		0x0860000000000581, 0x08600000000005B6, 0x0860000000000613, 0x0860000000000614, 0x0860000000000654, 0x0860000000000675,
		0x0860000000000676, 0x0860000000000687, 0x0860000000000688, 0x0860000000000696, 0x08600000000006E4, 0x08600000000006E5,
		0x08600000000006F2, 0x08600000000006F3, 0x08600000000006F4, 0x08600000000006F5, 0x08600000000006F6, 0x08600000000006F7,
		0x086000000000071C, 0x086000000000071D, 0x086000000000071E, 0x086000000000071F, 0x0860000000000720, 0x0860000000000721,
		0x0860000000000722, 0x0860000000000723, 0x086000000000072F, 0x0860000000000731, 0x0860000000000733}
	slices.Sort(want)
	t.Logf("%d bests, %d paired, unpaired %#x", len(bests), len(bests)-len(unpaired), unpaired)
	if !slices.Equal(unpaired, want) {
		t.Errorf("unpaired %#x, want %#x", unpaired, want)
	}
	// A graph's TrackStat of Helix Rocket Kills and its best (one node names both) gives the best the match's sum once.
	r := stats.NewRecordOf(stats.NewTable(store))
	r.PlayAs(0x02E0000000000002)
	for _, n := range []float64{2, 1} {
		r.Add(0x0860000000000236, n)
		r.Add(0x0860000000000235, n)
	}
	if got := r.OfHero(0x02E0000000000002).Value(0x0860000000000235); got != 3 {
		t.Errorf("Helix Rocket Kills - Most in Game %v, want 3", got)
	}
}

// The install's stored stats have their update type and time frame (STUStat m_updateType, m_timeframe), the career's split of
// a result into totals and bests: Time Played 0x...21 a lifetime sum, Eliminations - Most in Life 0x...22 the highest of one
// life, Weapon Accuracy - Best in Game 0x...1BB the highest of one game. MEASURED (tools/statdump, build 104319).
func TestTheInstallsStoredStatsHaveTheirTimeFrame(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	for _, w := range []struct {
		stat          uint64
		update, frame int
	}{{guidname.StatTimePlayed, 0, 3}, {guidname.StatEliminationsMostInLife, 1, 1}, {guidname.StatWeaponAccuracyBest, 1, 2}} {
		if update, frame, ok := store.StatKind(w.stat); !ok || update != w.update || frame != w.frame {
			t.Errorf("stat %#x: update %d frame %d %v, want %d %d", w.stat, update, frame, ok, w.update, w.frame)
		}
	}
}

func TestTheInstallPairsTheBestsWithTheirCareerRatios(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	ratios := store.StatRatioBests()
	for _, pair := range [][2]uint64{
		{0x08600000000001BB, 0x086000000000002F}, // weapon
		{0x0860000000000377, 0x086000000000020B}, // hook
		{0x0860000000000378, 0x0860000000000218}, // scoped
		{0x0860000000000379, 0x0860000000000231}, // energy
		{0x086000000000037A, 0},                  // the teleporter graphs supply both operands
		{0x0860000000000415, 0x0860000000000411}, // unscoped
		{0x08600000000005B6, 0x08600000000005B5}, // secondary beam
		{0x0860000000000696, 0x0860000000000695}, // healing accuracy
	} {
		if got, ok := ratios[pair[0]]; !ok || got != pair[1] {
			t.Errorf("%X lists %X (present %v), want %X", pair[0], got, ok, pair[1])
		}
	}
}

func TestLegacyCareerArchivesAuthoredRatioBests(t *testing.T) {
	t.Parallel()
	const hero = "0x02E00000FFFFFFFF"
	rawLine := map[string]float64{}
	for best := range gamedatatest.Graphs(t).StatRatioBests() {
		rawLine[guid.Format(best)] = 1
	}
	raw, err := json.Marshal(map[string]any{"career": map[string]any{"1": map[string]any{hero: rawLine}}})
	if err != nil {
		t.Fatal(err)
	}
	var p accounts.Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	for best := range rawLine {
		// Weapon accuracy was already saved as hits over shots by the match.
		archived := best != guid.Format(guidname.StatWeaponAccuracyBest)
		if _, ok := p.CareerLegacyBestRatios["1"][hero][best]; ok != archived {
			t.Errorf("legacy ratio best %s archived = %t, want %t", best, ok, archived)
		}
	}
}
