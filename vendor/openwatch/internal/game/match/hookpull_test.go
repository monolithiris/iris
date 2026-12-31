// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// TestHookPullEndsInFront: Roadhog's hook (0x1C8) on an enemy 10 m ahead pulls it to the destination of the victim graph's
// MoveTo (0x1C9 n0 m_destinationPos): STUConfigVarGetVectorRelativeToEntity times
// min(distance, max(STUConfigVarGetEntityCollisionRadius(victim) + STUConfigVarGetEntityCollisionRadius(hooker) + 1, 3)) in the hooker's frame (destinationEntity #40). The
// radii are the movers', the frame the hooker's body (match.scriptFrame). Without the two evaluators and the body
// frame the destination is no vector and the pull ends at once (the victim moved 0.000 m, ds2). The MoveTo arrives within its
// m_stuckTimeout (0.15 m) of the destination.
func TestHookPullEndsInFront(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	start := e.mover.Position
	ra, _ := a.mover.StanceHeight()
	re, _ := e.mover.StanceHeight()
	want := math.Max(float32Sum(ra, re)+1, 3)
	s.drive(80*0.016, actor{a, steady(input{buttons: btnShift})}, actor{e, steady(input{})})
	hog, end := a.mover.Position, e.mover.Position
	moved := math.Hypot(end[0]-start[0], end[2]-start[2])
	ahead := math.Hypot(end[0]-hog[0], end[2]-hog[2])
	t.Logf("victim moved %.3f m, ends %.3f m ahead of the hooker (destination %.3f m, radii %.3f + %.3f)", moved, ahead, want, ra, re)
	if moved < 5 {
		t.Fatalf("victim moved %.3f m: the pull did not run", moved)
	}
	if math.Abs(ahead-want) > 0.15 {
		t.Fatalf("victim ends %.3f m ahead, destination %.3f m", ahead, want)
	}
}

func float32Sum(a, b float64) float64 { return float64(float32(a) + float32(b)) }

// Catches: a close hook looking down missing on the server. The press's RayCast (0x1C8 n100: 2.75 m from the eye, filter
// 0x...02, whose entry ignores a body whose component 0x8D word has bit 3) meets the enemy in front on the 1.74 client
// (MEASURED, autotest 20261114-183407: #2413 1, #3094 the bot, at frames 2379, 3094, 3821 and 4511), so n101 -> n102 (kind 64)
// -> n112 throws the hook. With the body word 0x18 the server's cast went through the enemy to the floor behind it: n102
// false -> n97, the wall bounce, and the enemy kept its health.
func TestAHookLookingDownAtACloseEnemyCatchesIt(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 1.6})
	const bounce = 54 // n97
	start, bounced := healthOf(s, e), false
	for i := 0; i < 60; i++ {
		in := input{pitch: 8000} // 44 degrees down: the eye ray meets the floor 1.7 m ahead, through the enemy
		if i == 0 {
			in.buttons = btnShift
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0x1C8 {
				bounced = bounced || inst.State(bounce).Active
			}
		}
	}
	if end := healthOf(s, e); bounced || end >= start {
		t.Fatalf("the hook bounced %v, the enemy's health %v -> %v: the press's cast did not meet the enemy", bounced, start, end)
	}
}

// Catches (live 20261114-113044 frame 7160, 20261114-102138 frame 112392: one real ss_rollback per caught hook): Roadhog's hook
// (0x1C8) catching an enemy ends its TrackRay state#66 (n137, from the eye to the head #431) through the aborted chase state#65,
// and the end bakes #432 (the TrackRay's slot 5) as the getter answers it then: a recast at the end's millisecond, the
// ray to the head where the chase has it now. MEASURED: the client's #432 had the bits of its #431 of that frame; the server
// baked the cache of the begin (#432 = the chase's start #10534, 2.2 m behind).
func TestACaughtHookBakesTheHeadOfItsLastFrame(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	const trackRay, caught = 66, 9
	rayOn := false
	for i := 0; i < 80; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnShift
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0x1C8 {
				continue
			}
			on := inst.State(trackRay).Active
			if rayOn && !on && inst.State(caught).Active {
				head := inst.FindVar(expr.InstanceScope, 431, false).Value()
				baked := inst.FindVar(expr.InstanceScope, 432, false).Base()
				t.Logf("caught: #431 %v, #432 baked %v", head, baked)
				if !expr.Same(head, baked) {
					t.Fatalf("the TrackRay's end baked #432 %v, want the head of the frame %v", baked, head)
				}
				return
			}
			rayOn = on
		}
	}
	t.Fatal("the hook never caught the enemy (state#66 end with state#9 on)")
}

// Catches: a crouched enemy the hook's head passes over. The head's search (0x1C8 n17, 0.5 m round #431 at the eye's height)
// tests the body's live stance (statuses.go stanceOf: the mover's loaded crouch height, 1.72 m for Roadhog), as the client's
// candidate record does. With the definition's 1.25 m the crouched body was a ball 0.7 m over the feet, 0.4 m lower
// than the client's line, and a hook 0.8 m to its side flew past an enemy the client caught.
func TestAHookCatchesACrouchedEnemyBesideItsLine(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0.8, 0, 11})
	crouch := steady(input{buttons: 0x80, held: true})
	s.drive(0.3, actor{a, steady(input{})}, actor{e, crouch})
	if !e.mover.Crouched() {
		t.Fatal("the enemy does not crouch")
	}
	facts, _ := searchWorld{s.a.m}.entityFacts(e.body)
	if r, h := e.mover.StanceHeight(); facts.Radius != r || facts.Height != h {
		t.Errorf("the search sees the crouched body %.3f m round and %.3f m tall, its mover %.3f and %.3f", facts.Radius, facts.Height, r, h)
	}
	start := healthOf(s, e)
	s.drive(1.2, actor{a, steady(input{buttons: btnShift})}, actor{e, crouch})
	if healthOf(s, e) >= start {
		t.Fatalf("the hook missed the crouched enemy 0.8 m beside its line: health %.0f -> %.0f", start, healthOf(s, e))
	}
}

// TestWholeHogCutsTheHooksPull: Whole Hog pressed while Chain Hook still pulls a player in (the ult's Ability, stack priority
// 3, over the hook's, 1) ends the hook graph and the victim's MoveTo (0x1C9 n0). With m_enforceEndSpeedOnAbort and
// m_maxTotalSpeedOnEnd 0 the 1.74 exit velocity stops the victim dead; by default (the older
// OW1 slingshot) it keeps the pull's 40 m/s; bodyscript.EnvKeepCutPull `off` gives the 1.74 stop.
func TestWholeHogCutsTheHooksPull(t *testing.T) {
	t.Parallel()
	for _, keep := range []bool{false, true} {
		deps := testDeps(t)
		settings := bodyscript.NewSettings(func(name string) string {
			if !keep && name == bodyscript.EnvKeepCutPull {
				return "off"
			}
			return ""
		})
		sizes := [2]int{1, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) {
			d.Collision = modelFloorLibrary(t, practice(sizes))
			d.Settings.Body = settings
		}, sceneHero{"Alpha", heroGUID(t, deps, "Soldier: 76"), 0}, sceneHero{"Bravo", heroGUID(t, deps, "Roadhog"), 1})
		me, hog := s.order[0], s.order[1]
		s.acked = map[*Player]int{}
		for i := 0; i < 20 && me.handingOver(); i++ {
			s.drive(0.1, actor{me, steady(input{})}, actor{hog, steady(input{})})
		}
		s.placeFrom(me, me, [3]float64{0, 0, 30})
		s.placeFrom(hog, me, [3]float64{0, 0, 12})
		s.drive(1, actor{me, steady(input{})}, actor{hog, steady(input{yaw: 32768})})
		if _, err := s.a.m.FillUltimate(hog, 1); err != nil {
			t.Fatal(err)
		}
		yaw := wrapYaw(hk20Yaw(hog, me))
		pulled, after := 0.0, 0.0
		for i := 0; i < 48; i++ {
			in := input{yaw: yaw, held: true}
			switch {
			case i == 0:
				in.buttons = btnShift
			case i >= 45 && i < 48: // the pull moves at 40 m/s from about tick 41 and arrives about tick 55
				in.buttons = btnUltimate
			}
			s.drive(0.016, actor{me, steady(input{})}, actor{hog, steady(in)})
			v := me.mover.Velocity
			speed := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
			switch i {
			case 44:
				pulled = speed
			case 47: // the tick the cut pull's modifier is deactivated; on flat ground friction then slows the body
				after = speed
			}
		}
		t.Logf("keep %v: %.2f m/s while pulled, %.2f m/s the tick the pull is cut", keep, pulled, after)
		if pulled < 30 {
			t.Fatalf("keep %v: the pull ran at %.2f m/s at tick 44", keep, pulled)
		}
		if keep && after < 30 {
			t.Fatalf("by default the cut pull kept %.2f m/s, want its speed", after)
		}
		if !keep && after > 1 {
			t.Fatalf("under %s off the cut pull kept %.2f m/s, want 0 (1.74)", bodyscript.EnvKeepCutPull, after)
		}
	}
}

// TestAHookPullsATargetThroughANarrowWindow: Roadhog hooks a Tracer 1 m behind a 0.3 m wall through a window 1.2 m wide, its
// sill 0.9 m and its top 2.6 m over the floor (user 2026-11-26: "roadhog hook cancels if u hook through a window in the wall"). The
// chain (0x1C8 n137, filter 0x...129) and the catch's sight (n17, its four m_secondaryLosChecks from the hooker's head, CODE
// : one clear ray is enough) pass the opening; the victim's server-only rays (0x1C9 n47, n55, n62, n63) see the hooker's
// head through it, so n52 does not end the hook; and the pull's capsule (0.5 m round, over the 0.5 m pogo) fits, sliding up over
// the sill, so the MoveTo's stuck test does not end it at the wall. Catches a cancel of the hook
// through an opening the body fits: no catch, an end by the victim's rays, or a pull that stops at the window's frame.
func TestAHookPullsATargetThroughANarrowWindow(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	plain := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = stageLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", guidname.HeroTracer, 1})
	plain.placeFrom(plain.order[0], plain.order[0], [3]float64{0, 0, 30})
	at := plain.order[0].mover.Position // where the hooker stands in the scene below
	const half, sill, top = 0.6, 0.9, 2.6
	wall := at[2] + 9 // the wall's middle, 1 m before the victim
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = stageLibrary(t, practice(sizes),
			block{at[0] - 6, at[0] - half, at[1], at[1] + 4, wall - 0.15, wall + 0.15},
			block{at[0] + half, at[0] + 6, at[1], at[1] + 4, wall - 0.15, wall + 0.15},
			block{at[0] - half, at[0] + half, at[1], at[1] + sill, wall - 0.15, wall + 0.15},
			block{at[0] - half, at[0] + half, at[1] + top, at[1] + 4, wall - 0.15, wall + 0.15})
	}, sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", guidname.HeroTracer, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	hp := healthOf(s, e)
	eye, aim := a.mover.Position[1]+eyeHeightOf(a.mover), at[1]+(sill+top)/2
	pitch := int(math.Atan2(eye-aim, e.mover.Position[2]-a.mover.Position[2]) * 65536 / (2 * math.Pi))
	s.drive(1.5, actor{a, steady(input{buttons: btnShift, pitch: pitch})}, actor{e, steady(input{})})
	end, hog := e.mover.Position, a.mover.Position
	if healthOf(s, e) >= hp {
		t.Fatalf("the hook did not catch the target through the window: health %.0f -> %.0f", hp, healthOf(s, e))
	}
	if end[2] > wall-1 {
		t.Fatalf("the target stayed behind the window: z %.2f, the wall at %.2f..%.2f", end[2], wall-0.15, wall+0.15)
	}
	if ahead := end[2] - hog[2]; ahead > 3.5 {
		t.Fatalf("the pull ended %.2f m in front of the hooker, want about 3", ahead)
	}
}

// Catches: a hooked enemy that dies to the world during the pull (a hook off a ledge into a pit) counted as a suicide. The
// victim graph 0x1C9 records the push (n50 STUStatescriptActionSetKnockerback) with m_knockerback the hooker's controller
// (GetEntityController of the sender #40), not his body; combat.RecordPush keeps the body (pushBody), so the credit finds
// Roadhog and the pull's landing is the hook's own (Match.knocking). Retail: the pusher gets an environmental kill (issue #244).
func TestAHookedEnemyKilledByTheWorldMidPullIsTheHookersKill(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	for i := 0; i < 100 && !e.mover.Airborne(); i++ {
		in := input{}
		if i < 5 {
			in = input{buttons: btnShift}
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
	}
	if !e.mover.Airborne() {
		t.Fatal("the hook never pulled the enemy")
	}
	if push, _, ok := s.a.m.combat.PushOf(e.body); !ok || push.Instigator != a.body {
		t.Fatalf("mid-pull push %+v (ok %v), want one by Roadhog's body %08X", push, ok, a.body)
	}
	if !s.a.m.combat.KillByWorld(e) {
		t.Fatal("the world's kill did not land")
	}
	s.drive(0.1, actor{a, steady(input{})}, actor{e, steady(input{})})
	if killer, _, _ := s.a.m.combat.KilledBy(e.body); killer != a.entity && killer != a.body {
		t.Errorf("the world's kill mid-pull went to %08X, want Roadhog %08X", killer, a.entity)
	}
}
