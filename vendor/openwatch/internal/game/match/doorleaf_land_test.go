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
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// PR #110 ("open plane doors on maps like Nepal cause characters to freak out when walking over them"), live run 20261103-083550
// frames 5243..5294: walking out of the first spawn room (team 0's door 0x1D0E, entity 0x80000C45) the hero drops 22 ticks off the
// floor's edge onto the leaf folded down as a ramp (its mesh on node 137, turned by the opening clip). The server landed at once,
// 0.35 m above the leaf (its place in the leaf's frame went from z 0.05 to 0.40 in the landing tick), and walked down floating 0.3 to
// 0.7 m over the surface the same walk takes up the leaf (frames 5554..5630, where both sides agree); the client, put in each of those
// states, met no ground under its feet and fell (flag 0x8, air ticks 0, vel.y -0.28) for 47 ticks. The float came from the ground
// probe's disc: it met the leaf's mesh uphill of the feet and the plane through that hit was tilted the wrong way, its normal taken in
// the door entity's frame (yawed 180 degrees here) where the client's face test keeps it in the frame of the collision body
// the mesh belongs to, the node's posed frame. Nepal Control, seeded so that the first round is played from that spawn room.
func TestWalkingOffOntoAnOpenDoorLeafLandsOnItsSurface(t *testing.T) {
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
	const seed = 2 // the first round from the spawn room of the live run (VoiceSeed draws the round's place)
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library; d.Settings.VoiceSeed = seed })
	blue, red := a.join(1, "blue", 0), a.join(2, "red", 1)
	for _, p := range []*Player{blue, red} {
		a.spawn(p)
		a.pick(p, Echo)
	}
	for i := 0; i < 62*200 && modeStage(a) != stageRound; i++ {
		a.skipIdle(blue, 1, stageSetup)
		a.step()
	}
	library.Wait() // the map's collision loads in the background (WorldWhenReady): on a busy machine the leaf has no floor yet
	a.run(2)
	m := blue.mover
	if math.Abs(m.Position[1]-18) > 6 || math.Abs(m.Position[0]+40) > 10 {
		t.Skipf("the round is not played from the live run's spawn room (spawned at %v)", m.Position)
	}
	const leaf = 0x80000C45
	m.Relocate([3]float64{-41.56, 18.4, -91.64}) // the live run's lane, 6 m back from the floor's edge
	frame := blue.lastCommand.Frame
	landed, worst := false, 0.0
	for i := 0; i < 140 && m.Position[2] < -79.6; i++ {
		frame++
		blue.TakeCommands([]commands.Command{{Frame: frame, Forward: 127, Subframe: commands.NoSubframe}})
		a.step()
		if m.Airborne() || m.Position[2] < -85 {
			continue
		}
		under, found := m.World().Ground(m.Position[0], m.Position[2], m.Position[1]+2, m.Position[1]-2, collision.Mover)
		if !found || under.Owner != leaf {
			continue
		}
		landed = true
		above := m.Position[1] - under.Y
		worst = math.Max(worst, math.Abs(above))
		if math.Abs(above) > 0.05 {
			t.Errorf("frame %d: on the leaf, grounded, %.3f m above its surface (feet %.4f, surface %.4f, parent %X)", frame, above, m.Position[1], under.Y, m.Parent())
		}
	}
	if !landed {
		t.Fatalf("never stood on the leaf %X (at %v)", leaf, m.Position)
	}
	t.Logf("worst height over the leaf %.3f m", worst)
}
