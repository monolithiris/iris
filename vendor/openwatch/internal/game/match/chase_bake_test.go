// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Catches: a ChaseVar let go by a write ending later with a bake. The client's write handler posts a timer at now (param
// 1: m_onVarInterrupt 0) and the timer unbinds without a bake; the chase's end then finds no binding to bake
// . Orisa's Fusion Driver (graph 0xBD4): the volley n50's begin publishes #231 (the spread at
// its start, the base write), which tells the spread recovery n76 (#231 toward 0 at 4/s);
// the volley's onBegin SetVar n58 (#233 = true) ends n76 through n78's queued re-check, after the let-go: #231 keeps the start
// spread, not the volley's output. MEASURED (temporary volleyprobe, ZZ Orisa bursts 2026-11-19, press at clock 34512): the
// publish wrote 0.202, post n41 param 1, ctimer n41 param 1, bake n41 with no write; the server's 0.202 gave no row.
func TestAChaseEndBakesTheValueTheVariableReads(t *testing.T) {
	t.Parallel()
	for gap := 30; gap <= 34; gap++ {
		s, a, foe := pair(t, heroGUID(t, testDeps(t), "Orisa"), [3]float64{0, 0, 6})
		var spread *runtime.Var
		var volley, chase *runtime.State
		look := func() {
			for _, inst := range a.bodyScript.Comp.Instances() {
				if inst.Graph == nil || inst.Graph.Index != 0xBD4 {
					continue
				}
				for _, st := range inst.States() {
					switch st.Node.Pos {
					case 50:
						volley = st
					case 76:
						chase = st
					}
				}
				for _, v := range inst.Vars() {
					if v.ID == 231 {
						spread = v
					}
				}
			}
		}
		step := func(n int, buttons int) {
			for range n {
				s.drive(0.016, actor{a, steady(input{buttons: buttons})}, actor{foe, steady(input{})})
			}
		}
		step(20, 0)
		step(3, 0x01)
		step(gap, 0)
		look()
		if chase == nil || !chase.Active {
			continue
		}
		chaseStart := chase.Start
		step(1, 0x01)
		look()
		if volley == nil || !volley.Active || chase.Active {
			continue
		}
		// the volley's begin reads #231 through the chase's getter, at its own ms:
		// the chase from the first volley's 0.25 toward 0 at 4/s
		at := 0.25 - 4*float64(volley.Start-chaseStart)/1000
		if got := volley.H.(*nodes.WeaponVolley).SpreadAtStart(); math.Abs(got-at) > 1e-6 {
			t.Fatalf("gap %d: the volley began at %d with spread %v, want the chase's %v at that ms", gap, volley.Start, got, at)
		}
		if got, want := expr.Float(spread.Base()), volley.H.(*nodes.WeaponVolley).SpreadAtStart(); got != want {
			t.Fatalf("gap %d: the chase let go by the volley's publish ended with #231's base %v, want the start spread %v", gap, got, want)
		}
		return
	}
	t.Fatal("no gap ended the spread chase at the next volley's begin: the setup misses")
}
