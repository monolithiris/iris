// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

// Catches: Echo's Duplicate without its blue tunnel over the change of bodies. 0x19EB n145 plays the client-only 0x25B5 on her
// controller (#29180, STUConfigVarGetEntityController) and her client sends that entity the effect to show (n146, n148: message
// 0x11CC, effect 0x3230). The server played it on her body, so nothing took the message and the copy's body filled her view.
func TestEchosScreenEffectsRunOnHerController(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no King's Row hybrid in the map list")
	}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	a.spawn(p)
	for i := 0; i < 62*2 && p.controller == nil; i++ {
		a.step()
	}
	if p.controller == nil {
		t.Fatal("no controller from the graph")
	}
	a.pickBody(p, heroNamed(t, "Echo"))
	for range 10 {
		a.step()
	}
	const overlay = 0x25B5
	count := func(s *driver.BodyScript) (n int) {
		for _, inst := range s.Comp.Instances() {
			if inst.Graph.Index == overlay {
				n++
			}
		}
		return n
	}
	if on, body := count(p.controller), count(p.bodyScript); on != 1 || body != 0 {
		t.Fatalf("0x25B5 runs %d times on her controller and %d on her body; want 1 and 0", on, body)
	}
	a.pickBody(p, guidname.HeroTracer)
	for range 10 {
		a.step()
	}
	if on := count(p.controller); on != 0 {
		t.Fatalf("0x25B5 still runs %d times on the controller after she left Echo", on)
	}
}
