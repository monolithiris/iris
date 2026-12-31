// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Drive the Story route with the same actions a player can take. The mission
// graph advances its own objectives, including through combat and escort.
func TestInstalledStormRisingDrivenStoryRoute(t *testing.T) {
	if testing.Short() || os.Getenv("SP2_COLDIR") == "" {
		t.Skip("needs installed Havana collision and navigation")
	}
	a, first := newStormRisingStory(t)
	team := []*Player{first, a.join(2, "Genji", 0), a.join(3, "Winston", 0), a.join(4, "Mercy", 0)}
	heroes := []uint64{guidname.HeroTracer, guidname.HeroGenji, guidname.HeroWinston, guidname.HeroMercy}
	for _, p := range team {
		a.ackDelay(p, pingTrip, nil)
		a.spawn(p)
	}
	if a.m.navigation() == nil {
		a.m.deps.Collision.Wait()
		if a.m.navigation() == nil {
			t.Fatal("Havana navigation did not load")
		}
	}
	for elapsed := 0.0; elapsed < 140 && !a.m.controlReleased(); elapsed += 0.25 {
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			for range 15 {
				for _, p := range team {
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: skipButton}})
				}
				a.step()
			}
			continue
		}
		if a.m.lineupAcceptsPicks() {
			for i, p := range team {
				if p.selectOpen && !p.picked.IsSet() && !p.hasBody {
					pickOnScreen(a, p, heroes[i])
				}
			}
		}
		a.run(0.25)
	}
	for i, p := range team {
		if !p.hasBody || p.hero.GUID != heroes[i] || !a.m.controlReleased() {
			t.Fatalf("slot %d never entered play on its selected hero", i)
		}
	}

	const distilleryEntrance = 0x0D600000000006EF
	var entrance [3]float64
	entranceFound := false
	for _, point := range a.m.deps.Graphs.Points(a.m.maps.MapGUID) {
		if slices.Contains(point.Tags, uint64(distilleryEntrance)) {
			entrance, entranceFound = point.Position, true
			break
		}
	}
	if !entranceFound {
		t.Fatal("Havana distillery entrance marker missing")
	}
	var walks [4]storyWalk
	var hunt stormHunt
	seen := map[uint32]bool{}
	spawns := map[int]map[uint64]int{}
	reachedEntrance := false
	garageApproach := first.feet()
	var lastEscortApproach [3]float64
	lastEscortProgress := a.now
	phase := -1
	began := a.now
	nextReport := began + 30
	for a.now < began+1000 && !a.m.over() {
		current := stormObjective(t, a)
		if current != phase {
			phase = current
			t.Logf("objective %d at %.1fs, squad lead %v", phase, a.now-began, first.feet())
		}
		for _, unit := range a.stormUnits() {
			if seen[unit.ID] {
				continue
			}
			seen[unit.ID] = true
			counts := spawns[phase]
			if counts == nil {
				counts = map[uint64]int{}
				spawns[phase] = counts
			}
			if counts[unit.Hero] == 0 {
				t.Logf("objective %d spawned %s at %v", phase, unit.Name(), a.unitFeet(unit))
			}
			counts[unit.Hero]++
		}
		approach, interact := stormRouteGoal(a, phase, entrance)
		if phase == 0 {
			if interact {
				garageApproach = approach
			} else {
				approach = garageApproach
			}
		}
		goal := approach
		stoppingDistance := 1.5
		if phase == 4 && !interact {
			stoppingDistance = 0.65
			if unitDist(approach, lastEscortApproach) > 0.5 {
				lastEscortApproach, lastEscortProgress = approach, a.now
			}
			if a.now-lastEscortProgress > 3 {
				// A stalled escort can have enemies around the next corner
				// outside the sightline of the group beside the cargo.
				goal, _ = hunt.goal(a, team[2], approach, false, 18)
			}
		}
		if (phase >= 1 && phase <= 3) || (phase == 5 && !interact) {
			reachedEntrance = reachedEntrance || distance3(first.feet(), entrance) < 3
			if reachedEntrance || hunt.nearbyPerch(a, team[2]) {
				var firingPosition bool
				goal, firingPosition = hunt.goal(a, team[2], goal, !reachedEntrance, math.Inf(1))
				if firingPosition {
					stoppingDistance = 0.35
				}
			}
		}
		if a.now >= nextReport {
			t.Logf("objective %d at %.1fs, squad lead %v toward %v", phase, a.now-began, first.feet(), goal)
			if phase >= 4 {
				for _, p := range team {
					t.Logf("  %s at %v, health %.1f", p.hero.Name, p.feet(), a.m.combat.VitalsOf(p).Total())
				}
			}
			nextReport = a.now + 30
		}
		for i, p := range team {
			desired := goal
			// Stay in healing range during the fight. The tank takes the
			// approach first while the other three cover it from behind.
			tank := team[2]
			if phase != 0 && !interact && p != tank && !a.m.combat.IsDead(tank) &&
				unitDist(p.feet(), tank.feet()) > 6 && unitDist(tank.feet(), goal) > unitDist(p.feet(), goal) {
				desired = tank.feet()
			}
			stop := stoppingDistance
			if desired != goal {
				stop = 1.5
			}
			stormRouteCommand(a, p, team, &walks[i], desired, stop, interact && desired == goal)
		}
		a.step()
	}
	for objective := 0; objective <= phase; objective++ {
		counts := spawns[objective]
		t.Logf("objective %d spawned %d Troopers, %d Enforcers, %d Snipers, %d Assassins, %d Heavy Assaults",
			objective, counts[guidname.HeroTrooper], counts[guidname.HeroEnforcer], counts[guidname.HeroSniper],
			counts[guidname.HeroAssassin], counts[guidname.HeroHeavyAssault])
	}
	if phase >= 4 {
		for _, hero := range []uint64{guidname.HeroTrooper, guidname.HeroEnforcer, guidname.HeroSniper, guidname.HeroAssassin, guidname.HeroHeavyAssault} {
			var spawned bool
			for _, counts := range spawns {
				spawned = spawned || counts[hero] > 0
			}
			if !spawned {
				name, _ := guidname.Name(hero)
				t.Errorf("Storm Rising never spawned %s (%016X)", name, hero)
			}
		}
	}

	if winner, known := a.m.wonBy(); !a.m.over() || !known || winner != 0 {
		for _, p := range team {
			t.Logf("%s at %v, health %.1f, downed %v", p.hero.Name, p.feet(), a.m.combat.VitalsOf(p).Total(), a.m.combat.IsDead(p))
		}
		for _, unit := range a.stormUnits() {
			ambush := false
			if c := a.unitControl(unit); c != nil && c.Component() != nil {
				ambush = c.Component().Running(0x162B) != nil
			}
			t.Logf("live %s at %v, health %.1f, target %08X, waiting in ambush %v", unit.Name(), a.unitFeet(unit),
				a.m.combat.Vitals(unit.ID).Total(), a.unitTarget(unit), ambush)
		}
		t.Fatalf("no command-driven victory at objective %d after %.1fs (ended %v, winner %d)", phase, a.now-began, a.m.over(), winner)
	}
	checkStormVictoryOutro(t, a, team)
}

type stormHunt struct {
	perched *entities.Entity
	spot    [3]float64
}

func (h *stormHunt) nearbyPerch(a *bench, lead *Player) bool {
	return slices.ContainsFunc(a.stormUnits(), func(unit *entities.Entity) bool {
		return unit.Hero == guidname.HeroSniper && unitDist(a.unitFeet(unit), lead.feet()) < 35
	})
}

func (h *stormHunt) goal(a *bench, lead *Player, fallback [3]float64, perchedOnly bool, radius float64) ([3]float64, bool) {
	var nearest *entities.Entity
	for _, unit := range a.stormUnits() {
		if perchedOnly && unit.Hero != guidname.HeroSniper {
			continue
		}
		if unitDist(fallback, a.unitFeet(unit)) > radius {
			continue
		}
		if nearest == nil || distance3(lead.feet(), a.unitFeet(unit)) < distance3(lead.feet(), a.unitFeet(nearest)) {
			nearest = unit
		}
	}
	if nearest == nil {
		return fallback, false
	}
	if nearest.Hero != guidname.HeroSniper {
		return a.unitFeet(nearest), false
	}
	if nearest != h.perched {
		h.perched = nearest
		h.spot = stormFiringSpot(a, lead, nearest, fallback)
	}
	return h.spot, true
}

// A sniper's perch can be on another navigation island. Approach a spot
// on the street that can see the sniper rather than trying to walk onto
// the balcony or stopping directly beneath it.
func stormFiringSpot(a *bench, lead *Player, enemy *entities.Entity, fallback [3]float64) [3]float64 {
	target := stormUnitChest(a, enemy)
	eyes := eyeOf(lead)
	if d := unitDist(eyes, target); d <= 25 && math.Abs(lead.feet()[1]-fallback[1]) < 2 && a.m.clearLine(eyes, target, d) {
		return lead.feet()
	}
	grid := a.m.navigation()
	best := math.Inf(1)
	roadHeight := fallback[1]
	for _, radius := range []float64{5, 8, 12, 16, 20, 24} {
		for i := range 16 {
			sin, cos := math.Sincos(float64(i) * 2 * math.Pi / 16)
			point, ok := a.m.groundUnder([3]float64{target[0] + radius*cos, roadHeight, target[2] + radius*sin})
			if !ok || unitDist(lead.feet(), point) >= best {
				continue
			}
			from := point
			from[1] += eyeHeight(lead)
			if d := unitDist(from, target); d > 25 || !a.m.clearLine(from, target, d) {
				continue
			}
			voxel, ok := grid.Nearest(f32x3(point))
			if !ok {
				continue
			}
			v := voxel.Point()
			if unitDist(point, [3]float64{float64(v[0]), float64(v[1]), float64(v[2])}) <= 0.8 {
				best, fallback = unitDist(lead.feet(), point), point
			}
		}
	}
	return fallback
}

func stormRouteGoal(a *bench, phase int, entrance [3]float64) ([3]float64, bool) {
	if phase == 0 {
		if task := a.m.mode.Comp.Running(0x127A); task != nil {
			if marker := task.FindVar(expr.InstanceScope, 8439, false); marker != nil {
				if at, ok := a.m.spawnPosition(marker.Value()); ok {
					return at, true
				}
			}
		}
	}
	if phase >= 4 {
		if task := a.m.mode.Comp.Running(0x1971); task != nil {
			for _, state := range task.States() {
				if state.Active && state.Field("m_posEntity") != nil {
					if at, ok := a.m.spawnPosition(state.EvalField("m_posEntity", false)); ok {
						return at, true
					}
				}
			}
		}
		for _, runner := range a.m.objects.Runners {
			if runner.Routed() && !runner.Gone {
				at, tangent, _ := runner.Pose()
				at[0] += 2 * float64(tangent[2])
				at[2] -= 2 * float64(tangent[0])
				return at, false
			}
		}
	}
	return entrance, false
}

func stormRouteCommand(a *bench, p *Player, team []*Player, walk *storyWalk, goal [3]float64, stoppingDistance float64, interact bool) {
	command := commands.Command{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}
	defer func() { p.TakeCommands([]commands.Command{command}) }()
	if a.m.combat.IsDead(p) {
		return
	}
	feet, eyes := p.feet(), eyeOf(p)
	if grounded, ok := a.m.groundUnder(goal); ok {
		goal = grounded
	}
	aim := goal
	aim[1] = eyes[1]
	rangeLimit := 24.0
	switch p.hero.GUID {
	case guidname.HeroWinston:
		rangeLimit = 8
	case guidname.HeroGenji:
		rangeLimit = 55
	}
	enemy, exposed, distance := stormVisibleEnemy(a, eyes, rangeLimit)
	var rescue *Player
	supportNearby := false
	for _, ally := range team {
		if ally == p {
			continue
		}
		d := unitDist(feet, ally.feet())
		if a.m.combat.IsDead(ally) {
			if rescue == nil || d < unitDist(feet, rescue.feet()) {
				rescue = ally
			}
		} else if d < 12 {
			supportNearby = true
		}
	}
	if p.hero.GUID == guidname.HeroMercy {
		mostHurt := 1.0
		for _, ally := range team {
			vitals := a.m.combat.VitalsOf(ally)
			if ally == p || vitals == nil || vitals.Dead() {
				continue
			}
			at := eyeOf(ally)
			d := unitDist(eyes, at)
			share := vitals.Total() / vitals.MostTotal()
			if d < 14 && share < mostHurt && a.m.clearLine(eyes, at, d) {
				aim, command.Buttons, mostHurt = at, commands.Fire, share
			}
		}
		if rescue != nil {
			d := unitDist(feet, rescue.feet())
			if d < 4.5 {
				aim, command.Buttons = eyeOf(rescue), btnAbility2|btnInteract
				goal, stoppingDistance, interact = rescue.feet(), 1.2, false
			} else if enemy == nil || unitDist(feet, rescue.feet()) < 12 {
				goal, stoppingDistance, interact = rescue.feet(), 1.2, false
			}
		}
		if command.Buttons == 0 {
			// Boost Genji's ranged fire while the team's health is full.
			for _, ally := range team {
				at := eyeOf(ally)
				if ally.hero.GUID == guidname.HeroGenji && !a.m.combat.IsDead(ally) && unitDist(eyes, at) < 14 && a.m.clearLine(eyes, at, unitDist(eyes, at)) {
					aim, command.Buttons = at, btnSecondary
					break
				}
			}
		}
		if command.Buttons == 0 && enemy != nil {
			command.Action = 2 // draw the blaster for its ranged shot
			aim, command.Buttons = exposed, commands.Fire
		} else {
			command.Action = 1 // heal, boost, or resurrect using the staff
		}
	} else if enemy != nil {
		aim, command.Buttons = exposed, commands.Fire
		if !interact && ((p.hero.GUID == guidname.HeroGenji && supportNearby) || distance < 7) {
			goal = feet
		}
		hp := a.m.combat.VitalsOf(p).Total()
		switch p.hero.GUID {
		case guidname.HeroTracer:
			if hp <= 80 || distance <= 4 {
				command.Buttons |= btnAbility2
			}
		case guidname.HeroGenji:
			if hp <= 100 && distance < 16 {
				command.Buttons |= btnAbility2
			}
		}
		if distance < 2.4 {
			command.Buttons |= btnMelee
		}
		if cost := p.bodyScript.UltCost(); distance <= 5 && cost > 0 && ultCharge(p.bodyScript) >= cost {
			command.Buttons |= btnUltimate
		}
	}
	if p.hero.GUID != guidname.HeroMercy && rescue != nil && !interact {
		d := unitDist(feet, rescue.feet())
		if d < 3 || enemy == nil && d < 8 {
			goal, stoppingDistance = rescue.feet(), 1.2
			if d < 3 {
				command.Buttons |= btnInteract
			}
		}
	}
	if p.hero.GUID == guidname.HeroWinston {
		_, _, pressure := stormVisibleEnemy(a, eyes, 38)
		if pressure < 38 {
			command.Buttons |= btnAbility2
			// A held ability only has one down edge. Try again as it cools down.
			if a.tick%16 == 0 {
				command.Buttons &^= btnAbility2
			}
		}
	}
	command.Yaw, command.Pitch = symAimAt(a, p, aim)
	if distance3(feet, goal) > stoppingDistance {
		next := walk.toward(a.m, feet, goal, a.tick)
		throttle(float64(command.Yaw), &command, feet, next)
		if d := distance3(feet, goal); d < 1.5 {
			command.Forward = int(float64(command.Forward) * d / 1.5)
			command.Right = int(float64(command.Right) * d / 1.5)
		}
		if a.tick-walk.bestTick > driveStuck && a.tick%62 == 0 && !p.mover.Airborne() {
			command.Buttons |= commands.Jump
		}
	}
	if interact && distance3(feet, goal) < 3 && a.tick%32 < 4 {
		command.Buttons |= btnInteract
	}
}

// stormUnitChest is a made unit's point a player aims at: 0.87 of its eye's height above its feet.
func stormUnitChest(a *bench, unit *entities.Entity) [3]float64 {
	point := a.unitFeet(unit)
	if eye, ok := a.m.made.EyeOf(unit.ID); ok {
		point[1] += (eye.Y - point[1]) * 0.87
	}
	return point
}

func stormVisibleEnemy(a *bench, eye [3]float64, within float64) (*entities.Entity, [3]float64, float64) {
	var enemy *entities.Entity
	var target [3]float64
	best, distance := math.Inf(1), within
	for _, unit := range a.stormUnits() {
		point := stormUnitChest(a, unit)
		d := unitDist(eye, point)
		if d > within || !a.m.clearLine(eye, point, d) {
			continue
		}
		health := a.m.combat.Vitals(unit.ID).Total()
		if score := d + health/20; score < best {
			enemy, target, best, distance = unit, point, score, d
		}
	}
	return enemy, target, distance
}
