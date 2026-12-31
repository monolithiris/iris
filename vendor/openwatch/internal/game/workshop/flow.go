// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The executor's own flow control: the 11 actions without a graph (If, Else If, Else, End, While, For Global/Player
// Variable, Break, Continue, Call Subroutine, Start Rule) and the ones the executor runs instead of their graph (Skip, Skip If,
// Wait Until), from the catalogue descriptions (docs/WORKSHOP.md 3i). HYPOTHESIS: stock's executor is server code.

// threadKey is one running action list: the rule that began it and its event player (0: Ongoing - Global).
type threadKey [2]uint64

// callFrame is one action list of a thread: the rule and the next action.
type callFrame struct{ rule, pc int }

// thread is a rule's actions running for one event player: the call stack (a subroutine pushes its rule), what it waits on.
type thread struct {
	frames     []callFrame
	player     Player
	ev         Event
	inst       *runtime.Instance // the action graph the thread waits on (Wait 0x1370's StateWait...)
	abort      bool              // the wait's "Abort When False"
	restart    bool              // the wait's "Restart When True"
	wasOff     bool              // the conditions went false during a Restart When True wait
	until      Value             // Wait Until's condition (nil: none)
	resume     int               // the first frame the thread runs again (a Loop's next frame, Wait Until's timeout)
	restartAt0 bool              // resume restarts the action list (a Loop)
	waiting    bool              // a Wait the executor runs (waitAction) holds the thread until resume
	passWaited bool              // the thread waited since its action list last began (a Loop goes on in the same frame)
	waitFrom   int               // the frame the thread began to wait on inst
	waitTold   bool              // a long wait on inst was logged
	began      int               // the frame the thread began
	longTold   bool              // a long-running thread was logged
}

// longRun is how long a thread runs before it is logged once (where it stands): a rule left halfway holds the variables it
// set for its run (the parkour's resetting), in frames.
const longRun = 10 * 62

// Waits on an action graph that the executor reports and cuts short, in frames.
const (
	longWait = 3 * 62 // logged: what the instance still holds
	sentWait = 2 * 62 // a graph that finished but whose frame a client never took (Player.done) holds the rule no longer
)

// trigger is one occurrence of a player event (damage, death, healing, joined, left) for the next Tick.
type trigger struct {
	event     int
	ev        Event
	leftRules []int // non-nil when Tick detected a departure
}

// Frames per second of the executor's ticks (the command frame, runtime.Component.FrameMS 16).
const ticksPerSecond = 1000.0 / 16

// stepBudget is the actions one thread may run in one tick: past it the thread goes on in the next tick (stock stops a
// script that runs too long without a Wait; HYPOTHESIS: its limit is not in the client).
const stepBudget = 10000

// tickBudget is the actions all threads together may run in one tick: stepBudget alone let a script run that many in each of
// its threads (rules times players) every tick, with no bound on the tick. Past it the thread that runs and the ones after it go
// on in the next tick, as a thread past stepBudget does. Twice stepBudget, so one thread that loops runs as before. The most in
// one tick of a script that waits (probe, 2026-11-30): 99 in the workshop tests, 11 in the match's, 39 in a 46-rule shared
// script's 30 s soak.
const tickBudget = 2 * stepBudget

func (x *Executor) eventIndex(name string) int {
	if i, ok := x.EventNames[name]; ok {
		return i
	}
	return -1
}

// Trigger queues a player event for the next Tick: its rules (event index by name, EventNames) fire for ev.Player when the
// filters and conditions pass. An unknown name is ignored.
func (x *Executor) Trigger(name string, ev Event) {
	if i := x.eventIndex(name); i >= 0 {
		x.queue = append(x.queue, trigger{event: i, ev: ev})
	}
}

// Damage queues Player Dealt Damage for the attacker and Player Took Damage for the victim; ability is the Button member
// Event Ability gives (0: none).
func (x *Executor) Damage(attacker, victim uint32, amount float64, critical bool, ability uint64) {
	ev := Event{Attacker: attacker, Victim: victim, Amount: amount, Critical: critical, Ability: ability}
	if expr.ValidEntity(attacker) {
		ev.Player = attacker
		x.Trigger("Player Dealt Damage", ev)
	}
	ev.Player = victim
	x.Trigger("Player Took Damage", ev)
}

// Died queues Player Died for the victim and, for a killer other than the victim, Player Dealt Final Blow and Player Earned
// Elimination for the killer.
func (x *Executor) Died(killer, victim uint32) {
	ev := Event{Attacker: killer, Victim: victim}
	ev.Player = victim
	x.Trigger("Player Died", ev)
	if killer != victim && expr.ValidEntity(killer) {
		ev.Player = killer
		x.Trigger("Player Dealt Final Blow", ev)
		x.Trigger("Player Earned Elimination", ev)
	}
}

// Healed queues Player Dealt Healing for the healer and Player Received Healing for the healee.
func (x *Executor) Healed(healer, healee uint32, amount float64) {
	ev := Event{Attacker: healer, Victim: healee, Amount: amount}
	if expr.ValidEntity(healer) {
		ev.Player = healer
		x.Trigger("Player Dealt Healing", ev)
	}
	ev.Player = healee
	x.Trigger("Player Received Healing", ev)
}

// Knocked queues Player Dealt Knockback for the knocker and Player Received Knockback for the one pushed.
func (x *Executor) Knocked(knocker, victim uint32) {
	ev := Event{Attacker: knocker, Victim: victim}
	ev.Player = knocker
	x.Trigger("Player Dealt Knockback", ev)
	ev.Player = victim
	x.Trigger("Player Received Knockback", ev)
}

// Tick runs the rules for this frame: Ongoing - Each Player once per player and Ongoing - Global once (on Global, or the
// first player's components), each firing on the false-to-true edge of its conditions; the player events queued since the
// last tick (Trigger; Joined/Left from the players' list); then every running thread goes on.
func (x *Executor) Tick(frame int, players []Player) {
	x.spent = 0
	x.sweepLasting()
	x.reevaluate()
	if x.byEvent == nil {
		x.byEvent = make(map[int][]int)
		for i, r := range x.Rules {
			x.byEvent[r.Event] = append(x.byEvent[r.Event], i)
			if r.Event == EventOngoingEachPlayer || r.Event == EventOngoingGlobal {
				x.ongoingRules = append(x.ongoingRules, i)
			}
		}
	}
	ids := x.present
	if ids == nil || !slices.EqualFunc(ids, players, func(id uint32, p Player) bool { return id == p.Entity }) {
		ids = make([]uint32, len(players))
		for i, p := range players {
			ids[i] = p.Entity
		}
	}
	if x.playersByID == nil {
		x.playersByID = make(map[uint32]Player, len(players))
	}
	clear(x.playersByID)
	for _, p := range players {
		x.playersByID[p.Entity] = p
	}
	global, hasGlobal := x.globalPlayer(players)
	if x.Vars != nil {
		x.Vars.SetPlayers(players)
		if hasGlobal && x.Global != nil {
			x.Vars.SetSettings(global.actions())
		}
	}
	if x.Vars != nil {
		x.stepChases()
	}
	x.joinLeave(ids)
	x.frame, x.present = frame, ids
	x.serveViewers(frame, ids)
	base := Event{Players: ids, Match: x.Match, Vars: x.Vars, X: x}
	for _, i := range x.ongoingRules {
		r := x.Rules[i]
		if r.Disabled {
			continue
		}
		switch r.Event {
		case EventOngoingEachPlayer:
			for _, p := range players {
				if x.filtered(r, p.Entity) {
					ev := base
					ev.Player = p.Entity
					x.ongoing(i, p, frame, ev)
				}
			}
		case EventOngoingGlobal:
			if hasGlobal {
				x.ongoing(i, global, frame, base)
			}
		}
	}
	queue := x.queue
	x.queue = x.queueRoom[:0]
	for _, t := range queue {
		p, ok := x.playersByID[t.ev.Player]
		if !ok && t.event == x.eventIndex("Player Left Match") && hasGlobal {
			p, ok = global, true // the player is gone: its rule runs on the global components, the event player the one that left
		}
		if !ok {
			continue
		}
		rules := x.byEvent[t.event]
		if t.leftRules != nil {
			rules = t.leftRules
		}
		for _, i := range rules {
			r := x.Rules[i]
			if r.Disabled || t.leftRules == nil && !x.filtered(r, t.ev.Player) {
				continue
			}
			key := threadKey{uint64(i), uint64(t.ev.Player)}
			if x.threads[key] != nil {
				continue // HYPOTHESIS: an event that comes while the rule runs for that player is not queued
			}
			ev := t.ev
			ev.Players, ev.Match, ev.Vars, ev.X = ids, x.Match, x.Vars, x
			if x.holds(r, p, frame, ev) {
				x.Fired++
				x.logf("workshop: rule %d %q fires for %08X", i, r.Name, p.Entity)
				x.startThread(key, i, p, frame, ev)
			}
		}
	}
	clear(queue)
	x.queueRoom = queue[:0]
	x.stepThreads(frame, ids)
}

// globalPlayer is what Ongoing - Global runs on: Global, else the first player's components (entity 0 as the event player).
func (x *Executor) globalPlayer(players []Player) (Player, bool) {
	if x.Global != nil {
		return *x.Global, true
	}
	if len(players) == 0 {
		return Player{}, false
	}
	g := players[0]
	return g, true
}

// joinLeave queues Player Joined Match for a player first seen and Player Left Match for one gone since the last tick.
func (x *Executor) joinLeave(ids []uint32) {
	if len(ids) == 0 && len(x.seen) == 0 {
		return
	}
	left := x.eventIndex("Player Left Match")
	rules := x.byEvent[left]
	now := x.seenRoom
	if now == nil {
		now = make(map[uint32][]int, len(ids))
	}
	for _, id := range ids {
		prior, seen := x.seen[id]
		if !seen {
			x.Trigger("Player Joined Match", Event{Player: id})
		}
		matched := prior[:0]
		for _, i := range rules {
			r := x.Rules[i]
			if !r.Disabled && x.filtered(r, id) {
				matched = append(matched, i)
			}
		}
		now[id] = matched
	}
	for id, matched := range x.seen {
		if _, present := now[id]; !present {
			for key, th := range x.threads {
				if key[1] == uint64(id) {
					x.endThread(key, th)
				}
			}
			for key := range x.active {
				if key[1] == uint64(id) {
					delete(x.active, key)
				}
			}
			if len(matched) != 0 {
				x.queue = append(x.queue, trigger{event: left, ev: Event{Player: id}, leftRules: matched})
			}
		}
	}
	clear(x.seen)
	x.seen, x.seenRoom = now, x.seen
}

// ongoing fires an Ongoing rule on the edge of its conditions; a running rule does not fire again until its actions end.
func (x *Executor) ongoing(i int, p Player, frame int, ev Event) {
	r := x.Rules[i]
	key := threadKey{uint64(i), uint64(ev.Player)}
	held := x.holds(r, p, frame, ev)
	was := x.active[key]
	x.active[key] = held
	if x.threads[key] != nil || !held || was {
		return
	}
	x.Fired++
	x.logf("workshop: rule %d %q fires for %08X", i, r.Name, ev.Player)
	x.startThread(key, i, p, frame, ev)
}

// startThread runs rule i's actions for the key from the first one. A Start Rule runs the rule it starts inside its own run;
// past maxStarts such runs within each other (rules that restart each other) the rule begins in the next frame, so the
// chain ends (it recursed without end: a stack overflow, which no recover catches).
func (x *Executor) startThread(key threadKey, i int, p Player, frame int, ev Event) {
	th := &thread{frames: []callFrame{{rule: i}}, player: p, ev: ev, began: frame}
	x.threads[key] = th
	if x.starts >= maxStarts {
		th.resume = frame + 1
		return
	}
	x.starts++
	defer func() { x.starts-- }()
	x.run(key, th, frame)
}

// maxStarts is how many rules started by Start Rule run within each other in one frame.
const maxStarts = 32

func (x *Executor) endThread(key threadKey, th *thread) {
	if th.inst != nil {
		x.finish(th.player, th.inst)
		th.inst = nil
	}
	delete(x.threads, key)
}

// stepThreads goes on with the threads that wait: an action graph that finished, a Wait Until whose condition holds or timed
// out, a Loop's next frame; a wait with "Abort When False" ends when the rule's conditions go false, "Restart When True"
// starts over when they go true again.
func (x *Executor) stepThreads(frame int, ids []uint32) {
	keys := slices.Grow(x.threadKeys[:0], len(x.threads))
	for k := range x.threads {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b threadKey) int {
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		return cmp.Compare(a[1], b[1])
	})
	x.threadKeys = keys
	stepped := map[*runtime.Component]bool{}
	for _, key := range keys {
		th := x.threads[key]
		if th == nil {
			continue
		}
		th.ev.Players = ids
		if frame-th.began > longRun && !th.longTold {
			th.longTold = true
			x.logf("workshop: rule %d %q for %08X still runs after %d frames: %s", key[0], x.Rules[key[0]].Name, th.player.Entity,
				frame-th.began, x.where(th, frame))
		}
		if th.inst != nil {
			if c := th.player.actions(); !stepped[c] && !(th.player.Actions != nil && th.player.Driven) {
				stepped[c] = true
				c.RunFrame(frame, nil)
			}
		}
		if th.abort || th.restart {
			held := x.holds(x.Rules[th.frames[0].rule], th.player, frame, th.ev)
			if th.abort && !held {
				x.logf("workshop: rule %d %q aborts for %08X (conditions false during the wait)", key[0], x.Rules[key[0]].Name, th.player.Entity)
				x.endThread(key, th)
				continue
			}
			if th.restart {
				if !held {
					th.wasOff = true
				} else if th.wasOff {
					if th.inst != nil {
						x.finish(th.player, th.inst)
					}
					*th = thread{frames: []callFrame{{rule: th.frames[0].rule}}, player: th.player, ev: th.ev}
					x.run(key, th, frame)
					continue
				}
			}
		}
		switch {
		case th.inst != nil:
			if !th.player.done(th.inst) {
				waited := frame - th.waitFrom
				if waited > longWait && !th.waitTold {
					th.waitTold = true
					x.logf("workshop: rule %d %q has waited %d frames on graph %04X: running %v, updated %v, finished %v, sent %v, playing %v, states on %v",
						key[0], x.Rules[key[0]].Name, waited, th.inst.Graph.Index, running(th.inst), th.inst.Updated, th.inst.Finished,
						th.inst.Sent, th.player.actions().Playing(th.inst.ID), statesOn(th.inst))
				}
				// shortcut: a finished graph whose frame no client acknowledged goes after sentWait (a stalled rule held
				// `resetting` and froze the parkour after its first checkpoint, live 2026-11-09); find why it was never sent
				if running(th.inst) || waited <= sentWait {
					continue
				}
				x.logf("workshop: rule %d %q goes on without graph %04X's frame reaching a client", key[0], x.Rules[key[0]].Name, th.inst.Graph.Index)
			}
			inst := th.inst
			th.inst, th.abort, th.restart, th.wasOff = nil, false, false, false
			x.finish(th.player, inst)
			if !x.afterGraph(key, th, frame, inst) {
				continue
			}
		case th.until != nil:
			if !expr.Truthy(th.until.Eval(th.ev)) && frame < th.resume {
				continue
			}
			th.until = nil
		case frame < th.resume:
			continue
		case th.restartAt0:
			th.restartAt0 = false
			th.frames[len(th.frames)-1].pc = 0
		}
		if th.waiting {
			th.waiting, th.abort, th.restart, th.wasOff = false, false, false, false
		}
		x.run(key, th, frame)
	}
}

// afterGraph applies a finished action graph's Workshop flow request (runtime.Flow, nodes.workshopFlow): an Abort whose
// condition form passes ends the thread, a Loop that passes runs the action list again from its first action in the next
// frame (so a Loop with no Wait does not spin within a frame; HYPOTHESIS: the catalogue asks for a Wait before a Loop).
// False: the thread does not go on now.
func (x *Executor) afterGraph(key threadKey, th *thread, frame int, inst *runtime.Instance) bool {
	f := inst.Flow
	if f.Kind == runtime.FlowNone {
		return true
	}
	if f.When != runtime.FlowAlways && x.holds(x.Rules[th.frames[0].rule], th.player, frame, th.ev) != (f.When == runtime.FlowIfTrue) {
		return true
	}
	if f.Kind == runtime.FlowAbort {
		if returnFromSub(th) {
			return true
		}
		x.logf("workshop: rule %d %q aborts for %08X", key[0], x.Rules[key[0]].Name, th.player.Entity)
		x.endThread(key, th)
		return false
	}
	th.resume, th.restartAt0 = frame+1, true
	return false
}

// flowActions are Loop and Abort with their conditions, run by the executor: as graphs (0x1377 ... 0x1DA6, a flow request
// STUStatescriptActionAbortCGLogicAction) each went on only once a client acknowledged its frame, 2-3 frames a Loop.
type flowAction struct {
	abort bool
	when  int // 0 always, 1 the argument holds, 2 the rule's conditions hold, 3 they do not
}

var flowActions = map[string]flowAction{
	"Loop": {}, "Loop If": {when: 1}, "Loop If Condition Is True": {when: 2}, "Loop If Condition Is False": {when: 3},
	"Abort": {abort: true}, "Abort If": {abort: true, when: 1}, "Abort If Condition Is True": {abort: true, when: 2},
	"Abort If Condition Is False": {abort: true, when: 3},
}

func (x *Executor) flowHolds(kind flowAction, th *thread, c Call, ev Event, frame int) bool {
	switch kind.when {
	case 1:
		return len(c.Args) > 0 && expr.Truthy(c.Args[0].Eval(ev))
	case 2, 3:
		return x.holds(x.Rules[th.frames[0].rule], th.player, frame, th.ev) == (kind.when == 2)
	}
	return true
}

// waitAction is Wait, run by the executor: the thread goes on after the time, at least the next frame, with the wait's
// behaviour (Abort When False / Restart When True) holding meanwhile. Its graph (0x1370, a StateWait) shows nothing to a client,
// but as a graph each Wait went on only once its frame was sent and acknowledged: a Wait(0.016) loop ran every 3-4 frames
// (501 passes in 30 s, not 1875) and every timer of a script ran slow, and each Wait was mode entity traffic.
func (x *Executor) waitAction(th *thread, c Call, ev Event, frame int) {
	ticks := int(math.Ceil(num(c.Args[0].Eval(ev))*ticksPerSecond - 1e-6))
	th.resume = frame + max(ticks, 1)
	th.waiting, th.abort, th.restart, th.wasOff, th.passWaited = true, c.Flow.Abort, c.Flow.Restart, false, true
	th.waitFrom, th.waitTold = frame, false
}

// returnFromSub ends a called subroutine's frame on an Abort: an Abort in a subroutine reached by Call Subroutine ends that
// subroutine and its caller goes on (the Eichenwalde parkour's icon tables Skip into an entry and Abort out of it, called in
// a loop; ending the whole rule left its map unmade, live 2026-11-09). False: the thread's own rule, which the Abort ends.
func returnFromSub(th *thread) bool {
	if len(th.frames) < 2 {
		return false
	}
	th.frames = th.frames[:len(th.frames)-1]
	return true
}

// run goes on with a thread's actions until it ends or waits.
func (x *Executor) run(key threadKey, th *thread, frame int) {
	for steps := 0; ; steps++ {
		if steps >= stepBudget {
			th.resume = frame + 1
			x.logf("workshop: rule %d %q ran %d actions in one frame: goes on in the next", key[0], x.Rules[key[0]].Name, steps)
			return
		}
		if x.spent >= tickBudget {
			th.resume = frame + 1
			if !x.overran {
				x.overran = true
				x.logf("workshop: the rules ran %d actions in one frame: rule %d %q and the threads after it go on in the next", x.spent, key[0], x.Rules[key[0]].Name)
			}
			return
		}
		x.spent++
		if x.threads[key] != th {
			return // a Start Rule run within this one restarted this rule: the new run goes on, not this one
		}
		top := &th.frames[len(th.frames)-1]
		acts := x.Rules[top.rule].Actions
		if top.pc >= len(acts) {
			th.frames = th.frames[:len(th.frames)-1]
			if len(th.frames) == 0 {
				delete(x.threads, key)
				return
			}
			continue
		}
		j := top.pc
		c := acts[j]
		top.pc = j + 1
		ev := th.ev
		f := c.Flow
		switch f.Kind {
		case FlowNone:
			name := x.ActionNames[c.Action]
			if x.destroyMade(name, c, ev) {
				x.Ran[c.Action]++
				continue
			}
			if name == "Wait" && len(c.Args) > 0 {
				x.Ran[c.Action]++
				x.waitAction(th, c, ev, frame)
				return
			}
			if kind, ok := flowActions[name]; ok {
				x.Ran[c.Action]++
				if !x.flowHolds(kind, th, c, ev, frame) {
					continue
				}
				if kind.abort {
					if returnFromSub(th) {
						continue
					}
					delete(x.threads, key)
					return
				}
				if th.passWaited { // a Wait ran this pass: again at once, as stock's Wait(0.016) loop counts 62.5 a second
					th.passWaited = false
					top.pc = 0
					continue
				}
				th.resume, th.restartAt0 = frame+1, true
				return
			}
			if x.chaseAction(name, c, ev) || x.viewerAction(name, c, ev, th.player, frame) {
				x.Ran[c.Action]++
				continue
			}
			x.noteStatus(name, c, ev)
			x.noteScore(name, c, ev)
			driven := th.player.Actions != nil && th.player.Driven
			inst := x.launchOn(th.player.actions(), !driven, frame, c, ev)
			if inst == nil {
				continue
			}
			x.noteMade(name, inst, th.player, ev)
			if !th.player.done(inst) {
				th.inst, th.abort, th.restart, th.passWaited = inst, c.Flow.Abort, c.Flow.Restart, true
				th.waitFrom, th.waitTold = frame, false
				return
			}
			x.finish(th.player, inst)
			if !x.afterGraph(key, th, frame, inst) {
				return
			}
		case FlowAbort:
			if returnFromSub(th) {
				continue
			}
			delete(x.threads, key)
			return
		case FlowIf:
			if !expr.Truthy(f.Cond.Eval(ev)) {
				top.pc = x.branch(acts, f.Jump, ev)
			}
		case FlowElseIf, FlowElse:
			top.pc = f.End + 1 // reached from the end of the branch before it
		case FlowWhile:
			if !expr.Truthy(f.Cond.Eval(ev)) {
				top.pc = f.End + 1
			}
		case FlowFor:
			x.setVar(ev, f, f.Start.Eval(ev))
			if !x.forHolds(ev, f) {
				top.pc = f.End + 1
			}
		case FlowEnd:
			if f.Jump < 0 {
				break
			}
			open := acts[f.Jump].Flow
			switch open.Kind {
			case FlowWhile:
				top.pc = f.Jump
			case FlowFor:
				x.setVar(ev, open, expr.F32(num(x.getVar(ev, open))+num(open.Step.Eval(ev))))
				if x.forHolds(ev, open) {
					top.pc = f.Jump + 1
				}
			}
		case FlowBreak:
			top.pc = f.End + 1
		case FlowContinue:
			top.pc = f.End
		case FlowSkip, FlowSkipIf:
			if f.Kind == FlowSkip || expr.Truthy(f.Cond.Eval(ev)) {
				// A negative or NaN count skips nothing; a count past the end ends the actions of this rule or subroutine.
				n := num(f.Count.Eval(ev))
				if !(n > 0) {
					n = 0
				}
				top.pc = j + 1 + int(min(n, float64(len(acts))))
			}
		case FlowCall:
			const maxCallDepth = 64
			if sub, ok := x.subs[f.Sub]; ok && len(th.frames) < maxCallDepth {
				th.frames = append(th.frames, callFrame{rule: sub})
			}
		case FlowStartRule:
			sub, ok := x.subs[f.Sub]
			if !ok {
				break
			}
			k := threadKey{uint64(sub), key[1]}
			if k == key { // the rule starts itself: Restart Rule begins it again in this thread, as a Loop does
				if !f.Restart {
					break
				}
				th.frames = []callFrame{{rule: sub}}
				if th.passWaited {
					th.passWaited = false
					continue
				}
				th.resume, th.restartAt0 = frame+1, true
				return
			}
			if old := x.threads[k]; old != nil {
				if !f.Restart {
					break // "Do Nothing": the running one goes on
				}
				x.endThread(k, old)
			}
			x.startThread(k, sub, th.player, frame, ev)
		case FlowSetVar:
			x.Ran[c.Action]++
			v := f.Value.Eval(ev)
			i := -1
			if f.At != nil {
				if i = int(num(f.At.Eval(ev))); i < 0 || i >= maxArray {
					break
				}
			}
			for _, owner := range x.varOwners(ev, f) {
				cur := x.readVar(owner, f)
				if i < 0 {
					x.writeVar(owner, f, modifyValue(ev, f.Op, cur, v))
					continue
				}
				old, _ := cur.(expr.Array) // "If the Variable's Value is not an array, then its Value becomes an empty array"
				arr := append(expr.Array{}, old...)
				for len(arr) <= i {
					arr = append(arr, 0.0) // the elements before a new index are 0 (editor description)
				}
				arr[i] = clampElem(modifyValue(ev, f.Op, arr[i], v))
				x.writeVar(owner, f, arr)
			}
		case FlowWaitUntil:
			th.until = f.Cond
			th.resume = frame + int(math.Ceil(num(f.Count.Eval(ev))*ticksPerSecond))
			if expr.Truthy(f.Cond.Eval(ev)) {
				th.until = nil
				continue
			}
			th.passWaited = true
			return
		}
	}
}

// branch is where an If or Else If whose condition is false goes on: the next Else If whose condition holds, the inside of
// the Else, or after the End.
func (x *Executor) branch(acts []Call, at int, ev Event) int {
	for at < len(acts) {
		f := acts[at].Flow
		switch f.Kind {
		case FlowElseIf:
			if expr.Truthy(f.Cond.Eval(ev)) {
				return at + 1
			}
			at = f.Jump
		default: // Else, End
			return at + 1
		}
	}
	return at
}

func (x *Executor) forHolds(ev Event, f Flow) bool {
	v, stop, step := num(x.getVar(ev, f)), num(f.Stop.Eval(ev)), num(f.Step.Eval(ev))
	if step >= 0 {
		return v < stop
	}
	return v > stop
}

// getVar / setVar read and write a For loop's variable (For Global Variable: the settings entity's; For Player Variable:
// the player's, "If multiple players are specified, the first player is used") in the store the graphs write.
func (x *Executor) getVar(ev Event, f Flow) expr.Value {
	if owners := x.varOwners(ev, f); len(owners) > 0 {
		return x.readVar(owners[0], f)
	}
	return nil
}

func (x *Executor) setVar(ev Event, f Flow, v expr.Value) {
	if owners := x.varOwners(ev, f); len(owners) > 0 {
		x.writeVar(owners[0], f, v)
	}
}

// varOwners are the entities whose variable f names, its player evaluated once: the settings entity for a global, else each
// player the value names (Set / Modify Player Variable: "If multiple Players are provided, each of their Variables will be
// set"). None without a store.
func (x *Executor) varOwners(ev Event, f Flow) []uint32 {
	switch {
	case x.Vars == nil:
		return nil
	case f.Var.Global:
		return []uint32{x.Vars.Entity}
	}
	return expr.Entities(f.Var.Of.Eval(ev))
}

func (x *Executor) readVar(owner uint32, f Flow) expr.Value {
	key := int(expr.EntityVarKey(f.Var.Index))
	if f.Var.Global {
		return x.Vars.EntityVar(owner, key)
	}
	v, _ := x.Vars.PlayerVar(owner, key)
	return v
}

func (x *Executor) writeVar(owner uint32, f Flow, v expr.Value) {
	x.Vars.WriteEntityVar(owner, int(expr.EntityVarKey(f.Var.Index)), v)
}

// statesOn names the nodes of an instance's states that are on.
func statesOn(inst *runtime.Instance) []string {
	var out []string
	for _, st := range inst.States() {
		if st.Active {
			out = append(out, fmt.Sprintf("n%d %s", st.Node.Pos, st.Node.Class))
		}
	}
	return out
}

// where is a thread's place: its call frames (rule, next action) and what it waits on.
func (x *Executor) where(th *thread, frame int) string {
	var parts []string
	for _, f := range th.frames {
		name := ""
		if f.pc > 0 && f.pc-1 < len(x.Rules[f.rule].Actions) {
			name = x.ActionNames[x.Rules[f.rule].Actions[f.pc-1].Action]
		}
		parts = append(parts, fmt.Sprintf("%q action %d (%s)", x.Rules[f.rule].Name, f.pc-1, name))
	}
	wait := "nothing"
	switch {
	case th.inst != nil:
		wait = fmt.Sprintf("graph %04X", th.inst.Graph.Index)
	case th.until != nil:
		wait = fmt.Sprintf("a Wait Until, %d frames left", th.resume-frame)
	case th.resume > frame:
		wait = fmt.Sprintf("%d frames", th.resume-frame)
	}
	return strings.Join(parts, " > ") + "; waits on " + wait
}

// Running lists the running threads and where each stands (Executor.where), for tests and logs.
func (x *Executor) Running() []string {
	var out []string
	for key, th := range x.threads {
		out = append(out, fmt.Sprintf("rule %d %q for %08X: %s", key[0], x.Rules[key[0]].Name, th.player.Entity, x.where(th, x.frame)))
	}
	sort.Strings(out)
	return out
}
