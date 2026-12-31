// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"math/rand"
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
)

func TestDeferredQueuesKeepEqualPriorityInInsertionOrder(t *testing.T) {
	var c Component
	i := &Instance{Comp: &c}
	for sequence, priority := range []float64{2, -1, 0, 2, 0, 3} {
		i.AddDeferred(priority, sequence, nil)
		c.AddDeferred(priority, sequence, nil)
		c.AddTickDeferred(priority, sequence, nil)
	}
	for _, list := range [][]Deferred{i.Deferred, c.Deferred, c.TickDeferred} {
		var got []int
		for _, action := range list {
			got = append(got, action.Counter)
		}
		if !slices.Equal(got, []int{1, 2, 4, 0, 3, 5}) {
			t.Fatalf("deferred order %v", got)
		}
	}
}

func TestNextEventTimeTracksQueueHeadChanges(t *testing.T) {
	c, first, _ := orderRig(t, nil, nil)
	second, err := c.Create(first.Graph, NoID, first, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int, found bool) {
		t.Helper()
		if got, ok := c.nextEventTime(); got != want || ok != found {
			t.Fatalf("next event = %d, %v; want %d, %v", got, ok, want, found)
		}
	}
	check(0, false)
	first.Post(&Event{Time: 30, Kind: SetVar, Target: expr.VarRef{Scope: expr.InstanceScope, ID: 5}, Value: 7})
	check(30, true)
	head := &Event{Time: 50}
	first.PostFront(head)
	check(50, true)
	timer := &State{Inst: second}
	second.Post(&Event{Time: 20, Kind: Timer, State: timer, Param: 1})
	check(20, true)
	if !timer.CancelTimer(1) {
		t.Fatal("the queued timer was missing")
	}
	check(50, true)
	first.CancelWhere(func(e *Event) bool { return e == head })
	check(30, true)
	c.Postpone(15)
	check(45, true)
	c.RunFrame(2, nil)
	check(0, false)
	second.Post(&Event{Time: 60})
	check(60, true)
	c.Stop(second)
	check(0, false)
	first.Post(&Event{Time: 70})
	check(70, true)
	c.Destroy(first)
	check(0, false)
}

// A taken transition's abort runs before the begin its path queued: the client's TryComplete reads the event
// counter before IsComplete and links the abort after the last event at now allocated before it (
// ), so the state ends (its end plugs, its subgraph's aborts) before its target begins.
func TestATakenTransitionsAbortRunsBeforeTheBeginItsPathQueued(t *testing.T) {
	t.Parallel()
	c, _, log := orderRig(t, []int{0, 1}, []int{2},
		stateJSON(0, 0, logStateClass, `, "m_transitionPlug": `+transitionTo(1)),
		stateJSON(1, 1, logStateClass, ``),
		entryJSON(2, 0))
	c.RunFrame(0, nil)
	if want := "begin n0, abort n0, begin n1"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A state whose finish is queued at now and whose transition is taken ends aborted, not finished: after linking the abort,
// the client's TryComplete drops the state's finish queued at now.
func TestATakenTransitionDropsTheFinishQueuedAtNow(t *testing.T) {
	t.Parallel()
	c, _, log := orderRig(t, []int{0, 1}, []int{2},
		stateJSON(0, 0, logFinishClass, `, "m_transitionPlug": `+transitionTo(1)),
		stateJSON(1, 1, logStateClass, ``),
		entryJSON(2, 0))
	c.RunFrame(0, nil)
	if want := "begin n0, abort n0, begin n1"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A variable's watchers are told from the last registered to the first: the client's comp_mark_changed walks
// the watcher array down from its count less one.
func TestAVariablesWatchersAreToldLastRegisteredFirst(t *testing.T) {
	t.Parallel()
	c, inst, log := orderRig(t, []int{0, 1}, []int{2},
		stateJSON(0, 0, logStateClass, watchVar(5)),
		stateJSON(1, 1, logStateClass, watchVar(5)),
		entryJSON(2, 0, 1))
	c.RunFrame(0, nil)
	log.lines = nil
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 5}, true, 1)
	c.RunFrame(1, nil)
	if want := "changed n1, changed n0"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A watcher that goes is replaced in the array by the last one: the client's removal (and for a state's
// whole unsubscribe) moves the last entry into its place, so of A, B, C, D with A gone the array is D, B, C, told C, B, D.
func TestAWatcherThatGoesIsReplacedByTheLast(t *testing.T) {
	t.Parallel()
	c, inst, log := orderRig(t, []int{0, 1, 2, 3}, []int{4},
		stateJSON(0, 0, logStateClass, watchVar(5)),
		stateJSON(1, 1, logStateClass, watchVar(5)),
		stateJSON(2, 2, logStateClass, watchVar(5)),
		stateJSON(3, 3, logStateClass, watchVar(5)),
		entryJSON(4, 0, 1, 2, 3))
	c.RunFrame(0, nil)
	inst.State(0).End(false)
	log.lines = nil
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 5}, true, 1)
	c.RunFrame(1, nil)
	if want := "changed n2, changed n1, changed n3"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A variable that only a state's transitions read posts the state's check at the write, and the class is not told of it:
// the client's register puts a read made while the state tries its transitions (+0x1B3, set by TryComplete
// ) on the state's transition node (+0x148), whose notice is a check event (comp_mark_changed
// ), and the change event (9) runs the class's hook alone. Here n7's begin writes
// the variable and begins n3, whose begin clears it: the check runs first and still sees it set.
func TestAVariableTheTransitionsReadPostsTheirCheckAtTheWrite(t *testing.T) {
	t.Parallel()
	c, _, log := orderRig(t, []int{0, 1, 3, 7}, []int{4},
		stateJSON(0, 0, logStateClass, `, "m_transitionPlug": [{"$": "STUStatescriptOutputPlug", "links": [[2, "m_inPlug"]]}]`),
		stateJSON(1, 1, logStateClass, ``),
		ifVarJSON(2, 5, 1),
		stateJSON(3, 2, logStateClass, `, "m_onBeginPlug": `+beginPlugTo(6)),
		entryJSON(4, 0, 7),
		setJSON(5, 5, 1, 3),
		setJSON(6, 5, 0),
		stateJSON(7, 3, logStateClass, `, "m_onBeginPlug": `+beginPlugTo(5)))
	c.RunFrame(0, nil)
	if want := "begin n0, begin n7, begin n3, abort n0, begin n1"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A ticking state begun during an update is ticked in that update: the client's fresh begin sets the tick stamp +0x58 to -1
// , and the tick walk ticks every active state whose stamp is not the clock.
func TestATickingStateBegunInAnUpdateIsTickedInIt(t *testing.T) {
	t.Parallel()
	c, _, log := orderRig(t, []int{0}, []int{1},
		stateJSON(0, 0, logTickClass, ``),
		entryJSON(1, 0))
	c.RunFrame(0, nil)
	if want := "begin n0, tick n0 at 0, tick n0 at 15"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// The deferred phase queues each deferred state's prebuilt timer event with the FIFO insert,
// last entry first, and the update drains again: the deferred run comes after the events the ticks queued at
// now, as a timer whose dispatch then tries the state's transitions. Here n2's first tick requests n3's
// begin; the Defer n0's run writes #5, which its transition reads.
func TestTheDeferredPhaseRunsAfterTheEventsTheTicksQueued(t *testing.T) {
	t.Parallel()
	c, _, log := orderRig(t, []int{0, 1, 2, 3}, []int{6},
		stateJSON(0, 0, logDeferClass, `, "m_onDeferredPlug": `+beginPlugTo(5)+
			`, "m_transitionPlug": [{"$": "STUStatescriptOutputPlug", "links": [[4, "m_inPlug"]]}]`),
		stateJSON(1, 1, logStateClass, ``),
		stateJSON(2, 2, logTickClass, `, "m_tickBegin": 3`),
		stateJSON(3, 3, logStateClass, ``),
		ifVarJSON(4, 5, 1),
		setJSON(5, 5, 1),
		entryJSON(6, 0, 2))
	c.RunFrame(0, nil)
	want := "begin n0, begin n2, tick n2 at 0, begin n3, deferred n0, abort n0, begin n1, tick n2 at 15"
	if log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A state whose transitions read an answer of the world (no variable) is polled at the start of each update, before the
// drain: the update calls ss_inst_poll_states (vt+0x148, TryComplete, for every state of the poll list)
// before its loop of drain, ticks and deferred runs. Here the timer n2 runs in the same update and clears the answer: the
// poll has already taken n0's transition.
func TestAPolledTransitionIsTriedAtTheStartOfTheUpdate(t *testing.T) {
	t.Parallel()
	c, _, log := orderRig(t, []int{0, 1, 2}, []int{4},
		stateJSON(0, 0, logStateClass, `, "m_transitionPlug": [{"$": "STUStatescriptOutputPlug", "links": [[3, "m_inPlug"]]}]`),
		stateJSON(1, 1, logStateClass, ``),
		stateJSON(2, 2, logStateClass, `, "m_timer": 16`),
		ifAnswerJSON(3, 1),
		entryJSON(4, 0, 2))
	c.RunFrame(0, nil)
	log.answer = true
	c.RunFrame(1, nil)
	if want := "begin n0, begin n2, timer n2, abort n0, begin n1"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A child's stop aborts its states in the order of their m_states index, not the order they were made: the stop
// walks the instance's state array (+0xA0, count +0xA8) from index 0.
func TestAChildsStopAbortsItsStatesInIndexOrder(t *testing.T) {
	t.Parallel()
	c, inst, log := orderRig(t, []int{0, 1}, nil,
		stateJSON(0, 0, logStateClass, ``),
		stateJSON(1, 1, logStateClass, ``))
	c.RunFrame(0, nil)
	child, err := c.Create(inst.Graph, NoID, inst, 0, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	child.State(1).Begin(0)
	child.State(0).Begin(0)
	log.lines = nil
	c.Stop(child)
	if want := "abort n0, abort n1"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A message entry's filter is tested when the message is delivered, not when the entry's event runs: the client's delivery
// tests the entry's m_filter (+0xC0) against the sender before it queues the bindings and the entry
// (instance slot 53). Here the filter admits the sender at the delivery and refuses it before the event runs.
func TestAMessageEntrysFilterIsTestedAtTheDelivery(t *testing.T) {
	t.Parallel()
	const message = 0x0B00000000000ABC
	c, _, log := orderRig(t, nil, nil,
		messageEntryJSON(0, message, 1),
		actionJSON(1, logActionClass, ``))
	c.RunFrame(0, nil)
	log.answer = true
	c.SendMessage(message, nil, 0x80000010)
	log.answer = false
	c.RunFrame(1, nil)
	if want := "run n1"; log.String() != want {
		t.Fatalf("order %q, want %q", log, want)
	}
}

// A head insert links the event as the queue's head with no compare of times, ahead of an event of an earlier time
// still queued (one posted at a clock the component has since passed without an update of the instance).
func TestAHeadInsertGoesAheadOfAnEarlierEvent(t *testing.T) {
	t.Parallel()
	c := NewComponent(Config{Names: &expr.Names{}})
	i := &Instance{Comp: c, ID: 5, Initialized: true}
	earlier := &Event{Kind: -1}
	i.Post(earlier)
	c.Now = 10
	head := &Event{Kind: -1}
	i.PostFront(head)
	if q := i.Queue(); len(q) != 2 || q[0] != head || head.Time != 10 {
		t.Fatalf("queue %v (head at %d), want the head insert first, at the clock", q, head.Time)
	}
}

// A graph launched with the idle stop (a PlayScript action's m_persistIfIdle 0) stops itself at the end of an update two frames
// past its start once nothing is queued, no state is on and every entry left is a message or play entry: (flag 0x800,
// queue +0xD8 empty, +0x58 + 1 below the component's frame, no active state), then the stop vt+0x170.
func TestAnIdleLaunchedGraphStopsTwoFramesAfterItsStart(t *testing.T) {
	t.Parallel()
	const message = 0x0B00000000000ABC
	for _, tc := range []struct {
		name     string
		idleStop bool
		stateOn  bool
		stops    bool
	}{
		{"idle stop, idle", true, false, true},
		{"idle stop, a state on", true, true, false},
		{"no idle stop", false, false, false},
	} {
		c, root, _ := orderRig(t, []int{0}, nil,
			stateJSON(0, 0, logStateClass, ``),
			messageEntryJSON(1, message))
		c.RunFrame(0, nil)
		made := c.Launch(Launch{Graph: root.Graph, Policy: LaunchAnother, IdleStop: tc.idleStop})
		if tc.stateOn {
			made.State(0).Begin(0)
		}
		c.RunFrame(1, nil)
		if c.Instance(made.ID) != made {
			t.Fatalf("%s: stopped in its first frame after the start", tc.name)
		}
		c.RunFrame(2, nil)
		c.RunFrame(3, nil)
		if stopped := c.Instance(made.ID) != made; stopped != tc.stops {
			t.Errorf("%s: stopped %v, want %v", tc.name, stopped, tc.stops)
		}
	}
}

// An instance's deferred list takes at most 500 adds in one update: compares the add count +0x31C with 0x1F4
// and only logs the 501st; the update core clears the count at its start.
func TestTheDeferredListTakes500AddsAnUpdate(t *testing.T) {
	t.Parallel()
	c := NewComponent(Config{Names: &expr.Names{}})
	i := &Instance{Comp: c, ID: 5, Initialized: true}
	for n := 0; n < 501; n++ {
		i.AddDeferred(0, 0, &State{Inst: i})
	}
	if len(i.Deferred) != 500 {
		t.Fatalf("%d entries after 501 adds in one update, want 500", len(i.Deferred))
	}
}

// The queue keeps its events' order while its head runs, events go in and events are dropped, whatever room the taken ones left.
func TestTheQueueHoldsItsEventsInOrderInItsRoom(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewSource(5))
	i := &Instance{Comp: &Component{}}
	var want []*Event
	for step := range 20000 {
		switch n := random.Intn(20); {
		case n < 9:
			at, e := random.Intn(len(want)+1), &Event{Param: step}
			if n < 3 {
				at = 0
			}
			i.insertEvent(at, e)
			want = slices.Insert(want, at, e)
		case n < 18 && len(want) > 0:
			i.takeEvent()
			want = want[1:]
		case n == 18:
			drop := func(e *Event) bool { return e.Param%7 == step%7 }
			i.CancelWhere(drop)
			want = slices.DeleteFunc(slices.Clone(want), drop)
		case step%50 == 0:
			i.setQueue(nil)
			want = nil
		}
		if !slices.Equal(i.queue, want) {
			t.Fatalf("step %d: the queue holds %v, want %v", step, i.queue, want)
		}
		live := 0
		for _, e := range i.queueRoom[:cap(i.queueRoom)] {
			if e != nil {
				live++
			}
		}
		if live != len(want) {
			t.Fatalf("step %d: the room keeps %d events alive, the queue has %d", step, live, len(want))
		}
	}
}
