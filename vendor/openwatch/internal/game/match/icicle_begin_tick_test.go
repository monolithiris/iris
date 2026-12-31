// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"regexp"
	"testing"

	"openwatch/internal/game/bots"
)

// Catches: a state begun in an update waiting for a later update to tick. Mei's Icicle (graph 0x5E6) re-arms when the
// chase n42 brings #173 to 0: switch n4 begins n124 -> n90 -> the Ability n62, which with the button held starts at its
// first tick and begins its Wait n63. LIVE runs 20261113-105507, 20261114-021119 and 20261114-114634 (Mei_secondary): one
// ss_rollback row each where the client had begun n63 at 16F+15 and the server not in that frame (#1591 100 against 110).
// LIVE probe 2026-11-15: n62 begun mid-frame at 62928 and at a frame's last ms both ticked
// and started at their begin ms, from the tick pass after the drain that began them.
func TestMeisIcicleAbilityStartsAtItsBegin(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	var mei uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, mei)
	drive := ackedDrive(s, p)
	drive(2, nil)
	comp := p.bodyScript.Comp
	begin := regexp.MustCompile(`^i\d+ t(\d+) begin n(62|63) STUStatescriptState(Ability|Wait)$`)
	var begins []string
	comp.Trace = func(l string) {
		if m := begin.FindStringSubmatch(l); m != nil {
			begins = append(begins, fmt.Sprintf("%s:n%s", m[1], m[2]))
		}
	}
	for i := 0; i < 240; i++ {
		in := input{buttons: 0x02, held: true, forward: 127}
		drive(0.016, &in)
	}
	comp.Trace = nil
	seen := 0
	for k, b := range begins {
		var ms, node int
		fmt.Sscanf(b, "%d:n%d", &ms, &node)
		if node != 62 {
			continue
		}
		seen++
		if k+1 >= len(begins) || begins[k+1] != fmt.Sprintf("%d:n63", ms) {
			t.Fatalf("the Icicle's Ability n62 began at %d ms but its Wait n63 did not begin then (begins %v)", ms, begins)
		}
	}
	if seen == 0 {
		t.Fatalf("no Ability begin in 240 held frames: the scene no longer shows the case (begins %v)", begins)
	}
}
