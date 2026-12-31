// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// p110_fbvfx (live 2026-11-03, Boi: "Orisa: no barrier HP HUD"). Orisa's Protective Barrier (0x0BD7 n1) is a volley whose
// landing entity 0x14A1 (graph 0x0BD8) is the barrier. Her HUD 0x2154 (PlayScript n31) is fed by n30's state message 0x104E
// with the pools of the entity in #9726 (entity scope, synced), which n29 sets from #40 when n18 takes game message 0x7A with
// parameter 0x5B and n28 finds #40 of the barrier's filter. No graph sends 0x7A to her (msgsend: D.Va's 0x026A n43/n197 send it
// themselves, to the mech they made) and the client holds no 0x024000000000007A anywhere: it is the server's, and ours never
// sent it, so #9726 stayed null and the HUD had no barrier to show. HYPOTHESIS: the stock server tells the maker of a volley's
// landing entity that entity in 0x7A {0x5B}, as D.Va's graph tells her mech's makers; refuted by a stock Orisa frame whose
// #9726 stays null while her barrier stands.
func TestOrisasBarrierReachesHerHUDVariable(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	view := viewOf(t, s.a, p)
	s.a.spawn(p)
	s.a.pick(p, heroNamed(t, "Orisa"))
	drive := ackedDrive(s, p)
	drive(1, nil)
	drive(0.016, &input{buttons: btnAbility2})
	drive(2, nil)
	if len(bodiesMade(s.a.m)) == 0 {
		t.Fatal("Orisa's barrier was not made")
	}
	barrier := bodiesMade(s.a.m)[0]
	got := p.bodyScript.Comp.EntityVar(9726, false)
	if got == nil || expr.ToEntity(got.Value()) != barrier.ID {
		t.Fatalf("Orisa's #9726 (her barrier for the HUD) = %v, want the barrier %08X", got, barrier.ID)
	}
	if v := view.Var(p.body, 0, 9726); expr.ToEntity(v) != barrier.ID {
		t.Fatalf("Orisa's client holds #9726 = %v, want the barrier %08X", v, barrier.ID)
	}
}
