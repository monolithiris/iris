// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The world queries of the grapple's tick and aim start (the client's world query for its rays and sweep for the
// aim start's sweep), after commit c6a7e5c6 (nodes/trace.go), cut to what the grapple asks: a ray
// from a point to a point, and a convex sweep of points with a radius. The world answers what the cast meets; a world that is
// no RayCaster or Sweeper, or answers that it ran none (Ran false), leaves the grapple plain.

// RayQuery, RayResult and RayCaster are the runtime's (runtime/ray.go), which the config var STUConfigVarGetDistanceViaRayCast also casts with.
type (
	RayQuery  = runtime.RayQuery
	RayResult = runtime.RayResult
	RayCaster = runtime.RayCaster
)

// FilteredRayWorld is a world that meets, for a TrackRay whose filter names no asset, the bodies and entities the node's own
// filter (its masks, relation and condition, the test a target search runs on its candidates) takes: the nearest within limit
// metres along the ray, as the world's capsules and shapes stand. The state is the asker.
type FilteredRayWorld interface {
	RayEntities(s *runtime.State, q RayQuery, limit float64) (entity uint32, distance float64, ok bool)
}

// SweepQuery is a convex sweep as the client's world query takes one (the query's +0x1A0 radius, +0x1A8 points and +0x1B0
// their count): points, each from the origin, with a radius round them, moved from Origin to End.
type SweepQuery struct {
	Caster      uint32
	Origin, End expr.Vec3
	Points      []expr.Vec3
	Radius      float64
	// Filter and Asset are the node's filter as RayQuery's; Category, when not 0, is the category the sweep meets in place
	// of the filter's.
	Filter   data.Object
	Asset    uint64
	Category int
	// Touching is the query's byte +0x19A: a shape the sweep starts in contact with is a hit at fraction 0.
	Touching bool
}

// SweepResult is what a sweep met: the fraction of the move, the contact's point and normal, and the entity (RayResult.Entity).
type SweepResult struct {
	Ran, Hit      bool
	Fraction      float64
	Entity        uint32
	Point, Normal expr.Vec3
}

// Sweeper is a world that sweeps a convex shape against the map and its objects.
type Sweeper interface {
	Sweep(q SweepQuery) SweepResult
}

// The states that cast a ray (or sweep a sphere) from the entity every update: TrackRay and the RayCast state, after
// commits d938bc6c and 7d778b76 (nodes/trace.go). The graph decides where the cast starts and ends,
// its radius, which entities it goes through and which filter says who counts; the world answers what the cast meets
// (RayCaster: the map, its objects and the bodies its filter asset counts, driver.BodyWorld.CastRay). A world that is no
// RayCaster, or answers that it ran none, leaves the state plain: it follows its plugs and writes nothing.
func registerTrace(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &trackRay{caster: caster{Base: runtime.Base{State: s}}} },
		"STUStatescriptStateTrackRay")
	r.State(func(s *runtime.State) runtime.Hooks {
		return &rayCastState{caster: caster{Base: runtime.Base{State: s}}}
	},
		"STUStatescriptStateRaycast")
	r.State(func(s *runtime.State) runtime.Hooks {
		return &detectContact{caster: caster{Base: runtime.Base{State: s}}}
	},
		stuname.STUStatescriptStateTargetEffect)
}

// YawWorld is a world that knows an entity's facing (radians, the model's z the facing), for points given in its frame.
type YawWorld interface {
	Yaw(entity uint32) (float64, bool)
}

// detectContact is STUStatescriptStateTargetEffect:
// from the start m_environmentRaycastStartPosWS in the owner's frame along m_environmentRaycastDirWS turned by the owner's yaw for m_environmentRaycastDistance, a line (query
// flags 0x11810040) through m_ignoreEntities and the owner; writes m_out_HitEnvironment (+0x130) true on a hit and false on a
// miss, and a hit sets the done byte (+0x211) that skips the casts after it until the next begin. The contact list (
// state +0x218/+0x220) gathers every frame the entities of m_affectedEntities (+0xF8) that are not the owner nor listed yet, starting
// empty at each begin, and no cast runs while it holds any. Not modelled: a component filter the client may apply after its
// entity lookup (undecided) and the surface effect m_contactSet.
type detectContact struct {
	caster
	done     bool
	contacts []uint32
}

func (d *detectContact) OnEnter() {
	d.done = false
	d.contacts = d.contacts[:0]
	d.cast()
	d.poll()
}

func (d *detectContact) Tick() {
	d.cast()
	d.Base.Tick()
}

// gather adds the entities of m_affectedEntities but the owner to the contact list; true when it holds any.
func (d *detectContact) gather() bool {
	owner := d.Inst.Comp.Entity
	for _, e := range ignoredBy(d.Inst, d.Field(stuname.M_affectedEntities)) {
		if e != 0 && e != owner && !slices.Contains(d.contacts, e) {
			d.contacts = append(d.contacts, e)
		}
	}
	return len(d.contacts) > 0
}

func (d *detectContact) cast() {
	if d.done || d.gather() {
		return
	}
	dir, ok := vec3Of(d.EvalField(stuname.M_environmentRaycastDirWS, false))
	if !ok {
		return
	}
	offset, _ := vec3Of(d.EvalField(stuname.M_environmentRaycastStartPosWS, false))
	length := detectContactLength // the client reads it through with this default
	if d.Field(stuname.M_environmentRaycastDistance) != nil {
		length = expr.Float(d.EvalField(stuname.M_environmentRaycastDistance, false))
	}
	owner := d.Inst.Comp.Entity
	yaw := 0.0
	if w, ok := d.Inst.Comp.World.(YawWorld); ok {
		if y, faces := w.Yaw(owner); faces {
			yaw = y
		}
	}
	sin, cos := math.Sin(yaw), math.Cos(yaw)
	feet := d.Inst.Comp.World.Position(owner)
	start := ModelToWorld(feet, sin, cos, offset)
	way := ModelToWorld(expr.Vec3{}, sin, cos, dir)
	if n := math.Sqrt(way.X*way.X + way.Y*way.Y + way.Z*way.Z); n > 0 {
		way = vScale(way, 1/n)
	}
	q := RayQuery{Origin: start, End: vAdd(start, vScale(way, length)), Ignore: ignoredBy(d.Inst, d.Field("m_ignoreEntities"))}
	res, ran := d.run(q)
	if !ran {
		return
	}
	d.ran = true
	if !d.published || d.last.hit != res.Hit {
		d.published, d.last.hit = true, res.Hit
		store(d.Inst, d.Node.Fields[stuname.M_out_HitEnvironment], res.Hit, nil, nil)
	}
	d.done = res.Hit
}

// ContactSetOn is the contact set (m_contactSet, a STUConfigVarContactSet asset) the client plays where the strike of the
// ModifyHealth state by met entity: that of a Detect contact state (STUStatescriptStateTargetEffect) that is on with entity in its
// contact list, else of a Detect contact state of that state's instance or of by's, on ones first. Quick melee 0x43 finds its
// target by n9, which names none, and n0 names #31 == 1 ? #675 : #676 (each hero's); Reinhardt's hammer 0x48 n11/n12 are on but
// list nobody. 0: none. A victim's 25000 names it (combat.Package.ContactSet), as a shot's names its projectile's.
// HYPOTHESIS: retail sends it there; with 0 the victim's client plays no impact (live probe 2026-11-29).
// A surface contact state (STUStatescriptStateContactSet: the beams of Zarya 0x241 n75, Symmetra 0x157C, Echo 0x1FBD, Moira's
// grasp 0xF76) is not one: the client keeps its set's sounds on the beam's end while the state is on and stops them when it
// ends. Named in 25000, each tick started those sounds on the victim and nothing stopped them until the body was replaced.
func ContactSetOn(by *runtime.State, entity uint32) uint64 {
	states := by.Inst.Comp.StatesOf(stuname.STUStatescriptStateTargetEffect)
	instances := []*runtime.Instance{by.Inst}
	for _, st := range states {
		if d, ok := st.H.(*detectContact); ok && st.Active && slices.Contains(d.contacts, entity) {
			if set := contactSetOf(st); set != 0 {
				return set
			}
			instances = append([]*runtime.Instance{st.Inst}, instances...)
		}
	}
	for _, on := range []bool{true, false} {
		for _, inst := range instances {
			for _, st := range states {
				if st.Inst == inst && st.Active == on {
					if set := contactSetOf(st); set != 0 {
						return set
					}
				}
			}
		}
	}
	return 0
}

// contactSetOf is a Detect contact state's m_contactSet now, 0 for none.
func contactSetOf(st *runtime.State) uint64 {
	if st.Node.Fields["m_contactSet"] == nil {
		return 0
	}
	if set, ok := st.Inst.Evaluate(st.Node.Fields["m_contactSet"], st).(expr.Asset); ok {
		return set.GUID
	}
	return 0
}

// detectContactLength is the cast length of a Detect contact that names none (m_environmentRaycastDistance, +0x118 absent): the per-frame
// loads its default from (1.0) before the read.
const detectContactLength = 1.0

// Payload is empty: the flag it writes travels as a variable.
func (d *detectContact) Payload() runtime.Payload { return runtime.Payload{} }

// The client clamps a TrackRay's length to [2^-13, 10000].
const (
	minRayLength = 0.0001220703125
	maxRayLength = 10000.0
)

// The hard points of a body that are its aim point (the entity's eye): 0x01 is the centre every line of sight ends at,
// 0x12 the caster's own. The server has no skeleton: any other hard point is not decided (HYPOTHESIS, from how the graphs
// use them; gap-trace-states).
const (
	hardPointCentre = 0x01
	hardPointAim    = 0x12
)

// caster is what the two states share: the casts and their published outputs.
type caster struct {
	runtime.Base
	ran       bool
	published bool
	last      traced
	// out are the state's outputs by slot, and bound the variables its begin links to them.
	out   [6]expr.Value
	bound [6]*runtime.Var
}

// bind links a variable to an output as the client's does (priority 0, above): no base is written, and what a reader
// gets while the state is on is the output, so the base stays what it was and a frame's value for it does not change every
// update. Every output these states name in the install is a plain variable.
func (c *caster) bind(cfg any, slot int) {
	if target, ok := expr.Lvalue(cfg); ok {
		c.bound[slot] = c.Link(target, slot, 0, true, false)
	}
}

// output gives a slot its value, and tells the variable bound to it.
func (c *caster) output(slot int, value expr.Value) {
	v := c.bound[slot]
	if v == nil {
		c.out[slot] = value
		return
	}
	before := v.Value()
	c.out[slot] = value
	c.Inst.Changed(v, before)
}

// Output is a slot's value.
func (c *caster) Output(slot int) expr.Value { return c.out[slot] }

// release drops the links. bake is the TrackRay's end: the variable keeps what it read as its base. Without it, the
// RayCast state's end, it goes back to its base.
func (c *caster) release(bake bool) {
	for slot, v := range c.bound {
		if v == nil {
			continue
		}
		if bake {
			v.SetBase(v.Value())
		}
		c.Unlink(v, false)
		c.bound[slot] = nil
	}
}

// traced is a cast as it was published.
type traced struct {
	hit           bool
	entity        uint32
	point, normal expr.Vec3
	start, end    expr.Vec3
}

// run asks the world for the cast; false when it runs none.
func (c *caster) run(q RayQuery) (RayResult, bool) {
	world, ok := c.Inst.Comp.World.(RayCaster)
	if !ok {
		return RayResult{}, false
	}
	q.Caster = c.Inst.Comp.Entity
	q.Ignore = withCaster(q.Ignore, q.Caster)
	r := world.CastRay(q)
	return r, r.Ran
}

// isCasting says the state's world casts rays: one that does not leaves the state plain.
func (c *caster) isCasting() bool {
	_, ok := c.Inst.Comp.World.(RayCaster)
	return ok
}

// poll keeps the state updating while its world casts: a cast that could not be made at the begin (a body at its spawn has no
// place yet, so the start is unknown) is made at the first update that can (7d778b76: a ground probe begun at the spawn
// otherwise never wrote a result, and the air uppercut's probe 0xB27 n17 read none).
func (c *caster) poll() {
	if c.isCasting() {
		c.Ticks()
	}
}

// withCaster adds the entity to the list when it is not in it.
func withCaster(list []uint32, entity uint32) []uint32 {
	for _, e := range list {
		if e == entity {
			return list
		}
	}
	return append(list, entity)
}

// ignoredBy are the valid entities a list of configs, or one config that gives an array, names.
func ignoredBy(inst *runtime.Instance, cfg any) []uint32 {
	var out []uint32
	switch x := cfg.(type) {
	case nil:
		return nil
	case data.List:
		for _, item := range x {
			out = append(out, entitiesOf(inst.Evaluate(item, nil))...)
		}
	default:
		out = entitiesOf(inst.Evaluate(cfg, nil))
	}
	return out
}

// filterOf is a filter config's asset and the filter as an object.
func filterOf(cfg any) (data.Object, uint64) {
	o := data.Obj(cfg)
	if o == nil {
		return nil, 0
	}
	return o, filterAsset(o)
}

func vec3Of(v expr.Value) (expr.Vec3, bool) {
	vec, ok := v.(expr.Vec3)
	return vec, ok
}

// rayPointOf is where a point of an entity is: its place, or its aim point (its eye, the world's) for the hard points that are
// one. ok is false for a hard point the server cannot place, and for the aim point of an entity whose eye the world does not
// know.
func rayPointOf(inst *runtime.Instance, entity uint32, hard any) (expr.Vec3, bool) {
	world := inst.Comp.World
	if hard == nil {
		return world.Position(entity), true
	}
	guid := data.GUID(data.Obj(hard)["m_hardPoint"])
	index := int(guid & 0xFFFFFFFF)
	if index == hardPointCentre || index == hardPointAim {
		if eyes, ok := world.(runtime.EyeWorld); ok {
			if eye, ok := eyes.EyePosition(entity); ok {
				return eye, true
			}
		}
	}
	// any other hard point, and the aim point of an entity whose eye the world does not know (another entity than a body's
	// own), is its model's node where the world places it (bind pose, NodeLocator): Sentry Turret's beam 0x1590 n9 runs
	// from the turret's hard point 0x06 to its target's 0x01
	if nodes, ok := world.(NodeLocator); ok && guid != 0 {
		return nodes.ModelNodeInWorld(entity, guid)
	}
	return expr.Vec3{}, false
}

// entityField is the entity a config gives, 0 for none or one that is not valid.
func entityField(inst *runtime.Instance, cfg any) uint32 {
	if cfg == nil {
		return 0
	}
	if e := expr.ToEntity(inst.Evaluate(cfg, nil)); expr.ValidEntity(e) {
		return e
	}
	return 0
}

// trackRay is STUStatescriptStateTrackRay. From its begin and at every update while it is on it
// casts one ray, or a sphere of m_collisionExpandDist, from the start m_sourceOffset to the end m_launch and gives the variables of m_target
// what it met:
// - the start is a world point; with a start entity (m_sourceEntity) it is an offset from that entity's place, and with a hard
// point (m_sourceHardPoint) from the entity's aim point (the entity's orientation is not applied: the graphs' offsets are of a
// body that faces along its axis; HYPOTHESIS, gap-trace-states);
// - the end is STUStatescriptTrackRayLaunchInDirection (start + direction x clamped length) or STUStatescriptTrackRayLaunchTowardPosition (an entity's point plus an offset; the
// entity is gone through when m_excludeTargetEntityFromRaycast is set);
// - the cast goes through the state's own entity and the entities of m_ignoreEntities; it meets those of m_forceIncludeEntities
// (m_forceIncludeEntities) whatever its filter takes (adds them to the query's second list, the ignored to the
// first; MEASURED: Moira's Biotic Grasp 0xF76 n69 met its target #375's body, its point 0.46 m short of the hard point);
// - m_target holds, by member: m_out_Entity the entity met, m_out_Hit whether the cast hit, m_out_Norm the surface's normal,
// and the three points m_out_VisualPos, m_out_CollisionPartLabel, m_out_Pos the point it met, or the cast's end when it met nothing. With no
// hit the normal is the unit vector from the end back to the start.
// - the begin zeroes the outputs and links m_out_Norm (slot 0), m_out_Pos (1), m_out_VisualHit (3, the hit),
// m_out_VisualNorm (4) and m_out_VisualPos (5) to them; the getter reads the normal at slots 0 and 4, the point at 1 and 5,
// the hit at 3. Slot 2 (m_out_VisualEntity) has no output and no graph names it. m_out_Entity and m_out_Hit are written to their
// bases. The end bakes every link.
// - slot 5 at the end: the big class's getter reads slots 2 to 5 from a second set (+0x430, filled by on a
// recast with +0x465), through, which resolves the variable through that getter at every read (the links' flag,
// OnEnd), so the bake is a read at the end's millisecond (refill) and recasts when the cache is older.
// MEASURED on Chain Hook at 100 ms: a miss bakes the begin's answer (#1B0 has the bits of #2926, 19.5 m from the
// last update's point), a hit bakes the ray's end in the frame it hit (#1B0 has the bits of #1AF). held is that value.
// INFERRED: the miss's recast read #431 after its chase (state#65) had finished, which leaves #431 at its base, the start
// #2926; a caught hook's chase is aborted and still answers (live 20261114-113044: the bake had the frame's #431).
// - the cache is refilled by reads: a read of slot 2..5 in a later frame than the cache's (+0x458/+0x460) recasts
// with +0x465 set and the callback stores the answer at +0x430 (CODE). So the bake is the begin's answer only
// where no graph reads the variable while the state is on (the measured client: Chain Hook's #432 reader there is the
// server-only blast 0x1C8 state#69, position #432); on the server that blast reads #432 on its period during the throw, and
// the miss bakes the point of its last read. The miss's return (n1015: #1175 SourcePos = #432, n1019's 0.42 s reel to the
// hand) then starts out where the hook was, not 0.5 m in front of the hand (s163: the chain cut back at once on a miss).
// A read in the frame the cache was filled answers the cache (no recast). OutputRead is that read.
//
// The outputs are written when what the cast met, or either end of it, changed. A cast whose start or end the graph does not
// give a number for is not made that update.
type trackRay struct {
	caster
	held    expr.Vec3
	heldHit bool
	heldAt  int // the ms the cache (held) was filled
	// castFrame is the frame of the last cast (the client's frame key at +496).
	castFrame int
}

// OutputRead is a graph's read of a linked output: a read of slot 5 in a later frame than the cache's refills it with the
// cast's answer now.
func (t *trackRay) OutputRead(slot int) {
	if slot == 5 {
		t.refill()
	}
}

// refill is a read of slot 5 through the getter (CODE): unless the cache's frame key (+0x458) and millisecond (+0x460)
// are the read's, it recasts with +0x465 set, the cast's ends evaluated now, and the answer
// becomes the cache; the outputs are not written. shortcut: the getter's skip of a recast within 2 ms for an entity flag
// is left out, upgrade when a row shows a cache 1 ms old.
func (t *trackRay) refill() {
	if t.heldAt == t.Now() {
		return
	}
	if now, ok := t.answer(); ok {
		t.held, t.heldAt = now.point, t.Now()
	}
}

func (t *trackRay) OnEnter() {
	t.published = false
	t.out = [6]expr.Value{0: expr.Vec3{}, 1: expr.Vec3{}, 3: false, 4: expr.Vec3{}, 5: expr.Vec3{}}
	t.held, t.heldHit = expr.Vec3{}, false
	t.cast() // the begin casts before anything reads the links
	t.held, t.heldHit, t.heldAt = t.last.point, t.last.hit, t.Now()
	if target := data.Obj(t.Field("m_target")); target != nil && t.isCasting() {
		t.bind(target[stuname.M_out_Norm], 0)
		t.bind(target[stuname.M_out_Pos], 1)
		t.bind(target[stuname.M_out_VisualHit], 3)
		t.bind(target[stuname.M_out_VisualNorm], 4)
		t.bind(target[stuname.M_out_VisualPos], 5)
	}
	t.poll()
}

// OnEnd bakes the links. The bake reads each variable through: the links carry +0x29 = 1
// , so the resolve leaves the variable's flag 2 set with no stamp and every
// read resolves it through the getter: slot 5 is a read at the end's millisecond (refill). MEASURED (live 20261114-113044 frame
// 7160, 20261114-102138 frame 112392): a hook caught by its TrackTargets baked #432 with the bits of the frame's #431.
//
// Slots 0, 1, 3 and 4 are read through the getter, which recasts (vt+440) first when the cast's frame key (+496) is
// not the frame's: the bake of a ray that ends before its frame's update casts again, with the variables the end
// has left (MEASURED, rayprobe 2026-11-18: Moira's 0xF76 n69 ended in frame 2003 after a cast of 2002 and cast again inside
// ). HYPOTHESIS: the getter's other test, the byte +1081 of 's answer, holds for every body.
func (t *trackRay) OnEnd(finished bool) {
	if t.castFrame != t.Inst.Comp.Frame && (t.bound[0] != nil || t.bound[1] != nil || t.bound[3] != nil || t.bound[4] != nil) {
		t.cast()
	}
	if t.bound[5] != nil {
		t.refill()
		t.output(5, t.held)
	}
	t.release(true)
}

func (t *trackRay) Tick() {
	t.cast()
	t.Base.Tick()
}

// bounds are the start and end of the cast, and the entities it goes through.
func (t *trackRay) bounds() (start, end expr.Vec3, ignore, include []uint32, ok bool) {
	inst, node := t.Inst, t.Node
	if cfg := node.Fields[stuname.M_sourceOffset]; cfg != nil {
		v, isVec := vec3Of(inst.Evaluate(cfg, nil))
		if !isVec {
			return start, end, nil, nil, false
		}
		start = v
	}
	if e := entityField(inst, node.Fields[stuname.M_sourceEntity]); e != 0 {
		base, placed := rayPointOf(inst, e, node.Fields[stuname.M_sourceHardPoint])
		if !placed {
			inst.Comp.Warn().Once("rayhard", "TrackRay start at a hard point the server cannot place: no cast")
			return start, end, nil, nil, false
		}
		start = vAdd(base, start)
	}
	form := data.Obj(node.Fields[stuname.M_launch])
	switch data.Str(form["$"]) {
	case stuname.STUStatescriptTrackRayLaunchInDirection:
		dir, isVec := vec3Of(inst.Evaluate(form["m_direction"], nil))
		if !isVec {
			return start, end, nil, nil, false
		}
		length := expr.Float(inst.Evaluate(form[stuname.M_distance], nil))
		length = math.Min(math.Max(length, minRayLength), maxRayLength)
		end = vAdd(start, vScale(dir, length))
	case stuname.STUStatescriptTrackRayLaunchTowardPosition:
		if e := entityField(inst, form["m_entity"]); e != 0 {
			base, placed := rayPointOf(inst, e, form["m_hardPoint"])
			if !placed {
				inst.Comp.Warn().Once("rayhard", "TrackRay end at a hard point the server cannot place: no cast")
				return start, end, nil, nil, false
			}
			end = base
			if data.Truthy(form[stuname.M_excludeTargetEntityFromRaycast]) {
				ignore = append(ignore, e)
			}
		}
		if cfg := form[stuname.M_offset_BD631144]; cfg != nil {
			v, isVec := vec3Of(inst.Evaluate(cfg, nil))
			if !isVec {
				return start, end, nil, nil, false
			}
			end = vAdd(end, v)
		}
	default:
		return start, end, nil, nil, false
	}
	ignore = append(ignore, ignoredBy(inst, node.Fields["m_ignoreEntities"])...)
	return start, end, ignore, ignoredBy(inst, node.Fields["m_forceIncludeEntities"]), true
}

// cast makes the cast and publishes it; false when the world runs none.
func (t *trackRay) cast() bool {
	now, ok := t.answer()
	if !ok {
		return t.ran
	}
	t.ran, t.castFrame = true, t.Inst.Comp.Frame
	if t.published && now == t.last {
		return true
	}
	t.published, t.last = true, now
	t.write(now)
	return true
}

// answer is the cast now, published nowhere; false when its ends have no number or the world runs no cast.
func (t *trackRay) answer() (traced, bool) {
	start, end, ignore, include, ok := t.bounds()
	if !ok {
		return traced{}, false
	}
	filter, asset := filterOf(t.Field("m_filter"))
	q := RayQuery{Origin: f32Vec(start), End: f32Vec(end), Ignore: ignore, Include: include, Filter: filter, Asset: asset}
	// an explicit 0 queries the present, an absent field keeps the view (as match.rewindsTargets reads it for the asset-less path)
	if v := t.Field("m_rewindTargetsIfPlayerControlled"); v != nil && !data.Truthy(v) {
		q.Present = true
	}
	if cfg := t.Field("m_collisionExpandDist"); cfg != nil {
		q.Radius = expr.Float(t.Evaluate(cfg, false))
	}
	r, ran := t.run(q)
	if !ran {
		return traced{}, false
	}
	if asset == 0 && filter != nil {
		r = t.meetEntities(q, r)
	}
	now := traced{hit: r.Hit, entity: r.Entity, start: q.Origin, end: q.End, point: r.Point, normal: r.Normal}
	if !r.Hit {
		now.entity, now.point = 0, q.End
		now.normal = unitFromTo(end, start)
	}
	return now, true
}

// meetEntities is the cast's result with the first entity the node's own filter takes along the ray, when it is nearer than
// what the map met: a ray whose filter names no asset has no entity rules of an asset's to decide the bodies (the world meets
// none for it), so the filter's masks decide, as they do for a search's candidates. HYPOTHESIS: the client's TrackRay asks its
// filter the same test (the shared reading of STUConfigVarFilter, driver.FilterTest) of each entity the cast offers; what
// would refute it: a beam of the install (0x0241 st43 and the other heroes' beams) that passes through a body its
// filter takes. The Particle Cannon's filter takes any kind and has no relation mask.
func (t *trackRay) meetEntities(q RayQuery, r RayResult) RayResult {
	world, ok := t.Inst.Comp.World.(FilteredRayWorld)
	if !ok {
		return r
	}
	limit := math.Sqrt((q.End.X-q.Origin.X)*(q.End.X-q.Origin.X) + (q.End.Y-q.Origin.Y)*(q.End.Y-q.Origin.Y) + (q.End.Z-q.Origin.Z)*(q.End.Z-q.Origin.Z))
	if r.Swept {
		limit = r.SweepTravel
	} else if r.Hit {
		limit = math.Sqrt((r.Point.X-q.Origin.X)*(r.Point.X-q.Origin.X) + (r.Point.Y-q.Origin.Y)*(r.Point.Y-q.Origin.Y) + (r.Point.Z-q.Origin.Z)*(r.Point.Z-q.Origin.Z))
	}
	if limit < 0 || (limit == 0 && !(q.Radius > 0 && r.Swept && r.Entity == 0)) {
		return r
	}
	q.Caster = t.Inst.Comp.Entity
	q.Ignore = withCaster(q.Ignore, q.Caster)
	entity, distance, met := world.RayEntities(t.State, q, limit)
	if !met {
		return r
	}
	dir := expr.Vec3{X: (q.End.X - q.Origin.X), Y: (q.End.Y - q.Origin.Y), Z: (q.End.Z - q.Origin.Z)}
	size := math.Sqrt(dir.X*dir.X + dir.Y*dir.Y + dir.Z*dir.Z)
	dir = expr.Vec3{X: dir.X / size, Y: dir.Y / size, Z: dir.Z / size}
	r.Hit, r.Entity = true, entity
	r.Swept, r.SweepTravel = false, 0
	r.Point = f32Vec(expr.Vec3{X: q.Origin.X + dir.X*distance, Y: q.Origin.Y + dir.Y*distance, Z: q.Origin.Z + dir.Z*distance})
	r.Normal = f32Vec(expr.Vec3{X: -dir.X, Y: -dir.Y, Z: -dir.Z})
	return r
}

// f32Vec is a vector at the client's float32.
func f32Vec(v expr.Vec3) expr.Vec3 {
	return expr.Vec3{X: expr.F32(v.X), Y: expr.F32(v.Y), Z: expr.F32(v.Z)}
}

// unitFromTo is the unit vector from one point to another; zero for two points that are one.
func unitFromTo(from, to expr.Vec3) expr.Vec3 {
	d := expr.Vec3{X: to.X - from.X, Y: to.Y - from.Y, Z: to.Z - from.Z}
	length := length3(d)
	if length < 1e-12 {
		return expr.Vec3{}
	}
	return f32Vec(vScale(d, 1/length))
}

// write gives the variables of m_target the cast's result.
func (t *trackRay) write(r traced) {
	target := data.Obj(t.Field("m_target"))
	if target == nil {
		return
	}
	store(t.Inst, target[stuname.M_out_Entity], hitEntity(r.entity), nil, nil)
	store(t.Inst, target[stuname.M_out_Hit], r.hit, nil, nil)
	store(t.Inst, target[stuname.M_out_CollisionPartLabel], r.point, nil, nil)
	if r.hit != t.heldHit {
		t.held, t.heldHit, t.heldAt = r.end, r.hit, t.Now()
	}
	t.output(0, r.normal)
	t.output(1, r.point)
	t.output(3, r.hit)
	t.output(4, r.normal)
	t.output(5, r.point)
}

// castDirection is a RayCast's m_dirWS as the cast uses it, for the state and the action alike: made a unit vector
// when its squared length is at least 2^-119 (- against the float; the reciprocal square
// root with one Newton step -), kept as given below that. Both cast types take the result: type 0
// scales it by m_castLength and adds the start, type 1 reads it. The client's rsqrtps
// estimate is not reproduced bit for bit; the exact reciprocal stands for it.
func castDirection(dir expr.Vec3) expr.Vec3 {
	unit, _ := vUnit(dir)
	return unit
}

// hitEntity is the entity value of what a cast met: the invalid entity for none (the map's own faces or nothing).
func hitEntity(entity uint32) expr.Entity {
	if entity == 0 {
		return expr.Entity{ID: expr.InvalidEntity}
	}
	return expr.Entity{ID: entity}
}

// Payload is empty: nothing about the state travels, the variables it writes do (the node has no mirror).
func (t *trackRay) Payload() runtime.Payload { return runtime.Payload{} }

// rayCastState is STUStatescriptStateRayCast: the cast of the RayCast action, kept up while the state is on. From the start
// m_startPosWS along m_dirWS made a unit vector (castDirection) for m_castLength, through m_ignoreEntities, with the filter
// m_castFilter and a sphere of m_castRadius when it has one. The begin zeroes the outputs and links
// m_out_HitSomething (slot 0), m_out_HitEntity (1), m_out_HitPointWS (2) and m_out_HitNormal (3); the update sets
// them, the point and normal only when it hit, and the getter reads them. The end drops the links with no
// bake: the variables read their bases again.
//
// The begin casts nothing (CODE, s147): only puts the state on its instance's update list (with 1: the
// list +0x238, or +0x250 for a client-only node, the state's +0xC0 byte = the node's m_clientOnly +0x7A, copied at
// ) and zeroes its outputs, so what its begin plugs begin reads a miss. Its first cast is its first update, in the
// same update round: DoBeginState sets the state's last-update time +0x58 to -1, and the instance update
// drains its events and then walks the list (dl 0 = +0x238 from the component update
// ; dl 1 = +0x250 from) oldest first, updating each state whose +0x58 is not the component's time +0x1E0.
// A changed output tells the bound variable's watchers (s147b): the update writes only the state's own fields, but
// the link add marks the variable (+0xB0 |= 0x180) and Echo's glide 0x1DFC needs the tell: its switch n1
// (... && !#2413 && ...) begins its own RayCast n17 into #2413 in its subgraph, so after a jump from the floor (a hit at
// the begin) only the output's change can turn the glide on with jump held. HYPOTHESIS for the path that tells them (the
// variable's 0x180 flags read on a watcher's check are unread); refuted by a held-jump glide that stays off in retail.
//
// After that first cast it casts at a frame's last ms only. The client updates the state at every update round, but the
// world it casts in moves at the frame's end: every change of the hit its update wrote carries the stamp +0x58 of
// a last ms (16F+15: 487 of 487, the slam probe's King's Row and Practice Range runs, 2026-12-03). A frame that begins with
// an update (a press) cast where the body is now while a timer of the same frame had still to run: Seismic Slam's stop
// (0xB27 n90's 0.2 s, then n78 #61 = #472) came 12 ms after its ground ray n17 missed, so n16 (!#61) began the ring that
// the client, whose ray missed after the stop, never began (#316).
type rayCastState struct {
	caster
	filter data.Object
	asset  uint64
	ignore any
	radius any
	nav    bool
	first  bool // no cast since the begin: the first update casts, whatever its ms
}

func (r *rayCastState) OnEnter() {
	f := r.Node.Fields
	r.filter, r.asset = filterOf(f["m_castFilter"])
	r.ignore, r.radius = f["m_ignoreEntities"], f["m_castRadius"]
	r.nav = data.Int(f["m_type"]) == 1
	r.published, r.first = false, true
	r.out = [6]expr.Value{0: false, 1: hitEntity(0), 2: expr.Vec3{}, 3: expr.Vec3{}}
	if r.isCasting() {
		r.bind(f["m_out_hitSomething"], 0)
		r.bind(f["m_out_hitEntity"], 1)
		r.bind(f["m_out_hitPointWS"], 2)
		r.bind(f["m_out_hitNormal"], 3)
	}
	r.poll()
}

func (r *rayCastState) OnEnd(finished bool) { r.release(false) }

func (r *rayCastState) Tick() {
	if c := r.Inst.Comp; r.first || c.Now%c.FrameMS == c.FrameMS-1 {
		r.first = !r.cast()
	}
	r.Base.Tick()
}

func (r *rayCastState) cast() bool {
	start, startOK := pointValue(r.Inst, r.EvalField("m_startPosWS", false))
	dir, dirOK := vec3Of(r.EvalField("m_dirWS", false))
	length := expr.Float(r.EvalField("m_castLength", false))
	if !startOK || !dirOK || !(length > 0) {
		return r.ran
	}
	dir = castDirection(dir)
	q := RayQuery{Origin: start, End: vAdd(start, vScale(dir, length)), Ignore: ignoredBy(r.Inst, r.ignore),
		Filter: r.filter, Asset: r.asset, Nav: r.nav}
	if r.radius != nil {
		q.Radius = expr.Float(r.Evaluate(r.radius, false))
	}
	res, ran := r.run(q)
	if !ran {
		return r.ran
	}
	r.ran = true
	now := traced{hit: res.Hit, entity: res.Entity, point: res.Point, normal: res.Normal, start: q.Origin, end: q.End}
	if r.published && now == r.last {
		return true
	}
	r.published, r.last = true, now
	r.output(0, now.hit)
	r.output(1, hitEntity(now.entity))
	if now.hit {
		r.output(2, now.point)
		r.output(3, now.normal)
	}
	return true
}
