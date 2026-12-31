// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/collision"
)

// Catches: a foe walking through a piece of Mei's Ice Wall. The pieces (0x932) are made from the install's model; the foe
// stands 3 m beyond the centre piece and walks at it for 2 s.
func TestAFoeCannotWalkThroughAnIceWallPiece(t *testing.T) {
	t.Parallel()
	s, a, foe, pieces := iceWallScene(t, modelFloorLibrary(t, practice([2]int{1, 1})), tankHero)
	if len(pieces) == 0 {
		t.Fatal("no Ice Wall piece stands")
	}
	lib := s.a.m.deps.Collision
	masks := map[string]int{}
	for _, sh := range lib.EntityRig(pieces[0].Definition).Shapes {
		masks[fmt.Sprintf("%s/%v/%#x", sh.Part, sh.Shape.Kind, sh.Shape.Mask)]++
	}
	t.Logf("0x932: %d shapes, %d static, parts %v, body %v pools %v", len(lib.EntityShapes(pieces[0].Definition)), len(lib.EntityStaticShapes(pieces[0].Definition)), masks, pieces[0].Body, pieces[0].HasPools)
	centre := pieces[0]
	for _, e := range pieces {
		if math.Abs(e.Position.X-a.mover.Position[0]) < math.Abs(centre.Position.X-a.mover.Position[0]) {
			centre = e
		}
	}
	at := [3]float64{centre.Position.X, centre.Position.Y, centre.Position.Z}
	here := a.mover.Position
	s.placeFrom(foe, a, [3]float64{at[0] - here[0], 0, at[2] + 3 - here[2]})
	yaw, _, _ := toward(foe, at)
	closest := math.Inf(1)
	for i := 0; i < 40; i++ {
		s.drive(0.05, actor{a, steady(input{})}, actor{foe, steady(input{forward: 127, yaw: yaw, held: true})})
		f := foe.mover.Position
		closest = math.Min(closest, math.Hypot(f[0]-at[0], f[2]-at[2]))
	}
	f := foe.mover.Position
	t.Logf("piece at %.2f %.2f %.2f; foe ends %.2f %.2f %.2f, closest %.2f", at[0], at[1], at[2], f[0], f[1], f[2], closest)
	if f[2] < at[2] {
		t.Fatalf("the foe walked through the Ice Wall piece (ends at z %.2f, piece at z %.2f, closest %.2f m)", f[2], at[2], closest)
	}
}

// Catches: a shot passing through a piece of Mei's Ice Wall. Soldier: 76 stands 3 m beyond the centre piece and fires at Mei
// behind it: Mei keeps her health (past the wall's end the same fire hurts her).
func TestAShotStopsAtAnIceWallPiece(t *testing.T) {
	t.Parallel()
	s, a, foe, pieces := iceWallScene(t, modelFloorLibrary(t, practice([2]int{1, 1})), heroNamed(t, "Soldier: 76"))
	if len(pieces) == 0 {
		t.Fatal("no Ice Wall piece stands")
	}
	centre := pieces[0]
	for _, e := range pieces {
		if math.Abs(e.Position.X-a.mover.Position[0]) < math.Abs(centre.Position.X-a.mover.Position[0]) {
			centre = e
		}
	}
	at := [3]float64{centre.Position.X, centre.Position.Y, centre.Position.Z}
	here := a.mover.Position
	s.placeFrom(foe, a, [3]float64{at[0] - here[0], 0, at[2] + 3 - here[2]})
	host := madeHost{s.a.m}
	before, ok := host.Health(centre.ID)
	if !ok {
		t.Fatalf("the piece %d has no health", centre.ID)
	}
	chest := a.mover.Position
	chest[1] += 1.2
	fire := func(from [3]float64) (mei float64) {
		s.placeFrom(foe, a, [3]float64{from[0] - here[0], 0, from[2] - here[2]})
		s.drive(0.1, actor{a, steady(input{})}, actor{foe, steady(input{})})
		yaw, pitch, _ := toward(foe, chest)
		start := healthOf(s, a)
		s.drive(0.4, actor{a, steady(input{})}, actor{foe, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
		s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{yaw: yaw, pitch: pitch})})
		return start - healthOf(s, a)
	}
	// past the wall's end first: the gun reaches Mei there
	if lost := fire([3]float64{at[0] + 7.5, 0, at[2] + 3}); lost <= 0 {
		t.Fatalf("Soldier: 76's shots past the wall's end took no health from Mei: the scene does not shoot")
	}
	lost := fire([3]float64{at[0], 0, at[2] + 3})
	after, _ := host.Health(centre.ID)
	took := before[0] + before[1] + before[2] - after[0] - after[1] - after[2]
	t.Logf("piece %v -> %v (took %.1f, died %v); Mei lost %.0f through it", before, after, took, centre.Died(), lost)
	if lost > 0 {
		t.Fatalf("Soldier: 76's shots went through the Ice Wall piece: Mei lost %.0f", lost)
	}
	if took <= 0 {
		t.Fatalf("the Ice Wall piece took no damage from a foe's shots (health %v -> %v)", before, after)
	}
}

// Catches: a foe's shots not hurting an Ice Wall piece (0x636 n12's damage taken factor 0 is for strikes from Mei's friends
// only: its source filter needs the made entity's filter test, entityWorld.PassesFilter), a piece at 0 health staying, or the
// other pieces going with it; and the wall's own lifetime not ending the rest.
func TestAFoeBreaksOneIceWallPiece(t *testing.T) {
	t.Parallel()
	s, a, foe, pieces := iceWallScene(t, modelFloorLibrary(t, practice([2]int{1, 1})), heroNamed(t, "Soldier: 76"))
	if len(pieces) != 5 {
		t.Fatalf("Ice Wall stood %d pieces, want 5", len(pieces))
	}
	centre := pieces[0]
	for _, e := range pieces {
		if math.Abs(e.Position.X-a.mover.Position[0]) < math.Abs(centre.Position.X-a.mover.Position[0]) {
			centre = e
		}
	}
	at := [3]float64{centre.Position.X, centre.Position.Y, centre.Position.Z}
	here := a.mover.Position
	s.placeFrom(foe, a, [3]float64{at[0] - here[0], 0, at[2] + 3 - here[2]})
	s.drive(0.1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	aim := a.mover.Position
	aim[1] += 1.2
	yaw, pitch, _ := toward(foe, aim)
	standing := func() (n int, centreStands bool) {
		for _, e := range s.madeAll() {
			if e.Definition == iceWallPillar {
				n++
				centreStands = centreStands || e == centre
			}
		}
		return n, centreStands
	}
	for i := 0; i < 30; i++ {
		if _, ok := standing(); !ok {
			break
		}
		s.drive(0.1, actor{a, steady(input{})}, actor{foe, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
	}
	n, centreStands := standing()
	if centreStands {
		h, _ := madeHost{s.a.m}.Health(centre.ID)
		t.Fatalf("the centre Ice Wall piece still stands after 3 s of a foe's fire (health %v)", h)
	}
	if n != 4 {
		t.Fatalf("%d Ice Wall pieces stand after the centre one broke, want the other 4", n)
	}
	// The wall's lifetime (0x636 n2 -> n3, TestMeisIceWallEndsAfterItsDuration) ends the other four; the broken one stays gone.
	s.drive(6, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if n, _ = standing(); n != 0 {
		t.Fatalf("%d Ice Wall pieces stand 6 s after the centre one broke, want none (the wall's 5 s are over)", n)
	}
}

// Catches: Ice Wall failing on sloped ground. The ground rises 15 degrees ahead of Mei from 1 m in front of her; the probes find it
// under each piece, so all five stand, each on the ground beneath it.
func TestMeisIceWallStandsOnASlope(t *testing.T) {
	t.Parallel()
	slope := math.Tan(15 * math.Pi / 180)
	height := func(z float64) float64 { return 1 + max(0, z-73)*slope }
	tri := func(a, b, c [3]float64) collision.Triangle9 {
		return collision.Triangle9{a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2]}
	}
	p, q, r, w := [3]float64{30, 1, 73}, [3]float64{30, height(110), 110}, [3]float64{80, height(110), 110}, [3]float64{80, 1, 73}
	ramp := []collision.Triangle9{tri(p, q, r), tri(p, r, w), tri(p, r, q), tri(p, w, r)}
	_, a, _, pieces := iceWallScene(t, solidLibrary(t, practice([2]int{1, 1}), ramp), tankHero)
	t.Logf("Mei at %.2f", a.mover.Position)
	for _, e := range pieces {
		t.Logf("piece at %.2f %.2f %.2f (ground %.2f)", e.Position.X, e.Position.Y, e.Position.Z, height(e.Position.Z))
	}
	if len(pieces) != 5 {
		t.Fatalf("Ice Wall on a 15 degree slope stood %d pieces, want 5", len(pieces))
	}
	for _, e := range pieces {
		if d := math.Abs(e.Position.Y - height(e.Position.Z)); d > 0.3 {
			t.Fatalf("a piece stands %.2f m off the slope (at %.2f %.2f, ground %.2f)", d, e.Position.X, e.Position.Y, height(e.Position.Z))
		}
	}
}

// iceWallUnderMei is Mei casting Ice Wall straight down at her feet on flat ground, up to the instant of the confirm.
func iceWallUnderMei(t *testing.T) (*scene, *Player, *Player) {
	t.Helper()
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 60})
	look := input{pitch: 14000}
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, held: true, pitch: 14000})}, actor{foe, steady(input{})})
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: 0x01, held: true, pitch: 14000})}, actor{foe, steady(input{})})
	return s, a, foe
}

// Catches: Ice Wall cast under Mei leaving her inside the pillar, as it did while the server met its hulls in the model's bind pose
// (live, me1: y 1.15 at the end of the rise). The clip 0x32A3 plays over #921 from n17, 0.1 s after the create (bonepos of bone 105:
// 0.53 m -> 4.40 m), so she stands on top within 0.3 s, stays there, and walks off and lands.
func TestAnIceWallCastUnderMeiLiftsHerAndSheWalksOff(t *testing.T) {
	t.Parallel()
	s, a, foe := iceWallUnderMei(t)
	ground := a.mover.Position[1]
	x, z := a.mover.Position[0], a.mover.Position[2]
	s.drive(0.5, actor{a, steady(input{pitch: 14000})}, actor{foe, steady(input{})})
	up := a.mover.Position[1] - ground
	if up < 3 || up > 4.6 {
		t.Fatalf("0.5 s after the cast Mei stands %.2f m above the ground, want on the pillar (3 to 4.6 m)", up)
	}
	if d := math.Hypot(a.mover.Position[0]-x, a.mover.Position[2]-z); d > 0.1 {
		t.Fatalf("the rise pushed Mei %.2f m sideways", d)
	}
	// CLIENT (run 20261102-120744-wall_under): +0x360 names the piece, her local place stays y 0.0156 in bone 105's frame, the top of
	// the part on that bone (rig hull 0.016). Standing on the piece, her state says so: the server's probe met it (madeGroundRay).
	st := a.mover.Snapshot(0)
	if e := s.a.m.made.Get(st.Parent); e == nil || !s.a.m.deps.Objects.Carries(e.Definition) || st.ParentSub != 105 {
		t.Fatalf("Mei stands on the pillar with parent %#x sub %d, want a piece on bone 105", st.Parent, st.ParentSub)
	}
	if d := math.Abs(st.Local[1] - 0.0156); d > 0.002 {
		t.Fatalf("Mei's place in the bone's frame is y %.4f, want the client's 0.0156", st.Local[1])
	}
	s.drive(1, actor{a, steady(input{pitch: 14000})}, actor{foe, steady(input{})})
	if d := math.Abs(a.mover.Position[1] - ground - up); d > 0.02 {
		t.Fatalf("Mei does not stand still on the pillar: %.3f m in 1 s", d)
	}
	s.drive(2.5, actor{a, steady(input{forward: 127, held: true})}, actor{foe, steady(input{})})
	if d := a.mover.Position[1] - ground; d > 0.1 {
		t.Fatalf("Mei walked 2.5 s off the pillar and stands %.2f m above the ground", d)
	}
	if p := a.mover.Parent(); p != 0 {
		t.Fatalf("Mei walked off the pillar still linked to %#x", p)
	}
}

// Catches: nothing stopping a foe at Mei's Cryo-Freeze block (me1 took the block's whole hull out to keep Mei in it), or the block
// pushing Mei (TestCryoFreezeKeepsMeiInHerBlock). The foe starts 3 m off and walks at the block for 1.5 s, inside its 4 s.
func TestAFoeStopsAtMeisCryoBlock(t *testing.T) {
	t.Parallel()
	var mei uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Mei" {
			mei = h.GUID
		}
	}
	library := modelFloorLibrary(t, practice([2]int{1, 1}))
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", mei, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 3})
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: btnShift, held: true})}, actor{foe, steady(input{})})
	s.drive(0.2, actor{a, steady(input{})}, actor{foe, steady(input{})})
	yaw := 32767 // toward: the foe stands straight +z of Mei
	closest := math.Inf(1)
	for i := 0; i < 30; i++ {
		s.drive(0.05, actor{a, steady(input{})}, actor{foe, steady(input{forward: 127, yaw: yaw, held: true})})
		closest = math.Min(closest, math.Hypot(foe.mover.Position[0]-a.mover.Position[0], foe.mover.Position[2]-a.mover.Position[2]))
	}
	t.Logf("foe ends %v, Mei %v, yaw %v; closest to the block centre: %.2f m", foe.mover.Position, a.mover.Position, yaw, closest)
	if closest < 0.4 {
		t.Fatalf("the foe walked into Mei's block: %.2f m from its centre", closest)
	}
}

// Catches: a shot passing over the risen Ice Wall's bind-pose hulls (1.64 m) where the client's stand 4.4 m tall. Soldier: 76, 3 m
// beyond the centre piece, fires level at 3 m above the ground through the piece at a Mei standing behind it on the same height:
// the piece takes the damage. Past the wall's end the same height of fire is not stopped by it (the piece takes nothing).
func TestAShotStopsAtTheRisenIceWallAboveItsBindPose(t *testing.T) {
	t.Parallel()
	s, a, foe, pieces := iceWallScene(t, modelFloorLibrary(t, practice([2]int{1, 1})), heroNamed(t, "Soldier: 76"))
	if len(pieces) != 5 {
		t.Fatalf("Ice Wall stood %d pieces, want 5", len(pieces))
	}
	centre := pieces[0]
	for _, e := range pieces {
		if math.Abs(e.Position.X-a.mover.Position[0]) < math.Abs(centre.Position.X-a.mover.Position[0]) {
			centre = e
		}
	}
	at := [3]float64{centre.Position.X, centre.Position.Y, centre.Position.Z}
	here := a.mover.Position
	s.placeFrom(foe, a, [3]float64{at[0] - here[0], 0, at[2] + 3 - here[2]})
	s.drive(0.1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	host := madeHost{s.a.m}
	before, ok := host.Health(centre.ID)
	if !ok {
		t.Fatalf("the piece %d has no health", centre.ID)
	}
	yaw, pitch, _ := toward(foe, [3]float64{at[0], at[1] + 3, at[2]})
	s.drive(0.4, actor{a, steady(input{})}, actor{foe, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{yaw: yaw, pitch: pitch})})
	after, _ := host.Health(centre.ID)
	took := before[0] + before[1] + before[2] - after[0] - after[1] - after[2]
	t.Logf("aim at 3 m up: piece took %.1f", took)
	if took <= 0 {
		t.Fatalf("shots at the risen piece 3 m up passed it (health %v -> %v)", before, after)
	}
}

// Catches: a made parent's records with no animation layer: the client's rewound bone stays on the low clip of set 0x34A, so Mei's
// client stays on the ground under a pillar the server has her on (cf1).
func TestAnIceWallPieceNamesItsLayerInItsRecords(t *testing.T) {
	t.Parallel()
	s, _, _, pieces := iceWallScene(t, modelFloorLibrary(t, practice([2]int{1, 1})), tankHero)
	if len(pieces) == 0 {
		t.Fatal("no Ice Wall piece stands")
	}
	layer := s.a.m.madeLayer(pieces[0])
	if !layer.Present || layer.Alias != 2 || layer.Phase <= 0 || layer.Phase > 1 {
		t.Fatalf("layer %+v: want alias 2 and a phase above 0", layer)
	}
}
