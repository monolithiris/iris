// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// hookWorld is a world for the grapple: an eye that looks along +z, a wall across +z at wallZ (0: none) that is the map's own
// geometry or the map object wall standing at frame, and a sweep that meets sweepHit when it sweeps a segment (the fan's).
type hookWorld struct {
	runtime.BaseWorld
	wallZ    float64
	wall     uint32
	frame    expr.Frame
	sweepHit *nodes.SweepResult
	sweeps   []nodes.SweepQuery
}

var hookEye = expr.Vec3{Y: 1.5}

func (w *hookWorld) Aim(uint32) (expr.Vec3, expr.Vec3, bool) { return hookEye, expr.Vec3{Z: 1}, true }

func (w *hookWorld) CastRay(q nodes.RayQuery) nodes.RayResult {
	r := nodes.RayResult{Ran: true}
	if w.wallZ == 0 || q.End.Z == q.Origin.Z || (q.Origin.Z-w.wallZ)*(q.End.Z-w.wallZ) > 0 {
		return r
	}
	t := (w.wallZ - q.Origin.Z) / (q.End.Z - q.Origin.Z)
	r.Hit, r.Entity, r.Normal = true, w.wall, expr.Vec3{Z: -1}
	r.Point = expr.Vec3{X: q.Origin.X + t*(q.End.X-q.Origin.X), Y: q.Origin.Y + t*(q.End.Y-q.Origin.Y), Z: w.wallZ}
	return r
}

func (w *hookWorld) Sweep(q nodes.SweepQuery) nodes.SweepResult {
	w.sweeps = append(w.sweeps, q)
	if w.sweepHit != nil && len(q.Points) == 2 {
		return *w.sweepHit
	}
	return nodes.SweepResult{Ran: true}
}

func (w *hookWorld) EntityFrame(entity uint32) (expr.Frame, bool) {
	if w.wall != 0 && entity == w.wall {
		return w.frame, true
	}
	return expr.Frame{}, false
}

// The variables of graph 0x5A's hook: the head, the hook, the direction, the normal, the caught flag, the point, the world's normal
// and the entity met.
const hookHead, hookHook, hookDir, hookNormal, hookCaught, hookPoint, hookWorldNormal, hookEntity = 431, 432, 433, 434, 435, 1179, 2822, 38

// hookRig is a grapple of 20 m at 40 m/s (graph 0x5A n1's numbers) with the fields given, begun at the end of frame 0.
func hookRig(t *testing.T, world runtime.World, fields string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	c, inst := rigOn(t, world, []int{0}, stateNode(0, stuname.STUStatescriptStateExtender, `, "m_speed": `+floatVar(40)+`, "m_maxDistance": `+floatVar(20)+
		`, "m_out_Pos": `+dynamicVar(hookHead)+`, "m_out_VisualPos": `+dynamicVar(hookHook)+`, "m_out_TravelDir": `+dynamicVar(hookDir)+
		`, "m_out_CollisionNorm": `+dynamicVar(hookNormal)+`, "m_out_IsAccepted": `+dynamicVar(hookCaught)+`, "m_out_PosWS": `+dynamicVar(hookPoint)+
		`, "m_out_CollisionNormWS": `+dynamicVar(hookWorldNormal)+`, "m_out_CollisionEntity": `+dynamicVar(hookEntity)+fields))
	inst.State(0).Begin(0)
	if !inst.State(0).Active {
		t.Fatal("the grapple did not begin")
	}
	return c, inst
}

// flyUntil runs frames from 1 until the grapple ends; the frame it ended in (0: not by the last).
func flyUntil(c *runtime.Component, inst *runtime.Instance, last int) int {
	for f := 1; f <= last; f++ {
		c.RunFrame(f, nil)
		if !inst.State(0).Active {
			return f
		}
	}
	return 0
}

func vecNear(v expr.Value, want expr.Vec3) bool {
	got, ok := v.(expr.Vec3)
	return ok && math.Abs(got.X-want.X) < 1e-3 && math.Abs(got.Y-want.Y) < 1e-3 && math.Abs(got.Z-want.Z) < 1e-3
}

// The hook flies along the view at its speed and catches the wall its ray meets when the run reaches it (the tick: begun
// at 15 ms, the run at the end of frame 16 is 256 ms, 10.24 m, past the wall 10 m out), and the end puts the catch in the space of
// the map object it met: the head and the hook in the object's frame, the point and the world's normal in the world,
// the entity the object. Without the model the state never ended.
func TestTheHookFliesAndCatchesTheWallItsRayMeets(t *testing.T) {
	t.Parallel()
	const wall uint32 = 0x80000500
	world := &hookWorld{wallZ: 10, wall: wall, frame: expr.YawFrame(expr.Vec3{X: 2, Z: 10}, math.Pi/2)}
	c, inst := hookRig(t, world, "")
	if got := flyUntil(c, inst, 40); got != 16 {
		t.Fatalf("the hook ended in frame %d, want 16 (10 m at 40 m/s from 15 ms)", got)
	}
	if v := varOf(inst, hookCaught); v != true {
		t.Errorf("caught %#v, want true", v)
	}
	at := expr.Vec3{Y: 1.5, Z: 10}
	local := world.frame.ToLocal(at)
	for _, id := range []int{hookHead, hookHook} {
		if !vecNear(varOf(inst, id), local) {
			t.Errorf("variable %d %#v, want the catch in the wall's frame %v", id, varOf(inst, id), local)
		}
	}
	if !vecNear(varOf(inst, hookPoint), at) {
		t.Errorf("the point %#v, want %v in the world", varOf(inst, hookPoint), at)
	}
	if !vecNear(varOf(inst, hookWorldNormal), expr.Vec3{Z: -1}) {
		t.Errorf("the world's normal %#v, want (0, 0, -1)", varOf(inst, hookWorldNormal))
	}
	if !vecNear(varOf(inst, hookNormal), world.frame.TurnToLocal(expr.Vec3{Z: -1})) {
		t.Errorf("the normal %#v, want it in the wall's frame", varOf(inst, hookNormal))
	}
	if e, ok := varOf(inst, hookEntity).(expr.Entity); !ok || e.ID != wall {
		t.Errorf("the entity %#v, want the wall %#x", varOf(inst, hookEntity), wall)
	}
}

// A hook whose ray meets nothing flies its whole length and ends where the run passes it (512 ms at the end of frame 32, 20.48 m),
// its head where it has flown and caught 0.
func TestTheHookThatMeetsNothingEndsAtItsLength(t *testing.T) {
	t.Parallel()
	c, inst := hookRig(t, &hookWorld{}, "")
	if got := flyUntil(c, inst, 60); got != 32 {
		t.Fatalf("the hook ended in frame %d, want 32 (20 m at 40 m/s from 15 ms)", got)
	}
	if v := varOf(inst, hookCaught); v != false {
		t.Errorf("caught %#v, want false", v)
	}
	// the miss writes the head back as the client's unguarded read answers it at the end: the getter, the throw's
	// start plus the run
	if !vecNear(varOf(inst, hookHead), expr.Vec3{Y: 1.5, Z: 20.48}) {
		t.Errorf("the head %#v, want the start plus the run (0, 1.5, 20.48)", varOf(inst, hookHead))
	}
	// the end's common tail writes the point back as the miss path read it: unset, the zero vector
	if v, ok := varOf(inst, hookPoint).(expr.Vec3); !ok || v != (expr.Vec3{}) {
		t.Errorf("the point %#v, want the zero vector a miss writes", varOf(inst, hookPoint))
	}
}

// A main ray that meets nothing hands the catch to the fan (graph 0x14E4 n1's four sweeps 0.3 m out): its first offset is the
// direction crossed with the up, the sweep takes a shape it starts in contact with, and the sweep's hit halfway along the 20 m ray
// is caught at 10 m.
func TestTheFanCatchesWhatTheMainRayMisses(t *testing.T) {
	t.Parallel()
	world := &hookWorld{sweepHit: &nodes.SweepResult{Ran: true, Hit: true, Fraction: 0.5, Point: expr.Vec3{X: -0.3, Y: 1.5, Z: 10},
		Normal: expr.Vec3{Z: -1}}}
	c, inst := hookRig(t, world, `, "m_extraCasts": `+intVar(4)+`, "m_extraCastRadius": `+floatVar(0.3)+`, "m_instantSolve": `+boolVar(1))
	if got := flyUntil(c, inst, 60); got != 16 {
		t.Fatalf("the hook ended in frame %d, want 16 (the fan's hit 10 m out)", got)
	}
	if v := varOf(inst, hookCaught); v != true {
		t.Errorf("caught %#v, want true", v)
	}
	if !vecNear(varOf(inst, hookHead), expr.Vec3{X: -0.3, Y: 1.5, Z: 10}) {
		t.Errorf("the head %#v, want the fan's hit", varOf(inst, hookHead))
	}
	if len(world.sweeps) == 0 {
		t.Fatal("the fan swept nothing")
	}
	first := world.sweeps[0]
	if len(first.Points) != 2 || !vecNear(first.Points[1], expr.Vec3{X: -0.3}) || !first.Touching {
		t.Errorf("the first sweep %+v, want the segment to (-0.3, 0, 0) taking what it starts in contact with", first)
	}
}

// A hook of length 0 arrives at its first tick, its run 0 at its end 0,
// catching nothing; before, the begin left such a state plain and it never ended.
func TestTheHookOfNoLengthEndsAtItsFirstTick(t *testing.T) {
	t.Parallel()
	c, inst := hookRig(t, &hookWorld{wallZ: 10}, `, "m_maxDistance": `+floatVar(0))
	if got := flyUntil(c, inst, 5); got != 1 {
		t.Fatalf("the hook ended in frame %d, want 1", got)
	}
	if v := varOf(inst, hookCaught); v != false {
		t.Errorf("caught %#v, want false", v)
	}
}

// A world that gives no aim cannot throw the hook: the state stays on plain and its end writes nothing (vm's begin, after
// commit c6a7e5c6), where it ended at once.
func TestTheHookOfAWorldWithNoAimStaysOnPlain(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0}, stateNode(0, stuname.STUStatescriptStateExtender, `, "m_speed": `+floatVar(40)+
		`, "m_maxDistance": `+floatVar(20)+`, "m_out_IsAccepted": `+dynamicVar(hookCaught)))
	inst.State(0).Begin(0)
	if got := flyUntil(c, inst, 5); got != 0 {
		t.Fatalf("the state ended in frame %d, want it on", got)
	}
	if v := varOf(inst, hookCaught); v != nil {
		t.Errorf("caught %#v, want it unwritten", v)
	}
}

// attachWorld is a hook world whose attach test refuses the entities it lists (nodes.AttachTester).
type attachWorld struct {
	hookWorld
	refused map[uint32]bool
	asked   []uint32
}

func (w *attachWorld) PassesAttachFilter(_ *runtime.Instance, filter data.Object, entity uint32) bool {
	if filter == nil {
		panic("the attach test was asked with no filter")
	}
	w.asked = append(w.asked, entity)
	return !w.refused[entity]
}

// The hook catches what its ray meets by the client's attach test (after commits 395eeed9 and
// 6acc88d3): the map's own geometry always, an entity when it passes the state's filter m_hitEntityAcceptFilter (the hook's: none of the tag
// 0x0D60000000000356, which the kill volumes carry), asked of the world. A claw whose rope's sweep is off takes the attach test of
// its hit at the arrival.
func TestTheHookAttachesToWhatItsAttachFilterLetsThrough(t *testing.T) {
	t.Parallel()
	filter := `{"$": "STUConfigVarFilter", "m_acceptBitmask": 1073741823, "m_rejectTargetTags": {"$": "STUConfigVarTargetTag", "m_targetTag": "0x0D60000000000356"}}`
	for _, c := range []struct {
		name    string
		entity  uint32
		refused bool
		caught  bool
	}{
		{"the map", 0, false, true},
		{"an object the filter lets through", 0x80000010, false, true},
		{"a kill volume", 0x80000020, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			world := &attachWorld{hookWorld: hookWorld{wallZ: 10, wall: c.entity}, refused: map[uint32]bool{c.entity: c.refused}}
			cmp, inst := hookRig(t, world, `, "m_instantSolve": `+boolVar(1)+`, "m_hitEntityAcceptFilter": `+filter)
			if got := flyUntil(cmp, inst, 40); got != 16 {
				t.Fatalf("the hook ended in frame %d, want 16", got)
			}
			if v := varOf(inst, hookCaught); v != c.caught {
				t.Errorf("caught %#v, want %v", v, c.caught)
			}
			if c.entity == 0 && len(world.asked) > 0 {
				t.Errorf("the map's own geometry was asked of the filter: %v", world.asked)
			}
			if c.entity != 0 && len(world.asked) == 0 {
				t.Error("the entity was never asked of the filter")
			}
		})
	}
}

// chunkWorld is a hook world whose client applied the chunk of the hook's begin at a frame (applied; 0: not yet), maybe
// undecidedly, and that keeps what it was told to correct the owner for (nodes.UndecidedCorrector).
type chunkWorld struct {
	hookWorld
	applied   int
	undecided bool
	corrected map[int][]string // by the frame it was told in
	frame     int
}

func (w *chunkWorld) AppliedAt(frame int) (nodes.Applied, bool) {
	return nodes.Applied{Frame: w.applied, Undecided: w.undecided}, w.applied > 0 && frame <= 0
}

func (w *chunkWorld) CorrectUndecided(cause nodes.UndecidedCause) {
	if w.corrected == nil {
		w.corrected = map[int][]string{}
	}
	w.corrected[w.frame] = append(w.corrected[w.frame], cause.What+": "+cause.Detail)
}

// The tick reads the head under the getter's guard, so it casts from the head variable's own value, the
// throw's start, for the whole flight, whatever frame the client applied the chunk of the begin in, decided or not, and nothing
// is corrected (D44). The wall 8 m away is reached at frame 13 (8.32 m at 208 ms from 15 ms). LIVE (2026-11-13, 5 Widowmaker
// flights): the client's #431 stayed at the throw's start until the end, and the server that moved the start at the apply frame
// (vm's recache) ended every pull one or two frames early.
func TestTheHooksTickCastsFromTheThrowsStartWhateverFrameTheBeginWasAppliedIn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		applied   int
		undecided bool
	}{
		{"applied at frame 3", 3, false},
		{"applied at frame 3, undecided", 3, true},
		{"not acknowledged", 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := &chunkWorld{hookWorld: hookWorld{wallZ: 8}, applied: c.applied, undecided: c.undecided}
			cmp, inst := hookRig(t, w, `, "m_instantSolve": `+boolVar(1))
			ended := 0
			for frame := 1; frame <= 40; frame++ {
				w.frame = frame
				cmp.RunFrame(frame, nil)
				if !inst.State(0).Active {
					ended = frame
					break
				}
				if v := varOf(inst, hookHead); !vecNear(v, hookEye) {
					t.Fatalf("the head is %v in frame %d, want the throw's start", v, frame)
				}
			}
			if ended != 13 {
				t.Errorf("the flight ended in frame %d, want 13", ended)
			}
			if !vecNear(varOf(inst, hookPoint), expr.Vec3{Y: 1.5, Z: 8}) {
				t.Errorf("the point is %v, want the wall's (0, 1.5, 8)", varOf(inst, hookPoint))
			}
			if len(w.corrected) != 0 {
				t.Errorf("corrected %v, want nothing", w.corrected)
			}
		})
	}
}

// The hook output is the getter's at each tick: the hand, which is the start in
// a world that poses no hand, plus the direction times the run, 16 ms more each frame from the begin at 15 ms (0.64 m at 40 m/s).
func TestTheHookFollowsTheGetterAtEachTick(t *testing.T) {
	t.Parallel()
	w := &chunkWorld{hookWorld: hookWorld{wallZ: 8}, applied: 3}
	cmp, inst := hookRig(t, w, `, "m_instantSolve": `+boolVar(1))
	for frame := 1; frame <= 40; frame++ {
		cmp.RunFrame(frame, nil)
		if !inst.State(0).Active {
			break
		}
		if want := (expr.Vec3{Y: 1.5, Z: 0.64 * float64(frame)}); !vecNear(varOf(inst, hookHook), want) {
			t.Fatalf("the hook is %v in frame %d, want %v", varOf(inst, hookHook), frame, want)
		}
	}
}

// A hook that meets nothing writes the head and the hook back as the client's unguarded reads answer them at its end
// : the getter's, the throw's start plus the run at the end (20.48 m), whatever frame the begin was applied
// in. wb10's live row (20261031-141609-claw_nobot, #431 6.2 m out) was taken while the server sent the bindings with flag A clear.
func TestTheMissWritesTheGettersHeadAndHookAtItsEnd(t *testing.T) {
	t.Parallel()
	w := &chunkWorld{hookWorld: hookWorld{}, applied: 3}
	cmp, inst := hookRig(t, w, "")
	if got := flyUntil(cmp, inst, 60); got != 32 {
		t.Fatalf("the hook ended in frame %d, want 32", got)
	}
	want := expr.Vec3{Y: 1.5, Z: 20.48}
	if v := varOf(inst, hookHead); !vecNear(v, want) {
		t.Errorf("the head %v, want %v (the start plus the run)", v, want)
	}
	if v := varOf(inst, hookHook); !vecNear(v, want) {
		t.Errorf("the hook %v, want %v (the getter at the end)", v, want)
	}
}
