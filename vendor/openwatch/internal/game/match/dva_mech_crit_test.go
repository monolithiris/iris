// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
)

// mechVersus is D.Va driving her mech 30 m clear of the spawn with a foe of the hero 10 m ahead of it on +z.
func mechVersus(t *testing.T, foeHero uint64) (*scene, *Player, *Player) {
	t.Helper()
	dva := heroGUID(t, testDeps(t), "D.Va")
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", dva, 0}, sceneHero{"Bravo", foeHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	for i := 0; i < 20 && a.handingOver(); i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() == nil {
		t.Fatalf("D.Va's controls never reached the mech (pending %v)", a.pending != nil)
	}
	s.drive(0.1, actor{a, steady(input{})}) // the mech keeps the pilot's facing until its first command's yaw (0: +z)
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 10})
	return s, a, foe
}

// mechTarget is the driven mech as a shot meets it: its model's volumes at its feet, by its facing, under its pose.
func mechTarget(s *scene, a *Player) combat.Target {
	d := a.driven()
	return combat.Target{Feet: d.mover.Position, Yaw: float64(d.mover.Yaw) * 2 * math.Pi / 65536,
		Volumes: arena{s.a.m}.BodyVolumes(d.pet.ID, d.definition)}
}

// shotAt is a ray from a point of the mech's frame (x right, y up, z its facing), 8 m out, level, at the same point on the
// other side of it: origin and direction in the world.
func shotAt(t combat.Target, side, up, front float64) (origin, direction combat.Vec) {
	s, c := math.Sin(t.Yaw), math.Cos(t.Yaw)
	to := func(x, y, z float64) combat.Vec {
		return combat.Vec{t.Feet[0] + x*c + z*s, t.Feet[1] + y, t.Feet[2] - x*s + z*c}
	}
	return to(side, up, front*8), combat.Vec{-front * s, 0, -front * c}
}

// Catches: the mech hit as a plain capsule, every point above a height all round it critical (the model's own crit is one
// capsule on the front of its body, model 0x11CE region 0x0DA000000000000D, bone 3, r 0.25 from y 1.72 z 0.83 to y 1.78 z 0.63:
// the client's own volume). A level shot from ahead at it is critical; the same shot from behind and a shot at the shoulder
// height off to the side are not; after a half turn the crit is on the other side of the world.
func TestDVasMechIsCriticalOnlyInTheCapsuleOnItsFront(t *testing.T) {
	t.Parallel()
	s, a, _ := mechVersus(t, tankHero)
	check := func(what string, tg combat.Target, front, side, up float64, hits, head bool) {
		t.Helper()
		o, d := shotAt(tg, side, up, front)
		_, gotHead, ok := tg.Trace(o, d, 30)
		if ok != hits || gotHead != head {
			t.Errorf("%s: met %v head %v, want met %v head %v", what, ok, gotHead, hits, head)
		}
	}
	tg := mechTarget(s, a)
	heads := 0
	var crit combat.Volume
	for _, v := range tg.Volumes {
		if v.Head {
			heads++
			crit = v
		}
	}
	if heads != 1 || len(tg.Volumes) != 20 {
		t.Fatalf("the mech has %d volumes, %d of them critical, want 20 and 1", len(tg.Volumes), heads)
	}
	y := (crit.A[1] + crit.B[1]) / 2
	if z := max(crit.A[2], crit.B[2]); z < 0.5 {
		t.Fatalf("the crit capsule %+v is not on the mech's front", crit)
	}
	check("from ahead at the crit", tg, 1, crit.A[0], y, true, true)
	check("from behind at the crit's height", tg, -1, crit.A[0], y, true, false)
	check("from the side of the torso's top", tg, 1, 0.9, 1.76, true, false)
	yaw := d180(a)
	s.drive(0.2, actor{a, steady(input{yaw: yaw})})
	turned := mechTarget(s, a)
	if math.Abs(math.Remainder(turned.Yaw-tg.Yaw, 2*math.Pi)) < 3 {
		t.Fatalf("the mech did not turn: yaw %v -> %v", tg.Yaw, turned.Yaw)
	}
	check("from its new ahead at the crit", turned, 1, crit.A[0], y, true, true)
}

// d180 is the command yaw half a turn from the mech's facing.
func d180(a *Player) int { return (a.driven().mover.Yaw + 32768) % 65536 }

// Catches: the pilot's concealing state with no team (0x26A n137) not modelled, her word without bit 9, so the client ignores
// her Set Invisible states and draws her third-person model in the mech's first-person view (dv1 run: looking down, the pilot
// fills the screen). While she rides her word has bit 9 (0x200), and she is hidden from an enemy and from herself.
func TestDVasPilotIsHiddenFromEveryViewerWhileSheRides(t *testing.T) {
	t.Parallel()
	s, a, foe := mechVersus(t, tankHero)
	if bits := a.concealBits(); bits != concealAllBit {
		t.Fatalf("the pilot's concealment bits are %#x while she rides, want bit 9", bits)
	}
	if !s.a.m.hiddenBody(a, foe.body) || !s.a.m.hiddenBody(a, a.driven().pet.ID) {
		t.Errorf("the pilot is not hidden from an enemy (%v) or from her mech (%v)", s.a.m.hiddenBody(a, foe.body), s.a.m.hiddenBody(a, a.driven().pet.ID))
	}
}

// shootMech has the foe fire one primary shot at a world point and reports what the mech's pools and the pilot lost.
func shootMech(s *scene, a, foe *Player, at [3]float64) (mech, pilot float64) {
	data, _ := s.a.m.deps.Movers.Data(foe.bodyGUID())
	f := foe.mover.Position
	dx, dy, dz := at[0]-f[0], at[1]-f[1]-data.Eye, at[2]-f[2]
	yaw := int(math.Round(math.Atan2(dx, dz) * 65536 / (2 * math.Pi)))
	pitch := int(math.Round(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)))
	c := s.a.m.combat
	pilotNow := func() float64 { // made at full the first time a shot looks at her
		if v := c.Vitals(a.body); v != nil {
			return v.Total()
		}
		return 0
	}
	mech0, pilot0 := healthOf(s, a), pilotNow()
	s.drive(0.1, actor{foe, steady(input{yaw: yaw, pitch: pitch})})
	s.drive(0.05, actor{foe, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch})})
	s.drive(0.5, actor{foe, steady(input{yaw: yaw, pitch: pitch})})
	if pilot0 == 0 {
		pilot0 = pilotNow() // she had no record before this shot looked at her: a hit on her shows only against her full pools
		if pools := a.Pools(); pilot0 != pools[0]+pools[1]+pools[2] {
			return healthOf(s, a), pools[0] + pools[1] + pools[2] - pilot0
		}
	}
	return mech0 - healthOf(s, a), pilot0 - pilotNow()
}

// Catches: the shots of a foe as the client's own volumes take them, end to end. A shot at the crit capsule from ahead costs the
// mech 40 less armour, a shot at the back of its body at the same height 20 less armour, and the pilot inside it takes nothing,
// not even from a shot at her feet between the mech's legs (no volume of the mech there).
func TestAFoesRifleCritsTheMechOnlyOnItsFrontAndNeverHurtsThePilot(t *testing.T) {
	t.Parallel()
	soldier := heroGUID(t, testDeps(t), "Soldier: 76")
	s, a, foe := mechVersus(t, soldier)
	feet := a.driven().mover.Position
	front := [3]float64{feet[0], feet[1] + 1.75, feet[2] + 0.73} // the mech faces +z, as the foe's offset is laid out
	if y := mechTarget(s, a).Yaw; math.Abs(math.Remainder(y, 2*math.Pi)) > 0.1 {
		t.Fatalf("the mech faces yaw %v, not +z", y)
	}
	if mech, pilot := shootMech(s, a, foe, front); mech != 35 || pilot != 0 {
		t.Errorf("a shot at the crit from ahead took %v of the mech and %v of the pilot, want 35 and 0", mech, pilot)
	}
	s.placeFrom(foe, a, [3]float64{0, 0, -10})
	if mech, pilot := shootMech(s, a, foe, [3]float64{feet[0], feet[1] + 1.75, feet[2]}); mech != 15 || pilot != 0 {
		t.Errorf("a shot at the back at the crit's height took %v of the mech and %v of the pilot, want 15 and 0", mech, pilot)
	}
	s.placeFrom(foe, a, [3]float64{0, 0, 10})
	if _, pilot := shootMech(s, a, foe, [3]float64{feet[0], feet[1] + 0.15, feet[2]}); pilot != 0 {
		t.Errorf("a shot between the mech's legs took %v of the pilot, want 0", pilot)
	}
}

func TestDVasDamageEjectMirrorsItsAuthoredMechAnimation(t *testing.T) {
	t.Parallel()
	s, dva, foe := mechVersus(t, guidname.HeroSoldier76)
	owner, watcher := viewOf(t, s.a, dva), viewOf(t, s.a, foe)
	mech := dva.driven().pet
	idle := steady(input{})
	s.drive(0.24, actor{dva, idle}, actor{foe, idle})
	const mechGraph, deathAnim, cockpitFade = 0x276, 10, 51
	if owner.Instance(mech.ID, mechGraph) == 0 || watcher.Instance(mech.ID, mechGraph) == 0 {
		t.Fatal("the mech's graph did not reach both clients")
	}
	matchCombat := s.a.m.combat
	feet := mech.Mover().Position
	centre := combat.Vec{feet[0], feet[1] + 1, feet[2]}
	matchCombat.Explode(foe, centre, func(distance float64) float64 {
		if distance <= 2 {
			return 1000
		}
		return 0
	}, 2)
	if vitals := matchCombat.Vitals(mech.ID); vitals == nil || !vitals.NoHealthLeft() {
		t.Fatal("the hit did not deplete the driven mech's health")
	}

	s.drive(0.24, actor{dva, idle}, actor{foe, idle})
	if dva.driving == nil || matchCombat.IsDead(dva) {
		t.Fatal("the pilot should survive and still be in the mech during the first ejection phase")
	}
	inst := mech.Component().Running(mechGraph)
	if inst == nil || !runtime.NodeStateIsOn(inst, inst.Graph.State(deathAnim)) {
		t.Error("the lethal hit did not start the mech's damage ejection animation")
	}
	if !owner.State(mech.ID, mechGraph, deathAnim) || !watcher.State(mech.ID, mechGraph, deathAnim) {
		t.Errorf("the damage ejection animation before release reached owner=%v watcher=%v", owner.Edges(mech.ID, mechGraph, deathAnim), watcher.Edges(mech.ID, mechGraph, deathAnim))
	}
	firstPhaseEnd := s.a.tick

	s.drive(0.67, actor{dva, idle}, actor{foe, idle})
	if !owner.State(mech.ID, mechGraph, cockpitFade) {
		t.Errorf("the mech did not signal the cockpit fade before release: %v", owner.Edges(mech.ID, mechGraph, cockpitFade))
	}
	s.drive(0.24, actor{dva, idle}, actor{foe, idle})
	if dva.driving != nil || matchCombat.IsDead(dva) {
		t.Error("the damage ejection did not return control to the living pilot")
	}
	const pilotGraph, pilotAnim = 0x26A, 27
	if !owner.State(dva.body, pilotGraph, pilotAnim) || !watcher.State(dva.body, pilotGraph, pilotAnim) {
		t.Errorf("the pilot's ejection animation after release reached owner=%v watcher=%v", owner.Edges(dva.body, pilotGraph, pilotAnim), watcher.Edges(dva.body, pilotGraph, pilotAnim))
	}
	for _, effect := range []int{16, 30} {
		ownerPlays, watcherPlays := owner.Ran(mech.ID, mechGraph, effect), watcher.Ran(mech.ID, mechGraph, effect)
		if len(ownerPlays) != 1 || len(watcherPlays) != 1 || ownerPlays[0] > firstPhaseEnd || watcherPlays[0] > firstPhaseEnd {
			t.Errorf("damage ejection effect n%d must play once before release: owner=%v watcher=%v", effect, ownerPlays, watcherPlays)
		}
	}
}

// The line-of-sight filter 0x...2B passes an enemy's driven mech as it passes a hero body: its entries leave the mech
// undecided (component 0x8D word 0, match.body.receiver_word) and the mech's own definition's receiver answers 0 to it, as a
// hero body's 0x...15 does. Catches: the receiver looked up by the hero bodies' definitions alone, so the mech, a made entity,
// had none and answered 13 (rayfilter's noReceiverHostile) and blocked the sight cast.
func TestTheSightFilterPassesAnEnemysDrivenMech(t *testing.T) {
	t.Parallel()
	s, a, foe := mechVersus(t, tankHero)
	m := s.a.m
	w := searchWorld{m}
	mech, ok := w.Facts(a.driven().pet.ID)
	if !ok || !mech.Hero {
		t.Fatalf("the mech's facts %+v (known %v), want a hero body's", mech, ok)
	}
	from, _ := w.Facts(foe.body)
	if m.castMeetsBody(0x069000000000002B, m.deps.castCategory(0x069000000000002B), from, mech) {
		t.Errorf("the sight filter 0x...2B meets an enemy's driven mech (definition %#x)", a.driven().definition)
	}
}
