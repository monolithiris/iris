// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/testutil"
)

// vsAIFamilies are one map of each core mode family a Play vs AI card can start (cm9).
var vsAIFamilies = []struct {
	name              string
	mapGUID, modeGUID uint64
}{
	{"Assault", guidname.MapTempleOfAnubis, guidname.ModeAssault},    // Temple of Anubis
	{"Escort", guidname.MapWatchpointGibraltar, guidname.ModeEscort}, // Gibraltar
	{"Hybrid", guidname.MapKingsRow, guidname.ModeHybrid},            // King's Row
	{"Control", guidname.MapIlios, guidname.ModeControl},             // Ilios
}

// Catches: a Play vs AI match that never reaches its end screen with only the server's bots playing (cm9): one idle player on
// team 0 (it picks and stands in its spawn), the AI's team 1 and the player's empty seats filled with bots (the card's AI team
// and the operator's fill), the match run tick by tick by the data's own clocks (no hand skips) to stage 5. Asserts: the stage
// only goes forward (0..5, a Control match's rounds go 3 -> 4 -> 2/3 again), objective progress was made (the mode's per-team
// progress 0x9C3, a cart's distance, a Control score 0x13E4), a winner 0x1D65, no "too many events" from the mode, no stage
// held longer than the match cap, and the client's view of the mode entity (0x3B, 0x2A2B) follows the server's stage.
// One family per run (-run 'TestAVsAIMatchPlaysToItsWinner/Escort'): each is several minutes of match time.
// Opt-in (OW_CM9_RUN=1) until the fillers fight: on 0e4f6bc1 every bot engages but no hit lands (hp constant for 10 min), so
// Escort holds overtime on the contested cart forever and Control never captures (see OPEN.md "From cm9").
func TestAVsAIMatchPlaysToItsWinner(t *testing.T) {
	t.Parallel()
	if os.Getenv("OW_CM9_RUN") == "" {
		t.Skip("long full-match run: set OW_CM9_RUN=1")
	}
	for _, f := range vsAIFamilies {
		t.Run(f.name, func(t *testing.T) { vsAIMatch(t, f.name, f.mapGUID, f.modeGUID) })
	}
}

func vsAIMatch(t *testing.T, name string, mapGUID, modeGUID uint64) {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(mapGUID, modeGUID, name, false, []int{6, 6})
	if !ok {
		t.Skipf("%s: not in the map list", name)
	}
	level := 1 // OW_CM9_LEVEL plays the match at another level (botskill.go)
	if v, err := strconv.Atoi(os.Getenv("OW_CM9_LEVEL")); err == nil {
		level = v
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: level}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	var mu sync.Mutex
	var lines []string
	a := newBenchWith(t, game, func(d *Deps) {
		d.Log = recLog{parentRuleLog{t}, &mu, &lines}
		if dir := os.Getenv("OW_COLLISION_CACHE"); dir != "" {
			lib, err := collision.NewLibrary(testutil.DataDir(t), dir, "", nil, quiet{})
			if err != nil {
				t.Fatal(err)
			}
			d.Collision = lib
		}
	})
	p := a.join(1, "blue", 0)
	view := viewOf(t, a, p)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	if a.m.modePlay.mode == nil {
		t.Fatalf("%s: no mode runner", name)
	}
	r := a.m.modePlay.mode
	t.Logf("%s: bots team 0 %d, team 1 %d", name, len(botsOf(a.m, 0)), len(botsOf(a.m, 1)))
	seen := map[*Player]int{}
	const capSeconds = 25 * 60
	stuckAfter := 12 * 60.0
	if v, err := strconv.ParseFloat(os.Getenv("OW_CM9_STUCK"), 64); err == nil {
		stuckAfter = v
	}
	stage, since := modeStage(a), 0.0
	var timeline []string
	cartMax, progressMax, scoreMax, overtime := 0.0, 0.0, 0.0, false
	checkClient := -1 // tick at which the client's view is compared with the server's stage
	clientBad := 0
	for i := 0; i < capSeconds*62 && !a.m.over(); i++ {
		a.step()
		ackMode(a, seen, p)
		now := float64(i) * 0.016
		if s := modeStage(a); s != stage {
			clk, _ := r.Seconds()
			timeline = append(timeline, fmt.Sprintf("%.0fs:%d->%d(att %v clk %.0f)", now, stage, s, modeVar(r, modeAttacking), clk))
			if s < stage && !(name == "Control" && stage == stageBetween && (s == stageSetup || s == 3)) {
				t.Errorf("%s: stage went back %d -> %d at %.0f s", name, stage, s, now)
			}
			stage, since, checkClient = s, now, i+62
		}
		if now-since > stuckAfter {
			t.Fatalf("%s: stuck in stage %d for 12 min (timeline %v)", name, stage, timeline)
		}
		if i == checkClient && stage >= 1 {
			cs := expr.ToFloat(view.Var(GameModeEntity, r.Graph, 0x3B), -1)
			if int(cs) != stage {
				clientBad++
				t.Logf("%s: client 0x3B %v, server stage %d at %.0f s", name, cs, stage, now)
			}
		}
		if expr.ToFloat(modeVar(r, modeOvertime), 0) > 0 {
			overtime = true
		}
		if v, ok := modeVar(r, modeProgress).(expr.Array); ok {
			for _, x := range v {
				progressMax = max(progressMax, expr.Float(x))
			}
		}
		if a.m.objects != nil {
			for _, o := range a.m.objects.Runners {
				if o.Routed() {
					cartMax = max(cartMax, float64(o.Distance()))
				}
			}
		}
		if name == "Control" {
			scoreMax = max(scoreMax, modeNum(a, controlScore0), modeNum(a, controlScore0+1))
		}
		if i%(30*62) == 0 {
			t.Logf("%s", vsAIDiag(a))
			t.Logf("%s %.0fs stage %d att %v progress %v cart %.1f meters %.0f/%.0f score %.0f/%.0f ot %v", name, now, stage,
				modeVar(r, modeAttacking), modeVar(r, modeProgress), cartMax, modeNum(a, controlMeter0), modeNum(a, controlMeter0+1),
				modeNum(a, controlScore0), modeNum(a, controlScore0+1), overtime)
		}
	}
	for k := 0; k < 3; k++ {
		a.step()
	}
	ackMode(a, seen, p)
	winner := modeVar(r, modeWinner)
	t.Logf("%s: over %v stage %d winner %v; timeline %s; progress %.0f cart %.1f score %.0f overtime %v; client 0x3B %v 0x2A2B %v",
		name, a.m.over(), modeStage(a), winner, strings.Join(timeline, " "), progressMax, cartMax, scoreMax, overtime,
		view.Var(GameModeEntity, r.Graph, 0x3B), view.Var(GameModeEntity, 0, 0x2A2B))
	if !a.m.over() || modeStage(a) != 5 {
		t.Errorf("%s: the match did not end: over %v stage %d", name, a.m.over(), modeStage(a))
	}
	if w := expr.ToInt(winner, -1); w != 0 && w != 1 {
		t.Errorf("%s: winner %v, want team 0 or 1", name, winner)
	}
	if progressMax <= 0 && cartMax <= 0 && scoreMax <= 0 {
		t.Errorf("%s: the bots made no objective progress", name)
	}
	if clientBad > 0 {
		t.Errorf("%s: the client's 0x3B lagged the server's stage %d times", name, clientBad)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, l := range lines {
		if !strings.Contains(l, "too many events") {
			continue
		}
		t.Errorf("%s: %s", name, l)
		break
	}
}

// vsAIDiag is each team's bots: alive, at their goal (within 3 m), mean distance to it, and the goal kind.
func vsAIDiag(a *bench) string {
	out := ""
	for team := 0; team < 2; team++ {
		alive, at, sum, n, aimed, hp := 0, 0, 0.0, 0, 0, 0.0
		for _, b := range botsOf(a.m, team) {
			if !b.hasBody || b.mover == nil {
				continue
			}
			if v := a.m.combat.Vitals(b.body); v != nil && v.Dead() {
				continue
			}
			alive++
			if v := a.m.combat.Vitals(b.body); v != nil {
				hp += v.Now[0] + v.Now[1] + v.Now[2]
			}
			if br := b.bot.brain; br != nil && br.target != 0 {
				aimed++
			}
			if g, _, ok := a.m.driveGoal(b); ok {
				d := flat(b.mover.Position, g)
				sum += d
				n++
				if d <= 3 {
					at++
				}
			}
		}
		mean := -1.0
		if n > 0 {
			mean = sum / float64(n)
		}
		out += fmt.Sprintf(" team %d: alive %d at goal %d mean %.1f m engaged %d hp %.0f;", team, alive, at, mean, aimed, hp)
	}
	return out
}
