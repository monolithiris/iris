// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/runtime"
)

// WaveFrame is where a ticked Shockwave runs: its origin, its level direction, its spread in degrees and the ground below
// it (the height of the first map collision between two points; hit false when none; known false with no map to cast in).
type WaveFrame struct {
	Origin, Axis [3]float64
	Cone         float64
	Ground       func(from, to [3]float64) (height float64, hit, known bool)
}

// WaveFramer is a world that tells a ticked Shockwave's frame; the state's fields are the search's.
type WaveFramer interface {
	WaveFrame(s *runtime.State) (WaveFrame, bool)
}

// The band a ticked wave (m_useNewShockwave) keeps and sends: the client draws the wave's effect m_newEffect only from it. CODE:
// slot 14, ticked (cfg +0x190), which spawns and moves the effect instances along the list
// the server sent at the front it sent (+0x288). An item of half width w holds
// floor((2w + 1 degree) / spacing + 1) instances, spacing m_contactSetAngleInDegreesBetween degrees (+0x178), about its angle a
// at origin + front * (sin a, 0, cos a) (MEASURED, a run's six instances: a = pi ran along -z, so is
// sinf and a is a yaw as the commands' is), height the item's less waveBandLift
// . An empty list draws nothing. The server's side is: its end writes the list and the
// front; before that a segment wider than waveBandSplitArc at the front is halved, and
// neighbours within waveBandMergeRise of each other are joined.
// A segment's height is the ground below it plus waveBandLift, its window lo/hi that height less and plus
// waveBandWindow eased by waveBandEase a tick, and a reference chases the window at the front's step a tick
// . A segment leaves when no ground is found, when its window is further than the drop below the
// reference or further than the rise above it, each plus waveBandMargin.
// The ground ray starts at the segment's height and runs down rise + drop + waveBandReach (
// ; 2 more on a surface of filter 0x2A0, not modelled; the client casts a 0.01 sphere).
// HYPOTHESIS: a level ray blocked at the height starts the ground ray at height + rise, and blocked there too stops the segment
const (
	waveBandLift      = 0.5
	waveBandReach     = 1.0    // *,
	waveBandMaxHalf   = 0.5672 // , rad
	waveBandSplitArc  = 2.0
	waveBandMergeRise = 0.4
	waveBandWindow    = 0.1
	waveBandEase      = 0.2
	waveBandMargin    = 1.1920929e-05
	waveAngleScale    = 10430.3784 // : radians in u16 turns
)

// waveSegment is one entry of the band: +0x10 angle, +0x14 half width (radians), +0x18 height (waveBandLift above the ground).
type waveSegment struct {
	angle, half, height float64
	lo, hi, ref         float64 // +0x20, +0x24, +0x2C
}

// waveBandBegin is the begin's two segments, half the spread wide.
func waveBandBegin(f WaveFrame) []waveSegment {
	half := math.Min(f.Cone/2*math.Pi/180, waveBandMaxHalf)
	mid := math.Atan2(f.Axis[0], f.Axis[2])
	height := f.Origin[1] + waveBandLift
	return []waveSegment{
		{mid - half/2, half / 2, height, height, height, height},
		{mid + half/2, half / 2, height, height, height, height},
	}
}

// waveBandAdvance is the band at a front: split, each piece on the ground below its centre, then joined. step is how far the
// front runs a tick.
func waveBandAdvance(band []waveSegment, f WaveFrame, front, step, rise, drop float64) []waveSegment {
	cut := make([]waveSegment, 0, len(band)*2)
	for _, s := range band {
		n := 1
		for 2*s.half/float64(n)*front > waveBandSplitArc && n < 64 {
			n *= 2
		}
		half := s.half / float64(n)
		for i := 0; i < n; i++ {
			piece := s
			piece.angle, piece.half = s.angle-s.half+half*float64(2*i+1), half
			cut = append(cut, piece)
		}
	}
	placed := cut[:0]
	for _, s := range cut {
		if placeWaveSegment(&s, f, front, step, rise, drop) {
			placed = append(placed, s)
		}
	}
	joined := placed[:0]
	for _, s := range placed {
		if n := len(joined); n > 0 {
			p := &joined[n-1]
			touching := math.Abs(p.angle+p.half-(s.angle-s.half)) < 1e-4
			if touching && math.Abs(p.height-s.height) < waveBandMergeRise {
				lo := p.angle - p.half
				p.half += s.half
				p.angle = lo + p.half
				p.lo, p.hi = math.Min(p.lo, s.lo), math.Max(p.hi, s.hi)
				continue
			}
		}
		joined = append(joined, s)
	}
	return joined
}

// placeWaveSegment moves a segment on to the front; false when it leaves the band.
func placeWaveSegment(s *waveSegment, f WaveFrame, front, step, rise, drop float64) bool {
	if f.Ground == nil {
		return true
	}
	sin, cos := math.Sincos(s.angle)
	x, z := f.Origin[0]+front*sin, f.Origin[2]+front*cos
	start := s.height
	if back := front - step; back > 0 {
		bx, bz := f.Origin[0]+back*sin, f.Origin[2]+back*cos
		if _, low, _ := f.Ground([3]float64{bx, s.height, bz}, [3]float64{x, s.height, z}); low {
			if _, high, _ := f.Ground([3]float64{bx, s.height + rise, bz}, [3]float64{x, s.height + rise, z}); high {
				return false
			}
			start = s.height + rise
		}
	}
	g, hit, known := f.Ground([3]float64{x, start, z}, [3]float64{x, start - (rise + drop + waveBandReach), z})
	if !known {
		return true
	}
	if !hit {
		return false
	}
	before := s.height
	s.height = g + waveBandLift
	loGap, hiGap := s.lo-before, s.hi-before
	s.lo = s.height + (-waveBandWindow-loGap)*waveBandEase + loGap
	s.hi = s.height + (waveBandWindow-hiGap)*waveBandEase + hiGap
	if s.ref > s.hi {
		s.ref = math.Max(s.ref-step, s.hi)
	} else if s.ref < s.lo {
		s.ref = math.Min(s.ref+step, s.lo)
	}
	return math.Min(s.hi-s.ref, 0) >= -drop-waveBandMargin && math.Max(s.lo-s.ref, 0) <= rise+waveBandMargin
}

// waveBandItems are the list's items as the layout has them: a the angle and b the half width in u16 turns (the client takes
// both signed), c the height's float bits.
func waveBandItems(band []waveSegment) []codecs.Fields {
	items := make([]codecs.Fields, len(band))
	for i, s := range band {
		items[i] = codecs.Fields{
			"a": int(uint16(int64(math.Round(s.angle * waveAngleScale)))),
			"b": int(uint16(int64(math.Round(s.half * waveAngleScale)))),
			"c": int(math.Float32bits(float32(s.height))),
		}
	}
	return items
}
