// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"testing"

	"openwatch/internal/game/bots"
)

// ds3 probe (DS3_PROBE=1): Widowmaker's grapple (Shift) at a wall 9.85 m ahead: per tick her place, ServerMoves and the
// networked owner states the server and her client's view disagree on (the client view is what the owner's client was sent).
func TestDs3Probe(t *testing.T) {
	t.Parallel()
	if os.Getenv("DS3_PROBE") == "" {
		t.Skip("probe")
	}
	const spawn = 42.1474609375
	walls := wallPlane([3]float64{54.5654296875, 2.83, spawn + 9.85}, 0)
	deps := testDeps(t)
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Widowmaker" {
			guid = h.GUID
		}
	}
	game := practice([2]int{1, 0})
	library := solidLibrary(t, game, walls)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	view := viewOf(t, s.a, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(6, nil)
	old := ds2States(p)
	fmt.Printf("DS3 start %v\n", p.mover.Position)
	moves := 0
	for i := 0; i < 120; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnShift
		}
		drive(0.016, &in)
		cur := ds2States(p)
		ds2Diff("W", i, old, cur)
		old = cur
		sm := (correctionPlayer{p}).ServerMoves()
		if sm {
			moves++
		}
		var dis []string
		for _, inst := range p.bodyScript.Comp.Instances() {
			for _, st := range inst.States() {
				if !st.Networked() {
					continue
				}
				if _, ok := inst.Graph.OwnerSlot(st.Index); ok && st.Active != view.State(p.body, inst.Graph.Index, st.Index) {
					dis = append(dis, fmt.Sprintf("g%X:n%d=%v", inst.Graph.Index, st.Node.Pos, st.Active))
				}
			}
		}
		fmt.Printf("DS3 t%d at %.3f %.3f %.3f sm=%v dis=%v\n", i, p.mover.Position[0], p.mover.Position[1], p.mover.Position[2], sm, dis)
	}
	fmt.Printf("DS3 servermoves %d\n", moves)
}
