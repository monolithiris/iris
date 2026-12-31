// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/driver"
)

func TestSeparationIsTheUnitMeanOffsetTimesWeightWithNoFade(t *testing.T) {
	at := [3]float64{}
	got := separation(at, [][3]float64{{1.5, 0, 0}, {5, 0, 0}}, 1.5, 1)
	if got != ([2]float64{-1, 0}) {
		t.Errorf("a neighbour at the edge of reach pushes %v, want a full (-1, 0): the client's push does not fade", got)
	}
	if got := separation(at, [][3]float64{{1, 0, 0}, {0, 0, 1}}, 1.5, 2); math.Abs(got[0]+math.Sqrt2) > 1e-9 || math.Abs(got[1]+math.Sqrt2) > 1e-9 {
		t.Errorf("two neighbours push %v, want the unit mean times the weight", got)
	}
	if got := separation(at, [][3]float64{{5, 0, 0}}, 1.5, 1); got != ([2]float64{}) {
		t.Errorf("a neighbour out of reach pushes %v", got)
	}
}

// The values are the client's own: run in with amplitude 0.5, frequency 0.5 and phase 0.
func TestSineWeaveMatchesTheClient(t *testing.T) {
	mutators := driver.MoveMutators{SineAmplitude: 0.5, SineFrequency: 0.5}
	for seconds, share := range map[float64]float64{1: 1.1986 / 5, 2: 2.1037 / 5, 3: 2.4937 / 5, 4: 2.2732 / 5} {
		if got := sineWeave(mutators, seconds); math.Abs(got-share) > 1e-4 {
			t.Errorf("at %v s the weave is %v, the client's is %v", seconds, got, share)
		}
	}
}

func TestSpatialFitKeepsADestinationOutOfWhatOthersReserved(t *testing.T) {
	goals := []driver.SpatialGoal{{Channel: 0, Ignore: 7, FitRadius: 1, MaxPref: 1, PreferOutside: true, Reject: true}}
	reserved := []driver.Reservation{{Channel: 0, Owner: 9, Radius: 2.2}}
	if _, free := spatialFit([3]float64{3, 0, 0}, goals, reserved); free {
		t.Error("a place whose fit sphere touches another's reservation was taken")
	}
	if score, free := spatialFit([3]float64{3.3, 0, 0}, goals, reserved); !free || score != 1 {
		t.Errorf("a clear place: score %v, free %v", score, free)
	}
	own := []driver.Reservation{{Channel: 0, Owner: 7, Radius: 2.2}}
	if _, free := spatialFit([3]float64{}, goals, own); !free {
		t.Error("its own reservation refused a controller's place")
	}
	other := []driver.Reservation{{Channel: 1, Owner: 9, Radius: 2.2}}
	if _, free := spatialFit([3]float64{}, goals, other); !free {
		t.Error("a reservation in another channel refused the place")
	}
}
