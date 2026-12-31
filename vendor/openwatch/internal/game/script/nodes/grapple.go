// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerGrapple(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &grapple{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateExtender)
}

// grapple is STUStatescriptStateExtender (role grapple), a hook thrown on a rope, as commits 395eeed9 to c6a7e5c6
// have it (nodes/grapple.go), read again in the 1.74 client: a state whose begin throws the hook from the eye along the view and
// casts the throw's ray, whose tick casts it again, flies the head along it at m_speed and ends the state when the head arrives,
// and whose end writes where the hook stopped. MEASURED (graph cache, decoder 30): two nodes, graph 0x5A n1 (a 20 m ray at 40
// m/s, its rope's sweep on) and graph 0x14E4 n1 (its length and speed from variables, the rope's sweep off, the fan and the aim
// offset of grapple_fan.go).
//
// The begin: the reach (+0x1C0) and the catch (+0x1F0) are cleared; AimStart
// gives the throw's start, the hook's hand and the direction (the view); the outputs 0 and 1 are bound to the
// head m_out_Pos and the hook m_out_VisualPos with the start and the hand; the
// direction goes to m_out_TravelDir (+0x108), the ledge assist's point and way to m_out_HangPos (+0x100) and m_out_ToLedgeHangDir (+0x138), the
// assist flag to m_out_HasLedge (+0x140); the hand is kept at +0x1D0 for the hook's output. The server casts the main ray
// and the fan at the begin as well, from the start (vm's begin): the tick's first run casts the same.
//
// The tick runs at the first update after the begin and from then on at the last
// millisecond of each frame. It casts the main ray from the head's start along the direction over the length
// m_maxDistance, and the fan (grapple_fan.go) when the ray's hit is too steep or
// fails the attach test; a hit is written and its distance (the
// fraction times the length) is the flight's end, else the length is; the reach +0x1C0 keeps the largest.
// The run is the milliseconds since the begin times 0.001 times the speed m_speed. Unless m_instantSolve is set,
// the rope's sweep then runs (: a ray from the start AimStart gives now to the head's start plus the direction
// times the run): a hit ends the flight at once with its point, caught by the attach test. Else the head
// arrives where the run reaches the flight's end: caught when the main ray or the fan hit anything (writes the byte that
// says a hit was written) for a rope whose sweep runs, by the attach test of the hit for one whose sweep is off
// . The arrival ends the state.
//
// The ledge assist: a record whose m_findLedgeAngleDegrees is above 0 (the player's grapple setting, a hero control the body is given its
// default of) turns the aim toward the wall under a ledge near it at the begin (the ledge finder from, package
// nav on the map's navigation, LedgeFinder), and the ray is then as long as m_findLedgeOverrideMaxDistance gives (after
// commit ab904ec2).
//
// The hand is the model's hard point m_sourceHardPoint posed under the first frame of the throw's clip (handOf, after
// commits 291b9d74 and bde38797). The assisted throw's ledge point and way: writeLedge. Not modelled
// (docs/KNOWN-GAPS.md, gap-grapple): the bone part of m_out_CollisionBone the end writes (land writes part 0).
//
// The outputs' getter answers the head variable's own value plus the direction times the speed (+0x168) times
// the milliseconds since the begin at the clock it is asked at, and the hook the hand
// moved toward that value by the share of the reach flown plus the same (hookAt). Both go with flag A (the client's own link,
// ; driver.bindFlags), so every read resolves them again. The tick reads the
// head with the getter's guard +0x228 set, so the getter answers nothing and the read gives the variable's
// own value: the throw's start, which the begin wrote and the server never writes while the hook flies. So the main ray, the fan
// and the rope's sweep run from the throw's start for the whole flight. The end's reads are not guarded:
// a miss writes the getter's head and hook at the end's clock. LIVE (2026-11-13, 5 Widowmaker flights, the DLL's resolved copy of
// #431, cvr): the head stayed at the throw's start until the end in every flight, and the client's arrivals fell where the run
// from that start reached the hit. The head moved at the apply of the begin's chunk (vm's recache, after commits
// f57464cb, ba77661b and 1e44a59b; wb10) only while the server sent these bindings with flag A clear, before c70f6eefb.
//
// Neither the begin nor the tick tests the speed or the length (CODE: the begin reads neither; the tick takes the length from
// +0x1E8 or +0x170 and the speed from +0x168 through the float evaluator with 0 for none, and, and arrives at
// `; jb` / with no other
// 0, and a hook of speed 0 never does, its run 0 under an end above 0, so it stays on until its graph ends it. That refutes vm's
// begin, which left a state of no speed or length plain. A world that is no Aimer or RayCaster, one that does not know the
// body's aim, or one that casts no ray yet leaves the state plain, as vm's does: it stays on and writes nothing, warned of once
// a cause (gap-grapple). The payload still carries the begin, which the client takes as the begin of the rope's run.
type grapple struct {
	runtime.Base
	modelled bool // the begin threw the hook: the end writes where it stopped
	flying   bool
	ticked   bool // the tick ran since the begin
	from     expr.Vec3
	dir      expr.Vec3
	hand     expr.Vec3
	speed    float64
	length   float64
	reach    float64 // +0x1C0: the largest distance a cast's main ray or fan gave
	end      float64 // where the flight ends by the last cast: its hit's distance, or the length
	found    bool    // the last cast hit something (main ray or fan): its hit is written
	hit      grappleHit
	caught   bool // +0x1F0
	ropeOff  bool
	filter   data.Object
	asset    uint64
	// beginFrame is the command frame of the begin.
	beginFrame int
	// out are the state's outputs 0 (the head) and 1 (the hook), and bound the variables they are bound to while the state runs.
	out   [2]expr.Value
	bound [2]*runtime.Var
}

// AttachTester is a world that answers the grapple's attach filter for the entity a cast met (driver.BodyWorld.PassesAttachFilter:
// the filter test, with the tags of the map objects too); a world that is none answers it as a runtime.EntryFilterer.
type AttachTester interface {
	PassesAttachFilter(inst *runtime.Instance, filter data.Object, entity uint32) bool
}

// grappleHit is what the hit writer keeps of a hit: the point (+0x200), the normal (+0x210) and the entity (+0x220),
// with the distance along the main ray (the query's fraction times the length).
type grappleHit struct {
	point, normal expr.Vec3
	entity        uint32
	distance      float64
	stage         string // which cast met it, for the matrix line: main (the tick's main ray), fan, rope
}

func (g *grapple) Payload() runtime.Payload { return runtime.Payload{"start": g.Start} }

func (g *grapple) names() expr.GrappleNames { return g.Inst.Comp.Names().Grapple() }

// field is a node field of the grapple role, by the role's field name.
func (g *grapple) field(role string) any { return g.Field(g.names().Fields[role]) }

// number is the number a config var of the record gives.
func (g *grapple) number(role string) float64 { return expr.Float(g.Evaluate(g.field(role), false)) }

func (g *grapple) write(role string, v expr.Value) {
	target, ok := expr.Lvalue(g.field(role))
	g.Inst.Write(target, ok, v)
}

func (g *grapple) OnBegin() {
	g.modelled, g.flying, g.ticked, g.caught, g.found, g.reach, g.hit = false, false, false, false, false, 0, grappleHit{}
	aimer, ok := g.Inst.Comp.World.(Aimer)
	caster, castable := g.Inst.Comp.World.(RayCaster)
	if !ok || !castable {
		g.unthrown("world", "the world casts no ray or gives no aim")
		return
	}
	eye, view, known := aimer.Aim(g.Inst.Comp.Entity)
	if !known {
		g.unthrown("aim", "the world does not know the body's aim")
		return
	}
	speed := g.number("speed")
	length := g.number("length")
	start := g.aimStart(eye, view)
	dir, assisted, ledge := view, false, expr.Vec3{}
	if finder, ok := g.Inst.Comp.World.(LedgeFinder); ok {
		if amount := g.number("assist"); amount > 0 {
			reach := length
			if g.field("assisted_length") != nil {
				reach = g.number("assisted_length")
			}
			q := LedgeQuery{Range: reach, Angle: amount * math.Pi / 180, AngleScale: g.number("assist_scale"),
				FovV: g.number("camera_v"), FovH: g.number("camera_h")}
			if aim, at, found := finder.LedgeAim(start, view, q); found {
				dir, length, assisted, ledge = aim, reach, true, at
			}
		}
	}
	g.from, g.dir, g.hand, g.speed, g.length = start, dir, g.handOf(start), speed, length
	g.beginFrame = g.Inst.Comp.Frame
	g.filter = data.Obj(g.field("filter"))
	g.asset = data.GUID(data.Obj(g.filter[stuname.M_rayCastType])[stuname.M_rayCastType])
	g.ropeOff = expr.Truthy(g.Evaluate(g.field("rope_off"), false))
	if !g.cast(caster) {
		g.unthrown("cast", "the world casts no ray yet")
		return
	}
	g.modelled, g.flying = true, true
	// The head variable holds the throw's start for the whole flight: the server sends the outputs bound to the state
	// (driver.outputWriter), and the client's tick reads the head back under the getter's guard and casts its main
	// ray from it, as the server's tick does.
	g.bindOutput("head", 0, start)
	g.bindOutput("hook", 1, g.hand)
	g.write("direction", dir)
	g.write("assisted", assisted)
	g.writeLedge(assisted, start, ledge)
	g.Ticks()
}

// Posed is a world that knows its entities' animations: where a node (a hard point) of an entity's model is, where the entity
// stands and faces, under the first frame of the clip an animation alias plays under a category, the alias looked up in the
// given blend-tree sets in order; false when it knows no such pose. After commit 291b9d74.
type Posed interface {
	PosedNodeInWorld(entity uint32, node uint64, sets []uint64, alias, category uint64) (expr.Vec3, bool)
}

// handOf is where the flying head sets out from: the hook's hard point (m_sourceHardPoint, 0x55 on the install's two grapple records)
// on the body's model, posed under the first frame of the throw's clip, the clip of the Anim state the hook's state begins with
// it (a state its m_subgraphPlug links: graph 0x5A's n52, alias 0x3B, which the body 0x1C's model set 0x2A plays as a blend of
// nine clips over a plane, the one nearest its drivers' place: 0x311, the centre, with the set's parameters at 0), the alias
// looked up in the component's sets as an Anim state's length is (animLength: the applied slots 3..1, then the model's own
// slot 0). CODE: the client takes the head from that hard point of its entity's model, posed, for the first 100 ms after the
// state's begin and from the variable after them (the grapple's slot 56, the hard point's posed transform
// put in the world by the model instance's rotation, scale and place); which of two model instances it asks for
// a flag behind junk code decides. MEASURED
// (vm's 2026-10-13 21:15 and 22:42 sessions): the third-person model's hand at the clip's first frame puts the recorded heads
// of seven of the eight level or upward throws on the line from the hand along the throw within 3.1 cm (the eighth 10 cm), and
// those of the six downward ones 11 to 18 cm under it (no clip of the nine fits them, gap-grapple); the earlier constant
// (0.40 m forward, 0.09 m right, 0.30 m under the eye) missed them by up to 10 and 17 to 25 cm. A world that cannot pose the
// hand starts the head at the throw's start, as before.
func (g *grapple) handOf(start expr.Vec3) expr.Vec3 {
	posed, ok := g.Inst.Comp.World.(Posed)
	hardpoint := assetOf(g.Evaluate(g.field("hand"), false))
	if !ok || hardpoint == 0 {
		return start
	}
	var sets []uint64
	for slot := 3; slot >= 0; slot-- {
		if set := g.Inst.Comp.AnimSets[slot]; set != 0 {
			sets = append(sets, set)
		}
	}
	for _, link := range g.Node.Links("m_subgraphPlug") {
		n := g.Inst.Graph.Node(link.Pos)
		if n == nil || n.Class != "STUStatescriptStateAnim" {
			continue
		}
		var alias, category uint64
		if cfg := n.Field(stuname.M_anim); cfg != nil {
			alias = literalGUID(g.State, cfg, "m_animAlias")
		}
		if cfg := n.Field(stuname.M_animCategory); cfg != nil {
			category = literalGUID(g.State, cfg, "m_category")
		}
		if alias == 0 {
			continue
		}
		if hand, ok := posed.PosedNodeInWorld(g.Inst.Comp.Entity, hardpoint, sets, alias, category); ok {
			return hand
		}
	}
	return start
}

// ModelToWorld is a point of a model's frame where the model stands at feet facing (sin, cos) of its yaw (the model's z the
// facing, its x the side, as combat places a body's hit volumes).
func ModelToWorld(feet expr.Vec3, sin, cos float64, at expr.Vec3) expr.Vec3 {
	return expr.Vec3{X: feet.X + at.X*cos + at.Z*sin, Y: feet.Y + at.Y, Z: feet.Z - at.X*sin + at.Z*cos}
}

// LedgeQuery is what the client's ledge finder is asked at a hook's begin: how far a ledge may be, the cone
// round the aim that holds it (half angle in radians, and the pitch's allowance over the yaw's) and the field of view of the
// camera that orders the candidates by their distance from the aim on its screen.
type LedgeQuery struct {
	Range, Angle, AngleScale float64
	FovV, FovH               float64
}

// LedgeFinder is a world that knows its map's navigation: the aim at the wall under the edge of the ledge that an aim passes
// near, when there is one (driver.BodyWorld.LedgeAim, package nav).
type LedgeFinder interface {
	LedgeAim(origin, dir expr.Vec3, q LedgeQuery) (aim, ledge expr.Vec3, found bool)
}

// writeLedge writes the ledge assist's point and way as the client's begin does (: m_out_ToLedgeHangDir at the record's +0x138
// and m_out_HangPos at +0x100): an unassisted throw writes both as the zero vector (CODE: the point's local starts as the zero
// constant; MEASURED after commit a3944d9a: V rows of graph 0x5A's #1219 and #1220 at
// every begin of the 2026-10-15 21:25 and 22:30 sessions). The pull of graph 0x5A reads #1220 when the throw was assisted (0x5A
// n2, m_destinationPos = #1221 ? #1220 : #431), so an assisted throw that left the point alone pulled to nothing on the server while
// the client pulled onto the ledge and mantled (dc2/dc3 live capture: client flag 0x20, server no pull). CODE (dc3): the finder
// is called from with r8 = the aim point and r9 = the ledge point; it stores its validated wall hit to r8
// and the candidate's +0x20 to r9 (nav.Result.Anchor; its fifth output is
// debug-only and the begin passes none). On a found ledge the begin writes the ledge point unchanged to m_out_HangPos (+0x100,
// from [rbp-0x70]) and its unit way from the throw's start to m_out_ToLedgeHangDir, the way
// left zero when the point is the start.
// CODE (2026-11-14): only the point's local is set before the finder; the way's local [rbp-0x20] is written only at
// and stored to +0x138 on every begin, so an unassisted throw's client writes whatever the stack held there.
// MEASURED (run 20261114-010126, 6 unassisted throws): the client's #1219 was (0, 0, -1518.4) at each begin, ours zero; the
// server cannot know the client's stack and keeps the zero (an inherent row; graph 0x5A reads #1219 nowhere).
func (g *grapple) writeLedge(assisted bool, start, ledge expr.Vec3) {
	if !assisted {
		ledge = expr.Vec3{}
	}
	way := expr.Vec3{}
	if assisted {
		v := expr.Vec3{X: ledge.X - start.X, Y: ledge.Y - start.Y, Z: ledge.Z - start.Z}
		if s2 := v.X*v.X + v.Y*v.Y + v.Z*v.Z; s2 >= 1.17549435e-38 {
			s := math.Sqrt(s2)
			way = expr.Vec3{X: expr.F32(v.X / s), Y: expr.F32(v.Y / s), Z: expr.F32(v.Z / s)}
		}
	}
	g.write("ledge_point", ledge)
	g.write("ledge_direction", way)
}

// unthrown leaves a state that cannot throw its hook plain, warned of once a cause (see grapple).
func (g *grapple) unthrown(cause, what string) {
	g.Inst.Comp.Warn().Once(stuname.STUStatescriptStateExtender+"/"+cause, "node class "+stuname.STUStatescriptStateExtender+": %s; the grapple stays on plain (gap-grapple)", what)
}

// ticks is whether the client's tick runs its body at this update: the first after the begin, then the last millisecond of each
// frame.
func (g *grapple) ticks() bool {
	ms := g.Inst.Comp.FrameMS
	if !g.ticked || ms <= 0 {
		g.ticked = true
		return true
	}
	return g.Now()%ms == ms-1
}

// run is how far the head has flown at this update: the milliseconds since the begin times 0.001 times the speed, in floats
func (g *grapple) run() float64 {
	return g.runFor(max(g.Now()-g.Start, 0))
}

func (g *grapple) runFor(elapsed int) float64 {
	return expr.F32(expr.F32(float64(elapsed)*0.001) * g.speed)
}

func (g *grapple) Tick() {
	if !g.flying || !g.ticks() {
		return
	}
	g.recast()
	run := g.run()
	switch {
	case !g.ropeOff:
		if met, ok := g.ropeMeets(run); ok {
			g.hit, g.caught = met, g.attachable(met.entity)
			g.arrive()
			return
		}
		if run >= g.end {
			g.caught = g.found
			g.arrive()
			return
		}
	case run >= g.end:
		g.caught = g.found && g.attachable(g.hit.entity)
		g.arrive()
		return
	}
	if hook := g.hookAt(run); hook != g.out[1] {
		g.setOutput(1, hook)
	}
}

// arrive ends the flight: the state finishes (vt+0x138), and its end writes where the hook stopped.
func (g *grapple) arrive() {
	g.flying = false
	if eventlog.On {
		h := g.hit
		eventlog.Logf("grapple arrive graph=%X frame=%d found=%t caught=%t end=%.3f length=%.3f start=%.2f,%.2f,%.2f dir=%.3f,%.3f,%.3f "+
			"stage=%s entity=%d point=%.2f,%.2f,%.2f normal=%.3f,%.3f,%.3f", g.Inst.Graph.Index, g.Inst.Comp.Frame, g.found, g.caught,
			g.end, g.length, g.from.X, g.from.Y, g.from.Z, g.dir.X, g.dir.Y, g.dir.Z, h.stage, h.entity, h.point.X, h.point.Y,
			h.point.Z, h.normal.X, h.normal.Y, h.normal.Z)
	}
	g.RequestFinish(0)
}

// recast casts the tick's main ray and fan again from the same start (CODE: the tick runs its world query for
// the main ray and for the fan and at every update its clock lets through, and hands the hit to
// its writer before the arrival test): over a static world the same casts give the same hit, and over a
// map object that moves (a path follower, a door) the hit moves with it, the object posed where the client has it now. The
// begin's cast stays when the world casts nothing now. After commit c28cde20.
func (g *grapple) recast() {
	if caster, ok := g.Inst.Comp.World.(RayCaster); ok && g.Inst.Comp.Frame > g.beginFrame {
		g.cast(caster)
	}
}

// ChunkClock is a world that knows when its owner's client applied the server's chunks: when the client applied the first
// chunk that carries the state of a command frame (Applied); false while none has arrived (driver.BodyWorld.AppliedAt).
type ChunkClock interface {
	AppliedAt(frame int) (Applied, bool)
}

// Applied is when the owner's client applied a chunk: Frame is the command frame at whose end it resolved what the chunk
// wrote, as the server estimates it; Undecided says the client may as well have applied it a frame later, Frame+1, and
// nothing it sends tells which (driver.BodyWorld.AppliedAt has the client's order).
type Applied struct {
	Frame     int
	Undecided bool
}

// UndecidedCorrector is a world told that an evaluation of its body that the owner's client predicts too read an undecided
// apply frame (Applied.Undecided): the server keeps its estimate and the owner is corrected (the owner's decision D44:
// corrections only where the server cannot know what the client did). cause names the evaluation for the log.
type UndecidedCorrector interface {
	CorrectUndecided(cause UndecidedCause)
}

// UndecidedCause names an evaluation that read an undecided apply frame: what it was, the graph and node it ran in (-1: none),
// and its frames.
type UndecidedCause struct {
	What        string
	Graph, Node int
	Detail      string
}

// cast is the tick's main ray and fan from the throw's start: where the flight ends (end), what it met (hit, found) and the
// reach; false when the world casts no ray, which leaves the last cast's.
func (g *grapple) cast(caster RayCaster) bool {
	hit, found, ran := g.castFrom(caster, g.from)
	if !ran {
		return false
	}
	g.end, g.found = g.length, found
	if found {
		g.hit, g.end = hit, hit.distance
	}
	g.reach = math.Max(g.reach, g.end)
	return true
}

// castFrom is the main ray and the fan from a start: the hit the tick takes, whether there is one, and false when the world
// casts no ray.
func (g *grapple) castFrom(caster RayCaster, start expr.Vec3) (grappleHit, bool, bool) {
	dir, length := g.dir, g.length
	if !(length > 0) {
		return grappleHit{}, false, true // HYPOTHESIS (gap-grapple): the client's casts of length 0 meet nothing
	}
	hit := caster.CastRay(RayQuery{Caster: g.Inst.Comp.Entity, Origin: start, End: vAdd(start, vScale(dir, length)),
		Ignore: []uint32{g.Inst.Comp.Entity}, Filter: g.filter, Asset: g.asset})
	if !hit.Ran {
		return grappleHit{}, false, false
	}
	var main grappleHit
	if hit.Hit {
		away := vSub(hit.Point, start)
		main = grappleHit{point: hit.Point, normal: hit.Normal, entity: hit.Entity, distance: math.Sqrt(vDot(away, away)), stage: "main"}
	}
	limit := g.normalLimit()
	if hit.Hit && !(hit.Normal.Y > limit) && g.attachable(hit.Entity) {
		return main, true, true
	}
	if f, ok := g.fan(caster, start, dir, length, limit); ok {
		return f, true, true
	}
	return main, hit.Hit, true
}

// ropeMeets is the rope's sweep of an update: a ray from the start AimStart gives now (the body's eye at this
// update and the aim offset) to the flying head, the throw's start (the head variable the tick read back) plus the direction times
// the run, not held to the main ray's reach. The eye is the body's at this update, so a body that moved since the throw sweeps
// off the main ray. MEASURED after commit 159d594f: the 2026-10-15 06:05 session's second hook
// (client frames 28298..28319), whose line from the client's eye at 28319 to the head 13.6 to 14.0 m along the throw meets the
// wall's trim with the normal (-0.5766, 0.0804, 0.8131) the client wrote there, which no ray along the throw meets.
func (g *grapple) ropeMeets(run float64) (grappleHit, bool) {
	aimer, ok := g.Inst.Comp.World.(Aimer)
	caster, castable := g.Inst.Comp.World.(RayCaster)
	if !ok || !castable {
		return grappleHit{}, false
	}
	eye, view, known := aimer.Aim(g.Inst.Comp.Entity)
	if !known {
		return grappleHit{}, false
	}
	hit := caster.CastRay(RayQuery{Caster: g.Inst.Comp.Entity, Origin: g.aimStart(eye, view), End: vAdd(g.from, vScale(g.dir, run)),
		Ignore: []uint32{g.Inst.Comp.Entity}, Filter: g.filter, Asset: g.asset})
	if !hit.Ran || !hit.Hit {
		return grappleHit{}, false
	}
	return grappleHit{point: hit.Point, normal: hit.Normal, entity: hit.Entity, stage: "rope"}, true
}

// attachable is the client's attach test: a hit on the map's own geometry (no entity) attaches, as does any hit of
// a record with no attach filter m_hitEntityAcceptFilter (+0x150); else the entity must pass that filter, which the test hands whole to the
// component's filter test: the masks by (m_acceptBitmask 0x3FFFFFFF any kind), then its tag lists
// and its condition. The world answers it (AttachTester, else runtime.EntryFilterer); a world that is neither lets it pass.
// The hook's and the claw's filter refuses the tag 0x0D60000000000356, which only the kill volumes carry (after
// commit 395eeed9).
func (g *grapple) attachable(entity uint32) bool {
	if entity == 0 {
		return true
	}
	filter := data.Obj(g.field("attach_filter"))
	if filter == nil {
		return true
	}
	if f, ok := g.Inst.Comp.World.(AttachTester); ok {
		return f.PassesAttachFilter(g.Inst, filter, entity)
	}
	if f, ok := g.Inst.Comp.World.(runtime.EntryFilterer); ok {
		return f.PassesEntryFilter(g.Inst, filter, entity)
	}
	return true
}

// hookAt is the hook's output at a run: the hand moved toward the
// throw's start by the share of the reach the run has flown (clamped to [0, 1], 1 while the reach is under 2^-23), plus the
// direction times the run. CODE: the getter reads the head variable
// as the "start", and takes the hand kept at +0x1D0 while the flag +0x1E0 is set, else the hook variable (+0xF0) read back
// . The begin of mode 0 sets the flag and keeps its clock at +0x1E8; a begin of mode 1
// clears the flag once that clock is over 1000 ms old. A thrown hook binds at a mode-0 begin, so
// the flag is set for its flight: the hand. The head variable is the throw's start (g.from) for the whole flight, as the server
// writes it; the run is the one at the clock the variable is read at (flag A: every read resolves it).
func (g *grapple) hookAt(run float64) expr.Vec3 {
	share := 1.0
	if g.reach > 1.1920929e-05 {
		share = math.Max(math.Min(run/g.reach, 1), 0)
	}
	return vAdd(vAdd(vScale(vSub(g.from, g.hand), share), g.hand), vScale(g.dir, run))
}

// bindOutput binds a variable to an output of the state with the value it starts at (the client's writes the value and
// binds the variable).
func (g *grapple) bindOutput(role string, slot int, v expr.Value) {
	g.out[slot] = v
	g.write(role, v)
	if target, ok := expr.Lvalue(g.field(role)); ok && target.ID != 0 {
		g.bound[slot] = g.Link(target, slot, 0, true, false)
	}
}

// setOutput changes an output; with no variable bound to it, it writes the variable.
func (g *grapple) setOutput(slot int, v expr.Value) {
	bound := g.bound[slot]
	if bound == nil {
		g.write([2]string{"head", "hook"}[slot], v)
		return
	}
	before := bound.Value()
	g.out[slot] = v
	g.Inst.Changed(bound, before)
}

// unbind drops the outputs' bindings; the variables keep their values under them.
func (g *grapple) unbind() {
	for slot, v := range g.bound {
		if v != nil {
			g.bound[slot] = nil
			g.Unlink(v, false)
		}
	}
}

func (g *grapple) Output(slot int) expr.Value {
	if slot < 0 || slot >= len(g.out) {
		return nil
	}
	return g.out[slot]
}

// OnEnd is the client's end, for every end of a thrown hook.
func (g *grapple) OnEnd(finished bool) {
	g.flying = false
	g.unbind()
	if g.modelled {
		g.modelled = false
		g.land()
	}
}

// land writes where the hook stopped. A catch (+0x1F0) writes the hit's point to the outputs'
// variables, the head and the hook, and to m_out_PosWS (+0xF8), its normal to m_out_CollisionNorm (+0x110) and m_out_CollisionNormWS (+0x118),
// the caught flag m_out_IsAccepted (+0x130) and the entity met to m_out_CollisionEntity (+0x120, the invalid entity for the map's own geometry);
// when that entity is found and has a transform (component 1), the head, the hook and m_out_CollisionNorm are first put in its
// frame, while m_out_PosWS and m_out_CollisionNormWS keep the world's. So a hook caught on a map
// object holds its point in the object's space, which a reader turns back into the world where the object is then (the rope's
// anchor, a pull's destination, STUConfigVarGetWorldSpacePosition). The bone (+0x224) goes to m_out_CollisionBone as an id of type 0x088 (grappleBoneType).
// A hook that caught nothing writes the head and the hook back as the bound-variable read answers them at the end
// and the caught
// flag 0, and leaves the rest. Those reads are not under the getter's guard and the bindings have flag A, so they resolve the
// getter at the end's clock: the throw's start plus the direction times the run, and hookAt of that run. wb10's live row
// (20261031-141609-claw_nobot: #431 6.2 m out where the run was 22.2 m) was taken while the server sent the bindings with flag A
// clear (before c70f6eefb), which made the client keep the value it resolved at the apply of the begin's chunk. vm's end held a
// miss's head to the main ray's hit (its UNKNOWN), which this reading refutes. The point m_out_PosWS is written on a miss too: the miss path reads
// it and the common tail writes what it read back
// , so a point no catch wrote becomes the zero vector.
func (g *grapple) land() {
	if !g.caught {
		run := g.run()
		g.write("head", vAdd(g.from, vScale(g.dir, run)))
		point, _ := g.Evaluate(g.field("point"), false).(expr.Vec3)
		g.write("point", point)
		g.write("hook", g.hookAt(run))
		g.write("caught", false)
		return
	}
	at, normal := g.hit.point, g.hit.normal
	local, localNormal := at, normal
	entity := expr.Entity{ID: expr.InvalidEntity}
	if g.hit.entity != 0 {
		entity = expr.Entity{ID: g.hit.entity}
		if framer, ok := g.Inst.Comp.World.(runtime.EntityFramer); ok {
			if frame, known := framer.EntityFrame(g.hit.entity); known {
				local, localNormal = frame.ToLocal(at), frame.TurnToLocal(normal)
			}
		}
	}
	g.write("head", local)
	g.write("point", at)
	g.write("hook", local)
	g.write("caught", true)
	g.write("normal", localNormal)
	g.write("world_normal", normal)
	g.write("entity", entity)
	// the bone: the id type (0x11) >> 4 masked to 0x0FFF000000000000, or the hit's part (+0x224,
	// sign-extended); MEASURED 0x0880000000000000 for a hook caught on the map (live run 20261115-100421 frame 1903, #8695)
	// shortcut: the part is 0 (the casts meet the map and its objects only, no posed bone); upgrade if a hook catches a body
	g.write("bone", expr.Asset{GUID: grappleBoneType})
}

// grappleBoneType is the id type the end puts on the bone it writes to m_out_CollisionBone (MEASURED, see land).
const grappleBoneType = 0x0880000000000000
