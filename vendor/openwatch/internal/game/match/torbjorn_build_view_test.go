// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// torbBuildView is Torbjörn throwing his turret (torbScene's floor, enemy and look) with his client's model made before the
// throw; each quarter second it calls look with the turret (nil before it stands), his client and every update queued to it with
// the tick it went in.
func torbBuildView(t *testing.T, seconds float64, look func(at float64, turret *entities.Entity, c *clientview.Client, sent []*world.EntityUpdate, ticks []int)) {
	t.Helper()
	var torb uint64
	for _, h := range testDeps(t).Heroes.All() {
		if strings.HasPrefix(h.Name, "Torbj") {
			torb = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", torb, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	view := viewOf(t, s.a, a)
	acked := 0
	s.a.onTick = func() { // the client acknowledges every create and frame the tick it went
		box := s.a.boxes[a]
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if st, ok := u.Stream.(interface{ Arrived(int) }); ok {
					st.Arrived(u.ChunkLast)
				}
			}
		}
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 6})
	aim := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(aim)}, actor{foe, steady(input{})})
	press := aim
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	for at := 0.0; at < seconds; at += 0.25 {
		s.drive(0.25, actor{a, steady(aim)}, actor{foe, steady(input{})})
		look(at+0.25, torbTurretOf(s), view, s.a.boxes[a].entities, s.a.boxes[a].ticks)
	}
}

// Torbjörn's turret builds on his client as on the server (lv10, live w59 "lands, not constructed properly"): 1688 n28 chases
// the entity variable #639 (remote-synced 0x27F) from 1 to 2 at 1/#1218 (n29 = 3 s) while n18 (1 <= #639 < 2) holds the
// build animation n48 (anim alias 0x0C800000000000DC, s13, remote), then n20 (2 <= #639 < 3) begins n51 (s16, remote). The
// client model (package clientview) must have the 1688 instance, the chase and the build animation during the build, with #639's
// base at 1 under the client's own chase, #639 = 2 and the level-2 stack after it, and every remote-synced state the server holds on.
func TestTorbjornsTurretBuildsOnHisClientAsOnTheServer(t *testing.T) {
	t.Parallel()
	var during, after bool
	torbBuildView(t, 4.5, func(at float64, e *entities.Entity, c *clientview.Client, _ []*world.EntityUpdate, _ []int) {
		if e == nil || at < 0.5 {
			return
		}
		if c.Instance(e.ID, 0x1688) == 0 {
			t.Fatalf("%.2f s: the turret's client has no instance of 1688", at)
		}
		for _, inst := range e.Component().Instances() {
			for _, st := range inst.States() {
				if st.Active && slices.Contains(inst.Graph.RemoteNodes, st.Node) && !c.State(e.ID, inst.Graph.Index, st.Index) {
					t.Fatalf("%.2f s: the server holds %04X s%d (remote-synced) on, the client does not", at, inst.Graph.Index, st.Index)
				}
			}
		}
		level := c.Var(e.ID, 0, 639)
		switch v := expr.Float(level); {
		case at <= 3 && v == 1 && c.State(e.ID, 0x1688, 9) && c.State(e.ID, 0x1688, 13):
			during = true
		case at >= 4 && v == 2 && !c.State(e.ID, 0x1688, 13) && c.State(e.ID, 0x1688, 16):
			after = true
		case at <= 3 || at >= 4:
			t.Fatalf("%.2f s: the client has #639 = %v, chase %v, build anim %v, level-2 stack %v", at, level,
				c.State(e.ID, 0x1688, 9), c.State(e.ID, 0x1688, 13), c.State(e.ID, 0x1688, 16))
		}
	})
	if !during || !after {
		t.Fatalf("the client saw the build %v and the built turret %v, want both", during, after)
	}
}
