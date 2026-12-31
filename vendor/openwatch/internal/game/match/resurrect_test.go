// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// Catches: Mercy's Resurrect (0xCA) never reviving: n56 (the Ability, its condition needs count(Targets #375) > 0) waited
// but its subgraph n114 never began. Targets is n90's TrackTargets (filter: allies, health == 0, radius #1648 = 5 m).
// Mercy stands next to a dead ally and presses E; the ally must come back.
func TestMercysResurrectRevivesTheDeadAlly(t *testing.T) {

	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{2, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p, q := s.a.join(1, "Mercy", 0), s.a.join(2, "Ally", 0)
	s.order = append(s.order, p, q)
	s.a.spawn(p)
	s.a.spawn(q)
	s.a.pick(p, heroGUID(t, deps, "Mercy"))
	s.a.pick(q, heroGUID(t, deps, "Soldier: 76"))
	// the dead ally's client keeps sending commands: its body runs every frame, and the watchers of its dead flag (#478)
	// take the kill's Changed there. A body's statescript runs per command (TakeCommands -> bodyCommand; death skips only the
	// mover step), and the stock client sends them at the full rate while dead: MEASURED in the stock two-client session of
	// openwatch.log (match 627F, "probe2 killed probe" 19:00:32.878, "probe: client sim 62.5 command frames/s (100%)" every
	// 2 s until the respawn at 19:00:42.903). Hero bots get a command every tick (stepHeroBots), dead or not.
	acked := 0
	drive := func(seconds float64, in *input) {
		for i := 0; i < int(seconds/0.016); i++ {
			var now input
			if in != nil && i == 0 {
				now = *in
			}
			s.drive(0.016, actor{p, steady(now)}, actor{q, steady(input{})})
			box := s.a.boxes[p]
			for ; acked < len(box.entities); acked++ {
				if u := box.entities[acked]; u.Stream != nil {
					if a, ok := u.Stream.(interface{ Arrived(int) }); ok {
						a.Arrived(u.ChunkLast)
					}
				}
			}
		}
	}
	drive(1, nil)
	mv := p.mover
	q.mover.Relocate([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 2})
	drive(0.1, nil)
	body := q.body
	if !s.a.m.combat.Kill(q, nil) {
		t.Fatal("the ally refused the kill")
	}
	drive(0.5, nil)
	report := func(when string) {
		inst := instanceOf(p, 0xCA)
		if inst == nil {
			t.Logf("%s: no 0xCA", when)
			return
		}
		var on []int
		for _, st := range inst.States() {
			if st.Active {
				on = append(on, st.Index)
			}
		}
		var targets any
		if v := inst.FindVar(expr.InstanceScope, 375, false); v != nil {
			targets = v.Value()
		}
		t.Logf("%s: 0xCA active states %v, Targets #375 %v, ally dead %v", when, on, targets, s.a.m.combat.IsDead(q))
	}
	report("before E")
	for i := range 40 {
		in := input{}
		if i < 4 {
			in.buttons = 0x10 // the second ability (E)
		}
		drive(0.016, &in)
	}
	report("after E")
	drive(2, nil)
	report("2 s later")
	if v := instanceOf(p, 0xCA).FindVar(expr.InstanceScope, 375, false); v == nil || v.Value() == nil {
		t.Errorf("Mercy's Resurrect targets (#375, n90 TrackTargets) never held the dead ally 2 m away")
	}
	// Catches: the ally came back on a new body, so its corpse vanished and a fresh hero stood there with no rise (player report
	// 2026-12-04, "it doesn't play the res animation for the player that gets revived"). Retail revives the same body; the
	// client ends its death from the health, the movement record's dead bit 0x2000 and the dead variable 0x1DE.
	if s.a.m.combat.IsDead(q) {
		t.Fatal("the ally is still dead 2 s after the Resurrect")
	}
	if q.body != body {
		t.Errorf("the ally came back on body %08X, want its own body %08X", q.body, body)
	}
	if v := s.a.m.combat.Vitals(q.body); v == nil || v.Total() != v.MostTotal() || v.KilledBy != 0 {
		t.Errorf("the revived body's health %+v, want full and no killer", v)
	}
	if dead, _ := q.bodyScript.Comp.EntityVar(0x1DE, false).Value().(bool); dead {
		t.Error("the revived body's dead variable 0x1DE is still true")
	}
	if flags := s.a.m.movementOf(q.mover, q.ownBodyGUID(), s.a.m.combat.IsDead(q)).Flags; flags&0x2000 != 0 {
		t.Errorf("the revived body's movement record has the dead bit: flags %#x", flags)
	}
	// Catches: the revived player walked but could not shoot or use an ability until a hit (live 2026-12-05). The revive filled
	// the pools but never told the body's script, so its health #253 stayed 0: 0x1CF n24 (#253 <= 0) kept its death branch n25,
	// which stacks #33 and, under it, n22's #3772 false (both synced to the client), until a hit's Tell wrote #253 again.
	if health := expr.Float(q.bodyScript.Comp.EntityVar(253, false).Value()); health != 200 {
		t.Errorf("the revived body's health #253 is %v, want 200", health)
	}
	if inst := instanceOf(q, 0x1CF); inst == nil {
		t.Error("the revived body has no 0x1CF")
	} else if st := inst.NodeState(inst.Graph.Node(25)); st != nil && st.Active {
		t.Error("0x1CF n25, the death branch of #253 <= 0, is still on after the revive")
	}
}
