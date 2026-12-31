// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"reflect"
	"testing"
	"time"
)

func TestAPendingPathSearchDoesNotBlockTheWalker(t *testing.T) {
	goal := [3]float64{10, 0, 0}
	d := botDrive{found: make(chan [][3]float64, 1), searching: true, goal: goal,
		way: [][3]float64{goal}, bestTick: 1}
	result := make(chan [3]float64, 1)
	go func() { result <- d.toward(&Match{}, [3]float64{}, goal, 1) }()
	select {
	case to := <-result:
		if to != goal {
			t.Fatalf("waypoint %v, want %v", to, goal)
		}
	case <-time.After(time.Second):
		d.found <- nil
		<-result
		t.Fatal("walker waited for the search worker")
	}
}

func TestAMissionWalkerWaitsAfterAPathSearchFails(t *testing.T) {
	goal := [3]float64{10, 0, 0}
	d := botDrive{found: make(chan [][3]float64, 1), searching: true, keepWay: true,
		goal: goal, way: [][3]float64{goal}, bestTick: 1}
	m := &Match{deps: &Deps{Log: quiet{}}}
	d.found <- nil
	d.toward(m, [3]float64{}, goal, 2)
	if !d.waiting || !d.takeTold().notFound {
		t.Fatal("the mission walker did not stop and report failed pathfinding")
	}
	d.searching = true
	d.found <- [][3]float64{{2, 0, 1}, goal}
	if waypoint := d.toward(m, [3]float64{}, goal, 3); d.waiting || waypoint != ([3]float64{2, 0, 1}) {
		t.Fatalf("the mission walker did not resume along the new path: %v", waypoint)
	}
}

func TestAMissionWalkerDoesNotCutThroughACornerNearAWaypoint(t *testing.T) {
	game := practice([2]int{1, 1})
	library := stageLibrary(t, game, block{-4, 0.2, 1, 5, 0.4, 1.4})
	s := newSceneTuned(t, [2]int{1, 1}, func(deps *Deps) { deps.Collision = library },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	at, corner, goal := [3]float64{0, 1, 0}, [3]float64{0.75, 1, 0}, [3]float64{0.75, 1, 2}
	d := botDrive{keepWay: true, way: [][3]float64{corner, goal}, goal: goal, bestTick: 1}
	if next := d.toward(s.a.m, at, goal, 2); next != corner {
		t.Fatalf("walk skipped the corner %v and headed straight into cover at %v", corner, next)
	}
}

// Catches: a mission walker held on a waypoint because the way on from it does not look clear. It stepped to and fro over the point, a turn
// every tick, until its walk counted as stuck.
func TestAMissionWalkerOnItsWaypointGoesOn(t *testing.T) {
	game := practice([2]int{1, 1})
	library := stageLibrary(t, game, block{-4, 4, 1, 5, 0.4, 1.4})
	s := newSceneTuned(t, [2]int{1, 1}, func(deps *Deps) { deps.Collision = library },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	corner, goal := [3]float64{0.75, 1, 0}, [3]float64{0.75, 1, 2}
	d := botDrive{keepWay: true, way: [][3]float64{corner, goal}, goal: goal, bestTick: 1}
	if next := d.toward(s.a.m, [3]float64{0.45, 1, 0}, goal, 2); next != corner {
		t.Fatalf("short of the corner it heads for %v, want the corner first", next)
	}
	if next := d.toward(s.a.m, [3]float64{0.7, 1, 0.05}, goal, 3); next != goal {
		t.Fatalf("on the corner it is held at %v, want it on its way to %v", next, goal)
	}
}

// A way search that panics answers no way. Catches: a panic in the search ending the process and every match on it, or a drive left
// searching for ever.
func TestAWaySearchThatPanicsAnswersNoWay(t *testing.T) {
	out := make(chan [][3]float64, 1)
	go searchWay(nil, func() ([][3]float64, bool) { panic("a defect") }, out)
	if way := <-out; way != nil {
		t.Fatalf("way %v", way)
	}
	want := [][3]float64{{1, 2, 3}}
	searchWay(nil, func() ([][3]float64, bool) { return want, true }, out)
	if way := <-out; !reflect.DeepEqual(way, want) {
		t.Fatalf("way %v", way)
	}
	searchWay(nil, func() ([][3]float64, bool) { return want, false }, out)
	if way := <-out; way != nil {
		t.Fatalf("no way answered %v", way)
	}
}
