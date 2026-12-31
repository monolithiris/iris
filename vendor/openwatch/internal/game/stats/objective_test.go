// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// objectiveSource is the stat assets of the objective's counters, as the install has them (MEASURED, tools/statdump): event
// 44's Objective Time 0x...31D and the board's 0x...327 over it, event 46's Objective Kills 0x...31C and the board's 0x...326.
func objectiveSource() testSource {
	return testSource{
		events: map[int][]uint64{
			EventObjectiveTime: {guidname.StatObjectiveTime31D, guidname.StatObjectiveTime},
			EventObjectiveKill: {0x086000000000031C, guidname.StatObjectiveKills},
		},
		kinds: map[uint64][2]int{guidname.StatObjectiveTime31D: {0, 3}, 0x086000000000031C: {0, 3}},
	}
}

// The time on a point or by a payload is Objective Time, alone or contested, counted once a tick. Alone (the live match of
// 2026-11-16 on Eichenwalde, which filed Objective Time 0): the point's capture time 17, then the payload's push time 22.
// Contested: a point's taker gets 41 instead of 17 and a defender 42; a pusher gets 22 and 41 in the same tick, which count
// once. Catches: 41 and 42 alone taken as the Objective Time (they run only while contested), and a pusher's contested
// second counted twice.
func TestTheTimeOnAnObjectiveIsObjectiveTime(t *testing.T) {
	t.Parallel()
	const hero uint64 = 0x02E000000000006E
	const step = 0.016
	r := NewRecordOf(NewTable(objectiveSource()))
	r.PlayAs(hero)
	tick := 0
	run := func(n int, events ...int) {
		for range n {
			tick++
			for _, e := range events {
				r.Event(e, step)
				if ObjectiveEvent(e) {
					r.ObjectiveTime(tick, step)
				}
			}
		}
	}
	run(40, EventPointCaptureTime)                      // alone on the point
	run(30, EventPayloadPushTime)                       // alone by the payload
	run(20, EventObjectiveAttack)                       // a contested point's taker
	run(10, EventPayloadPushTime, EventObjectiveAttack) // a contested payload's pusher
	run(5, EventObjectiveDefense)                       // a contested objective's defender
	const want = (40 + 30 + 20 + 10 + 5) * step
	for _, w := range []struct {
		name string
		got  float64
	}{
		{"the counter", r.Value(guidname.StatObjectiveTime31D)}, {"the board's", r.Value(guidname.StatObjectiveTime)},
		{"the hero's counter", r.OfHero(hero).Value(guidname.StatObjectiveTime31D)},
	} {
		if d := w.got - want; d > 1e-9 || d < -1e-9 {
			t.Errorf("%s Objective Time %v, want %v", w.name, w.got, want)
		}
	}
	alone := NewRecordOf(NewTable(objectiveSource()))
	for tick := 1; tick <= 50; tick++ {
		alone.ObjectiveTime(tick, step)
	}
	if got := alone.Value(guidname.StatObjectiveTime31D); got < 50*step-1e-9 || got > 50*step+1e-9 {
		t.Errorf("alone on a point: Objective Time %v, want %v", got, 50*step)
	}
	if got := r.Value(0x086000000000031C); got != 0 {
		t.Errorf("Objective Kills %v from time on the objective, want 0", got)
	}
	for _, e := range []int{18, 23, 24, 44, 46} {
		if ObjectiveEvent(e) {
			t.Errorf("event %d is no time on an objective", e)
		}
	}
}

// A player is on an objective from a report of objective time until objectiveGrace ticks after it, and never before it.
func TestOnAnObjectiveForAGraceAfterTheLastReport(t *testing.T) {
	t.Parallel()
	r := NewRecord()
	if r.OnObjective(0) {
		t.Fatal("on an objective before any report")
	}
	r.ObjectiveTime(100, 0.016)
	for tick, want := range map[int]bool{99: false, 100: true, 100 + objectiveGrace: true, 101 + objectiveGrace: false} {
		if got := r.OnObjective(tick); got != want {
			t.Errorf("at tick %d on the objective %v, want %v", tick, got, want)
		}
	}
	var none *Record
	if none.OnObjective(100) {
		t.Error("no record is on an objective")
	}
}

// The objective's list naming the body marks it on the objective as a report does, and gives no time: a report of the same
// tick after the mark still counts its seconds once, and one before it is not counted again.
func TestAnObjectivesListMarksThePlayerOnItWithoutTime(t *testing.T) {
	t.Parallel()
	r := NewRecordOf(NewTable(objectiveSource()))
	r.OnTheObjective(200)
	if !r.OnObjective(200+objectiveGrace) || r.OnObjective(201+objectiveGrace) {
		t.Error("the mark at tick 200 does not hold for the grace alone")
	}
	if got := r.Value(guidname.StatObjectiveTime31D); got != 0 {
		t.Fatalf("a mark gave %v s of objective time", got)
	}
	r.OnTheObjective(300)
	r.ObjectiveTime(300, 0.016)
	r.ObjectiveTime(301, 0.016)
	r.OnTheObjective(301)
	if got := r.Value(guidname.StatObjectiveTime31D); got < 0.032-1e-9 || got > 0.032+1e-9 {
		t.Errorf("two ticks of reports around marks: %v s, want 0.032", got)
	}
	var none *Record
	none.OnTheObjective(1) // no record: nothing to mark
}
