// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
)

// Catches: Mei's Ice Wall preview standing on the other clients' screens while she aims (s96, community list "being able to see
// placement of (enemy) Mei"). The placement aim 0x622 n3 (s0) is remote-synced, and the client's copy of it binds its outputs
// at its begin on every client, as does the preview's cosmetic entity n29 (s14, hidden while !#983) read #983, the
// aim's validity. The observers sent #983 = true with no binding, which cuts the copy's link, so every viewer's preview stood
// where Mei aimed. Each viewer (an ally and a foe) is now sent #983 and the point #2478 bound to its copy of n3 (slots 1 and 0).
func TestS96OthersGetMeisAimBoundToTheirCopy(t *testing.T) {
	t.Parallel()
	const (
		iceWall  = 0x622
		aimState = 0
		valid    = 983
		point    = 2478 // m_out_validatedPos, the point the preview n29 stands at (#2478 ValidatedPos)
	)
	mei := heroGUID(t, testDeps(t), "Mei")
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{2, 1})) },
		sceneHero{"Alpha", mei, 0}, sceneHero{"Ally", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, ally, foe := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(ally, a, [3]float64{3, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 45})
	type seen struct {
		vars  map[int]decode.Var
		views *remoteView
	}
	viewers := map[string]*seen{}
	for name, p := range map[string]*Player{"ally": ally, "foe": foe} {
		w := &seen{vars: map[int]decode.Var{}}
		w.views = newRemoteView(t, s.a, p, a.body, mei)
		w.views.frame = func(_ int, f *decode.Frame) {
			for number, inst := range f.Instances {
				//lint:ignore SA9003 kept as written in this test
				if len(inst.Vars) > 0 {
				}
				if w.views.client.Instances[number] != iceWall {
					continue
				}
				for _, id := range []int{valid, point} {
					if v, ok := inst.Vars[id]; ok {
						w.vars[id] = v
					}
				}
			}
		}
		viewers[name] = w
	}
	s.a.onTick = func() {
		for _, w := range viewers {
			w.views.take(s.a.tick)
		}
	}
	look := input{pitch: 2500} // the aim finds the ground about 5 m ahead
	s.drive(0.5, actor{a, steady(look)})
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: 2500})})
	s.drive(0.4, actor{a, steady(look)})
	var aiming, found bool
	for _, inst := range a.Script().Comp.Instances() {
		if inst.Graph.Index != iceWall {
			continue
		}
		for _, st := range inst.States() {
			if st.Index == aimState {
				aiming = st.Active
				found = expr.Truthy(st.H.Output(1))
			}
		}
	}
	if !aiming || !found {
		t.Fatalf("Mei's Ice Wall aim: on %v, found a point %v; want an aim on the ground", aiming, found)
	}
	for name, w := range viewers {
		for id, slot := range map[int]int{valid: 1, point: 0} {
			v, ok := w.vars[id]
			if !ok {
				t.Errorf("the %s's client was never sent #%d", name, id)
				continue
			}
			bound := false
			for _, b := range v.Bindings {
				bound = bound || (b.State == aimState && b.Slot == slot)
			}
			if !bound {
				t.Errorf("the %s's client got #%d = %v with bindings %+v, want it bound to its copy of n3 (s%d slot %d)", name, id, v.Value, v.Bindings, aimState, slot)
			}
		}
	}
}
