// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/settle"
)

// Snapshot is the body as the client should have it after the last frame run, which a frame then carries
// (runtime.Component.Sending).
func (b *BodyScript) Snapshot() *Snapshot {
	defer b.Comp.Sending()
	snap := b.captured
	b.captured = nil
	if snap == nil {
		snap = b.capture()
	}
	b.trace.Note(b.Frame, snap)
	return snap
}

// NoteSnapshot logs the states of a snapshot built for the body's observers (OW174_STATE_TRACE=on), as Snapshot does for the
// owner's frames: a hero bot has no owner, so without it its states were never traced.
func (b *BodyScript) NoteSnapshot(snap *Snapshot) { b.trace.Note(b.Frame, snap) }

// capture is the state the client is meant to hold right now. Unlike Snapshot it changes nothing: no instance counts as sent
// and no state is traced.
func (b *BodyScript) capture() *Snapshot {
	// the maps start at the size the last capture reached: a body's counts change little between frames, and growing a map
	// from empty rehashed it several times per capture
	var snap *Snapshot
	var eventLists map[int][]statescript.EventWire
	spare := b.spareCapture
	b.spareCapture = nil
	if spare == nil {
		spare = b.Stream.takeRoom()
	}
	if spare != nil {
		clear(spare.Instances)
		eventLists = spare.Events
		clear(eventLists)
		*spare = Snapshot{
			K: b.Frame, Instances: spare.Instances, Vars: TableOf(spare.Vars.flat[:0]), States: TableOf(spare.States.flat[:0]), VarRuns: spare.VarRuns[:0],
			bindings: spare.bindings[:0], eventWires: spare.eventWires[:0], captured: true,
		}
		snap = spare
	} else {
		snap = &Snapshot{
			K:         b.Frame,
			captured:  true,
			Instances: make(map[int]InstanceInfo, b.capHint[0]),
			Vars:      TableOf(make(Table[VarKey, SnapVar], 0, b.capHint[1])),
			States:    TableOf(make(Table[StateKey, StateInfo], 0, b.capHint[2])),
		}
	}
	// a table a few entries short is made again at twice the size, so one gets an eighth more than the last capture filled: 5 KB a
	// tick of a fight (MEASURED 2026-12-28, e2e TestPerfFight at 60 s)
	roomy := func(n int) int { return n + n/8 + 4 }
	defer func() { b.capHint = [3]int{len(snap.Instances), roomy(snap.Vars.Len()), roomy(snap.States.Len())} }()
	b.fillWaitingPrereqs() // before any variable is put: a kept capture and a fresh one must both carry the filled values
	// The entity's first: owner 0 sorts before every instance, so the table stays in key order as it fills and only each instance's run needs sorting.
	if seg := b.entitySegment; seg.holdsEntity(b) && !snapCheck {
		AppendVars(&snap.Vars.flat, seg.entries)
		keptEnd := snap.Vars.Len()
		for _, v := range seg.linked { // their linked states' outputs change with no write
			b.addVar(snap, 0, v, nil)
		}
		if snap.Vars.Len() != keptEnd {
			snap.Vars.flat.sortRun()
		}
		snap.stampRun(0, seg)
	} else {
		vars := b.Comp.EntityVarsByID()
		memo := &b.entityMemo
		memo.take(vars, [3]uint64{b.Comp.Structure, ruleWord(b.entitySent), uint64(len(b.serverOnly))}) // holdsEntity's rules
		runtime.FetchVars(vars)
		for i, v := range vars {
			if !memo.reuse(snap, 0, i, v) {
				from := snap.Vars.Len()
				b.addVar(snap, 0, v, nil)
				memo.note(snap, from, i, v, true) // the entity's: no graph's sites, no made-entity variable
			}
		}
		fresh := newEntitySegment(b, snap.Vars.flat, seg)
		if snapCheck && seg.holdsEntity(b) {
			seg.checkAgainst(fresh, "the entity")
			fresh.stamp = seg.stamp // the same entries (see VarSegment.KeepStamp)
		}
		b.entitySegment = fresh
		snap.stampRun(0, fresh)
	}
	for _, inst := range b.Comp.Instances() {
		if inst.Unsent() {
			continue // a for-each element's scope, or a section child no mirror names: each client makes its own (runtime.Instance.Told)
		}
		cache, _ := inst.CaptureCache.(*captureCache)
		if cache == nil {
			cache = &captureCache{made: ownersMadeVars(inst.Graph), sites: statescript.SitesOf(inst.Graph), proxy: IndexProxyOf(inst)}
			cache.outputs, cache.own = b.keptIn(inst.Graph)
			if inst.Parent != nil { // an instance's parent never changes, and no reader writes through the pointer
				cache.parent = &[2]int{inst.Parent.ID, inst.ParentState}
			}
			inst.CaptureCache = cache
		}
		snap.Instances[inst.ID] = InstanceInfo{Graph: inst.Graph.Index, Parent: cache.parent, Owner: WireOwner(inst), IndexProxy: cache.proxy}
		outputs, own, made := cache.outputs, cache.own, cache.made
		varsFrom := snap.Vars.Len()
		seg := cache.vars
		if seg.holds(inst) && !snapCheck {
			AppendVars(&snap.Vars.flat, seg.entries)
			keptEnd := snap.Vars.Len()
			for _, v := range seg.linked { // their linked states' outputs change with no write
				if !outputs[v.ID] && !own[v.ID] && !OwnerBound(inst, v) {
					b.putOwnersVar(snap, inst.ID, v, made)
				}
			}
			if snap.Vars.Len() != keptEnd {
				snap.Vars.flat[varsFrom:].sortRun()
			}
			snap.stampRun(inst.ID, seg)
		} else {
			vars := inst.VarsByID()
			memo := &cache.memo
			memo.take(vars, [3]uint64{uint64(inst.Owner), ruleWord(inst.OwnerWritten())}) // OwnerBound's, as holds compares them
			for i, v := range vars {
				if memo.reuse(snap, inst.ID, i, v) {
					continue
				}
				from := snap.Vars.Len()
				if !outputs[v.ID] && !own[v.ID] && !OwnerBound(inst, v) {
					b.putOwnersVar(snap, inst.ID, v, made)
				}
				// a made-entity variable reads the owner's ids, and a site's condition the instance's other variables
				memo.note(snap, from, i, v, len(cache.sites[v.ID]) == 0 && !slices.Contains(made, v.ID))
			}
			held := snapCheck && seg.holds(inst)
			if held {
				seg.check(inst, snap.Vars.flat[varsFrom:])
			}
			fresh := newVarSegment(inst, snap.Vars.flat[varsFrom:], seg)
			if held {
				fresh.stamp = seg.stamp // the same entries (see VarSegment.KeepStamp)
			}
			cache.vars = fresh
			snap.stampRun(inst.ID, fresh)
		}
		if sent := cache.states; sent.holds(inst) && !snapCheck {
			fetchSent(sent.states)
			for _, s := range sent.states {
				b.putState(snap, inst.ID, s.state, s.family)
			}
		} else {
			fresh := &stateSegment{}
			if sent != nil && !snapCheck { // its room: nothing else holds its list (check mode compares the old one after)
				fresh = sent // two statements: in one assignment fresh.states would name the new segment's field
				fresh.states, fresh.polled = fresh.states[:0], fresh.polled[:0]
			}
			fresh.changes, fresh.waits = inst.StateChanges, false
			ownersRun := ownersRunStates(inst)
			for _, s := range inst.States() {
				if ownersRun[s] {
					continue
				}
				if family, ok := b.sendsState(s); ok {
					if !b.prereqsHeld(s) {
						fresh.waits, fresh.varChanges = true, inst.Changes()
						continue
					}
					fresh.states = append(fresh.states, sentState{s, family})
					if PolledSwitch(s.Node.Class) {
						fresh.polled = append(fresh.polled, s)
					}
				}
			}
			// in index order, the order their keys sort in, so the run needs no sorting
			slices.SortFunc(fresh.states, func(a, b sentState) int { return a.state.Index - b.state.Index })
			for _, s := range fresh.states {
				b.putState(snap, inst.ID, s.state, s.family)
			}
			if snapCheck && sent.holds(inst) {
				sent.check(inst, fresh)
			}
			cache.states = fresh
		}
		from := len(snap.eventWires)
		for e := range inst.Timers {
			if b.encoder.Sendable(e.State.Node.Class, true) {
				snap.eventWires = append(snap.eventWires, statescript.EventWire{Time: e.Time, State: e.State.Index, Finish: e.Kind == runtime.StateOp, Param: e.Param})
			}
		}
		if to := len(snap.eventWires); to > from {
			if eventLists == nil {
				eventLists = map[int][]statescript.EventWire{}
			}
			eventLists[inst.ID] = snap.eventWires[from:to:to]
		}
	}
	if len(eventLists) != 0 {
		snap.Events = eventLists
	}
	snap.Vars.flat.SortRuns(&b.varRoom)
	snap.sortVarRuns()
	snap.States.flat.SortRuns(&b.stateRoom)
	return snap
}

// FeedGraph is the graph that runs the kill feed on a dead body, which the observers trace (TraceFeedFrame).
const FeedGraph = 0x1CF

// ServerOnlyIn reports whether the variable is kept from the clients in an instance of the graph (nil: the entity's
// variables). An instance's variable is kept by the m_serverOnlyVars of its own graph alone, as the client scopes the list,
// because a number means another thing in each graph: 0D7 is server-only in the elimination scorer 01D8 and a synced rewind
// duration in a hero's body graph; the killer 0188 is server-only in the hit graphs, and the feed 01CF reads it from frames. The
// entity's variables belong to no graph: with Config.OwnServerOnly none keeps them, else they are kept when any graph of the
// body lists the number. MEASURED over the install (TestTheServerOnlyListsNameInstanceVariables): every entry of the
// m_serverOnlyVars lists is a variable its graph uses at the instance scope only, none at the entity's, and no node the client runs
// reads one, so the union kept entity variables a body's prediction reads: the elimination scorer 01D8 lists its own #417 and
// #2413, which withheld the body's in-the-air bit (#417, the switch n1 of the slam graph 0x160A) and the slam's floor ray
// (#2413, n95's synced output) from the owner, after commit caea729b (driver/capture.go).
func (b *BodyScript) ServerOnlyIn(g *graph.Graph, id int) bool {
	if g == nil {
		return !b.entitySent && b.serverOnly[id]
	}
	outputs, own := b.keptIn(g)
	return outputs[id] || own[id]
}

// keptIn are the two lists ServerOnlyIn reads for a graph's instance variables: a capture asks once per instance, not once per
// variable.
func (b *BodyScript) keptIn(g *graph.Graph) (outputs, own map[int]bool) {
	if b.ownServerOnly == nil {
		b.ownServerOnly = map[*graph.Graph]map[int]bool{}
	}
	own, ok := b.ownServerOnly[g]
	if !ok {
		own = ServerOnlyOf(g)
		if g.Index == 0x292E {
			// Its hover parameter only relays the pointed-at hero to the training mode.
			own = maps.Clone(own)
			own[0x3369] = true
		}
		b.ownServerOnly[g] = own
	}
	return b.stateOutputsOf(g), own
}

var serverOnlyCache sync.Map // *graph.Graph -> map[int]bool

// ServerOnlyOf is the variables a graph keeps to the server. The map is shared (made once per graph): callers only read it.
func ServerOnlyOf(g *graph.Graph) map[int]bool {
	if cached, ok := serverOnlyCache.Load(g); ok {
		return cached.(map[int]bool)
	}
	found := map[int]bool{}
	for _, value := range data.Lst(g.Fields[stuname.M_serverOnlyVars]) {
		found[int(data.GUID(value)&0xFFFF)] = true
	}
	found = settle.Data(found)
	serverOnlyCache.Store(g, found)
	return found
}

func (b *BodyScript) addVar(snap *Snapshot, owner int, v *runtime.Var, g *graph.Graph) {
	if b.ServerOnlyIn(g, v.ID) || (owner == 0 && b.NotSent(v.ID)) {
		return
	}
	b.putVar(snap, owner, v)
}

// putVar puts a variable the client may have in the snapshot, as it should have it.
func (b *BodyScript) putVar(snap *Snapshot, owner int, v *runtime.Var) {
	from := len(snap.bindings)
	var under []runtime.Link // the links that remain in the value: every link but the stack entries sent as bindings
	for _, link := range v.Links {
		// a section's states are the server's own instance: no client has it to bind to, unless the section outlived its
		// per-target state and goes to the clients as an instance of its own (runtime.Instance.Orphan: Create Effect's on the
		// entity it made, whose remote Stack n9 the client binds the visible-to list to; without the binding the client read
		// the unresolved list, found the local player in none and hid the effect: ssscan, live 2026-11-09)
		// a section child on this entity is captured with the rest (a per-target state's child: the Practice Range computer's
		// button child 0x265F section 12 on the body, whose Stack n155 holds #25456); its stack entries go as bindings too, or the
		// client, whose own copy of the child holds the entry, undoes the press (s177b: ss_rollback k2 v6370 bound 1 vs 0). A
		// section on another entity's component is no instance of this frame.
		if (link.Stack || writesByTime(link.State) || b.outputWriter(link.State) || cooling(link) || linksItself(link)) && link.State.Active && link.State.Networked() && (link.State.Inst.Section == 0 || link.State.Inst.Comp == b.Comp && link.State.Inst.Told || link.State.Inst.Orphaned) {
			snap.bindings = append(snap.bindings, statescript.Binding{
				Instance: link.State.Inst.ID, State: link.State.Index, Slot: link.Slot, Priority: link.Priority, Above: link.Above,
			})
			last := &snap.bindings[len(snap.bindings)-1]
			last.Dynamic, last.Framed = bindFlags(link, 0)
			if link.Stack || cooling(link) || writesByTime(link.State) || linksItself(link) {
				continue // the client's own copy of the state writes the value over the base (writerClass)
			}
		}
		under = append(under, link)
	}
	value := v.Value()
	if len(under) != len(v.Links) {
		// A frame's value is the variable's base and its bindings override it while their states are on (CODE: the store
		// sets the record's base at +80 to the frame's value and its bindings at +64; the resolver
		// copies the base to +96 and takes the output of each binding whose state is active, vt+392). So the stack entries
		// sent as bindings are sent with the value under them. With the effective value as the base the client added an
		// entry that reads its own variable twice: the scope's slowdown (0x1B n199 pushes #23184 + 0.65 on 23184) reached
		// 1.3 there and the speed scale 1 - max(#23184, #23186) held at 0, the client frozen while scoped (MEASURED,
		// 2026-10-13 05:53 session); and the client kept an entry's value after it ended the entry's state itself until the
		// server's end arrived (the hover's #699 under 0x25 n37, 1 to 3 frames late, 2026-10-14 22:22 session).
		saved := v.Links
		v.Links = under
		value = v.Value()
		v.Links = saved
	}
	var g *graph.Graph
	var holds func(cond any) bool
	if inst := b.Comp.Instance(owner); owner != 0 && inst != nil {
		// a made entity's Workshop presentation (Create Effect's section on the entity it made) reads its parameters' copies
		g, holds = inst.Graph, func(cond any) bool { return expr.Truthy(inst.Evaluate(cond, nil)) }
	}
	if b.sitesOf != g { // nil (no graph) has nil sites, as the zero fields start
		b.sitesOf, b.sites = g, statescript.SitesOf(g)
	}
	value = statescript.ClientValueIn(b.sites, int(v.ID), value, holds)
	// A random draw (runtime.Var.Drawn) goes as ours like any value. The client's statescript random is an SFMT seeded from
	// time() (expr.sharedRand), so its predicted draw never agrees with ours, and it has no rule of its own for a drawn
	// variable: a confirmation undoes the predicted write to the shadow table's value (undo case 2/3 store
	// , which also puts that value in the table:), no value for a first write since the table
	// was emptied, and only a packet's value replaces it. Left out (2c2ada41a, for Reaper's Death Blossom #8/#10, 0x44
	// n85/n86), the client did not keep its draw but held no value while the server held its own: Ashe's reload #8743 (0x14FC
	// n168 floor(random(0, 3)), the category of her reload animation n136, a RemoteSyncVar of n136 as #8/#10 are of the
	// explosion n84) was undone to no value at every reload (play6 2026-11-08, 97 rows k2 i9 s39 v22270009 = x/FF). With
	// our draw the client holds what the server holds after the confirmation; the re-run of a mismatched draw stays.
	if droppedVars[int(v.ID)] {
		value = nil // OW_BISECT_DROP_VARS (bisect.go)
	} else if !statescript.VarSendable(int(v.ID), value) {
		// the value stays the client's own; its bindings, when it has any, still go (with no value)
		b.Comp.Warn().Once(fmt.Sprintf("unsendable%d", v.ID), "variable %d holds a value with no wire form: its value is kept from the client", v.ID)
		value = nil
	}
	var bindings []statescript.Binding
	if to := len(snap.bindings); to > from {
		bindings = snap.bindings[from:to:to] // what goes in later does not reach them, and a block that grows leaves them where they are
	}
	if value != nil || len(bindings) > 0 {
		PutVar(&snap.Vars, VarKey{owner, v.ID}, &SnapVar{Value: value, Bindings: bindings})
	}
}

// linksItself is a link whose state's client copy binds that output to the variable itself at its begin (runtime.OutputLinker):
// the placement aim's point, validity and speed. The
// variable goes with the binding and the value under it, as a chase's, to the owner as to the other clients (observers.isTold,
// s96): sent as a plain value it cut the owner's link, so Sigma's Gravitic Flux circle (0x1E41 n170 #432,
// the cosmetic n174) stood at the server's point, a round trip behind his aim and stepping at the frame rate (s166).
func linksItself(link runtime.Link) bool {
	linker, ok := link.State.H.(runtime.OutputLinker)
	return ok && !link.Stack && linker.LinksOutput(link.Slot)
}

// writerClass is the class of a state whose output a variable takes while it runs and that the client runs itself: a chase.
// The variable goes with the value under the chase (its base, the start the chase's begin wrote), not the chase's output:
// the client's store puts the frame's value in the record's base (+80) and its own chase writes over it, so the
// output at the frame's last ms (0.649 of Reinhardt's 0.65 swing countdown #215, graph 0x48 n56, begun 1 ms before) differed
// from the base the client predicted (0.65) and undid the frame (ss_rollback k2 i10 v0D7, MEASURED dt1 runs 2026-10-31 02:38).
// Its variable goes with the state as its writer (the client links the variable to its own copy of the state with that,
// effects.md chase_writers), so the client's chase keeps writing the variable between the frames. Sent as a
// plain value it was two frames old when a frame landed: a switch on a chased variable (a scope that opens when its charge
// 169 reaches 1, graph 0xB94 n44) turned over two frames later on the client than on the server, 0.11 m of position error
// at every scope (MEASURED, 2026-10-13 16:49 session).
const writerClass = "STUStatescriptStateChaseVar"

// cooling is an Ability's link on its cooldown variable (m_out_CooldownVar, output slot 0; #61 in every hero kit) while the
// cooldown runs. The variable goes with the Ability as its writer and its stored value (the charge the cooldown started from),
// not the countdown: the client's Ability holds the cooldown itself (charge +0x268, rate +0x26c, start +0x260; the getter
// counts it down) and its mirror carries charge, rate and start. A packet's write of a
// variable with a writer calls every writer's vt+0xd0, the Ability's queues event 4 and its
// handler restarts the cooldown at the client's now: so the variable must not change from frame to frame, and the delta
// leaves it out while the stored value stays. Sent as a plain countdown
// the variable was unbound after every confirmation and the update restarted it in every predicted frame:
// 30 to 50 ss_rollback rows a second on k2 i<kit> s61 (MEASURED live w131 2026-10-30); sent with the writer and the countdown
// (5da41af2) every confirmation queued event 4: more rollbacks, also on the key lighting. At 0 the variable goes as 0.0 without
// a writer, as the client's own end leaves it.
func cooling(link runtime.Link) bool {
	if link.Stack || link.Slot != 0 || link.State.Node.Class != abilityClass || !link.State.Active {
		return false
	}
	return expr.Float(link.State.H.Output(0)) > 0
}

const abilityClass = "STUStatescriptStateAbility"

// bindFlags is a binding's flag A (entry +0x29) and the bit after it (+0x2A) as the client's own link sets them: every link
// goes through (arg6 flag A, arg7 the second bit) and only the StateStack's is not constant.
// - StateStack begin: flag A is, whether
// evaluating m_value set the state's dynamic byte (+0xF0/+0x158); that byte is set by, which the variable read
// calls only for a variable with flag 0x2 at +0xB0, the flag the resolver sets when any of the variable's
// entries has flag A. The second bit is m_subCommandFrameAccuracy (cfg +0x110) == 0.
// - every other link: flag A 1, the second bit 0: the Ability's push, the chase at
// /, the volley /, the
// grapple's outputs (the second bit the register also passed as the null arg5).
//
// The cooldown's and the chase's +0x29 = 1, +0x2A = 0 were read live by the DLL (cd3 cvr e28, Practice Range 2026-10-31).
func bindFlags(link runtime.Link, depth int) (dynamic, framed bool) {
	if !isStackClass(link.State.Node.Class) {
		return true, false
	}
	return readsDynamic(link.State, depth), !link.State.Node.StackFlag91FED9B3()
}

// readsDynamic is a state that read a variable with flag 0x2: one of the variable's active links has flag A.
//
// It is true when a chain of at most 9-depth links leads from s to an active state of another class than the stack's, through
// stacks only: each link from a state to an active other state on a variable it watches (bindFlags is true for every class but
// the stack's, and a stack asks again one deeper; deeper than 8 is false, a cycle: the client's dynamic byte is set once). The
// search goes breadth first and takes each stack once, at the depth it is first met: a chain through a stack met again deeper is
// no shorter than one through its first meeting, so the answer is the same as following every chain, without their count. The
// walk of every chain cost: Echo's Sticky Bombs on a body (each stuck bomb's Stack, 0x22B8 n12, pushes on the body's #29109 and
// reads it), with 6 bombs 5^0 + ... + 5^9 chains for each of the 6 bindings, 14.6 million a capture (MEASURED, a 2v2 bench):
// ticks of 70 ms and more; Cassidy's Deadeye (many chained stacks), 48% of the CPU in a 265 ms server stall, called for every
// received command (flushBodyFrame), whose skipped ticks showed as freezes in the kill cam and Play of the Game. Against a
// walk that keeps each state's lowest depth answered false (main's #186, the same answers): 0.8 against 7.7 us for 6 bombs,
// 7.9 against 35 us for a ladder of 40 stacks, with fewer allocations (MEASURED, a Go bench, 2026-11-24).
func readsDynamic(s *runtime.State, depth int) bool {
	var room [16]*runtime.State
	seen := append(room[:0], s) // the stacks met: a handful, so a list
	level, next := []*runtime.State{s}, []*runtime.State(nil)
	for ; depth <= 8 && len(level) > 0; depth++ {
		for _, x := range level { // a link of another class at this depth answers before any stack is taken further
			for _, v := range x.Watched() {
				for _, link := range v.Links {
					if t := link.State; t != x && t.Active && !isStackClass(t.Node.Class) {
						return true
					}
				}
			}
		}
		for _, x := range level {
			for _, v := range x.Watched() {
				for _, link := range v.Links {
					t := link.State
					if t != x && t.Active && !slices.Contains(seen, t) {
						seen = append(seen, t)
						next = append(next, t)
					}
				}
			}
		}
		level, next = next, level[:0]
	}
	return false
}

func isStackClass(class string) bool {
	return class == "STUStatescriptStateStack" || class == stuname.STUStatescriptStateStackAnimParam
}

// WriterBinding is the binding a frame gives a variable that a link's state writes on the client.
func WriterBinding(link runtime.Link) statescript.Binding {
	b := statescript.Binding{Instance: link.State.Inst.ID, State: link.State.Index, Slot: link.Slot, Priority: link.Priority, Above: link.Above}
	b.Dynamic, b.Framed = bindFlags(link, 0)
	return b
}

func writesByTime(s *runtime.State) bool {
	switch s.Node.Class {
	case writerClass, volleyClass, viewLockClass, trackRayClass, rayCastClass:
		return true
	}
	return false
}

// trackRayClass and rayCastClass are the ray states: their linked outputs go with the binding to the state and the value under
// it, as a chase's. Their begins link them, so a frame with the value alone cut the client's link: on Chain
// Hook at 100 ms the client held #1B0 with one binding and the server's frame with none, in every row of a game run (nodes.trackRay).
const (
	trackRayClass = "STUStatescriptStateTrackRay"
	rayCastClass  = "STUStatescriptStateRaycast"
)

// viewLockClass is a view lock: its variable m_out_BaseYawInDegreesWS goes with the binding to it (slot 0) and the value under it, as a
// chase's. The client's begin links it and its own lock's output (the payload's
// yaw in degrees) is what a reader gets, so a frame without the binding left #2013 unbound on Doomfist's client after every
// Rocket Punch's release (p110_latency, client b1 vs server none; nodes.viewLock).
const viewLockClass = stuname.STUStatescriptStateLimitAim

// volleyClass (world.go) is a volley: its outputs go with the binding to it and the value under it, as a chase's. The client's volley
// publishes them at its begin through: m_out_Ammo (+0x1E8, the ammunition +0x284) by
// , m_out_FireRate (+0x1F0, +0x290) and m_out_SpreadProgress (+0x1F8, the spread progress +0x28C held to [0, 1]) by,
// slots 0, 1 and 2; both helpers end in, which writes the variable's base and links the state's slot
// to it, the same pair the chase's setup uses. Sent without the binding, Tracer's and Genji's
// AmmoInClip #53 went unbound (client b1) and Tracer's SpreadProgress #231 differed (dt3 rows, 2026-10-31).
// The frame the volley begins in carries them the same way: the client predicted that frame with its own begin, whose
// deferred StartFiring linked them (inst+0x318 bit 10 clear); a packet's begin never links (bit 10 set), so only the binding
// the frame carries leaves the confirmed frame bound (p110_bapshake2: the begin frame went as a plain value, client b1).

// outputWriter is a state whose outputs the client binds its own variables to at its begin and writes at its end: the grapple's
// head and flying head (nodes.grapple.bindOutput, with the ids 0 and 1, and the end
// writing the point through, the output by its id), after commit 15e7ed0c
// (driver/capture.go outputWriter). Sent as plain values the binding was lost at the first frame after the begin, the client's
// end wrote no head and the states its end begins configured from the throw's start: MEASURED there, the 2026-10-15 21:25
// session (the V rows of #432 equal the server's chunks two frames late from 20287; the pull of graph 0x5A n2 took its first
// step toward the capsule's place at the start, and the rope of graph 0x14E4 n47 anchored at the start, its length the 6 m
// minimum, the anchor's arrival yanking the body 7.4 m in one frame).
// A CosmeticEntity's handle goes the same way: its begin links it (nodes.cosmeticEntity) and the client's record holds it as the
// base too. MEASURED (kit sweeps 2026-11-14, Ana 0xBDD n11 #49, Ashe 0x1513/0x14FD #7506, Roadhog 0x240 #2712, Widowmaker 0x5A
// #93): as a plain value one ss_rollback per begin, values equal, client bound 1 and server 0; as the binding alone (no value)
// the same rows with the server's base empty.
func (b *BodyScript) outputWriter(s *runtime.State) bool {
	return s.Node.Class == b.Comp.Names().Grapple().Class || s.Node.Class == cosmeticClass
}

const cosmeticClass = "STUStatescriptStateCosmeticEntity"

// fetchSent is runtime.FetchStates of a list of sent states.
//
//go:noinline
func fetchSent(states []sentState) (sum int) {
	for i := range states {
		sum += states[i].state.Index
	}
	return sum
}

// putState puts a state sendsState passed, its payload as it is now.
func (b *BodyScript) putState(snap *Snapshot, owner int, state *runtime.State, family string) {
	var payload []PayloadItem
	if family != "none" {
		payload = runtime.PayloadList(state.H)
	}
	PutState(&snap.States, StateKey{owner, state.Index}, state.Node.Class, state.Active, payload, nil)
}

// ownersRunStates are the subgraph states of the instance's states the owner's client runs itself (nodes.shockwave.OwnersOwn),
// at any depth: its client begins and ends them with their parent, so a frame with one on rolls them back (Seismic Slam 0B27
// n93, the wave's damage on #375, ended by the client inside the wave's begin frame; ZZ_slam_over at 80 ms, 2026-11-20).
func ownersRunStates(inst *runtime.Instance) map[*runtime.State]bool {
	var run map[*runtime.State]bool
	for _, s := range inst.States() {
		if own, ok := s.H.(interface{ OwnersOwn() bool }); !ok || !s.Active || !own.OwnersOwn() {
			continue
		}
		if run == nil {
			run = map[*runtime.State]bool{}
		}
		for todo := inst.FollowStates(s.Node, "m_subgraphPlug"); len(todo) > 0; {
			kid := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if !run[kid] {
				run[kid] = true
				todo = append(todo, inst.FollowStates(kid.Node, "m_subgraphPlug")...)
			}
		}
	}
	return run
}

// sendsState reports whether a capture sends the state, and its family.
func (b *BodyScript) sendsState(state *runtime.State) (string, bool) {
	if !state.Active && state.Counter == 0 { // most of them, and this reads no node
		return "", false
	}
	class := state.Node.Class
	if !state.Networked() || !(state.Active || (state.Counter != 0 && b.encoder.STECOfNode(state.Node))) {
		return "", false
	}
	graphIndex := state.Inst.Graph.Index
	if b.World.Withheld[[2]int{graphIndex, state.Index}] {
		return "", false // a state the settings keep from the client
	}
	if own, ok := state.H.(interface{ OwnersOwn() bool }); ok && own.OwnersOwn() {
		return "", false // the owner's client runs it itself (nodes.shockwave.OwnersOwn)
	}
	family := b.encoder.FamilyOfNode(state.Node)
	if !b.encoder.SendableAs(family, class, state.Active) {
		b.Comp.Warn().Once("send"+class, "state class %s is on but cannot be sent", class)
		return "", false
	}
	if PolledSwitch(class) && len(state.Natives) != state.TrustedNatives { // the classes only ever add to the list
		for native := range state.Natives {
			if !TrustedNative(native) {
				// Uncertain: the client would re-check it every update with its own answer and flip it against ours
				// in every frame. Not sent, it stays off there (its live subgraph is sent).
				if eventlog.On && b.withheldSaid[state] != state.Start+1 {
					if b.withheldSaid == nil {
						b.withheldSaid = map[*runtime.State]int{}
					}
					b.withheldSaid[state] = state.Start + 1
					eventlog.Withheld(state.Inst.Comp.Frame, graphIndex, state.Index, native)
				}
				return "", false
			}
		}
		state.TrustedNatives = len(state.Natives)
	}
	return family, true
}

// placeholderWrites holds, for each graph, the variables (scope, id) that its placeholder-class nodes write
// (codecs.Table.Placeholder). Only the server can fill such a variable, because the client does not run the node.
var placeholderWrites sync.Map // *graph.Graph -> map[[2]int]bool

// prereqLists holds prereqSplit of each node, for every body: kept by each body, a round's start worked them out again for all twelve
// bodies in one tick (5 of its 18 ms, 2026-12-27). Nothing writes to a list once it is kept.
var prereqLists sync.Map // *graph.Node -> [2][][2]int

// PrepareGraphs works out what a body's captures ask of a graph, for every graph of the store (the server's warm-up): the first round
// otherwise does it for all twelve bodies in one tick.
func PrepareGraphs(store *graph.Store, encoder *statescript.Encoder) {
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		stateTargets(g)
		clientNodeEntityReads(g)
		ServerOnlyOf(g)
		for _, n := range g.Nodes {
			if n != nil && len(data.Lst(n.Field(stuname.M_remoteSyncVars_Prereqs))) > 0 { // the others' answer is no work
				prereqsOf(encoder, g, n)
			}
		}
	}
}

// serverWrites returns the variables (scope, id) that the graph's placeholder-class nodes write in an m_out* field
// (STUStatescriptStatePet m_outSpawnedPet, for example).
func serverWrites(encoder *statescript.Encoder, g *graph.Graph) map[[2]int]bool {
	if got, ok := placeholderWrites.Load(g); ok {
		return got.(map[[2]int]bool)
	}
	out := map[[2]int]bool{}
	for _, n := range g.Nodes {
		if n != nil && encoder.Codecs.Placeholder(n.Class) {
			outWrites(n, out)
		}
	}
	placeholderWrites.Store(g, out)
	return out
}

// prereqsHeld reports whether the state can be sent: each variable in its m_remoteSyncVars_Prereqs that only the server
// fills (serverWrites) is held by the client, so the client has it when the state starts there. A variable the state's own
// node writes (m_out*) must also not read as none (readsAsNone), as before fillPrereqs: StateHealthPool's 0x208 is the
// pool's amount, so a pool emptied to 0 is held back again (a fresh capture stops it), as on main. Only the variables
// fillPrereqs fills (a Pet's entity, a switch) may go with 0, which there means "none yet" or "gone".
func (b *BodyScript) prereqsHeld(state *runtime.State) bool {
	fill, own := b.prereqSplit(state)
	for _, sv := range fill {
		if v := state.Inst.FindVar(sv[0], sv[1], false); v == nil || v.Value() == nil {
			return false
		}
	}
	for _, sv := range own {
		if v := state.Inst.FindVar(sv[0], sv[1], false); v == nil || v.Value() == nil || readsAsNone(SnapVar{Value: v.Value()}) {
			return false
		}
	}
	return true
}

// prereqSplit returns the state's server-filled prerequisites (serverPrereqs) in two lists: those fillPrereqs may fill and
// those the state's own node writes in an m_out* field.
func (b *BodyScript) prereqSplit(state *runtime.State) (fill, own [][2]int) {
	return prereqsOf(b.encoder, state.Inst.Graph, state.Node)
}

// prereqsOf is prereqSplit of a node of g.
func prereqsOf(encoder *statescript.Encoder, g *graph.Graph, n *graph.Node) (fill, own [][2]int) {
	if got, ok := prereqLists.Load(n); ok {
		lists := got.([2][][2]int)
		return lists[0], lists[1]
	}
	needs := serverPrereqs(encoder, g, n)
	writes := map[[2]int]bool{}
	if len(needs) > 0 {
		outWrites(n, writes)
	}
	for _, sv := range needs {
		if writes[sv] {
			own = append(own, sv)
		} else {
			fill = append(fill, sv)
		}
	}
	prereqLists.Store(n, settle.Data([2][][2]int{fill, own}))
	return fill, own
}

// fillPrereqs gives the state's server-filled prerequisites that have no value yet the value 0, which the server reads as no
// value (no entity, a false switch), so that the capture carries them and the state can go with them. A variable the state's
// own node writes (m_out*) is left to it: there 0 is not "none" but a wrong value (StateHealthPool's 0x208 is the pool's
// amount, which the stock server sends with the state), so such a state waits for its own write as before.
func (b *BodyScript) fillPrereqs(state *runtime.State) {
	fill, _ := b.prereqSplit(state)
	for _, sv := range fill {
		if v := state.Inst.FindVar(sv[0], sv[1], true); v != nil && v.Value() == nil && len(v.Links) == 0 {
			v.SetBase(0)
		}
	}
}

// fillWaitingPrereqs fills (fillPrereqs) the server-filled prerequisites of each state a capture would hold back for them,
// before the capture puts any variable, so the capture carries the values and sends the state with them in the same frame,
// whether it keeps its segments or makes them anew. An instance whose sent states are kept has none waiting (holds).
func (b *BodyScript) fillWaitingPrereqs() {
	for _, inst := range b.Comp.Instances() {
		if inst.Unsent() {
			continue
		}
		if cache, _ := inst.CaptureCache.(*captureCache); cache != nil && cache.states.holds(inst) && !snapCheck {
			continue
		}
		var ownersRun map[*runtime.State]bool
		asked := false
		for _, s := range inst.States() {
			if _, ok := b.sendsState(s); !ok || b.prereqsHeld(s) {
				continue
			}
			if !asked {
				ownersRun, asked = ownersRunStates(inst), true
			}
			if !ownersRun[s] {
				b.fillPrereqs(s)
			}
		}
	}
}

// outWrites adds to out the variables (scope, id) the node writes in an m_out* field.
func outWrites(n *graph.Node, out map[[2]int]bool) {
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch x := v.(type) {
		case data.Object:
			if strings.HasPrefix(key, "m_out") && data.Str(x["$"]) == "STUConfigVarDynamic" {
				scope := graph.InstanceScope
				if data.Truthy(x[stuname.M_global]) {
					scope = graph.EntityScope
				}
				out[[2]int{scope, data.Int(x["m_identifier"])}] = true
			}
			for k, y := range x {
				walk(k, y)
			}
		case data.List:
			for _, y := range x {
				walk(key, y)
			}
		}
	}
	for k, v := range n.Fields {
		walk(k, v)
	}
}

// serverPrereqs are the variables (scope, id) of a state node's m_remoteSyncVars_Prereqs that only the server fills (serverWrites).
func serverPrereqs(encoder *statescript.Encoder, g *graph.Graph, n *graph.Node) [][2]int {
	var out [][2]int
	for _, item := range data.Lst(n.Field(stuname.M_remoteSyncVars_Prereqs)) {
		sv := data.Obj(item)
		scope, id := data.Int(sv[stuname.M_bagType]), int(data.GUID(sv["m_decl"])&0xFFFF)
		if serverWrites(encoder, g)[[2]int{scope, id}] { // else the client fills it itself (a HUD handle, for example)
			out = append(out, [2]int{scope, id})
		}
	}
	return out
}

// StateTrace logs the networked states that go out with an entity's snapshots (OW174_STATE_TRACE=on), one line when a state
// first goes and at each change of it, one when it is no longer in the snapshot:
//
//	[script] [frame 812] entity 0xA0000101 sends graph 0242 state 53 (owner 5) STUStatescriptStateWait active=true map[]
//	[script] [frame 840] entity 0xA0000101 stops graph 0242 state 53 (owner 5) STUStatescriptStateWait
//
// A state that goes on, off and on again has three lines, so the windows a sampler of the client saw can be matched with them.
// Chase states change in every frame and are left out.
type StateTrace struct {
	Entity uint32
	Log    func(format string, args ...any)
	last   map[StateKey]tracedState
}

// tracedState is what the last line of a state said.
type tracedState struct {
	graph int
	class string
	line  string
}

// Note logs what the snapshot changes against the one noted before it; a nil trace logs nothing.
func (t *StateTrace) Note(frame int, snap *Snapshot) {
	if t == nil || t.Log == nil {
		return
	}
	if t.last == nil {
		t.last = map[StateKey]tracedState{}
	}
	sent := make([]StateKey, 0, snap.States.Len())
	for _, entry := range snap.States.Flat() {
		key := entry.Key
		sent = append(sent, key)
	}
	inOrder := func(a, b StateKey) int { return comparePair(a, b) }
	slices.SortFunc(sent, inOrder)
	for _, key := range sent {
		info, _ := snap.States.Get(key)
		if info.Class == writerClass {
			continue
		}
		index := snap.Instances[key[0]].Graph
		line := fmt.Sprintf("graph %04X state %d (owner %d) %s active=%v %v", index, key[1], key[0], info.Class, info.Active, PayloadMap(info.Payload))
		if t.last[key].line == line {
			continue
		}
		t.last[key] = tracedState{graph: index, class: info.Class, line: line}
		t.Log("[script] [frame %d] entity 0x%X sends %s", frame, t.Entity, line)
	}
	for _, key := range slices.SortedFunc(maps.Keys(t.last), inOrder) {
		if _, still := snap.States.Get(key); still {
			continue
		}
		was := t.last[key]
		delete(t.last, key)
		t.Log("[script] [frame %d] entity 0x%X stops graph %04X state %d (owner %d) %s", frame, t.Entity, was.graph, key[1], key[0], was.class)
	}
}

func varWire(v SnapVar) statescript.VarWire {
	return statescript.VarWire{Value: v.Value, Bindings: v.Bindings}
}
