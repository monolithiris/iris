// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The mode's 0x91A restart at King's Row's first checkpoint (1225 n108: #13185 <- 0x45E 2, #13232 <- 0x564 true): n250 takes
// #13185 to 1, n223 (1 in the cart's phases #12454..#12455) -> n224 #12648 = STUConfigVarGetParametricMoverInfo mode 0 of phase 1, its end 114.70 ->
// n232 -> n130 -> n236 -> n103 RestartParametricMovers (m_initialDestination #12648) -> n118 -> n248 -> n195 (1 s) -> n194 ->
// n199 -> n261 #15841 = STUConfigVarGetParametricMoverPreviousCheckpoints (GetParametricMoverPreviousCheckpoints: the mover's checkpoints up to #12648) ++ #12648 ->
// n262..n264 0xB3A to each, one a server frame, which a waypoint's 0x121E n11 takes (#40 = the cart) and answers 0x938 (n10).
// Catches: the restart ignoring m_initialDestination (the cart stood at 0.00 and had to be pushed over the finished phase
// again), STUConfigVarGetParametricMoverPreviousCheckpoints answered null (no 0xB3A sent, the waypoints' tag lists never applied again), and a boundary that
// leaves out the waypoint at the checkpoint itself or takes in one past it.
func TestTheCartRestartsAtItsCheckpointAndItsWaypointsAnswerAgain(t *testing.T) {
	t.Parallel()
	a, cart, _ := kingsRowAfterThePoint(t)
	const checkpoint = 114.70
	inst := cart.Instance(0x1225)
	if inst == nil {
		t.Fatal("the cart runs no 0x1225")
	}
	previous := func(at float64) []uint32 {
		return expr.Entities(inst.Evaluate(data.Object{"$": "STUConfigVarGetParametricMoverPreviousCheckpoints", "m_parametricMover": data.Object{"$": "STUConfigVarGetOwner"},
			"m_currentCheckpoint": data.Object{"$": "STUConfigVarFloat", "m_value": at}}, nil))
	}
	before, at, all := previous(checkpoint-0.1), previous(checkpoint+0.01), previous(1e6)
	t.Logf("cart at %.2f, phases #12454 %v .. #12455 %v; checkpoints up to 114.6: %d, 114.71: %d, all: %d", cart.Distance(),
		cart.Var(12454), cart.Var(12455), len(before), len(at), len(all))
	if len(at) != len(before)+1 || len(all) <= len(at) {
		t.Fatalf("STUConfigVarGetParametricMoverPreviousCheckpoints: %d waypoints up to 114.6, %d up to 114.71, %d in all: want the checkpoint's one more, and more after it",
			len(before), len(at), len(all))
	}
	for _, e := range all {
		if r := a.m.objects.Runner(e); r == nil || r.Instance(0x121E) == nil {
			t.Fatalf("STUConfigVarGetParametricMoverPreviousCheckpoints listed %08X, no waypoint running 0x121E", e)
		}
	}
	cart.Deliver(guidname.MessagePayloadDestination, &runtime.Params{ByID: map[int]expr.Value{0x45E: float64(2), 0x4FF: false, 0x55F: float64(0),
		0x562: float64(0), 0x564: true, 0x4FE: float64(2)}}, cart.Entity())
	for i := 0; i < 62*3; i++ {
		a.step()
	}
	t.Logf("after the 0x91A: #12648 %v, #7879 %v, cart at %.2f", cart.Var(12648), cart.Var(7879), cart.Distance())
	if d := cart.Distance(); math.Abs(float64(d)-checkpoint) > 0.05 {
		t.Errorf("after the restart at phase 2 the cart stands at %.2f, want its checkpoint %.2f (n103 m_initialDestination #12648)", d, checkpoint)
	}
	answered := func(e uint32) bool {
		slot := a.m.objects.Runner(e).Instance(0x121E).FindVar(expr.InstanceScope, 40, false)
		if slot == nil {
			return false
		}
		v, _ := slot.Value().(expr.Entity)
		return v.ID == cart.Entity()
	}
	for i, e := range all {
		if want := i < len(at); answered(e) != want {
			t.Errorf("waypoint %d (%08X) told by 0xB3A: %v, want %v (at or before the checkpoint)", i, e, answered(e), want)
		}
	}
}

// The 0x91A with #12549 (0x4FF) on makes 0x15F5 by the CreateEntity n117 (m_rotationYaw #8039, m_rotationPitch -#8040). CODE: the
// client's creation (from the state's begin: m_entityDef +0xe8, m_position +0xf8, m_scale +0x100,
// m_rotationYaw +0x108, m_out_entity +0x188; +0x110 m_rotationPitch is never passed) turns it m_rotationYaw RADIANS about up,
// (0, sin a/2, 0, cos a/2), though n236 fills #8039 in degrees (STUConfigVarGetParametricMoverInfo mode 3). Catches: the made entity taking the cart
// object's placed rotation instead (objectHost.SpawnEntity), as it did before.
func TestTheCartsRestartMarkTurnsByItsYawInRadians(t *testing.T) {
	t.Parallel()
	a, cart, _ := kingsRowAfterThePoint(t)
	cart.Deliver(guidname.MessagePayloadDestination, &runtime.Params{ByID: map[int]expr.Value{0x45E: float64(0), 0x4FF: true, 0x55F: float64(20),
		0x562: float64(0), 0x564: true, 0x4FE: float64(0)}}, cart.Entity())
	a.step()
	yaw := expr.Float(cart.Var(8039))
	rotation := cartRestartMark(t, a.m, cart).Rotation()
	// The made entity stores yaw within one turn.
	half := math.Remainder(yaw, 2*math.Pi) / 2
	want := [4]float64{0, math.Sin(half), 0, math.Cos(half)}
	t.Logf("#8039 %v #8040 %v; 0x15F5 rotation %v, want %v", cart.Var(8039), cart.Var(8040), rotation, want)
	for i, value := range rotation {
		if math.Abs(float64(value)-want[i]) > 1e-6 {
			t.Fatalf("0x15F5 rotation %v, want %v (#8039 = %v taken as radians about up, no pitch)", rotation, want, yaw)
		}
	}
}

func cartRestartMark(t *testing.T, m *Match, cart *mapobjs.Runner) *entities.Entity {
	t.Helper()
	id := expr.ToEntity(cart.Var(7977)) // 0x1225 n117 m_out_entity
	if m.made == nil {
		t.Fatal("the cart made no authored entities after 0x91A")
	}
	mark := m.made.Get(id)
	if mark == nil || mark.Definition != guidname.EntityCartEffect || mark.Maker != cart.Entity() {
		t.Fatalf("1225 n117 #7977 = %08X, want the cart's live 0x15F5", id)
	}
	if comp := mark.Component(); comp == nil || comp.Running(0xC4F) == nil {
		t.Fatalf("0x15F5 %08X has no running effect graph 0xC4F", id)
	}
	return mark
}
