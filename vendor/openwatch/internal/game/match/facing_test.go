// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// lastViewTurn is the last 25009 the player's client was sent after the first skip messages, and its rotation.
func lastViewTurn(t *testing.T, a *bench, p *Player, skip int) (jamcodec.Message, [4]float64) {
	t.Helper()
	var turn jamcodec.Message
	for _, s := range a.boxes[p].sent[skip:] {
		if s.id == messages.ViewTurnID {
			turn = s.value
		}
	}
	if turn == nil {
		t.Fatal("no view turn (25009) was sent")
	}
	q, _ := turn["+0x78"].(jamcodec.Message)
	var r [4]float64
	for i, k := range []string{"+0x0", "+0x4", "+0x8", "+0xC"} {
		f, _ := q[k].(float32)
		r[i] = float64(f)
	}
	return turn, r
}

// forwardOf is +Z turned by the quaternion (x, y, z, w).
func forwardOf(q [4]float64) [3]float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return [3]float64{2 * (x*z + w*y), 2 * (y*z - w*x), 1 - 2*(x*x+y*y)}
}

// Catches: the facing test command (player.face) must send the owner's client the view turn 25009 for its own body with a
// rotation that looks along the asked yaw and pitch (yaw 0 +Z, 90 +X, pitch up positive), set the mover's angles in the
// command's units, look at a point from the eyes, and refuse an aim with no direction and a dead hero.
func TestAFaceCommandTurnsTheOwnersViewToTheFacing(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	skip := len(a.boxes[p].sent)
	got, err := a.m.Face(p, gamehost.FaceAim{Yaw: 90, Pitch: 30})
	if err != nil {
		t.Fatal(err)
	}
	if got.YawUnits != 16384 || got.PitchUnits != -5461 || math.Abs(got.Yaw-90) > 0.01 || math.Abs(got.Pitch-30) > 0.01 {
		t.Fatalf("face 90 30: %+v", got)
	}
	if p.mover.Yaw != 16384 || p.mover.Pitch != -5461 {
		t.Fatalf("the mover looks %d, %d, want 16384, -5461", p.mover.Yaw, p.mover.Pitch)
	}
	turn, q := lastViewTurn(t, a, p, skip)
	if target, _ := turn["+0x88"].(jamcodec.Message); target["+0x0"] != uint64(p.body) {
		t.Fatalf("the turn is for %v, not the body %X", target, p.body)
	}
	f := forwardOf(q)
	want := [3]float64{math.Cos(math.Pi / 6), 0.5, 0}
	for k := range f {
		if math.Abs(f[k]-want[k]) > 1e-3 {
			t.Fatalf("the turn looks along %v, want %v", f, want)
		}
	}
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codec.Encode(messages.ViewTurnID, turn); err != nil {
		t.Fatalf("the turn does not encode: %v", err)
	}

	// level: the spawn's own turn (viewTurn), bit for bit
	if _, err := a.m.Face(p, gamehost.FaceAim{Yaw: -45}); err != nil {
		t.Fatal(err)
	}
	turn, _ = lastViewTurn(t, a, p, skip)
	level := viewTurn(p.body, p.mover.Yaw)
	if turn["+0x78"].(jamcodec.Message)["+0x4"] != level["+0x78"].(jamcodec.Message)["+0x4"] || p.mover.Pitch != 0 {
		t.Fatalf("a level facing turns %v, want the spawn turn %v", turn, level)
	}

	// at a point 10 m along -X and 10 m up from the eyes: yaw -90, pitch 45
	eye := p.mover.Position
	at := [3]float64{eye[0] - 10, eye[1] + p.mover.EyeHeight() + 10, eye[2]}
	got, err = a.m.Face(p, gamehost.FaceAim{At: &at})
	if err != nil || math.Abs(got.Yaw+90) > 0.01 || math.Abs(got.Pitch-45) > 0.01 {
		t.Fatalf("face at %v: %+v, %v; want yaw -90 pitch 45", at, got, err)
	}
	eyes := [3]float64{eye[0], eye[1] + p.mover.EyeHeight(), eye[2]}
	if _, err := a.m.Face(p, gamehost.FaceAim{At: &eyes}); !errors.Is(err, gamehost.ErrFacing) {
		t.Fatalf("face at the eyes: %v, want ErrFacing", err)
	}
	if _, err := a.m.Face(p, gamehost.FaceAim{Yaw: math.NaN()}); !errors.Is(err, gamehost.ErrFacing) {
		t.Fatalf("face NaN: %v, want ErrFacing", err)
	}
	if got, err := a.m.Face(p, gamehost.FaceAim{Pitch: -120}); err != nil || math.Abs(got.Pitch+89) > 0.01 {
		t.Fatalf("pitch -120: %+v, %v; want it held to -89", got, err)
	}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0); err != nil || !a.m.combat.IsDead(p) {
		t.Fatalf("kill me: %v", err)
	}
	if _, err := a.m.Face(p, gamehost.FaceAim{Yaw: 10}); !errors.Is(err, gamehost.ErrDead) {
		t.Fatalf("face the dead: %v, want ErrDead", err)
	}
}

// Catches: after a facing test command the match must read the owner's commands for it, and stop at the first that comes to
// the facing (the client took it) or after faceWatch commands (it kept its own).
func TestAFaceCommandWatchesTheOwnersCommandsForIt(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	if _, err := a.m.Face(p, gamehost.FaceAim{Yaw: 90, Pitch: -10}); err != nil {
		t.Fatal(err)
	}
	a.press(p, 0, 0, 3, 0, 0) // commands still looking where the view was
	if p.faceLeft != faceWatch-3 {
		t.Fatalf("%d commands left to read after 3 that look elsewhere, want %d", p.faceLeft, faceWatch-3)
	}
	a.press(p, 0, 0, 1, 16384+100, 1820) // within a degree of yaw 90, pitch 10 down
	if p.faceLeft != 0 {
		t.Fatalf("still reading %d commands after one at the facing", p.faceLeft)
	}
	if _, err := a.m.Face(p, gamehost.FaceAim{Yaw: 0}); err != nil {
		t.Fatal(err)
	}
	a.press(p, 0, 0, faceWatch+5, 20000, 0)
	if p.faceLeft != 0 {
		t.Fatalf("still reading %d commands after faceWatch that kept their own facing", p.faceLeft)
	}
}

// Catches: a teleport into open air must leave the hero falling to the ground the normal way, and a teleport over a map's
// invisible roof (clip geometry only characters meet, as Eichenwalde's slab at y 32..33) stands it on the roof and its log line
// says so; a walkable block of the map is no roof.
func TestATeleportFallsInOpenAirAndStandsOnAnInvisibleRoof(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	roof := blockTriangles(block{-100, 200, 32, 33, 50, 200}) // a clip slab over the far half of the stage
	var triangles []collision.Triangle9
	triangles = append(triangles, blockTriangles(stageFloor)...)
	floorCount := len(triangles)
	triangles = append(triangles, roof...)
	triangles = append(triangles, blockTriangles(block{-100, 200, 32, 33, -200, -50})...) // a walkable slab
	masks := make([]uint16, len(triangles))
	for i := range masks {
		masks[i] = collision.Kept
		if i >= floorCount && i < floorCount+len(roof) {
			masks[i] = collision.Mover | collision.OutOfWorld // 0x1a: the player clip
		}
	}
	library := stageLibraryOf(t, game, triangles, masks, make([]uint16, len(triangles)))
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library })
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroTracer)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	land := func(x, y, z float64) float64 {
		t.Helper()
		if err := a.m.Teleport(p, [3]float64{x, y, z}); err != nil {
			t.Fatal(err)
		}
		a.press(p, 0, 0, 150, 0, 0)
		return p.mover.Position[1]
	}
	if y := land(52, 25, 25); math.Abs(y-1) > 0.01 {
		t.Fatalf("a teleport to y 25 in open air stands at y %.3f, want the floor at 1", y)
	}
	if note := a.m.roofUnder([3]float64{52, 25, 25}); note != "" {
		t.Fatalf("open air reads as a roof: %q", note)
	}
	if y := land(52, 37, 100); math.Abs(y-33) > 0.01 {
		t.Fatalf("a teleport to y 37 over the clip slab stands at y %.3f, want its top at 33", y)
	}
	if note := a.m.roofUnder([3]float64{52, 37, 100}); !strings.Contains(note, "invisible roof (clip, mask 0x1a) at y 33.000") {
		t.Fatalf("over the clip slab the note is %q", note)
	}
	if note := a.m.roofUnder([3]float64{52, 37, -100}); note != "" {
		t.Fatalf("a walkable slab reads as a roof: %q", note)
	}
}
