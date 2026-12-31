// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package aimstat

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// world is a synthetic scene: one enemy at a fixed angle (yaw, pitch radians) with a hit shape of angular radius r.
type world struct {
	c      *Collector
	n      uint32
	yaw    float64 // radians, unwrapped
	pitch  float64
	ty, tp float64
	r      float64
	vis    bool
}

func newWorld(c *Collector) *world { return &world{c: c, n: 1000, r: 1.5 * math.Pi / 180, vis: true} }

// step sends one frame with the crosshair at yaw/pitch.
func (w *world) step(yaw, pitch float64, fire bool) {
	w.yaw, w.pitch = yaw, pitch
	w.n++
	f := Frame{Number: w.n, Yaw: int(math.Round(yaw / turn)), Pitch: int(math.Round(pitch / turn)), Fire: fire}
	dy := (yaw - w.ty) * math.Cos(w.tp)
	off := math.Hypot(dy, pitch-w.tp)
	if w.vis {
		f.N = 1
		f.Targets[0] = Seen{ID: 7, Offset: float32(off), On: off <= w.r, InView: off < 55*math.Pi/180}
	}
	w.c.Add(&f)
}

// minJerk is the position share of a minimum-jerk movement at share tau of its duration.
func minJerk(tau float64) float64 {
	tau = math.Max(0, math.Min(1, tau))
	return tau * tau * tau * (10 - 15*tau + 6*tau*tau)
}

// human plays n rounds: the enemy shows up away from the crosshair, the player reacts after about 220 ms, flicks with a
// minimum-jerk movement, lands about a degree off, corrects, settles and clicks 120 to 300 ms after landing.
func human(rng *rand.Rand, w *world, rounds int) {
	rad := math.Pi / 180
	yaw, pitch := 0.0, 0.0
	for r := 0; r < rounds; r++ {
		w.vis = false
		for i := 0; i < 20+rng.Intn(30); i++ { // rest with tremor
			yaw += rng.NormFloat64() * 0.02 * rad
			pitch += rng.NormFloat64() * 0.02 * rad
			w.step(yaw, pitch, false)
		}
		amp := (30 + rng.Float64()*50) * rad
		w.ty, w.tp = yaw+amp, pitch+rng.NormFloat64()*3*rad
		w.vis = true
		react := int((0.18 + rng.Float64()*0.12) * 60)
		for i := 0; i < react; i++ {
			yaw += rng.NormFloat64() * 0.03 * rad
			w.step(yaw, pitch, false)
		}
		// the flick lands 0.5 to 1.5 degrees off
		aim := [2]float64{w.ty + rng.NormFloat64()*0.9*rad, w.tp + rng.NormFloat64()*0.9*rad}
		start := [2]float64{yaw, pitch}
		dur := 12 + rng.Intn(8) // frames
		for i := 1; i <= dur; i++ {
			s := minJerk(float64(i) / float64(dur))
			w.step(start[0]+(aim[0]-start[0])*s, start[1]+(aim[1]-start[1])*s, false)
		}
		//lint:ignore SA4006 the test keeps the assignment as the walk's state; the value is not read after it
		yaw, pitch = aim[0], aim[1]
		// a correction over 6 frames to the centre, then settle and click
		for i := 1; i <= 6; i++ {
			s := minJerk(float64(i) / 6)
			w.step(aim[0]+(w.ty-aim[0])*s, aim[1]+(w.tp-aim[1])*s, false)
		}
		yaw, pitch = w.ty, w.tp
		wait := 7 + rng.Intn(11)
		for i := 0; i < wait; i++ {
			w.step(yaw+rng.NormFloat64()*0.05*rad, pitch+rng.NormFloat64()*0.05*rad, false)
		}
		for i := 0; i < 4; i++ {
			w.step(yaw, pitch, i < 2)
		}
	}
}

// snapper: the enemy shows up, 2 frames later the crosshair is on its centre, having moved there at a constant speed and
// stopped dead, and the shot goes the next frame.
func snapper(rng *rand.Rand, w *world, rounds int) {
	rad := math.Pi / 180
	yaw, pitch := 0.0, 0.0
	for r := 0; r < rounds; r++ {
		w.vis = false
		for i := 0; i < 30+rng.Intn(20); i++ {
			w.step(yaw, pitch, false)
		}
		amp := (30 + rng.Float64()*50) * rad
		w.ty, w.tp = yaw+amp, pitch+rng.NormFloat64()*3*rad
		w.vis = true
		w.step(yaw, pitch, false)
		w.step(yaw, pitch, false)
		w.step(yaw+(w.ty-yaw)/2, pitch+(w.tp-pitch)/2, false)
		w.step(w.ty, w.tp, false)
		yaw, pitch = w.ty, w.tp
		w.step(yaw, pitch, true)
		w.step(yaw, pitch, true)
		w.step(yaw, pitch, false)
	}
}

// triggerbot: a hand sweeps the crosshair over the enemy at an even pace (no flick) and the bot fires on the first frame it
// is on the hit shape and lets go when it leaves.
func triggerbot(rng *rand.Rand, w *world, rounds int) {
	rad := math.Pi / 180
	for r := 0; r < rounds; r++ {
		w.vis = true
		w.ty, w.tp = 0, 0
		speed := (60 + rng.Float64()*60) * rad / 60 // 1-2 rad/s per frame step
		from := -20 * rad
		for yaw := from; yaw < 20*rad; yaw += speed {
			on := math.Abs(yaw-w.ty) <= w.r
			w.step(yaw, rng.NormFloat64()*0.2*rad, on)
		}
		w.step(25*rad, 0, false)
	}
}

func review(s Summary, want ...string) bool {
	for _, w := range want {
		found := false
		for _, f := range s.Flags {
			found = found || strings.HasPrefix(f, w)
		}
		if !found {
			return false
		}
	}
	return true
}

func TestHumanNotFlagged(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		rng := rand.New(rand.NewSource(seed))
		c := New(Config{})
		human(rng, newWorld(c), 40)
		s := c.Summary("human", "")
		if s.Review {
			t.Fatalf("seed %d: a human-like stream is flagged: %v\n%s", seed, s.Flags, s.Line())
		}
		if s.Reactions < 10 || s.FastReaction != 0 || s.PressesOn < 30 {
			t.Fatalf("seed %d: the measures did not see the stream: %s", seed, s.Line())
		}
	}
}

func TestSnapFlagged(t *testing.T) {
	c := New(Config{})
	snapper(rand.New(rand.NewSource(1)), newWorld(c), 30)
	s := c.Summary("snap", "")
	if !review(s, "snap", "reaction") {
		t.Fatalf("a snap with an instant shot is not flagged as snap and reaction: %s", s.Line())
	}
}

func TestTriggerbotFlagged(t *testing.T) {
	c := New(Config{})
	triggerbot(rand.New(rand.NewSource(1)), newWorld(c), 30)
	s := c.Summary("trigger", "")
	if !review(s, "trigger") {
		t.Fatalf("a triggerbot stream is not flagged: %s", s.Line())
	}
	if review(s, "snap") {
		t.Fatalf("a slow sweep counts as a snap: %s", s.Line())
	}
}

// A gap in the command clock or a break does not read as a flick.
func TestBreakIsNoFlick(t *testing.T) {
	c := New(Config{})
	w := newWorld(c)
	w.ty = 1
	w.step(0, 0, false)
	c.Break()
	w.step(1, 0, false) // jumped onto the enemy after a teleport
	w.step(1, 0, false)
	w.n += 50 // the client's clock jumped
	w.step(0, 0, false)
	if s := c.Summary("p", ""); s.Flicks != 0 || s.Snaps != 0 {
		t.Fatalf("a break counted as a flick: %s", s.Line())
	}
}

func TestSummaryFile(t *testing.T) {
	c := New(Config{})
	human(rand.New(rand.NewSource(3)), newWorld(c), 3)
	path := filepath.Join(t.TempDir(), "aim.json")
	if err := Write(path, "m1", []Summary{c.Summary("a", "Genji")}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"player": "a"`) || !strings.Contains(string(b), `"review": false`) {
		t.Fatalf("file: %s", b)
	}
}

func TestPSilentFlagged(t *testing.T) {
	c := New(Config{})
	deg := 65536.0 / 360.0
	frame := uint32(100)
	// Camera stays fixed at yaw=0, pitch=0 while 3 sub-frame click shots snap 85 degrees sideways.
	for range 3 {
		frame++
		c.Add(&Frame{Number: frame, Yaw: 0, Pitch: 0})
		frame++
		c.Add(&Frame{
			Number: frame, Yaw: int(math.Round(85 * deg)), Pitch: 0,
			Fire: true, HasClick: true, ViewYaw: 0, ViewPitch: 0,
		})
	}
	s := c.Summary("cheater", "")
	if s.PSilent != 3 {
		t.Fatalf("PSilent = %d, want 3 (%s)", s.PSilent, s.Line())
	}
	if !s.Review || !review(s, "psilent") {
		t.Fatalf("repeated psilent was not flagged: %s", s.Line())
	}
}

func TestFastFlickAndPolarLookNotFlaggedAsPSilent(t *testing.T) {
	c := New(Config{})
	deg := 65536.0 / 360.0
	frame := uint32(200)

	// 1. Normal fast high-sens human flicks (30 deg/tick, click mid-tick at 15 deg).
	yaw := 0.0
	for range 10 {
		frame++
		c.Add(&Frame{Number: frame, Yaw: int(math.Round(yaw * deg)), Pitch: 0})
		clickYaw := yaw + 15
		yaw += 30
		frame++
		c.Add(&Frame{
			Number: frame, Yaw: int(math.Round(clickYaw * deg)), Pitch: 0,
			Fire: true, HasClick: true, ViewYaw: int(math.Round(yaw * deg)), ViewPitch: 0,
		})
	}

	// 2. Extreme monotonic single-tick sweep (140 deg/tick, click right on the geodesic midpoint at 70 deg).
	frame++
	c.Add(&Frame{Number: frame, Yaw: 0, Pitch: 0})
	frame++
	c.Add(&Frame{
		Number: frame, Yaw: int(math.Round(70 * deg)), Pitch: 0,
		Fire: true, HasClick: true, ViewYaw: int(math.Round(140 * deg)), ViewPitch: 0,
	})

	// 3. Spinning 180 deg in yaw while looking nearly straight down (+88 deg pitch): 3D angle is only ~4 deg.
	pitch88 := int(math.Round(88 * deg))
	frame++
	c.Add(&Frame{Number: frame, Yaw: 0, Pitch: pitch88})
	frame++
	c.Add(&Frame{
		Number: frame, Yaw: int(math.Round(180 * deg)), Pitch: pitch88,
		Fire: true, HasClick: true, ViewYaw: 0, ViewPitch: pitch88,
	})

	// 4. After a Break (respawn/teleport), a click at any new angle must not count as psilent.
	c.Break()
	frame++
	c.Add(&Frame{
		Number: frame, Yaw: int(math.Round(120 * deg)), Pitch: 0,
		Fire: true, HasClick: true, ViewYaw: 0, ViewPitch: 0,
	})

	s := c.Summary("legit", "")
	if s.PSilent != 0 || review(s, "psilent") {
		t.Fatalf("legitimate clicks triggered psilent: count=%d flags=%v (%s)", s.PSilent, s.Flags, s.Line())
	}
}

func BenchmarkAdd(b *testing.B) {
	c := New(Config{})
	f := Frame{N: 11}
	for i := range f.Targets[:11] {
		f.Targets[i] = Seen{ID: uint32(i + 1), Offset: 0.4, InView: i%2 == 0}
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		f.Number = uint32(i + 1)
		f.Yaw = i * 37 % 65536
		f.Pitch = i * 11 % 2000
		f.Fire = i%9 == 0
		f.Targets[0].On = i%5 == 0
		c.Add(&f)
	}
}

// Catches (#769): a player with silent aim not put up for review, and one with a rare odd click flagged.
func TestClicksOffTheCrosshairAreFlagged(t *testing.T) {
	for _, tc := range []struct {
		clicks, off int
		review      bool
	}{{150, 19, true}, {4000, 9, false}, {20, 4, false}} {
		c := New(Config{})
		for i := range tc.clicks {
			if i < tc.off {
				c.Click(30, true)
			} else {
				c.Click(0.1, false)
			}
		}
		if s := c.Summary("p", ""); s.Review != tc.review || s.Clicks != tc.clicks || s.OffWay != tc.off || (tc.off > 0 && s.OffWayMost != 30) {
			t.Errorf("%d of %d clicks off the crosshair: %s", tc.off, tc.clicks, s.Line())
		}
	}
}
