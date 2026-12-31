// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"testing"

	"openwatch/internal/game/script/codecs"
)

// clientInstances places an item as the client's does: its count of instances, spaced apart about its angle.
func clientInstances(item codecs.Fields, spacing float64) []float64 {
	a := float64(int16(uint16(item["a"].(int)))) * 2 * math.Pi / 65536
	w := float64(int16(uint16(item["b"].(int)))) * 2 * math.Pi / 65536
	step := spacing * math.Pi / 180
	raw := (2*w+math.Pi/180)/step + 1
	n := int(math.Floor(raw))
	at := a - w + (raw-float64(n))*step*0.5
	out := make([]float64, n)
	for i := range out {
		out[i] = at + step*float64(i)
	}
	return out
}

// On flat ground the band is one piece over the spread, 6 instances 10 degrees apart across the 50 degrees, every one ahead
// along the wave's axis at the front's height.
func TestWaveBandFlatDrawsAcrossTheSpreadAhead(t *testing.T) {
	f := WaveFrame{Origin: [3]float64{10, 2, -4}, Axis: [3]float64{0, 0, 1}, Cone: 50,
		Ground: func(from, to [3]float64) (float64, bool, bool) { return 2, from[1] != to[1], true }}
	band := waveBandBegin(f)
	for _, front := range []float64{0.64, 1.28, 5, 10, 20} {
		band = waveBandAdvance(band, f, front, 0.64, 1.75, 1.75)
		if len(band) != 1 {
			t.Fatalf("front %v: %d segments, want 1 on flat ground: %+v", front, len(band), band)
		}
	}
	items := waveBandItems(band)
	if h := math.Float32frombits(uint32(items[0]["c"].(int))); h != 2.5 {
		t.Fatalf("height %v, want the ground's 2 + 0.5 (the client takes 0.5 off)", h)
	}
	angles := clientInstances(items[0], 10)
	if len(angles) != 6 {
		t.Fatalf("%d instances, want 6: %v", len(angles), angles)
	}
	for _, a := range angles {
		sin, cos := math.Sincos(a)
		if cos < math.Cos(26*math.Pi/180) || math.Abs(sin) > math.Sin(26*math.Pi/180) {
			t.Fatalf("instance direction (%v, %v) is out of the spread about +z", sin, cos)
		}
	}
}

// A step in the ground under one side keeps the sides apart, each at its own height; no ground ends that side.
func TestWaveBandFollowsTheGround(t *testing.T) {
	step := WaveFrame{Origin: [3]float64{}, Axis: [3]float64{0, 0, 1}, Cone: 50,
		Ground: func(from, to [3]float64) (float64, bool, bool) {
			if from[1] == to[1] {
				return 0, false, true
			}
			if from[0] > 0 {
				return 1, true, true
			}
			return 0, true, true
		}}
	band := waveBandAdvance(waveBandBegin(step), step, 10, 0.64, 1.75, 1.75)
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range band {
		lo, hi = math.Min(lo, s.height), math.Max(hi, s.height)
	}
	if lo != 0.5 || hi != 1.5 {
		t.Fatalf("heights %v..%v, want 0.5..1.5: %+v", lo, hi, band)
	}
	edge := WaveFrame{Origin: step.Origin, Axis: step.Axis, Cone: 50,
		Ground: func(from, to [3]float64) (float64, bool, bool) {
			if from[1] == to[1] || from[0] > 0 {
				return 0, false, true
			}
			return 0, true, true
		}}
	band = waveBandAdvance(waveBandBegin(edge), edge, 10, 0.64, 1.75, 1.75)
	for _, s := range band {
		if math.Sin(s.angle) > 1e-9 {
			t.Fatalf("a segment over no ground stayed: %+v", band)
		}
	}
}

// With no map to cast in the band stays the origin's height.
func TestWaveBandKeepsHeightWithNoMap(t *testing.T) {
	f := WaveFrame{Origin: [3]float64{0, 3, 0}, Axis: [3]float64{0, 0, 1}, Cone: 50,
		Ground: func(from, to [3]float64) (float64, bool, bool) { return 0, false, false }}
	band := waveBandAdvance(waveBandBegin(f), f, 10, 0.64, 1.75, 1.75)
	if len(band) != 1 || band[0].height != 3.5 || math.Abs(band[0].angle) > 1e-9 {
		t.Fatalf("%+v", band)
	}
}

// A wall taller than the rise ends the band there; a ramp it climbs a step at a time does not; a cliff far above leaves.
func TestWaveBandClimbsARampAndStopsAtAWall(t *testing.T) {
	const step = 0.64
	ramp := WaveFrame{Axis: [3]float64{0, 0, 1}, Cone: 50,
		Ground: func(from, to [3]float64) (float64, bool, bool) {
			if from[1] == to[1] {
				return 0, false, true
			}
			return 0.4 * from[2], true, true
		}}
	band := waveBandBegin(ramp)
	front := 0.0
	for front < 10 {
		front += step
		band = waveBandAdvance(band, ramp, front, step, 1.75, 1.75)
		if len(band) == 0 {
			t.Fatalf("the band left a ramp at the front %v", front)
		}
	}
	wall := WaveFrame{Axis: [3]float64{0, 0, 1}, Cone: 50,
		Ground: func(from, to [3]float64) (float64, bool, bool) {
			if from[1] == to[1] {
				return 0, to[2] > 5, true
			}
			return 0, true, true
		}}
	band = waveBandBegin(wall)
	front = 0
	for front < 10 {
		front += step
		band = waveBandAdvance(band, wall, front, step, 1.75, 1.75)
	}
	if len(band) != 0 {
		t.Fatalf("the band went through a wall: %+v", band)
	}
}
