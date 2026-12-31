// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/gamehost"
	"openwatch/internal/testutil"
)

// Earthshatter's floor effect is drawn by the client from the wave's band and front, so the frames must carry
// them: an enemy's client reads a list that reaches ahead of Reinhardt and a front that runs out to the wave's 20 m.
func TestEarthshatterFramesCarryTheBand(t *testing.T) {
	t.Parallel()
	t.Run("no map", func(t *testing.T) { t.Parallel(); earthshatterBand(t, false) })
	// The band's start is #431 (his feet), not the search's sight origin 2 m over them: from there it left the floor at once
	// and the client drew nothing (MEASURED, run 20261103-011625-nt_reinsom2: no instance on the flat).
	t.Run("over a floor", func(t *testing.T) { t.Parallel(); earthshatterBand(t, true) })
}

func earthshatterBand(t *testing.T, floor bool) {
	const wave = 0xBE
	sizes := [2]int{2, 1}
	hero := heroNamed(t, "Reinhardt")
	s := newSceneTuned(t, sizes, func(d *Deps) {
		if floor {
			d.Collision = floorLibrary(t, practice(sizes))
		}
	},
		sceneHero{"Alpha", hero, 0}, sceneHero{"Charlie", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, ally, foe := s.order[0], s.order[1], s.order[2]
	s.acked = map[*Player]int{}
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{5, 0, 20})
	s.placeFrom(ally, a, [3]float64{-5, 0, 20})
	idle := []actor{{ally, steady(input{})}, {foe, steady(input{})}}
	s.drive(0.5, append([]actor{{a, steady(input{yaw: -16384})}}, idle...)...)
	feet := a.mover.Position[1]
	view := newRemoteView(t, s.a, foe, a.body, hero)
	s.a.onTick = func() { view.take(s.a.tick) }
	var fronts []float64
	var items []codecs.Fields
	view.frame = func(tick int, f *decode.Frame) {
		for _, inst := range f.Instances {
			if inst.Graph != wave {
				continue
			}
			for _, st := range inst.States {
				list, ok := st.Payload["items"].([]codecs.Fields)
				if !ok || len(list) == 0 {
					continue
				}
				items = list
				if front, ok := st.Payload["f"].(float64); ok {
					fronts = append(fronts, front)
				}
			}
		}
	}
	drive := func(ticks, buttons int) {
		for range ticks {
			s.drive(0.016, append([]actor{{a, steady(input{held: true, buttons: buttons, yaw: -16384})}}, idle...)...)
		}
	}
	drive(3, btnUltimate)
	drive(200, 0)
	if len(fronts) < 3 || len(items) == 0 {
		t.Fatalf("the enemy's frames carried the band %d times, last list %v", len(fronts), items)
	}
	last := fronts[len(fronts)-1]
	if last < 12 || last > 20.001 {
		t.Fatalf("the front ran to %v, want it well on its way to 20: %v", last, fronts)
	}
	for i := 1; i < len(fronts); i++ {
		if fronts[i] < fronts[i-1] {
			t.Fatalf("the front went back: %v", fronts)
		}
	}
	// He faces -x, yaw -16384: the client draws at origin + front * (sin a, 0, cos a).
	if at := int16(uint16(items[0]["a"].(int))); len(items) != 1 || at < -16390 || at > -16378 {
		t.Fatalf("the band is along %d (%d items), want his yaw -16384", at, len(items))
	}
	h := math.Float32frombits(uint32(items[0]["c"].(int)))
	if want := feet + 0.5; floor && math.Abs(float64(h)-want) > 0.02 {
		t.Fatalf("the band is at height %v, want %v: 0.5 over the floor (his feet %v)", h, want, feet)
	}
	t.Logf("fronts %d, last %v, items %v, height %v", len(fronts), last, items, h)
}

// Catches: Earthshatter on a real map missing a foe who stands below Reinhardt. The wave's search centre is its sight origin
// (m_lineOfSightOverrideStartPos, 2 m over his feet), and the band test took its heights from that centre instead of the
// band's own origin m_posOffset (#431, his feet): the window's floor sat 2 m too high, so a foe more than 0.75 m below him was
// "out of the wave's band" on every tick. Live (Ilios Control street) a Roadhog 8-9 m ahead on lower cobbles got no knock
// and Storm, Earth and Fire never fired. Here, on Ilios's own collision, the foe stands 9 m ahead one street step (0.87 m)
// down; a level foe is the control. The knock-down graph 0x224E on the foe is the wave's hit.
func TestEarthshatterKnocksAFoeDownAStreetStep(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios Control data")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	for _, c := range []struct {
		name      string
		rein, foe [3]float64 // he faces -z (yaw -32768)
	}{
		{"one step down", [3]float64{-148, -1.5, -86}, [3]float64{-148, -2.5, -95}},
		{"level", [3]float64{-148, -2.5, -88}, [3]float64{-148, -2.5, -96}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newBenchCard(t, game, 0, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
			s := &scene{t: t, a: a, frames: map[*Player]uint32{}}
			s.order = []*Player{a.join(1, "Alpha", 0), a.join(2, "Bravo", 1)}
			for _, p := range s.order {
				a.spawn(p)
			}
			a.pick(s.order[0], heroNamed(t, "Reinhardt"))
			a.pick(s.order[1], tankHero)
			rein, foe := s.order[0], s.order[1]
			for waited := 0.0; a.m.stage() < 3; waited += 0.5 { // past the setup, whose end sends everyone back to the rooms
				if waited > 250 {
					t.Fatalf("the mode graph is at stage %d %v s in", a.m.stage(), waited)
				}
				a.run(0.5)
			}
			a.run(1)
			s.acked = map[*Player]int{}
			if _, err := a.m.FillUltimate(rein, 1); err != nil {
				t.Fatal(err)
			}
			for _, place := range []struct {
				p  *Player
				at [3]float64
			}{{rein, c.rein}, {foe, c.foe}} {
				if err := a.m.Teleport(place.p, place.at); err != nil {
					t.Fatal(err)
				}
			}
			idle := actor{foe, steady(input{})}
			s.drive(1, actor{rein, steady(input{yaw: -32768})}, idle)
			drop := rein.mover.Position[1] - foe.mover.Position[1]
			for i := range 120 {
				b := 0
				if i < 3 {
					b = btnUltimate
				}
				s.drive(0.016, actor{rein, steady(input{held: true, buttons: b, yaw: -32768})}, idle)
				for _, inst := range foe.bodyScript.Comp.Instances() {
					if inst.Graph.Index == 0x224E {
						t.Logf("knocked down %d ticks after the slam, %.2f m below him", i, drop)
						return
					}
				}
			}
			t.Fatalf("Reinhardt at %v, the foe at %v (%.2f m below): Earthshatter knocked nothing down", rein.mover.Position, foe.mover.Position, drop)
		})
	}
}

// realMapLibrary is the collision of a real map from the collision cache (OW_COLLISION_CACHE, else local/collision), loaded
// with its navigation; the test is skipped when the cache has no file for the map.
func realMapLibrary(t *testing.T, mapGUID uint64, name string, mode uint64) *collision.Library {
	t.Helper()
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	stem := fmt.Sprintf("%04X", mapGUID&0xFFFF)
	for _, ext := range []string{".col", ".nav"} {
		if _, err := os.Stat(filepath.Join(dir, stem+ext)); err != nil {
			t.Skip("no ", stem, ext, " in ", dir)
		}
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		gamedatatest.Graphs(t), quiet{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{library.CachePath(mapGUID), library.NavigationPath(mapGUID)} {
		if _, err := os.Stat(path); err != nil {
			t.Skip("missing map data: ", path)
		}
	}
	library.WorldWhenReady(mapGUID, name, &mode)
	library.Wait()
	for deadline := time.Now().Add(30 * time.Second); library.Navigation(mapGUID) == nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the navigation of %s did not load in 30 s", name)
		}
	}
	return library
}

// Storm, Earth and Fire (0xBE n71, criterion 1C3F) counts only a victim of the wave itself. The wave's targets (#375, held
// for #215 + 0.1 = 2.6 s in #7581 by n86) leave out whoever the point-blank catch took (n114: 1.75 m around the spot 3 m ahead
// of the feet, #1188, its list #468 kept out by the wave's filter); that one is knocked down too (n116 plays 0x224E on #468)
// but n85 and n87 never find him in #7581. The live street of 2026-11-22 (Eichenwalde, Reinhardt at 14, -72 facing +x,
// Roadhogs 3 to 4 m ahead): every try was point-blank. Here a Roadhog 5.2 m ahead is the catch's and the sequence meets
// nothing; at 5.7 m he is the wave's and the same Fire Strike (E at 0.9 s, its 0x776 hit fills #7300 through n79) and Charge
// (0.48 s after E, held 0.8 s; its pin's 0x60E fills #7321 through n87) meet the criterion before the window ends.
func TestStormEarthAndFireCountsTheWavesVictimNotThePointBlankOne(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	library := realMapLibrary(t, game.MapGUID, game.Name, game.ModeGUID)
	for _, c := range []struct {
		hogX float64
		want bool
	}{{19.3, false}, {19.8, true}} {
		a := newBenchCard(t, game, 0x6D, serverOnly(func(d *Deps) { d.Collision = library; d.Bots = &bots.Table{} }))
		p := a.join(1, "Alpha", 0)
		a.spawn(p)
		a.pick(p, heroNamed(t, "Reinhardt"))
		for waited := 0.0; a.m.stage() < 3; waited += 0.5 {
			if waited > 250 {
				t.Fatalf("stage %d after %.0f s", a.m.stage(), waited)
			}
			a.run(0.5)
		}
		a.run(1)
		if err := a.m.Teleport(p, [3]float64{14, 6.2, -72}); err != nil {
			t.Fatal(err)
		}
		a.play(p, 0, 0.5)
		info, err := a.m.SpawnBot(p, guidname.HeroRoadhog, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
			Place: &gamehost.BotPlace{At: &[3]float64{c.hogX, 6.2, -72}}})
		if err != nil {
			t.Fatal(err)
		}
		var hog *Player
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				hog = b
			}
		}
		for i := 0; i < 600 && !allBodied([]*Player{hog}); i++ {
			a.step()
		}
		a.play(p, 0, 1)
		if _, err := a.m.FillUltimate(p, 1); err != nil {
			t.Fatal(err)
		}
		a.m.TakeProgress()
		frame := p.lastCommand.Frame
		for i := 0; i <= 260; i++ {
			buttons := 0
			switch {
			case i < 3:
				buttons = btnUltimate
			case i >= 56 && i < 59:
				buttons = btnAbility2
			case i >= 86 && i < 136:
				buttons = btnShift
			}
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Yaw: 16384, Subframe: commands.NoSubframe}})
			a.run(0.016)
		}
		met := false
		for _, pr := range a.m.TakeProgress() {
			for _, id := range pr.Criteria {
				met = met || id == stormEarthFireCriterion
			}
		}
		if met != c.want {
			t.Errorf("Roadhog %.1f m ahead (at x %.1f): Storm, Earth and Fire met %v, want %v (the point-blank catch's victim is never the wave's)",
				hog.mover.Position[0]-p.mover.Position[0], hog.mover.Position[0], met, c.want)
		}
	}
}
