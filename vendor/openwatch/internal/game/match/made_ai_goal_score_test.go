// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// Catches: a unit choosing its destination by its envelopes alone: 0xD8F's DistanceTraveled (n7) and PreferZone (n36) and the
// patrols' Random (0xDCB n30) scored nothing.
func TestAMoveDesiresOtherGoalsScoreADestination(t *testing.T) {
	at := [3]float64{}
	near, far := [3]float64{2, 0, 0}, [3]float64{20, 0, 0}
	random := expr.NewRand(1)
	scorers := pathScorers{traveled: []driver.TraveledGoal{{Beyond: 10, Within: 4, MaxPreference: 5}}}
	if nearScore, _ := scorers.score(random, at, near); nearScore != 5 {
		t.Fatalf("a point within m_distWithinForMaxPreference scores %v, want its maximum 5", nearScore)
	}
	if farScore, ok := scorers.score(random, at, far); !ok || farScore != 0 {
		t.Fatalf("a point beyond m_distBeyondForNoPreference scores %v, %v, want 0", farScore, ok)
	}
	refusing := pathScorers{traveled: []driver.TraveledGoal{{Beyond: 10, Reject: true}}}
	if _, ok := refusing.score(random, at, far); ok {
		t.Fatal("m_rejectIfNoPreference did not refuse a point beyond its distance")
	}
	zones := pathScorers{zones: []driver.ZoneGoal{{Preference: 10, Normal: expr.Vec3{X: 1}}}}
	if score, _ := zones.score(random, at, near); score != 10 {
		t.Fatalf("a point on the plane's preferred side scores %v, want 10", score)
	}
	if score, _ := zones.score(random, at, [3]float64{-2, 0, 0}); score != 0 {
		t.Fatalf("a point behind the plane scores %v, want 0", score)
	}
	drawn := pathScorers{random: []driver.RandomGoal{{Min: 2, Max: 4}}}
	if score, _ := drawn.score(random, at, near); score < 2 || score > 4 {
		t.Fatalf("a Random goal scored %v, want 2 to 4", score)
	}
}

// Catches: every shot of an AI going straight along its aim: STUStatescriptStateAIAccuracyMod (0xDF0 n15) gives a cone.
func TestAnAccuracyModsSpreadStaysInItsCone(t *testing.T) {
	random := expr.NewRand(1)
	dir := combat.Vec{0, 0, 1}
	for range 200 {
		got := spreadInCone(dir, 7, random)
		cos := got[0]*dir[0] + got[1]*dir[1] + got[2]*dir[2]
		angle := math.Acos(min(1, cos)) * 180 / math.Pi
		if angle > 7.0001 {
			t.Fatalf("a shot %.3f degrees off the aim, outside the 7 degree cone", angle)
		}
		if size := math.Sqrt(got[0]*got[0] + got[1]*got[1] + got[2]*got[2]); math.Abs(size-1) > 1e-6 {
			t.Fatalf("a spread direction of length %v", size)
		}
	}
	if spreadInCone(dir, 0, random) != dir {
		t.Fatal("a cone of 0 moved the shot")
	}
}

// Catches: StatePathGoal_TacticalVolume not scored on the made route (0x0D8F n92 / n93: the destination must lie in a volume of the
// global list #17370, rejecting the rest): a destination in a listed volume earns the goal's preference, one in another volume or in
// none is refused, and a map with no volumes refuses every destination of such a goal.
func TestAMadeDestinationKeepsToItsTacticalVolumes(t *testing.T) {
	volumeOf := func(p [3]float64) (int, bool) {
		if p[0] < 0 {
			return 0, false
		}
		return int(p[0]) / 10, true
	}
	scorers := pathScorers{volumes: []driver.VolumeGoal{{Volumes: []int{2, 5}, MaxPreference: 1, Reject: true}}, volumeOf: volumeOf}
	random := expr.NewRand(1)
	if got, ok := scorers.score(random, [3]float64{}, [3]float64{25, 0, 0}); !ok || got != 1 {
		t.Errorf("a destination in volume 2: %v (%v), want 1", got, ok)
	}
	for _, x := range []float64{35, -5} {
		if _, ok := scorers.score(random, [3]float64{}, [3]float64{x, 0, 0}); ok {
			t.Errorf("a destination at x %v (another volume or none): kept, want refused", x)
		}
	}
	scorers.volumeOf = nil
	if _, ok := scorers.score(random, [3]float64{}, [3]float64{25, 0, 0}); ok {
		t.Error("a map with no volumes: a destination kept, want refused")
	}
}

// Catches: StatePathGoal_PreferZone's m_rejectOutside and m_extraOutsideConeAngleDegrees not read (0x0D8F n43: 110 degrees): with
// the cone a destination 30 degrees behind the plane is still in the zone (within 90 + 55 of the normal), one 60 degrees behind is not;
// with m_rejectOutside it is refused instead of scoring nothing.
func TestAPreferZonesConeAndRejectionShapeADestination(t *testing.T) {
	zone := driver.ZoneGoal{Preference: 10, Normal: expr.Vec3{X: 1}, ExtraCone: 110}
	behind := func(degrees float64) [3]float64 {
		a := (90 + degrees) * math.Pi / 180
		return [3]float64{10 * math.Cos(a), 0, 10 * math.Sin(a)}
	}
	random := expr.NewRand(1)
	if got, ok := (pathScorers{zones: []driver.ZoneGoal{zone}}).score(random, [3]float64{}, behind(30)); !ok || got != 10 {
		t.Errorf("30 degrees behind the plane with a 110 degree cone: %v (%v), want 10", got, ok)
	}
	if got, ok := (pathScorers{zones: []driver.ZoneGoal{zone}}).score(random, [3]float64{}, behind(60)); !ok || got != 0 {
		t.Errorf("60 degrees behind: %v (%v), want 0", got, ok)
	}
	zone.Reject = true
	if _, ok := (pathScorers{zones: []driver.ZoneGoal{zone}}).score(random, [3]float64{}, behind(60)); ok {
		t.Error("60 degrees behind a rejecting zone: kept, want refused")
	}
}

// Catches: StatePathGoal_LOS's m_lineOfSightPoint, m_maxDistance and m_rejectFailure not read on the made route
// (0x06FE n22: refusing, 50 m): a destination whose line to the point is longer than the goal's distance has no line and is refused;
// one within it has its line; a goal that refuses nothing only takes the preference away.
func TestAMadeDestinationsSightGoalReadsItsFields(t *testing.T) {
	m := &Match{base: collision.NewWorld(nil, nil, nil, "", nil)} // an empty map: every line is clear
	eye := expr.Vec3{Y: 1.5}
	goal := driver.SightGoal{Point: expr.Vec3{X: 40, Y: 1.5}, Eye: &eye, MaxDistance: 50, Reject: true}
	goals := actorGoals{lineOfSight: 5, sights: []driver.SightGoal{goal}}
	if seen, refused := m.goalSight(1, 0, [3]float64{}, goals); !seen || refused {
		t.Errorf("40 m from the point: seen %v refused %v, want its line", seen, refused)
	}
	if seen, refused := m.goalSight(1, 0, [3]float64{-20, 0, 0}, goals); seen || !refused {
		t.Errorf("60 m from the point: seen %v refused %v, want refused", seen, refused)
	}
	goals.sights[0].Reject = false
	if seen, refused := m.goalSight(1, 0, [3]float64{-20, 0, 0}, goals); seen || refused {
		t.Errorf("60 m, not refusing: seen %v refused %v, want neither", seen, refused)
	}
}
