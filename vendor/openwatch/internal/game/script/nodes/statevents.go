// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The stat events, after commit c6a7e5c6 (nodes/stats.go), adapted: one world interface takes both the
// counted events and the timed ones, which report their seconds as the amount.
//
// A stat event is a number of the game's STUStatEvent: what a stat asset counts (its m_primaryEvent, graph.Store.StatsOf: 44 the
// Objective Time counter 0x...31D, 46 Objective Kills 0x...31C) and what the On Fire table weighs (003F.054: 17 and 18 the
// capture point, 22 to 24 the payload, 42 an objective's defense). The graphs raise them on the objectives: Capture the Flag's
// body script 0x0DAA (named only by that mode, 0x0230000000000007; pos 8, 46 for each elimination while the owner or the
// victim holds the flag; pos 9, 44 while the owner holds it), the capture point's 0x0E8E (pos 73 17, pos 75 42 and
// pos 76 41 while on; pos 74 18 at the capture) and the payload's 0x1225 (pos 207 22, 214 41 and 215 42 while on; pos 206 24 and
// pos 218 23 once). MEASURED (d34): these are the only nodes of the two classes, none client-only. So no graph of a point or a
// payload raises 44 or 46: there the career counts the time of 17, 22, 41 and 42 as Objective Time and an elimination on
// the objective as an Objective Kill (stats.Record.ObjectiveTime, OnObjective; INFERRED).
//
// STUStatescriptActionAddStatEvent follows m_outPlug and STUStatescriptStateTrackStatEventTime tracks duration on the server.

// StatEventAdder is a world that counts the stat events of its graphs for the players their entities are.
type StatEventAdder interface {
	// AddStatEvent adds amount to the stat event (a STUStatEvent value) of the player an entity is (its body, or its player
	// entity); false when it is no player's.
	AddStatEvent(entity uint32, event int, amount float64) bool
}

func registerStatEvents(r *runtime.Registry) {
	r.Handler(addStatEvent, stuname.STUStatescriptActionAddStatEvent)
	r.State(func(s *runtime.State) runtime.Hooks { return &statEventState{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateTrackStatEventTime)
	r.State(func(s *runtime.State) runtime.Hooks { return &statTime{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateTrackStatTime)
}

// statEventTargets are the entities a stat event names: each entity of m_targets, or the graph's own entity when the node
// names none.
func statEventTargets(evaluate func(cfg any) expr.Value, cfg any, self uint32) []uint32 {
	if cfg == nil {
		return []uint32{self}
	}
	return entitiesOf(evaluate(cfg))
}

// addStatEvent is STUStatescriptActionAddStatEvent (the add-stat-event action): m_amount (an int config var, 1 in each of its four nodes) of the
// stat event m_event for each entity of m_targets; then m_outPlug.
func addStatEvent(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if adder, ok := inst.Comp.World.(StatEventAdder); ok {
		event := data.Int(node.Fields[stuname.M_event])
		amount := 1.0
		if cfg := node.Fields["m_amount"]; cfg != nil {
			amount = expr.Float(inst.Evaluate(cfg, nil))
		}
		evaluate := func(cfg any) expr.Value { return inst.Evaluate(cfg, nil) }
		if amount != 0 {
			for _, target := range statEventTargets(evaluate, node.Fields["m_targets"], inst.Comp.Entity) {
				adder.AddStatEvent(target, event, amount)
			}
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

// statEventState is STUStatescriptStateTrackStatEventTime, the timed stat event: while it is on, the stat event m_event runs for each entity of
// m_targets (the entities on a point, variable 10400 of 0x0E8E), and every step each one that was a target since the last adds
// the seconds that passed. HYPOTHESIS (gap-ported-node-readings): a timed event's amount is its seconds (the counter of event 44 is the Objective Time,
// display type 8, seconds; the On Fire table's 2 for the payload's 22 is then 2 a second); refuted by a retail board whose
// objective time moves by other than the time on the point, or a fire meter that a payload push fills at another rate.
type statEventState struct {
	runtime.Base
	targets []uint32
	last    int
}

func (e *statEventState) OnEnter() {
	e.last = e.Now()
	e.targets = e.listed()
	e.Ticks()
}

func (e *statEventState) listed() []uint32 {
	return statEventTargets(func(cfg any) expr.Value { return e.EvaluateRef(cfg, false) }, e.Field("m_targets"), e.Inst.Comp.Entity)
}

func (e *statEventState) Tick() {
	e.report()
	e.Base.Tick()
}

func (e *statEventState) OnEnd(finished bool) {
	e.report()
	e.targets = nil
}

// report adds the seconds since the last report to the targets the state had then, and takes its targets as they are now.
func (e *statEventState) report() {
	dt := e.Now() - e.last
	e.last = e.Now()
	if adder, ok := e.Inst.Comp.World.(StatEventAdder); ok && dt > 0 {
		event := data.Int(e.Field(stuname.M_event))
		for _, target := range e.targets {
			adder.AddStatEvent(target, event, float64(dt)/1000)
		}
	}
	e.targets = e.listed()
}

// statTime is STUStatescriptStateTrackStatTime, a server-only state with TrackStat's fields but its amount (m_stat, m_stats, m_targets): at its end
// each stat it names is given the seconds the state was on, for each target, through the world's StatTracker. MEASURED (d34): 21
// nodes, none client-only, in an ultimate's common graph 0x0B8B, the crowd-control victim script 0x224E, the controllers 0x0C90
// and 0x13A4 among others. HYPOTHESIS (gap-ported-node-readings; the layout is TrackStat's less the amount): the amount is the time; refuted by a retail
// board where such a stat reads as a count of activations.
type statTime struct {
	runtime.Base
	started  []uint32
	tracking bool
}

func (s *statTime) OnEnter() {
	s.started = s.targets()
	s.tracking = true
}

func (s *statTime) targets() []uint32 {
	return statEventTargets(func(cfg any) expr.Value { return s.EvaluateRef(cfg, false) }, s.Field("m_targets"), s.Inst.Comp.Entity)
}

func (s *statTime) OnEnd(bool) { s.finish() }

func (s *statTime) Release() { s.finish() }

// FinishTimedStats records open timers without ending their graph states.
func FinishTimedStats(c *runtime.Component) {
	if c == nil {
		return
	}
	for _, state := range c.StatesOf(stuname.STUStatescriptStateTrackStatTime) {
		if timer, ok := state.H.(*statTime); ok && state.Active {
			timer.finish()
		}
	}
}

func (s *statTime) finish() {
	if !s.tracking {
		return
	}
	s.tracking = false
	started := s.started
	s.started = nil
	tracker, primary := s.Inst.Comp.World.(StatTracker)
	secondaryTracker, secondary := s.Inst.Comp.World.(SecondaryStatTracker)
	seconds := float64(s.Now()-s.Start) / 1000
	if (!primary && !secondary) || seconds <= 0 {
		return
	}
	var stats []uint64
	if stat := data.GUID(s.Field("m_stat")); stat != 0 {
		stats = append(stats, stat)
	}
	for _, item := range data.Lst(s.Field("m_stats")) {
		if stat := data.GUID(item); stat != 0 && !slices.Contains(stats, stat) {
			stats = append(stats, stat)
		}
	}
	var secondaryStats []uint64
	for _, item := range data.Lst(s.Field("m_secondaryStats")) {
		if stat := data.GUID(item); stat != 0 && !slices.Contains(secondaryStats, stat) {
			secondaryStats = append(secondaryStats, stat)
		}
	}
	if len(stats) == 0 && len(secondaryStats) == 0 {
		return
	}
	targets := s.targets()
	if len(targets) == 0 {
		targets = started
	}
	for _, target := range targets {
		if primary {
			for _, stat := range stats {
				tracker.TrackStat(target, stat, seconds)
			}
		}
		if secondary {
			for _, stat := range secondaryStats {
				secondaryTracker.TrackSecondaryStat(target, stat, seconds)
			}
		}
	}
}
