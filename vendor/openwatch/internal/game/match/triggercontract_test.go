// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

// Trigger contract tests: for the modes that do not play yet (docs/ACHIEVEMENT-TRIGGERS.md), each test runs the mode's real
// graph on a bench and delivers the one game event its achievements wait for, as the message the graph takes, then checks
// that the achievement's criterion reaches the player's progress (Match.TakeProgress, what the lobby earns from). They are
// the "how to link it" proof for a mode's builder: make the game send this message, with these values set, and the
// achievement comes. What the test sets by hand (a difficulty, a stage) is what the mode's missing parts must provide; each
// test names it.

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// paramWon is the game-over messages' "won" parameter (0x0A400000000003AE, into v8617 in 0xD28 n121 and 0x194D n28).
const paramWon = 0x3AE

// contractBench is a queue bench (card) of the mode on the map with one player per entry of teams (its team), each with a hero
// picked. A gated mode's player may stay without a body (its loading and hero select wait on the mode's script); the graphs'
// player searches (FindEntities accept 262144) find the player's entity then, which the criteria name.
func contractBench(t *testing.T, mapGUID, mode, card uint64, teams ...int) (*bench, []*Player) {
	t.Helper()
	sizes := []int{0, 0}
	for _, team := range teams {
		sizes[team]++
	}
	if sizes[1] == 0 {
		sizes = sizes[:1]
	}
	game, ok := testDeps(t).Maps.Find(mapGUID, mode, "", false, sizes)
	if !ok {
		t.Skipf("the data has no map %016X in mode %016X with spawn points", mapGUID, mode)
	}
	a := newBenchCard(t, game, card, serverOnly(nil))
	var ps []*Player
	for i, team := range teams {
		p := a.join(uint64(i+1), string(rune('A'+i)), team)
		a.spawn(p)
		ps = append(ps, p)
	}
	hero := strikeHero
	if a.m.waves != nil {
		// a mission takes its hero picks once its opening movie ended (lineupAcceptsPicks), and only of the story's heroes
		hero = guidname.HeroTracer
		for i := 0; i < 6000 && !a.m.lineupAcceptsPicks(); i++ {
			a.run(1)
		}
	}
	for _, p := range ps {
		a.pick(p, hero)
	}
	for i := 0; i < 3000 && slices.ContainsFunc(ps, func(p *Player) bool { return !p.hasBody }); i++ {
		a.run(1)
	}
	a.run(5)
	if a.m.modePlay.mode == nil {
		t.Fatal("the mode's graph does not run")
	}
	return a, ps
}

// criteriaOf are the criteria reported for p since the last call.
func criteriaOf(a *bench, p *Player) []uint64 {
	var out []uint64
	for _, g := range a.m.TakeProgress() {
		if g.Account == p.account {
			out = append(out, g.Criteria...)
		}
	}
	return out
}

// setGlobal writes a global (entity) variable of the mode entity.
func setGlobal(inst *runtime.Instance, id int, value expr.Value) {
	inst.Write(expr.VarRef{Scope: expr.EntityScope, ID: id}, true, value)
}

// won is the game-over message's parameters: the defenders (the players) won.
func won() *runtime.Params { return &runtime.Params{ByID: map[int]expr.Value{paramWon: true}} }

// Uprising (mode 0x0F, King's Row 0x6FE, mode graph 0xD28): the game over message 0x71B with 0x3AE true (what the payload's
// arrival, 0xD57 n44, and 0xD28 n177 send) takes n121 -> n122 -> stage 3 (n9 -> n127) -> n157 -> n155, which finds the players'
// bodies and, in the story ruleset (vG10186 AllHeroes false, n163), asks Mission Complete 2826 at Hard or higher (n162), Unit
// Commendation 2827 at Expert or higher (n161) and Distinguished Service 2824 at Legendary (n160). The mode's builder provides:
// the un-gate, the difficulty (vG9948 0 to 3, which n101 -> n269 GetDifficulty -> n96 writes from the card: mission facts, not
// built, set by hand here), and the win itself (waves, payload).
func TestTriggerContractUprisingWinPerDifficulty(t *testing.T) {
	t.Parallel()
	const (
		kingsRowUprising = guidname.MapKingsRowArchives
		missionComplete  = 0x0D80000000002826
		unitCommendation = 0x0D80000000002827
		distinguished    = 0x0D80000000002824
	)
	// the challenge cards' rules (n273 Molten Cores 70E2, n272 Glass Cannon 70E3, n276 Bulletproof Barriers 88E7): the card's
	// ruleset value as a global of the mode entity (modeRules, not given for this mode yet)
	challenges := map[int]uint64{0x6E8C: 0x0D800000000070E2, 0x70EE: 0x0D800000000070E3, 0x886A: 0x0D800000000088E7}
	all := []uint64{missionComplete, unitCommendation, distinguished, 0x0D800000000070E2, 0x0D800000000070E3, 0x0D800000000088E7}
	for _, tc := range []struct {
		name       string
		difficulty int
		rule       int
		want       []uint64
	}{{"Normal", 0, 0, nil}, {"Hard", 1, 0, all[:1]}, {"Expert", 2, 0, all[:2]}, {"Legendary", 3, 0, all[:3]},
		{"Molten Cores", 0, 0x6E8C, all[3:4]}, {"Glass Cannon", 0, 0x70EE, all[4:5]}, {"Bulletproof Barriers", 0, 0x886A, all[5:]}} {
		t.Run(tc.name, func(t *testing.T) {
			a, ps := contractBench(t, kingsRowUprising, guidname.ModeUprising, 0x2B, 0)
			p, mode := ps[0], a.m.modePlay.mode
			if mode.Graph != 0xD28 {
				t.Fatalf("the mode graph is %#x, want 0xD28", mode.Graph)
			}
			a.run(1)
			if got := criteriaOf(a, p); len(got) != 0 {
				t.Fatalf("criteria %X before the game over", got)
			}
			setGlobal(mode.Inst, 9948, tc.difficulty) // the card's difficulty (mission facts)
			for rule := range challenges {
				setGlobal(mode.Inst, rule, rule == tc.rule)
			}
			if mode.Receive(0x024000000000071B, won(), 0) == 0 {
				t.Fatal("0xD28 takes no 0x71B")
			}
			a.run(1)
			got := criteriaOf(a, p)
			for _, c := range all {
				if slices.Contains(got, c) != slices.Contains(tc.want, c) {
					t.Errorf("criterion %X reported %v, want %v (got %X)", c, slices.Contains(got, c), slices.Contains(tc.want, c), got)
				}
			}
		})
	}
}

// Storm Rising (mode 0x43, Havana 0xAFE, mode graph 0x19A3): the achievements are in the AI mission's script 0x194D, which
// 0x19A3 n3-n5 plays from STUConfigVarGetMission{Common,Specific,Flow}ScriptFromAIMission. Those config vars answer nothing
// yet (expr/configvar.go), so the test starts 0x194D on the mode entity itself, as the mission would. Its win entry n28 takes
// 0x7EC with 0x3AE true (what the flow 0x197B n83 broadcasts) -> n45 -> n34 finds the players -> n40 (vG10186 AllHeroes) ->
// story: Tempest 4CA0 at Hard (n39), Maelstrom 4CA1 at Expert (n38), Hurricane 4CA2 at Legendary (n37); all heroes: Storm
// Chaser 4CA3, Storm Rider 4CA4, Eye of the Hurricane 4CA5 (Legendary and no down, n52 v11634). The mode's builder provides:
// the three config vars' answers (or this start), the un-gate, the difficulty vG9948 and the ruleset's vG10186 (mission facts,
// set by hand here), and the win (Talon waves, the flow 0x197B).
func TestTriggerContractStormRisingWin(t *testing.T) {
	t.Parallel()
	const havanaStormRising = guidname.MapHavanaStormRising
	story := []uint64{0x0D80000000004CA0, 0x0D80000000004CA1, 0x0D80000000004CA2}
	allHeroes := []uint64{0x0D80000000004CA3, 0x0D80000000004CA4, 0x0D80000000004CA5}
	// the challenge cards' rules (n65 Storm Raging 70E5, n66 Blood Moon Rising 70E4, n76 Thunderstorm 88E9)
	challenges := map[int]uint64{0x6ED6: 0x0D800000000070E5, 0x70F2: 0x0D800000000070E4, 0x886C: 0x0D800000000088E9}
	for _, tc := range []struct {
		name       string
		allHeroes  bool
		difficulty int
		rule       int
		want       []uint64
	}{{"story Hard", false, 1, 0, story[:1]}, {"story Legendary", false, 3, 0, story}, {"all heroes Expert", true, 2, 0, allHeroes[:2]},
		{"all heroes Legendary", true, 3, 0, allHeroes}, {"Storm Raging", false, 0, 0x6ED6, []uint64{0x0D800000000070E5}},
		{"Blood Moon Rising", false, 0, 0x70F2, []uint64{0x0D800000000070E4}}, {"Thunderstorm", false, 0, 0x886C, []uint64{0x0D800000000088E9}}} {
		t.Run(tc.name, func(t *testing.T) {
			a, ps := contractBench(t, havanaStormRising, guidname.ModeStormRising, 0x8B, 0)
			p, mode := ps[0], a.m.modePlay.mode
			g := a.m.deps.Graphs.Graph(0x194D)
			if g == nil {
				t.Fatal("no graph 0x194D in the mission's graph data")
			}
			inst, err := mode.Comp.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			a.run(1)
			if got := criteriaOf(a, p); len(got) != 0 {
				t.Fatalf("criteria %X before the win", got)
			}
			setGlobal(inst, 9948, tc.difficulty) // the card's difficulty (mission facts)
			setGlobal(inst, 10186, tc.allHeroes) // the ruleset's All Heroes (0x27CA)
			for rule := range challenges {
				setGlobal(inst, rule, rule == tc.rule)
			}
			if mode.Receive(0x02400000000007EC, won(), 0) == 0 {
				t.Fatal("nothing takes 0x7EC")
			}
			a.run(1)
			got := criteriaOf(a, p)
			every := append(slices.Clone(story), allHeroes...)
			for _, c := range challenges {
				every = append(every, c)
			}
			for _, c := range every {
				if slices.Contains(got, c) != slices.Contains(tc.want, c) {
					t.Errorf("criterion %X reported %v, want %v (got %X)", c, slices.Contains(got, c), slices.Contains(tc.want, c), got)
				}
			}
		})
	}
}

// Lucioball (mode 0x20, card 0x35, Sydney Harbour Arena 0x793; hosted): the five achievements are in the player's controller
// graph 0xFC3, which takes the mode's messages to the scorer, the assister and the saver: goal 0x83C (param 0x480 = the last
// touch had no ground 4 m below, into v10982), assist 0x83E, save 0x83F. Volley 2AC1 (n35 -> n32 -> n38 -> n39), Quick Brace
// 7AA4 (a second goal within 5 s, n47 -> n48), Safe Hands 2AC2 (3 saves with no enemy goal, n33 -> n36 -> n37 -> n25), Lucio
// Hat Trick 2AC3 (goal, assist and save, n28 -> n27), Frenzied Defense 7AA5 (15 saves, n49 -> n52). The mode's builder
// provides: the ball (rigid body, the physics contact messages 0x670 and 0x1040 to the ball), after which the goal chain
// (0xC2C n10 0x11E8 to the ball, 0xC43 n94, 0xF9D n175-n177) sends these messages itself.
func TestTriggerContractLucioballGoalsAndSaves(t *testing.T) {
	t.Parallel()
	const (
		sydney      = 0x0800000000000793
		goal        = 0x024000000000083C
		assist      = 0x024000000000083E
		save        = 0x024000000000083F
		paramVolley = 0x480
	)
	type event struct {
		message uint64
		volley  bool
		after   float64 // seconds before it
	}
	for _, tc := range []struct {
		name   string
		events []event
		want   uint64
		before int // the events before the last one meet nothing
	}{
		{"Volley", []event{{goal, true, 0}}, 0x0D80000000002AC1, 0},
		{"Quick Brace", []event{{goal, false, 0}, {goal, false, 2}}, 0x0D80000000007AA4, 1},
		{"Safe Hands", []event{{save, false, 0}, {save, false, 1}, {save, false, 1}}, 0x0D80000000002AC2, 2},
		{"Lucio Hat Trick", []event{{goal, false, 0}, {assist, false, 10}, {save, false, 10}}, 0x0D80000000002AC3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, ps := contractBench(t, sydney, guidname.ModeLucioball, 0x35, 0, 1)
			p := ps[0]
			if p.controller == nil {
				t.Fatal("the player's controller graph does not run")
			}
			a.run(1)
			criteriaOf(a, p)
			for i, e := range tc.events {
				a.run(e.after)
				params := &runtime.Params{ByID: map[int]expr.Value{paramVolley: e.volley}}
				if p.controller.Comp.SendMessage(e.message, params, 0) == 0 {
					t.Fatalf("0xFC3 takes no %X", e.message)
				}
				a.run(0.5)
				got := slices.Contains(criteriaOf(a, p), tc.want)
				if i < tc.before && got {
					t.Fatalf("%X met after %d of the %d events", tc.want, i+1, len(tc.events))
				}
				if i == len(tc.events)-1 && !got {
					t.Fatalf("%X not met after the %d events", tc.want, len(tc.events))
				}
			}
		})
	}
	t.Run("Frenzied Defense", func(t *testing.T) {
		a, ps := contractBench(t, sydney, guidname.ModeLucioball, 0x35, 0, 1)
		p := ps[0]
		a.run(1)
		criteriaOf(a, p)
		const frenzied = 0x0D80000000007AA5
		for i := 1; i <= 15; i++ {
			p.controller.Comp.SendMessage(save, &runtime.Params{}, 0)
			a.run(0.5)
			if got := slices.Contains(criteriaOf(a, p), frenzied); got != (i == 15) {
				t.Fatalf("Frenzied Defense met %v after %d saves, want it at 15", got, i)
			}
		}
	})
}

// Mei's Snowball Offensive (mode 0x08, card 0x1F, Ecopoint 0x70D): both achievements are in the mode graph 0xCE4's
// stage switch n12 (v59). A round (stage 2) ends when one team's living list (v8864 team 0, v8865 team 1) is empty: stage 3
// picks the winner (n28/n29/n114/n115) -> n232 -> n231, the winner's living count 1 -> Hot Hand 480C (n233) on that list.
// The match is won at the rounds to win (vG8853) with no round lost: stage 4 -> n95/n96 -> Snowed In 2387 (n97/n102). The
// event is a death. On the bench the whole chain runs once the mode is opened: 0xCE4 starts each round and brings the
// players back itself; not seen live.
func TestTriggerContractSnowballOffensiveLastOneStanding(t *testing.T) {
	t.Parallel()
	const (
		ecopoint = 0x080000000000070D
		hotHand  = 0x0D8000000000480C
		snowedIn = 0x0D80000000002387
	)
	a, ps := contractBench(t, ecopoint, guidname.ModeMeisSnowballOffensive, 0x1F, 0, 1)
	winner, loser := ps[0], ps[1]
	mode := a.m.modePlay.mode
	if mode.Graph != 0xCE4 {
		t.Fatalf("the mode graph is %#x, want 0xCE4", mode.Graph)
	}
	stage := func() int { s, _ := mode.Stage(); return s }
	for end := a.now + 120; a.now < end && stage() != 2; {
		a.run(1)
		if left, ok := mode.Seconds(); ok && left > 1 {
			a.m.SetRemainingTime(winner, 1)
		}
	}
	if stage() != 2 {
		t.Fatalf("the round never began: stage %d", stage())
	}
	criteriaOf(a, winner)
	if !a.m.combat.Kill(loser, winner) {
		t.Fatal("the loser did not die")
	}
	a.run(2)
	got := criteriaOf(a, winner)
	if !slices.Contains(got, hotHand) {
		t.Fatalf("Hot Hand (%X) not met by the last one standing", uint64(hotHand))
	}
	// the next rounds, to the match won with no round lost
	for round := 2; round <= 5 && stage() != 4; round++ {
		for end := a.now + 60; a.now < end && !(stage() == 2 && loser.hasBody && !a.m.combat.IsDead(loser)) && stage() != 4; {
			a.run(1)
			if left, ok := mode.Seconds(); ok && left > 1 {
				a.m.SetRemainingTime(winner, 1)
			}
		}
		if stage() != 2 {
			t.Fatalf("round %d never began: stage %d, the loser in a body %v", round, stage(), loser.hasBody)
		}
		a.m.combat.Kill(loser, winner)
		a.run(2)
		got = append(got, criteriaOf(a, winner)...)
	}
	if !slices.Contains(got, snowedIn) {
		t.Errorf("Snowed In (%X) not met after the match was won with no round lost (stage %d)", uint64(snowedIn), stage())
	}
}
