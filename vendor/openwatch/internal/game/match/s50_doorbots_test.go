// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"
	"time"

	"openwatch/internal/catalog"
)

// Catches: a filler walking out of its spawn before the players have control. Lijiang Control's active spawn doors open at the
// match's create and shut only 2 s into the assemble (playtest 20261107-1615; the server's door clips, docs/MAP-OBJECTS.md),
// and the fillers have bodies from the create: with the live 7 s before the player's client has the map, an Orisa went out
// through the open door and stood on the point before the round (s50 sim: Orisa t0 62.9 267.6 349.5 -> 3.0 267.3 279.4 by
// stage 1), and fillers in the doorway when the leaf shut were stuck on the ramp. Each filler that came into the world inside its
// team's spawn room is still in it when control is released.
//
// And: the assemble's shut was a 2 s close begun 0.6 s late, the leaf hanging with no collision clip in between. Control 0xEC2's
// stage 0 state s3 (n9) holds the doors' 0x702 with DoorOpen (0x3C5) true, its assemble state s9 (n20) with DoorOpen false and
// 0x3C3 (#2104, snap) true; door graph 0xD32's entry n23 binds them and n41 sets #15858 = #2104 || !#699, so the leaf closes over
// 0.05 s (n1) and the collision's closing alias follows at once (n15). The server looked at the sources when s3 dropped its hold,
// before s9 raised its own: the idle side (n32) wrote DoorOpen = DefaultsOpen (false) with #2104 still unset. The client queues
// that look as a watch event, so the drop and the raise are one look. Every door is shut 0.2 s into the
// assemble, and none stands open with no collision clip.
func TestLijiangFillersWaitInTheirSpawnRoomUntilControl(t *testing.T) {
	t.Parallel()
	pair := simMaps["lijiang"]
	deps := testDeps(t)
	library := simLibrary(t, deps)
	game, ok := deps.Maps.Find(pair[0], pair[1], "", false, []int{6, 6})
	if !ok {
		t.Skip("no Lijiang Control in the map list")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 3}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	mode := game.ModeGUID
	for i := 0; library.WorldWhenReady(pair[0], game.Name, &mode) == nil; i++ {
		if i > 3000 {
			t.Fatalf("no collision for %s", game.Name)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if library.NavigationNow(pair[0]) == nil {
		t.Skip("no navigation for Lijiang")
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library })
	p := a.join(1, "blue", 0)
	viewOf(t, a, p)
	first := map[*Player][3]float64{} // where each filler's body first stood (a room may be down in stage 0: judged at control)
	note := func() {
		for team := range 2 {
			for _, b := range botsOf(a.m, team) {
				if _, seen := first[b]; !seen && b.hasBody && b.mover != nil {
					first[b] = b.mover.Position
				}
			}
		}
	}
	for range 62 * 7 { // the live run's stage 0: the player's client loads the map for 7 s
		a.step()
		note()
	}
	a.spawn(p)
	a.pick(p, strikeHero)
	seen := map[*Player]int{}
	assembled, gap := -1, ""

	for i := 0; i < 62*200 && !a.m.controlReleased(); i++ {
		a.step()
		ackMode(a, seen, p)
		note()
		if assembled < 0 && modeStage(a) >= 1 {
			assembled = a.tick
		}
		for _, k := range a.m.doors {
			sd := &a.m.solids[k]
			if _, _, on := sd.runner.CollisionClip(); !on && modeStage(a) == 1 && !sd.shut() && gap == "" {
				gap = fmt.Sprintf("door %X %.1fs into the assemble: low %.1f high %.1f", sd.object.Entity(), float64(a.tick-assembled)*0.016, sd.low, sd.high)
			}
			if assembled >= 0 && a.tick == assembled+12 && !sd.shut() {
				t.Errorf("door %X is not shut 0.2 s into the assemble: low %.1f high %.1f", sd.object.Entity(), sd.low, sd.high)
			}
		}
	}
	if gap != "" {
		t.Error("a door stood open with no collision clip in the assemble:", gap)
	}
	if !a.m.controlReleased() {
		t.Fatal("no control in 200 s")
	}
	held := 0
	for b, at := range first {
		if !a.m.inServedRoom(b.team, at) {
			continue
		}
		held++
		if !a.m.inServedRoom(b.team, b.mover.Position) {
			t.Errorf("%s (team %d) left its spawn room before control: from %.1f %.1f %.1f to %.1f %.1f %.1f", b.name, b.team, at[0], at[1], at[2], b.mover.Position[0], b.mover.Position[1], b.mover.Position[2])
		}
	}
	if held == 0 {
		t.Fatalf("none of %d fillers came into the world in its served spawn room", len(first))
	}
}
