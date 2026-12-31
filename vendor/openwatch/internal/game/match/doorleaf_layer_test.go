// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// A door's movement records carry the layer its StateAnim plays (alias and phase), so the client's rewind scope poses the leaf where
// it swings. CLIENT (s68, stock client, bonepos raw probe on, runs 20261108-042105 and -042949, Lijiang door 0x1D0E
// node 137): without a layer, every read under the rewind scope (/.; callers,
// <-, <-) found the leaf's pose row at identity (shut) for the whole swing and after it; with
// it (run 20261108-043733) those reads follow the swing and rest at the open pose.
func TestADoorsRecordsCarryItsAnimationLayer(t *testing.T) {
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
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library })
	blue, red := a.join(1, "blue", 0), a.join(2, "red", 1)
	for _, p := range []*Player{blue, red} {
		a.spawn(p)
		a.pick(p, Echo)
	}
	library.Wait()
	const leaf = 0x80000C45
	for i := 0; i < 62*3; i++ {
		a.skipIdle(blue, 1, stageSetup)
		a.step()
	}
	for _, b := range a.m.bodies {
		if b.Entity() != leaf {
			continue
		}
		// shut: the closing clip (alias 0x...15) played to its end; the bench's round does not open the door (the swing
		// test skips the same way), so the swing itself is the client run's
		if l := a.m.objectLayer(a.m.byID[leaf], b.runner); !l.Present || l.Alias != 0x15 || l.Phase != 1 {
			t.Fatalf("the shut door's layer is %+v, want the closing alias 0x15 at phase 1", l)
		}
		return
	}
	t.Fatal("no body of the leaf")
}

// A layer's phase is the share of the clip at the start of the server's frame (the s52 rule, leafLagOf at the tick a command came
// in): a clip played once holds 1 past its end, a looping one (the carts' 3 s loops: Gibraltar 0x26BB alias 0x138, King's Row
// 0x209A alias 1, m_looping) goes round instead of holding 1, and a state with no known length answers 1.
func TestALayersPhaseIsTheClipsShareAtTheStartOfTheFrame(t *testing.T) {
	t.Parallel()
	cases := []struct {
		elapsedMS, playMS int
		loop              bool
		want              float32
	}{
		{1015, 2000, false, 0.5},
		{10, 2000, false, 0},
		{2015, 2000, false, 1},
		{5000, 2000, false, 1},
		{3015, 3000, true, 0},
		{4515, 3000, true, 0.5},
		{500, 0, false, 1},
		{500, 0, true, 1},
	}
	for _, c := range cases {
		if got := layerPhase(c.elapsedMS, c.playMS, c.loop); math.Abs(float64(got-c.want)) > 1e-6 {
			t.Errorf("layerPhase(%d, %d, loop %v) = %.5f, want %.5f", c.elapsedMS, c.playMS, c.loop, got, c.want)
		}
	}
}
