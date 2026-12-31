// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/scripttest"
)

// Every PvP, free-for-all, capture-the-flag and arena map of the install has a Play of the Game intro marker (tag 0x7D) among the
// placeables its entry creates, so the client's intro (0x3B6 n12) stages the hero and its camera there on every map of the
// rotation; the table logs each map's marker and the pose 25012 +0x50/+0x5C/+0x68 then carries.
func TestEveryRotationMapHasAnIntroMarkerItsEntryCreates(t *testing.T) {
	t.Parallel()
	store, names := gamedatatest.Graphs(t), scripttest.Names()
	maps := installMaps{store, names}
	checked := 0
	for g := uint64(guidname.TypeMap); g < 0x0800000000001000; g++ {
		if _, ok := store.FirstEntity(g); !ok {
			continue
		}
		name := store.MapFile(g)
		played := false
		for _, kind := range []string{" - PvP", " - FFA", " - CTF", " - Arena"} {
			played = played || strings.HasSuffix(name, kind)
		}
		if !played || strings.Contains(name, "DoNotUse") {
			continue
		}
		checked++
		p, ok := introMarker(store, g, maps.Entered(g, 0))
		if !ok {
			t.Errorf("%s (%#x): no intro marker among the entry's placeables", name, g)
			continue
		}
		pose := markerPose(p.Position, p.Rotation)
		t.Logf("%-45s marker %d at %.2f,%.2f,%.2f forward %.2f,%.2f,%.2f", name, p.Index, pose.At[0], pose.At[1], pose.At[2],
			pose.Forward[0], pose.Forward[1], pose.Forward[2])
	}
	if checked < 40 {
		t.Fatalf("%d rotation maps checked, want the install's 40+", checked)
	}
}

// The candidate's pose is the map's intro marker, not the star's place at the play: on Temple of Anubis the marker at placeable
// 488 (entity 0x80000260, (-7.90, 4.63, 107.84), facing -Z), which the client's live intro also stages at (0x3B6 n12), so the
// cosmetic fallback (n17) stands where the camera code expects a stage.
func TestPlayOfTheGamePosesTheIntroAtTheMapsMarker(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	a.run(11)
	const kill = guidname.PotgResurrection
	a.m.takeOrder(potgOrder(ps[1].body, kill, 50))
	a.run(3)
	s := a.m.potg
	if s.star != ps[1] || s.pose == nil {
		t.Fatalf("star %v pose %v", s.star == ps[1], s.pose)
	}
	want := [3]float64{-7.90, 4.63, 107.84}
	for i := range want {
		if math.Abs(s.pose.At[i]-want[i]) > 0.01 {
			t.Fatalf("the intro poses at %v, want the marker at %v (the star stood at %v)", s.pose.At, want, ps[1].mover.Position)
		}
	}
	if f, u := s.pose.Forward, s.pose.Up; math.Abs(f[2]+1) > 0.01 || math.Abs(f[1]) > 1e-6 || math.Abs(u[1]-1) > 1e-6 {
		t.Errorf("forward %v up %v, want the marker's -Z and +Y", f, u)
	}
}
