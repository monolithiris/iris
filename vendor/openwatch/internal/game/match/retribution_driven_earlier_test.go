// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// Unlike the older full-route integration, this client-command run never
// teleports players, helper-kills enemies, heals by a test hook, or writes
// mission charge/phase/success variables. It is opt-in and intentionally fails
// when the route or combat cannot complete through the ordinary services.
func TestRetributionDrivenStoryRoute(t *testing.T) {
	if testing.Short() || os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("opt-in full command-driven original Story route")
	}
	t.Setenv("OW_CLIENT_EXE", os.Getenv("OPENWATCH_TEST_GAME"))
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the original Story map is unavailable")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	grid := lib.NavigationNow(game.MapGUID)
	if grid == nil {
		t.Fatal("the original map navigation is unavailable")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	a.m.id[0] = 1 // the existing NPC input stream also seeds from this byte
	var players []*Player
	for i, name := range []string{"Moira", "Cassidy", "Genji", "Reaper"} {
		p := a.join(uint64(i+1), name, 0)
		a.spawn(p)
		players = append(players, p)
	}
	a.runToPlay()
	a.m.grid = grid
	floor := floor{w: a.m.pathWorld(), nav: grid, radius: 0.3, category: collision.Team0}
	if floor.w == nil {
		t.Fatal("the original map collision is unavailable")
	}
	paths := map[*Player][][3]float64{}
	plannedGoal := map[*Player][3]float64{}
	pathClear := map[*Player]func([3]float32, [3]float32) bool{}
	type walkSample struct {
		at   [3]float64
		tick int
	}
	progress := map[*Player]walkSample{}
	var bridgeApproach bool
	goal := [3]float64{-92.25, 1.75, -100.5}
	step := func() {
		for slot, p := range players {
			if !p.hasBody {
				continue
			}
			at := p.feet()
			command := commands.Command{Frame: commandsOf(p) + 1, Subframe: commands.NoSubframe}
			if a.m.combat.IsDead(p) {
				p.TakeCommands([]commands.Command{command})
				continue
			}
			target := goal
			if a.m.objectivePhase(a.m.waves) != archives.PhaseBreach && !bridgeApproach {
				target[0] += float64(slot%2) * 1.5
				target[2] += float64(slot/2) * 1.5
			}
			balconyExit := [3]float64{-99.213867, 5.75, -89.800781}
			if bridgeApproach && at[1] > 5 && at[0] >= -107 && at[0] <= -96 && at[2] >= -96 && at[2] <= -85 &&
				across(at, balconyExit) > 0.5 {
				// A lagging player can still be on the breach balcony. Walk
				// away from the rail before looking for the route to the quay.
				target = balconyExit
			}
			for _, ally := range players {
				if ally != p && a.m.combat.IsDead(ally) {
					target = ally.feet()
					break
				}
			}
			sample := progress[p]
			if sample.tick == 0 || across(sample.at, at) > 0.75 {
				sample = walkSample{at, a.tick}
				progress[p] = sample
			}
			stalled := a.tick - sample.tick
			reach := 1.2
			if a.m.objectivePhase(a.m.waves) == archives.PhaseBreach {
				reach = 0.3
			} else if bridgeApproach {
				reach = 0.5
			}
			walking := across(at, target) > reach || !sameFloor(at, target)
			needsPath := paths[p] == nil || unitDist(plannedGoal[p], target) > 1.5 || walking && stalled > 0 && stalled%(driveStuck*2) == 0
			if needsPath && p.mover.Airborne() {
				if paths[p] != nil {
					throttle(float64(p.mover.Yaw), &command, at, paths[p][0])
				}
				command.Yaw, command.Pitch = p.mover.Yaw, p.mover.Pitch
				p.TakeCommands([]commands.Command{command})
				continue
			}
			if needsPath {
				floor.w = a.m.pathWorld() // frozen, spatially indexed current object geometry
				floor.radius, _ = p.mover.StanceHeight()
				path, found := floor.Way(at, target)
				if !found || len(path) == 0 {
					anchor := floor.walkAnchor(at)
					nearest, located := grid.Nearest(f32x3(anchor))
					ground, grounded := floor.w.Ground(float64(nearest.Point()[0]), float64(nearest.Point()[2]), float64(nearest.Point()[1])+0.35, float64(nearest.Point()[1])-0.7, floor.movementCategory())
					t.Logf("start anchor=%v nearest=%v/%v point=%v ground=%v/%v connection=%v", anchor, nearest, located, nearest.Point(), ground, grounded, floor.pathGeometry()(f32x3(anchor), nearest.Point()))
					ga, oka := floor.w.Ground(anchor[0], anchor[2], anchor[1]+0.35, anchor[1]-0.7, floor.movementCategory())
					t.Logf("start physical ground=%+v/%v radius%.3f", ga, oka, floor.radius)
					dx, dz := float64(nearest.Point()[0])-anchor[0], float64(nearest.Point()[2])-anchor[2]
					d := math.Hypot(dx, dz)
					for _, side := range []float64{0, -floor.radius, floor.radius} {
						for _, height := range []float64{0.5, 1.2} {
							o := [3]float64{anchor[0] - dz/d*side, max(ga.Y, ground.Y) + height, anchor[2] + dx/d*side}
							distance, tri, hit := floor.w.RayHit(o, [3]float64{dx / d, 0, dz / d}, d+floor.radius, floor.movementCategory(), nil)
							t.Logf("start side%.2f height%.2f hit%v distance%.3f tri%+v", side, height, hit, distance, tri)
						}
					}
					t.Fatalf("no ordinary walk from %v to %v at phase %d", at, target, a.m.objectivePhase(a.m.waves))
				}
				paths[p] = path
				plannedGoal[p] = target
				pathClear[p] = floor.pathGeometry()
			}
			path := paths[p]
			for len(path) > 1 && across(at, path[0]) < 0.7 && sameFloor(at, path[0]) &&
				pathClear[p](f32x3(at), f32x3(path[1])) {
				path = path[1:]
			}
			paths[p] = path
			aim := path[0]
			aim[1] += eyeHeight(p)
			fire := 0
			nearest := 35.0
			for _, unit := range madeFoes(a, p.team) {
				chest := madeChest(a, unit)
				if distance := unitDist(eyeOf(p), chest); distance < nearest && a.m.clearLine(eyeOf(p), chest, distance) {
					nearest, aim, fire = distance, chest, 1
					if p.hero.GUID == 0x02E00000000001A2 {
						fire = 2 // Moira's ordinary damage input
					}
				}
			}
			if p.hero.GUID == 0x02E00000000001A2 {
				for _, ally := range players {
					v := a.m.combat.VitalsOf(ally)
					if ally != p && !v.Dead() && v.Total() < v.MostTotal()*0.7 && across(at, ally.feet()) < 15 {
						aim, fire = eyeOf(ally), 1
						break
					}
				}
			}
			yaw, pitch := aimAt(eyeOf(p), aim)
			command.Yaw, command.Pitch = wrapYaw(int(math.Round(yaw))), int(math.Round(pitch))
			command.Buttons = fire
			if walking {
				throttle(yaw, &command, at, path[0])
				if stalled > driveStuck && a.tick%64 == 0 && !p.mover.Airborne() {
					command.Buttons |= commands.Jump
				} else if len(path) > 1 && sameFloor(at, path[0]) {
					scale := min(1, max(0.25, across(at, path[0])/0.6))
					command.Forward = int(math.Round(float64(command.Forward) * scale))
					command.Right = int(math.Round(float64(command.Right) * scale))
				}
			}
			if a.m.objectivePhase(a.m.waves) == archives.PhaseBreach && p.bodyScript.Comp.Running(0x144F) != nil && a.tick%32 < 4 {
				command.Buttons |= 4 // normal interact, consumed by the prompt graph
			}
			p.TakeCommands([]commands.Command{command})
		}
		a.run(0.016)
	}
	advance := func(seconds float64, done func() bool) {
		for until := a.now + seconds; a.now < until && !done() && !a.m.over(); {
			step()
		}
		if a.m.over() || !done() {
			var feet [][3]float64
			for _, p := range players {
				feet = append(feet, p.feet())
				path := paths[p]
				if len(path) > 3 {
					path = path[:3]
				}
				t.Logf("%s dead=%v, command=%+v, path=%v, revive=%v/%v", p.name, a.m.combat.IsDead(p), p.lastCommand, path,
					p.bodyScript.Comp.EntityVar(reviveProgress, false), p.bodyScript.Comp.EntityVar(reviveNeeded, false))
			}
			for _, u := range madeFoes(a, 0) {
				t.Logf("live %s at %v", u.Name(), a.unitFeet(u))
			}
			if a.m.objectivePhase(a.m.waves) == archives.PhaseBreach {
				for _, prop := range a.m.objects.Runners {
					if prop.Comp == nil {
						continue
					}
					if prompt := prop.Comp.Running(0x144E); prompt != nil {
						ctx := prompt.Context(nil)
						t.Logf("breach prompt %X at %v: radius=%v targets=%v", prop.Entity(), prop.Position,
							ctx.Var(expr.InstanceScope, 422), ctx.Var(expr.InstanceScope, 7566))
					}
				}
			}
			t.Fatalf("command-driven route stopped: phase %d, over %v, goal %v, players %v, live units %d",
				a.m.objectivePhase(a.m.waves), a.m.over(), goal, feet, livingUnits(a))
		}
	}
	t.Logf("initial Story positions: %v / %v / %v / %v", players[0].feet(), players[1].feet(), players[2].feet(), players[3].feet())
	advance(180, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseArming })
	advance(240, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseRendezvous })
	for _, index := range []int{1422, 1105, 472, 1668, 1606, 461, 834} {
		start, done := routeStop(t, a.m, index)
		goal = walkableIn(t, a.m, start)
		if index == 1105 {
			// This authored start area spans both the canal and the street.
			// The squad takes the street, keeping room for all four bodies.
			goal = [3]float64{4, -0.25, -66}
		}
		bridgeApproach = index == 1668
		if bridgeApproach {
			// Pass through the opening in the railing before turning south.
			// Keep the squad together through the turn instead of offsetting
			// some players into the railing on either side of the opening.
			for _, approach := range [][3]float64{{1.375, -0.25, -62.875}, {2.375, -0.25, -62.375}, {4.125, -0.25, -63.375}} {
				goal = approach
				clear(paths)
				advance(90, func() bool {
					for _, p := range players {
						if !a.m.combat.IsDead(p) && (across(p.feet(), goal) >= 0.75 || !sameFloor(p.feet(), goal)) {
							return done()
						}
					}
					return true
				})
			}
			goal = [3]float64{7, -0.4, -70}
			if !archives.Inside([]archives.Box{start}, goal) {
				t.Fatalf("quay approach %v is outside director %d", goal, index)
			}
		}
		clear(paths)
		advance(300, done)
		t.Logf("original director %d completed through player commands", index)
	}
	bridgeApproach = false
	goal = archives.Rendezvous
	clear(paths)
	advance(180, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseHold })
	advance(600, func() bool { return a.m.objectivePhase(a.m.waves) >= archives.PhaseDropship })
	goal = aboard // the boarding box 0x1457 counts, not the marker beside it
	clear(paths)
	for until := a.now + 180; a.now < until && !a.m.over(); {
		step()
	}
	if winner, named := a.m.wonBy(); !a.m.over() || !named || winner != 0 {
		t.Fatalf("ordinary boarding did not produce the original win: over %v winner %d/%v", a.m.over(), winner, named)
	}
}
