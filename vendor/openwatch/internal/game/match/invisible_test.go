// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
)

// Catches: STUConfigVarIsEntityInvisible (hidden from) answering "unknown" for a concealed body, so that the target filters of 24 graphs
// (!hiddenFrom(candidate, self) || ...) never saw a stealthed hero as hidden: the server did not walk the body's Set Invisible
// states. Sombra's stealth (button 0x08) conceals her body (filter word bit 8) and turns on
// a Set Invisible state; with no viewer (the far distance) she is hidden, before the press nobody is hidden from.
func TestAStealthedBodyIsHiddenByItsSetInvisibleStates(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var guid uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Sombra" {
			guid = h.GUID
		}
	}
	if guid == 0 {
		t.Skip("no Sombra in the catalogue")
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(1, nil)
	if hidden, known := s.a.m.hiddenFrom(p.body, 0); hidden || !known {
		t.Fatalf("before the stealth: hidden=%v known=%v, want false true", hidden, known)
	}
	sawState := false
	for i := 0; i < int(2/0.016); i++ {
		in := input{}
		if i == 0 {
			in.buttons = 0x08
		}
		drive(0.016, &in)
		if invisibleTo(p.bodyScript, 0, noViewerDistance) {
			sawState = true
		}
	}
	if !sawState {
		t.Fatalf("no Set Invisible state of Sombra's script applied in 2 s after the stealth press (concealers %d)", len(p.concealers))
	}
	hidden, known := s.a.m.hiddenFrom(p.body, 0)
	if len(p.concealers) == 0 {
		t.Fatalf("the stealth never concealed the body (filter word bit 8)")
	}
	if !hidden || !known {
		t.Errorf("stealthed Sombra: hidden=%v known=%v, want true true", hidden, known)
	}
}

// TestNoViewerDistanceStock pins the distance uses with no viewer: block loads the float,
// 1e9 (bytes 286b6e4e), not FLT_MAX (hy1); a radius past it is not reached.
func TestNoViewerDistanceStock(t *testing.T) {
	t.Parallel()
	if noViewerDistance != 1e9 {
		t.Fatalf("noViewerDistance = %v, stock default is 1e9", float64(noViewerDistance))
	}
}
