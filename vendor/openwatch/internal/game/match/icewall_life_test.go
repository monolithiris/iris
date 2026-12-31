// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// meiVar is a variable of Mei's Ice Wall graph 0x622 on her body (nil: none).
func meiVar(p *Player, id int) expr.Value {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == 0x622 {
			if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
				return v.Value()
			}
		}
	}
	return nil
}

// Catches: an Ice Wall that never ends, or ends on Mei's clock instead of the pieces' own. The data: 0x622 n11 (Wait #670)
// begins its subgraph n63 DestroyEntity -> n67 gate -> n133 CreateEntity -> n134 team -> n66 PlayScript 0x636 (and the same
// for n136/139/142/145), all actions, so each piece is made and starts 0x636 in one tick. 0x636's entry n0 begins n2 Wait
// timeout #215 = the PlayScript's parameter 0x2B = 0x622's #567, set by stack n119 to 5.0 * valueOr(#12751, 1) (#12751 is
// unset: 1), and n2's end begins n3, the piece's 999999 self-kill; the death entry n6 -> n5 (BooleanSwitch #478) begins n15
// Wait 0.1, whose end n4 DestroyEntity takes the piece away. So every piece goes #215 + 0.1 = 5.1 s after the tick it was
// made (+/- one tick), and it is made on the confirm's own tick, so 5.1 s after the confirm too.
// n12's damage taken factor 0 is for sources friendly to Mei other than the piece, so the filter must test the package's own
// source, not Mei (the credit). Mei casts the wall again after it.
func TestMeisIceWallEndsAfterItsDuration(t *testing.T) {
	t.Parallel()
	const tick = 0.016 // scene.drive's tick
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 60})
	look := input{pitch: 2500}
	idle := actor{foe, steady(input{})}
	s.drive(0.5, actor{a, steady(look)}, idle)
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: 2500})}, idle)
	s.drive(0.3, actor{a, steady(look)}, idle)
	// The confirm, then tick by tick until the pieces stand: the tick they were made.
	made := -1
	for i := 0; i < 60 && made < 0; i++ {
		in := input{pitch: 2500}
		if i < 3 {
			in = input{buttons: 0x01, held: true, pitch: 2500}
		}
		s.drive(tick, actor{a, steady(in)}, idle)
		if len(s.madeOf(iceWallPillar)) > 0 {
			made = i
		}
	}
	pieces := s.madeOf(iceWallPillar)
	if len(pieces) != 5 {
		t.Fatalf("Ice Wall stood %d pieces, want 5", len(pieces))
	}
	var wait float64
	for _, inst := range pieces[0].Component().Instances() {
		if inst.Graph.Index == 0x636 {
			if v := inst.FindVar(expr.InstanceScope, 215, false); v != nil {
				wait = expr.Float(v.Value())
			}
		}
	}
	if full := expr.Float(meiVar(a, 567)); wait != 5 || full != wait {
		t.Fatalf("piece wait #215 = %v, Mei's #567 = %v: want both 5.0 * valueOr(#12751, 1) = 5", wait, full)
	}
	t.Logf("pieces made %d ticks after the confirm's first tick; Mei's countdown #215 then %.3f", made, expr.Float(meiVar(a, 215)))
	gone := -1.0
	for i := 1; i <= int(8/tick); i++ {
		s.drive(tick, actor{a, steady(look)}, idle)
		if n := len(s.madeOf(iceWallPillar)); n == 0 {
			gone = float64(i) * tick
			break
		} else if n != 5 {
			t.Fatalf("%d pieces stand %.3f s on: the pieces must go together", n, float64(i)*tick)
		}
	}
	const destroyWait = 0.1 // 0x636 n15's timeout, after the self-kill, before n4 DestroyEntity
	t.Logf("wall of %.2f s gone %.3f s after the tick it was made", wait, gone)
	if made != 0 {
		t.Fatalf("pieces made %d ticks after the confirm, want its own tick (0x622 n11's subgraph is actions only)", made)
	}
	if gone < 0 || math.Abs(gone-(wait+destroyWait)) > 1.5*tick {
		t.Fatalf("Ice Wall gone %.3f s after it was made, want #215 + 0.1 = %.3f s (+/- one tick)", gone, wait+destroyWait)
	}
	// Mei casts again once the cooldown lets her: aim, E, confirm, each second until five new pieces stand.
	for i := 0; i < 20; i++ {
		s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: 2500})}, idle)
		s.drive(0.3, actor{a, steady(look)}, idle)
		s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: 2500})}, idle)
		s.drive(0.6, actor{a, steady(look)}, idle)
		if n := len(s.madeOf(iceWallPillar)); n == 5 {
			t.Logf("Mei cast the wall again %d s after it ended", i+1)
			return
		}
	}
	t.Fatalf("Mei did not cast Ice Wall again within 20 s of its end")
}
