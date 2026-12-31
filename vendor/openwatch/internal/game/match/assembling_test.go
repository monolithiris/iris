// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// King's Row (hybrid, the PvP controller 0xC90 with the hero select 288B): the select's "assembling" variable 0x6321 (v25377,
// a RemoteSyncVar) is on while the mode holds 0x692 (0xF4A n19) and none of 0xDEA / 0x6AF / 0x2DF has come: 288B n63 -> n64
// (0x692, receive m_receivingSubgraphPlug) -> n296 / n66 / n65, each the idle subgraph (m_idleSubgraphPlug) of the next -> n68 (state 35) stacks
// v25377 true. 0x2DF (sent to the owner by the round results 0xC35 n43 when v7631 is false) ends the stage, it does not start
// it: after it n65 leaves its idle subgraph and v25377 goes.
func TestKingsRowAssemblingHoldsUntilTheRoundResultsMessage(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no King's Row hybrid in the map list")
	}
	a := newBenchWith(t, game, nil)
	p := a.join(1, "blue", 0)
	a.spawn(p)
	assembling := func() (bool, bool) {
		for _, inst := range p.controller.Comp.Instances() {
			if inst.Graph.Index != 0x288B {
				continue
			}
			for _, v := range inst.Vars() {
				if v.ID == 25377 {
					return true, expr.Truthy(v.Value())
				}
			}
			return true, false
		}
		return false, false
	}
	for i := 0; i < 62*2; i++ {
		a.step()
	}
	if p.controller == nil {
		t.Fatal("no controller from the graph")
	}
	if !p.controller.Comp.Holds(guidname.MessageAssembling) {
		t.Fatal("the mode does not hold 0x692 on the controller")
	}
	if has, on := assembling(); !has || !on {
		t.Fatalf("288B assembling (v25377) after 2 s: instance %v, on %v; want on", has, on)
	}
	p.controller.Comp.SendMessage(guidname.MessageRoundResults, &runtime.Params{ByID: map[int]expr.Value{}}, GameModeEntity)
	for i := 0; i < 10; i++ {
		a.step()
	}
	if _, on := assembling(); on {
		t.Fatal("v25377 still on after 0x2DF; the round results message ends the stage")
	}
}
