// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
)

// The Sniper's relocation search on Retribution's own navigation and collision (DATA: her 0x142C n39, angle 45, range 35, vertical
// bias 2.5, kill volumes and markup checked; of her sphere constraints the two whose centres a bench can give: out of 5 m of her
// own place, within 40 m of her target 10 m up): from the high sniper spots (encounter group 0x31FB), looking at each other one
// within the range, the ledge finder finds a ledge
// for her: its hang point, ledge point and attach point all within the range. Before FindGrapple was modelled nothing searched.
func TestARetributionSnipersSearchFindsALedgeToGrappleTo(t *testing.T) {
	lib := gameModels(t)
	game, _ := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	lib.NavigationNow(game.MapGUID)
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.runToPlay()
	if a.m.baseWorld() == nil || a.m.navigation() == nil {
		t.Skip("the map's collision or navigation did not load")
	}
	a.live(0.5, p)
	world := p.bodyScript.World
	if world.Nav == nil {
		t.Fatal("the player's body script has no navigation")
	}
	var spots [][3]float64
	for _, pt := range a.m.deps.Encounter.Points {
		for _, s := range pt.Spots {
			if s.Group == archives.SniperSpot && s.At[1] >= 2 {
				spots = append(spots, s.At)
			}
		}
	}
	searched, found := 0, 0
	for _, from := range spots {
		eye := expr.Vec3{X: from[0], Y: from[1] + 1.6, Z: from[2]}
		for _, to := range spots {
			d := math.Sqrt(sq(to[0]-from[0]) + sq(to[1]-from[1]) + sq(to[2]-from[2]))
			if d < 4 || d > 35 {
				continue
			}
			dir := expr.Vec3{X: (to[0] - from[0]) / d, Y: (to[1] - from[1]) / d, Z: (to[2] - from[2]) / d}
			target := p.feet()
			q := nodes.GrappleQuery{From: eye, Dir: dir, Range: 35, Angle: float64(float32(45) * 0.017453292), Bias: 2.5,
				KillVolumes: true, Markup: true, Spheres: []nodes.GrappleSphere{
					{Center: expr.Vec3{X: from[0], Y: from[1], Z: from[2]}, Radius: 5},
					{Center: expr.Vec3{X: target[0], Y: target[1] + 10, Z: target[2]}, Radius: 40, Inside: true},
				}}
			searched++
			r, ok := world.FindGrapple(q)
			if !ok {
				continue
			}
			found++
			for _, v := range []expr.Vec3{r.Hang, r.Ledge, r.Attach} {
				if math.Sqrt(sq(v.X-eye.X)+sq(v.Y-eye.Y)+sq(v.Z-eye.Z)) > 35*1.33+2 {
					t.Errorf("from %v the search gave %+v, beyond its range", from, r)
				}
			}
		}
	}
	t.Logf("%d of %d searches between the sniper spots found a ledge", found, searched)
	if searched == 0 {
		t.Fatal("no two sniper spots within 35 m")
	}
	if found == 0 {
		t.Fatal("no search between the sniper spots found a ledge")
	}
}
