// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// aiWorld is a world with an AI: it keeps the AI states it is told of, in order, and whether each was on.
type aiWorld struct {
	runtime.BaseWorld
	told []nodes.AIState
	on   []bool
}

func (w *aiWorld) TakesAI() bool { return true }

func (w *aiWorld) AIState(s nodes.AIState, on bool) {
	w.told = append(w.told, s)
	w.on = append(w.on, on)
}

// A move is a request while it is on, with its arrival distance evaluated; the engine's event 3 runs its plug m_onPathFollowArrived, and
// its end tells the engine it is off.
func TestAMoveIsTheAIsRequestWhileOnAndItsArrivedEventRunsItsPlug(t *testing.T) {
	t.Parallel()
	w := &aiWorld{}
	c, inst := rigOn(t, w, []int{0, 1},
		node(0, 0, stuname.STUStatescriptStateAIMoveDesire, fmt.Sprintf(`, "m_overrideArrivalRadius": %s, "m_onPathFollowArrived": %s`, floatVar(0.5), plug(1))),
		node(1, 1, "STUStatescriptState", ""))
	inst.State(0).Begin(0)
	if len(w.told) != 1 || !w.on[0] || w.told[0].Kind != "move" || expr.Float(w.told[0].Fields["overrideArrivalRadius"]) != 0.5 {
		t.Fatalf("the AI was told %+v", w.told)
	}
	w.told[0].Event(3)
	c.RunFrame(1, nil)
	if !inst.State(1).Active {
		t.Error("the arrived event did not run " + stuname.M_onPathFollowArrived)
	}
	inst.State(0).End(false)
	if last := len(w.on) - 1; w.on[last] || w.told[last].Key != w.told[0].Key {
		t.Errorf("the end told %+v on %v", w.told[last], w.on[last])
	}
}

// Without an AI the move is a plain state that tells no one, as before.
func TestAMoveInAWorldWithNoAITellsNoOne(t *testing.T) {
	t.Parallel()
	_, inst := rigOn(t, &runtime.BaseWorld{}, []int{0}, node(0, 0, stuname.STUStatescriptStateAIMoveDesire, `, "m_overrideArrivalRadius": `+floatVar(0.5)))
	inst.State(0).Begin(0)
	if !inst.State(0).Active {
		t.Error("the move is not on")
	}
}

// The aim request and the order begin through the fire request's begin (FC16FF45 slot 12 calls it,
// 84B48F1A's slot 12 is it), which aborts the state when the entity carries no bot host component: a hero's aim request
// (Sombra, Ana graphs) ends at once, as AiFireState does, and stays on only where the AI takes it (vq25).
func TestTheAimAndOrderRequestsEndAtOnceOffABotsBody(t *testing.T) {
	t.Parallel()
	for _, class := range []string{stuname.STUStatescriptStateAIFaceVector, stuname.STUStatescriptStateAIFaceVelocity, stuname.STUStatescriptStateAIFaceAim} {
		c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0}, node(0, 0, class, ""))
		inst.State(0).Begin(0)
		c.RunFrame(1, nil)
		if inst.State(0).Active {
			t.Errorf("%s stays on off a bot's body", class)
		}
		w := &aiWorld{}
		_, inst = rigOn(t, w, []int{0}, node(0, 0, class, ""))
		inst.State(0).Begin(0)
		if !inst.State(0).Active || len(w.told) != 1 {
			t.Errorf("%s in a world that takes AI: on %v, told %d", class, inst.State(0).Active, len(w.told))
		}
	}
}

// In a world that takes AI the fire request stays on and is told with the input it presses.
func TestAFireRequestIsTheAIsInAWorldThatTakesAI(t *testing.T) {
	t.Parallel()
	w := &aiWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, stuname.STUStatescriptStateAIFaceAim, `, "m_weaponID": {"$": "STUConfigVarIdentifier", "m_identifier": "0x0D80000000000123"}`))
	inst.State(0).Begin(0)
	if !inst.State(0).Active || len(w.told) != 1 || w.told[0].Kind != "face-aim" {
		t.Fatalf("on %v, told %+v", inst.State(0).Active, w.told)
	}
	if id, ok := w.told[0].Fields["weaponID"].(expr.Asset); !ok || id.GUID != guidname.IdentifierDistortionAmount {
		t.Errorf("the input %v", w.told[0].Fields["weaponID"])
	}
}

// The engine picks the behaviour of the highest utility among those whose conditions hold, and keeps the selected one on a tie.
func TestTheEnginePicksTheBehaviourOfTheHighestUtilityThatHolds(t *testing.T) {
	t.Parallel()
	b := func(key int, utility float64, holds, selected bool) nodes.AIState {
		return nodes.AIState{Kind: "behaviour", Key: [3]int{key}, Fields: map[string]expr.Value{"utility": utility, "holds": holds, "selected": selected}}
	}
	got, ok := nodes.PickBehaviour([]nodes.AIState{b(1, 2, true, false), b(2, 5, false, false), b(3, 3, true, false)}, "behaviour", 0)
	if !ok || got.Key[0] != 3 {
		t.Errorf("picked %v %v, want 3", got.Key, ok)
	}
	got, _ = nodes.PickBehaviour([]nodes.AIState{b(1, 3, true, false), b(2, 3, true, true)}, "behaviour", 0)
	if got.Key[0] != 2 {
		t.Errorf("on a tie picked %v, want the selected 2", got.Key)
	}
	if _, ok := nodes.PickBehaviour([]nodes.AIState{b(1, 3, false, false)}, "behaviour", 0); ok {
		t.Error("picked a behaviour whose conditions do not hold")
	}
}

// Catches: the controller's inertia bonus (STUAIBehaviorComponent.m_currentScoreInertiaBonus, 0.1 on every controller of the
// data) read by nothing, so a unit dropped what it was doing for any behaviour of a hair more utility; and the cap
// (m_globalUtilityCap) not bounding the running one's raised score.
func TestTheRunningBehaviourGainsTheInertiaBonusUpToItsCap(t *testing.T) {
	t.Parallel()
	b := func(key int, utility, limit float64, selected bool) nodes.AIState {
		return nodes.AIState{Kind: "behaviour", Key: [3]int{key}, Fields: map[string]expr.Value{
			nodes.BehaviourUtility: utility, nodes.BehaviourCap: limit, nodes.BehaviourHolds: true, nodes.BehaviourSelected: selected}}
	}
	for _, tc := range []struct {
		name     string
		requests []nodes.AIState
		want     int
	}{
		{"the running 0.8 against 0.85", []nodes.AIState{b(1, 0.8, 1, true), b(2, 0.85, 1, false)}, 1},
		{"the running 0.8 against 0.95", []nodes.AIState{b(1, 0.8, 1, true), b(2, 0.95, 1, false)}, 2},
		{"the running 0.7 ties 0.8 in float32", []nodes.AIState{b(1, 0.8, 1, false), b(2, float64(float32(0.7)), 1, true)}, 2},
		{"a running cap of 0.95 against 0.99", []nodes.AIState{b(1, 0.95, 0.95, true), b(2, 0.99, 1, false)}, 2},
		{"staging reaches the cap without inertia", []nodes.AIState{b(1, 0.94000006, 1, true), b(2, 1, 1, false)}, 2},
		{"staging scores first in request order", []nodes.AIState{b(2, 1, 1, false), b(1, 0.94000006, 1, true)}, 2},
		{"equal authored utility at the cap", []nodes.AIState{b(2, 1, 1, false), b(1, 1, 1, true)}, 1},
	} {
		if got, _ := nodes.PickBehaviour(tc.requests, "behaviour", float64(float32(0.1))); got.Key[0] != tc.want {
			t.Errorf("%s: picked %d, want %d", tc.name, got.Key[0], tc.want)
		}
	}
}

// The keeper's out variable holds a handle {kind 2, instance, state} from its begin, which the client's rewinder reads to
// find the keeper's ring, and keeps it after its end: the keeper ends in the frame the rewinder begins, and a cleared variable
// in that frame left the rewinder with no ring.
func TestTheHistoryKeeperKeepsItsHandleForTheRewinderAfterItEnds(t *testing.T) {
	t.Parallel()
	w := &aiWorld{}
	c, inst := rigOn(t, w, []int{0},
		node(0, 0, stuname.STUStatescriptStateHistoryBuilder, fmt.Sprintf(`, "m_historyDuration": %s, "m_samplesPerSec": %s, "m_out_Handle": %s`, floatVar(10), floatVar(10), dynamicVar(77))))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if len(w.told) != 1 || w.told[0].Kind != "history" {
		t.Fatalf("the AI was told %+v", w.told)
	}
	want := expr.Handle{Kind: 2, Instance: inst.ID, State: 0}
	if got := varOf(inst, 77); !expr.Same(got, want) {
		t.Fatalf("the variable holds %v, want %v", got, want)
	}
	inst.State(0).End(false)
	c.RunFrame(2, nil)
	if got := varOf(inst, 77); !expr.Same(got, want) {
		t.Errorf("the variable after the keeper ended holds %v, want the handle %v kept", got, want)
	}
}

// A move's subgraph runs once per run flag: a second event 5 while the flag is on does not begin it again,
// and event 6 clears the flag so that the next 5 does.
func TestAMovesSubgraphRunsOncePerRunFlag(t *testing.T) {
	t.Parallel()
	w := &aiWorld{}
	c, inst := rigOn(t, w, []int{0, 1},
		node(0, 0, stuname.STUStatescriptStateAIMoveDesire, fmt.Sprintf(`, "m_overrideArrivalRadius": %s, "m_pathFollowingSubgraph": %s`, floatVar(0.5), plug(1))),
		node(1, 1, "STUStatescriptState", ""))
	inst.State(0).Begin(0)
	w.told[0].Event(5)
	c.RunFrame(1, nil)
	if !inst.State(1).Active {
		t.Fatal("event 5 did not run the subgraph")
	}
	inst.State(1).End(true)
	w.told[0].Event(5)
	c.RunFrame(2, nil)
	if inst.State(1).Active {
		t.Error("a second event 5 began the subgraph again while its flag was on")
	}
	w.told[0].Event(6)
	w.told[0].Event(5)
	c.RunFrame(3, nil)
	if !inst.State(1).Active {
		t.Error("event 5 after event 6 did not run the subgraph")
	}
}

// Catches: a patrol that stood at its first stop for good: 0xB6F's wait n6 ends in the move desire's m_findNewPath, which went to
// the base's begin (a state already on ignores it), so the engine was never asked for a next point.
func TestAPulseIntoFindNewPathAsksForANewDestination(t *testing.T) {
	t.Parallel()
	w := &aiWorld{}
	c, inst := rigOn(t, w, []int{0, 1},
		node(0, 0, "STUStatescriptStateAIMoveDesire", fmt.Sprintf(`, "m_overrideArrivalRadius": %s`, floatVar(0.5))),
		node(1, 1, "STUStatescriptState", `, "m_onBeginPlug": {"$": "STUStatescriptOutputPlug", "links": [[0, "m_findNewPath"]]}`))
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	c.RunFrame(1, nil)
	last := w.told[len(w.told)-1]
	if last.Repaths != 1 || !w.on[len(w.on)-1] {
		t.Fatalf("after the pulse the AI was told %+v, want Repaths 1 and the desire still on", last)
	}
}

// weaponWorld is a world that takes AI and knows its controller's targeting table: channel 0 holds the weapon 0x123.
type weaponWorld struct{ aiWorld }

func (w *weaponWorld) HasComponent(uint32, string) bool   { return true }
func (w *weaponWorld) ControllerOf(uint32) (uint32, bool) { return 7, true }
func (w *weaponWorld) AimsWeapon(controller uint32, channel int, weapon uint64) (bool, bool) {
	return controller == 7 && channel == 0 && weapon == 0x0D80000000000123, true
}

// Catches: a face-aim request for a weapon the controller's targeting channel does not hold stayed on. The client's request
// maker makes none when its table lacks the weapon in the channel m_aimChannelToFace names, and the
// state aborts.
func TestAFaceAimRequestNeedsItsWeaponInTheChannel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		channel, weapon string
		on              bool
	}{
		{"0", "0x0D80000000000123", true},
		{"1", "0x0D80000000000123", false},
		{"0", "0x0D80000000000456", false},
	} {
		w := &weaponWorld{}
		_, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateAIFaceAim",
			`, "m_aimChannelToFace": {"$": "STUConfigVarInt", "m_value": `+tc.channel+`}, "m_weaponID": {"$": "STUConfigVarIdentifier", "m_identifier": "`+tc.weapon+`"}`))
		inst.State(0).Begin(0)
		inst.Comp.RunFrame(1, nil)
		if inst.State(0).Active != tc.on {
			t.Errorf("channel %s weapon %s: on %v, want %v", tc.channel, tc.weapon, inst.State(0).Active, tc.on)
		}
	}
}

// ropeWorld is a world that takes AI and hangs ropes: the rope of every key has the status given.
type ropeWorld struct {
	aiWorld
	status int
}

func (w *ropeWorld) RopeStatus([3]int) int { return w.status }

// Catches: a Tether whose rope broke stayed on (its engine events, 1 and 2, had no client counterpart and nothing raised them).
// The client's class has no event handler; its update aborts
// the state when the movement state's rope block reads 2, broken.
func TestATetherAbortsWhenItsRopeBreaks(t *testing.T) {
	t.Parallel()
	w := &ropeWorld{status: 1}
	c, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateTether", ""))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	c.RunFrame(2, nil)
	if !inst.State(0).Active {
		t.Fatal("the Tether ended while its rope held")
	}
	w.status = 2
	c.RunFrame(3, nil)
	c.RunFrame(4, nil)
	if inst.State(0).Active {
		t.Fatal("the Tether stayed on after its rope broke")
	}
}

// Catches: the face-velocity and face-vector states aborted under a made controller, whose targeting table holds no weapon 0 in
// channel 9999: they share the face-aim's type, but their request makers look in no table.
func TestOnlyTheFaceAimLooksInTheWeaponTable(t *testing.T) {
	t.Parallel()
	for _, class := range []string{"STUStatescriptStateAIFaceVelocity", "STUStatescriptStateAIFaceVector"} {
		w := &weaponWorld{}
		_, inst := rigOn(t, w, []int{0}, node(0, 0, class, ""))
		inst.State(0).Begin(0)
		inst.Comp.RunFrame(1, nil)
		if !inst.State(0).Active {
			t.Errorf("%s ended under a controller whose table lacks its (absent) weapon", class)
		}
	}
}

// Catches: the Trooper's formation state (0x102F n87: 5 m, leader #11187) telling the AI nothing, so its request never reached
// driver.MoveMutators. On, it is the AI's request, read as the client's builder reads it: the distance and the
// leader entity.
func TestTheFormationStateIsTheAIsRequestWhileOn(t *testing.T) {
	t.Parallel()
	w := &aiWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateMoveMutatorFormation",
		`, "m_ignoreBeyondDistance": {"$": "STUConfigVarInt", "m_value": 5}, "m_leader": `+dynamicVar(11187)))
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 11187}, true, expr.Entity{ID: 0x77})
	inst.State(0).Begin(0)
	if len(w.told) != 1 || !w.on[0] || w.told[0].Class != "STUStatescriptStateMoveMutatorFormation" || w.told[0].Read == nil {
		t.Fatalf("the AI was told %+v", w.told)
	}
	s := w.told[0]
	if got := expr.Float(s.Read("m_ignoreBeyondDistance", 0, nil)); got != 5 {
		t.Errorf("the distance %v, want 5", got)
	}
	if got := expr.ToEntity(s.Read("m_leader", 0, nil)); got != 0x77 {
		t.Errorf("the leader %X, want entity 0x77", got)
	}
}

// aiFlagWorld is an AI world whose local view native answers on at the frame frame points to.
type aiFlagWorld struct {
	aiWorld
	frame *int
	on    func(frame int) bool
}

func (w *aiFlagWorld) Native(cfg expr.Config, inst *runtime.Instance) expr.Value {
	if cfg["$"] == expr.LocalViewClass {
		return w.on(*w.frame)
	}
	return w.aiWorld.Native(cfg, inst)
}

// A polled behaviour keeps its request while every read of its last evaluation answers as before (runtime.Recheck), tells the
// engine again on the frame a native it read answers otherwise with no variable written, and again when the engine selects
// or deselects it, which no read shows (its "selected" field is the state's own).
// Catches: a recheck that keeps the request when a world answer changed, or when the behaviour was selected or deselected.
func TestAPolledBehaviourIsToldAgainWhenANativeOrItsSelectionChanges(t *testing.T) {
	t.Parallel()
	frame := 0
	w := &aiFlagWorld{frame: &frame, on: func(f int) bool { return f >= 3 }}
	c, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateAIBehavior", `, "m_preConditions": [{"$": "`+expr.LocalViewClass+`"}]`))
	inst.State(0).Begin(0)
	holds := func() []bool {
		var out []bool
		for _, s := range w.told {
			out = append(out, expr.Truthy(s.Fields[nodes.BehaviourHolds]))
		}
		return out
	}
	for frame = 1; frame < 6; frame++ {
		c.RunFrame(frame, nil)
	}
	if got := holds(); fmt.Sprint(got) != "[false true]" {
		t.Fatalf("told holds %v, want [false true]", got)
	}
	w.told[len(w.told)-1].Event(nodes.BehaviourSelect)
	c.RunFrame(6, nil)
	if last := w.told[len(w.told)-1]; len(w.told) != 3 || !expr.Truthy(last.Fields[nodes.BehaviourSelected]) {
		t.Fatalf("after the select the engine was told %d times, last selected %v", len(w.told), last.Fields[nodes.BehaviourSelected])
	}
	w.told[len(w.told)-1].Event(nodes.BehaviourDeselect)
	c.RunFrame(7, nil)
	if last := w.told[len(w.told)-1]; len(w.told) != 4 || expr.Truthy(last.Fields[nodes.BehaviourSelected]) {
		t.Fatalf("after the deselect the engine was told %d times, last selected %v", len(w.told), last.Fields[nodes.BehaviourSelected])
	}
}
