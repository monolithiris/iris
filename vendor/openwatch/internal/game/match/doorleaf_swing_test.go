// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/testutil"
)

// A body that walks into a spawn door's leaf while the leaf swings open stays on the leaf's face: its capsule never overlaps the leaf's
// hull, though its feet (Mover.Position) sit up to the capsule's lift (0.5 m for Echo) below the face on a steep leaf. Playtest
// 20261107-1032 (Lijiang, door 0x1D0E entity 800008DD, its opening clip 0x0C80...11 played over the door's 2 s OpeningDuration):
// the server's rider place on the open leaf was 0.4..0.6 m into the hull by the feet, which is that lift, not a body inside the leaf.
// Nepal's spawn door is the same definition (its leaf on node 137); the user held forward into it with an 86 ms view delay
// (inputs, frame 29990) at 5.5 m/s, rising 3.2 m/s (frame 29988).
func TestABodyWalkingIntoASwingingDoorLeafRidesItsFace(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapNepal, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Nepal in the map list")
	}
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	if _, err := os.Stat(filepath.Join(dir, "04B7.col")); err != nil {
		t.Skip("no Nepal collision (04B7.col) in ", dir)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		gamedatatest.Graphs(t), quiet{})
	if err != nil {
		t.Fatal(err)
	}
	game.Placeables = enteredOf(t, game.MapGUID, game.ModeGUID)
	const seed = 2
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library; d.Settings.VoiceSeed = seed })
	blue, red := a.join(1, "blue", 0), a.join(2, "red", 1)
	for _, p := range []*Player{blue, red} {
		a.spawn(p)
		a.pick(p, Echo)
	}
	library.Wait()
	const leaf, node = 0x80000C45, 137
	angle := func() (float64, [3]float64, props.Quat, bool) {
		at, rotation, ok := a.m.carrierPose(leaf, node, false)
		if !ok {
			return 0, at, rotation, false
		}
		// the leaf's turn about its node's x, from the entity's frame
		_, entity, _ := a.m.carrierPose(leaf, 0, false)
		rel := mulQuat(props.Quat{-entity[0], -entity[1], -entity[2], entity[3]}, rotation)
		return 2 * math.Acos(math.Min(1, math.Abs(float64(rel[3])))) * 180 / math.Pi, at, rotation, true
	}
	for i := 0; i < 62*200 && modeStage(a) != stageRound; i++ {
		a.skipIdle(blue, 1, stageSetup)
		a.step()
	}
	m := blue.mover
	frame := blue.lastCommand.Frame
	opened := false
	for i := 0; i < 62*10; i++ {
		frame++
		blue.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
		a.step()
		if deg, _, _, ok := angle(); ok && deg >= 8 {
			opened = true
			break
		}
	}
	if !opened {
		t.Skip("the leaf did not start to swing")
	}
	deg, at, rotation, _ := angle()
	place := rotateVec(rotation, [3]float64{0, 0.9, 0.19 + 0.8})
	m.Relocate([3]float64{at[0] + place[0], at[1] + place[1], at[2] + place[2]})
	_, entity, _ := a.m.carrierPose(leaf, 0, false)
	m.Velocity = rotateVec(entity, [3]float64{0, 0, -5.5}) // the playtest's 5.5 m/s at the leaf, rising 3.2 m/s (frame 29988)
	m.Velocity[1] = 3.2
	// face the leaf (its entity's -z) and hold forward with the playtest's view delay (86 ms), as the user did (inputs, frame 29990)
	toward := rotateVec(entity, [3]float64{0, 0, -1})
	yaw := int(math.Round(math.Atan2(toward[0], toward[2]) / (2 * math.Pi) * 65536))
	yaw = int(int16(yaw))
	t.Logf("leaf at %.1f degrees; body put 0.8 m off its +z face at %v", deg, m.Position)
	rode := false
	for i := 0; i < 90; i++ {
		frame++
		blue.TakeCommands([]commands.Command{{Frame: frame, Forward: 127, Yaw: yaw, Extra: 86, Subframe: commands.NoSubframe}})
		a.step()
		c := m.Capsule()
		if !contacts.CapsuleFree(m.World().Engine(), c.A, c.B, c.Radius, collision.Mover) {
			deg, _, _, _ := angle()
			t.Errorf("tick %d: leaf at %.1f degrees, the body's capsule overlaps the map or the leaf (feet %v, parent %X)", i, deg, m.Position, m.Parent())
		}
		if m.Parent() == leaf {
			rode = true
		}
	}
	if !rode {
		t.Errorf("the body never stood on the leaf (feet %v)", m.Position)
	}
}
