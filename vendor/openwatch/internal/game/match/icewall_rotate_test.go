// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
)

// meiGUID is Mei's hero.
func meiGUID(t *testing.T) uint64 {
	t.Helper()
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			return h.GUID
		}
	}
	t.Fatal("no Mei")
	return 0
}

// iceWallRotatedScene aims Ice Wall as iceWallScene does, presses the ability again during the aim (0x622 n21, button 36 going
// down, toggles #4201) and confirms.
func iceWallRotatedScene(t *testing.T, pitch int) (*Player, []*entities.Entity) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) }, sceneHero{"Alpha", meiGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 60})
	look := input{pitch: pitch}
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: pitch})}, actor{foe, steady(input{})})
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: pitch})}, actor{foe, steady(input{})})
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: pitch})}, actor{foe, steady(input{})})
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	var pieces []*entities.Entity
	for _, e := range s.madeAll() {
		if e.Definition == iceWallPillar {
			pieces = append(pieces, e)
		}
	}
	return a, pieces
}

// Catches: columns that climb after the press-again turn. 0x622's n72/n129 set the wall's axis #3192 to STUConfigVarGetEntityForwardVector, which the
// client answers level while she looks down (run 20261102-233457-rotate_probe: its preview columns all at y 0.010, looking
// straight down): five columns along her aim, all on the floor.
func TestMeisIceWallPressedAgainRunsAlongHerAim(t *testing.T) {
	t.Parallel()
	a, pieces := iceWallRotatedScene(t, 2500)
	if len(pieces) != 5 {
		t.Fatalf("%d pieces, want 5", len(pieces))
	}
	lowY, highY, lowX, highX, lowZ, highZ := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, e := range pieces {
		lowY, highY = min(lowY, e.Position.Y), max(highY, e.Position.Y)
		lowX, highX = min(lowX, e.Position.X), max(highX, e.Position.X)
		lowZ, highZ = min(lowZ, e.Position.Z), max(highZ, e.Position.Z)
	}
	t.Logf("mei at %v; y %.3f..%.3f x %.2f..%.2f z %.2f..%.2f", a.mover.Position, lowY, highY, lowX, highX, lowZ, highZ)
	if highY-lowY > 0.01 {
		t.Errorf("the columns climb: y %.3f..%.3f on a flat floor", lowY, highY)
	}
	if highX-lowX > 0.5 || math.Abs(highZ-lowZ-6.2) > 0.1 {
		t.Errorf("the wall does not run along her aim: x %.2f..%.2f z %.2f..%.2f", lowX, highX, lowZ, highZ)
	}
}

// Catches: a Practice Range training bot walking straight through Mei's Ice Wall. A walking bot's own walk is held off walls by
// rays (bots.Bot.advance); the wall is cast across its way (Mei behind the bot, looking the way it walks): it must not pass the
// wall's line while the wall stands.
func TestATrainingBotDoesNotWalkThroughAnIceWall(t *testing.T) {
	t.Parallel()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 0})) }), frames: map[*Player]uint32{}}
	a := s.a.join(1, "Alpha", 0)
	s.order = append(s.order, a)
	s.a.spawn(a)
	s.a.pick(a, meiGUID(t))
	m := s.a.m
	var b *bots.Bot
	for _, c := range m.bots {
		if !c.Dead && !c.Shooter() {
			b = c
			break
		}
	}
	if b == nil {
		t.Fatal("no training bot")
	}
	if br := m.brains[b.NoticeEntity]; br != nil {
		br.failed = true // this test gives it its walk
	}
	look := input{pitch: 2500}
	still := func(in input) actor { return actor{a, steady(in)} }
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.drive(0.5, still(look))
	mei := a.mover.Position
	s.drive(0.05, still(input{buttons: 0x10, held: true, pitch: 2500}))
	s.drive(0.3, still(look))
	s.drive(0.05, still(input{buttons: 0x01, held: true, pitch: 2500}))
	s.drive(0.3, still(look))
	line, n := 0.0, 0
	for _, e := range s.madeAll() {
		if e.Definition == iceWallPillar {
			line += e.Position.Z
			n++
		}
	}
	if n == 0 {
		t.Fatal("no Ice Wall piece stands")
	}
	line /= float64(n)
	b.Place([3]float64{mei[0] + 0.4, mei[1], line - 3}, [3]float64{}, 0, m.tick)
	b.Landed(m.tick)
	to := [3]float64{mei[0] + 0.4, mei[1], line + 5}
	b.Goal(&to, 0)
	for i := 0; i < 140; i++ { // the wall stands 5 s from the confirm: checked for the first 4
		s.drive(0.05, still(look))
		if p := b.Position; i < 80 && p[2] > line && math.Abs(p[0]-mei[0]) < 3.5 {
			t.Fatalf("the bot walked through the Ice Wall: at %v, the wall's line at z %.2f, its centre at x %.2f", p, line, mei[0])
		}
	}
	t.Logf("wall's line at z %.2f; bot ended at %v, outcome %v, goal z %.2f", line, b.Position, b.Outcome(), to[2])
	if b.Position[2] < to[2]-1 {
		t.Errorf("the bot never came to its point, round the wall or once it was gone")
	}
}

// meiWallOverBot is a training bot standing where Mei's Ice Wall's centre piece comes, in a bench: site learned from a first scene.
func meiWallOverBot(t *testing.T) (*scene, *Player, *bots.Bot, float64) {
	t.Helper()
	bench := func() (*scene, *Player, *bots.Bot) {
		s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 0})) }), frames: map[*Player]uint32{}}
		a := s.a.join(1, "Alpha", 0)
		s.order = append(s.order, a)
		s.a.spawn(a)
		s.a.pick(a, meiGUID(t))
		var b *bots.Bot
		for _, c := range s.a.m.bots {
			if !c.Dead && !c.Shooter() {
				b = c
				break
			}
		}
		if b == nil {
			t.Fatal("no training bot")
		}
		if br := s.a.m.brains[b.NoticeEntity]; br != nil {
			br.failed = true
		}
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.drive(0.5, actor{a, steady(input{pitch: 2500})})
		s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: 2500})})
		s.drive(0.3, actor{a, steady(input{pitch: 2500})})
		return s, a, b
	}
	s, a, _ := bench()
	s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: 2500})})
	s.drive(0.5, actor{a, steady(input{pitch: 2500})})
	var site [3]float64
	for _, e := range s.madeAll() {
		if e.Definition == iceWallPillar && (site == [3]float64{} || math.Abs(e.Position.X-a.mover.Position[0]) < math.Abs(site[0]-a.mover.Position[0])) {
			site = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
		}
	}
	if site == ([3]float64{}) {
		t.Fatal("no Ice Wall piece stands")
	}
	s2, a2, b := bench()
	b.Position = site
	s2.drive(0.05, actor{a2, steady(input{buttons: 0x01, held: true, pitch: 2500})})
	return s2, a2, b, site[1]
}

// Catches: a piece rising under a training bot leaving it inside the hull, where its walk knows only the map (nt_wall). As a player's
// body (TestAnIceWallCastUnderMeiLiftsHerAndSheWalksOff) it goes on the mover's solve: it stands on the top, and comes down when the
// wall has gone.
func TestATrainingBotIsLiftedByAnIceWallPieceAndComesDown(t *testing.T) {
	t.Parallel()
	s, a, b, ground := meiWallOverBot(t)
	still := actor{a, steady(input{pitch: 2500})}
	s.drive(0.6, still)
	if up := b.Position[1] - ground; up < 3 || up > 4.7 {
		t.Fatalf("0.6 s after the cast the bot stands %.2f m over the floor, want on the piece (about 4.4)", up)
	}
	s.drive(6.5, still)
	if up := b.Position[1] - ground; math.Abs(up) > 0.1 {
		t.Fatalf("the wall has gone and the bot stands %.2f m over the floor", up)
	}
}

// Catches: a foe whose feet are in a piece's footprint pushed out of its side, where the client's mover lifts him (the same contact set
// as hers; a recording in origin/Mei-Jessica: the client's body stands on top in the frame it came).
func TestAnIceWallPieceRisingUnderAFoeLiftsHim(t *testing.T) {
	t.Parallel()
	_, a0, _, pieces := iceWallScene(t, modelFloorLibrary(t, practice([2]int{1, 1})), heroNamed(t, "Soldier: 76"))
	if len(pieces) != 5 {
		t.Fatalf("%d pieces", len(pieces))
	}
	centre := pieces[0]
	for _, e := range pieces {
		if math.Abs(e.Position.X-a0.mover.Position[0]) < math.Abs(centre.Position.X-a0.mover.Position[0]) {
			centre = e
		}
	}
	off := [3]float64{centre.Position.X - a0.mover.Position[0], 0, centre.Position.Z - a0.mover.Position[2]}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", meiGUID(t), 0}, sceneHero{"Foe", heroNamed(t, "Soldier: 76"), 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 60})
	look := input{pitch: 2500}
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: 2500})}, actor{foe, steady(input{})})
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.placeFrom(foe, a, off)
	s.drive(0.05, actor{a, steady(look)}, actor{foe, steady(input{})})
	ground, x, z := foe.mover.Position[1], foe.mover.Position[0], foe.mover.Position[2]
	s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: 2500})}, actor{foe, steady(input{})})
	s.drive(0.6, actor{a, steady(look)}, actor{foe, steady(input{})})
	up := foe.mover.Position[1] - ground
	if up < 3 || up > 4.7 {
		t.Fatalf("0.6 s after the cast the foe stands %.2f m over the floor, want on the piece (about 4.4), %.2f m aside", up, math.Hypot(foe.mover.Position[0]-x, foe.mover.Position[2]-z))
	}
	if d := math.Hypot(foe.mover.Position[0]-x, foe.mover.Position[2]-z); d > 0.1 {
		t.Fatalf("the rise pushed the foe %.2f m sideways", d)
	}
}

// Catches: "second time launched me". The pillar rises at up to 38 m/s with Mei on it. The body's start for the spring did not hold the
// parent's shift, so each carried tick read as the ground coming up under her: the spring kicked and her place in the bone's frame
// climbed to 0.52 m, where the client's stays 0.0156 (run 20261103-021741-l_stand, frames 8336..8341, server's rows 0.082 .. 0.524 and
// this test's the same). A tick with no command of hers and two in the next then took her past the probe: she left the carrier with
// its speed added and flew to 16-45 m (runs: 31.8 m, 41.4 m, 45.2 m). So it needed a clock slip, and looked random.
func TestAnIceWallRiseKeepsMeiOnItsPillarWhenACommandSlips(t *testing.T) {
	t.Parallel()
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	for _, pitch := range []int{6200, 16000} {
		for slip := 4; slip < 14; slip++ {
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", meiGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
			a, foe := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(foe, a, [3]float64{0, 0, 60})
			look := input{pitch: pitch}
			s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
			for _, button := range []int{0x10, 0x10} { // the aim, then pressed again: the wall runs along her aim
				s.drive(0.05, actor{a, steady(input{buttons: button, held: true, pitch: pitch})}, actor{foe, steady(input{})})
				s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
			}
			floor := a.mover.Position[1]
			s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: pitch})}, actor{foe, steady(input{})})
			peak := 0.0
			for i := 0; i < 120; i++ {
				switch i {
				case slip: // no command this tick
					s.drive(0.017, actor{foe, steady(input{})})
				case slip + 1: // two in the next
					s.frames[a]++
					a.TakeCommands([]commands.Command{{Frame: s.frames[a], Pitch: pitch, Subframe: commands.NoSubframe}})
					s.drive(0.017, actor{a, steady(look)}, actor{foe, steady(input{})})
				default:
					s.drive(0.017, actor{a, steady(look)}, actor{foe, steady(input{})})
				}
				peak = max(peak, a.mover.Position[1]-floor)
				if st := a.mover.Snapshot(0); i >= 4 && i < 14 && st.Parent != 0 && math.Abs(st.Local[1]-0.0156) > 0.02 {
					t.Fatalf("pitch %d slip %d: tick %d her place in the bone's frame is y %.3f, the client's stays 0.0156", pitch, slip, i, st.Local[1])
				}
			}
			if peak > 4.7 {
				t.Errorf("pitch %d, a command slipped at tick %d of the rise: she flew %.2f m up, the pillar stands 4.43 m", pitch, slip, peak)
			}
		}
	}
}

// Stepping off the column while it rises is no launch. CLIENT run 20261103-025316-l_side2 (correction off, the client's own place): she
// crosses the column's edge at 11.42 s at y 4.52 of a rise at 23 m/s, tops at 4.64 and falls; row 13116 of run 20261103-024351-l_move has
// its velocity -0.28 on its first frame off the column where this server's was 18.46, and the correction then threw the client 14 m up.
func TestSteppingOffARisingIceWallColumnIsNoLaunch(t *testing.T) {
	t.Parallel()
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	const pitch = 6200
	leftRising := 0
	for wait := 0; wait < 4; wait++ {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", meiGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
		a, foe := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{0, 0, 60})
		look := input{pitch: pitch}
		s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
		for _, button := range []int{0x10, 0x10} {
			s.drive(0.05, actor{a, steady(input{buttons: button, held: true, pitch: pitch})}, actor{foe, steady(input{})})
			s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
		}
		floor := a.mover.Position[1]
		s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: pitch, side: 127})}, actor{foe, steady(input{})})
		peak, onColumn := 0.0, false
		for i := 0; i < 120; i++ {
			walk := look
			if (wait == 0 || i >= wait) && i < 60 {
				walk.side = 127
			}
			s.drive(0.017, actor{a, steady(walk)}, actor{foe, steady(input{})})
			height := a.mover.Position[1] - floor
			peak = max(peak, height)
			if a.mover.Snapshot(0).Parent != 0 {
				onColumn = true
			} else if onColumn {
				onColumn = false
				if height > 0.3 && height < 4.2 {
					leftRising++
				}
				if v := a.mover.Velocity[1]; v > 1 {
					t.Errorf("walking from tick %d: she left the column at height %.2f at %.2f m/s up, the client's own leaves at about nothing", wait, height, v)
				}
			}
		}
		if peak > 4.7 {
			t.Errorf("walking from tick %d: she flew %.2f m up, the pillar stands 4.43 m", wait, peak)
		}
	}
	if leftRising == 0 {
		t.Error("no case left the column during the rise: the test proves nothing")
	}
}
