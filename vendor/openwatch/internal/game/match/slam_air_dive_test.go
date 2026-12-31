// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Seismic Slam in the air (graph 0xB27): the aim n15 (STUStatescriptStateFindGround, placement_aim.go aimed dash) gives the point #431 and the
// flags #1627/#1321 of the transition n155 only while it finds a floor point (the aim ray within the reach #1648 = 15 m, dropped
// m_walkbackDelta = 3 m); then n76 begins the MoveTo n18 at 25 m/s to #431. With the view level 6 m over the floor there is no
// point: the ability ends within a few ticks with no dive (the df1 live rows' 0.10 s end had the view level). Looking down the
// body dives to the point and lands there.
func TestSeismicSlamInTheAirDivesOnlyToAFoundFloorPoint(t *testing.T) {
	t.Parallel()
	const (
		doomfist = guidname.HeroDoomfist
		slamBtn  = 0x10
		moveTo   = 18
	)
	for _, c := range []struct {
		name  string
		pitch int
		dives bool
	}{{"level", 0, false}, {"down", 3000, true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			game := practice([2]int{1, 0})
			library := floorLibrary(t, game)
			s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
			p := s.a.join(1, "Doom", 0)
			s.order = append(s.order, p)
			s.a.spawn(p)
			drive := ackedDrive(s, p)
			s.a.pick(p, doomfist)
			drive(1, nil)
			at := p.mover.Position
			p.mover.Relocate([3]float64{at[0], at[1] + 6, at[2]})
			drive(0.05, &input{pitch: c.pitch})
			var point expr.Vec3
			dived := false
			for i := 0; i < 60; i++ {
				var in *input
				if i < 3 {
					in = &input{buttons: slamBtn, pitch: c.pitch}
				}
				drive(0.016, in)
				for _, inst := range p.bodyScript.Comp.Instances() {
					if inst.Graph.Index != 0xB27 {
						continue
					}
					for _, st := range inst.States() {
						if st.Active && st.Node.Pos == moveTo {
							dived = true
						}
					}
					for _, v := range inst.Vars() {
						if v.ID == 431 {
							point, _ = v.Value().(expr.Vec3)
						}
					}
				}
			}
			if dived != c.dives {
				t.Fatalf("the MoveTo n18 ran %v, want %v", dived, c.dives)
			}
			if !c.dives {
				return
			}
			here := p.mover.Position
			if d := math.Hypot(here[0]-point.X, here[2]-point.Z); d > 1.5 || p.mover.Airborne() {
				t.Fatalf("the body is at %v (airborne %v), %.2f m from the aimed point %v; want it landed there", here, p.mover.Airborne(), d, point)
			}
		})
	}
}
