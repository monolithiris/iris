// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The tests of the cast states and the RayCast action after commits d938bc6c (physics_test.go),
// 7d778b76 (raycast_poll_test.go) and 3cc08e1c (motion_held_test.go).

// castWorld records the casts it is asked and answers each with answer; every entity stands at (1, 0, 2), and the eye of
// the entity eyeOf names is (1, 2.5, 3). Until ready is set it casts nothing (Ran false).
type castWorld struct {
	runtime.BaseWorld
	rays   []nodes.RayQuery
	answer nodes.RayResult
	late   bool // casts nothing until ready
	ready  bool
	eyeOf  uint32
	casts  [][2]expr.Vec3 // the RayCast action's casts (World.Cast): origin and direction
}

func (w *castWorld) CastRay(q nodes.RayQuery) nodes.RayResult {
	if w.late && !w.ready {
		return nodes.RayResult{}
	}
	w.rays = append(w.rays, q)
	return w.answer
}

func (w *castWorld) Position(entity uint32) expr.Vec3 { return expr.Vec3{X: 1, Y: 0, Z: 2} }

func (w *castWorld) EyePosition(entity uint32) (expr.Vec3, bool) {
	if entity != w.eyeOf {
		return expr.Vec3{}, false
	}
	return expr.Vec3{X: 1, Y: 2.5, Z: 3}, true
}

func (w *castWorld) Cast(origin, direction expr.Vec3, length float64, filter uint64) (expr.Vec3, expr.Vec3, bool) {
	w.casts = append(w.casts, [2]expr.Vec3{origin, direction})
	return expr.Vec3{X: 1, Y: 1, Z: -1.8}, expr.Vec3{Y: 1}, true
}

// castRig is a component of victim's over the world whose graph 1 has the one state node given; no frame is run.
func castRig(t *testing.T, w runtime.World, stateNodeJSON string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	return componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{0}, nil, stateNodeJSON)), nil)
}

func trackRayFields(extra string) string {
	target := fmt.Sprintf(`{"$": "STUStatescriptTrackRayTargetSingle", "m_out_Entity": %s, "m_out_Hit": %s, "m_out_Norm": %s, "m_out_VisualPos": %s}`,
		dynamicVar(20), dynamicVar(21), dynamicVar(22), dynamicVar(23))
	form := fmt.Sprintf(`{"$": "STUStatescriptTrackRayLaunchInDirection", "m_direction": %s, "m_distance": %s}`, vec3Cfg(0, -1, 0), floatVar(1.5))
	return fmt.Sprintf(`, "m_sourceOffset": %s, "m_launch": %s, "m_target": %s%s`, vec3Cfg(0, 10, 0), form, target, extra)
}

// Catches: a TrackRay that casts nothing (no class registered), casts only once, or writes a miss as a hit.
func TestATrackRayWritesWhatItsCastMetAndWritesAgainOnlyWhenItChanges(t *testing.T) {
	t.Parallel()
	w := &castWorld{answer: nodes.RayResult{Ran: true, Hit: true, Entity: 0x80000999,
		Point: expr.Vec3{X: 0, Y: 8.5, Z: 0}, Normal: expr.Vec3{X: 0, Y: 1, Z: 0}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTrackRay", trackRayFields(`, "m_collisionExpandDist": `+floatVar(0.2))))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if len(w.rays) != 1 {
		t.Fatalf("%d casts at the begin, want 1", len(w.rays))
	}
	q := w.rays[0]
	if q.Origin != (expr.Vec3{Y: 10}) || q.End != (expr.Vec3{Y: 8.5}) || q.Radius != float64(float32(0.2)) || q.Caster != victim {
		t.Errorf("the query %+v", q)
	}
	if len(q.Ignore) != 1 || q.Ignore[0] != victim {
		t.Errorf("the cast goes through the state's own entity: %v", q.Ignore)
	}
	if got := varOf(inst, 20); !expr.Same(got, expr.Entity{ID: 0x80000999}) {
		t.Errorf("hit entity %v", got)
	}
	if got := varOf(inst, 21); got != true {
		t.Errorf("hit flag %v", got)
	}
	if got := varOf(inst, 23); !expr.Same(got, expr.Vec3{Y: 8.5}) {
		t.Errorf("point %v", got)
	}
	asked := len(w.rays)
	c.RunFrame(1, nil)
	if len(w.rays) <= asked {
		t.Fatalf("no cast in the next update")
	}
	// A miss gives the cast's end as its point and the unit vector from the end back to the start as its normal.
	w.answer = nodes.RayResult{Ran: true}
	c.RunFrame(2, nil)
	if got := varOf(inst, 21); got != false {
		t.Errorf("hit flag after a miss %v", got)
	}
	if got := varOf(inst, 20); !expr.Same(got, expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("hit entity after a miss %v", got)
	}
	if got := varOf(inst, 23); !expr.Same(got, expr.Vec3{Y: 8.5}) {
		t.Errorf("point after a miss %v", got)
	}
	if got := varOf(inst, 22); !expr.Same(got, expr.Vec3{Y: 1}) {
		t.Errorf("normal after a miss %v, want (0, 1, 0)", got)
	}
}

// Catches: a TrackRay's start entity, end entity or ignore list not read.
func TestATrackRayStartsAtAnEntityAndEndsAtAnotherAndIgnoresWhatItIsToldTo(t *testing.T) {
	t.Parallel()
	end := fmt.Sprintf(`{"$": "STUStatescriptTrackRayLaunchTowardPosition", "m_entity": %s, "m_offset": %s, "m_excludeTargetEntityFromRaycast": 1}`, dynamicVar(30), vec3Cfg(0, 0.5, 0))
	fields := fmt.Sprintf(`, "m_sourceEntity": {"$": "STUConfigVarGetOwner"}, "m_sourceOffset": %s, "m_launch": %s, "m_ignoreEntities": [%s]`,
		vec3Cfg(0, 1, 0), end, dynamicVar(31))
	w := &castWorld{answer: nodes.RayResult{Ran: true}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTrackRay", fields))
	c.RunFrame(0, nil)
	writeVar(inst, 30, expr.Entity{ID: 0x80000700})
	writeVar(inst, 31, expr.Entity{ID: 0x80000701})
	inst.State(0).Begin(0)
	if len(w.rays) != 1 {
		t.Fatalf("%d casts", len(w.rays))
	}
	q := w.rays[0]
	if q.Origin != (expr.Vec3{X: 1, Y: 1, Z: 2}) || q.End != (expr.Vec3{X: 1, Y: 0.5, Z: 2}) {
		t.Errorf("start %+v end %+v, want each entity's (1, 0, 2) plus its offset", q.Origin, q.End)
	}
	want := map[uint32]bool{0x80000700: true, 0x80000701: true, victim: true}
	if len(q.Ignore) != 3 || !want[q.Ignore[0]] || !want[q.Ignore[1]] || !want[q.Ignore[2]] {
		t.Errorf("ignored %v, want the end entity (its flag is set), the listed one and the caster", q.Ignore)
	}
}

// Catches: m_forceIncludeEntities read as entities the ray goes through: the client's cast puts them in
// the query's second list, and Moira's Biotic Grasp ray (0xF76 n69) meets its target there.
func TestATrackRayForceIncludesItsListedEntities(t *testing.T) {
	t.Parallel()
	w := &castWorld{answer: nodes.RayResult{Ran: true}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTrackRay", trackRayFields(`, "m_forceIncludeEntities": `+dynamicVar(31))))
	c.RunFrame(0, nil)
	writeVar(inst, 31, expr.Entity{ID: 0x80000701})
	inst.State(0).Begin(0)
	if len(w.rays) != 1 {
		t.Fatalf("%d casts", len(w.rays))
	}
	q := w.rays[0]
	if len(q.Include) != 1 || q.Include[0] != 0x80000701 || len(q.Ignore) != 1 || q.Ignore[0] != victim {
		t.Errorf("included %v ignored %v, want the listed entity included and only the caster ignored", q.Include, q.Ignore)
	}
}

// Catches: a TrackRay whose end bakes its last update's cast: the getter the bake reads slots 0, 1, 3 and 4 through
// casts again when the cast is of an older frame.
func TestATrackRayEndingBeforeItsFramesCastCastsAgain(t *testing.T) {
	t.Parallel()
	target := fmt.Sprintf(`{"$": "STUStatescriptTrackRayTargetSingle", "m_out_Pos": %s}`, dynamicVar(24))
	form := fmt.Sprintf(`{"$": "STUStatescriptTrackRayLaunchInDirection", "m_direction": %s, "m_distance": %s}`, vec3Cfg(0, -1, 0), floatVar(1.5))
	fields := fmt.Sprintf(`, "m_sourceOffset": %s, "m_launch": %s, "m_target": %s`, vec3Cfg(0, 10, 0), form, target)
	w := &castWorld{answer: nodes.RayResult{Ran: true, Hit: true, Point: expr.Vec3{Y: 9}, Normal: expr.Vec3{Y: 1}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTrackRay", fields))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	w.answer.Point = expr.Vec3{Y: 8.75}
	asked := len(w.rays)
	inst.State(0).End(false) // in the cast's own frame: the bake is that cast
	if len(w.rays) != asked || !expr.Same(varOf(inst, 24), expr.Vec3{Y: 9}) {
		t.Errorf("an end in the cast's frame cast %d more and baked %v, want none and (0, 9, 0)", len(w.rays)-asked, varOf(inst, 24))
	}
	inst.State(0).Begin(0)
	c.RunFrame(2, nil)
	w.answer.Point = expr.Vec3{Y: 8.5}
	c.Frame = 3 // the next frame, before its update
	inst.State(0).End(false)
	if got := varOf(inst, 24); !expr.Same(got, expr.Vec3{Y: 8.5}) {
		t.Errorf("baked %v, want the end's own cast (0, 8.5, 0)", got)
	}
}

// Catches: a cast state that writes something in a world that casts nothing, or ends there.
func TestATrackRayInAWorldThatCastsNothingStaysAPlainState(t *testing.T) {
	t.Parallel()
	c, inst := castRig(t, &runtime.BaseWorld{}, node(0, 0, "STUStatescriptStateTrackRay", trackRayFields("")))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !inst.State(0).Active || varOf(inst, 21) != nil || varOf(inst, 20) != nil {
		t.Errorf("the state is %v and wrote %v %v", inst.State(0).Active, varOf(inst, 20), varOf(inst, 21))
	}
}

// Catches: a RayCast state that casts nothing, casts in its begin (only zeroes the outputs and puts the state on the
// update list: the first cast is its first update), or does not write a later miss.
func TestARayCastStateCastsAlongItsDirectionAndWritesItsOutputs(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, "m_startPosWS": %s, "m_dirWS": %s, "m_castLength": %s, "m_type": 0,
		"m_out_hitSomething": %s, "m_out_hitEntity": %s, "m_out_hitPointWS": %s, "m_out_hitNormal": %s`,
		vec3Cfg(1, 2, 3), vec3Cfg(0, 0, 1), floatVar(4), dynamicVar(40), dynamicVar(41), dynamicVar(42), dynamicVar(43))
	w := &castWorld{answer: nodes.RayResult{Ran: true, Hit: true, Point: expr.Vec3{X: 1, Y: 2, Z: 7}, Normal: expr.Vec3{Z: -1}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateRaycast", fields))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if len(w.rays) != 0 || varOf(inst, 40) != false {
		t.Fatalf("the begin cast: %+v, hit %v", w.rays, varOf(inst, 40))
	}
	c.RunFrame(1, nil)
	if len(w.rays) != 1 || w.rays[0].End != (expr.Vec3{X: 1, Y: 2, Z: 7}) {
		t.Fatalf("casts %+v", w.rays)
	}
	if varOf(inst, 40) != true || !expr.Same(varOf(inst, 42), expr.Vec3{X: 1, Y: 2, Z: 7}) || !expr.Same(varOf(inst, 43), expr.Vec3{Z: -1}) {
		t.Errorf("outputs %v %v %v", varOf(inst, 40), varOf(inst, 42), varOf(inst, 43))
	}
	if !expr.Same(varOf(inst, 41), expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("the entity of a cast that met the map %v", varOf(inst, 41))
	}
	w.answer = nodes.RayResult{Ran: true}
	c.RunFrame(2, nil)
	if varOf(inst, 40) != false {
		t.Errorf("hit after a miss %v", varOf(inst, 40))
	}
}

// Catches: a RayCast that casts along its direction as given. The client's cast makes m_dirWS a unit vector first
// , so a direction of length 2 reaches m_castLength, not twice it; the action uses the same cast.
func TestARayCastCastsAlongItsDirectionMadeAUnitVector(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, "m_startPosWS": %s, "m_dirWS": %s, "m_castLength": %s, "m_type": 0`,
		vec3Cfg(1, 2, 3), vec3Cfg(0, 0, 2), floatVar(4))
	w := &castWorld{answer: nodes.RayResult{Ran: true}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateRaycast", fields))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if len(w.rays) != 1 || w.rays[0].End != (expr.Vec3{X: 1, Y: 2, Z: 7}) {
		t.Fatalf("the state casts %+v, want an end at (1, 2, 7)", w.rays)
	}

	w = &castWorld{answer: nodes.RayResult{Ran: true}}
	entryThen(t, w, actionNode(1, "STUStatescriptActionSingleRaycast", `, "m_startPosWS": `+vec3Cfg(1, 2, 3)+`, "m_dirWS": `+
		vec3Cfg(0, -3, 0)+`, "m_castLength": `+floatVar(4)), nil)
	if len(w.rays) != 1 || w.rays[0].End != (expr.Vec3{X: 1, Y: -2, Z: 3}) {
		t.Fatalf("the action casts %+v, want an end at (1, -2, 3)", w.rays)
	}
}

// Catches: a RayCast state begun before its world can cast (a body at its spawn has no place yet) left alone for good, so a
// ground probe begun at the spawn (0xB27 n17) never wrote a result.
func TestARayCastStateBegunBeforeItsWorldCanCastCastsAtTheFirstUpdateThatCan(t *testing.T) {
	t.Parallel()
	w := &castWorld{late: true, answer: nodes.RayResult{Ran: true, Hit: true}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateRaycast", `, "m_startPosWS": `+vec3Cfg(0, 1, 0)+`, "m_dirWS": `+
		vec3Cfg(0, -1, 0)+`, "m_castLength": `+floatVar(3)+`, "m_out_hitSomething": `+dynamicVar(12)))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if got := varOf(inst, 12); got != nil && expr.Truthy(got) {
		t.Fatalf("the result before the world could cast: %v", got)
	}
	w.ready = true
	for frame := 1; frame <= 3; frame++ {
		c.RunFrame(frame, nil)
	}
	if got := varOf(inst, 12); got == nil || !expr.Truthy(got) {
		t.Fatalf("the result after the world could cast: %v, want true", got)
	}
}

// Catches: a RayCast action whose start is "the eye of this entity" (an entity value with its eye flag) not cast from that eye:
// read only as a vector it never cast, and the dash's destination (0x1DB n8) was the end of its range under the floor.
func TestARayCastActionStartedAtAnEyeCastsFromTheEye(t *testing.T) {
	t.Parallel()
	w := &castWorld{eyeOf: 1}
	entryThen(t, w, actionNode(1, "STUStatescriptActionSingleRaycast", `, "m_startPosWS": `+dynamicVar(431)+`, "m_dirWS": `+vec3Cfg(0, 0, -1)+
		`, "m_castLength": `+floatVar(15)), []runtime.VarValue{{Scope: expr.InstanceScope, ID: 431, Value: expr.Entity{ID: 1, Eye: true}}})
	if len(w.casts) != 1 || w.casts[0][0] != (expr.Vec3{X: 1, Y: 2.5, Z: 3}) {
		t.Fatalf("casts %v, want one from the eye (1, 2.5, 3)", w.casts)
	}
}

// Catches: a RayCast action that misses leaving m_out_HitEntity unwritten: the client writes the null entity on a miss too
// , so its record held a null handle against the server's unset variable (Roadhog 0x1C8 n100 #3094).
func TestARayCastActionThatMissesWritesTheNullEntity(t *testing.T) {
	t.Parallel()
	w := &aimDashWorld{}
	inst := entryThen(t, w, actionNode(1, "STUStatescriptActionSingleRaycast", `, "m_startPosWS": `+vec3Cfg(0, 1, 0)+`, "m_dirWS": `+vec3Cfg(0, 0, 1)+
		`, "m_castLength": `+floatVar(2.75)+`, "m_out_hitSomething": `+dynamicVar(2413)+`, "m_out_hitEntity": `+dynamicVar(3094)), nil)
	if len(w.rays) != 1 {
		t.Fatalf("casts %d, want 1", len(w.rays))
	}
	if got := varOf(inst, 2413); got != false {
		t.Errorf("HitSomething %v, want false", got)
	}
	if got, ok := varOf(inst, 3094).(expr.Entity); !ok || got.ID != expr.InvalidEntity {
		t.Errorf("HitEntity %#v, want the null entity", varOf(inst, 3094))
	}
}

// aimDashWorld is an aiming body at (0, 0, 0) with its eye 1.5 m up looking along +z over a floor at y = 0: an aim ray meets
// nothing, a ray down meets the floor.
type aimDashWorld struct {
	runtime.BaseWorld
	rays []nodes.RayQuery
}

func (w *aimDashWorld) Aim(entity uint32) (expr.Vec3, expr.Vec3, bool) {
	return expr.Vec3{Y: 1.5}, expr.Vec3{Z: 1}, true
}

func (w *aimDashWorld) CastRay(q nodes.RayQuery) nodes.RayResult {
	w.rays = append(w.rays, q)
	if q.End.Y < q.Origin.Y && q.End.Y <= 0 {
		return nodes.RayResult{Ran: true, Hit: true, Point: expr.Vec3{X: q.Origin.X, Z: q.Origin.Z}, Normal: expr.Vec3{Y: 1}}
	}
	return nodes.RayResult{Ran: true}
}

// Catches: the aimed dash's aim (the STUStatescriptStateFindGround that names m_out_serverFoundValidPos and m_continuousOnServer, 0xB27 n15) not finding its point at its
// begin: the end of the reach along the view, dropped onto the floor by m_walkbackDelta, written to m_out_serverValidatedPos and its bound point,
// valid; its two flags stay false while no ability of the graph runs.
func TestTheAimedDashFindsItsPointAtTheReachDroppedOntoTheFloor(t *testing.T) {
	t.Parallel()
	const place, point, valid, found, active = 431, 432, 983, 1627, 1321
	w := &aimDashWorld{}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateFindGround", `, "m_searchDistMax": `+floatVar(15)+`, "m_walkbackDelta": `+floatVar(3)+
		`, "m_out_serverValidatedPos": `+dynamicVar(place)+`, "m_out_validatedPos": `+dynamicVar(point)+`, "m_out_foundValidPos": `+dynamicVar(valid)+
		`, "m_out_serverFoundValidPos": `+dynamicVar(found)+`, "m_continuousOnServer": `+dynamicVar(active)))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil) // the finder's first run is the late pass's, not the begin's
	want := expr.Vec3{Z: 15}
	if got := varOf(inst, point); !expr.Same(got, want) {
		t.Errorf("the bound point holds %v, want %v", got, want)
	}
	if got := varOf(inst, valid); got != true {
		t.Errorf("the bound validity holds %v, want true", got)
	}
	// before the press (#1321 unset) the hold tick does not search: neither the dive's point nor #1627 is written
	if varOf(inst, place) != nil || varOf(inst, found) != nil || varOf(inst, active) != nil {
		t.Errorf("before the press: m_out_serverValidatedPos %v, flags %v %v, want all unwritten", varOf(inst, place), varOf(inst, found),
			varOf(inst, active))
	}
	if len(w.rays) != 2 {
		t.Errorf("%d casts, want the aim's and the drop's", len(w.rays))
	}
	writeVar(inst, active, true) // the press (Stack n156)
	c.RunFrame(2, nil)
	if got := varOf(inst, place); !expr.Same(got, want) {
		t.Errorf("m_out_serverValidatedPos holds %v after the press, want the reach's end on the floor %v", got, want)
	}
	if varOf(inst, found) != true {
		t.Errorf("#1627 %v after the press, want true (the hold tick found the point)", varOf(inst, found))
	}
}

// yawCastWorld is a castWorld whose owner faces +x (yaw pi/2).
type yawCastWorld struct{ castWorld }

func (w *yawCastWorld) Yaw(entity uint32) (float64, bool) { return 1.5707963267948966, true }

// Detect contact: a line from the owner's frame, the hit flag m_out_HitEnvironment each cast, and
// no cast after a hit until the next begin.
func TestDetectContactCastsFromTheOwnersFrameAndStopsAfterAHit(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, "m_environmentRaycastStartPosWS": %s, "m_environmentRaycastDirWS": %s, "m_environmentRaycastDistance": %s, "m_out_HitEnvironment": %s`,
		vec3Cfg(0, 1, 0), vec3Cfg(0, 0, 1), floatVar(2), dynamicVar(40))
	w := &yawCastWorld{castWorld{answer: nodes.RayResult{Ran: true}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTargetEffect", fields))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if len(w.rays) != 1 {
		t.Fatalf("casts %+v", w.rays)
	}
	// the owner stands at (1, 0, 2) facing +x: start (1, 1, 2), end 2 m along +x
	q := w.rays[0]
	if !expr.Same(q.Origin, expr.Vec3{X: 1, Y: 1, Z: 2}) || !expr.Same(q.End, expr.Vec3{X: 3, Y: 1, Z: 2}) {
		t.Errorf("ray %+v -> %+v", q.Origin, q.End)
	}
	if varOf(inst, 40) != false {
		t.Errorf("a miss writes false: %v", varOf(inst, 40))
	}
	w.answer = nodes.RayResult{Ran: true, Hit: true}
	c.RunFrame(1, nil)
	if varOf(inst, 40) != true {
		t.Errorf("a hit writes true: %v", varOf(inst, 40))
	}
	casts := len(w.rays)
	w.answer = nodes.RayResult{Ran: true}
	c.RunFrame(2, nil)
	if len(w.rays) != casts || varOf(inst, 40) != true {
		t.Errorf("cast after the hit: %d casts, flag %v", len(w.rays)-casts, varOf(inst, 40))
	}
}

func TestDetectContactSkipsTheCastWhileItsContactListHoldsEntities(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, "m_environmentRaycastStartPosWS": %s, "m_environmentRaycastDirWS": %s, "m_environmentRaycastDistance": %s, "m_out_HitEnvironment": %s, "m_affectedEntities": %s`,
		vec3Cfg(0, 1, 0), vec3Cfg(0, 0, 1), floatVar(2), dynamicVar(40), dynamicVar(41))
	w := &yawCastWorld{castWorld{answer: nodes.RayResult{Ran: true, Hit: true}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTargetEffect", fields))
	c.RunFrame(0, nil)
	writeVar(inst, 41, expr.Entity{ID: 0x80000701})
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if len(w.rays) != 0 || varOf(inst, 40) == true {
		t.Fatalf("cast while the contact list holds an entity: %d casts, flag %v", len(w.rays), varOf(inst, 40))
	}
	// the list keeps what it gathered until the next begin, even when the variable lets it go
	writeVar(inst, 41, expr.Entity{})
	c.RunFrame(2, nil)
	if len(w.rays) != 0 {
		t.Fatalf("cast after the variable emptied: %d", len(w.rays))
	}
	// a new begin starts with an empty list: the cast runs
	inst.State(0).End(false)
	inst.State(0).Begin(3)
	if len(w.rays) != 1 || varOf(inst, 40) != true {
		t.Errorf("after a new begin: %d casts, flag %v", len(w.rays), varOf(inst, 40))
	}
}

// A Detect contact that names no length casts 1 m.
func TestDetectContactWithNoLengthCastsOneMetre(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, "m_environmentRaycastStartPosWS": %s, "m_environmentRaycastDirWS": %s, "m_out_HitEnvironment": %s`,
		vec3Cfg(0, 1, 0), vec3Cfg(0, 0, 1), dynamicVar(40))
	w := &yawCastWorld{castWorld{answer: nodes.RayResult{Ran: true}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTargetEffect", fields))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if len(w.rays) != 1 {
		t.Fatalf("casts %+v", w.rays)
	}
	if q := w.rays[0]; !expr.Same(q.End, expr.Vec3{X: 2, Y: 1, Z: 2}) {
		t.Errorf("ray %+v -> %+v, want 1 m along +x", q.Origin, q.End)
	}
}

// Catches: a TrackRay's point written to the variable's base while it is on (a frame's value then cuts the client's link and changes
// every update), or an end that bakes a stale cache: the client's bake reads slot 5 through the getter, which recasts at the end's
// millisecond, and the ray's end in the frame the cast's hit changed (Chain Hook, measured in the game; nodes.trackRay).
func TestATrackRayBindsItsPointAndBakesItAtItsEnd(t *testing.T) {
	t.Parallel()
	w := &castWorld{answer: nodes.RayResult{Ran: true, Hit: true, Point: expr.Vec3{Y: 8.5}, Normal: expr.Vec3{Y: 1}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTrackRay", trackRayFields("")))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	point := inst.FindVar(expr.InstanceScope, 23, true)
	if !expr.Same(point.Value(), expr.Vec3{Y: 8.5}) || point.Base() != nil {
		t.Fatalf("on: reads %v, base %v: want the cast's point over an untouched base", point.Value(), point.Base())
	}
	w.answer.Point = expr.Vec3{Y: 9}
	c.RunFrame(1, nil)
	if !expr.Same(point.Value(), expr.Vec3{Y: 9}) || point.Base() != nil {
		t.Fatalf("next update: reads %v, base %v", point.Value(), point.Base())
	}
	inst.State(0).End(false)
	if !expr.Same(point.Value(), expr.Vec3{Y: 9}) || !expr.Same(point.Base(), expr.Vec3{Y: 9}) || len(point.Links) != 0 {
		t.Errorf("ended: reads %v, base %v, %d links: want the end's recast baked and no link", point.Value(), point.Base(), len(point.Links))
	}
	w.answer = nodes.RayResult{Ran: true, Point: expr.Vec3{Y: 9.5}}
	inst.State(0).Begin(0)
	w.answer = nodes.RayResult{Ran: true, Hit: true, Point: expr.Vec3{Y: 9}}
	c.RunFrame(2, nil)
	inst.State(0).End(false)
	if !expr.Same(point.Base(), expr.Vec3{Y: 8.5}) { // the rig's ray ends at y 8.5
		t.Errorf("ended after a hit: base %v, want the ray's end", point.Base())
	}
}

// Catches: a RayCast state whose outputs stay after its end: the client's end drops the links with no bake.
func TestARayCastStateEndGivesItsVariablesBackToTheirBases(t *testing.T) {
	t.Parallel()
	w := &castWorld{answer: nodes.RayResult{Ran: true, Hit: true}}
	fields := `, "m_startPosWS": ` + vec3Cfg(0, 1, 0) + `, "m_dirWS": ` + vec3Cfg(0, -1, 0) + `, "m_castLength": ` + floatVar(2) + `, "m_out_hitSomething": ` + dynamicVar(20)
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateRaycast", fields))
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if got := varOf(inst, 20); got != true {
		t.Fatalf("on: reads %v, want true", got)
	}
	inst.State(0).End(false)
	hit := inst.FindVar(expr.InstanceScope, 20, true)
	if hit.Value() != nil || len(hit.Links) != 0 {
		t.Errorf("ended: reads %v, %d links: want its base (none) and no link", hit.Value(), len(hit.Links))
	}
}

// Catches: a TrackRay's end that bakes the begin's answer or the cache of an older read. A read refills the client's cache
// and the end's bake is such a read at its own millisecond, so the bake is the
// cast then: Chain Hook's miss reels back from where the hook was, not from 0.5 m out (s163), and a caught hook bakes the
// head of its last frame (live 20261114-113044). A read in the frame the cache was filled leaves it.
func TestATrackRayBakesThePointItsLastReadGot(t *testing.T) {
	t.Parallel()
	w := &castWorld{answer: nodes.RayResult{Ran: true, Hit: true, Point: expr.Vec3{Y: 8.5}, Normal: expr.Vec3{Y: 1}}}
	c, inst := castRig(t, w, node(0, 0, "STUStatescriptStateTrackRay", trackRayFields(`, "m_reader": `+dynamicVar(23))))
	c.RunFrame(0, nil)
	st := inst.State(0)
	st.Begin(0)
	reader := st.Node.Field("m_reader")
	point := inst.FindVar(expr.InstanceScope, 23, true)
	w.answer.Point = expr.Vec3{Y: 9}
	c.RunFrame(1, nil)
	if got := inst.Evaluate(reader, nil); !expr.Same(got, expr.Vec3{Y: 9}) {
		t.Fatalf("read %v, want the update's point", got)
	}
	w.answer.Point = expr.Vec3{Y: 9.25}
	c.RunFrame(2, nil)
	st.End(false)
	if !expr.Same(point.Base(), expr.Vec3{Y: 9.25}) {
		t.Errorf("ended: base %v, want the end's recast (9.25), not the last read's 9", point.Base())
	}
}
