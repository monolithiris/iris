// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// aimDashFields are the aimed dash's fields (0xB27 n15) over aimDashWorld: reach 15, drop 3, its outputs on vars 431..1627.
func aimDashFields() string {
	return `, "m_searchDistMax": ` + floatVar(15) + `, "m_walkbackDelta": ` + floatVar(3) + `, "m_out_serverValidatedPos": ` + dynamicVar(431) +
		`, "m_out_validatedPos": ` + dynamicVar(432) + `, "m_out_foundValidPos": ` + dynamicVar(983) + `, "m_out_surfaceEntity": ` + dynamicVar(1883) +
		`, "m_out_serverFoundValidPos": ` + dynamicVar(1627) + `, "m_continuousOnServer": ` + dynamicVar(1321)
}

// Catches: the aimed dash's begin running the finder (the client's begin only clears the done byte, the validity,
// the point and the speed and binds them; the first finder run is the update 's), so a validity left true from the
// last aim, or a point found before the state's first update, reached the bound variables at the begin.
func TestTheAimedDashBeginClearsTheValidityAndRunsNoFinder(t *testing.T) {
	t.Parallel()
	w := &aimDashWorld{}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateFindGround", aimDashFields()))
	writeVar(inst, 983, true)
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if len(w.rays) != 0 {
		t.Errorf("%d casts at the begin, want none (the begin runs no finder)", len(w.rays))
	}
	if got := varOf(inst, 983); got != false {
		t.Errorf("the validity reads %v after the begin, want false (the begin clears +0x374)", got)
	}
	if got := varOf(inst, 432); !expr.Same(got, expr.Vec3{}) {
		t.Errorf("the point reads %v after the begin, want the cleared point", got)
	}
	c.RunFrame(1, nil)
	if got := varOf(inst, 983); got != true || len(w.rays) == 0 {
		t.Errorf("after the first update: validity %v, %d casts; want the update's finder run (true)", got, len(w.rays))
	}
}

// Catches: the aimed dash's confirm (m_serverCheckPosition) ignored, or writing the outputs: the client's confirm only sets the
// done byte (+0x340, payload m_done), and its update then runs no finder, so the validity and the point keep the
// last run's answer. The carrier m_out_surfaceEntity is the hold tick's: the point found on no entity, the invalid entity
// , which the confirm leaves.
func TestTheAimedDashConfirmSetsTheDoneByteAndStopsTheFinder(t *testing.T) {
	t.Parallel()
	w := &aimDashWorld{}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateFindGround", aimDashFields()))
	writeVar(inst, 1883, 7)
	writeVar(inst, 1321, true) // the press's Stack n156: the hold tick searches and writes the carrier
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if varOf(inst, 983) != true {
		t.Fatalf("no point found before the confirm: validity %v", varOf(inst, 983))
	}
	h := inst.State(0).H
	if !h.(interface{ PlugEnter(string) bool }).PlugEnter("m_serverCheckPosition") {
		t.Fatal("the confirm was not taken")
	}
	if got := h.(interface{ Payload() runtime.Payload }).Payload()["m_B4802CE3"]; got != 1 {
		t.Errorf("done byte %v after the confirm, want 1", got)
	}
	casts := len(w.rays)
	c.RunFrame(2, nil)
	c.RunFrame(3, nil)
	if len(w.rays) != casts {
		t.Errorf("%d casts after the confirm, want none (the done byte stops the finder)", len(w.rays)-casts)
	}
	if varOf(inst, 983) != true || !expr.Same(varOf(inst, 432), expr.Vec3{Z: 15}) {
		t.Errorf("validity %v point %v after the confirm, want the last run's true (0, 0, 15)", varOf(inst, 983), varOf(inst, 432))
	}
	if c := varOf(inst, 1883); c != (expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("the carrier's variable reads %#v, want the invalid entity (a point on no entity; the confirm writes no carrier)", c)
	}
}

// queryWorld is an AimWorld that records the finder's query and finds nothing.
type queryWorld struct {
	runtime.BaseWorld
	q []placement.AimQuery
}

func (w *queryWorld) FindAim(entity uint32, q placement.AimQuery) (placement.AimAnswer, bool) {
	w.q = append(w.q, q)
	return placement.AimAnswer{}, true
}

// Catches: unset finder fields read as 0 where the client's finder has its own defaults: the lift 0.523, the
// samples' spacing 0.5 and the depth cone 0.34 rad; with spacing 0 the finder finds nothing at all.
func TestThePlacementAimTakesTheFindersDefaultsForUnsetFields(t *testing.T) {
	t.Parallel()
	w := &queryWorld{}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateFindGround", `, "m_searchDistMax": `+floatVar(15)+`, "m_out_foundValidPos": `+dynamicVar(983)))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if len(w.q) == 0 {
		t.Fatal("the finder never ran")
	}
	q := w.q[0]
	if q.Lift != 0.523 || q.Spacing != 0.5 || q.DepthCone != 0.34 || q.RaiseStep != 1 || q.Reach != 15 {
		t.Errorf("query lift %v spacing %v cone %v raise %v reach %v, want 0.523 0.5 0.34 1 15", q.Lift, q.Spacing, q.DepthCone,
			q.RaiseStep, q.Reach)
	}
}
