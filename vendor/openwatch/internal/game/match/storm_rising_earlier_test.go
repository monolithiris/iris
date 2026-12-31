// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

func TestInstalledStormRisingReachesStoryPlay(t *testing.T) {
	a, _ := stormRisingStory(t)
	if !a.m.playing() {
		t.Fatal("Storm Rising did not reach play")
	}
}

func stormRisingStory(t *testing.T) (*bench, *Player) {
	t.Helper()
	a, p := newStormRisingStory(t)
	startStormRisingStory(t, a, p)
	return a, p
}

func startStormRisingStory(t *testing.T, a *bench, p *Player) {
	t.Helper()
	a.spawn(p)
	for waited := 0.0; waited < 140 && (a.m.waves == nil || !a.m.waves.begun); waited += 0.5 {
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			stormCommand(a, p, skipButton, 30)
			continue
		}
		a.pickLineup()
		a.run(0.5)
	}
	if !p.hasBody || !a.m.playing() || a.m.waves == nil || !a.m.waves.begun {
		t.Fatalf("Storm Rising did not reach play: stage %d, body %v", a.m.stage(), p.hasBody)
	}
}

func newStormRisingStory(t *testing.T) (*bench, *Player) {
	t.Helper()
	return stormRisingStoryCard(t, guidname.CardStormRisingStoryNormal)
}

func stormRisingStoryCard(t *testing.T, card uint64) (*bench, *Player) {
	t.Helper()
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect local game data")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	deps := *testDeps(t)
	deps.Log = parentRuleLog{t}
	world, ok := deps.Maps.Find(archives.StormRisingMap, archives.StormRisingMode, "Storm Rising", false, []int{4})
	if !ok {
		t.Fatal(deps.Maps.WhyNotHosted(archives.StormRisingMode, "Storm Rising", false, []int{4}))
	}
	if dir := os.Getenv("SP2_COLDIR"); dir != "" {
		if _, err := os.Stat(filepath.Join(dir, "0AFE.col")); err != nil {
			t.Fatal(err)
		}
		var err error
		deps.Collision, err = collision.NewLibrary(testutil.DataDir(t), dir, "", deps.Graphs, deps.Log)
		if err != nil {
			t.Fatal(err)
		}
		if deps.Collision.WorldFor(world.MapGUID, world.Name, false, &world.ModeGUID) == nil {
			t.Fatal("Havana collision did not load")
		}
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	a.m = New(&deps, world, card, nil)
	p := a.join(1, "Story", 0)
	return a, p
}

func TestInstalledStormRisingHeavyAssaultUsesDifficultyHealth(t *testing.T) {
	for _, difficulty := range []struct {
		name   string
		card   uint64
		health float64
	}{
		// The body's E62 grants 4000 HP; 143A adds the amount for this difficulty.
		{"Normal", guidname.CardStormRisingStoryNormal, 6000},
		{"Hard", guidname.CardStormRisingStoryHard, 7000},
		{"Expert", guidname.CardStormRisingStoryExpert, 9000},
		{"Legendary", guidname.CardStormRisingStoryLegendary, 11000},
	} {
		t.Run(difficulty.name, func(t *testing.T) {
			a, p := stormRisingStoryCard(t, difficulty.card)
			startStormRisingStory(t, a, p)
			at := p.feet()
			at[0] += 5
			unit := a.stormMake(guidname.HeroHeavyAssault, at, p.feet())
			if unit == nil {
				t.Fatal("could not make the Heavy Assault")
			}
			a.run(0.2)
			v := a.m.combat.Vitals(unit.ID)
			if v == nil {
				t.Fatal("Heavy Assault has no health record")
			}
			if v.MostTotal() != difficulty.health {
				t.Fatalf("Heavy Assault has %.0f max HP, want %.0f", v.MostTotal(), difficulty.health)
			}
		})
	}
}

func TestInstalledStormRisingSendsTheGarageUnitsHealthPlate(t *testing.T) {
	a, viewer := stormRisingStory(t)
	a.run(3)
	units := a.stormUnits()
	if len(units) == 0 {
		t.Fatal("the garage did not spawn any Talon units")
	}
	for _, unit := range units {
		if unit.Hero != guidname.HeroTrooper {
			continue
		}
		in := unit.Component().Running(0xD24)
		if in == nil || in.State(57) == nil || !in.State(57).Active {
			t.Fatal("the Trooper's health plate remained off")
		}
		copy := newClientCopies(t, a, viewer, map[uint32]uint64{unit.ID: unit.Hero})
		for range 90 {
			a.m.RemoteMovements(viewer)
			a.step()
			copy.apply()
		}
		if !copy.on(unit.ID, 0xD24, 57) {
			t.Fatal("the client did not receive the troop health plate state")
		}
		return
	}
	t.Fatal("no Trooper among the garage units")
}

func TestInstalledStormRisingGarageSpawnsClearOfWorldGeometry(t *testing.T) {
	a, _ := stormRisingStory(t)
	world := a.m.baseWorld()
	if world == nil {
		t.Skip("set SP2_COLDIR to check the authored Havana spawn points against collision")
	}
	seen := map[uint32]bool{}
	a.onTick = func() {
		for _, unit := range a.stormUnits() {
			if seen[unit.ID] || unit.Mover() == nil {
				continue
			}
			seen[unit.ID] = true
			capsule := unit.Mover().Capsule()
			if !contacts.CapsuleFree(world.CastEngine(), capsule.A, capsule.B, capsule.Radius, collision.Team1) {
				t.Errorf("%s spawned inside static collision at %v", unit.Name(), a.unitFeet(unit))
			}
			if reason := a.m.inKillMarker(a.unitFeet(unit)); reason != "" {
				t.Errorf("%s spawned in kill marker %s at %v", unit.Name(), reason, a.unitFeet(unit))
			}
		}
	}
	a.run(2)
	if len(seen) == 0 {
		t.Fatal("no scripted garage units to test")
	}
}

func TestInstalledStormRisingStartsItsStreetEncounter(t *testing.T) {
	a, _ := stormRisingStory(t)
	a.run(3)
	if phase := stormObjective(t, a); phase != 0 {
		t.Fatalf("expected the garage objective, got %d", phase)
	}
	units := a.stormUnits()
	if len(units) == 0 {
		t.Fatal("the garage objective never spawned its Talon units")
	}
	positions := make([][3]float64, len(units))
	for i, unit := range units {
		positions[i] = a.unitFeet(unit)
	}
	a.run(8)
	if now := a.stormUnits(); len(now) != len(units) {
		t.Fatalf("Talon reinforced the street while the player was in the garage: %d -> %d", len(units), len(now))
	}
	for i, u := range units {
		_, _, fired := a.m.combat.LastWeaponSound(u.ID)
		if across(positions[i], a.unitFeet(u)) > 0.5 || fired {
			t.Fatal("Talon moved or fired while the garage objective was still active")
		}
	}
}

func TestInstalledStormRisingGunshipFollowsMapRouteAndDropsPassenger(t *testing.T) {
	a, p := stormRisingStory(t)
	openStormGarage(t, a, p)
	w := a.m.waves
	eco, ok := a.m.deps.Graphs.Record(0x0AB0000000000008)
	if !ok {
		t.Fatal("missing Talon ecology")
	}
	for id, marker := range a.m.modePlay.points {
		if !slices.Contains(marker.Tags, uint64(0x0D6000000000070E)) {
			continue
		}
		at := [3]float64{marker.Position.X, marker.Position.Y, marker.Position.Z}
		v := a.m.launchSpawnFlight(w, eco, spawnJobPlace{position: at, entity: id, vehicle: true})
		if v == nil || v.body != guidname.EntityGunship {
			t.Fatal("authored Gunship and its approach/exit splines did not resolve")
		}
		e := a.m.madeSet().Get(v.entity)
		start := e.Position
		u := a.stormMake(guidname.HeroTrooper, [3]float64{start.X, start.Y, start.Z}, p.feet())
		if u == nil {
			t.Fatal("could not make the passenger")
		}
		a.m.boardSpawnFlight(w, v, u.ID, 0, at)
		a.run(0.5)
		if e.Position == start || len(w.spawning.flightRiders[v]) != 1 {
			t.Fatal("vehicle did not move with its passenger")
		}
		waitArchives(t, a, 25, func() bool { return len(w.spawning.flightRiders[v]) == 0 }, "authored flight drop-off")
		a.run(2)
		if u.Died() || math.Abs(a.unitFeet(u)[1]-at[1]) > 4 {
			t.Fatalf("passenger did not reach the drop-off ground alive: %v", a.unitFeet(u))
		}
		waitArchives(t, a, 25, func() bool { return e.Gone() }, "authored exit flight")
		return
	}
	t.Fatal("missing authored Gunship spawner on Havana")
}

// The Heavy Assault on its made controller fires from beyond 7 m once its target is within its engage state's reach (its
// controller's engine reads the reach from the data; the AI player's hand helper aimEngaged pressed fire at any range).
func TestInstalledStormRisingHeavyAssaultFiresAtRange(t *testing.T) {
	a, p := stormRisingStory(t)
	openStormGarage(t, a, p)
	a.m.base = collision.NewWorld(blockTriangles(block{440, 540, -1, 0, 440, 540}), nil, nil, "minigun lane", nil)
	p.mover.Relocate([3]float64{480, 0, 495})
	unit := a.stormMake(guidname.HeroHeavyAssault, [3]float64{480, 0, 480}, p.feet())
	if unit == nil || a.unitControl(unit) == nil {
		t.Fatal("Heavy Assault has no made controller")
	}
	engine, _, _ := a.m.made.AIOf(unit.ID)
	var within float64
	for until := a.now + 3; a.now < until && within == 0; {
		a.run(0.1)
		if reach, ok := engine.EngageReach(); ok {
			within = reach
		}
	}
	if within <= 8 {
		t.Fatalf("the Heavy Assault's engage reach is %.1f m", within)
	}
	p.mover.Relocate([3]float64{480, 0, 480 + within - 1})
	for until := a.now + 8; a.now < until && unitDist(a.unitFeet(unit), p.feet()) > 7; {
		a.run(0.1)
		if _, _, fired := a.m.combat.LastWeaponSound(unit.ID); fired && unitDist(a.unitFeet(unit), p.feet()) > 7 {
			return
		}
	}
	t.Fatalf("Heavy Assault did not fire before closing to %.1f m (reach %.1f, target %08X, holds %v)", unitDist(a.unitFeet(unit), p.feet()),
		within, a.unitTarget(unit), unit.ButtonsHeld())
}

func TestInstalledStormRisingTrooperUsesAuthoredDamageFamily(t *testing.T) {
	a, p := stormRisingStory(t)
	openStormGarage(t, a, p)
	a.m.base = collision.NewWorld(blockTriangles(block{440, 540, -1, 0, 440, 540}), nil, nil, "rifle lane", nil)
	p.mover.Relocate([3]float64{480, 0, 490})
	unit := a.stormMake(guidname.HeroTrooper, [3]float64{480, 0, 480}, p.feet())
	if unit == nil || a.unitControl(unit) == nil {
		t.Fatal("could not make a Trooper on its made controller")
	}
	before := a.m.combat.VitalsOf(p).Total()
	a.run(4)
	if got := a.m.unitDPSFamily(unit.ID); got != 0x0D80000000002C24 {
		t.Fatalf("Trooper joined DPS family %016X", got)
	}
	if _, _, fired := a.m.combat.LastWeaponSound(unit.ID); !fired {
		t.Fatal("the authored Trooper never fired")
	}
	// 197B n123 caps one attacker at 5 DPS on Normal before any
	// graph multiplier or distance falloff. Count actual health lost.
	if damage := before - a.m.combat.VitalsOf(p).Total(); damage <= 0 || damage > 25 {
		t.Fatalf("Trooper dealt %.1f damage in four seconds with one attacker", damage)
	}
}

func TestInstalledStormRisingAmbushWaitsForSightOrGunfire(t *testing.T) {
	for _, bySound := range []bool{false, true} {
		name := "forward sight"
		if bySound {
			name = "gunfire behind"
		}
		t.Run(name, func(t *testing.T) {
			a, p := stormRisingStory(t)
			a.m.combat.SetInvincible(p.body, nil, true)
			a.run(2)
			unit := a.stormUnits()[0]
			openStormGarage(t, a, p)
			a.run(1)
			ambush := stormAmbush(t, a, unit)
			if a.unitTarget(unit) != 0 {
				t.Fatal("opening the garage alerted a distant ambush unit")
			}
			a.m.base = collision.NewWorld(blockTriangles(block{440, 540, -1, 0, 440, 540}), nil, nil, "ambush lane", nil)
			a.m.putSpawned(unit, [3]float64{480, 0, 480}, 0)
			p.mover.Relocate([3]float64{480, 0, 465})
			a.run(0.5)
			if ambush.Stopped || a.unitTarget(unit) != 0 {
				t.Fatal("Talon detected the silent player behind it from 15 m")
			}
			if bySound {
				for range 60 {
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: commands.Fire, Yaw: -32768}})
					a.step()
				}
				if _, fired := a.m.combat.LastVolleyTick(p.entity); !fired {
					t.Fatal("the player's weapon never fired")
				}
			} else {
				p.mover.Relocate([3]float64{480, 0, 495})
				a.run(1)
			}
			if !ambush.Stopped || a.unitTarget(unit) != p.body {
				t.Fatalf("Talon stayed in ambush or failed to acquire the exposed player: stopped %v, target %08X", ambush.Stopped, a.unitTarget(unit))
			}
		})
	}
}

// stormAmbush is the ambush graph 0x162B a unit's made controller runs: a request's controller dispatch launches it (0x1B31 n1
// m_extraControllerScripts, DATA).
func stormAmbush(t *testing.T, a *bench, unit *entities.Entity) *runtime.Instance {
	t.Helper()
	if c := a.unitControl(unit); c != nil && c.Component() != nil {
		if inst := c.Component().Running(0x162B); inst != nil {
			return inst
		}
	}
	t.Fatalf("%s has no active authored ambush", unit.Name())
	return nil
}

func TestInstalledStormRisingAmbushHearsDistantProjectiles(t *testing.T) {
	for _, shot := range []struct {
		name    string
		hero    uint64
		offset  float64
		ledge   float64
		hit     bool
		alerted bool
	}{
		{"shuriken direct hit", guidname.HeroGenji, 0, 0, true, true},
		{"shuriken near miss", guidname.HeroGenji, 3, 0, false, true},
		{"shuriken wide miss", guidname.HeroGenji, 9, 0, false, false},
		{"blaster hit on a ledge", guidname.HeroMercy, 0, 2, true, true},
	} {
		t.Run(shot.name, func(t *testing.T) {
			a, p := newStormRisingStory(t)
			a.spawn(p)
			for until := a.now + 20; a.now < until && a.m.skipPanel(p) == nil; {
				a.run(0.25)
			}
			if a.m.skipPanel(p) == nil {
				t.Fatal("the opening movie did not start")
			}
			stormCommand(a, p, skipButton, 150)
			for until := a.now + 15; a.now < until && !p.hasBody; {
				if a.m.lineupAcceptsPicks() && !p.picked.IsSet() {
					a.pick(p, shot.hero)
				}
				a.run(0.25)
			}
			if !p.hasBody || p.hero.GUID != shot.hero {
				t.Fatal("could not spawn the shooter")
			}
			a.run(2)
			openStormGarage(t, a, p)
			units := a.stormUnits()
			if len(units) < 2 {
				t.Fatal("the garage did not spawn the Talon pair")
			}
			unit, ally := units[0], units[1]
			ambush, relay := stormAmbush(t, a, unit), stormAmbush(t, a, ally)
			// Give the live garage pair a clear shot lane away from the map's
			// walls. The shooter is beyond both vision and muzzle hearing,
			// and the second listener is close enough only for the alert relay.
			triangles := blockTriangles(block{440, 540, -1, 0, 440, 540})
			if shot.ledge > 0 {
				triangles = append(triangles, blockTriangles(block{513, 525, 0, shot.ledge, 475, 485})...)
			}
			a.m.base = collision.NewWorld(triangles, nil, nil, "projectile lane", nil)
			p.mover.Relocate([3]float64{480, 0, 480})
			a.m.putSpawned(unit, [3]float64{515, shot.ledge, 480}, unit.Yaw*180/math.Pi)
			a.m.putSpawned(ally, [3]float64{515, 0, 468}, ally.Yaw*180/math.Pi)
			if shot.hero == guidname.HeroMercy {
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Action: 2}})
				a.run(0.8)
			}
			a.run(0.25)
			hearing := ambush.FindVar(expr.InstanceScope, 0x51EA, false)
			engine, _, _ := a.m.made.AIOf(unit.ID)
			allyEngine, _, _ := a.m.made.AIOf(ally.ID)
			if hearing == nil || engine == nil || allyEngine == nil || !engine.Listens() || !allyEngine.Listens() ||
				ambush.Stopped || relay.Stopped || unitDist(p.feet(), a.unitFeet(unit)) <= expr.Float(hearing.Value()) {
				t.Fatal("the pair can already hear or see the shooter")
			}
			vitals := a.m.combat.Vitals(unit.ID)
			before := vitals.Total()
			target := a.unitFeet(unit)
			target[1] += 1.25
			target[2] += shot.offset
			yaw, pitch := aimAt(eyeOf(p), target)
			for frame := range 95 {
				buttons := 0
				if frame < 4 {
					buttons = commands.Fire
				}
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe,
					Buttons: buttons, Yaw: wrapYaw(int(math.Round(yaw))), Pitch: int(math.Round(pitch))}})
				a.step()
			}
			if _, fired := a.m.combat.LastVolleyTick(p.entity); !fired {
				t.Fatal("the player did not fire")
			}
			if damaged := vitals.Total() < before; damaged != shot.hit {
				t.Fatalf("projectile changed health from %.1f to %.1f, want damage %v", before, vitals.Total(), shot.hit)
			}
			if ambush.Stopped != shot.alerted || relay.Stopped != shot.alerted {
				t.Fatalf("shot ended the ambush on unit %v and ally %v, want both %v", ambush.Stopped, relay.Stopped, shot.alerted)
			}
		})
	}
}

func TestInstalledStormRisingAmbushFollowsItsStagingOrder(t *testing.T) {
	a, p := stormRisingStory(t)
	a.run(2)
	units := a.stormUnits()
	unit := units[0]
	openStormGarage(t, a, p)
	p.mover.Relocate([3]float64{-105.5, 4, -78.9})
	start := a.unitFeet(unit)
	// The actual street director can order the second Trooper into the
	// same small test area. Give this independent order its own approach.
	a.m.putSpawned(units[1], [3]float64{start[0] - 8, start[1], start[2] + 8}, units[1].Yaw*180/math.Pi)
	control := a.unitControl(unit)
	graph := a.m.deps.Graphs.Graph(0x19BD)
	if control == nil || control.Component() == nil || graph == nil {
		t.Fatal("the Talon staging or ambush graphs are unavailable")
	}
	comp := control.Component()
	ambush := stormAmbush(t, a, unit)
	comp.Launch(runtime.Launch{Graph: graph, Policy: runtime.LaunchAnother,
		Schema: []runtime.VarValue{{Scope: expr.InstanceScope, ID: 0x1381, Value: true}}, Sender: GameModeEntity})
	var goal [3]float64
	eye := a.unitFeet(unit)
	eye[1] += 1.4
	for _, offset := range [][2]float64{{3, 0}, {-3, 0}, {0, 3}, {0, -3}} {
		near := [3]float64{start[0] + offset[0], start[1], start[2] + offset[1]}
		if at, ok := a.m.groundUnder(near); ok && a.m.clearLine(eye, [3]float64{at[0], at[1] + 1.4, at[2]}, 3.1) {
			goal = at
			break
		}
	}
	if goal == ([3]float64{}) {
		t.Fatal("no nearby point for the staging order")
	}
	// Same addressed message and positional argument as director 1B31 n84 (0xC69, its .4E7 the point).
	a.m.deliverFromMode(control.ID, 0x0240000000000C69, &runtime.Params{ByID: map[int]expr.Value{
		0x4E7: expr.Vec3{X: goal[0], Y: goal[1], Z: goal[2]},
	}}, GameModeEntity)
	for until := a.now + 8; a.now < until && comp.Running(0x19BD) != nil; {
		a.run(0.1)
	}
	// 19BD n8 samples a 1 m ring around the position; the walkable voxel
	// can be slightly off that ring. n7's arrival ends the staging graph.
	staging := comp.Running(0x19BD)
	if across(start, a.unitFeet(unit)) < 1 || across(a.unitFeet(unit), goal) > 1.75 || ambush.Stopped || staging != nil {
		var active []int
		if staging != nil {
			for _, state := range staging.States() {
				if state.Active {
					active = append(active, state.Node.Pos)
				}
			}
		}
		t.Fatalf("Talon moved from %v to %v with staging order %v, destination %+v, ambush stopped %v, staging running %v (active positions %v)",
			start, a.unitFeet(unit), goal, a.m.madeGoals[unit.ID], ambush.Stopped, staging != nil, active)
	}
}

func TestInstalledStormRisingStageWalkKeepsAlliesApart(t *testing.T) {
	a, p := stormRisingStory(t)
	openStormGarage(t, a, p)
	triangles := blockTriangles(block{440, 540, -1, 0, 440, 540})
	triangles = append(triangles, blockTriangles(block{478, 479.5, 0, 4, 478, 491})...)
	triangles = append(triangles, blockTriangles(block{483, 484, 0, 4, 478, 491})...)
	a.m.base = collision.NewWorld(triangles, nil, nil, "staging corridor", nil)
	a.m.deps.Collision = nil // use the fixture floor, outside Havana's navigation.
	p.mover.Relocate([3]float64{535, 0, 535})
	starts := [2][3]float64{{480.25, 0, 480}, {481.45, 0, 480}}
	goals := [2][3]float64{{480.25, 0, 487}, {482.25, 0, 488}}
	var units [2]*entities.Entity
	var stages [2]*runtime.Instance
	stage := a.m.deps.Graphs.Graph(0x19BD)
	for i, at := range starts {
		unit := a.stormMake(guidname.HeroTrooper, at, goals[i])
		if unit == nil || a.unitControl(unit) == nil {
			t.Fatalf("could not make Trooper %d on its made controller", i)
		}
		units[i] = unit
		control := a.unitControl(unit)
		comp := control.Component()
		comp.Launch(runtime.Launch{Graph: stage, Policy: runtime.LaunchAnother, Schema: comp.PublicSchema(stage), Sender: GameModeEntity})
		stages[i] = comp.Running(0x19BD)
		goal := goals[i]
		a.m.deliverFromMode(control.ID, 0x0240000000000C69, &runtime.Params{ByID: map[int]expr.Value{
			0x4E7: expr.Vec3{X: goal[0], Y: goal[1], Z: goal[2]},
		}}, GameModeEntity)
	}
	last := starts
	for deadline := a.now + 8; a.now < deadline && !(stages[0].Stopped && stages[1].Stopped); {
		a.step()
		for i, unit := range units {
			at := a.unitFeet(unit)
			if unitDist(at, last[i]) > 0.3 || at[0] <= 479.55 || at[0] >= 482.95 {
				t.Fatalf("Trooper %d left its corridor walk from %v to %v", i, last[i], at)
			}
			last[i] = at
		}
		if separation := unitDist(last[0], last[1]); separation < 0.8 {
			t.Fatalf("Troopers bunched within %.2f m while staging", separation)
		}
	}
	for i, stage := range stages {
		if !stage.Stopped || across(last[i], starts[i]) < 4 || across(last[i], goals[i]) > 1.75 {
			t.Errorf("Trooper %d did not arrive at its staging sample: start %v finish %v goal %v stopped %v", i, starts[i], last[i], goals[i], stage.Stopped)
		}
	}
}

func TestInstalledStormRisingAssassinNeedsSightToPin(t *testing.T) {
	a, p := stormRisingStory(t)
	openStormGarage(t, a, p)
	p.mover.Relocate([3]float64{500, 0, 500})
	floor := blockTriangles(block{480, 520, -1, 0, 480, 520})
	wall := blockTriangles(block{500.9, 501.1, -1, 4, 480, 520})
	a.m.base = collision.NewWorld(append(slices.Clone(floor), wall...), nil, nil, "ambush cover", nil)
	a.m.deps.Collision = nil
	id, ok := a.m.made.MakeEntity(nodes.Making{Definition: assassinBody, Maker: GameModeEntity, HasTeam: true,
		Team: 1, Position: expr.Vec3{X: 502, Y: 0, Z: 500}})
	if !ok {
		t.Fatal("could not make the Talon Assassin")
	}
	unit := a.m.made.Get(id)
	pinning := func() bool {
		in := unit.Script().Comp.Running(0x1157)
		return in != nil && in.State(18) != nil && in.State(18).Active
	}
	for until := a.now + 1; a.now < until; {
		a.live(0.016, p)
		if pinning() {
			t.Fatal("the Assassin pinned through the wall")
		}
	}
	a.m.base = collision.NewWorld(floor, nil, nil, "open ambush", nil)
	for until := a.now + 5; a.now < until && !pinning(); {
		a.live(0.016, p)
	}
	if !pinning() {
		t.Fatal("the Assassin did not pin after the wall was removed")
	}
}

func TestInstalledStormRisingDistilleryRoofActorsDescend(t *testing.T) {
	if os.Getenv("SP2_COLDIR") == "" {
		t.Skip("needs installed Havana collision")
	}
	a, _ := stormRisingStory(t)
	first, ok := a.m.deps.Graphs.FirstEntity(a.m.maps.MapGUID)
	if !ok {
		t.Fatal("Havana points have no entity range")
	}
	const distilleryRoof = 0x0D60000000000705 // 1B54 n16
	w := a.m.waves
	for _, point := range a.m.deps.Graphs.Points(a.m.maps.MapGUID) {
		if !slices.Contains(point.Tags, uint64(distilleryRoof)) {
			continue
		}
		offset := len(w.spawning.units)
		a.m.spawnFromDoor(w, w.spawning.ecology(a.m.deps.Graphs), spawnDoor{
			target: 0x80000000 | uint32(first+point.Index),
		})
		a.run(0.25)
		if count := len(w.spawning.units) - offset; count != 2 {
			t.Fatalf("roof performance made %d immediate actors, want 2", count)
		}
		comp := a.m.made.Get(w.spawning.units[offset].body).Component()
		if comp.Running(fallAfterArrivalGraph) == nil || comp.Running(0xF68) == nil {
			t.Fatal("roof actor is missing its authored arrival or fall script")
		}
		a.run(7.75)
		if len(w.spawning.units)-offset != 3 {
			t.Fatalf("roof performance made %d actors, want 3", len(w.spawning.units)-offset)
		}
		for _, member := range w.spawning.units[offset:] {
			actor := a.m.made.Get(member.body)
			if a.unitFeet(actor)[1] > point.Position[1]-8 || actor.Mover() != nil && actor.Mover().Airborne() {
				t.Errorf("%s stayed at %v below roof point %v", actor.Name(), a.unitFeet(actor), point.Position)
			}
		}
		return
	}
	t.Fatal("distillery roof spawner missing")
}

func TestInstalledStormRisingColdLoadKeepsIntroAndHeroPick(t *testing.T) {
	a, p := newStormRisingStory(t)
	controller := a.copyOn(t, p, p.entity)
	view := viewOf(t, a, p)
	a.run(75)
	if a.m.stage() >= a.m.playStage()-1 || a.m.mode.Comp.Running(archives.MovieGraph) != nil {
		t.Fatal("the mission started the opening movie while the player was still loading")
	}
	a.spawn(p)
	// The stock client can emit a pick while the loading overlay is still
	// up if it was sent an open controller ahead of the intro.
	a.pick(p, guidname.HeroGenji)
	if p.picked.IsSet() || expr.Truthy(view.Var(p.entity, 0, heroselect.SelectShown)) {
		t.Fatal("the client could pick a hero before the opening movie")
	}
	for waited := 0.0; a.m.skipPanel(p) == nil && waited < 20; waited += 0.1 {
		a.run(0.1)
	}
	if a.m.skipPanel(p) == nil || p.hasBody {
		t.Fatal("the loaded player did not get the opening movie and its skip panel")
	}
	controller.step()
	if !controller.has(0x1194) {
		t.Fatal("the client controller did not receive the skip panel graph")
	}
	const openingMovie = 0x0AD00000000001EC
	for until := a.now + 2; a.now < until && view.Var(GameModeEntity, archives.MovieGraph, 0x33C4) == nil; {
		a.step()
	}
	if got := view.Var(GameModeEntity, archives.MovieGraph, 0x33C4); got != (expr.Asset{GUID: openingMovie}) {
		t.Fatalf("the client did not receive the opening movie asset: %#v", got)
	}
	stormCommand(a, p, skipButton, 35)
	if !view.State(p.entity, 0x1194, 18) || view.Var(p.entity, 0x1194, 9831) != false {
		t.Fatal("the skip panel did not show a chase before the vote completed")
	}
	stormCommand(a, p, 0, 5)
	if view.State(p.entity, 0x1194, 18) || view.Var(p.entity, 0x1194, 154) != float64(0) {
		t.Fatal("the skip panel did not reset after releasing Space")
	}
	stormCommand(a, p, skipButton, 150)
	stormCommand(a, p, 0, 390)
	controller.step()
	if controller.has(0x1194) {
		t.Fatal("the skip panel stayed on the controller after the movie")
	}
	if a.m.mode.Comp.Running(archives.MovieGraph) != nil || !p.selectOpen || p.hasBody ||
		!expr.Truthy(view.Var(p.entity, 0, heroselect.SelectShown)) {
		t.Fatalf("after skip: movie %v, select %v, body %v", a.m.mode.Comp.Running(archives.MovieGraph) != nil, p.selectOpen, p.hasBody)
	}
	a.pick(p, guidname.HeroGenji)
	a.run(12)
	if !p.hasBody || p.hero.GUID != guidname.HeroGenji {
		t.Fatalf("the selected Genji did not spawn, got %X", p.hero.GUID)
	}
}

func TestInstalledStormRisingShowsTeammatePickBeforeSecondPlayerChooses(t *testing.T) {
	a, first := newStormRisingStory(t)
	second := a.join(2, "Second", 0)
	view := viewOf(t, a, second)
	a.spawn(first)
	a.spawn(second)
	movieStarted := false
	for until := a.now + 25; a.now < until; {
		buttons := 0
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			movieStarted = true
			buttons = skipButton
		} else if movieStarted && a.m.lineupAcceptsPicks() {
			break
		}
		for _, p := range []*Player{first, second} {
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Subframe: commands.NoSubframe}})
		}
		a.step()
	}
	if !movieStarted || !a.m.lineupAcceptsPicks() || !first.selectOpen || !second.selectOpen {
		t.Fatal("team did not reach the hero selection after holding the skip vote")
	}
	a.pick(first, guidname.HeroGenji)
	a.run(5)
	if first.hasBody || second.hasBody || !second.selectOpen {
		t.Fatal("the first pick started Storm Rising before the second player chose")
	}
	if view.Instance(first.entity, 0x194E) == 0 || view.Instance(first.entity, 0xF44) != 0 {
		t.Fatal("the teammate's pick did not send the Storm Rising lineup controller")
	}
	a.pick(second, guidname.HeroTracer)
	a.run(12)
	if !first.hasBody || !second.hasBody || first.hero.GUID != guidname.HeroGenji || second.hero.GUID != guidname.HeroTracer {
		t.Fatal("the two manual picks did not carry into spawned bodies")
	}
}

func stormObjective(t *testing.T, a *bench) int {
	t.Helper()
	inst := a.m.mode.Comp.Running(0x1954) // the mission flow
	if inst == nil {
		t.Fatal("mission flow is missing")
	}
	phase := inst.FindVar(expr.InstanceScope, 13601, false)
	if phase == nil || phase.Value() == nil {
		t.Fatal("no mission objective is active")
	}
	return expr.Int(phase.Value())
}

// Isolate graph transitions by clearing enemies before each completion check.
// TestInstalledStormRisingDrivenStoryRoute covers combat and locomotion.
func TestInstalledStormRisingObjectiveChainWhenWavesAreCleared(t *testing.T) {
	a, p := newStormRisingStory(t)
	a.ackDelay(p, pingTrip, nil)
	startStormRisingStory(t, a, p)
	a.m.combat.SetInvincible(p.body, nil, true)
	a.run(2)
	openStormGarage(t, a, p)
	const distilleryGate = 0x0D600000000006B7
	var gate *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if !r.Gone && slices.Contains(r.Tags, uint64(distilleryGate)) {
			gate = r
			break
		}
	}
	if gate == nil {
		t.Fatal("distillery entrance gate is missing")
	}
	stormWinFromStreet(t, a, p, gate)
	checkStormVictoryOutro(t, a, []*Player{p})
}

func checkStormVictoryOutro(t *testing.T, a *bench, team []*Player) {
	t.Helper()
	const stormVictoryMovie = 0x0AD00000000001EB // 197B's winning branch
	const movieAssetVar = 0x33C4
	const stageGraph, resultPresenter = 0x197B, 60 // n165 presents the result after the movie.
	views := make([]*clientview.Client, len(team))
	for i, p := range team {
		views[i] = viewOf(t, a, p)
	}
	frame := func(skip bool) {
		for _, p := range team {
			buttons := 0
			if skip {
				buttons = skipButton
			}
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: buttons}})
		}
		a.step()
	}
	movieSeen := make([]bool, len(team))
	for deadline := a.now + 45; a.now < deadline && !a.m.played; {
		allSaw := true
		for i, view := range views {
			movieSeen[i] = movieSeen[i] || view.Var(GameModeEntity, archives.MovieGraph, movieAssetVar) == (expr.Asset{GUID: stormVictoryMovie})
			allSaw = allSaw && movieSeen[i]
		}
		if allSaw {
			break
		}
		frame(false)
	}
	for i, seen := range movieSeen {
		if !seen {
			t.Fatalf("%s's client did not receive the authored victory movie", team[i].name)
		}
	}
	if a.m.Finished() {
		t.Fatal("the match can return to the lobby while its victory movie is still active")
	}
	movie := a.m.mode.Comp.Running(archives.MovieGraph)
	if movie == nil {
		t.Fatal("the victory movie is no longer running when the client receives it")
	}
	for deadline := a.now + 4; a.now < deadline && a.m.mode.Comp.Running(archives.MovieGraph) == movie; {
		frame(true)
	}
	if a.m.mode.Comp.Running(archives.MovieGraph) == movie {
		t.Fatal("the team's skip input did not end the victory movie")
	}
	resultSeen := make([]bool, len(team))
	result := func() {
		for i, view := range views {
			resultSeen[i] = resultSeen[i] || view.State(GameModeEntity, stageGraph, resultPresenter)
		}
	}
	result()
	for deadline := a.now + 60; a.now < deadline && !a.m.played; {
		frame(false)
		result()
	}
	if !a.m.played || !a.m.Finished() {
		t.Fatal("the original Storm Rising end sequence never allowed a return to the lobby")
	}
	for i, view := range views {
		if !resultSeen[i] {
			t.Errorf("%s's client never saw the authored result presenter", team[i].name)
		}
		if movie := view.Instance(GameModeEntity, archives.MovieGraph); movie != 0 {
			t.Errorf("%s's client still has victory movie instance %d", team[i].name, movie)
		}
	}
	checkStormBoard(t, a, team)
}

func checkStormBoard(t *testing.T, a *bench, team []*Player) {
	t.Helper()
	stats := a.m.deps.Stats.PlayerStats(a.m.maps.ModeGUID)
	if len(stats) == 0 {
		t.Fatal("Storm Rising has no player stats for the result board")
	}
	for _, viewer := range team {
		box := a.boxes[viewer]
		for _, player := range team {
			row := make(map[int]any)
			for _, update := range slices.Backward(box.entities) {
				if update.Entity != player.entity || update.Op != world.OpUpdate || update.Build == nil {
					continue
				}
				record, err := update.Build(0)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := record.Bytes()
				if err != nil {
					t.Fatal(err)
				}
				components, err := servertest.ReadUpdate(raw)
				if err != nil {
					t.Fatal(err)
				}
				for field, value := range components[64] {
					if _, present := row[field]; !present {
						row[field] = value
					}
				}
			}
			for i, stat := range stats {
				value := float32(player.Stats().Value(stat.Stat))
				if row[5+i] != stat.Stat || row[21+i] != value || row[37+i] == nil {
					t.Errorf("%s's result copy of %s has stat %v, value %v, medal %v; wanted stat %016X and value %v",
						viewer.name, player.name, row[5+i], row[21+i], row[37+i], stat.Stat, value)
				}
			}
		}
	}
}

func openStormGarage(t *testing.T, a *bench, p *Player) {
	t.Helper()
	for i := 0; i < 12 && stormObjective(t, a) == 0; i++ {
		if task := a.m.mode.Comp.Running(0x127A); task != nil {
			if v := task.FindVar(expr.InstanceScope, 8439, false); v != nil {
				if marker, ok := a.m.spawnPosition(v.Value()); ok {
					marker[1] += 0.05
					p.mover.Relocate(marker)
				}
			}
		}
		stormCommand(a, p, 0, 25)
		stormCommand(a, p, btnInteract, 5)
		stormCommand(a, p, 0, 45)
	}
	if got := stormObjective(t, a); got != 1 {
		t.Fatalf("interacting at the garage exit left objective %d active", got)
	}
}

func stormWinFromStreet(t *testing.T, a *bench, p *Player, gate *mapobjs.Runner) {
	t.Helper()
	gateBefore, _, _, _, _ := nodes.PlayingLayer(gate.Comp)
	const distilleryEntrance = 0x0D600000000006EF
	for _, point := range a.m.deps.Graphs.Points(a.m.maps.MapGUID) {
		if slices.Contains(point.Tags, uint64(distilleryEntrance)) {
			p.mover.Relocate(point.Position)
			break
		}
	}
	for i := 0; i < 90 && stormObjective(t, a) < 2; i++ {
		clearStormWave(a)
		a.run(0.5)
	}
	if got := stormObjective(t, a); got < 2 {
		t.Fatalf("clearing the street left objective %d active", got)
	}
	a.run(2)
	if gateAfter, _, _, _, _ := nodes.PlayingLayer(gate.Comp); gateAfter == gateBefore {
		t.Fatalf("distillery gate animation did not change after the street fight (alias %X)", gateAfter)
	}
	spawned := len(a.unitsSeen)
	for i := 0; i < 300 && stormObjective(t, a) < 4; i++ {
		clearStormWave(a)
		a.run(0.5)
	}
	if got := stormObjective(t, a); got < 4 || len(a.unitsSeen) <= spawned {
		t.Fatalf("distillery left objective %d active, spawned %d more", got, len(a.unitsSeen)-spawned)
	}
	var cart *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Routed() && !r.Gone {
			cart = r
			break
		}
	}
	if cart == nil {
		t.Fatal("escort has no routed truck")
	}
	from := cart.Distance()
	for i := 0; i < 280 && stormObjective(t, a) < 5; i++ {
		at, _, _ := cart.Pose()
		p.mover.Relocate([3]float64{at[0] + 2, at[1], at[2]})
		clearStormWave(a)
		a.run(0.5)
	}
	if got := stormObjective(t, a); got < 5 {
		t.Fatalf("truck moved from %.2f to %.2f, objective %d", from, cart.Distance(), got)
	}
	for i := 0; i < 300 && !a.m.over(); i++ {
		clearStormWave(a)
		if task := a.m.mode.Comp.Running(0x1971); task != nil {
			for _, st := range task.States() {
				if st.Active && st.Field("m_posEntity") != nil {
					if at, ok := a.m.spawnPosition(st.EvalField("m_posEntity", false)); ok {
						if across(p.feet(), at) > 2 {
							at[1] += 0.05
							p.mover.Relocate(at)
						}
					}
				}
			}
			stormCommand(a, p, 0, 25)
			stormCommand(a, p, btnInteract, 5)
			stormCommand(a, p, 0, 27)
		} else {
			a.run(0.5)
		}
	}
	if !a.m.over() || !a.m.winner.IsSet() || a.m.winner.Get() != 0 {
		t.Fatalf("no Storm Rising victory, objective %d", stormObjective(t, a))
	}
}

func stormCommand(a *bench, p *Player, buttons, frames int) {
	for range frames {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: buttons}})
		a.step()
	}
}

// clearStormWave kills every living unit the spawn service made (bench.stormKillUnits).
func clearStormWave(a *bench) {
	a.stormKillUnits()
}
