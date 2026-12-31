// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"fmt"
	goruntime "runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
)

// flush runs the jobs taken (OW174_PARALLEL_SNAPSHOT): each body's snapshot and its jobs in the loop's order on one thread, the bodies
// on as many threads as it gets (helpers), then finishes the jobs in the loop's order. Every client and reel gets what it got with
// each job made in its place, because a body's snapshot and builds read and write only that body's component, its pairs' watches
// and streams, the Replica they run in, and what every match shares already behind its own locks (the graph data, the encoder, the
// per-graph caches, the segment stamps, whose values are only compared), and the loop's checks read nothing a build writes; what
// a job queues, keys and logs waits for the finish. A body for which that may not hold (risky) is built after the threads are
// done, one after another in the loop's order on the match's thread, so it runs beside no other build: what it reads of another
// entity (a variable whose links that entity's snapshot swaps and puts back, toldValue) is as the loop would have left it, and
// the bodies built before it, the ones after it in the loop too, read nothing its build writes. With fewer than two other bodies the tick runs its jobs here
// one by one in the loop's order, as the loop would have. A build's panic is raised again once the
// other jobs are finished: their chunks are on their streams, and a full frame recorded there but never queued would leave its
// watch waiting for good.
func (o *Observers) flush() {
	jobs := o.jobs
	defer func() { // the jobs stay in their places for the next tick's (put); past them nothing is held
		clear(jobs[len(jobs):max(len(jobs), min(o.jobsHeld, cap(jobs)))])
		o.jobs, o.jobsHeld = jobs[:0], len(jobs)
	}()
	if len(jobs) == 0 {
		return
	}
	tick := o.roster.Tick()
	// the jobs by the body's place, each place's in the loop's order, and where each place's begin: a unit of work each
	// a counting sort: places are small, and a stable sort of the jobs cost more than their snapshots' map reads
	places := 0
	for k := range jobs {
		places = max(places, jobs[k].place+1)
	}
	next := zeroed(o.next, places)
	for k := range jobs {
		next[jobs[k].place]++
	}
	starts, at := o.starts[:0], 0
	for p, n := range next {
		next[p] = at
		if n > 0 {
			starts = append(starts, at)
		}
		at += n
	}
	order := zeroed(o.order, len(jobs))
	for k := range jobs {
		p := jobs[k].place
		order[next[p]] = k
		next[p]++
	}
	o.next = next
	units := len(starts)
	starts = append(starts, len(order))
	o.order, o.starts = order, starts
	spread, late := o.spread[:0], o.late[:0]
	for u, at := range starts[:units] {
		if o.risky(jobs[order[at]].script.Comp) {
			late = append(late, u)
		} else {
			spread = append(spread, u)
		}
	}
	o.spread, o.late = spread, late
	if len(spread) < 2 {
		for k := range jobs {
			o.build(&o.Replica, &jobs[k], tick)
			o.finish(&jobs[k])
		}
		return
	}
	if o.kept == nil {
		o.kept = map[uint32]*serverOnlyKept{}
	}
	for _, at := range starts[:units] { // the helpers' snapshots find their entry (keep), so none writes the map
		if entity := jobs[order[at]].script.Comp.Entity; o.kept[entity] == nil {
			o.kept[entity] = &serverOnlyKept{}
		}
	}
	// the reel key heads the threads make nodes on (keyAhead), so none writes the map: once a body, not once a job (a job each viewer
	// and body; the map reads were 0.34 s of a 12-player 60 s fight bench's two runs). A second keyHeadOf of a body in a tick only
	// reads: the first swept the gone heads and made its own.
	headed := zeroed(o.headed, places) // by place, the body whose head is made, plus 1 (0: none yet)
	for k := range jobs {
		j := &jobs[k]
		if _, ok := j.viewer.(ReelKeyer); ok && headed[j.place] != uint64(j.w.Body)+1 {
			o.keyHeadOf(j.w.Body)
			headed[j.place] = uint64(j.w.Body) + 1
		}
	}
	o.headed = headed
	f := &fanOut{done: make(chan struct{})}
	f.left.Store(int32(len(spread)))
	work := func(r *Replica) {
		for i := int(f.next.Add(1)) - 1; i < len(spread); i = int(f.next.Add(1)) - 1 {
			u := spread[i]
			fetchStreams(jobs, order[starts[u]:starts[u+1]])
			for _, k := range order[starts[u]:starts[u+1]] {
				o.buildKept(r, &jobs[k], tick)
			}
			if f.left.Add(-1) == 0 {
				close(f.done)
			}
		}
	}
	helpers := 0
	for ; helpers < min(len(spread)-1, maxHelpers) && takeHelper(); helpers++ {
		if helpers == len(o.helpers) {
			o.helpers = append(o.helpers, &Replica{graphs: o.graphs, encoder: o.encoder, reuse: o.reuse, helper: true,
				helperShares: map[*driver.Snapshot]*snapShared{}})
		}
		r := o.helpers[helpers]
		r.kept = o.kept
		clear(r.helperShares)
		r.setShared(r.helperShares)
		go func() {
			defer giveHelper()
			work(r)
		}()
	}
	work(&o.Replica)
	<-f.done // a helper that comes late finds no body left and touches nothing
	if helpers > 0 {
		o.Spread++
		if len(late) > 0 {
			o.Late++
		}
	}
	for _, r := range o.helpers[:helpers] {
		for snap, share := range r.helperShares { // a body's snapshots are its own: no key is in two maps
			o.shared[snap] = share
		}
		r.setShared(nil)
	}
	for _, u := range late {
		for _, k := range order[starts[u]:starts[u+1]] {
			o.buildKept(&o.Replica, &jobs[k], tick)
		}
	}
	var raised any
	for k := range jobs {
		if jobs[k].panic != nil {
			if raised == nil {
				raised = jobs[k].panic
			}
			continue
		}
		o.finish(&jobs[k])
	}
	if raised != nil {
		panic(raised)
	}
}

// fanOut is one flush's bodies: the next to take and how many are not built yet.
type fanOut struct {
	next, left atomic.Int32
	done       chan struct{}
}

// fetchStreams is runtime.FetchVars of the streams of a body's jobs: they lie apart in memory, and most frames read them to send nothing.
//
//go:noinline
func fetchStreams(jobs []frameJob, order []int) (sum int) {
	for _, k := range order {
		sum += jobs[k].w.stream.Last()
	}
	return sum
}

// buildKept is build with a panic kept in the job.
func (o *Observers) buildKept(r *Replica, j *frameJob, tick int) {
	defer func() {
		if v := recover(); v != nil {
			j.panic = fmt.Sprintf("%v (building frames in a spread tick: %s)", v, debug.Stack())
		}
	}()
	o.build(r, j, tick)
	o.keyAhead(j, tick)
}

// keyAhead makes the job's reel key node (reelKey's keyNodeOf) on its body's thread, which runs the body's jobs in the order finish
// keys them in, on the head flush made for the body: the node is a walk of the body's tables, finish runs on the match's thread
// alone, and it was the most of finish's time.
func (o *Observers) keyAhead(j *frameJob, tick int) {
	if _, ok := j.viewer.(ReelKeyer); !ok || j.err != nil {
		return
	}
	s := j.w.stream
	if s.Last() == 0 || s.Last() == j.w.keyLast {
		return
	}
	if snap := s.LastSent(); snap != nil {
		j.keyNode = o.keyHeads[j.w.Body].nodeOf(o, snap, tick)
	}
}

// distinct reports whether no two bodies with a script share their entity (a watch's key) or their script's entity (a component, and
// its snapshot's key, Replica.kept).
func (o *Observers) distinct(bodies []Body) bool {
	if o.entities == nil {
		o.entities = map[uint64]bool{}
	}
	clear(o.entities)
	for _, b := range bodies {
		s := b.Script()
		if s == nil {
			continue
		}
		body, script := uint64(b.Entity()), uint64(s.Comp.Entity)|1<<32
		if o.entities[body] || o.entities[script] {
			return false
		}
		o.entities[body], o.entities[script] = true, true
	}
	return true
}

// graphRisk is what a snapshot of an instance of a graph may do past its body's component (Replica.Snapshot): a site whose condition
// it evaluates (statescript.ClientValueIn's holds), and the states that, while on, evaluate a config var or cast into the world as
// their output or payload is read (the VM may read other entities, draw from the game's random stream, ask the world) or warn of a
// class with no payload (a log line every body shares).
type graphRisk struct {
	conditional bool
	on          []int // m_states indexes of the states risky while on
	begun       []int // and of those risky once they began (a StEC state is sent off too): a StEC class with no payload
}

// lazyOutputs are the state classes whose output is worked out when it is read: ValidateWidth and ValidateColumnHeight cast (probes.go),
// Leap evaluates its fields (leap.go), and so does LimitAim, unless it read its yaw at its begin (m_behavior) or links no variable
// (viewlock.go).
var lazyOutputs = map[string]func(n *graph.Node) bool{
	stuname.STUStatescriptStateValidateWidth:        func(*graph.Node) bool { return true },
	stuname.STUStatescriptStateValidateColumnHeight: func(*graph.Node) bool { return true },
	stuname.STUStatescriptStateLaunchVelocity:       func(*graph.Node) bool { return true },
	stuname.STUStatescriptStateLimitAim: func(n *graph.Node) bool {
		_, links := expr.Lvalue(n.Field(stuname.M_out_BaseYawInDegreesWS))
		return links && !data.Truthy(n.Fields[stuname.M_behavior])
	},
}

// animClass plays a clip whose alias, when it is no literal, its payload evaluates (nodes.anim.playsClip, literalGUID).
const animClass = "STUStatescriptStateAnim"

// graphRisks are riskOf's answers for every match of the process: each match worked them out again at its first round's start.
var graphRisks sync.Map // riskKey -> *graphRisk

type riskKey struct {
	encoder *statescript.Encoder
	graph   *graph.Graph
}

// riskOf is g's graphRisk, worked out once.
func (o *Observers) riskOf(g *graph.Graph) *graphRisk {
	if risk := o.risks[g]; risk != nil {
		return risk
	}
	if o.risks == nil {
		o.risks = map[*graph.Graph]*graphRisk{}
	}
	key := riskKey{o.encoder, g}
	if got, ok := graphRisks.Load(key); ok {
		o.risks[g] = got.(*graphRisk)
		return got.(*graphRisk)
	}
	risk := &graphRisk{conditional: statescript.SitesOf(g).Conditional()}
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		if lazy := lazyOutputs[n.Class]; lazy != nil && lazy(n) {
			risk.on = append(risk.on, n.State)
		}
	}
	for _, n := range g.RemoteStates() {
		switch {
		case o.encoder.FamilyOfNode(n) == "unknown" && o.encoder.STECOfNode(n):
			risk.begun = append(risk.begun, n.State)
		case o.encoder.FamilyOfNode(n) == "unknown",
			n.Class == animClass && n.Fields["m_anim"] != nil && data.GUID(data.Obj(n.Fields["m_anim"])["m_animAlias"]) == 0:
			risk.on = append(risk.on, n.State)
		}
	}
	graphRisks.Store(key, risk)
	o.risks[g] = risk
	return risk
}

// risky reports whether a body may reach past its component as its snapshot is taken (graphRisk), or has an instance whose
// parent or the instance it reads one level up (a per-target section's) is another entity's: its states may watch that entity's
// variables, whose links its snapshot reads (driver.readsDynamic) while that entity's snapshot swaps them (toldValue).
func (o *Observers) risky(comp *runtime.Component) bool {
	if LateForTest != nil && LateForTest(comp.Entity) {
		return true
	}
	for _, inst := range comp.Instances() {
		if inst.Parent != nil && inst.Parent.Comp != comp || inst.Above != nil && inst.Above.Comp != comp {
			return true
		}
		risk := o.riskOf(inst.Graph)
		if risk.conditional {
			return true
		}
		for _, index := range risk.on {
			if s := inst.MadeState(index); s != nil && s.Active {
				return true
			}
		}
		for _, index := range risk.begun {
			if s := inst.MadeState(index); s != nil && (s.Active || s.Counter != 0) {
				return true
			}
		}
	}
	return false
}

// LateForTest, when set, makes the bodies of the script entities it answers true for risky: a test builds them after the threads
// with nothing else changed (TestParallelSnapshotSendsTheSameBytes).
var LateForTest func(entity uint32) bool

// maxHelpers bounds the helpers of one flush: a tick's frames are about a millisecond of work.
const maxHelpers = 3

// helping holds a token for each helper that builds frames (flush), of every match together: one per thread but one.
var helping = sync.OnceValue(func() chan struct{} { return make(chan struct{}, max(goruntime.GOMAXPROCS(0)-1, 0)) })

func takeHelper() bool {
	select {
	case helping() <- struct{}{}:
		return true
	default:
		return false
	}
}

func giveHelper() { <-helping() }
