// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/testutil"
)

// Snowball Deathmatch (mode 0x59, card 0x107 on Ecopoint 0x70D): Mei's snowball blaster (0xCD4, which 0x2250 n0 swaps in for
// 0x5E6) has one snowball (v53) and refills one per pile: holding reload within 1.7 m of a pile (def 0x1732, tag 0x352, filter
// kind bit 29: 0xCD4 n110) adds one (n135) and tells the pile to go (0x3F). The 35 spawners (def 0x1733, graph 0xCD5) make the
// piles: their point finder n3 registers no candidates and searches at m_position, their casts n23-n26 and n9 start at the
// finder's found points (an array), and the pile they make (n6) needs bit 29 to be found. Without any of the three no pile is
// made or found and the ammo never refills. The objects' casts need the bench's stage collision: a ledge under one spawner.
func TestSnowballDeathmatchPilesRefillTheAmmo(t *testing.T) {
	t.Parallel()
	const (
		ecopoint      = 0x080000000000070D
		snowballDM    = 0x0230000000000059
		card          = 0x107
		pileDef       = 0x0400000000001732
		blasterGraph  = 0xCD4
		ammoVar       = 53
		reloadButtons = btnReload
	)
	game, ok := testDeps(t).Maps.Find(ecopoint, snowballDM, "", false, []int{2})
	if !ok {
		if game, ok = testDeps(t).Maps.Find(ecopoint, snowballDM, "", false, []int{2}); !ok {
			t.Skip("no Snowball Deathmatch data")
		}
	}
	// the stage floor and, under the spawner at (-2.15, 7.16, -38.09), a ledge whose top its down cast n9 (5 m) reaches; the
	// map's own collision builds in the background, which a test does not wait for
	ledge := block{-5, 0, 6, 7, -41, -35}
	a := newBenchCard(t, game, card, serverOnly(func(d *Deps) { d.Collision = stageLibrary(t, game, ledge) }))
	// As live (2026-11-21 17:38:36, every pile "made at (0.00, 0.00, 0.00)" and gone "its life is over" in that ms): the server's
	// first tick is its clock since it started (server.firstTick), far past an entity's life in frames, while the match made its
	// set before it had a tick; and the map's collision is still loading when the objects first run, so the spawners' casts meet
	// nothing (the test deps' library never has a map: the loading one).
	a.tick = 1 << 22
	stage := a.m.deps.Collision
	a.m.deps.Collision = testDeps(t).Collision
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroMei)
	for range 5 {
		a.run(1)
		for _, e := range a.m.made.Entities() {
			if e.Definition == pileDef && e.Position == (expr.Vec3{}) {
				t.Fatalf("pile %08X made at the origin while the map loads: the spawner's ground cast met nothing", e.ID)
			}
		}
	}
	a.m.deps.Collision = stage // the map has loaded
	// the pile on the ledge (the other spawners' down casts meet nothing on the bench)
	onLedge := func() *entities.Entity {
		for _, e := range a.m.made.Entities() {
			if e.Definition == pileDef && !e.Gone() && math.Abs(e.Position.X+2.15) < 0.1 && math.Abs(e.Position.Z+38.09) < 0.1 {
				return e
			}
		}
		return nil
	}
	var pile *entities.Entity
	for sec := 0; sec < 90 && (pile == nil || p.bodyScript == nil); sec++ {
		a.run(1)
		if a.m.made != nil {
			pile = onLedge()
		}
	}
	if p.bodyScript == nil {
		t.Fatal("the player has no body after 90 s")
	}
	if pile == nil {
		t.Fatal("no snow pile was made on the ledge in 90 s")
	}
	// a pile lives while its spawner's CreateEntity n6 is on (n8 ends it when the pile goes), not an engine life: live
	// 2026-11-21 20:28:41 every pile "went: its life is over" 120 s after it was made and none came back
	made := pile
	a.run(entities.LifeSeconds + 5)
	if made.Gone() {
		t.Fatalf("the pile went after %.0f s with no one taking it (%s)", entities.LifeSeconds+5, "its life")
	}
	blaster := instanceOf(p, blasterGraph)
	if blaster == nil {
		t.Fatal("Mei's body runs no snowball blaster 0xCD4")
	}
	at := pile.Position
	stand := [3]float64{at.X + 1, at.Y, at.Z}
	a.onTick = func() { p.mover.Relocate(stand) }
	a.run(0.5)
	ammo := func() int { return expr.Int(blaster.FindVar(expr.InstanceScope, ammoVar, false).Value()) }
	blaster.Write(expr.VarRef{Scope: expr.InstanceScope, ID: ammoVar}, true, 0)
	a.hold(p, reloadButtons, 1.5)
	if got := ammo(); got != 1 {
		t.Fatalf("ammo %d after holding reload %.1f m from a pile, want 1", got, math.Hypot(stand[0]-at.X, stand[2]-at.Z))
	}
	if !pile.Gone() {
		t.Fatal("the pile the reload took is still there (0xCD6 takes 0x3F and destroys it)")
	}
	// n8 sees it gone, n7 waits v8418 (3 s), n3 finds the spot again and n6 makes a new one
	a.onTick = nil
	a.run(6)
	if again := onLedge(); again == nil || again == pile {
		t.Fatal("no new pile on the ledge 6 s after the reload took one (0xCD5 n8 -> n7 3 s -> n3 -> n6)")
	}
}

// On Ecopoint's own collision and navigation (local/collision/070D.col and .nav) four spawners (0x132, 0x22E, 0x231, 0x234) stand
// 0.04 m to 0.3 m under the ground: their 5 m ground cast 0xCD5 n9 from m_position met nothing, wrote no v431, and n6 made their
// piles at the origin (live 2026-11-21 20:26:41, 4 of 11 at 0,0,0). The finder takes the navigation's point nearest m_position
// (nodes.NavigationWorld), and a make at no place is refused (the graph retries), so every made pile stands on the floor.
func TestSnowballDeathmatchPilesStandOnEcopointsFloor(t *testing.T) {
	const (
		ecopoint   = 0x080000000000070D
		snowballDM = 0x0230000000000059
		pileDef    = 0x0400000000001732
	)
	game, ok := testDeps(t).Maps.Find(ecopoint, snowballDM, "", false, []int{2})
	if !ok {
		if game, ok = testDeps(t).Maps.Find(ecopoint, snowballDM, "", false, []int{2}); !ok {
			t.Skip("no Snowball Deathmatch data")
		}
	}
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	for _, name := range []string{"070D.col", "070D.nav"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Skip("no Ecopoint ", name, " in ", dir)
		}
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		gamedatatest.Graphs(t), quiet{})
	if err != nil {
		t.Fatal(err)
	}
	mode := game.ModeGUID
	library.WorldWhenReady(game.MapGUID, game.Name, &mode)
	library.Wait()
	for deadline := time.Now().Add(30 * time.Second); library.Navigation(game.MapGUID) == nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Ecopoint's navigation did not load in 30 s")
		}
	}
	a := newBenchCard(t, game, 0x107, serverOnly(func(d *Deps) { d.Collision = library }))
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroMei)
	a.run(30)
	under := map[uint32]bool{0x80000132: false, 0x8000022E: false, 0x80000231: false, 0x80000234: false}
	for _, e := range a.m.made.Entities() {
		if e.Definition != pileDef || e.Gone() {
			continue
		}
		if math.Abs(e.Position.X) < 0.01 && math.Abs(e.Position.Z) < 0.01 {
			t.Errorf("pile %08X of spawner %08X made at the origin", e.ID, e.Maker)
		}
		if _, ok := under[e.Maker]; ok {
			under[e.Maker] = true
		}
	}
	for spawner, made := range under {
		if !made {
			t.Errorf("spawner %08X, under the ground, made no pile in 30 s", spawner)
		}
	}
}
