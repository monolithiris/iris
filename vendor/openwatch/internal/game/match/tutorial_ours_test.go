// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The tutorial is hosted: its map is found in its mode and the mode graph 0x13A3 runs on the mode entity (main's
// TestTheTutorialStartsItsStepsFromItsPlayersBody, its first half: 0x13A3 is the 0019 mode's graph).
// Catches: the Tutorial not hostable (Find refusing 0661/0019) or played without its mode graph.
func TestTheTutorialIsHostedWithItsModeGraph(t *testing.T) {
	t.Parallel()
	a, _ := oursTutorialBench(t)
	a.run(2)
	if a.m.mode == nil {
		t.Fatal("the tutorial runs no mode graph")
	}
	t.Logf("mode graph %04X", a.m.mode.Graph)
	for _, inst := range a.m.mode.Comp.Instances() {
		t.Logf("mode entity runs %04X", inst.Graph.Index)
	}
	if a.m.mode.Graph != 0x13A3 {
		t.Fatalf("the mode graph is %04X, want 13A3", a.m.mode.Graph)
	}
}

// stepVar is a variable of a step graph's instance on the mode entity, nil when it has none.
func (a *bench) stepVar(graph, id int) expr.Value {
	inst := a.m.mode.Comp.Running(graph)
	if inst == nil {
		return nil
	}
	if v := inst.FindVar(0, id, false); v != nil {
		return v.Value()
	}
	return nil
}

// stepStates lists the active states of a step graph (for the log of a step that stands).
func (a *bench) stepStates(graph int) []string {
	inst := a.m.mode.Comp.Running(graph)
	if inst == nil {
		return nil
	}
	var on []string
	for _, s := range inst.States() {
		if s.Active && s.Node != nil {
			on = append(on, fmt.Sprintf("n%d %s", s.Node.Pos, s.Node.Class))
		}
	}
	return on
}

// The tutorial is played from step 1 to its end as its player plays it, each step with the input its step graph waits for, on
// the install's collision and seated as our matchmaker seats him (MapLoaded, not the bench's spawn): step 1 (0xB55) ends once the
// player looked at the guide (n272 waits for 0x1790 on his body, 0xB40 n249); steps 2 to 4 are played by the walker's keys and aim
// (tutorialWalker): step 2 (0xB56) by the four keys (0xB40 n3-n6 -> 0x180A-0x180D), joining the guide at each spot she blinks to and
// the marker tagged 0x2A6 beyond the ledge door (0xB40 n60 lists it within 2 m -> n57 holds 0x19A8 for 0xB56 n2); step 3 (0xB57)
// by a rifle hit and a melee on the first training bot (its 0xB4E: Damaged's tags WeaponAttack -> 0x19AA, 0x302 -> 0x19AB) and
// the six bots shot down (0x188E); step 4 (0xB58) by Sprint, Biotic Field, Helix Rockets on a target block (its 0xB5C: 0x5A3) and
// the ultimate on the bots. No step is set on by its number (0x1721): until p110_tusteps a step that stood 20 s was, which hid
// that the test never walked to the 0x2A6 marker nor shot a bot. The last step (0xB59) sees the player at the area by the point
// (marker tagged 0x2AC, n472 -> 0x19F6), he captures the point (0xE8E, n635 -> 0x19E9) and its last node (n1, STUStatescriptActionEndMatch) ends the
// match, after which the match reports the tutorial done (gamehost.Result.Tutorial -> 24300 +0x78/+0x79).
// tu4: the guide 0x350B is made by 0xB55 n5 (a CreateEntity on the mode entity: the mode world makes entities), and 0xB5E n0
// searches round the marker its #38 names (searchWorld.pointFacts), so step 5 needs no push.
// Catches: a step that no longer ends on its input, the last step not ending the match, the end flag not reported.
func TestTheTutorialIsPlayedFromItsFirstStepToItsEnd(t *testing.T) {
	t.Parallel()
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	mode := uint64(guidname.ModeTutorial)
	if lib.WorldFor(guidname.MapTutorial, "Tutorial", true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		t.Fatal("the data has no tutorial to host")
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = lib })
	p := a.join(1, "A", 1)
	a.m.MapLoaded(p, a.now)
	a.run(3)
	if a.phase() != 1 {
		t.Fatalf("the tutorial is at step %d, want 1", a.phase())
	}
	if a.m.TutorialDone() {
		t.Fatal("the tutorial is done at its first step")
	}
	// tu5: the guide 0xB55 n5 makes stays while its state does (the made set dropped her the step after, as the mode
	// entity's script was not one the made entities' host runs)
	// main's budget (its first-step test): the guide by 25 s; the opening lines last their length (nodes.voiceLine)
	for waited := 0.0; a.tutorialGuide() == nil && waited < 25; waited += 0.5 {
		a.run(0.5)
	}
	if a.tutorialGuide() == nil {
		t.Fatalf("no guide 0x350B among the made entities 25 s into step 1 (0x16D4 %v)", a.m.mode.Comp.EntityVar(0x16D4, false))
	}
	// step 1: he turns to the guide and keeps her in view (every command aimed at her), so 0xB40's own search n24 (radius 30,
	// cone 15 degrees) sets 0x1790 for 0xB55 n24; nothing sets it by hand
	w := &tutorialWalker{bench: a, t: t, p: p}
	seen := false
	for start := a.now; a.phase() == 1; {
		if a.now-start > 60 {
			t.Fatalf("step 1 did not end 60 s after the player turned to the guide: %v", a.stepStates(0x0B55))
		}
		w.idle(0.1, w.guideAt())
		if v := p.bodyScript.Comp.EntityVar(tutorialLookVar, false); v != nil && expr.Truthy(v.Value()) {
			seen = true
		}
	}
	if !seen {
		t.Fatal("step 1 ended and the body never held 0x1790 (the guide in view)")
	}
	for i, play := range []func(){w.stepTwo, w.stepThree, w.stepFour} {
		step := i + 2
		if a.phase() != step {
			t.Fatalf("step %d after step %d", a.phase(), step-1)
		}
		from := a.now
		play()
		if a.m.combat.IsDead(p) {
			t.Fatalf("the player died in step %d", step)
		}
		t.Logf("step %d ended on its input in %.0f s", step, a.now-from)
	}
	if a.phase() != 5 {
		t.Fatalf("step %d, want the last step 5", a.phase())
	}
	for waited := 0.0; a.stepVar(0x0B59, 0x19F6) != true; waited += 0.1 {
		if waited > 30 {
			if area := a.m.mode.Comp.Running(0x0B5E); area != nil {
				for _, s := range area.States() {
					if s.Active {
						t.Logf("0B5E n%d finds %v (around #38 %v, radius #1648 %v)", s.Node.Pos, a.m.searchTargets(s),
							s.Inst.Evaluate(s.Node.Fields[stuname.M_posEntity], nil), s.Inst.Evaluate(s.Node.Fields["m_radius"], nil))
					}
				}
			}
			for _, inst := range a.m.mode.Comp.Instances() {
				t.Logf("mode runs %04X: %v", inst.Graph.Index, a.stepStates(inst.Graph.Index))
			}
			t.Logf("player at %v", p.mover.Position)
			t.Fatalf("the last step did not see the player by the point: %v", a.stepStates(0x0B59))
		}
		p.mover.Relocate([3]float64{-74.333496, 5, 4.5756884}) // the marker tagged 0x2AC (the bench has no floor there)
		a.run(0.1)
	}
	for waited := 0.0; !a.m.over(); waited += 0.1 {
		if waited > 90 {
			t.Fatalf("not over: captured %v, %v", a.stepVar(0x0B59, 0x19E9), a.stepStates(0x0B59))
		}
		p.mover.Relocate([3]float64{-86.46647, 5, 21.943089}) // in the point's area
		a.run(0.1)
	}
	if a.stepVar(0x0B59, 0x19E9) != true {
		t.Fatal("the match ended without the capture")
	}
	if !a.m.TutorialDone() {
		t.Fatal("the tutorial's match is over but not reported done")
	}
}

// tutorialGuide is the guide 0x350B among the made entities, nil while there is none.
func (a *bench) tutorialGuide() *entities.Entity {
	if a.m.made == nil {
		return nil
	}
	for _, e := range a.m.made.Entities() {
		if e.Definition == guidname.EntityTutorialGuide {
			return e
		}
	}
	return nil
}

// The create of every entity the Tutorial makes in its first step (the guide 003:350B that the mode entity makes, 0xB55 n5)
// names only components its definition holds: the stock update reader refuses an index the entity's mask (+0x88,
// built from the definition) lacks with 0x40134 and the client leaves.
// Catches: component 72 written for a body pet whose definition has no STUPetComponent (live crash 2026-10-30 11:58,
// "Failed to deserialize component update for 0x040000000000350B PE:{A0040000}/72, 0 of 4; 34 components").
func TestTheTutorialsMadeEntitiesAreCreatedWithTheirDefinitionsComponents(t *testing.T) {
	t.Parallel()
	a, p := oursTutorialBench(t)
	a.m.MapLoaded(p, a.now)
	a.run(3)
	for waited := 0.0; a.tutorialGuide() == nil && waited < 25; waited += 0.5 { // main's 25 s: the lines last their length
		a.run(0.5)
	}
	if a.tutorialGuide() == nil {
		t.Fatal("no guide 0x350B among the made entities 25 s into step 1")
	}
	for _, e := range a.m.made.Entities() {
		if e.Gone() {
			continue
		}
		r, err := e.Create(0)
		if err != nil || r == nil {
			t.Fatalf("%016X: no create (%v)", e.Definition, err)
		}
		def, ok := a.m.deps.Graphs.Definition(e.Definition)
		if !ok {
			continue
		}
		for _, k := range r.Declared {
			if class, judged := stuClassOf[k]; judged && !def.Has(class) {
				t.Errorf("%016X (made by %08X): create names component %d, its definition holds no %s", e.Definition, e.Maker, k, class)
			}
		}
	}
}

// An idle player (no input) stays in the Tutorial's first step. Step 1 (0xB55) opens on a timer, not on input: its entry n109
// (game message 0x18, which no graph sends) starts the 13.5 s wait n1, then the voice steps n43/n44/n46 (stimuli 4A1, 4A2,
// 4AC) and, 1.5 s into n46 (n115), the guide 003:350B (n5); live 2026-10-30 these came 13.7 s and 16.2 s after the spawn,
// as the data says. What ends the step is the guide in view: n24 waits for 0x1790 on the body (#3179), which only 0xB40's
// stack n27 sets while its search n24 (radius 30, cone 15) holds a target; nothing else writes it.
// Catches: step 1 ended by a condition answered true without the player doing the step (the body's 0x1790 set by an
// idle player turned away from the guide, the phase moving on), and the guide not made by the timer.
func TestTheTutorialWaitsInItsFirstStepForAnIdlePlayer(t *testing.T) {
	t.Parallel()
	a, p := oursTutorialBench(t)
	a.m.MapLoaded(p, a.now)
	// tu7: he spawns facing the guide's spot (she is made 1.7 m ahead of him at (0, 0, -5.3)), so an idle player looks at
	// her: he stands 2 m past the spot, facing on, with her behind him and out of the look cone 0xB40 n24
	for s := 0; s < 40; s++ {
		p.mover.Relocate([3]float64{0, 0, -3.3})
		a.run(1)
		if v := p.bodyScript.Comp.EntityVar(tutorialLookVar, false); v != nil && expr.Truthy(v.Value()) {
			t.Fatalf("%d s in, an idle player's body holds 0x1790 (guide in view): %v", s+1, a.stepStates(0x0B55))
		}
		if a.phase() != 1 {
			t.Fatalf("%d s in, an idle player is at step %d, want 1: %v", s+1, a.phase(), a.stepStates(0x0B55))
		}
	}
	if a.tutorialGuide() == nil {
		t.Fatal("no guide 0x350B 40 s into step 1 (the timer n1 -> n46 -> n115 -> n5 makes her)")
	}
}

// Step 1 ends live: a player who turns to the guide is seen by his body's own search 0xB40 n24 (TrackTargets, radius 30, cone
// 15 degrees about his aim from (0, 1.5, 0), the guide's tag 0x1D2), whose stack n27 sets 0x1790 that 0xB55 n24 waits for;
// nothing sets 0x1790 by hand. The guide holds 0x1D2 only while her own 0956 n6 (ApplyTargetTags on herself) is on, and she
// is a body (her definition's character mover gives her standing capsule).
// Catches: the guide's held tags dropped (a pet made by the mode entity wired without the tag router: tu7), the guide a point
// at her feet below the cone, and the search never started (0xB55 n7/n26 send 0x46F to the body: 0xB40 n25 -> n24).
func TestTheTutorialsFirstStepEndsWhenThePlayerLooksAtTheGuide(t *testing.T) {
	t.Parallel()
	a, p := oursTutorialBench(t)
	a.m.MapLoaded(p, a.now)
	for s := 0; a.phase() < 2; s++ {
		// main's budget (its first-step test): the guide by 25 s, step 1 over within 30 s of the look. The lines last their
		// length (nodes.voiceLine): live-like, step 1's last line (n51, 4B2, 4.1 s + 0.5 s) begins ~42.5 s in on the bench.
		if s > 55 {
			t.Fatalf("step 1 stands 55 s in with the player looking at the guide: %v", a.stepStates(0x0B55))
		}
		// he turns to her in every command, as a person keeps her in view: the bench's own command each tick has yaw 0, which
		// put his view back straight ahead (tu11: once she runs and blinks to her first marker in this step, 0xB55's 9D1/992,
		// she is no longer straight ahead; before, she stood at her spawn there and an aim set once a second passed)
		for end := a.now + 1; a.now < end; {
			if g := a.tutorialGuide(); g != nil {
				gap := [2]float64{g.Position.X - p.mover.Position[0], g.Position.Z - p.mover.Position[2]}
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe,
					Yaw: int(math.Round(math.Atan2(gap[0], gap[1]) * 32768 / math.Pi))}})
			}
			a.step()
		}
	}
	if a.phase() != 2 {
		t.Fatalf("step %d after step 1, want 2", a.phase())
	}
}

// oursTutorialBench is the tutorial as our matchmaker seats it (Matchmaker.Tutorial: its one player on the second team), not yet
// spawned; main's tests use tutorialBench (main's seat, spawned).
func oursTutorialBench(t *testing.T) (*bench, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1})
	if !ok {
		t.Fatal("the data has no tutorial to host")
	}
	a := newBenchWith(t, game, nil)
	return a, a.join(1, "A", 1)
}
