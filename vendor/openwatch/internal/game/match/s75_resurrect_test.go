// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/script/expr"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// s75 (community report from the public server: "Resurrect being bugged, not working/not allow people to respawn"): Mercy's
// Resurrect (0xCA, E) on a dead teammate, on the Practice Range bench, every player's client view kept (s73's scene). The
// revived teammate stands alive where it fell with its full health on the server and in every client, and stays so past the
// respawn wait it had (no late respawn takes it to its room); a death the Resurrect does not undo still comes back after its wait.
type s75Scene struct {
	*s73Scene
	mercys []*Player // the casters: x.me first
	wait   float64   // the respawn wait the bench gives every body's 0x0C8E (s75Wait); 0 for the mode's own
}

// s75New is s73's scene with n Mercys (the first is x.me), the teammate (Reinhardt) 2 m ahead of the first and the enemy
// Soldier: 76 off to the side.
func s75New(t *testing.T, n int) *s75Scene {
	t.Helper()
	return s75NewOn(t, n, practice([2]int{n + 1, 1}), 10)
}

// s75NewOn is s75New on a map of a mode. A wait above 0 is the respawn wait the bench gives every body of the mode's body script
// 0x0C8E (wait), each body the match makes included (a revive's too); 0 leaves the mode's own.
func s75NewOn(t *testing.T, n int, game catalog.GameMap, wait float64) *s75Scene {
	t.Helper()
	game.TeamSizes = [2]int{n + 1, 1}
	rng := game.ModeGUID == catalog.PracticeRange.ModeGUID
	if !rng && os.Getenv("OW_COLLISION_CACHE") == "" {
		t.Skip("a mode's map needs its floor: set OW_COLLISION_CACHE")
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) {
		d.Bots = &bots.Table{}
		if rng {
			d.Collision = modelFloorLibrary(t, game)
			return
		}
		lib, err := collision.NewLibrary(testutil.DataDir(t), os.Getenv("OW_COLLISION_CACHE"), "", nil, quiet{})
		if err != nil {
			t.Fatal(err)
		}
		d.Collision = lib
	}), frames: map[*Player]uint32{}}
	who := []sceneHero{{"Alpha", heroNamed(t, "Mercy"), 0}, {"Charlie", heroNamed(t, "Reinhardt"), 0}, {"Bravo", heroNamed(t, "Soldier: 76"), 1}}
	for i := 1; i < n; i++ {
		who = append(who, sceneHero{"Delta", heroNamed(t, "Mercy"), 0})
	}
	x := &s73Scene{scene: s, lost: map[*Player]map[int]bool{}, acks: map[*Player]int{}, drops: map[*Player]int{}}
	for i, h := range who {
		p := s.a.join(uint64(i+1), h.name, h.team)
		s.order = append(s.order, p)
		x.lost[p] = map[int]bool{}
		x.views = append(x.views, x.s73View(t, p))
	}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	for i, h := range who {
		s.a.pick(s.order[i], h.hero)
	}
	s.a.run(1)
	for i := 0; i < 60*62 && !s75Bodies(s.order); i++ {
		s.a.step()
	}
	if !s75Bodies(s.order) {
		t.Fatal("no bodies after a minute")
	}
	x.me, x.ally, x.foe = s.order[0], s.order[1], s.order[2]
	y := &s75Scene{s73Scene: x, mercys: []*Player{x.me}, wait: wait}
	y.mercys = append(y.mercys, s.order[3:]...)
	y.press(1, nil)
	if rng {
		s.placeFrom(x.me, x.me, [3]float64{0, 0, 30})
		s.placeFrom(x.foe, x.me, [3]float64{8, 0, 10})
	} else {
		// a mode's spawn room keeps its team from harm: Mercy stands on the round's control point (the enemy stays in his room)
		// from when the mode names it until a second into the round
		round := -1
		for i := 0; i < 300*62 && (round < 0 || i < round+62); i++ {
			s.a.skipIdle(x.me, 1, stageSetup)
			s.a.step()
			if point := activePoint(s.a); point != nil {
				at, _, _ := point.Pose()
				x.me.mover.Relocate(at)
				x.ally.mover.Relocate([3]float64{at[0], at[1], at[2] + 2})
			}
			if round < 0 && modeStage(s.a) == stageRound {
				round = i
			}
		}
		if round < 0 || activePoint(s.a) == nil {
			t.Fatal("no round with a control point in 300 s")
		}
		s.a.run(0.2)
	}
	s.placeFrom(x.ally, x.me, [3]float64{0, 0, 2})
	for i, m := range y.mercys[1:] {
		s.placeFrom(m, x.me, [3]float64{-1 - float64(i), 0, 0})
	}
	if wait > 0 {
		// the Practice Range waits 3 s (respawnSecondsOf), shorter than Resurrect's cast: the bench waits as a mode does (QP's 10 s)
		s.a.m.respawn = wait
	}
	y.press(0.5, nil)
	return y
}

func s75Bodies(players []*Player) bool {
	for _, p := range players {
		if !p.hasBody || p.bodyScript == nil {
			return false
		}
	}
	return true
}

// s75BodyWait is the respawn wait the body's script 0x0C8E holds (9575, n240's from 2153), 0 without one.
func s75BodyWait(p *Player) float64 {
	if inst := instanceOf(p, 0x0C8E); inst != nil {
		if v := inst.FindVar(expr.InstanceScope, 9575, false); v != nil {
			return expr.Float(v.Value())
		}
	}
	return 0
}

// s75Wait gives every body's 0x0C8E the bench's wait. Since s177c the Range's bodies respawn through its graphs
// (RespawnFromGraph): the wait is the one the mode told the body script (message.respawn_time 0x6FD, param 0xB7, which its n17
// keeps in 2153; 0x13C0 n25: 3). A revive makes a new body (controllerRespawn -> switchHeroAt -> NewBody) whose script takes
// the mode's 3 again, so the bench tells each body's script the wait, not only the first's (s185: the second death came back
// after the Range's 3 s, not the first death's timer).
func (y *s75Scene) s75Wait() {
	if y.wait <= 0 {
		return
	}
	for _, p := range y.order {
		if p.bodyScript == nil {
			continue
		}
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0x0C8E {
				if v := inst.FindVar(expr.InstanceScope, 2153, false); v != nil {
					if expr.Float(v.Value()) != y.wait {
						v.SetBase(y.wait)
					}
				}
			}
		}
	}
}

// press drives every player for seconds, each sending a command every tick (dead ones too, as the stock client does); the Mercys
// in by press their buttons on the first tick.
func (y *s75Scene) press(seconds float64, by map[*Player]input) {
	for i := 0; i < int(seconds/0.016); i++ {
		y.s75Wait()
		var actors []actor
		for _, p := range y.order {
			in := by[p]
			if i > 0 {
				in.buttons = 0
			}
			actors = append(actors, actor{p, steady(in)})
		}
		y.drive(0.016, actors...)
		y.s73Ack()
	}
}

// resurrect has the Mercys press E.
func (y *s75Scene) resurrect(mercys ...*Player) {
	by := map[*Player]input{}
	for _, m := range mercys {
		by[m] = input{buttons: btnAbility2}
	}
	y.press(0.05, by)
}

func (y *s75Scene) dead(p *Player) bool { return y.a.m.combat.IsDead(p) }

// seenAt is where each client has the teammate's body now, by view.
func (y *s75Scene) seenAt() map[int][3]float64 {
	seen := map[int][3]float64{}
	for vi, v := range y.views {
		if e := v.Entity(y.ally.body); e != nil {
			seen[vi] = e.Position
		}
	}
	return seen
}

// clientsKeep checks a teammate revived in place (reviveInPlace): the server has it at at, and every client still has the
// same body created where it saw it before the death (seen), with its full health.
func (y *s75Scene) clientsKeep(t *testing.T, at [3]float64, seen map[int][3]float64, what string) {
	t.Helper()
	if d := standsAt(&Player{mover: y.ally.mover}, at); d > 0.5 {
		t.Errorf("%s: the server has the teammate %.2f m from %v", what, d, at)
	}
	for vi, v := range y.views {
		e := v.Entity(y.ally.body)
		if e == nil || !e.Created {
			t.Errorf("%s: client %d has no teammate body %08X", what, vi, y.ally.body)
			continue
		}
		want := seen[vi]
		if dx, dz := e.Position[0]-want[0], e.Position[2]-want[2]; dx*dx+dz*dz > 0.25 {
			t.Errorf("%s: client %d has the teammate at %v, want where it saw it fall, %v", what, vi, e.Position, want)
		}
		if now, most, known := v.Health(y.ally.body); known && (now <= 0 || now < most) {
			t.Errorf("%s: client %d shows the teammate's health %.0f/%.0f (known %v)", what, vi, now, most, known)
		}
	}
}

// clientsSee checks that every client has the teammate's body created, at at (on the ground plane), with its full health.
func (y *s75Scene) clientsSee(t *testing.T, at [3]float64, what string) {
	t.Helper()
	for vi, v := range y.views {
		e := v.Entity(y.ally.body)
		if e == nil || !e.Created {
			t.Errorf("%s: client %d has no teammate body %08X", what, vi, y.ally.body)
			continue
		}
		if d := standsAt(&Player{mover: y.ally.mover}, at); d > 0.5 {
			t.Errorf("%s: the server has the teammate %.2f m from %v", what, d, at)
		}
		dx, dz := e.Position[0]-at[0], e.Position[2]-at[2]
		if dx*dx+dz*dz > 0.25 {
			t.Errorf("%s: client %d has the teammate at %v, want %v", what, vi, e.Position, at)
		}
		now, most, known := v.Health(y.ally.body)
		if known && (now <= 0 || now < most) {
			t.Errorf("%s: client %d shows the teammate's health %.0f/%.0f (known %v)", what, vi, now, most, known)
		}
	}
}

// Catches: a Resurrect that does not revive, revives somewhere else or with less than the data's health, leaves the respawn
// timer to take the revived teammate to its room later, or (any case) leaves a dead teammate who never comes back (s75).
func TestS75Resurrect(t *testing.T) {
	t.Parallel()
	t.Run("RevivesInPlaceAndCancelsTheRespawn", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		at := y.ally.mover.Position
		seen := y.seenAt() // the bench's views do not follow placeFrom's move: each client's own place of the body
		if !y.a.m.combat.Kill(y.ally, y.foe) {
			t.Fatal("the teammate refused the kill")
		}
		y.press(1, nil)
		y.s75Report(t, "before E")
		y.resurrect(y.me)
		y.press(0.5, nil)
		y.s75Report(t, "0.5 s after E")
		y.press(2.5, nil)
		y.s75Report(t, "3 s after E")
		if y.dead(y.ally) {
			t.Fatal("the teammate is still dead 3 s after Resurrect")
		}
		v := y.a.m.combat.VitalsOf(y.ally)
		t.Logf("revived: health %.0f/%.0f, %.2f m from where it fell, respawn wait %.1f s", v.Total(), v.MostTotal(), standsAt(y.ally, at), y.a.m.respawn)
		if v.Total() < v.MostTotal() {
			t.Errorf("the revived teammate has %.0f of %.0f health", v.Total(), v.MostTotal())
		}
		y.clientsKeep(t, at, seen, "after Resurrect")
		body := y.ally.body
		y.press(y.a.m.respawn+2, nil)
		if y.ally.body != body || y.dead(y.ally) {
			t.Errorf("past the respawn wait the revived body %08X was replaced by %08X (dead %v)", body, y.ally.body, y.dead(y.ally))
		}
		y.clientsKeep(t, at, seen, "past the respawn wait")
	})
	t.Run("AfterTheRespawn", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		if !y.a.m.combat.Kill(y.ally, y.foe) {
			t.Fatal("the teammate refused the kill")
		}
		y.press(y.a.m.respawn+1, nil)
		if y.dead(y.ally) {
			t.Fatal("the teammate did not respawn after its wait")
		}
		body := y.ally.body
		y.placeFrom(y.ally, y.me, [3]float64{0, 0, 2})
		y.resurrect(y.me)
		y.press(3, nil)
		if y.dead(y.ally) || y.ally.body != body {
			t.Errorf("a Resurrect with nobody dead changed the living teammate (body %08X -> %08X, dead %v)", body, y.ally.body, y.dead(y.ally))
		}
	})
	t.Run("DiesAgainAfterTheRevive", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		y.diesAgain(t)
	})
	// s185: Quick Play's bodies respawn through the same graphs (the controller 0x0C90 and the mode's body script 0x0C8E with the
	// mode's own wait): a revived teammate killed again waits that wait from the second death.
	t.Run("DiesAgainAfterTheReviveInQuickPlay", func(t *testing.T) {
		t.Parallel()
		game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{2, 1})
		if !ok {
			t.Skip("no Ilios in the map list")
		}
		y := s75NewOn(t, 1, game, 0)
		if !y.ally.RespawnFromGraph() {
			t.Fatal("the Quick Play teammate does not respawn through the graphs")
		}
		y.diesAgain(t)
	})
	// Catches (user 2026-12-06): a teammate who picked another hero while dead came back from Mercy's Resurrect as the new pick,
	// at the resurrect spot. The user's rule: a resurrection brings back the hero that died and drops the pick, so the next
	// respawn is that hero too.
	t.Run("SwitchedHeroWhileDead", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		y.pickedThenRevived(t)
	})
	t.Run("SwitchedHeroWhileDeadInQuickPlay", func(t *testing.T) {
		t.Parallel()
		game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{2, 1})
		if !ok {
			t.Skip("no Ilios in the map list")
		}
		y := s75NewOn(t, 1, game, 0)
		if !y.ally.RespawnFromGraph() {
			t.Fatal("the Quick Play teammate does not respawn through the graphs")
		}
		y.pickedThenRevived(t)
	})
	t.Run("MercyDiesMidCast", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		y.a.m.combat.Kill(y.ally, y.foe)
		y.press(1, nil)
		y.resurrect(y.me)
		y.press(0.3, nil)
		if !y.a.m.combat.Kill(y.me, y.foe) {
			t.Fatal("Mercy refused the kill")
		}
		y.press(2.5, nil)
		if !y.dead(y.ally) {
			t.Errorf("the interrupted Resurrect revived the teammate")
		}
		y.press(y.a.m.respawn, nil)
		if y.dead(y.ally) {
			t.Errorf("the teammate never respawned after Mercy died mid-cast")
		}
	})
	t.Run("KilledByTheWorld", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 1)
		// s92: a body the world killed carries kind bit 17 (WorldKillKind): 0x1C7 n276 drops CanResurrect and 0xCA n90 skips it
		if !y.a.m.killByWorld(y.ally) {
			t.Fatal("the world's kill did not kill")
		}
		if y.ally.kindBits()&WorldKillKind == 0 {
			t.Fatalf("the world-killed body's word %#x lacks the bit %#x", y.ally.kindBits(), WorldKillKind)
		}
		y.press(1, nil)
		if v := y.ally.bodyScript.Comp.EntityVar(653, false); v != nil && expr.Truthy(v.Value()) {
			t.Errorf("the world-killed body holds 653 CanResurrect")
		}
		y.resurrect(y.me)
		y.press(3, nil)
		t.Logf("after a world kill + Resurrect: dead %v", y.dead(y.ally))
		if !y.dead(y.ally) {
			t.Errorf("Resurrect revived a teammate the world killed")
		}
		y.press(y.a.m.respawn, nil)
		if !y.dead(y.ally) && y.ally.kindBits()&WorldKillKind != 0 {
			t.Errorf("the respawned body's word %#x keeps the bit %#x", y.ally.kindBits(), WorldKillKind)
		}
		if y.dead(y.ally) {
			t.Errorf("the teammate killed by the world never came back")
		}
	})
	t.Run("TwoMercys", func(t *testing.T) {
		t.Parallel()
		y := s75New(t, 2)
		at := y.ally.mover.Position
		y.a.m.combat.Kill(y.ally, y.foe)
		y.press(1, nil)
		y.resurrect(y.mercys...)
		y.press(3, nil)
		if y.dead(y.ally) {
			t.Fatal("two Resurrects revived nobody")
		}
		body := y.ally.body
		y.clientsSee(t, at, "after two Resurrects")
		y.press(y.a.m.respawn+1, nil)
		if y.ally.body != body || y.dead(y.ally) {
			t.Errorf("the revived body %08X was replaced by %08X (dead %v)", body, y.ally.body, y.dead(y.ally))
		}
	})
}

// diesAgain kills the teammate, has Mercy revive it, kills it again and checks that the second death waits its own wait (the
// revived body's 0x0C8E 9575), not the first death's: the first death's wait is long over or nearly by then.
func (y *s75Scene) diesAgain(t *testing.T) {
	t.Helper()
	if !y.a.m.combat.Kill(y.ally, y.foe) {
		t.Fatal("the teammate refused the kill")
	}
	y.press(1, nil)
	y.resurrect(y.me)
	y.press(3+reviveInvincibleFor, nil) // past the revive's invincible moment (holdRevived)
	if y.dead(y.ally) {
		t.Fatal("no revive")
	}
	if !y.a.m.combat.Kill(y.ally, y.foe) {
		t.Fatal("the revived teammate refused the second kill")
	}
	y.press(0.1, nil)
	wait := s75BodyWait(y.ally)
	t.Logf("the second death's wait: %.1f s (bench %.1f)", wait, y.wait)
	if wait < 3 || y.wait > 0 && wait != y.wait {
		t.Fatalf("the revived body's 0x0C8E holds a wait of %.1f s, want the bench's %.1f (or the mode's, at least 3)", wait, y.wait)
	}
	y.press(wait-1.6, nil)
	if !y.dead(y.ally) {
		t.Errorf("the teammate came back %.1f s into a %.1f s wait (the first death's timer)", wait-1.5, wait)
	}
	y.press(2.5, nil)
	if y.dead(y.ally) {
		t.Errorf("the teammate is still dead 1 s past its second death's wait")
	}
}

func (y *s75Scene) s75Report(t *testing.T, when string) {
	inst := instanceOf(y.me, 0xCA)
	if inst == nil {
		t.Logf("%s: no 0xCA", when)
		return
	}
	var on []int
	for _, st := range inst.States() {
		if st.Active {
			on = append(on, st.Index)
		}
	}
	var targets any
	if v := inst.FindVar(expr.InstanceScope, 375, false); v != nil {
		targets = v.Value()
	}
	t.Logf("%s: 0xCA active states %v, Targets #375 %v, ally %08X dead %v, me at %v ally at %v", when, on, targets, y.ally.body, y.dead(y.ally), y.me.mover.Position, y.ally.mover.Position)
}

// Catches: a teammate Mercy resurrects that loses the moment no shot can hurt it. The data gives part of it: Mercy's Resurrect
// sends 0x686 to the dead teammate (0x00CA n22 -> n25; n22's other way, the n20 Respawn, is for STUConfigVarIsGameModeLegacy,
// false on this client), whose body script respawns him and sends himself 0x67 and 0x6B (0x0C8E n3 -> n4 -> n12 -> n13 -> n14),
// on which his 0x01C7 n34 -> n32 plays 0x00CB: a PhaseOut (n0) under a 2.25 s Wait (n1), and a MovementMod of speed 0 under a
// 1.5 s Wait (n2, n3). The Practice Range bots' 0x0BA8 sends the same 0x6B to its owner (n29 -> n28 -> n27 Respawn -> n26 -> n25).
// The Workshop's Resurrect (0x0C8E n86 -> n88 -> n89 -> n144) sends no 0x6B. The server also holds every resurrected body but a
// Workshop dummy bot's invincible for reviveInvincibleFor (holdRevived). A blast at the revive and one 2.1 s after do nothing;
// one 2.5 s after hurts. A teammate who walks from the revive on stands still for 1.35 s and has walked by 2.5 s.
func TestAMercyResurrectedTeammateIsPhasedOutForAMoment(t *testing.T) {
	t.Parallel()
	y := s75New(t, 1)
	if !y.a.m.combat.Kill(y.ally, y.foe) {
		t.Fatal("the teammate refused the kill")
	}
	y.press(1, nil)
	y.resurrect(y.me)
	for i := 0; i < 250 && y.dead(y.ally); i++ {
		y.press(0.016, nil)
	}
	if y.dead(y.ally) {
		t.Fatal("the teammate was not revived in 4 s")
	}
	blast := func() float64 {
		at := y.ally.Feet()
		at[1]++
		before := healthOf(y.scene, y.ally)
		y.a.m.combat.Explode(y.foe, at, func(float64) float64 { return 50 }, 1.5)
		y.press(0.05, nil)
		return before - healthOf(y.scene, y.ally)
	}
	if lost := blast(); lost != 0 {
		t.Errorf("at the revive a 50 blast took %.0f, want none (0x00CB's PhaseOut)", lost)
	}
	walk := map[*Player]input{y.ally: {forward: 127}}
	from := y.ally.mover.Position
	y.press(1.35, walk)
	if d := math.Hypot(y.ally.mover.Position[0]-from[0], y.ally.mover.Position[2]-from[2]); d > 0.01 {
		t.Errorf("walking 1.35 s from the revive the teammate went %.2f m, want none (0x00CB's 1.5 s MovementMod)", d)
	}
	y.press(0.65, walk)
	if lost := blast(); lost != 0 {
		t.Errorf("2.1 s after the revive a 50 blast took %.0f, want none (0x00CB's PhaseOut under its 2.25 s Wait)", lost)
	}
	y.press(0.4, walk)
	if d := math.Hypot(y.ally.mover.Position[0]-from[0], y.ally.mover.Position[2]-from[2]); d < 0.5 {
		t.Errorf("walking 2.5 s from the revive the teammate went %.2f m, want it walking once 0x00CB's 1.5 s Wait is over", d)
	}
	if lost := blast(); lost == 0 {
		t.Error("a blast 2.5 s after the revive took nothing, want the teammate hurt once 0x00CB's 2.25 s Wait is over")
	}
}

// pickedThenRevived kills the teammate, has them pick Ana while dead, and Mercy resurrects them: they come back as the hero that
// died, with the pick gone, so a later death respawns that hero too.
func (y *s75Scene) pickedThenRevived(t *testing.T) {
	t.Helper()
	was := y.ally.hero.GUID
	y.a.m.combat.Kill(y.ally, y.foe)
	y.press(1, nil)
	y.a.pick(y.ally, heroNamed(t, "Ana"))
	y.press(0.5, nil)
	y.resurrect(y.me)
	y.press(3, nil)
	if y.dead(y.ally) {
		t.Fatal("the teammate who picked Ana while dead was not resurrected")
	}
	if y.ally.hero.GUID != was || y.ally.picked.IsSet() {
		t.Fatalf("resurrected as %s with a pick left %v, want the hero that died and no pick", y.ally.hero.Name, y.ally.picked.IsSet())
	}
	y.press(reviveInvincibleFor+0.2, nil)
	if !y.a.m.combat.Kill(y.ally, y.foe) {
		t.Fatal("the revived teammate refused the second kill")
	}
	y.press(y.a.m.respawn+3, nil)
	if y.dead(y.ally) || y.ally.hero.GUID != was {
		t.Errorf("after the next death: dead %v, hero %s, want the hero that died back", y.dead(y.ally), y.ally.hero.Name)
	}
}
