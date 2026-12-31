// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"openwatch/internal/game/guidname"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/testutil"
)

func uprisingBench(t *testing.T, geometry ...bool) (*bench, *Player) {
	t.Helper()
	a := newUprisingBench(t, geometry...)
	p := a.join(1, "A", 0)
	a.spawn(p)
	return a, p
}

// uprisingPhase is the stage of the objective director 0xD47 (its #59) once the mission has begun; -1 before, and when the
// director does not run.
func uprisingPhase(a *bench) int {
	if a.m.mode == nil || a.m.waves == nil || !a.m.waves.begun {
		return -1
	}
	inst := a.m.mode.Comp.Running(0xD47)
	if inst == nil {
		return -1
	}
	if v := inst.FindVar(expr.InstanceScope, 0x3B, false); v != nil && v.Value() != nil {
		return expr.Int(v.Value())
	}
	return -1
}

func newUprisingBench(t *testing.T, geometry ...bool) *bench {
	t.Helper()
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME for original Uprising graph verification")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	deps := *testDeps(t)
	deps.Log = parentRuleLog{t}
	deps.Rand = expr.NewRand(1)
	gameMap, ok := deps.Maps.Find(archives.UprisingMap, archives.UprisingMode, "Uprising", false, []int{4})
	if !ok {
		t.Fatal("the original Uprising Story map is unavailable")
	}
	if len(geometry) > 0 && geometry[0] {
		pathFile := filepath.Join(t.TempDir(), "game_path.txt")
		if err := os.WriteFile(pathFile, []byte(game), 0600); err != nil {
			t.Fatal(err)
		}
		library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), pathFile, deps.Graphs, parentRuleLog{t})
		if err != nil {
			t.Fatal(err)
		}
		mode := gameMap.ModeGUID
		library.WorldWhenReady(gameMap.MapGUID, gameMap.Name, &mode)
		library.Wait()
		if library.WorldWhenReady(gameMap.MapGUID, gameMap.Name, &mode) == nil {
			t.Fatal("original Uprising collision did not load")
		}
		deps.Collision = library
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(&deps, gameMap, 0x0630000000000029, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	return a
}

// storyWalk synchronizes the existing path service for an accelerated test.
// Production workers use wall-clock time; advancing simulated time while a
// search is pending would make the result depend on machine speed.
type storyWalk struct {
	goal                    [3]float64
	way                     [][3]float64
	next, planned, bestTick int
	best                    float64
}

func (d *storyWalk) toward(m *Match, at, goal [3]float64, tick int) [3]float64 {
	if d.way == nil || distance3(d.goal, goal) > driveRegoal || (tick-d.bestTick >= driveStuck && tick-d.planned >= driveReplan) {
		f := floor{w: m.pathWorld(), nav: m.navigation(), radius: 0.5, category: collision.Team0}
		way := [][3]float64{goal}
		clear := f.pathGeometry()
		if distance3(at, goal) > 4 || clear == nil || !clear(f32x3(at), f32x3(goal)) {
			if found, ok := f.Way(at, goal); ok && len(found) > 0 {
				way = found
			}
		}
		d.goal, d.way, d.next, d.planned = goal, way, 0, tick
		d.best, d.bestTick = math.Inf(1), tick
	}
	for d.next < len(d.way)-1 && distance3(at, d.way[d.next]) < driveWaypoint {
		d.next++
		d.best, d.bestTick = math.Inf(1), tick
	}
	to := d.way[d.next]
	if distance := distance3(at, to); distance < d.best-0.5 || math.IsInf(d.best, 1) {
		d.best, d.bestTick = distance, tick
	}
	return to
}

func TestUprisingStoryGraphRoute(t *testing.T) {
	runUprisingStoryRoute(t, false)
}

func runUprisingStoryRoute(t *testing.T, checkHackView bool) {
	t.Helper()
	if testing.Short() {
		t.Skip("drives ordinary player commands through the original mission")
	}
	a := newUprisingBench(t, true)
	p := a.join(1, "A", 0)
	var checkView func(int, uint32)
	if checkHackView {
		checkView = uprisingHackView(t, a, p)
	}
	a.spawn(p)
	players := []*Player{p}
	for i := 2; i <= 4; i++ {
		q := a.join(uint64(i), "Squad", 0)
		a.spawn(q)
		players = append(players, q)
	}
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	if a.m.stage() != 2 || !p.hasBody {
		t.Fatal("mission never reached play")
	}
	seen := map[uint32]bool{}
	walks := map[*Player]*storyWalk{}
	type walkProgress struct {
		at   [3]float64
		tick int
	}
	progress := map[*Player]walkProgress{}
	lastPhase := -1
	lastTerminal := uint32(0)
	var checks int
	nextFinalAudit := 0.0
	nextProgress := 0.0
	var resultView *clientview.Client
	for elapsed := 0.0; elapsed < 1400 && !a.m.over(); elapsed += 0.016 {
		phase := uprisingPhase(a)
		if phase != lastPhase {
			t.Logf("original objective phase%d at%.1fs", phase, elapsed)
			lastPhase = phase
		}
		if phase == 4 && resultView == nil {
			resultView = viewOf(t, a, p)
		}
		if phase == 4 && elapsed >= nextFinalAudit {
			var bosses []string
			for _, e := range a.m.madeSet().Entities() {
				if e.Body && e.Hero == 0x02E000000000013E {
					bosses = append(bosses, fmt.Sprintf("%X health%v dead%v at%v", e.ID, e.PoolsNow(), e.Died(), e.Position))
				}
			}
			t.Logf("final objective at%.1fs: %v", elapsed, bosses)
			for _, inst := range a.m.mode.Comp.Instances() {
				if inst.Stopped || (inst.Graph.Index != 0xE05 && inst.Graph.Index != 0xD1C) {
					continue
				}
				values := map[int]expr.Value{}
				for _, id := range []int{889, 1629, 7310, 8370, 8398, 8399, 8744, 9488, 9961, 9985, 9987} {
					if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
						values[id] = v.Value()
					}
				}
				var on []int
				for _, state := range inst.States() {
					if state.Active {
						on = append(on, state.Node.Pos)
					}
				}
				t.Logf("final helper%X instance%d on%v vars%v", inst.Graph.Index, inst.ID, on, values)
			}
			for _, q := range players {
				if drive := walks[q]; drive != nil && drive.next < len(drive.way) {
					at, to := q.feet(), drive.way[drive.next]
					dx, dz := to[0]-at[0], to[2]-at[2]
					length := math.Hypot(dx, dz)
					if length > 0 {
						distance, tri, hit := a.m.collisionWorld().RayHit([3]float64{at[0], at[1] + 0.8, at[2]}, [3]float64{dx / length, 0, dz / length}, math.Min(3, length), collision.Team0, nil)
						t.Logf("walker hero%X at%v next%v dead%v ray%v distance%.3f object%X tri%d", q.hero.GUID, at, to, a.m.combat.IsDead(q), hit, distance, tri.Object, tri.Number)
					}
				}
			}
			nextFinalAudit = elapsed + 30
		}
		if phase > 0 {
			if len(seen) != 3 {
				t.Fatalf("hack sequence visited %d terminals", len(seen))
			}
			if checkView != nil {
				if checks != 3 {
					t.Fatalf("received %d terminal transitions, want 3", checks)
				}
				a.run(0.5)
				checkView(3, 0)
				return
			}
		}
		var goal [3]float64
		goalSet := false
		if inst := a.m.mode.Comp.Running(0xD48); inst != nil {
			if v := inst.FindVar(expr.InstanceScope, 9451, false); v != nil {
				var target uint32
				switch x := v.Value().(type) {
				case expr.Entity:
					target = x.ID
				case expr.Array:
					if len(x) > 0 {
						target = expr.ToEntity(x[0])
					}
				}
				if r := a.m.objects.Runner(target); r != nil {
					goal, goalSet = r.Position, true
					if checkView != nil && lastTerminal != target {
						a.run(0.5)
						checkView(checks, target)
						checks++
						lastTerminal = target
					}
					for _, q := range players {
						if !a.m.combat.IsDead(q) && flat(q.feet(), goal) < 3 {
							seen[target] = true
						}
					}
				}
			}
		}
		if phase >= 1 && phase <= 3 {
			for _, r := range a.m.objects.Runners {
				if r.Routed() && !r.Gone && r.Comp != nil && r.Comp.Running(0xD57) != nil {
					var tangent [3]float32
					goal, tangent, _ = r.Pose()
					if phase == 3 {
						// Follow beside the cart as the route turns.
						goal[0] += 2 * float64(tangent[2])
						goal[2] -= 2 * float64(tangent[0])
					} else {
						goal[0] += 2
					}
					goalSet = true
					break
				}
			}
		}
		if phase == 4 {
			best := math.Inf(1)
			for _, e := range a.m.madeSet().Entities() {
				// E05's final objective configures Orisa's hero prototype
				// (13E) with controller 196C. The squad prioritizes those
				// objective enemies over surviving optional early waves.
				if !e.Body || e.Died() || a.m.madeTeam(e) != 1 || e.Hero != 0x02E000000000013E {
					continue
				}
				at := [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
				if d := flat(p.mover.Position, at); d < best {
					best = d
					goal = at
					goal[2] -= 3
					goalSet = true
				}
			}
			if !goalSet {
				// Later final waves are proximity-gated. Follow the current
				// original helper's configured point, rather than waiting at
				// the previous enemy after it died.
				for _, inst := range a.m.mode.Comp.Instances() {
					if inst.Stopped || inst.Graph.Index != 0xD1C {
						continue
					}
					hero := inst.FindVar(expr.InstanceScope, 8398, false)
					if hero == nil || hero.Value() != (expr.Asset{GUID: 0x02E000000000013E}) {
						continue
					}
					for _, id := range []int{1629, 8370} {
						v := inst.FindVar(expr.InstanceScope, id, false)
						if v == nil {
							continue
						}
						switch value := v.Value().(type) {
						case expr.Vec3:
							goal, goalSet = [3]float64{value.X, value.Y, value.Z}, true
						case expr.Entity:
							if point, known := a.m.mode.Point(value.ID); known {
								goal, goalSet = [3]float64{point.X, point.Y, point.Z}, true
							}
						}
						if goalSet {
							break
						}
					}
					if goalSet {
						break
					}
				}
			}
		}
		if goalSet {
			// The living squad returns to a downed teammate and lets the
			// original revive graph act. A dead pawn is never repositioned.
			for _, q := range players {
				if a.m.combat.IsDead(q) {
					goal = q.mover.Position
					break
				}
			}
			if world := a.m.collisionWorld(); world != nil {
				if ground, known := world.Ground(goal[0], goal[2], goal[1]+1, goal[1]-3, collision.Team0); known {
					goal[1] = ground.Y
				}
			}
		}
		if elapsed >= nextProgress {
			t.Logf("driven squad at%.1fs phase%d leader%v goal%v active%v", elapsed, phase, p.feet(), goal, goalSet)
			if phase == 2 {
				// D4A initializes the four-minute defence timer at #1303.
				if timer := a.m.mode.Comp.EntityVar(1303, false); timer != nil {
					t.Logf("payload defence remaining: %.1fs", expr.Float(timer.Value()))
				}
			}
			nextProgress = elapsed + 30
		}
		for _, p := range players {
			if a.m.combat.IsDead(p) {
				continue
			}
			c := commands.Command{Frame: p.lastCommand.Frame + 1, Subframe: commands.NoSubframe}
			best := 30.0
			for _, e := range a.m.madeSet().Entities() {
				if !e.Body || e.Died() || a.m.madeTeam(e) != 1 {
					continue
				}
				at := e.Position
				aim := [3]float64{at.X, at.Y + a.m.bodyMiddle(e.ID), at.Z}
				if hp, known := (searchWorld{a.m}).HardPoint(e.ID, guidname.HardPointTarget); known {
					aim = hp
				}
				dx, dy, dz := aim[0]-p.mover.Position[0], aim[1]-p.mover.Position[1]-eyeHeight(p), aim[2]-p.mover.Position[2]
				if d := math.Hypot(dx, dz); d < best {
					best = d
					c.Yaw = int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi)))
					c.Pitch = int(math.Round(-math.Atan2(dy, d) * 65536 / (2 * math.Pi)))
					c.Buttons = commands.Fire
				}
			}
			if ammo(p) == 0 {
				c.Buttons = btnReload
			}
			if p.hero.GUID == 0x02E0000000000004 {
				missing := 0.0
				for _, q := range players {
					if q == p || a.m.combat.IsDead(q) {
						continue
					}
					if v := a.m.combat.Vitals(q.body); v != nil {
						lost := v.Most[0] + v.Most[1] + v.Most[2] - v.Now[0] - v.Now[1] - v.Now[2]
						if lost > missing {
							missing = lost
							at := q.mover.Position
							dx, dy, dz := at[0]-p.mover.Position[0], at[1]+1-p.mover.Position[1]-eyeHeight(p), at[2]-p.mover.Position[2]
							c.Yaw = int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi)))
							c.Pitch = int(math.Round(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)))
							c.Buttons = commands.Fire
						}
					}
				}
			}
			// A payload or route point directly below a balcony is still
			// a walk away. Check the full waypoint distance before stopping.
			reach := 1.25
			if phase == 2 {
				// Hold beside the deployed payload during its defence timer.
				reach = 2
			}
			if goalSet && distance3(p.feet(), goal) > reach {
				drive := walks[p]
				if drive == nil {
					drive = &storyWalk{}
					walks[p] = drive
				}
				to := drive.toward(a.m, p.feet(), goal, a.tick)
				dx, dz := to[0]-p.feet()[0], to[2]-p.feet()[2]
				if dx != 0 || dz != 0 {
					if c.Buttons == 0 {
						c.Yaw = wayYaw(dx, dz)
					}
					yaw := float64(c.Yaw) * 2 * math.Pi / 65536
					forward, right := dx*math.Sin(yaw)+dz*math.Cos(yaw), -dx*math.Cos(yaw)+dz*math.Sin(yaw)
					scale := 127 / math.Max(math.Abs(forward), math.Abs(right))
					c.Forward, c.Right = int(math.Round(forward*scale)), int(math.Round(right*scale))
				}
				last, known := progress[p]
				if !known || flat(last.at, p.feet()) > 0.5 {
					progress[p] = walkProgress{p.feet(), a.tick}
				} else if a.tick-last.tick > 124 && a.tick%62 == 0 {
					c.Buttons |= commands.Jump
				}
			}
			p.TakeCommands([]commands.Command{c})
		}
		a.run(0.016)
	}
	if team, named := a.m.wonBy(); a.m.over() && named && team == 0 && len(seen) == 3 {
		if resultView == nil {
			t.Fatal("the squad won without reaching the final fight")
		}
		checkUprisingResult(t, a, resultView)
		return
	}
	var failure expr.Value
	if root := a.m.mode.Comp.Running(0xD28); root != nil {
		if v := root.FindVar(expr.InstanceScope, 10111, false); v != nil {
			failure = v.Value()
		}
	}
	t.Fatalf("Story route stopped: stage %d phase %d terminals %d dead %v D28 variable10111=%v", a.m.stage(), uprisingPhase(a), len(seen), a.m.combat.IsDead(p), failure)
}

func TestUprisingOriginalGraphLosesOnAFullSquadWipe(t *testing.T) {
	a, p := uprisingBench(t)
	view := viewOf(t, a, p)
	a.ackDelay(p, pingTrip, nil)
	players := []*Player{p}
	for i := 2; i <= 4; i++ {
		q := a.join(uint64(i), "Squad", 0)
		a.spawn(q)
		players = append(players, q)
	}
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	if a.m.stage() != 2 {
		t.Fatal("original selection did not enter play")
	}
	a.run(4)
	for _, q := range players {
		a.m.combat.Kill(q, nil)
	}
	a.run(3)
	team, named := a.m.wonBy()
	if !a.m.over() || a.m.stage() != 3 || !named || team != 1 {
		t.Fatalf("wipe: over%v stage%d winner%d(%v)", a.m.over(), a.m.stage(), team, named)
	}
	checkUprisingResult(t, a, view)
}

func checkUprisingResult(t *testing.T, a *bench, view *clientview.Client) {
	t.Helper()
	const resultBannerGraph = 0x27F
	var bannerSeen bool
	for deadline := a.now + 60; a.now < deadline && !a.m.played; {
		bannerSeen = bannerSeen || view.Instance(GameModeEntity, resultBannerGraph) != 0
		a.run(0.25)
	}
	if !bannerSeen {
		t.Error("the client did not receive the result banner")
	}
	if !a.m.played || !a.m.Finished() {
		t.Error("the authored result sequence never allowed a return to the lobby")
	}
}

func TestUprisingPayloadScriptDamageReachesTheOriginalLossGraph(t *testing.T) {
	a, _ := uprisingBench(t)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	if a.m.stage() != 2 {
		t.Fatal("mission never reached play")
	}
	var payload uint32
	for _, r := range a.m.objects.Runners {
		if r.Comp.Running(0xD57) != nil {
			payload = r.Entity()
			break
		}
	}
	if payload == 0 {
		t.Fatal("original payload graph missing")
	}
	if pools, known := a.m.scriptPools(payload); !known || pools.Most[0] != 10000 || pools.Now[0] != 10000 {
		t.Fatalf("authored payload pools%+v known%v", pools, known)
	}
	if !a.m.scriptHealth(payload, -10000) {
		t.Fatal("payload script damage was not accepted")
	}
	a.run(5)
	if team, named := a.m.wonBy(); !a.m.over() || !named || team != 1 {
		t.Fatalf("payload destruction: over%v winner%d(%v)", a.m.over(), team, named)
	}
}

func TestUprisingRunsItsOriginalController(t *testing.T) {
	a, p := uprisingBench(t)
	if a.m.mode == nil || a.m.mode.Graph != 0xD28 {
		t.Fatal("original Uprising mode graph D28 is not running")
	}
	if p.controller == nil || p.controller.Comp.Running(0xD2A) == nil {
		t.Fatal("Uprising does not run its original D2A controller")
	}
}

func TestUprisingOriginalGraphsReachTheFirstObjective(t *testing.T) {
	a, p := uprisingBench(t)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	if a.m.stage() != 2 || !p.hasBody {
		t.Fatalf("stage %d, body %v after original movie and selection", a.m.stage(), p.hasBody)
	}
	if a.m.mode.Comp.Running(0xD47) == nil || a.m.mode.Comp.Running(0xD48) == nil {
		t.Fatal("original first-objective graphs D47/D48 did not start")
	}
	found := false
	for _, o := range a.m.deps.Objects.Markers(archives.UprisingMap, archives.UprisingMode) {
		if slices.Contains(o.Tags, uint64(0x0D600000000003D1)) {
			found = true
			comp := a.m.componentOf(o.Entity())
			if comp == nil || comp.Running(0xD56) == nil {
				t.Fatal("first hack target has no original D56 graph")
			}
		}
	}
	if !found {
		t.Fatal("original first hack target tag is missing")
	}
}
