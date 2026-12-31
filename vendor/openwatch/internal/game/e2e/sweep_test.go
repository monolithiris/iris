// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// The sweep: every mode a queue card hosts on every map that card allows it on (the game data's mode and map lists, as the
// matchmaker reads them: game_queues_174.json), each played by the e2e script (play) with headless servertest games and judged
// by the e2e rules plus the stock checks the e2e run does not make: stockcheck.Placeables (a placeable create's index is one of
// the map's entity records), stockcheck.CheckWorldSetup, the
// known 003 definitions of the stock create reader, statescript.ParentRule in the server log and
// match_running (no game over the mode graph ordered while the script played: Junkenstein's 14.6 s loss was such a one).
//
// It runs only with OPENWATCH_SWEEP=1 (it is long: one full match per cell). OPENWATCH_SWEEP_ONLY keeps the cells whose name
// holds the text (or any of "a|b|..."), OPENWATCH_SWEEP_SHARD=i/n every n-th cell from i, OPENWATCH_SWEEP_SLOTS the matches at once (default 3:
// memory), OPENWATCH_SWEEP_OUT the matrix's directory (modes.csv, matrix_summary.txt, summary.txt and a report per cell), OPENWATCH_SWEEP_LIST=1 only
// lists the cells. The cells' failures do not fail the test (the matrix is the result) unless OPENWATCH_SWEEP_STRICT=1.

// sweepCell is one mode on one map; why says why the server does not host it (no run).
type sweepCell struct {
	hosted
	mode, mapName string
	why           string
}

func sweepCells(t *testing.T, s setup) []sweepCell {
	t.Helper()
	rules, err := matchmaker.LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	cards := slices.Sorted(func(yield func(uint64) bool) {
		for c := range rules {
			if !yield(c) {
				return
			}
		}
	})
	seen := map[[2]uint64]bool{}
	var out []sweepCell
	for _, card := range cards {
		for _, rs := range rules[card].Rulesets {
			for _, item := range rules[card].Maps {
				if len(item.Modes) > 0 && !slices.Contains(item.Modes, rs.Mode) {
					continue
				}
				key := [2]uint64{rs.Mode, item.Map}
				if seen[key] {
					continue
				}
				seen[key] = true
				name, _ := s.deps.Maps.Name(item.Map)
				if name == "" {
					name = fmt.Sprintf("%016X", item.Map)
				}
				g, ok := s.deps.Maps.Find(item.Map, rs.Mode, rs.ModeName, rs.FreeForAll, rs.TeamSizes)
				c := sweepCell{mode: rs.ModeName, mapName: name}
				if !ok {
					why := s.deps.Maps.WhyNotHosted(rs.Mode, rs.ModeName, rs.FreeForAll, rs.TeamSizes)
					switch {
					case why != "":
					case !s.deps.Maps.Known(item.Map):
						why = "the client's map list has not the map"
					case !slices.Contains(s.deps.Maps.Modes(item.Map), rs.Mode):
						why = "the client's map list does not play the map in the mode (m_modes)"
					default:
						why = "the install lacks the map, or it has no spawn points for the mode"
					}
					c.why = "not hosted: " + why
					c.spec = gamehost.MapSpec{MapGUID: item.Map, ModeGUID: rs.Mode}
				} else {
					c.spec = gamehost.MapSpec{MapGUID: g.MapGUID, ModeGUID: g.ModeGUID, ModeName: g.ModeName, FreeForAll: g.FreeForAll, TeamSizes: g.TeamSizes}
					c.mode, c.mapName = g.ModeName, g.Name
				}
				c.name = fmt.Sprintf("%s on %s", c.mode, c.mapName)
				out = append(out, c)
			}
		}
	}
	names := map[string]int{}
	for _, c := range out {
		names[c.name]++
	}
	for i, c := range out {
		if names[c.name] > 1 { // two modes of one name on a map (Junkenstein's Revenge 002A and 0021...)
			out[i].name = fmt.Sprintf("%s (mode %04X)", c.name, c.spec.ModeGUID&0xFFFF)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func TestSweepModes(t *testing.T) {
	if os.Getenv("OPENWATCH_SWEEP") == "" {
		t.Skip("the sweep runs with OPENWATCH_SWEEP=1 (recipes/sweep_modes.sh)")
	}
	s := load(t)
	cells := sweepCells(t, s)
	if only := os.Getenv("OPENWATCH_SWEEP_ONLY"); only != "" {
		alts := strings.Split(only, "|") // "a|b": a cell whose name holds any of the texts
		cells = slices.DeleteFunc(cells, func(c sweepCell) bool {
			return !slices.ContainsFunc(alts, func(a string) bool { return a != "" && strings.Contains(c.name, a) })
		})
	}
	if shard := os.Getenv("OPENWATCH_SWEEP_SHARD"); shard != "" {
		var i, n int
		if _, err := fmt.Sscanf(shard, "%d/%d", &i, &n); err != nil || n <= 0 {
			t.Fatalf("OPENWATCH_SWEEP_SHARD=%q, want i/n", shard)
		}
		var kept []sweepCell
		for k, c := range cells {
			if k%n == i {
				kept = append(kept, c)
			}
		}
		cells = kept
	}
	if os.Getenv("OPENWATCH_SWEEP_LIST") != "" {
		for _, c := range cells {
			t.Logf("%s (map %016X, mode %016X) %s", c.name, c.spec.MapGUID, c.spec.ModeGUID, c.why)
		}
		return
	}
	dir := os.Getenv("OPENWATCH_SWEEP_OUT")
	if dir == "" {
		dir = filepath.Join(reportDir(t), "sweep")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	slotCount := 3
	if v, err := strconv.Atoi(os.Getenv("OPENWATCH_SWEEP_SLOTS")); err == nil && v > 0 {
		slotCount = v
	}
	defs := newDefinitions(t, s)
	src := gamedatatest.Source(t)
	stock := stockcheck.New(s.deps.Graphs, src.OfType(0x400))
	placeables := stockcheck.NewPlaceables(src)

	var mu sync.Mutex
	var reports []*report
	slots := make(chan struct{}, slotCount)
	var wg sync.WaitGroup
	for _, c := range cells {
		if c.why != "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			r := &run{hosted: c.hosted, s: s}
			var err error
			func() {
				defer func() {
					if p := recover(); p != nil {
						err = fmt.Errorf("the run panicked: %v", p)
					}
				}()
				if err = r.begin(2); err == nil {
					err = r.play()
				}
				if r.srv != nil {
					r.srv.EndRecordings()
				}
			}()
			rep := &report{run: r, err: err}
			func() {
				defer func() {
					if p := recover(); p != nil {
						rep.err = fmt.Errorf("the check panicked: %v", p)
					}
				}()
				mu.Lock() // one check at a time: the install is read there
				defer mu.Unlock()
				rep.check(defs)
				rep.rules = append(rep.rules, sweepRules(rep, stock, placeables)...)
			}()
			mu.Lock()
			reports = append(reports, rep)
			mu.Unlock()
			t.Logf("%s: %s %s", rep.name, map[bool]string{true: "PASS", false: "FAIL"}[rep.passed()], rep.firstFailure())
		}()
	}
	wg.Wait()
	sort.Slice(reports, func(i, j int) bool { return reports[i].name < reports[j].name })
	writeReports(t, dir, reports)
	summary := writeMatrix(t, dir, cells, reports)
	t.Logf("matrix: %s\n%s", filepath.Join(dir, "modes.csv"), summary)
	if os.Getenv("OPENWATCH_SWEEP_STRICT") != "" {
		for _, rep := range reports {
			if !rep.passed() {
				t.Errorf("%s: %s", rep.name, rep.firstFailure())
			}
		}
	}
}

// sweepRules are the stock checks the e2e rules do not make, on what the run sent and logged.
func sweepRules(rep *report, stock *stockcheck.Checker, placeables *stockcheck.Placeables) []*rule {
	place := &rule{name: "placeable_index", client: "a placeable create's index is within the map's entity records (stockcheck.Placeables, errors 0x4012F / 0x4012D)"}
	def := &rule{name: "definition_known", client: "a create names a 003 entity definition present in the install"}
	setup := &rule{name: "world_setup", client: "the 20300 world setup passes stockcheck.CheckWorldSetup (all-zero content key at +0x4B4; at most 32 game struct indexes at +0x48)"}
	parent := &rule{name: "parent_rule", client: "every full frame resolves each child's parent instance and state (statescript.ParentRule)"}
	fields := &rule{name: "message_fields", client: "20300/20301/20308/27500 wire fields satisfy stockcheck.CheckInstance, CheckGameStruct, CheckPlayerCard, and CheckVoiceLine"}
	running := &rule{name: "match_running", client: "the match is not over while the script plays (no game over the mode graph ordered: 'the match is over' in the server log; Junkenstein's loss at 14.6 s)"}
	for _, g := range rep.run.games {
		for _, f := range g.frames {
			for _, m := range f.frame.Reliable {
				var err error
				switch m.ID {
				case messages.InstanceID:
					err = stockcheck.CheckInstance(m.Value, world.TickMicroseconds)
				case messages.GameStructID:
					err = stockcheck.CheckGameStruct(jamcodec.MessageAt(m.Value, "+0x78"))
				case messages.PlayerCardID:
					err = stockcheck.CheckPlayerCard(m.Value)
				case messages.VoiceLineID:
					err = stockcheck.CheckVoiceLine(m.Value)
				default:
					continue
				}
				fields.checked++
				if err != nil {
					fields.fail("%s, tick %d: %v", g.name, f.tick, err)
				}
				if m.ID != messages.InstanceID {
					continue
				}
				setup.checked++
				if err := stockcheck.CheckWorldSetup(m.Value); err != nil {
					setup.fail("%s, tick %d: %v", g.name, f.tick, err)
				}
			}
			for _, e := range f.frame.Entities {
				if e.Op != world.OpCreate || e.Create == nil {
					continue
				}
				if e.Create.Placeable {
					place.checked++
					if err := placeables.Check(rep.spec.MapGUID, e.Create.Index); err != nil {
						place.fail("%s, tick %d: entity %08X: %v", g.name, f.tick, e.Entity, err)
					}
					continue
				}
				def.checked++
				if !stock.Definitions[uint32(e.Create.Definition)] {
					def.fail("%s, tick %d: entity %08X names definition %016X, which the install has not", g.name, f.tick, e.Entity, e.Create.Definition)
				}
			}
		}
	}
	if setup.checked == 0 && len(rep.run.games) > 0 {
		setup.cannot("20300", "no game took a 20300 in its frames' reliable messages")
	}
	if rep.run.log != nil {
		rep.run.log.mu.Lock()
		for _, line := range rep.run.log.lines {
			parent.checked++
			running.checked++
			if strings.Contains(line, statescript.ParentRule) {
				parent.fail("server log: %s", strings.TrimSpace(line))
			}
			if strings.Contains(line, "the match is over") {
				running.fail("server log: %s", strings.TrimSpace(line))
			}
		}
		rep.run.log.mu.Unlock()
	}
	return []*rule{place, def, setup, fields, parent, running}
}

// writeMatrix writes modes.csv (a row per cell: mode, map, seconds played, result, the first failing rule and its detail) and the
// summary: the cells' counts and the failure groups (rule and the detail's head) ranked by cells.
func writeMatrix(t *testing.T, dir string, cells []sweepCell, reports []*report) string {
	t.Helper()
	byName := map[string]*report{}
	for _, rep := range reports {
		byName[rep.name] = rep
	}
	q := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
	var csv strings.Builder
	csv.WriteString("mode,map,map_guid,mode_guid,seconds,result,rule,detail,failing_rules\n")
	counts := map[string]int{}
	groups := map[string][]string{}
	for _, c := range cells {
		rep := byName[c.name]
		var secs float64
		result, rule, detail := "SKIP", "", c.why
		var failing []string
		if rep != nil {
			secs = rep.seconds()
			result = map[bool]string{true: "PASS", false: "FAIL"}[rep.passed()]
			if rep.err != nil {
				rule, detail = "run_error", rep.err.Error()
				failing = append(failing, "run_error")
			}
			for _, r := range rep.rules {
				if r.failed > 0 {
					failing = append(failing, r.name)
					if rule == "" {
						rule, detail = r.name, r.first
					}
				}
			}
			for _, name := range failing {
				groups[name] = append(groups[name], c.name)
			}
		} else if c.why == "" {
			result, detail = "NORUN", "filtered out"
		}
		counts[result]++
		fmt.Fprintf(&csv, "%s,%s,%016X,%016X,%.1f,%s,%s,%s,%s\n", q(c.mode), q(c.mapName), c.spec.MapGUID, c.spec.ModeGUID, secs, result, rule, q(detail),
			q(strings.Join(failing, " ")))
	}
	if err := os.WriteFile(filepath.Join(dir, "modes.csv"), []byte(csv.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	var sum strings.Builder
	fmt.Fprintf(&sum, "Sweep: %d cells: %d PASS, %d FAIL, %d SKIP (not hosted), %d not run\n\nFailing rules by cells:\n", len(cells),
		counts["PASS"], counts["FAIL"], counts["SKIP"], counts["NORUN"])
	names := slices.Collect(func(yield func(string) bool) {
		for k := range groups {
			if !yield(k) {
				return
			}
		}
	})
	sort.Slice(names, func(i, j int) bool {
		if len(groups[names[i]]) != len(groups[names[j]]) {
			return len(groups[names[i]]) > len(groups[names[j]])
		}
		return names[i] < names[j]
	})
	for _, n := range names {
		fmt.Fprintf(&sum, "  %-28s %3d cells: %s\n", n, len(groups[n]), strings.Join(groups[n], "; "))
	}
	if err := os.WriteFile(filepath.Join(dir, "matrix_summary.txt"), []byte(sum.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return sum.String()
}
