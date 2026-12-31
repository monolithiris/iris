// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

const (
	basicClass = "STUStatescriptStateAIOrientationBasic"
	mouseClass = "STUStatescriptStateAIOrientationMouseSimulation"
)

// The basic orientation record: with both rate fields unset the record is
// {kind 1, priority 9999, tie 0, yaw pi, pitch pi}. A field that evaluates takes its float value (defaulting to pi).
func TestAnOrientationStateFilesTheClientsRecord(t *testing.T) {
	engine := driver.NewAIEngine(scripttest.Names().AI())
	engine.Request(nodes.AIState{Class: basicClass, Key: [3]int{1}, Fields: map[string]expr.Value{}}, true)
	o, ok := engine.Orientation()
	pi := float32(3.1415927)
	if !ok || o.Kind != driver.OrientationBasic || o.Priority != 9999 || o.Above || o.YawRate != pi || o.PitchRate != pi {
		t.Fatalf("an unset basic record is %+v %v, want kind 1, 9999, no tie, pi and pi", o, ok)
	}
	// the Trooper's 0x11E3 n28: 4 and 12
	engine.Request(nodes.AIState{Class: basicClass, Key: [3]int{1}}, false)
	engine.Request(nodes.AIState{Class: basicClass, Key: [3]int{2}, Fields: map[string]expr.Value{
		"yawRadiansPerSecond": 4.0, "pitchRadiansPerSecond": 12.0}}, true)
	if yaw, pitch, ok := engine.AimRates(false); !ok || yaw != 4 || pitch != 12 {
		t.Fatalf("the Trooper's orientation turns at %v, %v (%v), want 4 and 12", yaw, pitch, ok)
	}
	// a request again for the same state (its config changed) keeps the record filed at the begin
	engine.Request(nodes.AIState{Class: basicClass, Key: [3]int{2}, Fields: map[string]expr.Value{"yawRadiansPerSecond": 7.0}}, true)
	if o, _ := engine.Orientation(); o.YawRate != 4 {
		t.Fatalf("the record's yaw rate became %v after a new evaluation, want the begin's 4", o.YawRate)
	}
}

// The order of the orientation list when inserting entries by priority level and tie flag.
// Each case: the levels and tie bytes held, the new one, and the expected insertion index.
func TestTheOrientationListIsOrderedAsTheClientFilesIt(t *testing.T) {
	type rec struct {
		level float64
		above bool
	}
	cases := []struct {
		held []rec
		add  rec
		at   int
	}{
		{nil, rec{9999, false}, 0},                             // append
		{[]rec{{9999, false}, {12, false}}, rec{12, false}, 2}, // append: an equal level without the tie byte goes after
		{[]rec{{9999, false}, {12, false}}, rec{12, true}, 1},  // insert at 1
		{[]rec{{12, false}}, rec{9999, false}, 0},              // insert at 0
		{[]rec{{12, false}, {3, false}}, rec{5, false}, 1},     // insert at 1
		{[]rec{{12, true}, {12, false}}, rec{12, false}, 2},    // append
		{[]rec{{30, false}}, rec{30, true}, 0},                 // insert at 0
	}
	for n, c := range cases {
		engine := driver.NewAIEngine(scripttest.Names().AI())
		for i, h := range c.held {
			engine.Request(nodes.AIState{Class: mouseClass, Key: [3]int{i + 1}, Fields: map[string]expr.Value{
				"priority": expr.Priority{Level: h.level, Above: h.above}}}, true)
		}
		engine.Request(nodes.AIState{Class: basicClass, Key: [3]int{100}, Fields: map[string]expr.Value{
			"priority": expr.Priority{Level: c.add.level, Above: c.add.above}}}, true)
		at := -1
		for i := 0; ; i++ {
			o, ok := engine.Orientation()
			if !ok {
				break
			}
			if o.Key == [3]int{100} {
				at = i
				break
			}
			engine.Request(nodes.AIState{Class: mouseClass, Key: o.Key}, false) // take the top off:
		}
		if at != c.at {
			t.Errorf("case %d: the new record is at %d, the client files it at %d", n, at, c.at)
		}
	}
}

// A mouse record names no rate: AimRates falls back to the engage and aim-along states.
func TestAMouseOrientationNamesNoRate(t *testing.T) {
	engine := driver.NewAIEngine(scripttest.Names().AI())
	engine.Request(nodes.AIState{Class: mouseClass, Key: [3]int{1}, Fields: map[string]expr.Value{}}, true)
	if o, ok := engine.Orientation(); !ok || o.Kind != driver.OrientationMouse {
		t.Fatalf("the mouse record is %+v %v", o, ok)
	}
	if _, _, ok := engine.AimRates(false); ok {
		t.Fatal("a mouse record named a rate")
	}
}

func TestATurnIsHeldToTheRateTheShorterWayRound(t *testing.T) {
	dt := float32(1.0 / 60)
	if got := driver.Turn(0, 3, 4, dt); math.Abs(float64(got)-4.0/60) > 1e-6 {
		t.Errorf("a turn from 0 to 3 at 4 rad/s took %v in a tick, want %v", got, 4.0/60)
	}
	if got := driver.Turn(3, -3, 12, dt); got < 3 && got > -3 {
		t.Errorf("a turn from 3 to -3 went the long way: %v", got)
	}
	if got := driver.Turn(1, 1.01, 12, dt); got != 1.01 {
		t.Errorf("a turn within the limit stopped at %v, want 1.01", got)
	}
}
