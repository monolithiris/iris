// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// packageWorld keeps the shares of the packages it is asked to give.
type packageWorld struct {
	runtime.BaseWorld
	shares []float64
}

func (w *packageWorld) ModifyPackage(_ *runtime.State, _ map[string]any, _ uint32, scale float64) {
	w.shares = append(w.shares, scale)
}

func (w *packageWorld) ModifiesPackages() bool { return true }

// A lasting ModifyHealth (m_overTimeSeconds period, "lasting" m_loopModification) begun mid-frame gives at its first frame end the part
// of the period it was on since its begin (here a Wait of 0.02 s begun at ms 15 ends at ms 35, so 12 ms at ms 47), then
// 16 ms a frame: the time it is on, no more, no less. This is the hk18 sweep's "first tick ~0.68 of a full one"
// (Coalescence ally 1.5 vs 2.24, foe 0.8 vs 1.12 = 11 ms of 16). The stock class is server-only (schema
// 826613B7; no client instance runs it), so the first-period rule is the
// server's (HYPOTHESIS); this test pins it. Catches: a full period (or a full frame) paid at the first tick, or none.
func TestALastingModifyHealthBegunMidFrameFirstGivesTheTimeItWasOn(t *testing.T) {
	t.Parallel()
	w := &packageWorld{}
	c, inst := rigOn(t, w, []int{0, 1},
		node(0, 0, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(0.02)+`, "m_onFinishedPlug": `+plug(1)),
		node(1, 1, "STUStatescriptStateModifyHealth", `, "m_overTimeSeconds": `+floatVar(1)+`, "m_loopModification": 1, "m_healthPoolOwner": `+
			dynamicVar(20)+`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}`))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	for f := 1; f <= 5; f++ {
		c.RunFrame(f, nil)
	}
	if !inst.State(1).Active {
		t.Fatal("the ModifyHealth did not begin from the Wait")
	}
	want := []float64{0.012, 0.016, 0.016, 0.016}
	if len(w.shares) != len(want) {
		t.Fatalf("shares %v, want %v", w.shares, want)
	}
	for i := range want {
		if math.Abs(w.shares[i]-want[i]) > 1e-9 {
			t.Fatalf("shares %v, want %v", w.shares, want)
		}
	}
}

// A lasting ModifyHealth whose update rate m_updateRate is 3 (0.2 s; the enum TrackTargets reads) gives its
// package at each update, for the whole time between two updates, not every frame: Moira's beam (0F76 st21) and orb (1102
// n0) name 3, so her energy (0F76 n48, 3 per damage dealt) refills 15 a second. The updates come on the frames of the period
// (12 frames) that the hash of the node and the entity picks, so the first comes within a period of the begin, and each gives
// a whole period (payUpdate). The use in this server-only class is a HYPOTHESIS (pickups.go updateEvery, lastingDue). Catches: a share every
// frame, a first update that gives only the time since the begin, or a first update a whole period after the begin (issue #681: a
// beam tapped for less never paid).
func TestALastingModifyHealthGivesAtItsUpdateRate(t *testing.T) {
	t.Parallel()
	w := &packageWorld{}
	c, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateModifyHealth", `, "m_overTimeSeconds": `+floatVar(1)+`, "m_loopModification": 1, "m_updateRate": 3, "m_healthPoolOwner": `+
			dynamicVar(20)+`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}`))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	first := 0
	for f := 1; f <= 40; f++ {
		c.RunFrame(f, nil)
		if first == 0 && len(w.shares) > 0 {
			first = f
		}
	}
	if len(w.shares) < 3 || len(w.shares) > 4 {
		t.Fatalf("%d shares in 40 frames (%v), want one each 12 frames", len(w.shares), w.shares)
	}
	if first >= 12 {
		t.Fatalf("the first share came at frame %d, want it within a period of the begin", first)
	}
	for _, s := range w.shares {
		if math.Abs(s-12*0.016) > 1e-9 {
			t.Fatalf("shares %v, want 0.192 s each", w.shares)
		}
	}
}

// A one-shot ModifyHealth with a period (the package spread over it, no "lasting" flag) is over when its period is: Brigitte's
// Inspire heal 0x11B9 n3 sits in no Wait, its end plug stops the instance, and it stayed on the server for ever (so no Gone
// reached the clients). It gives its whole package, then finishes; the state that is "lasting" goes on. Catches: a state
// that is still on after its period, one that ends before it, or one that ends with the package half given.
func TestAPeriodOneShotModifyHealthEndsWithItsPeriod(t *testing.T) {
	t.Parallel()
	w := &packageWorld{}
	c, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateModifyHealth", `, "m_overTimeSeconds": `+floatVar(1)+`, "m_finishStateAfterModification": 1, "m_healthPoolOwner": `+
			dynamicVar(20)+`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}`))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	for f := 1; f <= 50; f++ { // 0.8 s
		c.RunFrame(f, nil)
	}
	if !inst.State(0).Active {
		t.Fatal("the state ended before its period")
	}
	for f := 51; f <= 80; f++ { // 1.28 s
		c.RunFrame(f, nil)
	}
	if inst.State(0).Active {
		t.Fatal("the state is still on after its period")
	}
	total := 0.0
	for _, s := range w.shares {
		total += s
	}
	if math.Abs(total-1) > 0.02 {
		t.Fatalf("shares %v add to %v, want the whole package", w.shares, total)
	}
}

// Dynamite (0x150F n1) stops its script on end. Workshop damage over time (0x1D46 n10) does so on finish.
func TestTimedModifyHealthInASubgraphFollowsItsEndLinks(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"m_onEndPlug", "m_onFinishedPlug"} {
		w := &packageWorld{}
		c, inst := rigOn(t, w, []int{0, 1, 2, 3},
			node(0, 0, "STUStatescriptState", `, "m_subgraphPlug": `+subgraphPlug(1)),
			node(1, 1, "STUStatescriptStateModifyHealth", `, "m_overTimeSeconds": `+floatVar(1)+`, "m_finishStateAfterModification": 1, "m_updateRate": 3, "m_healthPoolOwner": `+
				dynamicVar(20)+`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}, "m_subgraphPlug": `+subgraphPlug(2)+`, "`+field+`": `+plug(3)),
			node(2, 2, "STUStatescriptStateClientOnlyController", ""),
			node(3, 3, "STUStatescriptState", ""))
		writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
		inst.State(0).Begin(0)
		for f := 1; f <= 60; f++ {
			c.RunFrame(f, nil)
		}
		if !inst.State(2).Active || inst.State(3).Active {
			t.Fatalf("%s: the effect must stay on until the period ends", field)
		}
		for f := 61; f <= 65; f++ {
			c.RunFrame(f, nil)
		}
		if inst.State(1).Active || inst.State(2).Active || !inst.State(3).Active {
			t.Errorf("%s: after the period, modification on=%v, effect on=%v, end link on=%v", field, inst.State(1).Active, inst.State(2).Active, inst.State(3).Active)
		}
	}
}

// A one-shot ModifyHealth over a period with an update rate (Ana's Biotic Rifle 0B95 n0: 70 over 0.5 s, m_updateRate = 3)
// gives as retail's tooltip on the Overwatch wiki times it (75 over 0.592 s: [2.4, 7.2, 28.8, 28.8, 7.8] with [0.048, 0.192,
// 0.192, 0.16] s between): one frame's share at once, then the time since at each update of TrackTargets' rate test
// (rateDue), 12 frames apart once the hash's first is past. Catches: an update ahead of its time (the server gave 0.4 of
// the package at the hit, user 2026-12-04: "too fast and instant"), updates 0.2 s apart, or a total other than the package.
func TestAPeriodOneShotWithAnUpdateRateGivesItsSharesAsRetailsTicks(t *testing.T) {
	t.Parallel()
	w := &packageWorld{}
	c, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateModifyHealth", `, "m_overTimeSeconds": `+floatVar(0.5)+`, "m_finishStateAfterModification": 1, "m_updateRate": 3, "m_healthPoolOwner": `+
			dynamicVar(20)+`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}`))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	var frames []int
	for f := 0; f <= 50; f++ {
		before := len(w.shares)
		c.RunFrame(f, nil)
		if len(w.shares) > before {
			frames = append(frames, f)
		}
	}
	if len(w.shares) == 0 || math.Abs(w.shares[0]-0.016/0.5) > 1e-9 || frames[0] != 0 {
		t.Fatalf("first share %v at frame %v, want one frame's (0.032) at the begin's frame 0", w.shares, frames)
	}
	total := 0.0
	for i, s := range w.shares {
		total += s
		if i > 0 && i < len(w.shares)-1 {
			if gap := frames[i] - frames[i-1]; gap > 12 || i > 1 && gap != 12 {
				t.Errorf("update %d came %d frames after the last, want 12 (the first after the begin: at most 12); frames %v", i, gap, frames)
			}
			if want := float64(frames[i]-frames[i-1]) * 0.016 / 0.5; math.Abs(s-want) > 1e-9 {
				t.Errorf("update %d gave %v, want the %d frames since the last (%v)", i, s, frames[i]-frames[i-1], want)
			}
		}
	}
	if math.Abs(total-1) > 1e-6 {
		t.Fatalf("shares %v at frames %v add to %v, want the whole package", w.shares, frames, total)
	}
	t.Logf("shares %v at frames %v", w.shares, frames)
}
