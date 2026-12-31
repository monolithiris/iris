// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a hero a mode graph's CreateEntity names (m_aiHero) made as an AI player of the server's own AI on Retribution
// alone, while Uprising (0xD1C n13) and Storm Rising (0x197B n158) make it the made body of the hero on its controller. DATA:
// Retribution's 0x100B n207 makes the Assassin 0x1BB (m_aiHero, no definition, no controller) as a lost mission ends (n86 on #8617
// false -> n85 -> n207). Now it is the made body of the hero's body definition on the controller that body names, as in the other
// two missions, and no player joins the match.
func TestAModeGraphsHeroIsAMadeBodyOnItsController(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(1, p)
	inst := a.m.mode.Comp.Running(0x100B)
	if inst == nil || inst.Graph.Node(207) == nil {
		t.Fatal("the mode graph 0x100B or its n207 is not running")
	}
	players := len(a.m.players)
	before := map[uint32]bool{}
	for e := range a.m.made.Each() {
		before[e.ID] = true
	}
	a.m.inMode("the test's n207", func() { inst.RunNode(inst.Graph.Node(207), nil) })
	if len(a.m.players) != players {
		t.Fatalf("n207 added %d players to the match", len(a.m.players)-players)
	}
	var made []uint32
	for e := range a.m.made.Each() {
		if !before[e.ID] && e.Body && e.Hero == guidname.HeroAssassin {
			made = append(made, e.ID)
		}
	}
	if len(made) != 1 {
		t.Fatalf("n207 made %d Assassin bodies, want 1", len(made))
	}
	if _, controlled := a.m.made.ControllerOf(made[0]); !controlled {
		t.Fatalf("the Assassin's made body %08X has no made controller", made[0])
	}
}
