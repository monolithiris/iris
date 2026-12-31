// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/contacts"
)

// testRoll is the configuration of the one roll state of the data (graph 0x1203 pos 174: m_horizontalRestitution 0.3, m_verticalRestitution 1,
// m_maxAngleForBounce 30, m_minSpeedForBounce 5, m_minBounceExitSpeedRatio 0.5, m_maintainSpeedOnDeflect true).
var testRoll = RollConfig{BounceFlat: 0.3, BounceUp: 1, GlanceDeg: 30, MinSpeed: 5, SpeedKept: 0.5, Glide: true}

// rollHit runs the roll's contact step on a move that started at before and left after, meeting the planes.
func rollHit(before, after [3]float64, planes ...contacts.Plane) ([3]float64, bool) {
	m := testMover()
	m.SetRoll(&testRoll, [3]int{1, 174, 1})
	m.Velocity = before
	m.rollBeforeMove()
	return m.rollContact(planes, after)
}

// plane is a contact plane; character: of another character's body (put in by SetObstacles, so Dynamic as well).
func plane(x, y, z float32, character bool) contacts.Plane {
	return contacts.Plane{Normal: contacts.V3{x, y, z}, Dynamic: character, Character: character}
}

// The roll's contact step: a head-on hit bounces with (BounceUp + 1)^2 times the change up and
// (BounceFlat + 1)(BounceUp + 1) times it across, at half the speed; a glancing one (more than 30 degrees off) keeps the speed
// along the way the move left; a slow one, one that meets another character's body, and a move on the floor alone do nothing.
func TestTheRollBouncesAsTheClientsContactStep(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		before, after [3]float64
		planes        []contacts.Plane
		want          [3]float64
		set           bool
	}{
		// up into a ceiling: (0, 10 - 4*10, 0) made unit at 10 * 0.5
		{"ceiling", [3]float64{0, 10, 0}, [3]float64{}, []contacts.Plane{plane(0, -1, 0, false)}, [3]float64{0, -5, 0}, true},
		// into a wall: (10 - 2.6*10, 0, 0) made unit at 5
		{"wall head-on", [3]float64{10, 0, 0}, [3]float64{}, []contacts.Plane{plane(-1, 0, 0, false)}, [3]float64{-5, 0, 0}, true},
		// 45 degrees into a wall: the move's way (0, 0, 10) at the whole speed 14.14
		{"wall glancing", [3]float64{10, 0, 10}, [3]float64{0, 0, 10}, []contacts.Plane{plane(-1, 0, 0, false)},
			[3]float64{0, 0, 14.142}, true},
		{"slower than 5", [3]float64{3, 0, 0}, [3]float64{}, []contacts.Plane{plane(-1, 0, 0, false)}, [3]float64{}, false},
		{"another body", [3]float64{10, 0, 0}, [3]float64{}, []contacts.Plane{plane(-1, 0, 0, true)}, [3]float64{}, true},
		{"the floor", [3]float64{10, -3, 0}, [3]float64{10, 0, 0}, []contacts.Plane{plane(0, 1, 0, false)}, [3]float64{10, 0, 0}, false},
	} {
		got, set := rollHit(c.before, c.after, c.planes...)
		near := math.Abs(got[0]-c.want[0]) <= 2e-3 && math.Abs(got[1]-c.want[1]) <= 2e-3 && math.Abs(got[2]-c.want[2]) <= 2e-3
		if set != c.set || !near {
			t.Errorf("%s: velocity %v (set %v), want %v (set %v)", c.name, got, set, c.want, c.set)
		}
	}
}

// A new state's roll is activated (its block from the configuration, the hit armed); the same state's roll keeps its block,
// and its state's end takes it away.
func TestTheRollIsActivatedOncePerStateBegin(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.SetRoll(&testRoll, [3]int{1, 174, 1})
	m.roll.block.Armed = false
	m.SetRoll(&testRoll, [3]int{1, 174, 1})
	if b, ok := m.Roll(); !ok || b.Armed || b.RollConfig != testRoll {
		t.Fatalf("the hung roll's block went: %+v %v", b, ok)
	}
	m.SetRoll(&testRoll, [3]int{1, 174, 2})
	if b, _ := m.Roll(); !b.Armed {
		t.Errorf("a new begin of the state did not activate the roll anew: %+v", b)
	}
	m.SetRoll(nil, [3]int{})
	if _, ok := m.Roll(); ok {
		t.Errorf("the roll stayed hung after its state")
	}
}

// The step's grid puts the hung roll's five floats on the grid of 1/1024 and the configure
// that runs again does not write them back, so the contact step bounces on 0.2998046875 for 0.3 from the tick after the
// activation.
func TestTheStepPutsTheRollsBlockOnTheGrid(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.SetRoll(&testRoll, [3]int{1, 174, 1})
	m.onGrid()
	m.SetRoll(&testRoll, [3]int{1, 174, 1})
	b, _ := m.Roll()
	if b.BounceFlat != 0.2998046875 || b.SpeedKept != 0.5 || b.GlanceDeg != 30 {
		t.Fatalf("the roll's block %+v is off the grid", b.RollConfig)
	}
}
