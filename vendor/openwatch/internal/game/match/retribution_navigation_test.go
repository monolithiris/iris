// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

func TestRetributionWalkingStartCanLeaveItsNavCell(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("opt-in original collision and navigation")
	}
	t.Setenv("OW_CLIENT_EXE", os.Getenv("OPENWATCH_TEST_GAME"))
	lib := gameModels(t)
	game, _ := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	w := lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	f := floor{w: w, nav: lib.NavigationNow(game.MapGUID), radius: .3, category: collision.Team0}
	from := [3]float64{-13.6982421875, .4970703125, -64.322265625}
	if way, ok := f.Way(from, [3]float64{4, -.25, -66}); !ok || len(way) == 0 {
		t.Fatal("a valid walking position has no navigation connection")
	}
}

func TestRetributionNavigationRejectsTheBalconyRail(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("opt-in original collision and navigation")
	}
	t.Setenv("OW_CLIENT_EXE", os.Getenv("OPENWATCH_TEST_GAME"))
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the original Story map is unavailable")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	w := lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	f := floor{w: w, nav: lib.NavigationNow(game.MapGUID), radius: 0.3, category: collision.Team0}
	from, to := [3]float32{-99.213867, 5.75, -89.800781}, [3]float32{-98.625, 2.103121, -91.875}
	clear := f.pathGeometry()
	if clear(from, to) {
		t.Fatal("a direct path through the balcony rail is blocked in the mover")
	}
	way, ok := f.Way([3]float64{-99.213867, 5.75, -89.800781}, [3]float64{4, -0.25, -66})
	if !ok || len(way) < 2 || !clear(from, f32x3(way[0])) {
		t.Fatalf("no clear approach to the balcony exit: %v", way)
	}
}

func TestRetributionBridgeApproachReachesTheWestQuay(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("opt-in original collision and navigation")
	}
	t.Setenv("OW_CLIENT_EXE", os.Getenv("OPENWATCH_TEST_GAME"))
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the original Story map is unavailable")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	w := lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	f := floor{w: w, nav: lib.NavigationNow(game.MapGUID), radius: 0.5, category: collision.Team0}
	from := [3]float64{1.407, -0.249, -62.926}
	to := [3]float64{7, -0.4, -70}
	way, ok := f.Way(from, to)
	if !ok || len(way) == 0 || distance3(way[len(way)-1], to) > 0.3 {
		t.Fatalf("bridge approach ended short of the quay at %v: %v", to, way)
	}
}

func TestRetributionNavigationLeavesTheQuaySlope(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("opt-in original collision and navigation")
	}
	t.Setenv("OW_CLIENT_EXE", os.Getenv("OPENWATCH_TEST_GAME"))
	lib := gameModels(t)
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the original Story map is unavailable")
	}
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	f := floor{w: lib.WorldWhenReady(game.MapGUID, game.Name, &mode), nav: lib.NavigationNow(game.MapGUID), radius: 0.5, category: collision.Team0}
	from := [3]float64{-17.4404296875, -1.240234375, -63.6796875}
	to := [3]float64{4, -0.25, -66}
	if way, ok := f.Way(from, to); !ok || len(way) == 0 {
		t.Fatal("navigation cannot leave the sloped edge the mover reached")
	}
}
