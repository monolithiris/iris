// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// holdWorld is a world that holds messages on the scripts of its match (runtime.Holder), keeping what it holds by target.
type holdWorld struct {
	runtime.BaseWorld
	held map[uint32]int
	sent map[uint32]int
}

func (w *holdWorld) HoldOn(target uint32, d runtime.Delivery) bool { w.held[target]++; return true }

func (w *holdWorld) ReleaseOn(target uint32, d runtime.Delivery) { w.held[target]-- }

func (w *holdWorld) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	w.sent[target]++
}

// A message state of a body or a controller whose target is the world holds its message for the world through its holder while
// it is on and takes it down at its end (the PvP controller's locked hero, 0x0C90 pos 132), and sends nothing to the null entity.
func TestAWorldMessageOfAHolderIsHeldForTheWorldWhileOn(t *testing.T) {
	t.Parallel()
	w := &holdWorld{held: map[uint32]int{}, sent: map[uint32]int{}}
	c, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateSendGameMessage, `, "m_gameMessage": `+messageCfg(guidname.MessagePlayAsHero)+
		`, "m_target": {"$": "STUStatescriptGameMessageTargetBroadcast"}`))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if w.held[0] != 1 {
		t.Fatalf("held for the world %d times while on, want 1 (sent %v)", w.held[0], w.sent)
	}
	inst.State(0).End(true)
	if w.held[0] != 0 || w.sent[0] != 0 {
		t.Errorf("after the end: held %d, sent %d to the null entity; want 0 and 0", w.held[0], w.sent[0])
	}
}

// signalWorld is a world that holds signals (nodes.Signals): it counts them, and keeps each delivery raised or refreshed with
// its parameter 0x45 as given.
type signalWorld struct {
	runtime.BaseWorld
	raises, refreshes, lowers int
	given                     []runtime.Delivery
	was                       []expr.Value
}

func (w *signalWorld) RaiseSignal(_ uint32, d runtime.Delivery)   { w.raises++; w.give(d) }
func (w *signalWorld) RefreshSignal(_ uint32, d runtime.Delivery) { w.refreshes++; w.give(d) }
func (w *signalWorld) LowerSignal(uint32, runtime.Delivery)       { w.lowers++ }

func (w *signalWorld) give(d runtime.Delivery) {
	w.given, w.was = append(w.given, d), append(w.was, d.Params.ByID[0x45])
}

func TestAnUnchangedWorldSignalDoesNotAllocate(t *testing.T) {
	w := &signalWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateSendGameMessage, `, "m_gameMessage": `+messageCfg(guidname.MessagePlayAsHero)+
		`, "m_target": {"$": "STUStatescriptGameMessageTargetBroadcast"}`))
	s := inst.State(0)
	s.Begin(0)
	if allocs := testing.AllocsPerRun(100, s.H.Tick); allocs != 0 {
		t.Errorf("unchanged signal allocates %.1f objects per tick, want 0", allocs)
	}
	s.End(true)
	if w.raises != 1 || w.refreshes != 0 || w.lowers != 1 {
		t.Errorf("signal raised %d, refreshed %d and lowered %d times, want 1, 0, 1", w.raises, w.refreshes, w.lowers)
	}
}

func TestAnUnchangedHolderSignalDoesNotAllocate(t *testing.T) {
	w := &holdWorld{held: map[uint32]int{}, sent: map[uint32]int{}}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateSendGameMessage, `, "m_gameMessage": `+messageCfg(guidname.MessagePlayAsHero)+
		`, "m_target": {"$": "STUStatescriptGameMessageTargetBroadcast"}`))
	s := inst.State(0)
	s.Begin(0)
	if allocs := testing.AllocsPerRun(100, s.H.Tick); allocs != 0 {
		t.Errorf("unchanged holder signal allocates %.1f objects per tick, want 0", allocs)
	}
}

// Catches: a message state that writes a step's parameters over ones a target was given, or that refreshes a target whose
// parameters are equal (expr.Equal) to the last. The state evaluates its parameters at every step, gives a target new ones only
// when a value changed, and a target keeps what it was given: a value within the float epsilon (1.000001 after 1) changes
// nothing the target holds.
func TestAMessageStateGivesNewParametersOnlyWhenAValueChanges(t *testing.T) {
	t.Parallel()
	w := &signalWorld{}
	c, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateSendGameMessage, `, "m_gameMessage": `+messageCfg(guidname.MessagePlayAsHero)+
		`, "m_target": {"$": "STUStatescriptGameMessageTargetBroadcast"}, "m_params": [{"$": "STUParamOut", "m_def": "0x0A40000000000045", "m_value": `+
		dynamicVar(1)+`}]`))
	value := inst.FindVar(expr.InstanceScope, 1, true)
	value.SetBase(1.0)
	inst.State(0).Begin(0)
	frame := 1
	for _, v := range []float64{1.0, 1.000001, 1.000001, 3.0, 3.000001, 3.0, 5.0} {
		value.SetBase(v)
		c.RunFrame(frame, nil)
		frame++
	}
	want := []float64{1.0, 3.0, 5.0} // the raise, then a refresh for each change
	if len(w.given) != len(want) {
		t.Fatalf("given %d deliveries %v, want %d", len(w.given), w.was, len(want))
	}
	for i, d := range w.given {
		if w.was[i] != want[i] || d.Params.ByID[0x45] != want[i] {
			t.Errorf("delivery %d was given %v and holds %v now, want %v", i, w.was[i], d.Params.ByID[0x45], want[i])
		}
	}
}
