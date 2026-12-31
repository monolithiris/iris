// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// overrideAINameGraph is the Uprising units' body graph 0x0D1D (0x0D1C n12 plays it on each unit's body): its n6
// STUStatescriptStateOverrideAIName names the OR14 "OR14-NS" on m_onEntity = GetPrimaryPossessorEntity(GetOwner), which the
// client's slot 28 evaluates at its begin and again when the possessor it subscribed to is
// set, filing the text on that entity's STUAIBot (92). unitPlateGraph is the plate 0x0D24 (0x01CF n57 plays it), whose n36
// names the unit by GetEntityName of its body's possessor (n52 #4515).
const (
	overrideAINameGraph = 0x0D1D
	unitPlateGraph      = 0x0D24
)

// The OR14's plate shows "OR14-NS" only when its controller's possession update (44) reaches the client after the body's
// first statescript frame: the client makes that frame's instances first, so the plate (0x0D24, its client-only entry)
// names the unit before 0x0D1D n6 begins and files the override, and nothing names it again but a change of the possessor
// (entities.Set.tellPossession). Sent before the frame, the plate kept the hero's name (the owner's ORISA). Uprising, one
// player; the OR14 made on its controller as 0xD1C n13 makes it and 0x0D1D launched on it as 0x0D1C n12 does; the client
// acknowledges what it gets a round trip later.
func TestAUnitsPossessionLinkReachesTheClientAfterItsBodysFirstFrame(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	a.uprisingToPlay(players)
	p := players[0]
	view := viewOf(t, a, p)
	a.ackDelay(p, pingTrip, nil)
	box := a.boxes[p]
	from := len(box.entities)
	pawn, unit := makeEnemy(t, a, p, or14Body, or14Controller)
	pawn.Script().Comp.Launch(runtime.Launch{Graph: a.m.deps.Graphs.Graph(overrideAINameGraph), Policy: runtime.LaunchAnother,
		Sender: GameModeEntity})
	a.live(1, p)
	n6 := a.m.deps.Graphs.Graph(overrideAINameGraph).Nodes[6]
	if n6.Class != "STUStatescriptStateOverrideAIName" {
		t.Fatal("0x0D1D n6 is not an OverrideAIName state")
	}
	named := n6.State
	link, chunk := -1, -1
	for i := from; i < len(box.entities); i++ {
		u := box.entities[i]
		switch {
		case link < 0 && u.Entity == unit.ID && u.Op == world.OpUpdate && u.Build != nil:
			if r, err := u.Build(0); err == nil && len(r.Declared) == 1 && r.Declared[0] == 44 {
				link = i
			}
		case chunk < 0 && u.Entity == pawn.ID && u.Chunk != nil:
			chunk = i
		}
	}
	switch {
	case chunk < 0:
		t.Fatalf("the OR14's body %08X was sent no statescript frame in 1 s", pawn.ID)
	case link < 0:
		t.Fatalf("the OR14's controller %08X was sent no 44 update in 1 s", unit.ID)
	case box.ticks[link] <= box.ticks[chunk]:
		t.Fatalf("the controller's 44 went at tick %d, the body's first frame at tick %d: the plate is named before the override is filed",
			box.ticks[link], box.ticks[chunk])
	}
	first := box.ticks[chunk]
	if edges := view.Edges(pawn.ID, overrideAINameGraph, named); len(edges) == 0 || !edges[0].On || edges[0].Tick != first {
		t.Fatalf("0x0D1D n6 on the client %v, not begun by the body's first frame (tick %d)", edges, first)
	}
	e := view.Entity(pawn.ID)
	plate := false
	for _, in := range e.Applied[0].Frame.Instances {
		plate = plate || in.Graph == unitPlateGraph
	}
	if !plate {
		t.Fatal("the body's first frame does not make the plate 0x0D24: the override would be subscribed before it")
	}
}
