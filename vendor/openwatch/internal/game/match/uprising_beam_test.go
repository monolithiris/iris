// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// D7E's TrackRay must acquire the payload and its damage must be credited to
// the Slicer, since other units can also damage the payload in this phase.
//
// A Slicer that holds its beam on the payload burns it at the rate its beam graph gives: 0xD7E n10 ModifyHealth, #2305 a
// second over 1 s, looped (n56: the AI tuning 0x1961 for a unit). Its beam (n43 TrackRay) runs along its facing, which turns
// to its aim point: the payload's hard point 0x01 hangs on its root 0.4 m up, under the hovering hull, so a Slicer aimed
// there burned the air under it most of the time (the owner's L9). The client's perception tests that hard point's line,
// which meets the hull, and the aim then takes the payload's place plus 1 m (madefire.go aimPoint), on the hull.
func TestUprisingSlicerBeamBurnsThePayload(t *testing.T) {
	a := startPayloadDefence(t)
	payload := a.m.objects.Tagged(uprisingPayloadTag)
	if len(payload) != 1 {
		t.Fatalf("objects with the payload's tag: %x", payload)
	}
	if _, ok := a.m.scriptPools(payload[0]); !ok {
		t.Fatal("the payload has no pools")
	}
	subject, ok := a.m.objects.Runner(payload[0]).CombatSubject()
	if !ok {
		t.Fatal("the payload is not a combat subject")
	}
	const window = 5.0 // combat.CreditWindow: DamageFrom sums the last 5 s
	held, longest := map[uint32]int{}, map[uint32]int{}
	for range 80 * 62 {
		a.step()
		for _, e := range a.m.made.Entities() {
			if e.Definition != 0x0400000000001842 || e.Died() {
				continue
			}
			beam := e.Component().Running(0xD7E)
			if beam == nil || !beamOn(beam) || expr.ToEntity(beam.Context(nil).Var(expr.InstanceScope, 54)) != payload[0] {
				held[e.ID] = 0
				continue
			}
			held[e.ID]++
			longest[e.ID] = max(longest[e.ID], held[e.ID])
			if float64(held[e.ID]) < (window+1)*62 {
				continue
			}
			rate := expr.Float(beam.Context(nil).Var(expr.InstanceScope, 2305))
			if rate <= 0 {
				t.Fatalf("Slicer %x: its beam's rate #2305 is %v", e.ID, rate)
			}
			burnt := subject.Vitals.DamageFrom(e.ID, a.m.now)
			if want := rate * window; math.Abs(burnt-want) > 0.1*want {
				t.Fatalf("Slicer %x held its beam on the payload for %.1f s and took %.0f off it in the last %.0f s; its graph gives %.0f",
					e.ID, float64(held[e.ID])/62, burnt, window, want)
			}
			return
		}
	}
	t.Fatalf("no Slicer held its beam on the payload for %.0f s in 80 s (longest per Slicer, in ticks: %v)", window+1, longest)
}

// beamOn reports whether a Slicer's beam graph runs its server-side ray (0xD7E n43 TrackRay), whose subgraph burns (n10).
func beamOn(beam *runtime.Instance) bool {
	for _, s := range beam.States() {
		if s.Node.Pos == 43 && s.Active {
			return true
		}
	}
	return false
}
