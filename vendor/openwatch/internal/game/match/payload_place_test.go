// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The cart's graph 0x1225 asks for its own place and turn (STUConfigVarGetEntityPosition, STUConfigVarGetEntityYaw, STUConfigVarGetEntityPitch, STUConfigVarGetEntityFacingVector of
// GetOwner STUConfigVarGetOwner): n119/n129/n251 hold its position in #8041, n120/n128 its yaw in #8039, n121/n127 its pitch in
// #8040, the CreateEntity n117 makes entity 0x15F5 (graph 0xC4F: effect 0x1A4C on itself) at #8041, and n286 sends 0xC49
// its position + 1.5 up and its facing. A map object's world answered the yaw and pitch of a body alone (the cart's: null),
// its facing by the placed rotation, not the route's frame the client gives it (match solid.tilted, MEASURED s68), and the
// spawner read m_position as an entity alone, so 0x15F5 stood at the world's origin.
func TestTheCartAnswersItsOwnPlaceAndTurn(t *testing.T) {
	t.Parallel()
	a, cart, stand := kingsRowAfterThePoint(t)
	for i := 0; i < 62*20 && cart.Distance() < 12; i++ {
		pos, _, _ := cart.Pose()
		stand(pos, 3)
		a.step()
	}
	inst := cart.Instance(0x1225)
	if inst == nil {
		t.Fatal("the cart runs no 0x1225")
	}
	ask := func(class string) expr.Value {
		return inst.Evaluate(data.Object{"$": class, "m_entity": data.Object{"$": "STUConfigVarGetOwner"}}, nil)
	}
	pos, tangent, _ := cart.Pose()
	wantYaw := math.Atan2(float64(tangent[0]), float64(tangent[2])) * 180 / math.Pi
	// the client's asin polynomial (clientmath.AsinPoly), not asin: about 0.87 of the angle near level
	wantPitch := float64(clientmath.AsinPoly(tangent[1])) * float64(float32(57.29578))
	t.Logf("cart at %.2f: %v, tangent %v (yaw %.3f, pitch %.3f); #8039 %v #8040 %v #8041 %v", cart.Distance(), pos, tangent,
		wantYaw, wantPitch, cart.Var(8039), cart.Var(8040), cart.Var(8041))
	if at, ok := ask("STUConfigVarGetEntityPosition").(expr.Vec3); !ok || math.Abs(at.X-pos[0])+math.Abs(at.Y-pos[1])+math.Abs(at.Z-pos[2]) > 1e-3 {
		t.Errorf("STUConfigVarGetEntityPosition of the cart = %v, want %v", ask("STUConfigVarGetEntityPosition"), pos)
	}
	if yaw, ok := ask("STUConfigVarGetEntityYaw").(float64); !ok || math.Abs(yaw-wantYaw) > 0.01 {
		t.Errorf("STUConfigVarGetEntityYaw of the cart = %v, want %.3f (its route's heading)", ask("STUConfigVarGetEntityYaw"), wantYaw)
	}
	if pitch, ok := ask("STUConfigVarGetEntityPitch").(float64); !ok || math.Abs(pitch-wantPitch) > 0.01 {
		t.Errorf("STUConfigVarGetEntityPitch of the cart = %v, want %.3f (its route's climb)", ask("STUConfigVarGetEntityPitch"), wantPitch)
	}
	if f, ok := ask("STUConfigVarGetEntityFacingVector").(expr.Vec3); !ok || math.Abs(f.X-float64(tangent[0]))+math.Abs(f.Y-float64(tangent[1]))+math.Abs(f.Z-float64(tangent[2])) > 1e-3 {
		t.Errorf("STUConfigVarGetEntityFacingVector of the cart = %v, want its tangent %v", ask("STUConfigVarGetEntityFacingVector"), tangent)
	}
	// the mode's 0x91A (1225 n108: #12549 <- 0x4FF, #7879 <- 0x55F the distance into phase #12527 <- 0x4FE, #13232 <- 0x564) runs
	// n241 (false) -> n231 -> n223 -> n232 -> n130 (#7879 = (#7879 + the phase's start) / the length) -> n236 (STUConfigVarGetParametricMoverInfo modes 2,
	// 3, 4 at that fraction into #8041, #8039, #8040) -> n103 RestartParametricMovers -> n122 (#12549) -> the CreateEntity n117 at #8041
	const into = 20
	cart.Deliver(guidname.MessagePayloadDestination, &runtime.Params{ByID: map[int]expr.Value{0x45E: float64(0), 0x4FF: true, 0x55F: float64(into),
		0x562: float64(0), 0x564: true, 0x4FE: float64(0)}}, cart.Entity())
	a.step()
	t.Logf("after the 0x91A: #7879 %v #8039 %v #8040 %v #8041 %v, cart at %.2f", cart.Var(7879), cart.Var(8039), cart.Var(8040),
		cart.Var(8041), cart.Distance())
	mark := cartRestartMark(t, a.m, cart)
	made := 0
	for _, e := range a.m.made.Entities() {
		if e.Definition == guidname.EntityCartEffect && e.Maker == cart.Entity() {
			made++
		}
	}
	if made != 1 {
		t.Fatalf("the 0x91A made %d 0x15F5 (1225 n117), want 1", made)
	}
	place := mark.Position
	at, _ := cart.Var(8041).(expr.Vec3)
	cart.JumpRoute(into)
	a.step()
	want, _, _ := cart.Pose()
	t.Logf("0x15F5 at %v; #8041 %v; the cart at %.2f stands at %v", place, at, cart.Distance(), want)
	if math.Abs(place.X-at.X)+math.Abs(place.Y-at.Y)+math.Abs(place.Z-at.Z) > 1e-3 {
		t.Errorf("0x15F5 made at %v, not at #8041 %v (m_position read as an entity)", place, at)
	}
	if math.Abs(place.X-want[0])+math.Abs(place.Y-want[1])+math.Abs(place.Z-want[2]) > 0.05 {
		t.Errorf("0x15F5 made at %v, want the route's place %v at %d (STUConfigVarGetParametricMoverInfo mode 2 at #7879 = %v)", place, want, into, cart.Var(7879))
	}
}
