// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

func TestAlongWayWalksBackFromTheEnd(t *testing.T) {
	way := [][3]float64{{0, 0, 0}, {10, 0, 0}, {10, 0, 10}}
	if at, ok := alongWay(way, 5); !ok || math.Abs(at[0]-10) > 1e-9 || math.Abs(at[2]-5) > 1e-9 {
		t.Fatalf("5 m back: %v %v", at, ok)
	}
	if at, ok := alongWay(way, 15); !ok || math.Abs(at[0]-5) > 1e-9 || math.Abs(at[2]) > 1e-9 {
		t.Fatalf("15 m back, round the corner: %v %v", at, ok)
	}
	if at, ok := alongWay(way, 50); ok || at != way[0] {
		t.Fatalf("further than the way: %v %v, want its start and false", at, ok)
	}
	if _, ok := alongWay(nil, 1); ok {
		t.Fatal("no way has no point")
	}
}

func TestAWaveGoesWhenMostHaveGatheredOrTheWaitRunsOut(t *testing.T) {
	for _, c := range []struct {
		name string
		f    waveFacts
		want bool
	}{
		{"two of six at the stage", waveFacts{bots: 6, gathered: 2, waited: 5, most: stageMost, side: sideAttack}, false},
		{"five of six", waveFacts{bots: 6, gathered: 5, waited: 5, most: stageMost, side: sideAttack}, true},
		{"the wait ran out", waveFacts{bots: 6, gathered: 1, waited: stageMost, most: stageMost, side: sideAttack}, true},
		{"foes on a point with no sides", waveFacts{bots: 6, foesOnGoal: true, most: stageOpen, side: sideOpen}, true},
		{"foes on a point it attacks does not hurry it", waveFacts{bots: 6, foesOnGoal: true, most: stageMost, side: sideAttack}, false},
		{"no bots alive", waveFacts{most: stageMost, side: sideAttack}, false},
	} {
		if got := waveGoes(c.f); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSpotsSuitThePartAndTheSide(t *testing.T) {
	goal, enemy := [3]float64{}, [3]float64{0, 0, 20} // the enemy comes along +z
	onPoint := postSpot{at: [3]float64{0, 0, 1}, seesGoal: true, seesWatch: true}
	cornerAhead := postSpot{at: [3]float64{10, 0, 6}, seesWatch: true, corner: true}
	behindHigh := postSpot{at: [3]float64{0, 3, -18}, seesGoal: true}
	if a, b := spotScore(&cornerAhead, sideDefend, classMid, goal, enemy), spotScore(&onPoint, sideDefend, classMid, goal, enemy); a <= b {
		t.Errorf("a defending damage hero takes the corner on the enemy's way (%.2f) over the point (%.2f)", a, b)
	}
	if a, b := spotScore(&behindHigh, sideDefend, classBack, goal, enemy), spotScore(&cornerAhead, sideDefend, classBack, goal, enemy); a <= b {
		t.Errorf("a defending support stands behind and high (%.2f) rather than forward (%.2f)", a, b)
	}
	if a, b := spotScore(&cornerAhead, sideDefend, classFlank, goal, enemy), spotScore(&onPoint, sideDefend, classFlank, goal, enemy); a <= b {
		t.Errorf("a defending flanker takes the off angle (%.2f) over the point (%.2f)", a, b)
	}
	home := [3]float64{0, 0, -14} // attackers come along -z
	angle := postSpot{at: [3]float64{12, 0, 0}, seesGoal: true, corner: true}
	behind := postSpot{at: [3]float64{0, 0, -12}, seesGoal: true}
	if a, b := spotScore(&angle, sideAttack, classFlank, goal, home), spotScore(&behind, sideAttack, classFlank, goal, home); a <= b {
		t.Errorf("an attacking flanker takes the angle (%.2f) over walking in behind the others (%.2f)", a, b)
	}
}

func TestAPushIsLostWhenItWouldTrickle(t *testing.T) {
	for _, c := range []struct {
		name                    string
		bots, alive, foes, size int
		want                    bool
	}{
		{"all up", 5, 6, 6, 6, false},
		{"half down, outnumbered", 3, 3, 5, 6, true},
		{"half down, even", 3, 3, 3, 6, false},
		{"two left", 2, 4, 4, 6, true},
		{"too small a team to lose one", 1, 1, 3, 3, false},
	} {
		if got := waveLostNow(c.bots, c.alive, c.foes, c.size); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPlacesOnAnotherFloorAreNotReached(t *testing.T) {
	if !sameFloor([3]float64{0, 1, 0}, [3]float64{0, 2.5, 0}) {
		t.Error("a step is the same floor")
	}
	if sameFloor([3]float64{-35.5, 5.4, 8.6}, [3]float64{-35.3, -0.3, 8.8}) {
		t.Error("the deck over Hollywood's pack is not the pack's floor")
	}
}
