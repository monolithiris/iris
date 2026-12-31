// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"sort"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

func registerWaits(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &wait{Base: runtime.Base{State: s}} }, "STUStatescriptStateWait")
	r.State(func(s *runtime.State) runtime.Hooks { return &waitServerFrames{Base: runtime.Base{State: s}} }, "STUStatescriptStateWaitForServerFrames")
	r.State(func(s *runtime.State) runtime.Hooks { return &waitFrames{Base: runtime.Base{State: s}} }, "STUStatescriptStateWaitForCommandFrames")
	r.State(func(s *runtime.State) runtime.Hooks { return &anim{Base: runtime.Base{State: s}} }, "STUStatescriptStateAnim")
	r.State(func(s *runtime.State) runtime.Hooks { return &deferState{Base: runtime.Base{State: s}} }, "STUStatescriptStateDefer")
	r.State(func(s *runtime.State) runtime.Hooks { return &timed{Base: runtime.Base{State: s}} }, "STUStatescriptStateWaitForServer")
	r.State(func(s *runtime.State) runtime.Hooks { return &rewind{Base: runtime.Base{State: s}} }, "STUStatescriptStateHistoryRewinder")
}

// rewind is a rewind of the body (a recall): it lasts m_transitionDuration seconds (none = 0), a timer (param 2) that finishes
// it. Its way back, m_durationIntoPast seconds, goes to a world whose mover walks it (BodyMover).
type rewind struct {
	runtime.Base
	due int
}

func (r *rewind) OnEnter() {
	ms := 0
	if length := r.Field("m_transitionDuration"); length != nil {
		ms = secondsToMS(r.Evaluate(length, false))
	}
	r.due = r.Now() + max(ms, 0)
	r.TimerAt(max(ms, 0), 2, false)
	if mover, ok := r.Inst.Comp.World.(BodyMover); ok {
		if k := r.keeper(); k != nil {
			back := expr.Float(r.EvalField("m_durationIntoPast", false))
			if at, ok := k.place(back); ok {
				mover.Rewind(at, float64(max(ms, 0))/1000)
			}
		}
	}
}

// keeper is the history keeper the rewind's trail variable m_handle names (the handle {2, instance, state} the keeper wrote,
// as the client's begin finds it through); nil without one.
func (r *rewind) keeper() *historyKeeper {
	h, ok := r.EvalField("m_handle", false).(expr.Handle)
	if !ok || h.Kind != 2 {
		return nil
	}
	inst := r.Inst.Comp.Instance(h.Instance)
	if inst == nil {
		return nil
	}
	state := inst.State(h.State)
	if state == nil {
		return nil
	}
	k, _ := stateOf[*historyKeeper](state)
	return k
}

// OnEnd restores the health its keeper kept when the rewind finishes: the keeper is the state its trail variable m_handle
// names, and the health is the
// keeper's for the rewind's seconds back m_durationIntoPast (historyKeeper.restoreTo). At the end, before the end plug, so the graph's
// n48 reads the restored health and n51 counts it (0x1A). A rewind that is aborted restores nothing (HYPOTHESIS,
// gap-rewind-health). After commit fcd879dc.
//
// Then the ring is cut at the entry the rewind went back to, however the rewind ends: the client's end hands
// the seconds back to the keeper's ring, so a rewind asked soon after does not walk back
// through the path the first one left.
func (r *rewind) OnEnd(finished bool) {
	k := r.keeper()
	if k == nil {
		return
	}
	back := expr.Float(r.EvalField("m_durationIntoPast", false))
	if keeper, ok := r.Inst.Comp.World.(HealthKeeper); ok && finished {
		if to, ok := k.restoreTo(back); ok {
			keeper.RestorePools(r.Inst.Comp.Entity, to)
		}
	}
	k.cut(back)
}

// Payload is the time the rewind finishes: the client posts its own finish there.
func (r *rewind) Payload() runtime.Payload { return runtime.Payload{"due": r.due} }

func (r *rewind) Timer(param int) {
	if param == 2 {
		r.RequestFinish(0)
	}
}

// timed is STUStatescriptStateWaitForServer: a timer of m_actualDuration seconds, none = 0, at least one frame. When it
// comes due the state finishes, unless m_predictFinish is set and false. The client finishes it itself only when
// m_predictFinish is set; without it the end is the server's to send.
//
// The client's class finishes the state only in its slot +112 for the event of param 1 (: the node's +240, which the
// schema names m_predictFinish, must be set and true, then finishes it), so a stopwatch without m_predictFinish is ended
// by the server alone and the owner's client learns the end from the chunk that carries it: its sync manager applies a chunk
// before the command frame it predicts next and re-runs no mover step, so the states the end begins
// act on its body from the frame after the one whose command's datagram acknowledged that chunk. The world is told
// (UnpredictedEnder) and the mover keeps its mods until then (driver.BodyScript.EndInFlight), after
// commit 085b1968. MEASURED there, session 2026-10-16 07:19 (body 0x22's graph 0x20 n2 st1, no duration and no m_predictFinish):
// match A9CD, the server ended it at 3770 and the client at 3772, the frame whose command's datagram acknowledged chunk 407
// (CmFD 3770); match C63F, the server at 7889 and the client at 7900, the frame whose command's datagram acknowledged chunk 598
// (CmFD 7898) after the server's stall.
type timed struct{ runtime.Base }

// UnpredictedEnder is a world told when the server ended a state of an entity that the owner's client does not end itself (a
// stopwatch without m_predictFinish): the client takes the end from the chunk that carries it. queued is the component time (ms)
// the finish was queued at (OnBegin): the chunks from that frame on carry it (s178).
type UnpredictedEnder interface {
	EndedUnpredicted(entity uint32, graph, node, queued int)
}

// OnBegin follows the plug m_predictionSubgraphPlug (+0x120) before it arms the timer, as the client's begin does (on
// the node's +0x120, then the timer param 1); its end stops the states that plug began.
//
// Without m_predictFinish the end is the server's, and the owner's client takes it only as a finish event (s178): a chunk's events
// block makes code 0 a timer of param 1, code 1 a timer of its own param and code 2 a state op (+0x30 = 1, a
// finish); the timer of param 1 does nothing without m_predictFinish, and a later chunk that has the state off aborts
// it. So the server queues the finish itself at the due
// time, where the client's begin queues its timer: the chunks built while it waits carry it as code 2 at that time (capture:
// Instance.Timers sends a queued finish), and the client finishes the state as the server does, which begins its
// m_onFinishedPlug's states on the owner's client too (0B27 st37 -> n100, n99, st60 -> st44 with the slam's effect n102).
func (t *timed) OnBegin() {
	ms := 0
	if length := t.Field("m_actualDuration"); length != nil {
		ms = secondsToMS(t.Evaluate(length, false))
	}
	t.Inst.Follow(t.Node, "m_predictionSubgraphPlug", t.State)
	if t.Field("m_predictFinish") == nil {
		if t.endBeginsARewind() {
			t.Inst.Post(&runtime.Event{Time: t.Now() + max(ms, t.Inst.Comp.FrameMS), Kind: runtime.StateOp, State: t.State, Op: runtime.Finish,
				Transient: true})
			return
		}
		t.RequestServerFinish(max(ms, t.Inst.Comp.FrameMS))
		return
	}
	t.TimerAt(max(ms, t.Inst.Comp.FrameMS), 1, false)
}

func (t *timed) OnEnd(finished bool) {
	t.Inst.ExitSubgraph(t.Node, "m_predictionSubgraphPlug")
	if !finished || t.Field("m_predictFinish") != nil {
		return
	}
	if u, ok := t.Inst.Comp.World.(UnpredictedEnder); ok {
		queued := t.Start
		if t.endBeginsARewind() {
			queued = t.Now() // no chunk carried the finish (OnBegin): the first chunk with the state off is the one built now
		}
		u.EndedUnpredicted(t.Inst.Comp.Entity, t.Inst.Graph.Index, t.Node.Pos, queued)
	}
}

// endBeginsARewind reports whether the stopwatch's m_onEndPlug begins a rewind (STUStatescriptStateHistoryRewinder), whose finish
// then rides in no chunk (OnBegin): the owner's client takes the end from the first chunk with the state off, as before s178.
//
// A carried finish has the owner's client end the stopwatch itself and begin the rewind in a frame it predicts. The next C = 1
// chunk undoes that frame's records, and the undo of the rewind's begin runs the rewind's end (from
// ). That end cuts the history keeper's ring at the entry the rewind went back to,
// and no undo puts the ring back. The chunk then begins the rewind again (ss_delta_read_states, for a state it has on
// that the client has off), and that begin reads the cut ring: its newest entry is the first begin's landing, so it rewinds
// m_durationIntoPast from there, twice as far back as the server.
// MEASURED (issue #286, Tracer's 0x1A n4 n1, autotest at 100 ms under OW174_CORRECTION=always, probe on,
// , and the place setter, 2026-12-03): with the carried finish each recall began twice, the second
// from the chunk on the cut ring, and the client's trail ended at the place 6 s back (a teleport 4.3 s back, where the ring
// broke) while the server landed 3 s back; with the end taken from the chunk the rewind began once and the trail ended at the
// server's landing in 3 of 3 recalls.
func (t *timed) endBeginsARewind() bool {
	for _, link := range t.Node.Links("m_onEndPlug") {
		if n := t.Inst.Graph.Node(link.Pos); n != nil && n.Class == "STUStatescriptStateHistoryRewinder" {
			return true
		}
	}
	return false
}

// Timer is the timer of param 1 of a stopwatch with m_predictFinish: it finishes the state when the field is true.
func (t *timed) Timer(param int) {
	if param != 1 {
		return
	}
	finish := t.Field("m_predictFinish")
	if finish == nil || !expr.Truthy(t.Evaluate(finish, false)) {
		return
	}
	t.RequestFinish(0)
}

// wait is OnEnter: ms = R(timeout * 1000); 0 or less finishes now, else a timer (param 1) at now + ms.
// m_resetOnReentry (+256) re-arms on a re-entry; m_evaluateTimeoutDynamically (+257) re-evaluates the timeout every tick.
type wait struct {
	runtime.Base
	ms int
}

func (w *wait) OnEnter() { w.arm() }

func (w *wait) dynamic() bool { return data.Truthy(w.Field("m_evaluateTimeoutDynamically")) }

func (w *wait) arm() {
	w.ms = secondsToMS(w.EvalField("m_timeout", true))
	switch {
	case w.dynamic():
		w.Ticks()
		w.Tick()
	case w.ms <= 0:
		w.RequestFinish(0)
	default:
		w.TimerAt(w.ms, 1, false)
	}
}

// Reentry is slot 13: with m_resetOnReentry (+0x100) it drops the first timer of param 1 and calls OnEnter
// again. Every other queued event of the state stays, and the start time too: DoBeginState's path for
// a state already on calls slot 13 only, and +0x48 is written on the fresh path alone;
// OnEnter writes no start time on either branch, so a dynamic wait
// still counts from its first begin.
func (w *wait) Reentry() {
	if data.Truthy(w.Field("m_resetOnReentry")) {
		w.CancelTimer(1)
		w.arm()
	}
}

// A Holder is a state whose end can be put off: it lasts its whole time again from now.
type Holder interface{ Hold() }

// Hold implements Holder.
func (w *wait) Hold() {
	if !w.dynamic() && w.ms > 0 {
		w.CancelTimer(1)
		w.arm()
	}
}

func (w *wait) Timer(param int) {
	if param == 1 {
		w.RequestFinish(0)
	}
}

func (w *wait) Tick() {
	w.ms = secondsToMS(w.EvalField("m_timeout", true))
	if w.Now()-w.Start >= w.ms {
		w.RequestFinish(0)
	}
}

// waitServerFrames finishes after its number of server frames (unverified: one frame = one command frame).
type waitServerFrames struct{ runtime.Base }

func (w *waitServerFrames) OnEnter() {
	count := 1
	keys := make([]string, 0, len(w.Node.Fields))
	for key := range w.Node.Fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if value, ok := w.Node.Fields[key].(data.Object); ok {
			if class := data.Str(value["$"]); class == "STUConfigVarInt" || class == "STUConfigVarExpressionTyped" {
				count = expr.Int(w.Evaluate(value, false))
				break
			}
		}
	}
	w.RequestFinish(max(0, count) * w.Inst.Comp.FrameMS)
}

// waitFrames is the game's class for this node class: OnEnter
// sets the frame it finishes in, the component frame plus m_numFrames (node +0xE8, none = 0), and
// checks it at once; the tick asks for the finish once that frame is reached (unsigned); a re-entry
// starts it again only with m_resetOnReentry (node +0x100). That frame is its payload (a u32 of its property block).
type waitFrames struct {
	runtime.Base
	target int
}

func (w *waitFrames) OnEnter() {
	frames := 0
	if count := w.Field("m_numFrames"); count != nil {
		frames = expr.Int(w.Evaluate(count, false))
	}
	w.target = (w.Inst.Comp.Frame + frames) & 0xFFFFFFFF
	w.Ticks()
	w.Tick()
}

func (w *waitFrames) Reentry() {
	if data.Truthy(w.Field("m_resetOnReentry")) {
		w.OnEnter()
	}
}

func (w *waitFrames) Tick() {
	if w.target <= w.Inst.Comp.Frame&0xFFFFFFFF {
		w.RequestFinish(0)
	}
}

func (w *waitFrames) Payload() runtime.Payload { return runtime.Payload{"target": w.target} }

// anim is an animation. Its handle {kind 3, instance, state} is written to m_out_AnimID. With
// m_playOverDuration set, a timer at start + d follows m_onAnimFinishedPlug (animation finished) and the state
// finishes at start + d; m_keepActiveOnAnimEnd set keeps the timer and drops the finish, m_looping set drops both. m_clientAnimRemovesSelf
// does not hold the state: the recorded keys end such states at their duration. Without a duration it is the
// length of the clip the state's alias plays in the blend-tree sets applied on the component, else in its model's own set
// (animLength), times its speed; a duration under minAnimDuration plays the clip's length too where one is known (CODE: the
// setup takes +280, the duration, else the animator's length times the speed +272, both float32, after
// commit b1a43d5d). A state without m_playOverDuration plays for 0 s when no set answers its alias:
// the setup reads +280 through with the default 0.0, and a clip length <= 0 from
// leaves it, so an absent duration is a duration of 0, as a written one under minAnimDuration is (the
// generic idle loop of graph 0x2C5: n51's alias 0x43C is in no set of Wrecking Ball's, so it ends and n49 waits again).
// An entity with no set known at all (not even its model's) leaves such a state on, with a warning: the data is missing.
//
// A held anim that only the existence of an entity a volley makes can end (onlyAMadeEntityEnds) finishes at its
// duration all the same: the runtime makes no such entity, so it would never end.
type anim struct {
	runtime.Base
	playMS      int             // the time the state plays its clip over (OnEnter); PlayingClock
	loop        bool            // the state loops its clip (m_looping, OnEnter); PlayingLayer
	loopMS      int             // a looping state's clip length at its speed, 0 when not known; PlayingLayer
	start       float64         // m_startTime as OnEnter evaluated it: seconds, or a fraction of the play with startFraction; PlayingStart
	fraction    bool            // m_startTimeIsUnitTime: the start is a fraction of the play, not seconds; PlayingStart
	told        runtime.Payload // what observers are told of the clip (RemotePayload)
	toldCounter int
	toldStart   int
	join        []runtime.PayloadItem // JoinItems' last answer
}

// minAnimDuration is the least m_playOverDuration an Anim state plays for itself: CODE one under
// 0.00011920929 s (0 among them) gives way to its clip's length when the clip has one.
const minAnimDuration = 0.00011920929

func (a *anim) flag(name string) bool {
	cfg := a.Field(name)
	return cfg != nil && expr.Truthy(a.Evaluate(cfg, false))
}

func (a *anim) OnEnter() {
	if target, ok := expr.Lvalue(a.Field("m_out_AnimID")); ok {
		a.Inst.Write(target, true, expr.Handle{Kind: 3, Instance: a.Inst.ID, State: a.Index})
	}
	a.loop = a.flag("m_looping")
	a.start, a.fraction = 0, data.Truthy(a.Field("m_startTimeIsUnitTime"))
	if cfg := a.Field("m_startTime"); cfg != nil {
		a.start = expr.ToFloat(a.Evaluate(cfg, false), 0)
	}
	if a.loop {
		a.loopMS = 0
		if length, ok := a.animationLength(); ok {
			speed := 1.0
			if cfg := a.Field("m_speedScalar"); cfg != nil {
				speed = expr.ToFloat(a.Evaluate(cfg, false), 1)
			}
			a.loopMS = max(0, expr.RoundHalfAway(expr.F32(expr.F32(float64(length)*speed)*1000)))
		}
		return
	}
	duration := a.Field("m_playOverDuration")
	var seconds expr.Value
	if duration != nil {
		seconds = a.Evaluate(duration, false)
	}
	var ms int
	if duration != nil && expr.F32(expr.Float(seconds)) >= minAnimDuration {
		ms = max(0, secondsToMS(seconds))
	} else if length, ok := a.animationLength(); ok {
		speed := 1.0
		if cfg := a.Field("m_speedScalar"); cfg != nil {
			speed = expr.ToFloat(a.Evaluate(cfg, false), 1)
		}
		ms = max(0, expr.RoundHalfAway(expr.F32(expr.F32(float64(length)*speed)*1000)))
	} else if duration != nil {
		ms = max(0, secondsToMS(seconds))
	} else if a.Inst.Comp.AnimSets == [4]uint64{} {
		a.Inst.Comp.Warn().Once("anim", "an Anim state without m_playOverDuration on an entity with no known blend-tree set (not even its model's own) does not end on its own")
		return
	}
	a.playMS = ms
	a.TimerAt(ms, 1, false)
	if !a.flag("m_keepActiveOnAnimEnd") || onlyAMadeEntityEnds(a.Inst.Graph, a.Node) {
		a.RequestFinish(ms)
	}
}

// animationLength is the length (seconds) of the state's animation (m_anim) in the category it gives (m_animCategory)
// from the blend-tree sets applied on the component, else its model's own set (animLength).
func (a *anim) animationLength() (float32, bool) {
	var alias, category uint64
	if cfg := a.Field("m_anim"); cfg != nil {
		alias = literalGUID(a.State, cfg, "m_animAlias")
	}
	if cfg := a.Field("m_animCategory"); cfg != nil {
		category = literalGUID(a.State, cfg, "m_category")
	}
	return animLength(a.Inst.Comp.Graphs(), a.Inst.Comp.AnimSets, alias, category)
}

// literalGUID is the asset a config var gives: the field of a literal one (STUConfigVarAnimAlias m_animAlias,
// STUConfigVarAnimCategory m_category, which the evaluator does not compute), else what it evaluates to.
func literalGUID(s *runtime.State, cfg any, field string) uint64 {
	if o := data.Obj(cfg); o != nil {
		if g := data.GUID(o[field]); g != 0 {
			return g
		}
	}
	return assetOf(s.Evaluate(cfg, false))
}

var madeEntityEnds sync.Map // *graph.Node: bool

// onlyAMadeEntityEnds reports whether a graph ends a state only by aborting it (m_abortPlug) from conditions that ask
// whether an entity a volley makes exists: STUConfigVarGetEntityExists of a variable a volley's m_out_ProjectileID writes. No parent's
// subgraph lists the state and no state's begin excludes it.
func onlyAMadeEntityEnds(g *graph.Graph, n *graph.Node) bool {
	if known, ok := madeEntityEnds.Load(n); ok {
		return known.(bool)
	}
	made := map[expr.VarRef]bool{}
	for _, m := range g.Nodes {
		if ref, ok := expr.Dynamic(m.Field("m_out_ProjectileID")); ok && m.Class == "STUStatescriptStateWeaponVolley" {
			made[ref] = true
		}
	}
	aborts, other := 0, false
	for _, m := range g.Nodes {
		if m == nil || m == n {
			continue
		}
		for _, index := range data.Lst(m.Fields[runtime.ExclusiveStates]) {
			other = other || data.Int(index) == n.State
		}
		for _, plug := range m.Plugs() {
			for _, index := range data.Lst(plug["m_subgraphStateIndices"]) {
				other = other || data.Int(index) == n.State
			}
			for _, link := range graph.LinksOf(plug) {
				if link.Pos == n.Pos && link.Input == "m_abortPlug" {
					aborts++
					other = other || !asksMadeEntity(m.Field("m_condition"), made)
				}
			}
		}
	}
	ends := aborts > 0 && !other
	madeEntityEnds.Store(n, ends)
	return ends
}

// asksMadeEntity reports whether a condition asks whether the entity in one of the made variables exists.
func asksMadeEntity(cfg any, made map[expr.VarRef]bool) bool {
	switch x := cfg.(type) {
	case data.Object:
		if ref, ok := expr.Dynamic(x["m_entity"]); ok && x["$"] == "STUConfigVarGetEntityExists" && made[ref] {
			return true
		}
		for _, v := range x {
			if asksMadeEntity(v, made) {
				return true
			}
		}
	case data.List:
		for _, v := range x {
			if asksMadeEntity(v, made) {
				return true
			}
		}
	}
	return false
}

func (a *anim) Timer(param int) {
	if param == 1 {
		a.Inst.Follow(a.Node, "m_onAnimFinishedPlug", a.State)
	}
}

// Payload is the counter and, while the state plays a clip, the time since the clip began (ms), after
// commit 5daa1767, whose reading this is: the client's writer sends has_time when the
// state holds a clip handle and the time, clock - +560, when it is
// above 0. The play sets +560 = clock - the received time, so a receiver that plays the clip again for a new counter while
// the state stays on starts it that far in; a begin clears the time first
// . The handle is read here as the state naming a clip alias (the play's resolve, is not
// modelled; a time sent for a clip the receiver cannot resolve only sets +840, which the next begin clears).
func (a *anim) Payload() runtime.Payload {
	p := runtime.Payload{"counter": a.Counter}
	if a.playsClip() {
		p["clip"], p["time"] = true, max(0, a.Now()-a.Start)
	}
	return p
}

// PayloadItems is Payload as the list sorted by name (runtime.PayloadItemsOf), made with no map.
func (a *anim) PayloadItems() []runtime.PayloadItem {
	if a.playsClip() {
		return []runtime.PayloadItem{{Name: "clip", Value: true}, {Name: "counter", Value: a.Counter}, {Name: "time", Value: max(0, a.Now()-a.Start)}}
	}
	return []runtime.PayloadItem{{Name: "counter", Value: a.Counter}}
}

func (a *anim) playsClip() bool {
	if !a.Active {
		return false
	}
	cfg := a.Field("m_anim")
	return cfg != nil && literalGUID(a.State, cfg, "m_animAlias") != 0
}

// RemotePayload implements runtime.RemotePayloader: a clip is told once per begin and counter. A receiver reads the time only when it
// plays the clip, for a new counter, and the clip runs on its clock from there.
func (a *anim) RemotePayload() (runtime.Payload, bool) {
	if !a.playsClip() {
		return nil, false
	}
	if a.told == nil || a.toldCounter != a.Counter || a.toldStart != a.Start {
		a.told, a.toldCounter, a.toldStart = a.Payload(), a.Counter, a.Start
	}
	return a.told, true
}

// JoinItems is the clip as it stands, for a client that was not there at its begin. It gives when the clip began, and the frame that
// carries it makes the time since (statescript remoteFields): the time now made every body with a playing clip a changed snapshot each
// tick, with a run of its states copied (observers shareRuns): 19 KB a tick of a fight, MEASURED 2026-12-28, e2e TestPerfFight.
func (a *anim) JoinItems() []runtime.PayloadItem {
	if !a.playsClip() {
		return a.PayloadItems()
	}
	if i := a.join; i == nil || i[1].Value != a.Counter || i[2].Value != a.Start {
		a.join = []runtime.PayloadItem{{Name: "clip", Value: true}, {Name: "counter", Value: a.Counter}, {Name: "since", Value: a.Start}}
	}
	return a.join
}

// deferState runs its out plug (m_onDeferredPlug) and subgraph (m_deferredSubgraphPlug) in the deferred phase of the update, after the
// ticks. Its list is m_scope's: 0 the instance's, 1 the component's
// , 3 the world's tick list (
// list +0x210, runtime.Component.TickDeferred). Mode 2 (the same component's list +0x18, run before
// +0x210 by) has no data and stays on the instance list.
type deferState struct {
	runtime.Base
}

func (d *deferState) OnBegin() {
	priority := expr.Float(d.EvalField("m_priority", false))
	switch data.Int(d.Field("m_scope")) {
	case 1:
		d.Inst.Comp.AddDeferred(priority, d.Counter, d.State)
	case 3:
		d.Inst.Comp.AddTickDeferred(priority, d.Counter, d.State)
	default:
		d.Inst.AddDeferred(priority, d.Counter, d.State)
	}
}

func (d *deferState) Timer(param int) {
	if param == 1 {
		d.Inst.Follow(d.Node, "m_onDeferredPlug", d.State)
		if d.Active {
			d.Inst.Follow(d.Node, "m_deferredSubgraphPlug", d.State)
		}
	}
}

func (d *deferState) OnEnd(finished bool) {
	d.Inst.RemoveDeferred(d.State)
	d.Inst.Comp.RemoveDeferred(d.State)
	d.Inst.ExitSubgraph(d.Node, "m_deferredSubgraphPlug")
}
