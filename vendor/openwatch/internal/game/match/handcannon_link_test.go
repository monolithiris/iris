// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// On a slow link no C = 1 frame from before a Hand Cannon refire reaches the client after the shot. The client's made-entity
// write (0xD0A n5's m_out_ProjectileID, #1752) comes from the projectile spawn, which its replay does not run (driver.madeentity), so a
// C = 1 frame with a CmFD before the shot S that it applies after S undoes the write's watcher n66 -> the 0.05 s Wait n68
// (state 41) and the replay never begins it again. LIVE 2026-11-14 18:09 at OW174_NET_SIM 100,15,0.01 (primary held, state
// trace): the server's n68 began at 1896, 1916, 1937, 1958, 2019, 2081, and the client logged n68 1/0 at the C = 1 frames of
// CmFD 1894, 1910, 1931, 1953, 2012, 2075; none at 0 ms, where the frame before a shot comes before the write is drained. A
// refire is a timer of the weapon graph's (the press shot is no timer: it stays, one row a press), so the frames in its window
// go as acks as before an ability's timed begin (driver landing, Stream.ApplyLead).
func TestAHandCannonRefireIsNotUndoneOnASlowLink(t *testing.T) {
	const lead, volley, wait = 10, 2, 41
	a, doom, _ := doomVersus(t, [3]float64{200, 0, 0})
	var weapon *runtime.Instance
	for _, inst := range doom.bodyScript.Comp.Instances() {
		if inst.Graph.Index == 0xD0A {
			weapon = inst
		}
	}
	if weapon == nil {
		t.Fatal("no instance of graph 0D0A")
	}
	l := newPacedLink(t, a, doom, weapon.ID)
	for range 40 {
		a.press(doom, 0, 1, 1, 0, 0)
		l.step()
	}
	l.chunks, l.link = nil, lead-2
	var shots []int
	was := false
	for range 150 {
		a.press(doom, btnPrimary, 1, 1, 0, 0)
		if on := weapon.State(wait).Active; on && !was {
			shots = append(shots, int(doom.lastCommand.Frame))
		}
		was = weapon.State(wait).Active
		l.step()
	}
	l.flush()
	if len(shots) < 4 || weapon.State(volley) == nil {
		t.Fatalf("shots at %v: want 4 or more", shots)
	}
	for i := 1; i < len(shots); i++ {
		for _, delta := range []int{0, 1} {
			if late, _ := lateUndos(l.chunks, lead+delta, shots[i-1], shots[i]); len(late) > 0 {
				t.Errorf("refire %d at %d, a step late %d: C = 1 frames at %v from it come after it", i, shots[i], delta, late)
			}
		}
	}
}
