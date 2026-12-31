// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// clientStep is the client's straight step for a float (the vector (x, 0, 0, 0)), written out in float32:
// d = dest - cur, s = d*d, r = rsqrt(s), n = (3 - r*r*s) * (r*0.5), length n*s; step = ms * 0.001 * rate;
// past step + 1.1920929e-05 it moves step*(d*n) + cur, else it arrives at dest.
func clientStep(cur, dest float32, ms int, rate float32) (float32, bool) {
	d := dest - cur
	s := float32(0)*float32(0) + d*d + float32(0)*float32(0)
	length, dn := float32(-1), float32(0)
	if s >= math.Float32frombits(0x03C80000) {
		r := float32(1 / math.Sqrt(float64(s)))
		n := (3 - r*r*s) * (r * 0.5)
		dn, length = d*n, n*s
	}
	step := float32(ms) * float32(0.001) * rate
	if step+float32(1.1920929e-05) < length {
		return step*dn + cur, false
	}
	return dest, true
}

// Catches: a stepped ChaseVar moving by cur +- step with
// no arrival tolerance. The client's tick takes the ms since +0x250, the rate (+0x128, 1 by default; > 0 to move)
// and steps the value +0x240 by the straight step (step*(d*n) + cur, arriving within step + 1.19e-5), then writes
// it back to +0x240 and now to +0x250. D.Va's mech Boost 0x2CC n104 (var 87 toward the Int 0 at the rate var 12097) is one.
// boostChase begins D.Va's mech Boost 0x2CC n104 (var 87 toward the Int 0 at the rate var 12097: a stepped chase) from start
// at the rate, at frame 1.
func boostChase(t *testing.T, start, rate float32) (*runtime.Component, *runtime.State) {
	g := scripttest.Graphs(t).Graph(0x2CC)
	if g == nil {
		t.Fatal("graph 0x2CC not found")
	}
	n := g.Node(104)
	if n == nil || n.Class != "STUStatescriptStateChaseVar" {
		t.Fatalf("0x2CC n104 is %v, want a ChaseVar", n)
	}
	out, _ := expr.Lvalue(n.Fields["m_out_Var"])
	rateVar, ok := expr.Lvalue(n.Fields["m_rate"])
	if !ok {
		t.Fatal("0x2CC n104's rate is not a variable")
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: scripttest.Graphs(t)})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	st := inst.State(n.State)
	if st.Active {
		st.End(false)
	}
	inst.FindVar(out.Scope, out.ID, true).SetBase(float64(start))
	inst.FindVar(rateVar.Scope, rateVar.ID, true).SetBase(float64(rate))
	c.RunFrame(1, nil)
	st.Begin(0)
	return c, st
}

func f32Bits(v expr.Value) uint32 {
	f, _ := v.(float64)
	return math.Float32bits(float32(f))
}

func TestS139AStepChaseGoesByTheClientsStraightStep(t *testing.T) {
	t.Parallel()
	const start, rate = float32(0.37), float32(0.5)
	c, st := boostChase(t, start, rate)
	want, frames, differs := start, 0, false
	for frame := 2; frame < 200 && st.Active; frame++ {
		c.RunFrame(frame, nil)
		if !st.Active && want == 0 {
			break
		}
		var arrived bool
		before := want
		want, arrived = clientStep(want, 0, c.FrameMS, rate)
		if old := float32(before - float32(c.FrameMS)*float32(0.001)*rate); !arrived && old != want {
			differs = true
		}
		if got := st.H.Output(0); f32Bits(got) != math.Float32bits(want) {
			t.Fatalf("frame %d: %08X (%v), want the client's %08X (%v)", frame, f32Bits(got), got, math.Float32bits(want), want)
		}
		frames++
		if arrived {
			break
		}
	}
	if want != 0 || frames < 20 {
		t.Fatalf("after %d frames at %v, want the destination 0 after >= 20 steps", frames, want)
	}
	if !differs {
		t.Fatal("no step where the client's bits differ from cur - step: the test does not tell the two apart")
	}
}

// Catches: a stepped chase stepping on past its destination by one more frame when the way left is within 1.19e-5 above the
// step (tolerance 0 for a float). The client's step arrives at dest when the length is not above step + 1.1920929e-05,
// and the tick hands the arrival to (the state finishes).
func TestS139AStepChaseArrivesWithinTheClientsTolerance(t *testing.T) {
	t.Parallel()
	const rate = float32(0.5)
	step := float32(16) * float32(0.001) * rate
	start := step + float32(1e-5)
	if v, arrived := clientStep(start, 0, 16, rate); !arrived || v != 0 {
		t.Fatalf("reference: %v %v", v, arrived)
	}
	c, st := boostChase(t, start, rate)
	c.RunFrame(2, nil)
	if got := st.H.Output(0); f32Bits(got) != 0 {
		t.Fatalf("one frame from step + 1e-5: %v, want the destination 0", got)
	}
	c.RunFrame(3, nil)
	if st.Active {
		t.Fatal("still active after arriving")
	}
	if v, arrived := clientStep(step+float32(1e-4), 0, 16, rate); arrived || v == 0 {
		t.Fatal("reference: 1e-4 past the step arrived")
	}
}

// Catches: a stepped chase that ends between frame steps baking the value of its last frame step. The client's variable takes
// the value stepped to the end's clock: live row (playtest 20261108-live_7cc6ed57, frame 119382) D.Va's mech Boost 0x2CC n104
// stood at 0x42967FF4 (75.24991) after the frame step at 16F-1 and ended at 16F+4; the client's var 87 was 0x4295FFF4
// (74.99991, 5 ms of drain at 50/s lower), the server's stayed 0x42967FF4.
func TestS140AStepChaseEndingMidFrameStepsToTheEnd(t *testing.T) {
	t.Parallel()
	const start, rate = float32(76.04991149902344), float32(50)
	c, st := boostChase(t, start, rate)
	c.RunFrame(2, nil)
	if got := f32Bits(st.H.Output(0)); got != 0x42967FF4 {
		t.Fatalf("after one frame step: %08X, want the live server's 42967FF4", got)
	}
	n := st.Node
	out, _ := expr.Lvalue(n.Fields["m_out_Var"])
	v := st.Inst.FindVar(out.Scope, out.ID, true)
	c.Frame, c.Now = 3, 3*c.FrameMS+4
	st.End(false)
	if got := f32Bits(v.Value()); got != 0x4295FFF4 {
		t.Fatalf("var 87 after the end at 16F+4: %08X (%v), want the client's 4295FFF4", got, v.Value())
	}
}

// Catches: a graph's read of a stepped chase's variable answering the value of the last frame end's step. The client's
// getter steps an on, stepped chase to now before it answers, and the frame end then steps only
// the ms since: Doomfist's Seismic Slam copies its chase #10472 into its damage #476 (0B27 n88) at ms 0, and the client's
// copy was a ms of chase (0.1) above the server's (slam-time 20261111).
func TestAReadStepsAStepChaseToNow(t *testing.T) {
	t.Parallel()
	const start, rate = float32(76.04991149902344), float32(50)
	c, st := boostChase(t, start, rate)
	c.RunFrame(2, nil)
	n := st.Node
	read := func() float32 { return float32(expr.Float(st.Inst.Evaluate(n.Fields["m_out_Var"], nil))) }
	after2 := read()
	c.Frame, c.Now = 3, 3*c.FrameMS+4
	want, _ := clientStep(after2, 0, 5, rate)
	if got := read(); got != want {
		t.Fatalf("read at 16F+4: %v, want %v (stepped 5 ms from the frame end's %v)", got, want, after2)
	}
	c.RunFrame(3, nil) // the reads of the frame's run come at ms 0 and its end; the end steps from the read
	want, _ = clientStep(want, 0, c.Now-(3*c.FrameMS+4), rate)
	if got := float32(expr.Float(st.H.Output(0))); got != want {
		t.Fatalf("after the frame end: %v, want %v (stepped from the read)", got, want)
	}
}
