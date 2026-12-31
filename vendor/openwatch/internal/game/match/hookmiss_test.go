// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// TestAMissedHookReelsBackFromWhereItWas: Roadhog's hook (0x1C8) thrown into the empty air flies its 20 m (n410, state#65:
// #431 toward #1179 at 60 m/s), then the miss (n971 false -> n1007..n1015) writes #1175 SourcePos = #432 VisualPos and
// n1019 (state#33) counts #561 to 1 in 0.42 s while #432 (and the client's #1180, the head's cosmetic) is
// hand + (SourcePos - hand) * (1 - t^3): the reel back. #432 is the TrackRay n415's (state#66) point, baked at its end; the
// server-only blast state#69 reads #432 during the throw, and a read refills the TrackRay's cache, so the bake is
// the hook's last read place, not the begin's answer 0.5 m in front of the hand (before s163 the return ran from there and
// the chain cut back at once on both clients). Both the owner's and another player's client get the far SourcePos and the
// return state on for its 0.42 s.
func TestAMissedHookReelsBackFromWhereItWas(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	game := practice(sizes)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, floorLibrary(t, game) }),
		frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	a, e := s.a.join(1, "Alpha", 0), s.a.join(2, "Bravo", 1)
	s.order = append(s.order, a, e)
	own, other := viewOf(t, s.a, a), viewOf(t, s.a, e)
	s.a.spawn(a)
	s.a.spawn(e)
	s.a.pick(a, tankHero)
	s.a.pick(e, tankHero)
	s.a.run(1)
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, -10}) // behind: nothing in the hook's way
	s.drive(6, actor{a, steady(input{})}, actor{e, steady(input{})})
	hand := a.mover.Position
	const returnState = 33
	var serverOn, ownOn, otherOn int
	var source expr.Value
	for i := 0; i < 90; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnShift
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0x1C8 {
				continue
			}
			for _, st := range inst.States() {
				if st.Index == returnState && st.Active {
					serverOn++
					if source == nil {
						source = inst.FindVar(expr.InstanceScope, 1175, false).Value()
					}
				}
			}
		}
		if own.State(a.body, 0x1C8, returnState) {
			ownOn++
		}
		if other.State(a.body, 0x1C8, returnState) {
			otherOn++
		}
	}
	far, ok := source.(expr.Vec3)
	if !ok {
		t.Fatalf("the miss's return never ran (state#33 on %d frames)", serverOn)
	}
	out := func(v expr.Value) float64 {
		p, _ := v.(expr.Vec3)
		return math.Hypot(p.X-hand[0], p.Z-hand[2])
	}
	t.Logf("return on %d/%d/%d frames (server/owner/other); SourcePos %.2f m out (owner %.2f, other %.2f)", serverOn, ownOn, otherOn,
		out(far), out(own.Var(a.body, 0x1C8, 1175)), out(other.Var(a.body, 0x1C8, 1175)))
	if out(far) < 15 {
		t.Errorf("the return starts %.2f m out: the miss baked the TrackRay's begin, not the hook's place", out(far))
	}
	for _, c := range []struct {
		who string
		v   expr.Value
		on  int
	}{{"owner", own.Var(a.body, 0x1C8, 1175), ownOn}, {"other", other.Var(a.body, 0x1C8, 1175), otherOn}} {
		if !expr.Same(c.v, far) {
			t.Errorf("%s's client has SourcePos %v, server %v", c.who, c.v, far)
		}
		if c.on < 24 || c.on > 28 {
			t.Errorf("%s's client had the return on %d frames, want the 0.42 s (26-27)", c.who, c.on)
		}
	}
	if serverOn < 25 || serverOn > 28 {
		t.Errorf("the return ran %d frames on the server, want the 0.42 s", serverOn)
	}
}
