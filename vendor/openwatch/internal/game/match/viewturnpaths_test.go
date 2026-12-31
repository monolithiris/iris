// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
)

// viewTurnsFrom are the view turns (25009) queued to the player since its message count from.
func viewTurnsFrom(a *bench, p *Player, from int) []jamcodec.Message {
	var turns []jamcodec.Message
	for _, s := range a.boxes[p].sent[from:] {
		if s.id == messages.ViewTurnID {
			turns = append(turns, s.value)
		}
	}
	return turns
}

// Catches: a body the respawn timer brings back at the spawn point (a mode without a controller's respawn order, or one whose
// graph failed: dropControllers) turned no view: only a graph's place sent the turn, so the client, whose view turns only by the 25008 and
// 25009 handlers, looked on where the dead body had looked. A living hero changed in place turns none.
func TestATimerRespawnTurnsTheViewAndAHeroChangeInPlaceDoesNot(t *testing.T) {
	t.Parallel()
	a := newBench(t, practice([2]int{1, 0}))
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroTracer)
	for i := 0; i < 30*62 && (!p.hasBody || p.hero.GUID != guidname.HeroTracer); i++ {
		a.step()
	}
	if !p.hasBody {
		t.Fatal("no body of the pick")
	}
	a.run(1)
	from := len(a.boxes[p].sent)
	m := a.m
	charge, ok := m.deps.Heroes.Get(chargeHero)
	if !ok {
		t.Fatal("no charge hero")
	}
	m.switchHero(p, charge)
	if turns := viewTurnsFrom(a, p, from); len(turns) != 0 {
		t.Errorf("a hero change in place turned the view: %v", turns)
	}
	m.dropControllers() // the hand-written spawn takes over: combat's timer brings the body back
	a.run(1)
	if err := m.KillSelf(p); err != nil {
		t.Fatalf("kill: %v", err)
	}
	old := p.body
	if p.RespawnFromGraph() {
		t.Fatal("the respawn is still the graph's")
	}
	from = len(a.boxes[p].sent)
	a.run(m.respawn + 2)
	if p.body == old || m.combat.IsDead(p) {
		t.Fatalf("no respawn after %.1f s", m.respawn+2)
	}
	turns := viewTurnsFrom(a, p, from)
	if len(turns) == 0 {
		t.Fatalf("the respawn at %v turned no view", p.spawn.position)
	}
	turn := turns[len(turns)-1]
	want := viewTurn(p.body, yawUnits(p.spawn.yaw))
	if target, _ := turn["+0x88"].(jamcodec.Message); target["+0x0"] != uint64(p.body) {
		t.Errorf("the respawn's turn names %v, want the new body %08X", turn["+0x88"], p.body)
	}
	if got, w := turn["+0x78"].(jamcodec.Message), want["+0x78"].(jamcodec.Message); got["+0x4"] != w["+0x4"] || got["+0xC"] != w["+0xC"] {
		t.Errorf("the respawn's turn is %v, want the spawn's facing %.0f (%v)", got, p.spawn.yaw, w)
	}
}
