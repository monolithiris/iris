// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

func registerPlacementAim(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &placementAim{Base: runtime.Base{State: s}} }, aimClass)
}

const (
	aimClass = "STUStatescriptStateFindGround"
	// The input the ability confirms its aim by, and the server's two output plugs, one per verdict.
	aimConfirm  = "m_serverCheckPosition"
	aimFound    = "m_onServerValidationSucceeded"
	aimNotFound = "m_onServerValidationFailed"
	// aimPlacePoint is an output of the server's: the point the commit uses.
	aimPlacePoint = "m_out_serverValidatedPos"
)

// aimOutputs are the fields the client's begin binds to the state's outputs, in its slot order (0x8E8770: the node record's
// +0x198, +0x1A0 and +0x1C0, read at 0x8E88B3, 0x8E88DB and 0x8E890B): the aimed point, whether there is one, and how fast
// the point moves (the float at state +0x360, 0x8E88FD, which the update 0x8E8B40 sets at 0x8E8DD4 and the end 0x8E8950
// writes at 0x8E8983). df3: the client's own field registration (0x150E3AB..0x150E5D1: r8d = hash, [rsp+0x20] = offset)
// puts m_out_serverValidatedPos at +0x1A8, m_out_serverValidatedPosPS at +0x1B0, m_out_serverFoundValidPos at +0x1B8, m_out_posChangeSpeed at +0x1C0 and m_out_surfaceEntity at +0x1C8, so
// the third output is m_out_posChangeSpeed (#1002 in all seven nodes), not m_out_surfaceEntity (#1883): no function of the class (vtable
// 0x261E920) reads +0x1C8. The fourth entry is the server's carrier (below), which the client does not bind.
//
// The carrier, after LeSqueed's vm-casc-parser commit 58b6b68a (nodes/placement.go). MEASURED there over the install:
// m_out_surfaceEntity's variable (#1883) is read as an entity by all its uses, the made entity's parent (0xF2 n74's CreateEntity
// m_parentEntity; 0x622 n124..n136's m_basedEntity), a MoveTo's m_destinationEntity (0xB27 n18) and the frame STUConfigVarGetWorldSpacePosition turns the
// point m_out_serverValidatedPos's variable by (0xF2 n75 `#1883 ? STUConfigVarGetWorldSpacePosition(#1883, #985) : #985`, 0x622 n27..n32 and n69, 0x156B n15 and
// n81, 0x1571 n3, 0x1902 n50, 0x1E41 n67); the graphs that clear it write the integer 0 (0x622 n94, 0x156B n35, 0x1902 n24).
// So the server's class gives the entity the floor is on there from the confirm, and writes the point in that entity's space
// (expr.Frame.ToLocal, the inverse of STUConfigVarGetWorldSpacePosition, CODE 0xCEB190) to m_out_serverValidatedPos, which the commit turns back into the world
// where the entity is then: the teleport's marker is made there as the entity's child (0xF2 n74) and rides it through the
// wind-up (MEASURED, Session R match 17BF: with the point frozen at confirm, the body fell off 0x80000081).
// A world point clears any previous carrier so it cannot be transformed again (Lijiang 33BD). An unset or zero value
// keeps its type. m_out_validatedPos keeps the world point (the client's slot 0), but where both
// points are one variable, which the server's has from the confirm on (handOver).
// HYPOTHESIS: the carrier is the object that carries a body standing on the shape (contacts.StaticShape.Owner), the client's
// 0xCA5550 entity path not read.
var aimOutputs = [4]string{"m_out_validatedPos", "m_out_foundValidPos", "m_out_posChangeSpeed", "m_out_surfaceEntity"}

// aimCarrier is the slot of the server's carrier link (aimOutputs[3]).
const aimCarrier = 3

// aimPoint is the slot of the point in the world (aimOutputs[0]).
const aimPoint = 0

// AimWorld is a world that finds where an entity aims on the map (placement.FindAim).
type AimWorld interface {
	// FindAim runs the finder from the entity's eye along its view. False when the world has no map to sweep, or does not know the
	// entity's eye and view.
	FindAim(entity uint32, q placement.AimQuery) (placement.AimAnswer, bool)
}

// placementAim is PlacementAim (STUStatescriptStateFindGround, vtable 0x261e920): the aim of an ability that puts something where its player
// looks. The point the client finds is for its marker alone: it searches (0x8e8b40 calls the finder 0xc8eb30) at each update while
// the done byte is 0. A link into the state (0x1b73d80) is offered to its confirm 0x8e8ac0 first, which sets that byte and takes
// the link, so a confirm begins nothing anew. No slot of the class follows
// either plug, and the point the commit reads (m_out_serverValidatedPos) has no writer in the client. The server runs the finder as the
// client does, from the aiming entity's eye and view on the map at its begin and at every update while its done byte is 0
// (CODE: the update 0x8E8B40 calls the finder 0xC8EB30 whenever the done byte +832 is 0, with no test of the eye, the view or a
// period; its counter +872, stepped modulo +876 after each call, is the finder's fourth argument, which 0xC8FDDF only hands to
// 0xCA0E50, and 0xCA0E50 writes its +12 at 0xCA22AC and reads none of it), after LeSqueed's vm-casc-parser commit c7211618
// (nodes/placement.go placementProbe.Tick): each run gives the outputs the validity and, when it finds a point, the point, its
// carrier and m_out_serverValidatedPos (the client's finder writes the point slot only when it finds one, 0xCA227A, so an invalid aim keeps
// the last point). The server decides at the confirm: it runs the finder once more, sets the done byte and takes the found
// plug, or takes the not-found plug and the aim goes on. HYPOTHESIS that the server decides at the confirm only (upstream measured the verdict
// in the packet of the command that confirms); refuted by a retail recording in which a state or a server output of a confirmed
// aim changed before the confirm. A world that cannot find has no verdict to give, and follows neither
// plug. The dash node with no confirm is the aimed dash below; the point's speed (the client's update computes it; the server's
// stays 0) is not modelled (docs/KNOWN-GAPS.md, gap-placement-aim).
type placementAim struct {
	runtime.Base
	point expr.Vec3 // output 0
	valid bool      // output 1
	speed float64   // output 2
	done  bool      // the replicated byte: the aim is confirmed
	// carrier is the entity the found point's floor is on (0: the map), which the carrier link (aimCarrier) gives from the first point
	// found; found says a run of the finder found one.
	carrier uint32
	found   bool
	linked  [len(aimOutputs)]*runtime.Var
	// held says the aimed dash's hold tick searched since the begin (the client's +0x2C0, which the begin sets to -1: 0xC83C30)
	held bool
}

// OnBegin forgets the last aim, binds the outputs and searches at once.
func (a *placementAim) OnBegin() {
	a.point, a.valid, a.speed, a.done, a.held, a.carrier, a.found = expr.Vec3{}, false, 0, false, false, 0, false
	for slot, name := range aimOutputs {
		a.linked[slot] = nil
		if slot == aimCarrier && a.dashes() {
			continue // the aimed dash's hold tick writes m_out_surfaceEntity itself (holdTick)
		}
		if target, ok := expr.Lvalue(a.Field(name)); ok {
			if slot != aimCarrier {
				// the begin writes the reset into the variable before it links it (0x1B73430: the value, then the link 0x1BA2B80),
				// so the frames send the reset under the binding as the client holds it; glorp-doom's targetFinder.OnEnter
				a.Inst.Write(target, true, a.Output(slot))
			}
			a.linked[slot] = a.Link(target, slot, 0.0, true, false)
		}
	}
	if a.dashes() {
		// CODE 0x8E8770: the begin clears the done byte (+0x340), the validity (+0x374), the point (+0x350, the constant at
		// client routine) and the speed (+0x360) and binds them; it runs no finder. The search runs in the component's late
		// pass (Late), and the hold tick (holdTick) while m_continuousOnServer is true. After glorp-doom's targetFinder.OnEnter: the
		// hold's first tick is in the begin's update (the client's fresh begin sets the tick stamp +0x58 to -1, 0x1B70927,
		// and its tick walker ticks a state whose stamp is not the update's time, 0x1B9266F).
		a.LateTicks()
		a.Ticks()
		return
	}
	if _, ok := a.Inst.Comp.World.(AimWorld); ok {
		// The begin searches from the body its client draws, a few frames behind its prediction: falling past the Practice
		// Range's curb, the search from the predicted body found the ledge under it, the client's the curb's top 3 frames higher
		// (glorp-doom, 2026-10-29 14:08 and 14:25, SLAMPOS: the client's last search before the dive ran from the body 3.2 and
		// 2.9 commands back). The ticks search from where it stands (glorp-doom's FINDORIG runs 2026-11-02, 162 dives).
		a.findFrom(true)
		a.Ticks()
	}
}

// OnEnd leaves each bound variable the output it had and lets it go, as the client's end 0x8e8950.
func (a *placementAim) OnEnd(finished bool) {
	for slot, v := range a.linked {
		if v == nil {
			continue
		}
		v.SetBase(a.Output(slot))
		a.Unlink(v, false)
		a.linked[slot] = nil
	}
}

// LinksOutput is runtime.OutputLinker: the client's begin (0x8E8770) binds the point, the validity and the speed, on every
// client that runs the state, the other clients' copies of a remote-synced aim too (0x622 n3, 0x1571 n63, 0x1902 n15, 0x1E41
// n20, 0xB27 n15); the carrier (aimCarrier) is the server's link alone.
func (a *placementAim) LinksOutput(slot int) bool { return slot != aimCarrier }

// Output is what a bound variable reads (the client's reader 0x8e9350), by the slots of aimOutputs.
func (a *placementAim) Output(slot int) expr.Value {
	switch slot {
	case aimPoint:
		return a.point
	case 1:
		return a.valid
	case 2:
		return a.speed
	case aimCarrier:
		if (a.done || a.found) && a.carrier != 0 {
			return expr.Entity{ID: a.carrier} // the server's carrier of the point found (placementAim's carrier)
		}
		if v := a.linked[aimCarrier]; v != nil {
			base := v.Base()
			if a.found && expr.ValidEntity(expr.ToEntity(base)) {
				return 0
			}
			return base
		}
	}
	return nil
}

// Payload is the done byte (record +0x340, the reflected u8 m_done).
func (a *placementAim) Payload() runtime.Payload {
	if a.done {
		return runtime.Payload{"m_B4802CE3": 1}
	}
	return runtime.Payload{"m_B4802CE3": 0}
}

// PlugEnter takes the confirm, which is no begin; any other plug is the base's.
func (a *placementAim) PlugEnter(inputPath string) bool {
	if inputPath != aimConfirm {
		return a.Base.PlugEnter(inputPath)
	}
	if !a.Active || a.done {
		return true
	}
	if a.dashes() {
		// CODE 0x8E8AC0: the confirm sets the done byte and nothing else (no write of the validity, the point or the carrier
		// m_out_surfaceEntity); the update then skips the finder (0x8E8B40 tests +0x340 first), so the outputs keep the last run's answer.
		a.done = true
		return true
	}
	found, known := a.find()
	if known {
		eventlog.ServerPlug(a.Inst.Comp.Frame, a.Inst.Graph.Index, a.Node.Pos)
	}
	switch {
	case found:
		a.done = true
		a.handOver()
		a.Inst.Follow(a.Node, aimFound, a.State)
	case known:
		a.Inst.Follow(a.Node, aimNotFound, a.State)
	}
	return true
}

// handOver gives the variable of both points (0x622, 0x156B and 0x1902 name one for m_out_validatedPos and m_out_serverValidatedPos) to
// the server's at the confirm: what follows the found plug reads the point in the carrier's space and turns it by the carrier
// (0x1902 n54, 0x622 n74), and may write it, which the end must leave. Read as the world point the drawn output gives, it was turned
// twice: Baptiste's matrix aimed onto a payload stood 40 m off (issue #436). INFERRED from those graphs: the client has no writer of it.
func (a *placementAim) handOver() {
	v := a.linked[aimPoint]
	if v == nil || a.carrier == 0 {
		return // a point on the map is the same in both
	}
	drawn, _ := expr.Lvalue(a.Field(aimOutputs[aimPoint]))
	placed, ok := expr.Lvalue(a.Field(aimPlacePoint))
	if !ok || drawn != placed {
		return
	}
	a.Unlink(v, false)
	a.linked[aimPoint] = nil
}

// Tick is the update: the dash's point, or any other aim's finder run again while its done byte is 0.
func (a *placementAim) Tick() {
	switch {
	case a.dashes():
		if !a.done {
			a.holdTick()
		}
	case !a.done:
		a.find()
	}
	a.Base.Tick()
}

// find runs the finder from the aiming entity's eye and view and gives the outputs its answer: the validity and, when it found
// a point, the point, its carrier (the carrier link from then on, through the begin's binding and the end's write) and the
// point in the carrier's space in m_out_serverValidatedPos. known is false when the world cannot find (no answer, the outputs unchanged).
func (a *placementAim) find() (found, known bool) { return a.findFrom(false) }

// findFrom is find, from where the owner's client draws the body when drawn (AimQuery.FromDrawn).
func (a *placementAim) findFrom(drawn bool) (found, known bool) {
	world, ok := a.Inst.Comp.World.(AimWorld)
	if !ok {
		return false, false
	}
	entity := expr.ToEntity(a.EvalField("m_srcEntity", false))
	q := a.query()
	q.FromDrawn = drawn
	answer, ok := world.FindAim(entity, q)
	if !ok {
		return false, false
	}
	before := a.values()
	if answer.Found {
		point := vec3(answer.Point)
		local, carrier := point, uint32(0)
		if answer.Carrier != 0 {
			if frame, known := a.carrierFrame(answer.Carrier); known {
				local, carrier = frame.ToLocal(point), answer.Carrier
			}
		}
		a.point, a.valid, a.carrier, a.found = point, true, carrier, true
		a.write(aimPlacePoint, local)
	} else {
		a.valid = false
	}
	a.changed(before)
	return answer.Found, true
}

// write puts a value in the variable a field of the node names.
func (a *placementAim) write(field string, value expr.Value) {
	target, ok := expr.Lvalue(a.Field(field))
	a.Inst.Write(target, ok, value)
}

// values are what the bound variables read now. An output changes with no write, so changed tells the instance of each with the
// value it had before.
func (a *placementAim) values() [len(aimOutputs)]expr.Value {
	var out [len(aimOutputs)]expr.Value
	for slot, v := range a.linked {
		if v != nil {
			out[slot] = v.Value()
		}
	}
	return out
}

func (a *placementAim) changed(before [len(aimOutputs)]expr.Value) {
	for slot, v := range a.linked {
		if v != nil {
			a.Inst.Changed(v, before[slot])
		}
	}
}

// query reads the finder's fields. An unset field reads 0, but for the finder's own defaults: the raise step 1 (0xc8faec), the
// lift 0.523 (0x265F938: 0xC8FE99, 0xCA18F7, and the sample's 0x3F05E354), the samples' spacing 0.5 (0xCA0E50: m_walkbackDelta
// at +0xF8, 0.5 unset or unread) and the depth cone 0.34 rad (0x265F92C: 0xCA12C3, m_verticalHalfFOV at +0x120).
func (a *placementAim) query() placement.AimQuery {
	num := func(name string, def float64) float32 {
		if a.Field(name) == nil {
			return float32(def)
		}
		v := expr.Float(a.EvalField(name, false))
		if math.IsNaN(v) {
			return float32(def)
		}
		return float32(v)
	}
	flag := func(name string) bool { return a.Field(name) != nil && expr.Truthy(a.EvalField(name, false)) }
	return placement.AimQuery{
		Reach:       num("m_searchDistMax", 0),
		MinDistance: num("m_searchDistMin", 0),
		RaiseStep:   num("m_searchRetryAngleStep", 1),
		Radius:      num("m_fattenMainCastRadius", 0),
		Lift:        num("m_worldCollisionNormalPullout", 0.523),
		Spacing:     num("m_walkbackDelta", 0.5),
		DepthCone:   num("m_verticalHalfFOV", 0.34),
		FitHeight:   num("m_skirtLength", 0),
		SightLow:    num("m_reciprocalLOSPullUpHeight", 0),
		HasSightLow: a.Field("m_reciprocalLOSPullUpHeight") != nil,
		FitWidth:    num("m_skirtWidth", 0),
		AnySurface:  flag("m_allowSlippery"),
		Ceiling:     num("m_rejectPointsAboveWorldY", 0),
		HasCeiling:  flag("m_useAltitudeFilter"),
	}
}

// The aimed dash (graph 0xB27 n15: the one STUStatescriptStateFindGround that names m_out_serverFoundValidPos and m_continuousOnServer, with m_enableClientPrediction true), after
// glorp-doom's targetFinder. The client runs its finder (0xC8EB30) in the component's late pass (0x8E8B40, Late), from the
// body it draws, and that answer is the state's three bound outputs alone (m_out_validatedPos #432, m_out_foundValidPos #983, m_out_posChangeSpeed
// #1002), which the slam's ring (0B27 st5, hidden on !#983 && !#1627) reads; the late pass writes no variable. The hold tick
// (vt+0x70 0x8E92C0 -> 0xC83C50 -> 0xCB6BA0, holdTick), which only this node has, searches while m_continuousOnServer (#1321, set by
// the press's Stack n156) is true, at its first tick since the begin and then in each frame's last update, from the body
// where it stands, and writes what it found: with a point, m_out_surfaceEntity (#1883) the entity the point is on (0xCB6DFA; else
// the invalid entity, 0xCB76C7) and m_out_serverValidatedPos (#431) the point in that entity's frame (0xCB7690-0xCB76C1); and
// m_out_serverFoundValidPos (#1627) whether there is one. The transition n155 (#1627 && #1321) then begins the dive. Before the press
// neither #1883 nor #431 is written, as the client writes neither. The casts use the node's filter asset (m_castFilter).

const (
	dashFound  = "m_out_serverFoundValidPos"
	dashActive = "m_continuousOnServer"
	dashEntity = "m_out_surfaceEntity"
)

// finderSpeedDecay is how fast (per second) the point's speed falls while the point stays (+0x364, 0x8F0D5D: 30).
const finderSpeedDecay = 30.0

// dashes reports whether the aim is the aimed dash's (it names both outputs).
func (a *placementAim) dashes() bool { return a.Field(dashFound) != nil && a.Field(dashActive) != nil }

// frameMS is the command frame's length (16 when the component has none).
func (a *placementAim) frameMS() int {
	if ms := a.Inst.Comp.FrameMS; ms > 0 {
		return ms
	}
	return 16
}

// Late is the aimed dash's late pass (glorp-doom's targetFinder.publish for a finder with the hold): the search from the
// drawn body gives the bound outputs found, the point when there is one (a miss keeps it) and the point's speed, how far it
// moved over the pass's time or, when it stayed, the last speed less finderSpeedDecay over that time (at least 0).
func (a *placementAim) Late() {
	if !a.Active || !a.dashes() || a.done {
		return
	}
	point, _, found, known := a.dashPoint(true)
	if !known {
		return
	}
	before := a.values()
	last, seconds := a.point, float64(a.frameMS())*0.001
	a.valid = found
	if found {
		a.point = point
	}
	if a.point == last {
		a.speed = math.Max(0, a.speed-seconds*finderSpeedDecay)
	} else {
		d := vSub(a.point, last)
		a.speed = math.Sqrt(vDot(d, d)) / seconds
	}
	a.changed(before)
}

// holdTick is the aimed dash's hold tick (glorp-doom's targetFinder.Tick and publishHeld): while m_continuousOnServer is true, at its
// first tick since the begin and then only in each frame's last update, it searches from where the body stands and writes
// #1883, #431 (with a point) and #1627. The tick fires no plug (0xC83C50 passes 0 for the flag that would follow one).
func (a *placementAim) holdTick() {
	frame := a.frameMS()
	if !expr.Truthy(a.EvalField(dashActive, true)) || (a.held && a.Now()%frame != frame-1) {
		return
	}
	a.held = true
	point, carrier, found, known := a.dashPoint(false)
	if !known {
		return
	}
	if found {
		entity, placed := uint32(expr.InvalidEntity), point
		if carrier != 0 {
			if frame, known := a.carrierFrame(carrier); known {
				entity, placed = carrier, frame.ToLocal(point)
			}
		}
		a.found, a.carrier = true, carrier
		a.write(dashEntity, expr.Entity{ID: entity})
		a.write(aimPlacePoint, placed)
	}
	a.write(dashFound, found)
}

// DependencyChanged is #1321 (watched by holdTick) changing: before the hold's first search, a press that sets it in the
// finder's begin update searches at once, so the dive goes in that update as the client's (34 of 34 held slams,
// TestDoomfistsHeldSlamDivesInTheFrameItStarts). Main's boolean switch re-checks synchronously (switches.go), so the
// finder (n16 -> n160 -> n15) begins and ticks before the press's Stack n156 (switch n20) writes #1321 in that update;
// glorp-doom's queued switch had n156 first.
func (a *placementAim) DependencyChanged() {
	if a.Active && a.dashes() && !a.done && !a.held {
		a.holdTick()
	}
}

// CarrierFramer is a world that says which of the entities a floor was found on the aim names, and where they stand. The server
// names the map's objects and the bodies only: a floor on an entity it made (an Ice Wall piece) goes out as a world point with no
// entity. The client names every object (0xCB6D43, docs/KNOWN-GAPS.md "Not the client's yet").
type CarrierFramer interface {
	CarrierFrame(entity uint32) (expr.Frame, bool)
}

// carrierFrame is the frame of the entity the aim found its floor on; false: the floor is given in the world.
func (a *placementAim) carrierFrame(entity uint32) (expr.Frame, bool) {
	switch world := a.Inst.Comp.World.(type) {
	case CarrierFramer:
		return world.CarrierFrame(entity)
	case runtime.EntityFramer:
		return world.EntityFrame(entity)
	}
	return expr.Frame{}, false
}

// dashPoint is the client's finder from the aiming entity's eye and view (from where its client draws it when drawn): the
// point, the carrier of its floor (0: the map) and whether there is one; known is false when the world cannot run the
// finder. A world with no finder (no AimWorld) takes the ray the aim meets within the reach dropped onto the floor below it
// (a cast down of m_walkbackDelta), after LeSqueed's vm-casc-parser commit 7d778b76.
func (a *placementAim) dashPoint(drawn bool) (point expr.Vec3, carrier uint32, found, known bool) {
	if world, finds := a.Inst.Comp.World.(AimWorld); finds {
		entity := expr.ToEntity(a.EvalField("m_srcEntity", false))
		q := a.query()
		q.FromDrawn = drawn
		answer, ok := world.FindAim(entity, q)
		if !ok {
			return expr.Vec3{}, 0, false, false
		}
		if !answer.Found {
			return expr.Vec3{}, 0, false, true
		}
		return expr.Vec3{X: float64(answer.Point[0]), Y: float64(answer.Point[1]), Z: float64(answer.Point[2])}, answer.Carrier, true, true
	}
	caster, ok := a.Inst.Comp.World.(RayCaster)
	aimer, aims := a.Inst.Comp.World.(Aimer)
	if !ok || !aims {
		return
	}
	entity := a.Inst.Comp.Entity
	if e := entityField(a.Inst, a.Field("m_srcEntity")); e != 0 {
		entity = e
	}
	eye, view, seen := aimer.Aim(entity)
	q := a.query()
	if !seen || q.Reach <= 0 {
		return
	}
	filter, asset := filterOf(a.Field("m_castFilter"))
	ignore := withCaster([]uint32{entity}, a.Inst.Comp.Entity)
	end := vAdd(eye, vScale(view, float64(q.Reach)))
	point = end
	if hit := caster.CastRay(RayQuery{Caster: a.Inst.Comp.Entity, Origin: eye, End: end, Ignore: ignore, Filter: filter, Asset: asset}); hit.Ran && hit.Hit {
		point = hit.Point
	}
	if down := float64(q.Spacing); down > 0 {
		ground := caster.CastRay(RayQuery{Caster: a.Inst.Comp.Entity, Origin: point, End: expr.Vec3{X: point.X, Y: point.Y - down, Z: point.Z},
			Ignore: ignore, Filter: filter, Asset: asset})
		if ground.Ran && ground.Hit {
			return ground.Point, 0, true, true
		}
	}
	return point, 0, false, true
}
