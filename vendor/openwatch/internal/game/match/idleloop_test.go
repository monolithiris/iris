// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
)

// framesOfPoses is a posedShapes whose frames are the poses' own translations and turns, so a test reads the clip time back.
type framesOfPoses struct{}

func (framesOfPoses) ObjectShapesPosed(uint64, map[uint32]props.BonePose) []props.Shape { return nil }

func (framesOfPoses) ObjectFramesPosed(_ uint64, poses map[uint32]props.BonePose) map[uint32]props.Frame {
	out := map[uint32]props.Frame{}
	for bone, p := range poses {
		out[bone] = props.Frame{T: p.Position, Q: p.Rotation}
	}
	return out
}

// Catches: a carrier's idle loop posed at the wrong clip time: not wrapped round the loop, the placeable's rate or start frame
// dropped, or the frames not moved between two clocks (Volskaya's pit platforms held at the mean pose, dm3 2026-11-26).
func TestAnIdleLoopPosesTheFramesAtTheClocksTimeInTheLoop(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs":[],"definitions":{"0x0400000000000516":{"flags":"","idleClip":{"clip":"0x0A00000000002A93",
		"seconds":2,"fps":30,"samples":{"1":[[0,0,0],[0,1,0],[0,2,0]]},"rotations":{"1":[[0,0,0,1],[0,0,0,1],[0,0,0,1]]}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	clip, ok := store.IdleClipOf(0x0400000000000516)
	if !ok || clip.Seconds != 2 || clip.FPS != 30 {
		t.Fatalf("idle clip %+v %v, want 2 s at 30 fps", clip, ok)
	}
	heightAt := func(rate, start, now float64) float64 {
		s := solid{object: mapobjs.Object{Definition: 0x0400000000000516}, idle: &idleLoop{clip: clip, library: framesOfPoses{}, rate: rate, start: start}}
		if !s.idleAt(now) || !s.idleStale {
			t.Fatalf("rate %g start %g clock %g: the frames did not move", rate, start, now)
		}
		if s.idleAt(now) {
			t.Fatalf("rate %g start %g clock %g: posed again at the same clock", rate, start, now)
		}
		return float64(s.nodeFrames()[1].T[1])
	}
	for _, c := range []struct{ rate, start, now, want float64 }{
		{1, 0, 0.5, 0.5},       // a quarter of the way: half a sample
		{1, 0, 4.5, 0.5},       // two loops later
		{1, 0, -1.5, 0.5},      // before clock 0 the loop is still going round
		{0.5, 0, 1, 0.5},       // half speed
		{1, 15.0 / 30, 0, 0.5}, // start frame 15 of 30 a second
	} {
		if got := heightAt(c.rate, c.start, c.now); math.Abs(got-c.want) > 1e-6 {
			t.Errorf("rate %g start %g clock %g: node 1 at %.4f, want %.4f", c.rate, c.start, c.now, got, c.want)
		}
	}
}

// Catches: a carrier whose idle loop starts at the bind pose kept still. Junkertown's turning arms at the last point (placeable 1070,
// definition 0x1B63: four arms 30 degrees wide from 6 to 13 m out of the centre, their tops at y 13.37) turn their node 1 a full turn
// in 4 s of clip at rate 0.125: 32 s a turn on the client, carrying who stands on them. The clip's first frame is the bind pose, of
// which props.Rig.NodeFrames gives no frame, and the loop's check (idleNearMean) took the empty first frame for a loop that poses
// nothing, so the arms stood still on the server (the user, 2026-12-06: the character staggers and is bouncy on Junkertown's
// "spinning wheel thing"; run 20261206-144924-jw0: the client stepped off an arm 10 m from where the server held it).
func TestARiderTurnsWithATurningRing(t *testing.T) {
	a, p := modeMatch(t, guidname.MapJunkertown, guidname.ModeEscort, "Escort", nil)
	centre := [2]float64{-81.35, -143.36}
	w := a.m.collisionWorld()
	onArm := func(degrees float64) ([3]float64, bool) {
		x, z := centre[0]+9*math.Cos(degrees*math.Pi/180), centre[1]+9*math.Sin(degrees*math.Pi/180)
		g, ok := w.Ground(x, z, 20, 0, collision.Mover)
		return [3]float64{x, 13.6, z}, ok && g.Y > 13
	}
	var at [3]float64
	for first := 0.0; first < 360; first++ { // the middle of the first arm met going round from an angle off every arm
		if _, on := onArm(first); on {
			continue
		}
		run := 0.0
		for _, on := onArm(first + 1 + run); on; _, on = onArm(first + 1 + run) {
			run++
		}
		if run > 0 {
			at, _ = onArm(first + 1 + run/2)
			break
		}
	}
	if at == ([3]float64{}) {
		t.Fatal("no arm of the turning ring 9 m out of its centre")
	}
	if err := a.m.Teleport(p, at); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 0.5)
	angle := func() float64 {
		return math.Atan2(p.mover.Position[2]-centre[1], p.mover.Position[0]-centre[0]) * 180 / math.Pi
	}
	from := angle()
	a.play(p, 0, 2)
	turned := math.Mod(angle()-from+540, 360) - 180
	if y := p.mover.Position[1]; math.Abs(y-13.37) > 0.1 {
		t.Fatalf("the body stands at y %.3f, not on the arm's top (13.37)", y)
	}
	if math.Abs(math.Abs(turned)-22.5) > 3 { // 2 s of a 32 s turn
		t.Errorf("the rider turned %.1f degrees round the ring's centre in 2 s, want 22.5", turned)
	}
}
