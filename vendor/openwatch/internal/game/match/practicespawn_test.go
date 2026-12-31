// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/world"
)

// Catches the Practice Range stuck-at-spawn report (sp2): where the Practice Range's first body comes, whether it walks off its point with the map's real collision, and which
// of its states reach the owner (correction always, as the live server runs).
func TestPracticeRangeFirstBodyComesAtItsRoomPointAndItsOwnerGetsItsWalk(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	blob, err := os.ReadFile(filepath.Join(os.Getenv("SP2_COLDIR"), "0688.col"))
	if err != nil {
		t.Skip("no Practice Range collision cache: ", err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "0688.col"), blob, 0o644)
	library := libraryBeside(t, dir, false, gamedatatest.Graphs(t))
	mode := game.ModeGUID
	if library.WorldFor(game.MapGUID, game.Name, false, &mode) == nil {
		t.Fatal("no world")
	}
	body := bodyscript.NewSettings(func(name string) string {
		if name == bodyscript.EnvCorrection {
			return "always"
		}
		return ""
	})
	var guids []uint64
	for _, name := range []string{"Soldier: 76", "Widowmaker", "Reinhardt", "Tracer"} {
		for _, h := range deps.Spawnable.All() {
			if h.Name == name {
				guids = append(guids, h.GUID)
			}
		}
	}
	for _, hero := range guids {
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) {
			d.Bots, d.Collision = &bots.Table{}, library
			d.Settings.Corrector = correction.New(body)
		}), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		s.a.spawn(p)
		t.Logf("after spawn: mover %v spawn %v controller %v", p.mover.Position, p.spawn, p.controller != nil)
		s.a.pick(p, hero)
		drive := ackedDrive(s, p)
		drive(0.5, nil)
		box := s.a.boxes[p]
		mark := len(box.entities)
		t.Logf("hero %X body %v %08X at %v tick %d", hero, p.hasBody, p.body, p.mover.Position, s.a.tick)
		var got []*world.EntityUpdate
		for i := 0; i < 94; i++ {
			drive(0.016, &input{forward: 127, yaw: 32768})
			got = append(got, s.a.m.RemoteMovements(p)...)
		}
		_ = mark
		t.Logf("  createArrived %v correcting %v", correctionPlayer{p}.CreateArrived(), s.a.m.deps.Settings.Corrector.Correcting(correctionPlayer{p}))
		if tag, ok := s.a.m.modePlay.mode.SpawnTag(p.team); ok {
			found := false
			for _, pt := range s.a.m.modePlay.pointList {
				for _, tg := range pt.Tags {
					if tg == tag && [3]float64{pt.Position.X, pt.Position.Y, pt.Position.Z} == p.spawn.position {
						found = true
					}
				}
			}
			if !found {
				t.Errorf("hero %X: the body's spawn %v is no point of the mode's spawn tag %X", hero, p.spawn.position, tag)
			}
		}
		records, first, last := 0, "", ""
		for _, u := range got {
			if u.Entity == p.body && u.Movement != nil {
				records++
				f := -1
				if u.Movement.Frame != nil {
					f = *u.Movement.Frame
				}
				str := fmt.Sprintf("%.2f frame %d", u.Movement.Position, f)
				if first == "" {
					first = str
				}
				last = str
			}
			if u.Entity == p.body && u.Op == world.OpCreate {
				t.Logf("  a create of the body after the mark")
			}
		}
		if records < 90 || p.mover.Position[2] > 40 {
			t.Errorf("hero %X: %d owner records, mover at %v after 1.5 s of walking", hero, records, p.mover.Position)
		}
		t.Logf("  after 1.5 s: mover %v; %d owner records, first %s last %s; tick %d", p.mover.Position, records, first, last, s.a.tick)
	}
}
