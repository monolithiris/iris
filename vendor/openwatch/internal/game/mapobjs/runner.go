// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/path"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/tasks"
)

// Host is what the objects ask the match. Every method is what a graph's node reaches for: the match answers the ones its
// objects use.
type Host interface {
	// RemoveObject takes an object that destroyed itself away from the clients (a pad when the rules turn the packs off).
	RemoveObject(r *Runner)
	// SpawnEntity makes the entity a CreateEntity state asks for (a pad's visible pack) and returns its id; false makes none.
	SpawnEntity(r *Runner, definition uint64, position [3]float64) (uint32, bool)
	// RemoveEntity takes it away again, when the state that made it ends.
	RemoveEntity(r *Runner, entity uint32)
	// Heal gives a body health (a ModifyHealth state; the object is the instigator).
	Heal(r *Runner, target uint32, amount float64)
	// Send gives a game message to another entity.
	Send(r *Runner, target uint32, message uint64, params *runtime.Params, sender uint32)
	// AddTags and RemoveTags give an entity target tags while an ApplyTargetTags state is on.
	AddTags(r *Runner, entity uint32, tags []uint64)
	RemoveTags(r *Runner, entity uint32, tags []uint64)
	// Signal passes on a signal that a state of the object holds up for another entity, or for the world (nodes.WorldTarget): that it
	// went up, took new parameters or went down.
	Signal(r *Runner, target uint32, change nodes.SignalChange, d runtime.Delivery)
	// EntityVar is a variable of another entity (the game mode entity: the attacking team); nil when it has none.
	EntityVar(r *Runner, entity uint32, id int) expr.Value
}

// FailureHost is a host that contains its objects: a panic while an object's graphs run, or are told something, ends that object
// and nothing else, and the host is told once with what the object was doing. The object is gone by then, as one that destroyed
// itself is (Runner.Drop); the host logs the fault and takes the object away from the clients. Under a host that is none, a panic
// is the caller's, as it was (a test of a graph then fails where the graph does).
type FailureHost interface {
	ObjectFailed(r *Runner, doing string, p *tasks.Panic)
}

// Config is what a Runner needs.
type Config struct {
	Graphs *graph.Store
	// Names are the version tables' names the objects' scripts read (runtime.Config.Names).
	Names *expr.Names
	// Rand is the random source of the objects' scripts (runtime.Config.Rand): the match's one stream; nil: the component's own.
	Rand expr.Rand
	Host Host
	// ModeEntity is the game mode entity: the game mode settings, which the objects' graphs send their messages to (the phase ends
	// tell the mode their phase), are it. 0: there is none.
	ModeEntity uint32
	// Route is the path a moving object goes along (a payload), nil for an object that does not move. PhaseEnds are the distances along
	// it where the phases end, by phase number, with no entry for a phase that ends off the route; Events are its event waypoints.
	Route     *Route
	PhaseEnds map[int]float32
	Events    []runtime.RouteEvent
	// Mode is the game mode's GUID: the ruleset values the graphs read come from its schemas.
	Mode uint64
	// Rules are the ruleset values the match changes from the mode's (a custom game): key to value, nil for none.
	Rules map[int]expr.Value
	// Log writes the runtime's lines, each once an object: a node class without a model, a config var the server cannot compute, a
	// message nothing takes (nil: nothing is written). Warn, when set, is the warner the object writes them with instead: the
	// objects that share one (the doors of a map) write each line once between them.
	Log  func(format string, args ...any)
	Warn *expr.Warner
}

// Runner is an object running its graphs: a statescript component of its own, as the game server has for the entity.
type Runner struct {
	Object
	// Flown: the match moves the object by setting Position (the dropship's clips); it poses as a routed object does.
	Flown bool
	// Comp is the object's statescript component; Roots the instances of its definition's graphs, in order.
	Comp  *runtime.Component
	Roots []*runtime.Instance
	// Gone: the object destroyed itself, or was dropped. It is not run, asked or told of again.
	Gone bool
	// Failed: a graph of the object panicked while it ran or was told something. It is gone, and its host was told (FailureHost).
	Failed bool
	// Dead: the object was destroyed in the world (a breakable prop whose zone broke). Its filter word carries DeadBit, which its
	// graphs test it for (STUConfigVarGetEntityPassesFilter); it still runs (from main).
	Dead   bool
	health objectHealth

	host    Host
	route   *Route
	ends    map[int]float32
	events  []runtime.RouteEvent
	moved   float32 // the distance along the route
	jumpTo  float32 // JumpRoute's distance, while jump is set
	jump    bool
	reset   bool    // the route was put back to its start and no route state has begun since (STUStatescriptActionRestartParametricMovers)
	resetTo float32 // where the reset puts it (STUStatescriptActionRestartParametricMovers's m_initialDestination; 0: the start)
	mode    uint32
	rules   map[int]expr.Value
	volumes map[*runtime.State]volume
	order   []*runtime.State
	// pickup is the newest pickup volume the object's graphs made, kept after its state ended (Pickup); hasPickup: there was one.
	pickup    volume
	hasPickup bool
	spawned   []uint32
	// Both the graph and the movement states write the variable that holds the distance: roundStart is the graph's newest value, wrote
	// the states' newest, which there is only once wroteSet is true (world.RoundStart).
	roundStart, wrote float32
	wroteSet          bool
	// eventFloor is the farthest event waypoint the movement states passed since the round's placement (world.PassedEvent).
	eventFloor  float32
	eventPassed bool
	// started: the first Step ran, and with it the entries of all the object's graphs. What came for the object before is kept in told, in
	// its order, and heard then. A graph that heard a message earlier would read its entity half made (the number of a phase end, which
	// another graph of the entity writes), and what it read would depend on the order the match steps its objects in.
	started bool
	told    []func()
	// coll is the collision animation's list of pushed aliases and the clip playing (noteCollision).
	coll collisionStack
}

// Start makes the object's component and starts its graphs with the variables the table gives them. They run from the
// first Step.
func Start(o Object, cfg Config) (*Runner, error) {
	r := &Runner{Object: o, host: cfg.Host, route: cfg.Route, ends: cfg.PhaseEnds, events: cfg.Events, mode: cfg.ModeEntity, rules: cfg.Rules, volumes: map[*runtime.State]volume{}}
	w := &world{BaseWorld: runtime.BaseWorld{Mode: cfg.Mode, Rules: cfg.Graphs.Rulesets()}, r: r}
	r.Comp = runtime.NewComponent(runtime.Config{
		Entity: o.Entity(), World: w, Registry: nodes.Shared(), Graphs: cfg.Graphs, Names: cfg.Names, Log: cfg.Log, Warn: cfg.Warn, Rand: cfg.Rand,
	})
	// The animator's slot zero is the entity's own model set, as for bodies.
	// Authored object animations without an explicit duration finish by it.
	r.Comp.AnimSets[0] = cfg.Graphs.ModelBlendSet(o.Definition)
	w.Warn = r.Comp.Warn() // the world's own lines (a config var it cannot answer) go where the component's do
	// the set the object's own model plays from (its definition's model component), slot 0 as a body's (driver.Body): the clip
	// requests of its graphs (STUStatescriptActionFindAnimation, 0xCBB830) ask the entity's sets, which on the client include the model's
	r.Comp.AnimSets[0] = cfg.Graphs.ModelBlendSet(o.Definition)
	for _, g := range o.Graphs {
		found := cfg.Graphs.Graph(g.Index)
		if found == nil {
			return nil, fmt.Errorf("mapobjs: graph %04X of object %d is not in the data", g.Index, o.Placeable)
		}
		inst, err := r.Comp.Create(found, runtime.NoID, nil, -1, values(g, found), true)
		if err != nil {
			return nil, err
		}
		r.Roots = append(r.Roots, inst)
	}
	r.Comp.SeedEntityVars(o.EntityVars) // the roots' entries run in its first step
	return r, nil
}

// values are a graph's variables as the values its instance starts with: the defaults of the graph's public schema (the
// constants it lists, such as a payload's speed factor), then the variables the table gives it.
func values(g Graph, found *graph.Graph) []runtime.VarValue {
	given := map[int]bool{}
	for id := range g.Vars {
		given[id] = true
	}
	var out []runtime.VarValue
	for _, entry := range data.Lst(data.Obj(found.Fields["m_publicSchema"])["m_entries"]) {
		e, ok := entry.(data.Object)
		if !ok {
			continue
		}
		id := int(data.GUID(e["m_decl"]) & 0xFFFF)
		if value, constant := expr.Constant(e["m_value"]); constant && !given[id] {
			out = append(out, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: value})
		}
	}
	for id, v := range g.Vars {
		var value expr.Value
		switch x := v.(type) {
		case bool, int, string, expr.Color, expr.Entity, expr.Array:
			value = x
		case float64:
			value = x
		case uint64:
			value = expr.Asset{GUID: x}
		default:
			continue
		}
		out = append(out, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: value})
	}
	return out
}

// Step runs the object's graphs for command frame frame (16 ms).
func (r *Runner) Step(frame int) {
	r.contained("its step", func() { r.Comp.RunFrame(frame, nil) })
	defer r.noteCollision() // after follow
	defer r.follow()
	if r.started || r.Gone {
		return
	}
	r.started = true
	if len(r.told) == 0 {
		return
	}
	told := r.told
	r.told = nil
	for _, tell := range told {
		tell()
	}
	// what the graphs were told takes effect in this frame
	r.contained("its step", func() { r.Comp.RunFrame(frame, nil) })
}

// follow holds an object an Attach of its own graphs holds on a body (nodes.ActiveAttachments: Capture the Flag's flag on its
// carrier, 0xCDE) at the body's feet plus the state's offset, after each step; it stays where it was last held when the state
// ends. The offset is the parent's frame unturned and the bone is not read (the body's origin), as for a held body
// (nodes.attachmentOf). An object on a route is moved by its route alone. After LeSqueed's vm-casc-parser commit ecebf592
// (mapobjs/world.go Attach, runner.go Pose).
func (r *Runner) follow() {
	w, ok := r.Comp.World.(*world)
	if !ok || r.route != nil || r.Gone {
		return
	}
	for _, a := range nodes.ActiveAttachments(r.Comp) {
		for _, p := range w.Pawns() {
			if p.Entity == a.Parent {
				r.Position = [3]float64{p.Position.X + a.Offset.X, p.Position.Y + a.Offset.Y, p.Position.Z + a.Offset.Z}
				return
			}
		}
	}
}

// Deliver gives the object a game message from another entity.
func (r *Runner) Deliver(message uint64, params *runtime.Params, sender uint32) {
	if !r.started {
		r.told = append(r.told, func() { r.Deliver(message, params, sender) })
		return
	}
	r.contained("a message to it", func() { r.Comp.SendMessage(message, params, sender) })
}

// signalWork names a change of a signal in the log.
var signalWork = map[nodes.SignalChange]string{
	nodes.SignalUp:      "a signal held for it",
	nodes.SignalRefresh: "a signal's new parameters",
	nodes.SignalDown:    "the drop of a signal",
}

// Signal gives the object a change of a signal another entity holds for it or for the world. The listeners run inside the call, so
// it is contained as a message is.
func (r *Runner) Signal(change nodes.SignalChange, d runtime.Delivery) {
	if !r.started {
		r.told = append(r.told, func() { r.Signal(change, d) })
		return
	}
	r.contained(signalWork[change], func() { nodes.TakeSignal(r.Comp, change, d) })
}

// contained runs the object's graphs, or tells them something; it does nothing for an object that is gone. Under a FailureHost a
// panic in it ends this object alone, where it used to end the tick of the match that runs it: every later object's step, the
// mode's, the players' respawns and their frames, on every tick the graph faulted. The sender of a message is not the one that
// faulted either: a delivery is contained at the object it goes to. The object is dropped and the host told, once.
func (r *Runner) contained(doing string, run func()) {
	if r.Gone {
		return
	}
	host, contains := r.host.(FailureHost)
	if !contains {
		run()
		return
	}
	p, _ := tasks.Run(nil, "", func() error { run(); return nil }).(*tasks.Panic)
	if p == nil || r.Failed {
		return // a delivery to the object from inside its own failed step reported it already
	}
	r.Failed = true
	r.Drop()
	host.ObjectFailed(r, doing, p)
}

// Drop takes the object out of the running ones without its graph asking for it: it is gone and offers no pickup. Telling the
// clients is the caller's.
func (r *Runner) Drop() {
	r.Gone = true
	r.volumes, r.order = map[*runtime.State]volume{}, nil
}

// Instance is the object's instance of a graph (a graph it runs, or one its graphs played); nil when it has none.
func (r *Runner) Instance(index int) *runtime.Instance {
	for _, inst := range r.Comp.Instances() {
		if inst.Graph.Index == index {
			return inst
		}
	}
	return nil
}

// setInvisible is STUStatescriptStateInvisible, the state that hides the entity; its m_hideModel makes the entity not solid as well, for as long as
// the state is on. The state the clients run alone (client-only) does nothing here.
const setInvisible = "STUStatescriptStateInvisible"

// Var is the value of a variable of the object's graphs, its entity's first and then its instances' (nil when no graph holds it).
func (r *Runner) Var(id int) expr.Value {
	if r.Comp == nil {
		return nil
	}
	if v := r.Comp.EntityVar(id, false); v != nil {
		return v.Value()
	}
	for _, in := range r.Comp.Instances() {
		if v := in.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
	}
	return nil
}

// SwitchedOff reports whether a state of the object's graphs makes it not solid now; the bodies collide with it otherwise. A door
// that is told to open is not switched off: its hulls leave the doorway with the clip of its collision animation (CollisionClip).
func (r *Runner) SwitchedOff() bool {
	if r.Gone {
		return true
	}
	if r.Comp.Hidden { // a Show or hide (STUStatescriptActionSetGameHideState) left it hidden: the same bit +0x24e bit 0 (0x1b049e0)
		return true
	}
	for _, s := range r.Comp.StatesOf(setInvisible) {
		if s.Active && !s.Node.ClientOnly && s.Node.HidesModel() {
			return true
		}
	}
	return false
}

// pathFollowClass is the payload's movement state (nodes/route.go pathFollow): while one is on, the object goes along its route.
const pathFollowClass = "STUStatescriptStateParametricMoveTo"

// Following reports whether a server state of the object's graphs that moves it along its route is on: a Hybrid's cart has none
// on while its first point is not taken (its graph enters the movement state when the point is captured).
func (r *Runner) Following() bool {
	if r.Gone || r.route == nil {
		return false
	}
	for _, s := range r.Comp.StatesOf(pathFollowClass) {
		if s.Active && !s.Node.ClientOnly {
			return true
		}
	}
	return false
}

// Orients reports whether the object turns along its route.
// Routed reports whether it has a route at all: it is a cart or a lift then, whichever of its graphs moves it.
func (r *Runner) Routed() bool { return r.route != nil }

func (r *Runner) Orients() bool { return r.route != nil && r.route.Orient }

// Distance is how far along its route the object is.
func (r *Runner) Distance() float32 { return r.moved }

// RouteLength is the length of the object's route (0: none).
func (r *Runner) RouteLength() float64 {
	if r.route == nil || r.route.Path == nil {
		return 0
	}
	return float64(r.route.Path.Length())
}

// JumpRoute asks the route state on to stand the object at distance along its route on its next tick (runtime.RouteJumper).
func (r *Runner) JumpRoute(distance float32) { r.jumpTo, r.jump = distance, true }

// Pose is where the object is: its placed position moved by how far its route has taken it from the start, and the route's tangent
// there (zero for an object that does not move or stands still on the curve).
func (r *Runner) Pose() (position [3]float64, tangent [3]float32, moves bool) {
	position = r.Position
	if r.route == nil {
		return position, tangent, r.Flown
	}
	position, tangent = r.poseAt(r.moved)
	return position, tangent, true
}

// poseAt is where the object stands at a distance along its route (its placed position moved by the route from its start) and the
// route's tangent there; the object must be routed.
func (r *Runner) poseAt(distance float32) (position [3]float64, tangent [3]float32) {
	position = r.Position
	start, _, _ := r.route.Path.Pose(0)
	now, tan, _ := r.route.Path.Pose(distance)
	for k := range position {
		position[k] += float64(now[k] - start[k])
	}
	return position, tan
}

// Turned is how the object is turned now, a quaternion x y z w: on a route that orients it, the frame the client gives it
// along the route (Yaw the tangent's heading, Tilt minus its pitch, no roll, Euler order Y X Z: match solid.tilted, MEASURED s68
// against the stock client's rider parent frame on King's Row), else its placed rotation (also where the tangent has no level part or
// zero). What the objects' graphs and the bodies' read of it (STUConfigVarGetEntityYaw, STUConfigVarGetEntityPitch, STUConfigVarGetEntityFacingVector) comes from this.
func (r *Runner) Turned() [4]float64 {
	_, t, _ := r.Pose()
	return r.frame(t)
}

// frame is Turned for a route tangent.
func (r *Runner) frame(t [3]float32) [4]float64 {
	if !r.Orients() || (t[0] == 0 && t[2] == 0) {
		return r.Rotation
	}
	yaw, pitch := path.Heading(t), path.Pitch(t)
	sy, cy := math.Sincos(yaw * math.Pi / 360)
	sx, cx := math.Sincos(-pitch * math.Pi / 360)
	return [4]float64{float64(float32(cy * sx)), float64(float32(sy * cx)), float64(float32(-sy * sx)), float64(float32(cy * cx))}
}

// Spawned are the entities the object's CreateEntity states keep in the world now (a pad's visible pack).
func (r *Runner) Spawned() []uint32 { return append([]uint32(nil), r.spawned...) }

// Reach is what of a body can touch a pickup: its capsule, the segment between the centres of its two end spheres and their radius
// (mover's Capsule). The client builds its finder and its volume as nothing but their base class (0x1b726b0), so it has no test of
// its own to follow. HYPOTHESIS: the volume's sphere is tested against the body's capsule; refuted by a retail pickup taken from
// outside this reach or refused inside it.
type Reach struct {
	A, B   [3]float64
	Radius float64
	Travel [3]float64 // displacement to this capsule on a Blink
}

// volume names the team or individual player allowed to take the pickup.
type volume struct {
	centre expr.Vec3
	radius float64
	team   int
	kind   int
	owner  uint32
}

// Touches reports the distance to the closest pickup the player can take.
func (r *Runner) Touches(reach Reach, team int, player uint32) (float64, bool) {
	best, found := 0.0, false
	for _, state := range r.order {
		v := r.volumes[state]
		if v.owner != 0 && v.owner != player {
			continue
		}
		if v.owner == 0 && v.team >= 0 && team >= 0 && v.team != team {
			continue
		}
		if d := reach.distanceTo(v.centre); d <= v.radius+reach.Radius && (!found || d < best) {
			best, found = d, true
		}
	}
	return best, found
}

// Pickup is the sphere of the last pickup volume the object's graphs made, whether or not its state is still on; false when they made
// none. The pack's graph 0x46 gives a pad's the radius 0.7 m, 0.5 m over the pad. A target search measures the object by it, the pack
// being there or not. HYPOTHESIS: the client measures a pad by its pack's volume too (the shape its search takes is not read); refuted
// by a retail search that takes a pad out of the sphere's reach, or passes over one within it.
func (r *Runner) Pickup() (centre [3]float64, radius float64, ok bool) {
	c := r.pickup.centre
	return [3]float64{c.X, c.Y, c.Z}, r.pickup.radius, r.hasPickup
}

// In the capsule's final frame, a pickup travels from p + Travel to p.
func (r Reach) distanceTo(p expr.Vec3) float64 {
	from := [3]float64{p.X + r.Travel[0], p.Y + r.Travel[1], p.Z + r.Travel[2]}
	return query.SegmentGap(r.A, r.B, from, [3]float64{p.X, p.Y, p.Z})
}

// collisionAnimation is STUStatescriptStateScriptedPathdataInvalidate, the state that plays an animation alias on the entity's collision: the client poses the
// object's hulls by the alias's clip. The state's enter (0xcba6b0) has the animation component push the alias (0xbd6a80)
// on a list under a new id (kept at the state's +0x1c0) and, only when it differs from the alias playing (+0x68), puts the entity on
// the animation system's dirty list (0xbd6c50): a state that pushes the alias already playing changes nothing. Its exit (0xcba9f0)
// takes its id off the list again (0xbd6900): when that was the top entry and the entry now on top holds another alias than the one
// playing, or the list is empty while one plays, the entity goes dirty again, so the alias falls back to the one pushed before.
const collisionAnimation = "STUStatescriptStateScriptedPathdataInvalidate"

// collisionPush is a collision-animation state's push: its begin number (runtime.State.Begun), its alias and its begin time in ms.
type collisionPush struct {
	begun, start int
	alias        uint64
}

// collisionStack is the animation component's list of pushed aliases (0xbd6a80 pushes, 0xbd6900 removes) and the alias playing
// with the time, in ms, it began (0 while none plays).
type collisionStack struct {
	pushes []collisionPush
	alias  uint64
	start  int
}

// note brings the list to the pushes on now (in begin order): the pushes of states that ended leave it first (a top that moves to
// another alias restarts the clip at now, an empty list stops it), then the new ones go on top, each restarting the clip only when
// its alias differs from the one playing.
func (c *collisionStack) note(on []collisionPush, now int) {
	kept := c.pushes[:0]
	last := 0
	for _, p := range c.pushes {
		if slices.ContainsFunc(on, func(o collisionPush) bool { return o.begun == p.begun }) {
			kept = append(kept, p)
			last = p.begun
		}
	}
	c.pushes = kept
	if top := c.top(); top != c.alias {
		c.alias, c.start = top, now
	}
	for _, o := range on {
		if o.begun <= last {
			continue
		}
		c.pushes = append(c.pushes, o)
		last = o.begun
		if o.alias != c.alias {
			c.alias, c.start = o.alias, o.start
		}
	}
}

// top is the alias of the top entry, 0 for an empty list.
func (c *collisionStack) top() uint64 {
	if len(c.pushes) == 0 {
		return 0
	}
	return c.pushes[len(c.pushes)-1].alias
}

// noteCollision follows the collision animation: the collision-animation states on push their aliases in the order they began and
// the ones that ended take theirs off (collisionStack.note). A state whose condition (m_buildWithCurrentPose, +0xf0) holds is not a push: the
// client's enter finishes it at once instead (0xcba9c1); one with no alias pushes nothing.
func (r *Runner) noteCollision() {
	if r.Gone {
		return
	}
	var scratch [2]collisionPush
	on := scratch[:0]
	for _, s := range r.Comp.StatesOf(collisionAnimation) {
		if !s.Active || s.Node.ClientOnly {
			continue
		}
		alias := data.GUID(data.Obj(s.Node.Field("m_anim"))["m_animAlias"])
		if alias != 0 && !expr.Truthy(s.EvalField("m_buildWithCurrentPose", false)) {
			on = append(on, collisionPush{begun: s.Begun, start: s.Start, alias: alias})
		}
	}
	slices.SortFunc(on, func(a, b collisionPush) int { return cmp.Compare(a.begun, b.begun) })
	r.coll.note(on, r.Comp.Now)
}

// CollisionClip is the collision animation playing: the alias on top of the pushes of the states on and how many seconds ago its clip
// began. The hulls stay in the last pose of the clip once it is over. False while no state on has pushed one (the hulls stand in the
// model's own pose).
func (r *Runner) CollisionClip() (alias uint64, elapsed float64, ok bool) {
	if r.coll.alias == 0 {
		return 0, 0, false
	}
	return r.coll.alias, float64(r.Comp.Now-r.coll.start) / 1000, true
}
