// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
)

func TestReelsKeepBoardAndFireFromTheRecordedTick(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil,
		sceneHero{"Owner", guidname.HeroSoldier76, 0}, sceneHero{"Viewer", guidname.HeroZarya, 1})
	p, viewer := s.order[0], s.order[1]
	m := s.a.m
	p.stats.Event(stats.EventElimination, 1)
	p.fire.Add(100)
	m.sendBoard(p, m.now+10)
	boardTick := m.tick
	liveBoard := lastHUDUpdate(t, s.a.boxes[p], p.entity)

	s.a.run(.032)
	p.fire.Add(p.fire.Threshold())
	score := p.fire.Score()
	m.sendFire(p, m.now+10)
	shown := viewer.shown[p.entity]
	if shown == nil || shown.possession == nil {
		t.Fatal("viewer has no possession for the owner")
	}
	m.showFire(viewer, p, shown)
	fireTick := m.tick
	liveFire := lastHUDUpdate(t, s.a.boxes[p], p.entity)
	liveRemote := lastHUDUpdate(t, s.a.boxes[viewer], p.entity)

	p.stats.Event(stats.EventElimination, 2)
	p.fire.Reset()
	if fields := hudUpdate(t, liveBoard); fields[stats.MedalValue] != float32(3) || fields[onfire.Score] != float32(0) {
		t.Errorf("live board retry: %v", fields)
	}
	if fields := hudUpdate(t, liveFire); fields[onfire.Score] != float32(0) || fields[onfire.OnFire] != uint64(0) {
		t.Errorf("live fire retry: %v", fields)
	}
	if fields := hudUpdate(t, liveRemote); fields[onfire.OnFire] != uint64(0) || len(fields) != 1 {
		t.Errorf("live remote fire retry: %v", fields)
	}
	if fields := replayHUD(t, m, p, p.entity, boardTick); fields[stats.MedalValue] != float32(1) || fields[onfire.Score] != float32(100) {
		t.Errorf("board at recorded tick %d: eliminations %v, fire %v", boardTick, fields[stats.MedalValue], fields[onfire.Score])
	}
	if fields := replayHUD(t, m, p, p.entity, fireTick); fields[onfire.Score] != score || fields[onfire.OnFire] != uint64(1) {
		t.Errorf("owner fire at recorded tick %d: score %v, on fire %v", fireTick, fields[onfire.Score], fields[onfire.OnFire])
	}
	if fields := replayHUD(t, m, viewer, p.entity, fireTick); fields[onfire.OnFire] != uint64(1) || len(fields) != 1 {
		t.Errorf("remote fire at recorded tick %d: %v", fireTick, fields)
	}
}

func lastHUDUpdate(t *testing.T, box *testBox, entity uint32) *world.EntityUpdate {
	t.Helper()
	for i := len(box.entities) - 1; i >= 0; i-- {
		u := box.entities[i]
		if u.Entity == entity && u.Op == world.OpUpdate && len(hudUpdate(t, u)) > 0 {
			return u
		}
	}
	t.Fatal("no HUD update")
	return nil
}

func hudUpdate(t *testing.T, u *world.EntityUpdate) map[int]any {
	t.Helper()
	r, err := u.Build(0)
	if err != nil {
		t.Fatal(err)
	}
	data, err := r.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	components, err := servertest.ReadUpdate(data)
	if err != nil {
		t.Fatal(err)
	}
	return components[onfire.GMPStats]
}

func replayHUD(t *testing.T, m *Match, viewer *Player, entity uint32, tick int) map[int]any {
	t.Helper()
	data, err := reel.Write(reel.World{}, m.reels.Cut(viewer.reelKey(), tick, tick, nil))
	if err != nil {
		t.Fatal(err)
	}
	file, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[int]any{}
	for _, record := range file.Frames[0].Records {
		if record.Entity == entity {
			maps.Copy(fields, record.Update[onfire.GMPStats])
		}
	}
	return fields
}
