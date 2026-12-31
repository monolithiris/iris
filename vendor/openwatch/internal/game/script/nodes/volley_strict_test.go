// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// TestAnAbortedVolleyReportsNoShotAtItsOwnMs: the events of a time run before its tick (update: drain, then
// ticks) and the end fires nothing, so an abort (DoAbortState, a release) at the ms of shot
// k's ShotTime leaves the shots the ticks before it fired, 0..k-1; the finish (timer 2 of PostShotTimers:
// tick vt+0x70, then DoFinishState) at the last shot's ShotTime fires that shot. Tracer's 20 a second: shot 13 at 650 ms. Fails
// while the abort reports up to its own ms inclusive (14 shots).
func TestAnAbortedVolleyReportsNoShotAtItsOwnMs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		max      int
		finished bool
		want     int
	}{
		{"abort at shot 13's ms", 40, false, 13},
		{"finish at the last shot's ms", 14, true, 14},
	} {
		volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(c.max)+
			`, "m_numShotsPerSecond": `+floatVar(20))
		comp, inst := rigOn(t, nil, []int{0}, volley)
		comp.Now = 0
		inst.State(0).Begin(0)
		if _, ok := inst.State(0).H.(*nodes.WeaponVolley); !ok {
			t.Fatalf("%s: state 0 is %T, not a volley", c.name, inst.State(0).H)
		}
		comp.Now = 649 // the last stop before the end's
		inst.State(0).H.Tick()
		comp.Now = 650
		inst.State(0).End(c.finished)
		if len(comp.Shots) != c.want {
			t.Errorf("%s: %d shots reported, want %d", c.name, len(comp.Shots), c.want)
		}
	}
}

// TestAVolleysTickFiresTheShotOfItsOwnMs: the tick fires while ShotTime(next) <= elapsed (its own loop:
// cmp [+0x278], elapsed; jg). The strict loop (jl) is only a pass before it in the same tick. A tick at shot 13's
// ShotTime (650 ms at 20 a second) fires shots 0..13; one ms earlier 0..12. Fails while the tick's shots are counted
// strictly before its time (13 at 650).
func TestAVolleysTickFiresTheShotOfItsOwnMs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ at, want int }{{649, 13}, {650, 14}, {651, 14}} {
		volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(40)+
			`, "m_numShotsPerSecond": `+floatVar(20))
		comp, inst := rigOn(t, nil, []int{0}, volley)
		comp.Now = 0
		inst.State(0).Begin(0)
		comp.Now = c.at
		inst.State(0).H.Tick()
		if len(comp.Shots) != c.want {
			t.Errorf("tick at %d ms: %d shots, want %d", c.at, len(comp.Shots), c.want)
		}
	}
}

// TestAnAbortedVolleyAbortsWithoutFiring: an abort between two stops fires none of the shots that came due since the last tick
// . Ticked at 600 (shots 0..12), aborted at 660 (shot 13 was due at 650): 13 shots.
// Fails while the abort reports the shots before its own ms (14).
func TestAnAbortedVolleyAbortsWithoutFiring(t *testing.T) {
	t.Parallel()
	volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(40)+
		`, "m_numShotsPerSecond": `+floatVar(20))
	comp, inst := rigOn(t, nil, []int{0}, volley)
	comp.Now = 0
	inst.State(0).Begin(0)
	comp.Now = 600
	inst.State(0).H.Tick()
	comp.Now = 660
	inst.State(0).End(false)
	if len(comp.Shots) != 13 {
		t.Errorf("%d shots reported, want 13", len(comp.Shots))
	}
}

// TestAnAbortOnAShotsMsSpendsItsRound: the end writes the ammunition as the count by time one ms on (: +0x284 - +0x288
// * ((elapsed + 1) + 1)), with no look at the shots fired (+0x270). An abort at shot 13's ShotTime (650 ms at 20 a
// second, 2 rounds a shot) fires shots 0..12 and leaves 40 - 2 * 14 = 12 rounds: the round pair of shot 13 is spent unfired.
func TestAnAbortOnAShotsMsSpendsItsRound(t *testing.T) {
	t.Parallel()
	const ammo = 53
	volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(99999)+
		`, "m_numShotsPerSecond": `+floatVar(20)+`, "m_ammoPerShot": `+intVar(2)+`, "m_out_Ammo": `+dynamicVar(ammo))
	comp, inst := rigOn(t, nil, []int{0}, volley)
	v := inst.FindVar(expr.InstanceScope, ammo, true)
	v.SetBase(40)
	comp.Now = 0
	inst.State(0).Begin(0)
	comp.Now = 649
	inst.State(0).H.Tick()
	comp.Now = 650
	inst.State(0).End(false)
	if len(comp.Shots) != 13 {
		t.Errorf("%d shots reported, want 13", len(comp.Shots))
	}
	if got := expr.Int(v.Value()); got != 12 {
		t.Errorf("ammunition after the abort %d, want 12", got)
	}
}

// TestAVolleyFiresItsFirstShotInItsBegin: stock's begin body runs StartFiring and PostShotTimers (next
// shot 0 at elapsed 0: +0x270 = 0, +0x278 = 0) and then the volley's own tick, whose
// loop fires while ShotTime(next) <= elapsed and shots remain (+0x270 < ammunition /
// per shot), so shot 0 leaves inside the begin whatever ends the volley afterwards. A hold that begins with one round left has
// its volley aborted in its begin's ms (the ammunition output reads 0 and the graph leaves the firing state): that round is
// still fired. Fails while the first shot waits for the frame's report or the end's (an abort at the begin's ms reported none).
func TestAVolleyFiresItsFirstShotInItsBegin(t *testing.T) {
	t.Parallel()
	const ammo = 53
	for _, c := range []struct {
		name     string
		rounds   int
		finished bool
	}{
		{"one round, aborted in the begin's ms", 1, false},
		{"one round, finished in the begin's ms", 1, true},
		{"a full clip, aborted in the begin's ms", 30, false},
	} {
		volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(99999)+
			`, "m_numShotsPerSecond": `+floatVar(9)+`, "m_out_Ammo": `+dynamicVar(ammo))
		comp, inst := rigOn(t, nil, []int{0}, volley)
		inst.FindVar(expr.InstanceScope, ammo, true).SetBase(c.rounds)
		inst.State(0).Begin(0)
		if len(comp.Shots) != 1 {
			t.Errorf("%s: %d shots reported by the begin, want 1", c.name, len(comp.Shots))
		}
		inst.State(0).End(c.finished)
		if len(comp.Shots) != 1 {
			t.Errorf("%s: %d shots reported after the end, want 1", c.name, len(comp.Shots))
		}
	}
}
