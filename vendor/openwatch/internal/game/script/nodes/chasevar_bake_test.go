// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a chase's end bake that writes its variable without telling the other states bound to it. Stock's bake
// writes through while the ending state is still bound, and the write calls vt+0xD0 on
// every binding: ChaseVar with m_onVarInterrupt = 0 lets the variable go. Live row (playtest 20261108-live_7cc6ed57,
// frame 116813): D.Va's mech 0x50A n281 (var 261 toward 1, staying) began while n285 (var 261 from 1 toward 0 at 0.6666667)
// had run 864 ms, and aborted it from its begin plug; the client's var 261 stood at 3ED91686 with no binding, the server's at
// 3ED91686 bound to n281.
func TestS142ABakeLetsAnotherBoundChaseGo(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x50A)
	if g == nil {
		t.Fatal("graph 0x50A not found")
	}
	up, down := g.State(22), g.State(21) // kb n281 and n285 (gdump n40, n39)
	if up == nil || down == nil || up.Class != "STUStatescriptStateChaseVar" || down.Class != "STUStatescriptStateChaseVar" {
		t.Fatalf("0x50A n281 %v n285 %v, want two ChaseVars", up, down)
	}
	out, _ := expr.Lvalue(up.Fields["m_out_Var"])
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: scripttest.Graphs(t)})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	v := inst.FindVar(out.Scope, out.ID, true)
	v.SetBase(1.0)
	sUp, sDown := inst.State(up.State), inst.State(down.State)
	if sUp.Active || sDown.Active {
		t.Fatal("n281 or n285 active before the test begins them")
	}
	c.Frame, c.Now = 1, 1*c.FrameMS
	sDown.Begin(0)
	frame := 2
	for ; frame*c.FrameMS < 16+864; frame++ {
		c.RunFrame(frame, nil)
	}
	c.Frame, c.Now = frame, 16+864
	sUp.Begin(0)
	c.RunFrame(frame, nil) // the frame's stops: the begin plug's abort of n285
	if sDown.Active || !sUp.Active {
		t.Fatalf("after n281's begin: n285 active %v, n281 active %v; want n285 aborted, n281 on", sDown.Active, sUp.Active)
	}
	if got := f32Bits(v.Value()); got != 0x3ED91686 {
		t.Fatalf("var 261 %08X (%v), want n285's 864 ms value 3ED91686", got, v.Value())
	}
	if len(v.Links) != 0 {
		t.Fatalf("var 261 has %d binding(s), want none: n285's bake lets n281 go (m_onVarInterrupt = 0)", len(v.Links))
	}
	c.RunFrame(frame+1, nil)
	if got := f32Bits(v.Value()); got != 0x3ED91686 {
		t.Fatalf("a frame later var 261 %08X, want it standing at 3ED91686", got)
	}
}
