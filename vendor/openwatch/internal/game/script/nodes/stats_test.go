// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"maps"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// statWorld keeps what the graphs' TrackStat adds, by entity and stat.
type statWorld struct {
	runtime.BaseWorld
	added map[[2]uint64]float64
}

func (w *statWorld) TrackStat(entity uint32, stat uint64, amount float64) bool {
	w.added[[2]uint64{uint64(entity), stat}] += amount
	return true
}

type secondaryStatWorld struct {
	statWorld
	secondary map[[2]uint64]float64
}

func (w *secondaryStatWorld) TrackSecondaryStat(entity uint32, stat uint64, amount float64) bool {
	w.secondary[[2]uint64{uint64(entity), stat}] += amount
	return true
}

// TrackStat adds its amount to its m_stat and to each of its m_stats, for the entity its m_targets names (the graph's own
// here, as the blade's final blow 0x304 n70 names it).
func TestTrackStatAddsItsAmountToEachOfItsStats(t *testing.T) {
	t.Parallel()
	w := &statWorld{added: map[[2]uint64]float64{}}
	entryThen(t, w, actionNode(1, stuname.STUStatescriptActionTrackStat, `, "m_isAction": 1, "m_amount": `+intVar(2)+
		`, "m_stat": "0x08600000000002B3", "m_stats": ["0x08600000000002B4"], "m_targets": {"$": "STUConfigVarGetOwner"}`), nil)
	for _, stat := range []uint64{guidname.StatDragonbladeKills, guidname.StatDragonbladeKillsBest} {
		if got := w.added[[2]uint64{uint64(victim), stat}]; got != 2 {
			t.Errorf("stat %#x of the graph's entity: %v added, want 2 (all: %v)", stat, got, w.added)
		}
	}
}

func TestTrackStatSendsTheShotCorrectionToBothFields(t *testing.T) {
	t.Parallel()
	w := &secondaryStatWorld{statWorld{added: map[[2]uint64]float64{}}, map[[2]uint64]float64{}}
	// Ana's 0B94 n145 corrects scoped shots and the corresponding accuracy denominator.
	entryThen(t, w, actionNode(1, stuname.STUStatescriptActionTrackStat, `, "m_isAction": 1, "m_amount": `+intVar(-1)+
		`, "m_stats": ["0x0860000000000217"], "m_secondaryStats": ["0x0860000000000378"],
		"m_targets": {"$": "STUConfigVarGetOwner"}`), nil)
	wantPrimary := map[[2]uint64]float64{{uint64(victim), 0x0860000000000217}: -1}
	if !maps.Equal(w.added, wantPrimary) {
		t.Errorf("primary stats = %v, want %v", w.added, wantPrimary)
	}
	wantSecondary := map[[2]uint64]float64{{uint64(victim), 0x0860000000000378}: -1}
	if !maps.Equal(w.secondary, wantSecondary) {
		t.Errorf("secondary stats = %v, want %v", w.secondary, wantSecondary)
	}
}

// statEventWorld keeps the stat events the graphs raise, by entity and event.
type statEventWorld struct {
	statWorld
	events map[[2]int]float64
}

func (w *statEventWorld) AddStatEvent(entity uint32, event int, amount float64) bool {
	w.events[[2]int{int(entity), event}] += amount
	return true
}

func newStatEventWorld() *statEventWorld {
	return &statEventWorld{statWorld: statWorld{added: map[[2]uint64]float64{}}, events: map[[2]int]float64{}}
}

// The add-stat-event action raises its event once with its amount, for the entity its m_targets names (0x0DAA pos 8: an
// objective kill, event 46).
func TestTheAddStatEventActionRaisesItsEventForItsTargets(t *testing.T) {
	t.Parallel()
	w := newStatEventWorld()
	entryThen(t, w, actionNode(1, stuname.STUStatescriptActionAddStatEvent, `, "m_isAction": 1, "m_event": 46, "m_amount": `+intVar(1)+
		`, "m_targets": {"$": "STUConfigVarGetOwner"}`), nil)
	if got := w.events[[2]int{int(victim), 46}]; got != 1 {
		t.Errorf("event 46 of the graph's entity: %v, want 1 (all: %v)", got, w.events)
	}
}

// The timed stat event state raises its event with the seconds it was on (0x0DAA pos 9: the objective time, event 44), and
// none after its end.
func TestTheTimedStatEventRaisesItsEventByTheSecondsItIsOn(t *testing.T) {
	t.Parallel()
	w := newStatEventWorld()
	c, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateTrackStatEventTime, `, "m_event": 44, "m_targets": {"$": "STUConfigVarGetOwner"}`))
	inst.State(0).Begin(0)
	start := c.Now
	for frame := 1; frame <= 40; frame++ {
		c.RunFrame(frame, nil)
	}
	inst.State(0).End(true)
	want := float64(c.Now-start) / 1000
	got := w.events[[2]int{int(victim), 44}]
	if want <= 0 || got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("event 44 of the graph's entity: %v s, want the %v s it was on (all: %v)", got, want, w.events)
	}
	c.RunFrame(41, nil)
	if after := w.events[[2]int{int(victim), 44}]; after != got {
		t.Errorf("the event ran on after the state's end: %v, then %v", got, after)
	}
}

// The stat time state gives each of its stats the seconds it was on, at its end (0x0067 pos 18).
func TestTheStatTimeStateGivesItsStatsTheSecondsItWasOn(t *testing.T) {
	t.Parallel()
	w := newStatEventWorld()
	c, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateTrackStatTime, `, "m_stat": "0x08600000000002E5", "m_stats": null, "m_targets": {"$": "STUConfigVarGetOwner"}`))
	inst.State(0).Begin(0)
	start := c.Now
	for frame := 1; frame <= 20; frame++ {
		c.RunFrame(frame, nil)
	}
	if got := w.added[[2]uint64{uint64(victim), guidname.StatInfraSightUptime}]; got != 0 {
		t.Fatalf("the stat was given %v before the state ended", got)
	}
	inst.State(0).End(true)
	want := float64(c.Now-start) / 1000
	if got := w.added[[2]uint64{uint64(victim), guidname.StatInfraSightUptime}]; want <= 0 || got != want {
		t.Errorf("the stat: %v, want the %v s the state was on", got, want)
	}
}

func TestTrackStatTimeSendsSecondsToASecondaryOnlyStat(t *testing.T) {
	t.Parallel()
	w := &secondaryStatWorld{statWorld{added: map[[2]uint64]float64{}}, map[[2]uint64]float64{}}
	// Symmetra's 01A3 n14 tracks the denominator of Teleporter Uptime - Best in Game.
	c, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateTrackStatTime,
		`, "m_secondaryStats": ["0x086000000000037A"], "m_targets": {"$": "STUConfigVarGetOwner"}`))
	inst.State(0).Begin(0)
	start := c.Now
	c.RunFrame(20, nil)
	if len(w.secondary) != 0 {
		t.Fatalf("secondary stats before state end = %v", w.secondary)
	}
	inst.State(0).End(true)
	want := map[[2]uint64]float64{{uint64(victim), 0x086000000000037A}: float64(c.Now-start) / 1000}
	if len(w.added) != 0 || !maps.Equal(w.secondary, want) {
		t.Errorf("primary = %v, secondary = %v, want only secondary %v", w.added, w.secondary, want)
	}
}
