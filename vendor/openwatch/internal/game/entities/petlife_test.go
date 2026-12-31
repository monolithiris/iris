// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// A pet (a definition with a STUPetComponent, which holds no life) has no engine life: Torbjorn's turret 0x28B7 and
// Junkrat's Steel Trap 0x103A stand past LifeSeconds (ob2 2026-11-01: the turret went at 120.0 s, "its life is over"),
// and go when their master changes hero (pet flag m_deathGeneratesCombatEvent: destroyed; a pet without it goes silently).
// Catches: the hand-coded 120 s life on pets; deployables kept after a swap.
func TestPetsHaveNoHandLifeAndGoWithTheirMastersHero(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	ids := map[uint64]uint32{}
	for _, def := range []uint64{guidname.EntityTorbjornTurret, guidname.EntitySteelTrap, guidname.EntityOrisaBarrier} {
		id, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: def, Position: expr.Vec3{Z: -5.3}, Unshown: true})
		if !ok {
			t.Fatalf("%04X not made", def&0xFFFF)
		}
		ids[def] = id
	}
	frames := int(entities.LifeSeconds*1000/16) + 120
	for f := 1; f <= frames; f++ {
		set.Step(f)
	}
	for def, id := range ids {
		if set.Get(id) == nil && def != guidname.EntityOrisaBarrier {
			t.Errorf("pet %04X went within %d frames: a pet has no engine life", def&0xFFFF, frames)
		}
	}
	h.swapTo = guidname.HeroTracer + 1
	dead := int(entities.DeadTime(store, set.Get(ids[guidname.EntityTorbjornTurret]).Record)*1000)/16 + 2 // the longest: the turret's 5 s
	for f := 1; f <= dead; f++ {
		set.Step(frames + f)
	}
	for _, def := range []uint64{guidname.EntityTorbjornTurret, guidname.EntitySteelTrap} {
		if set.Get(ids[def]) != nil {
			t.Errorf("pet %04X stands after its master changed hero", def&0xFFFF)
		}
	}
}

// A deployable its master's hero swap ends is destroyed the way a killed one is, not taken away silently: it dies (its
// graphs read #478, entity.dead) and its own graph plays the destroy effect and removes it. Symmetra's sentry 0x2658 runs
// 0x157F: n0 BooleanSwitch #478 onTrue -> n11 effect 0x468 -> n65 Wait 0.05 -> n10 "Remove an entity" (self), so it
// stands dead for a few frames and goes before DeadSeconds. Catches: the swap removing the pet at once (no death, no
// destroy effect on the clients).
func TestADeployableEndedByTheSwapDiesAndItsGraphRemovesIt(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	id, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: guidname.EntitySentryTurret, Position: expr.Vec3{Z: -5.3}, Unshown: true})
	if !ok {
		t.Fatal("sentry 2658 not made")
	}
	for f := 1; f <= 60; f++ {
		set.Step(f)
	}
	if set.Get(id) == nil {
		t.Fatal("the sentry went before the swap")
	}
	h.swapTo = guidname.HeroTracer + 1
	set.Step(61)
	e := set.Get(id)
	if e == nil || !e.Died() || !e.Doomed() {
		t.Fatalf("after the swap the sentry is %v: want it there, dead and doomed (the graph plays its going)", e)
	}
	limit := int(entities.DeadSeconds*1000)/16 - 1
	for f := 62; f <= 61+limit; f++ {
		set.Step(f)
		if set.Get(id) == nil {
			return // its graph removed it (0x157F n10)
		}
	}
	t.Errorf("the dead sentry still stands %d frames after the swap: its graph's Remove (0x157F n10) never ran", limit)
}

// A deployable whose master leaves dies as at a hero swap (the leave ends the master's hero, the rule of the pet flag
// m_deathGeneratesCombatEvent, HYPOTHESIS as the swap's), so its own graph plays the destroy effect (sentry 0x157F n0 #478 -> n11 effect
// 0x468 -> n10 Remove) instead of vanishing. Catches: the master's leave removing the pet at once, silently.
func TestADeployableWhoseMasterLeftDiesAndItsGraphRemovesIt(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	id, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: guidname.EntitySentryTurret, Position: expr.Vec3{Z: -5.3}, Unshown: true})
	if !ok {
		t.Fatal("sentry 2658 not made")
	}
	for f := 1; f <= 60; f++ {
		set.Step(f)
	}
	h.left = true
	set.Step(61)
	e := set.Get(id)
	if e == nil || !e.Died() {
		t.Fatalf("after its master left the sentry is %v: want it there and dead (its graph plays its going)", e)
	}
	limit := int(entities.DeadSeconds*1000)/16 - 1
	for f := 62; f <= 61+limit; f++ {
		set.Step(f)
		if set.Get(id) == nil {
			return
		}
	}
	t.Errorf("the dead sentry still stands %d frames after its master left: its graph's Remove (0x157F n10) never ran", limit)
}

// A dead made entity whose graphs do not remove it and whose look shows it dead stays for its health component's m_deathCleanupTime
// seconds: Torbjorn's turret 0x28B7 holds 5 (no graph of it removes it: 1688 n0 #478 -> n2 message 0x6D + n3 effect 0x18C,
// three sounds; its set 0x996 plays the break for the dead category), Ashe's B.O.B. 0x25C3 the class default 7.5 (its set
// 0x966 has a dead clip). The client has no reader of that field (data +0x5C), so it is the server's: INFERRED as the dead
// time from the turret being the one pet tuned off the default. Catches: the hand-coded 0.5 s that took the turret away before
// its break could show (PR 110: "no break animation, it just disappears").
func TestADeadMadeEntityStaysForItsHealthComponentsDeadTime(t *testing.T) {
	t.Parallel()
	deadFor(t, map[uint64]float64{guidname.EntityTorbjornTurret: 5, guidname.EntityBob: 7.5})
}

// A dead made entity whose look shows no wreck goes after DeadSeconds, not its 7.5 s DeadTime: Junkrat's Steel Trap 0x103A
// has no blend set, Sigma's barrier 0x2D25 (set 0xAEF), Brigitte's 0x2284 (0x60A, aim updater but no dead clip), Orisa's
// 0x14A1 and Junkrat's Concussion Mine 0x0F9B none for parameter 0x8A's dead category. Nothing on the client hides their
// models, so with
// DeadTime they stood intact 7.5 s after their death. Catches: live b4106d9f's DeadTime on every dead made entity.
func TestADeadMadeEntityWithNoDeadClipGoesAfterDeadSeconds(t *testing.T) {
	t.Parallel()
	deadFor(t, map[uint64]float64{guidname.EntitySteelTrap: entities.DeadSeconds, guidname.EntitySigmaBarrier: entities.DeadSeconds,
		guidname.EntityBrigitteBarrier: entities.DeadSeconds, guidname.EntityOrisaBarrier: entities.DeadSeconds, guidname.EntityConcussionMine: entities.DeadSeconds})
}

// Catches: the Archives enemies vanishing half a second after they die: their blend sets have no dead clip, but they are hero
// bodies whose health component names 7.5 s, and the retail recording shows them lying on the ground. Their own graph 0x0E62
// takes them away (GraphsTakeItAway: match TestADeadMadeUnitIsTakenAwayByItsBodyGraphAfterEightSeconds); this is the stand-in
// for a body whose graphs do not.
func TestAnArchivesEnemyBodyStaysForItsHealthComponentsDeadTime(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	for _, def := range []uint64{0x040000000000184A, 0x0400000000001842, 0x040000000000187E} {
		record, ok := store.Definition(def)
		if !ok {
			t.Fatalf("%04X not in the install", def&0xFFFF)
		}
		if got := entities.BodyDeadTime(store, record); got != 7.5 {
			t.Errorf("%04X stays %v s, want 7.5", def&0xFFFF, got)
		}
	}
}

// deadFor makes each definition, kills it by its master's hero swap (pet flag m_deathGeneratesCombatEvent) or by Died, and checks it goes the
// given seconds after its death.
func deadFor(t *testing.T, want map[uint64]float64) {
	t.Helper()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	ids := map[uint64]uint32{}
	for def := range want {
		id, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: def, Position: expr.Vec3{Z: -5.3}, Unshown: true})
		if !ok {
			t.Fatalf("%04X not made", def&0xFFFF)
		}
		ids[def] = id
	}
	for f := 1; f <= 60; f++ {
		set.Step(f)
	}
	for _, id := range ids {
		set.Died(id)
	}
	set.Step(61)
	gone := map[uint64]int{}
	for f := 62; f <= 61+8*1000/16; f++ {
		set.Step(f)
		for def, id := range ids {
			if _, seen := gone[def]; !seen && set.Get(id) == nil {
				gone[def] = f - 61
			}
		}
	}
	for def, secs := range want {
		f, ok := gone[def]
		limit := int(secs * 1000 / 16)
		if !ok || f < limit || f > limit+2 {
			t.Errorf("%04X went %d frames after its death (gone %v), want %d (%.1f s)", def&0xFFFF, f, ok, limit, secs)
		}
	}
}

// rt2: the keep limit ends a deployable (pet flag m_deathGeneratesCombatEvent: Torbjorn's turret 0x28B7, keep 1) as a killed one (it dies,
// its graph plays its destroy), but replaces a pet without that flag silently: Brigitte's barrier 0x2284 (keep 1,
// m_deathGeneratesCombatEvent 0), which her graph 0x0EE3 remakes after a break, must not die (match
// TestBrigittesBarrierBreaksUnderSoldierFire). Catches the keep limit killing every pet (dd1).
func TestTheKeepLimitKillsOnlyDeployables(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	for _, c := range []struct {
		def  uint64
		dies bool
	}{{guidname.EntityBrigitteBarrier, false}, {guidname.EntityTorbjornTurret, true}, {guidname.EntityConcussionMine, true}} {
		first, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: c.def, Position: expr.Vec3{Z: -5.3}, Unshown: true})
		if !ok {
			t.Fatalf("%04X not made", c.def&0xFFFF)
		}
		set.Step(1)
		old := set.Get(first)
		if _, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: c.def, Position: expr.Vec3{Z: -6}, Unshown: true}); !ok {
			t.Fatalf("second %04X not made", c.def&0xFFFF)
		}
		set.Step(2)
		if old.Died() != c.dies {
			t.Errorf("%04X replaced by the keep limit: died %v, want %v", c.def&0xFFFF, old.Died(), c.dies)
		}
		if !c.dies && !old.Gone() {
			t.Errorf("%04X replaced by the keep limit still stands", c.def&0xFFFF)
		}
	}
}

// The keep limit is the maker's to apply: a maker that clobbers (Torbjorn's 0x017E n5 sets m_clobberOldestPetThisType 1; an
// absent field is the same) makes the oldest pet of the definition go (his turret 0x28B7, keep 1); one whose field names 0
// (0x0BA6 n1, 0x0EE3 n8) keeps the oldest, and its new pet is not made. Catches: the oldest pet clobbered whatever its maker
// says, or a non-clobbering maker letting its master keep more than the limit.
func TestOnlyAMakerThatClobbersEndsTheOldestPet(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	for _, noClobber := range []bool{false, true} {
		set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
		first, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: guidname.EntityTorbjornTurret, Position: expr.Vec3{Z: -5.3}, Unshown: true, NoClobber: noClobber})
		if !ok {
			t.Fatal("turret not made")
		}
		set.Step(1)
		old := set.Get(first)
		_, made := set.MakeEntity(nodes.Making{Maker: body, Definition: guidname.EntityTorbjornTurret, Position: expr.Vec3{Z: -6}, Unshown: true, NoClobber: noClobber})
		set.Step(2)
		if old.Died() == noClobber || made == noClobber {
			t.Errorf("no clobber %v: the first turret died %v, the second made %v", noClobber, old.Died(), made)
		}
	}
}

// Every pet of a hero its master no longer plays goes, at once when its m_deathGeneratesCombatEvent is clear: Mei's wall 0x090B,
// her drone 0x0946, Orisa's barrier 0x14A1 and the dragons 0x02BA (which a player reported) alike. The flag names a combat
// event on the pet's death, not a swap. Catches: the swap read from m_deathGeneratesCombatEvent, a table of the dragons.
func TestEveryPetOfTheFormerHeroGoesOnASwap(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	h := &host{health: map[uint32][3]float64{}}
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	ids := map[uint64]uint32{}
	for _, def := range []uint64{guidname.EntityCryoFreeze, guidname.EntityBlizzard, guidname.EntityOrisaBarrier, guidname.EntityDragonstrike} {
		id, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: def, Position: expr.Vec3{Z: -5.3}, Unshown: true})
		if !ok {
			t.Fatalf("%04X not made", def&0xFFFF)
		}
		ids[def] = id
	}
	set.Step(1)
	h.swapTo = guidname.HeroTracer + 1
	set.Step(2)
	for def, id := range ids {
		if set.Get(id) != nil {
			t.Errorf("%04X stands after its master changed hero", def&0xFFFF)
		}
	}
}
