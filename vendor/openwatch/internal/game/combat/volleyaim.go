// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A volley's launch object (m_projectileLaunch) may name the shot's own origin and direction, which the client's Volley_shoot
// takes in place of the shooter's aim record (CODE, read in the 1.74 client, after commit c6a7e5c6,
// combat/volleyaim.go):
// - the direction, m_overrideAimDir at +0x20 of the launch object (the volley config's +0x1D0): evaluates it as a vector and
// normalises it; a vector of no length gives the "unset" sentinel and the aim stays;
// - the origin, m_overrideLaunchPosOffset at +0x28: evaluates it as a vector, and turns it into the world in the shooter's
// frame.
//
// MEASURED (graph cache d31): 17 of the install's 106 volleys name a direction, 2 of them an origin too (the Biotic Field's
// canister 0x0257 n4, (0.2, 1, 0.3) along its facing and down, and 0x0CF5 n29). Without these the server threw the canister from
// the eye along the view and opened the field 6.7 m ahead of where the client's opened (the live session of 2026-10-14 18:55,
// command frame 5789, read by that commit).

// ownDirection is the volley's own direction, normalised; false when it names none or it gives no vector of length.
func ownDirection(state *runtime.State) (Vec, bool) {
	v, ok := launchVector(state, stuname.M_overrideAimDir)
	if !ok {
		return Vec{}, false
	}
	n2 := v[0]*v[0] + v[1]*v[1] + v[2]*v[2]
	if n2 < tiny { // 's test: a squared length under this is unset
		return Vec{}, false
	}
	n := math.Sqrt(n2)
	return Vec{v[0] / n, v[1] / n, v[2] / n}, true
}

// SeenEvaluator is a shooter whose world can answer the other entities' places as its client drew them at a view tick while f
// runs (the match's Player: searchWorld.Facts shifts each by Combat.SeenShift). The client evaluates a volley's launch fields
// on its own world, whose other entities stand where it drew them (interpolated, the view delay behind), not where the server
// has them now: the Tactical Visor's direction (0x0254 n25 m_overrideAimDir, normalize(hard point 1 of GunTargets[0] - the eye))
// aims at the target as drawn. Evaluated on the server's present places, a strafing Visor bot of the Tutorial (4.3 m/s) stood
// 0.9 m off the line at a 200 ms view delay and the rewound hit test (seen) missed it: the live run of 2026-11-03 (Boi,
// remote) fired the Visor twice for 5 s each and killed one bot.
type SeenEvaluator interface {
	EvaluateAsSeen(viewTick float64, f func())
}

// asSeen runs f with the shooter's world answering places as its client drew them at viewTick (SeenEvaluator), else as they are.
func asSeen(p Combatant, viewTick float64, f func()) {
	if s, ok := p.(SeenEvaluator); ok {
		s.EvaluateAsSeen(viewTick, f)
		return
	}
	f()
}

// SeenShift is how far the entity stood at viewTick, as the hit test rewinds it (seen), from where it stands now (its newest
// kept place); false for an entity with no kept places (not a target).
func (c *Combat) SeenShift(viewer Combatant, entity uint32, viewTick float64) (Vec, bool) {
	history := c.history[entity]
	if len(history) == 0 {
		return Vec{}, false
	}
	now := history[len(history)-1].feet
	t := c.holderTarget(entity) // with its script, whose rewind floor holds the view (#764)
	t.Feet = now
	then := c.seenBy(viewer, t, viewTick).Feet
	return Vec{then[0] - now[0], then[1] - now[1], then[2] - now[2]}, true
}

// BodyAt is the entity's body as the hit test keeps it at viewTick for the viewer (seenBy; nil: none), its newest kept one past the
// end of them; false for an entity with no kept places (not a target).
func (c *Combat) BodyAt(viewer Combatant, entity uint32, viewTick float64) (Target, bool) {
	if len(c.history[entity]) == 0 {
		return Target{}, false
	}
	return c.seenBy(viewer, c.holderTarget(entity), viewTick), true
}

// ownOrigin is where the volley's own origin is in the world for a shooter at feet facing yaw (the mover's units); false when
// the volley names none. HYPOTHESIS: the shooter's transform is
// the upright body turned by the view's yaw at the feet, x its left (cos yaw, 0, -sin yaw), y the world's up, z its facing;
// refuted by a live field opening off the owner's canister by the offset's mirror or its height.
func ownOrigin(state *runtime.State, feet Vec, yaw int) (Vec, bool) {
	o, ok := launchVector(state, stuname.M_overrideLaunchPosOffset)
	if !ok {
		return Vec{}, false
	}
	y := float64(yaw) * 2 * math.Pi / 65536
	s, c := math.Sin(y), math.Cos(y)
	return Vec{feet[0] + o[0]*c + o[2]*s, feet[1] + o[1], feet[2] - o[0]*s + o[2]*c}, true
}

// launchVector evaluates a vector field of the volley's launch object; false when the field is absent or does not evaluate to a
// vector (the server cannot answer it: as the client's sentinel, the default stays).
func launchVector(state *runtime.State, name string) (Vec, bool) {
	launch, _ := state.Node.Field(stuname.M_projectileLaunch).(data.Object)
	if launch == nil || launch[name] == nil {
		return Vec{}, false
	}
	v, ok := state.Evaluate(launch[name], false).(expr.Vec3)
	if !ok {
		return Vec{}, false
	}
	return Vec{v.X, v.Y, v.Z}, true
}
