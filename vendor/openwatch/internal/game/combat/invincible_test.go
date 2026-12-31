// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// nodeState is the state of a graph's node, made on a component of entity 1.
func nodeState(t *testing.T, graph, pos int) *runtime.State {
	t.Helper()
	g := scripttest.Graphs(t).Graph(graph)
	if g == nil {
		t.Fatalf("no graph %04X", graph)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: nodes.New(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return inst.NodeState(g.Node(pos))
}

// An invincible entity takes a package only when the package sets m_evenIfInvincible, whoever its source is: Ice Wall's own
// end, 0x0636 n3 (ModifyHealth 999999 sourced from the piece, m_evenIfInvincible 1), passes; the same package from the
// entity itself without the field does not. The world's own kill passes unless a StateInvincible that holds the entity sets
// m_immuneToKillVolumes (0x0C1A n45 sets it, Meteor Strike's 0x0C51 n157 does not). Catches: the self-source exception, a
// package from the target itself let through an invincibility its data does not pass, and kill volumes taken as packages.
func TestAnInvincibleEntityTakesOnlyWhatItsDataLetsThrough(t *testing.T) {
	t.Parallel()
	const piece = 0x40000007
	wall := nodeState(t, 0x0636, 3)
	_, end := packageOf(wall, data.Obj(wall.Field("m_modifyHealth")))
	if !end.Lethal {
		t.Fatal("0x0636 n3's package does not read m_evenIfInvincible")
	}
	end.Source = piece
	c := &Combat{}
	c.SetInvincible(piece, nodeState(t, 0x0C51, 157), true)
	if c.refuses(end, piece) {
		t.Error("an invincible piece refused its own m_evenIfInvincible end")
	}
	if !c.refuses(Package{Source: piece}, piece) {
		t.Error("an invincible piece took a package of its own source that does not set m_evenIfInvincible")
	}
	if c.refuses(Package{World: true}, piece) {
		t.Error("a holder without m_immuneToKillVolumes refused the world's kill")
	}
	c.SetInvincible(piece, nodeState(t, 0x0C1A, 45), true)
	if !c.refuses(Package{World: true}, piece) {
		t.Error("a holder that sets m_immuneToKillVolumes let the world's kill through")
	}
}

func TestAServerInvincibilityHoldLetsAWorldKillThrough(t *testing.T) {
	t.Parallel()
	const body = 0xA0000101
	c := &Combat{}
	revive := &runtime.State{}
	c.SetInvincible(body, revive, true)
	if !c.refuses(Package{}, body) {
		t.Fatal("the revive hold did not prevent ordinary damage")
	}
	if c.refuses(Package{World: true}, body) {
		t.Fatal("the revive hold prevented a kill-volume death")
	}
	c.SetInvincible(body, revive, false)
	if c.Invincible(body) {
		t.Fatal("the body still has its expired revive hold")
	}
}
