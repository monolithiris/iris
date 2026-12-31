// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/expr"
)

// Ashe's primary fires once per press, not while held: in her weapon graph 0x14FC the volley n14 (state 7) runs under the while-held
// subgraph of logical button 20 (n8), which the switch n23 begins only while (#2137 && #169 == 1 && !#414e && #53 > 0). The end of
// every volley begins a second button-20 state n188 whose while-held subgraph is the stack n189 (#414e = true) and whose up subgraph
// ends it: so after a shot #414e stays true, and n23 stays false, until the button comes up. A 1.5 s hold spends one round of
// AmmoInClip (#53); a release and a new press spend the next.
// Catches: a held primary that refires (the data's #414 gate lost), or a new press after the release that does not fire.
// QA q1 2026-11-06 (REWatch: one shot, ammo 12 -> 11, over a 1.5 s hold) is the data's behaviour, not a server fault.
func TestAshesHeldPrimaryFiresOncePerPress(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var guid uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Ashe" {
			guid = h.GUID
		}
	}
	if guid == 0 {
		t.Fatal("no hero Ashe")
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(3, nil)
	clip := func() float64 {
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0x14FC {
				if v := inst.FindVar(0, 53, false); v != nil {
					return expr.Float(v.Value())
				}
			}
		}
		return -1
	}
	before := clip()
	for i := 0; i < 93; i++ { // 1.5 s of 16 ms ticks
		drive(0.016, &input{buttons: 0x01, pitch: -2000})
	}
	held := clip()
	drive(0.3, &input{pitch: -2000}) // the button up
	for i := 0; i < 30; i++ {
		drive(0.016, &input{buttons: 0x01, pitch: -2000})
	}
	again := clip()
	t.Logf("Ashe's AmmoInClip: %v before, %v after a 1.5 s hold, %v after a release and a new press", before, held, again)
	if before-held != 1 {
		t.Errorf("a 1.5 s held primary spent %v rounds (from %v to %v), want 1: #414e holds the next shot until the release", before-held, before, held)
	}
	if held-again != 1 {
		t.Errorf("a new press after the release spent %v rounds (from %v to %v), want 1", held-again, held, again)
	}
}
