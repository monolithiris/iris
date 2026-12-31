// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Round 26 (docs/RETRIBUTION.md): the units' AI by their graphs, the specials' cut-scenes by their spots' 0x13FB, the mission
// camera slice from the start, no On Fire in a mission, and the team score.

// unitAt makes a unit of the kind as the spawn service makes one (stormMake), level with the player, metres away along x: its
// made body on its made controller. The Assassin blinks in first (0x13C3 n35-n38): she is put back once her blink is over.
func unitAt(a *bench, p *Player, kind uint64, metres float64) *entities.Entity {
	f := p.feet()
	at := [3]float64{f[0] + metres, f[1], f[2]}
	u := a.stormMake(kind, at, f)
	if u != nil && kind == guidname.HeroAssassin {
		blinkedIn(a, p, u)
		a.m.putSpawned(u, at, 0)
	}
	return u
}

// blinkVar is the Assassin's blink's state, #13401e (0x13C3 n38 sets it, n16 clears it).
const blinkVar = 13401

// blinkedIn runs the bench until the Assassin's blink chain is over (#13401e back to 0), at most 20 s.
func blinkedIn(a *bench, p *Player, u *entities.Entity) {
	on := func() bool {
		v := u.Script().Comp.EntityVar(blinkVar, false)
		return v != nil && expr.ToInt(v.Value(), 0) != 0
	}
	for end := a.now + 20; a.now < end; {
		a.combatHeal(p)
		a.live(0.05, p)
		if a.now > end-19.5 && !on() {
			return
		}
	}
	a.t.Logf("the Assassin's blink #13401e is still on after 20 s")
}

// killBy kills a made unit by the player's blast (the player its killer), again every half second while a special's intro
// holds it unhurt (its spot's 0x147B n6), at most 10 s.
func killBy(a *bench, p *Player, u *entities.Entity) {
	a.m.combat.Explode(p, combat.Vec(madeChest(a, u)), func(d float64) float64 {
		if d <= 1 {
			return 1e6
		}
		return 0
	}, 1)
	a.run(0.1)
	for end := a.now + 10; !u.Died() && a.now < end; a.run(0.5) {
		a.m.combat.Explode(p, combat.Vec(madeChest(a, u)), func(d float64) float64 { return 1e6 }, 1)
	}
	if !u.Died() {
		a.t.Fatalf("%s survived the blast: health %v", u.Name(), a.m.combat.VitalsAt(u.ID))
	}
}

// Catches: a unit standing idle once its arrival is over (live round 25: the assassin crouched by a pillar doing nothing): every
// kind hurts a player 15 m off within its time (the Trooper's rifle bursts, the Enforcer's charged shotgun, the Sniper's
// shot, the Heavy Assault's minigun, the Assassin's rush and pounce).
func TestARetributionEveryUnitAttacksSoonAfterItsArrival(t *testing.T) {
	for _, c := range []struct {
		kind   uint64
		within float64
	}{
		{guidname.HeroTrooper, 6}, {guidname.HeroEnforcer, 6}, {guidname.HeroSniper, 12}, {guidname.HeroHeavyAssault, 10}, {guidname.HeroAssassin, 6},
	} {
		a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
		a.runToPlay()
		unitAt(a, p, c.kind, 15)
		hit := false
		for end := a.now + c.within; a.now < end && !hit; {
			a.combatHeal(p)
			a.live(0.1, p)
			hit = p.Stats().Value(guidname.StatDamageTaken) > 0
		}
		if !hit {
			t.Errorf("unit %X did not hurt the player within %.0f s", c.kind, c.within)
		}
	}
}

// Catches: the mission HUD's teammate cards coming on only at the first special's cut-scene (live round 25): the mission camera
// slice of 0xF45 runs on a mission player's body from his first spawn.
func TestARetributionMissionBodiesRunTheCameraSliceFromTheStart(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	if p.bodyScript == nil || p.bodyScript.Comp.Running(introGraph) == nil {
		t.Fatal("no 0xF45 slice on the mission player's body at the start of play")
	}
}

// Catches: a mission building On Fire (live round 25: retail's portraits never burn in the Archives): kills score nothing on
// the meter.
func TestARetributionHasNoOnFire(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	for _, u := range a.runToFight(guidname.HeroTrooper, guidname.HeroSniper, guidname.HeroTrooper) {
		killBy(a, p, u)
	}
	a.live(1, p)
	if p.fire == nil || p.fire.Score() != 0 || p.fire.OnFire() {
		t.Fatalf("the player's On Fire %v", p.fire)
	}
}

// Catches: the team score and the objectives' bonuses losing their source: a unit's death on its 0x143A (0x3E -> n32: 0x865 to
// the mode) scores 0x1462's points by its kind (10 a trooper, 80 a sniper) into the shown #8641e (times #176, 1.1), and the
// breach's step sends 0x7B6 (0x105C) into 0x1462's survival bonus (#14006e, 500 for the breach).
func TestARetributionKillsAndTheBreachScoreTheTeam(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	for _, u := range a.runToFight(guidname.HeroTrooper, guidname.HeroSniper) {
		killBy(a, p, u)
	}
	a.live(1, p)
	score := expr.Float(a.m.mode.Comp.EntityVar(8641, true).Value())
	if score < 98 || score > 100 {
		t.Fatalf("team score %v after a trooper and a sniper, want 99", score)
	}

	a, p = retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(2, p)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	p.mover.Position = [3]float64{-91, 3.15, -100.5} // by the breach's prompt
	a.live(2, p)
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	a.live(2, p) // round 39: each completed part holds 0.5 s (nodes.completionHold), the breach's two nest
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	a.live(3, p)
	bonus, _ := a.m.mode.Comp.EntityVar(14006, true).Value().(expr.Array)
	if len(bonus) == 0 || expr.Float(bonus[0]) != 500 {
		t.Fatalf("the breach's survival bonus %v", bonus)
	}
}
