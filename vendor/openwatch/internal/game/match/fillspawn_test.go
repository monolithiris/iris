// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/testutil"
)

// Play vs AI fillers on Control (Ilios, 6 v 6, OW_COLLISION_CACHE for the map's floor) are made, and made again after a death
// the spawn manager's live candidate list of their team (spawn_manager.candidates, liveCandidates), the list a player's spawn
// request is answered from: the round's point is drawn at run time (0xEC2 0x27A2), so the static first-phase list put them in another
// round's rooms 239-338 m from the point (ai5: 110-250 m) with no way there. Checks every filler stands within 150 m of the point at
// stage 3 and one of each team reaches it within 60 s. ai6 measured on 44be3392 + fix: 83-95 m at the start, one a team at 2-3 m;
// the rest stay at their room's exit (the way search fails there). ai7: Ilios's spawn rooms are parts of the walkable set of their
// own (a ledge, a gap the set leaves out: nav.Bridge), so it also checks at +30 s that at most one filler a team still stands within
// 3 m of its place at +1 s (without the bridge: 4 of 5 and 5 of 6 never moved).
func TestPlayVsAIFillersSpawnOnTheControlRoundsPart(t *testing.T) {
	t.Parallel()
	if os.Getenv("OW_COLLISION_CACHE") == "" {
		t.Skip("needs the map's collision and navigation: set OW_COLLISION_CACHE")
	}
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{6, 6})
	if !ok {
		t.Skip("no Ilios")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, func(d *Deps) {
		lib, err := collision.NewLibrary(testutil.DataDir(t), os.Getenv("OW_COLLISION_CACHE"), "", nil, quiet{})
		if err != nil {
			t.Fatal(err)
		}
		d.Collision = lib
	})
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	t.Logf("collision %v nav %v", a.m.collisionWorld() != nil, a.m.navigation() != nil)
	since := -1.0
	reached := [2]bool{}
	first := map[*Player][3]float64{}
	marks := []float64{1, 30, 60}
	defer func() {
		if reached != [2]bool{true, true} {
			t.Errorf("fillers at the round's point within 60 s: team 0 %v, team 1 %v", reached[0], reached[1])
		}
	}()
	for i := 0; i < 300*62 && len(marks) > 0; i++ {
		a.step()
		now := float64(i) / 62
		if modeStage(a) != stageRound {
			continue
		}
		if since < 0 {
			since = now
		}
		for team := range 2 {
			if reached[team] {
				continue
			}
			for _, b := range botsOf(a.m, team) {
				if !b.hasBody || b.mover == nil {
					continue
				}
				if goal, _, ok := a.m.driveGoal(b); ok && flat(b.feet(), goal) <= driveArrive {
					reached[team] = true
					t.Logf("team %d reached the point at +%.2f s", team, now-since)
					break
				}
			}
		}
		if now-since < marks[0] {
			continue
		}
		mark := marks[0]
		marks = marks[1:]
		t.Logf("stage3 +%.0f s (collision %v nav %v):", now-since, a.m.collisionWorld() != nil, a.m.navigation() != nil)
		t.Logf(" human at %v body %v live %d %d", p.mover.Position, p.hasBody, len(a.m.liveCandidates(0)), len(a.m.liveCandidates(1)))
		for team := 0; team < 2; team++ {
			still := 0
			defer func(team int, mark float64) {
				if mark == 30 && still > 1 {
					t.Errorf("team %d: %d fillers still stand where they stood at stage 3 +1 s", team, still)
				}
			}(team, mark)
			for _, b := range botsOf(a.m, team) {
				if !b.hasBody || b.mover == nil {
					t.Logf(" t%d %s no body", team, b.name)
					continue
				}
				if mark == 1 {
					first[b] = b.mover.Position
				} else if at, ok := first[b]; ok && mark == 30 && flat(at, b.mover.Position) < 3 {
					if g, _, ok := a.m.driveGoal(b); ok && flat(b.mover.Position, g) <= driveArrive {
						continue // waiting at the point
					}
					still++
				}
				g, _, gok := a.m.driveGoal(b)
				d := flat(b.mover.Position, g)
				if mark == 1 && d > 150 {
					t.Errorf("%s (team %d) stands %.0f m from the round's point at stage 3", b.name, team, d)
				}
				s := ""
				if br := b.bot.brain; br != nil {
					s = fmt.Sprintf("failed %v move %v tgt %v target %d", br.failed, br.intent.Move, br.intent.HasTarget, br.target)
				}
				if d := b.bot.drive; d != nil {
					s += fmt.Sprintf(" way %d next %d searching %v", len(d.way), d.next, d.searching)
				}
				t.Logf(" t%d %s at %.0f,%.0f,%.0f goal %v d %.0f %s hostile %v", team, b.name, b.mover.Position[0], b.mover.Position[1], b.mover.Position[2], gok, flat(b.mover.Position, g), s, a.m.inHostileRoom(b.team, b.mover.Position))
			}
		}
	}
}

func TestGibraltarDefendingFillersLeaveSpawnDuringSetup(t *testing.T) {
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		t.Skip("needs the map's collision and navigation: set OW_COLLISION_CACHE")
	}
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	lib, err := collision.NewLibrary(testutil.DataDir(t), dir, "", nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	testutil.WaitFor(t, "Gibraltar collision and navigation", func() bool {
		return lib.WorldWhenReady(game.MapGUID, game.Name, &game.ModeGUID) != nil && lib.NavigationNow(game.MapGUID) != nil
	})
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = lib })
	p, q := a.join(1, "blue", 0), a.join(2, "second", 0)
	a.run(7)
	a.spawn(p)
	a.spawn(q)
	a.pick(p, strikeHero)
	a.pick(q, strikeHero)
	for i := 0; i < 62*85 && modeStage(a) != stageSetup; i++ {
		a.skipIdle(p, 1)
		a.step()
	}
	if modeStage(a) != stageSetup {
		t.Fatalf("no defense setup, stage %d", modeStage(a))
	}
	defend, ok := a.m.sideTeam(gamehost.SideDefend)
	if !ok || defend != 0 {
		t.Fatalf("defending team = %d, known = %v", defend, ok)
	}
	startedInside := map[*Player]bool{}
	for _, b := range botsOf(a.m, defend) {
		startedInside[b] = a.m.inServedRoom(b.team, b.feet())
	}
	if len(startedInside) != 4 {
		t.Fatalf("defending filler count = %d, want four", len(startedInside))
	}
	var insideAttack []*Player
	for _, b := range botsOf(a.m, 1-defend) {
		if a.m.inServedRoom(b.team, b.feet()) {
			insideAttack = append(insideAttack, b)
		}
	}
	if len(insideAttack) == 0 {
		t.Fatal("none of the attackers started setup inside spawn")
	}
	a.run(30)
	var departed int
	for b, in := range startedInside {
		if in && !a.m.inServedRoom(b.team, b.feet()) {
			departed++
		}
		t.Logf("%s: started inside %t, stands inside %t at %v", b.name, in, a.m.inServedRoom(b.team, b.feet()), b.feet())
	}
	if departed == 0 || modeStage(a) != stageSetup {
		t.Fatalf("%d defenders left spawn by stage %d, want movement during setup", departed, modeStage(a))
	}
	for _, b := range insideAttack {
		if !a.m.inServedRoom(b.team, b.feet()) {
			t.Errorf("%s left the attack spawn before the doors opened", b.name)
		}
	}
}
