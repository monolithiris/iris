// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a launch without a sender (the null entity) overwriting the play entry's m_out_Sender variable with the null entity.
// Stock's play entry binding writes the launch's sender (+0x98) to field +0xa0 only when it is
// not the null entity; a real sender is written. The message entry's binding has no such
// check. Real entries: every STUStatescriptEntryPlayScript naming an m_out_Sender variable that takes a real sender in a bare component.
func TestPlayEntryKeepsItsSenderVariableOnANullSender(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const before, sender = 0x0BAD0077, 0x0BAD0042
	checked := 0
	for _, gi := range store.Indexes() {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != stuname.STUStatescriptEntryPlayScript || n.ClientOnly {
				continue
			}
			if _, ok := n.Field(stuname.M_out_Sender).(data.Object); !ok {
				continue
			}
			for _, tc := range []struct {
				sender, want uint32
			}{{sender, sender}, {0, before}} {
				c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{},
					Registry: nodes.New(), Graphs: store})
				inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
				if err != nil {
					continue
				}
				target, ok := expr.Lvalue(n.Field(stuname.M_out_Sender))
				if !ok {
					continue
				}
				inst.Write(target, true, expr.Entity{ID: before})
				if c.Launch(runtime.Launch{Graph: g, Policy: runtime.LaunchHandOver, Sender: tc.sender,
					Params: &runtime.Params{ByID: map[int]expr.Value{}}}) != inst {
					continue
				}
				c.RunFrame(1, nil)
				got := expr.ToEntity(inst.Evaluate(n.Field(stuname.M_out_Sender), nil))
				if tc.sender != 0 && got != tc.want {
					break // the entry does not take this launch in a bare component (filter, scope): not a case
				}
				if got != tc.want {
					t.Errorf("graph %X entry n%d sender %08X: "+stuname.M_out_Sender+" reads %08X, want %08X", gi, n.Pos, tc.sender, got, tc.want)
				}
				checked++
			}
		}
	}
	if checked < 2 {
		t.Fatalf("%d real cases checked, want >= 2", checked)
	}
}
