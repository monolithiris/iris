// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: Lucio's Sound Barrier (graph 0x73A: TrackTargets n16/n47, allies, radius #422; Aura n0 on #375) gave its 750
// shields to the player and the first ally bot but not to the second (live ex1 2026-10-31, client healthsync: Roadhog
// A0006401 950->1350, Soldier: 76 A0006501 no shields). Asserts: every ally in range, the player and both bots placed as the
// ex1 row places them (3 m ahead, 2 m left and right), holds 750 more a second after the ultimate.
func TestSoundBarrierReachesEveryAllyBot(t *testing.T) {
	t.Parallel()
	const lucio, roadhog, soldier uint64 = guidname.HeroLucio, guidname.HeroRoadhog, guidname.HeroSoldier76
	expanse, ok := testDeps(t).Maps.Find(guidname.MapWorkshopExpanse, guidname.ModeSkirmish, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Workshop Expanse Skirmish in the map list")
	}
	s := &scene{t: t, a: newBenchWith(t, expanse, func(d *Deps) { d.Bots = &bots.Table{} }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	view := viewOf(t, s.a, p)
	s.a.spawn(p)
	s.a.pick(p, lucio)
	drive := ackedDrive(s, p)
	drive(1, nil)
	for i := 0; i < 120; i++ { // the ex1 row's walk
		drive(0.016, &input{forward: 1})
	}
	var allies []*Player
	for _, b := range []struct {
		hero  uint64
		right float64
	}{{roadhog, -2}, {soldier, 2}} {
		info, err := s.a.m.SpawnBot(p, b.hero, gamehost.BotOptions{Team: gamehost.BotSelf, Passive: true, Place: &gamehost.BotPlace{Ahead: 3, Right: b.right}})
		if err != nil {
			t.Fatalf("bot %X: %v", b.hero, err)
		}
		for _, h := range s.a.m.heroBots() {
			if h.entity == info.Entity {
				allies = append(allies, h)
			}
		}
	}
	drive(1, nil)
	before := map[*Player]float64{p: healthNow(s.a, p)}
	for _, b := range allies {
		before[b] = healthNow(s.a, b)
	}
	if _, err := s.a.m.FillUltimate(p, 1); err != nil {
		t.Fatal(err)
	}
	drive(0.2, nil)
	for i := 0; i < 94; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		drive(0.016, &in)
	}
	defer func() {
		for i := 0; i < 400; i++ {
			drive(0.016, nil)
			if i%31 == 0 {
				line := ""
				for _, who := range append([]*Player{p}, allies...) {
					line += fmt.Sprintf(" %s=%.0f", who.name, healthNow(s.a, who))
				}
				t.Logf("t+%.1f:%s auras=%d", float64(i)*0.016, line, len(p.bodyScript.Comp.Auras()))
			}
		}
	}()
	for who, was := range before {
		now := healthNow(s.a, who)
		seen, _, known := view.Health(who.body)
		t.Logf("%s %08X (team %d) at %.1f,%.1f,%.1f: %.0f -> %.0f (the client: %.0f known %v)", who.name, who.body, who.team, who.mover.Position[0], who.mover.Position[1], who.mover.Position[2], was, now, seen, known)
		if now < was+600 {
			t.Errorf("%s %08X: %.0f -> %.0f, want the Sound Barrier's shields (+750, decaying)", who.name, who.body, was, now)
		}
	}
}
