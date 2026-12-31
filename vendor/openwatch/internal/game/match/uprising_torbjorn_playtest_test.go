// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func TestInstalledUprisingLetsTheLastPlayerPickTorbjornAndDeploy(t *testing.T) {
	a := newUprisingBench(t, true)
	team := []*Player{a.join(1, "First", 0), a.join(2, "Second", 0), a.join(3, "Third", 0), a.join(4, "Fourth", 0)}
	torb := team[3]
	view := viewOf(t, a, torb)
	for _, player := range team {
		a.boxes[player].holdModeCreate = true
		a.ackDelay(player, pingTrip, nil)
	}
	for _, player := range team {
		a.spawn(player)
	}
	lineupReady := func() bool {
		if a.m.mode.Comp.Running(archives.MovieGraph) != nil {
			return false
		}
		for _, player := range team {
			if !player.selectOpen || screenInstance(player) == 0 {
				return false
			}
		}
		return true
	}
	for waited := 0.0; waited < 120 && !lineupReady(); waited += 0.5 {
		a.run(0.5)
	}
	if !lineupReady() {
		t.Fatal("hero select never opened for the full team")
	}
	heroes := []uint64{guidname.HeroReinhardt, guidname.HeroMercy, guidname.HeroTracer, guidname.HeroTorbjorn}
	for i, player := range team[:3] {
		pickOnScreen(a, player, heroes[i])
	}
	a.run(6)
	for _, player := range team {
		if player.hasBody {
			t.Fatal("Uprising spawned bodies while the fourth player was choosing")
		}
	}
	if !torb.selectOpen || !(controllerFacts{a.m}).CanUse(torb.entity, guidname.HeroTorbjorn) {
		t.Fatal("the fourth player cannot choose the remaining Story hero")
	}
	for i, player := range team[:3] {
		if got := view.Var(player.entity, 0, heroselect.PickedHero); got != (expr.Asset{GUID: heroes[i]}) {
			t.Errorf("fourth client's lineup entry %d: picked hero = %#v, want %X", i, got, heroes[i])
		}
	}
	pickOnScreen(a, torb, guidname.HeroTorbjorn)
	for waited := 0.0; waited < 15 && (!torb.hasBody || !a.m.controlReleased()); waited += 0.25 {
		a.run(0.25)
	}
	for i, player := range team {
		if !player.hasBody || player.hero.GUID != heroes[i] {
			t.Fatalf("slot %d: body %v, hero %X, want %X", i, player.hasBody, player.hero.GUID, heroes[i])
		}
	}
	a.run(1)
	var turret *entities.Entity
deploy:
	for frame := range 240 {
		buttons := 0
		if frame < 3 {
			buttons = btnShift
		}
		torb.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe,
			Buttons: buttons, Yaw: torb.mover.Yaw, Pitch: 4000}})
		a.step()
		for _, entity := range a.m.made.Entities() {
			if a.m.masterOf(entity.Master) == torb && entity.Definition&0xFFFFFFFFFFFF == 0x28B7 &&
				entity.Component() != nil && entity.Component().Running(0x1688) != nil {
				turret = entity
				break deploy
			}
		}
	}
	if turret == nil {
		t.Fatalf("Torbjörn did not deploy a turret from his mission spawn %v, controls %v, mode %d", torb.feet(), a.m.controlReleased(), a.m.stage())
	}
	a.run(3)
	// Keep the isolated combat check in the actual spawn room. Deploy first,
	// then put a real Uprising pawn on clear ground near the built turret.
	at := turret.Position
	var npc *entities.Entity
	for _, delta := range [][2]float64{{5, 0}, {-5, 0}, {0, 5}, {0, -5}, {3, 0}, {-3, 0}, {0, 3}, {0, -3}} {
		feet, grounded := a.m.groundUnder([3]float64{at.X + delta[0], at.Y, at.Z + delta[1]})
		if !grounded || !a.m.clearLine([3]float64{at.X, at.Y + 0.8, at.Z}, [3]float64{feet[0], feet[1] + 0.8, feet[2]}, 6) {
			continue
		}
		const nulltrooper = 0x040000000000184A
		id, ok := a.m.made.MakeEntity(nodes.Making{Definition: nulltrooper, Maker: GameModeEntity,
			HasTeam: true, Team: 1, Position: expr.Vec3{X: feet[0], Y: feet[1], Z: feet[2]}})
		if !ok {
			t.Fatal("could not make the original Nulltrooper")
		}
		npc = a.m.made.Get(id)
		break
	}
	if npc == nil {
		t.Fatal("no clear position for a target near the turret")
	}
	a.run(0.25)
	vitals := a.m.combat.Vitals(npc.ID)
	if vitals == nil {
		t.Fatal("the Nulltrooper has no health record")
	}
	before := vitals.Total()
	aimed := false
	for range 300 {
		a.step()
		if target, _, _, _ := a.m.made.ShooterAim(turret.ID); target == npc.ID {
			aimed = true
		}
	}
	_, _, fired := a.m.combat.LastWeaponSound(turret.ID)
	if !aimed || !fired || vitals.Total() >= before {
		t.Fatalf("turret at %v, target at %v: aimed=%v fired=%v, enemy health %g -> %g",
			turret.Position, npc.Position, aimed, fired, before, vitals.Total())
	}
}

func TestInstalledUprisingNulltrooperCanAttackAnExposedTurret(t *testing.T) {
	a, p := uprisingBench(t, true)
	for until := a.now + 140; a.now < until && !a.m.lineupAcceptsPicks(); {
		a.run(0.25)
	}
	if !a.m.lineupAcceptsPicks() {
		t.Fatal("Uprising never reached hero selection")
	}
	pickOnScreen(a, p, guidname.HeroTorbjorn)
	for until := a.now + 25; a.now < until && !a.m.controlReleased(); {
		a.run(0.25)
	}
	if !p.hasBody || p.hero.GUID != guidname.HeroTorbjorn {
		t.Fatal("Torbjorn never entered play")
	}
	// Isolate a turret and Nulltrooper in the first terminal's open street.
	ownerSpawn := p.feet()
	p.mover.Relocate([3]float64{-65.99, 0, 2.79})
	for i := range 170 {
		buttons := 0
		if i < 4 {
			buttons = btnShift
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe,
			Buttons: buttons, Yaw: 16384, Pitch: 4000}})
		a.step()
	}
	var turret *entities.Entity
	for e := range a.m.madeSet().Each() {
		if e.Definition == guidname.EntityTorbjornTurret && !e.Died() {
			turret = e
			break
		}
	}
	if turret == nil {
		t.Fatal("Torbjorn did not deploy a turret")
	}
	p.mover.Relocate(ownerSpawn)
	at := turret.Position
	var spawn [3]float64
	for _, delta := range [][2]float64{{6, 0}, {-6, 0}, {0, 6}, {0, -6}} {
		candidate, ok := a.m.groundUnder([3]float64{at.X + delta[0], at.Y, at.Z + delta[1]})
		if ok && math.Abs(candidate[1]-at.Y) < 1 && (madeHost{a.m}).SeesPastBarriers(0,
			expr.Vec3{X: candidate[0], Y: candidate[1] + zoneHeight, Z: candidate[2]}, turret.ID) {
			spawn = candidate
			break
		}
	}
	if spawn == ([3]float64{}) {
		t.Fatal("no exposed position for the Nulltrooper")
	}
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000184A, Maker: GameModeEntity,
		HasTeam: true, Team: 1, Position: expr.Vec3{X: spawn[0], Y: spawn[1], Z: spawn[2]}})
	if !ok {
		t.Fatal("could not make the original Nulltrooper")
	}
	if !slices.Contains((madeHost{a.m}).Foes(id), turret.ID) {
		t.Fatalf("the turret did not enter the Nulltrooper's candidate set (body=%v, team=%d)", turret.Body, a.m.madeTeam(turret))
	}
	a.m.combat.SetInvincible(id, nil, true)
	for until := a.now + 10; a.now < until; {
		a.run(0.1)
		if a.m.combat.DamageFrom(turret.ID, id) > 0 {
			return
		}
	}
	_, _, fired := a.m.combat.LastWeaponSound(id)
	var target uint32
	for e := range a.m.madeSet().Each() {
		if e.Pawn == id {
			_, target, _ = a.m.madeSet().FireSlot(e)
			break
		}
	}
	t.Fatalf("turret %X at %v took no damage from Nulltrooper %X at %v (target=%X, fired=%v)", turret.ID, at, id, spawn, target, fired)
}
