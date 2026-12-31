// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

// A player's deployables go at a round's change, whether the player lives or lies dead then (user report "deployables not
// breaking after a round ends"). Control's round change (0xEC2 n199 -> n134 / n135 / n126) sends 0x5D1 to every body; the
// body's death graph 0x1CB takes it at n70 and, one server frame later, n72 GetAllPets(PrimaryPossessor(owner)) -> n255
// ArrayChoose(candidate != owner) -> n73 DestroyEntity: every pet of the player but the body goes, then n163 asks the
// controller for the spawn (0x685). The server answered GetAllPets with the player entity itself and read n255's
// GetEntityPassesFilter of the element (#142) outside the choice, so nothing went: Torbjörn's turret and Symmetra's
// Sentry Turret stood into the next round, and a dead owner's respawn even handed them to the new body (Rebody).
// Played on Ilios with team 0 holding the round's point; its meter is moved to 90 once held (as
// TestAControlMatchPlaysItsRoundsToTheEnd does) so the graph's own win, round end and 0x5D1 follow.
func TestDeployablesGoAtAControlRoundChange(t *testing.T) {
	t.Parallel()
	for _, dead := range []bool{false, true} {
		name := "owners alive"
		if dead {
			name = "owners dead"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			controlRoundDeployables(t, dead)
		})
	}
}

func controlRoundDeployables(t *testing.T, dead bool) {
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{3, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	a := newBenchWith(t, game, serverOnly(func(d *Deps) { d.Collision = library }))
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	owners := []*Player{a.join(1, "torb", 0), a.join(2, "sym", 0)}
	foe := a.join(3, "red", 1)
	heroes := []uint64{torb, heroNamed(t, "Symmetra")}
	kinds := []uint64{guidname.EntityTorbjornTurret, guidname.EntitySentryTurret}
	for i, p := range owners {
		a.spawn(p)
		a.pick(p, heroes[i])
	}
	dva := a.join(4, "dva", 0) // in her mech (a body pet she drives), away from the point
	a.spawn(dva)
	a.pick(dva, heroNamed(t, "D.Va"))
	a.spawn(foe)
	a.pick(foe, chargeHero)
	// mechs are D.Va's body pets that stand: none but the one she drives must be left at any time
	mechs := func() []*entities.Entity {
		var out []*entities.Entity
		for e := range a.m.made.Each() {
			if e.Body && e.Master == dva.entity && !e.Gone() {
				out = append(out, e)
			}
		}
		return out
	}

	deployables := func(p *Player, kind uint64) []*entities.Entity {
		var out []*entities.Entity
		for e := range a.m.made.Each() {
			if e.Definition == kind && e.Master == p.entity && !e.Gone() && !e.Died() {
				out = append(out, e)
			}
		}
		return out
	}
	var point *mapobjs.Runner
	a.onTick = func() { // team 0 stands on the round's point, 2 m apart
		// D.Va's client takes every create and frame the tick it went: her controls reach her mech only once her client has it
		box := a.boxes[dva]
		for ; box.acked < len(box.entities); box.acked++ {
			if st, ok := box.entities[box.acked].Stream.(interface{ Arrived(int) }); ok {
				st.Arrived(box.entities[box.acked].ChunkLast)
			}
		}
		if point == nil {
			return
		}
		at, _, _ := point.Pose()
		for i, p := range owners {
			if p.hasBody && !a.m.combat.IsDead(p) {
				p.mover.Relocate([3]float64{at[0] + 2*float64(i), at[1], at[2]})
			}
		}
	}
	look := func(p *Player, buttons int) { // the next tick's command: looking down, with the buttons
		yaw := 0
		if p.mover != nil {
			yaw = p.mover.Yaw
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Pitch: 3000, Yaw: yaw, Subframe: commands.NoSubframe}})
	}
	step := func(buttons int) {
		for _, p := range owners {
			if p.hasBody {
				look(p, buttons)
			}
		}
		a.step()
	}

	for i := 0; i < 300*62 && modeStage(a) != stageRound; i++ {
		a.skipIdle(owners[0], 1, stageSetup)
		a.step()
	}
	if modeStage(a) != stageRound {
		t.Fatalf("no round within 300 s (stage %d)", modeStage(a))
	}
	point = activePoint(a)
	if point == nil {
		t.Fatal("no round point")
	}
	for i := 0; i < 20; i++ {
		step(0)
	}
	step(btnShift) // each owner throws its deployable onto the point
	for i := 0; i < 4*62; i++ {
		step(0)
	}
	if dva.driven() == nil {
		t.Fatal("D.Va does not drive her mech in the round")
	}
	oldMech, oldPilot := dva.driven().pet, dva.body
	placed := map[*Player]*entities.Entity{}
	for i, p := range owners {
		got := deployables(p, kinds[i])
		if len(got) != 1 {
			t.Fatalf("%s has %d deployables of %X standing 4 s after the throw, want 1", p.name, len(got), kinds[i]&0xFFFF)
		}
		placed[p] = got[0]
	}

	var orders []uint32
	var standingAtOrder []string
	a.m.onComeBack = func(target, sender uint32) {
		orders = append(orders, target)
		for _, p := range owners {
			if e := placed[p]; !e.Gone() && !e.Died() && (target == p.body || target == p.entity) {
				standingAtOrder = append(standingAtOrder, p.name)
			}
		}
	}
	cut := false
	for i := 0; i < 240*62 && modeStage(a) == stageRound; i++ {
		if !cut && modeNum(a, controlOwner) == 0 {
			cut = true
			if modeNum(a, controlMeter0) < 90 {
				a.m.modePlay.mode.Comp.Set(controlMeter0, float64(90))
			}
		}
		step(0)
	}
	if modeStage(a) != stageBetween {
		t.Fatalf("stage %d after the round, want its end (%d); team 0's meter %v", modeStage(a), stageBetween, modeNum(a, controlMeter0))
	}
	point = nil
	if dead {
		for _, p := range owners {
			a.m.combat.Kill(p, foe)
		}
		if !a.m.combat.KillByWorld(dva) { // the mech and the pilot at once
			t.Fatal("D.Va refused the world's kill")
		}
		for i := 0; i < 62; i++ {
			a.step()
		}
		if !a.m.combat.IsDead(dva) {
			t.Fatal("D.Va is not dead after the world's kill")
		}
		for _, p := range owners {
			if !a.m.combat.IsDead(p) {
				t.Fatalf("%s is not dead after the kill", p.name)
			}
			if e := placed[p]; e.Gone() || e.Died() {
				t.Fatalf("%s's %04X went with its owner's death: a death mid-round keeps it", p.name, e.Definition&0xFFFF)
			}
		}
	}
	for i := 0; i < 30*62 && modeStage(a) != stageSetup; i++ {
		a.step()
	}
	if modeStage(a) != stageSetup {
		t.Fatalf("stage %d 30 s after the round's end, want the next round's setup (%d)", modeStage(a), stageSetup)
	}
	for i := 0; i < 5*62 && dva.driven() == nil; i++ {
		a.step()
	}
	for i := 0; i < 62; i++ {
		a.step()
	}
	if len(orders) == 0 {
		t.Fatal("the mode ordered no body back (0x5D1) at the round's change")
	}
	t.Logf("0x5D1 to %d bodies; deployables standing when their owner's order came: %v", len(orders), standingAtOrder)
	for i, p := range owners {
		if !p.hasBody {
			t.Errorf("%s has no body in the next round", p.name)
		}
		if e := placed[p]; !e.Gone() && !e.Died() {
			t.Errorf("%s's %04X (%08X, maker %08X) still stands in the next round", p.name, e.Definition&0xFFFF, e.ID, e.Maker)
		}
		if left := deployables(p, kinds[i]); len(left) != 0 {
			t.Errorf("%s has %d deployables of %04X in the next round, want none", p.name, len(left), kinds[i]&0xFFFF)
		}
	}
	// D.Va comes back as a D.Va in a new mech: a new pilot body, the old mech gone, no second mech standing
	d := dva.driven()
	switch {
	case !dva.hasBody || a.m.combat.IsDead(dva):
		t.Errorf("D.Va has no living body in the next round (body %v)", dva.hasBody)
	case dva.body == oldPilot:
		t.Errorf("D.Va's pilot is still the old body %08X in the next round", oldPilot)
	case d == nil:
		t.Errorf("D.Va drives no mech in the next round")
	case d.pet == oldMech:
		t.Errorf("D.Va still drives the old mech %08X in the next round", oldMech.ID)
	}
	if !oldMech.Gone() {
		t.Errorf("D.Va's old mech %08X still stands in the next round (died %v)", oldMech.ID, oldMech.Died())
	}
	if got := mechs(); len(got) != 1 || d == nil || got[0] != d.pet {
		ids := []uint32{}
		for _, e := range got {
			ids = append(ids, e.ID)
		}
		t.Errorf("D.Va's standing body pets in the next round are %08X, want only the mech she drives", ids)
	}
}

// The match's end tells the pets' AI to hold their fire: the mode's game-over subscript 0xCBB broadcasts 0x45 (n68, under
// n4 once 0x695 set the game-over variable 0x1D65), and the body's 0x1CB n14 -> n16 GetAllPets(controller of owner) -> n15
// sends 0x77 to GetEntityController(#769). The stock evaluator reads a list as its first element (ss_value_to_entity
// ), so the controller of the first pet takes it: Torbjörn's turret's 012B, whose 0x70 n15 begins n14
// SuspendAIFiring. With GetAllPets read as the player entity the 0x77 went to that entity's controller, which no graph
// listens on, and the turret's controller never held its fire.
func TestTheMatchsEndHoldsTheFireOfThePetsController(t *testing.T) {
	t.Parallel()
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", torb, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, -200})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(4, actor{a, steady(look)}, actor{foe, steady(input{})})
	turret := torbTurretOf(s)
	if turret == nil {
		t.Fatal("no turret 4 s after Torbjörn's shift")
	}
	var controller *entities.Entity
	for _, e := range s.madeAll() {
		if e.Pawn == turret.ID {
			controller = e
		}
	}
	if controller == nil || controller.Component() == nil {
		t.Fatal("the turret has no controller with a script")
	}
	holding := func() bool {
		for _, inst := range controller.Component().Instances() {
			if inst.Graph.Index != 0x70 {
				continue
			}
			for _, st := range inst.States() {
				if st.Active && st.Node.Pos == 14 && st.Node.Class == "STUStatescriptStateSuspendAIFiring" {
					return true
				}
			}
		}
		return false
	}
	if holding() {
		t.Fatal("the turret's controller holds its fire before the match's end")
	}
	a.bodyScript.Comp.SendMessage(0x0240000000000045, nil, GameModeEntity)
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	if !holding() {
		t.Error("the turret's controller (0x70) does not hold its fire (n14 SuspendAIFiring) after the match's end (0x45)")
	}
}

// A round's reset that takes the pawns (0x669 to the controller, dropPawn) ends the player's deployables as Control's 0x5D1
// does: the Escort's side swap (0xF4A n153 -> n101) and an Elimination round's end send no 0x5D1, so Torbjörn's turret and
// Symmetra's Sentry Turret stood into the next round, their owners alive or dead at the reset. The rule is INFERRED
// (Match.endPetsAtReset). A death mid-round keeps them (checked before the reset).
func TestDeployablesGoAtARoundReset(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"Escort side swap", "Elimination round"} {
		for _, dead := range []bool{false, true} {
			name := mode + ", owners alive"
			if dead {
				name = mode + ", owners dead"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				if mode == "Escort side swap" {
					escortResetDeployables(t, dead)
				} else {
					eliminationResetDeployables(t, dead)
				}
			})
		}
	}
}

func torbjornHero(t *testing.T) uint64 {
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			return h.GUID
		}
	}
	t.Fatal("no Torbjörn in the heroes")
	return 0
}

// resetRun is a round-based match with two owners on one team (Torbjörn, Symmetra) and a foe on the other.
type resetRun struct {
	a      *bench
	owners []*Player
	foe    *Player
	tick   func() // one server tick
	end    func() // brings the round's end with the owners alive or dead
}

// check throws each owner's deployable, ends the round and checks that the reset which takes the owners' pawns takes the
// deployables with them.
func (r resetRun) check(t *testing.T, dead bool) {
	a := r.a
	kinds := []uint64{guidname.EntityTorbjornTurret, guidname.EntitySentryTurret}
	deployables := func(p *Player, kind uint64) []*entities.Entity {
		var out []*entities.Entity
		for e := range a.m.made.Each() {
			if e.Definition == kind && e.Master == p.entity && !e.Gone() && !e.Died() {
				out = append(out, e)
			}
		}
		return out
	}
	step := func(buttons int) {
		for _, p := range r.owners {
			if p.hasBody {
				yaw := 0
				if p.mover != nil {
					yaw = p.mover.Yaw
				}
				p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Pitch: 3000, Yaw: yaw, Subframe: commands.NoSubframe}})
			}
		}
		r.tick()
	}
	for i := 0; i < 20; i++ {
		step(0)
	}
	step(btnShift)
	for i := 0; i < 4*62; i++ {
		step(0)
	}
	placed := map[*Player]*entities.Entity{}
	for i, p := range r.owners {
		got := deployables(p, kinds[i])
		if len(got) != 1 {
			t.Fatalf("%s has %d deployables of %04X standing 4 s after the throw, want 1", p.name, len(got), kinds[i]&0xFFFF)
		}
		placed[p] = got[0]
	}
	r.end()
	if dead {
		for _, p := range r.owners {
			if !a.m.combat.IsDead(p) {
				t.Fatalf("%s is not dead after the kill", p.name)
			}
			if e := placed[p]; e.Gone() || e.Died() {
				t.Fatalf("%s's %04X went with its owner's death: a death keeps it", p.name, e.Definition&0xFFFF)
			}
		}
	}
	deadAtDrop := map[*Player]bool{}
	for i := 0; i < 90*62 && len(deadAtDrop) < len(r.owners); i++ {
		deadNow := map[*Player]bool{}
		for _, p := range r.owners {
			deadNow[p] = a.m.combat.IsDead(p)
		}
		r.tick()
		for _, p := range r.owners {
			if _, seen := deadAtDrop[p]; !seen && !p.hasBody {
				deadAtDrop[p] = deadNow[p]
			}
		}
	}
	for i := 0; i < 2; i++ {
		r.tick()
	}
	for i, p := range r.owners {
		wasDead, dropped := deadAtDrop[p]
		if !dropped {
			t.Fatalf("the round's reset never took %s's pawn within 90 s", p.name)
		}
		if wasDead != dead {
			t.Fatalf("%s was dead %v at the reset, want %v", p.name, wasDead, dead)
		}
		if e := placed[p]; !e.Gone() && !e.Died() {
			t.Errorf("%s's %04X (%08X) still stands after the round's reset", p.name, e.Definition&0xFFFF, e.ID)
		}
		if left := deployables(p, kinds[i]); len(left) != 0 {
			t.Errorf("%s has %d deployables of %04X after the round's reset, want none", p.name, len(left), kinds[i]&0xFFFF)
		}
	}
}

// escortResetDeployables plays Gibraltar's competitive Escort to its side swap: the attack's clock runs out (owners killed once
// the round ended, for the dead case) and the swap's reset takes every pawn (TestACompetitiveEscortRoundChangeGivesEveryHeroAFreshSpawn).
func escortResetDeployables(t *testing.T, dead bool) {
	game, ok := testDeps(t).Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	if !ok {
		t.Skip("no Gibraltar Escort in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID) // the deployables land on the map
	c := newCartRunHeroes(t, 7, func(d *Deps) { d.Settings.Rules = map[int]expr.Value{0x2548: true}; d.Collision = library },
		[]uint64{torbjornHero(t), heroNamed(t, "Symmetra"), chargeHero})
	c.set(0, 0) // every player held 30 m above the cart: the deployables fall to the ground beside it
	a := c.a
	r := resetRun{a: a, owners: c.players[0][:2], foe: c.players[1][0], tick: func() { c.tick(1) }}
	r.end = func() {
		if _, err := a.m.SetRemainingTime(c.players[0][0], 0.5); err != nil {
			t.Fatalf("set the clock: %v", err)
		}
		for i := 0; i < 10*62 && modeStage(a) == stageRound; i++ {
			c.tick(1)
		}
		if modeStage(a) == stageRound {
			t.Fatal("the round did not end 10 s after its clock was set to 0.5 s")
		}
		if dead {
			// the swap's reset comes about 11.7 s after the round's end and a death respawns in 10 s: killed 5 s after the end, the
			// owners still lie dead at the reset
			for i := 0; i < 5*62; i++ {
				c.tick(1)
			}
			for _, p := range r.owners {
				a.m.combat.Kill(p, r.foe)
			}
			c.tick(1)
		}
	}
	r.check(t, dead)
}

// eliminationResetDeployables plays an Elimination round on Ecopoint: Antarctica to its end, the foe killed (owners alive) or
// both owners killed (owners dead); the round's reset takes the pawns (TestAnEliminationRoundChangeGivesTheSurvivorAFreshSpawn).
func eliminationResetDeployables(t *testing.T, dead bool) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, guidname.ModeElimination, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Elimination data")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID) // the deployables land on the map
	a := newBenchWith(t, game, serverOnly(func(d *Deps) { d.Collision = library }))
	owners := []*Player{a.join(1, "torb", 0), a.join(2, "sym", 0)}
	foe := a.join(3, "red", 1)
	for i, hero := range []uint64{torbjornHero(t), heroNamed(t, "Symmetra")} {
		a.spawn(owners[i])
		a.pick(owners[i], hero)
	}
	a.spawn(foe)
	a.pick(foe, chargeHero)
	for sec := 0; sec < 90 && modeStage(a) != stageRound; sec++ {
		a.run(1)
	}
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d after 90 s, want the round (%d)", got, stageRound)
	}
	r := resetRun{a: a, owners: owners, foe: foe, tick: a.step}
	r.end = func() {
		if dead {
			for _, p := range owners {
				a.m.combat.Kill(p, foe)
			}
		} else {
			a.m.combat.Kill(foe, owners[0])
		}
		a.step()
	}
	r.check(t, dead)
}

// Duplicate's end takes the copy's pets and leaves Echo's own Sticky Bombs: 0x19EB's possession n3 ends, n157 waits 3 s
// (#25691), and n45 GetAllPets(#9737, her player) -> n46 ArrayChoose(not #21591, not #28985, not the owner, not in #491) ->
// n48 ForEach -> n47 DestroyEntity ends every pet of hers left (n164 -> n165 -> n152 -> n153 took the tagged ones, 0x121 and
// 0x69, when the wait began). A pet is a made entity with a STUPetComponent (petsOf): the copied Torbjörn's turret 28B7 holds
// one and goes; a Sticky Bomb 2CBA holds none and stays, stuck or in flight, to go off a second after it sticks. With every
// made entity of hers read as a pet the bombs went at n47 with the turret; with GetAllPets read as the player entity (main)
// the turret stood on.
func TestDuplicatesEndTakesTheCopysTurretAndLeavesHerStickyBombs(t *testing.T) {
	t.Parallel()
	lib := floorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = lib },
		sceneHero{"Alpha", heroNamed(t, "Echo"), 0}, sceneHero{"Bravo", torbjornHero(t), 1})
	s.acked = map[*Player]int{} // the copy's controls reach it once its create arrived (settlePossessions)
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	idle := actor{e, steady(input{})}
	s.drive(0.2, actor{a, steady(input{})}, idle)
	s.drive(0.016, actor{a, steady(input{buttons: btnUltimate})}, idle)
	s.drive(2.5, actor{a, steady(input{})}, idle)
	look := input{pitch: 4000, held: true}
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, idle)
	s.drive(4, actor{a, steady(look)}, idle)
	turret := torbTurretOf(s)
	if turret == nil {
		t.Fatalf("no turret 4 s after Echo pressed shift as the duplicate of Torbjörn (driving a copy: %v)", a.driven() != nil)
	}
	for i := 0; i < 20*62 && a.driven() != nil; i++ {
		s.drive(0.016, actor{a, steady(input{})}, idle)
	}
	if a.driven() != nil {
		t.Fatal("the duplicate did not end in 20 s")
	}
	// 2.5 s into n157's 3 s: a volley, its first three looking down (they stick on the floor), the last three level (in flight)
	s.drive(2.5, actor{a, steady(input{})}, idle)
	bombs := func() (standing, stuck, flying int) {
		for _, m := range s.madeAll() {
			if m.Definition&0xFFFF == 0x2CBA && m.Master == a.entity && !m.Gone() {
				standing++
			}
		}
		for _, r := range s.a.m.combat.Rockets() {
			if r.Stuck {
				stuck++
			} else {
				flying++
			}
		}
		return
	}
	var stuck, flying int // the bombs the frame before the turret went
	for i := 0; i < 3*62 && !turret.Gone(); i++ {
		in := input{}
		if i < 30 {
			in.buttons = echoSticky
		}
		if i < 12 {
			in.pitch = 4000
		}
		_, stuck, flying = bombs()
		s.drive(0.016, actor{a, steady(in)}, idle)
	}
	if !turret.Gone() {
		t.Fatalf("the copy's turret %08X still stands 5.5 s after the duplicate's end", turret.ID)
	}
	if stuck == 0 || flying == 0 {
		t.Fatalf("the frame before the turret went %d bombs were stuck and %d in flight: the volley missed n47's frame", stuck, flying)
	}
	if standing, _, _ := bombs(); standing != stuck+flying {
		t.Errorf("%d of Echo's Sticky Bombs stand once Duplicate's end took the turret, want the %d stuck and %d in flight before it", standing, stuck, flying)
	}
}
