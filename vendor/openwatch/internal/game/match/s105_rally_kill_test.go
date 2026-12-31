// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/script/nodes"
)

// failLog fails the test on any statescript that failed (a recovered panic: "<name>'s body statescript failed", "... when it was
// told something", a controller's), the warning the match logs for the hero-logic crash.
type failLog struct {
	t  testing.TB
	mu sync.Mutex
}

func (l *failLog) Infof(format string, args ...any) { benchLog(format, args...) }
func (l *failLog) Warnf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	benchLog("%s", msg)
	if strings.Contains(msg, "statescript failed") || strings.Contains(msg, "statescript of entity") {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.t.Errorf("%s", msg)
	}
}

// s105Rally is a Practice Range scene on a floor: Brigitte (team 0) with her Rally on (graph 0x12C1 armour on her and on the
// ally 1.5 m beside her), an enemy of enemyHero 2 m ahead and an ally of allyHero; then act, then after seconds of play. It
// answers the scene and the armour Brigitte held before act.
func s105Rally(t *testing.T, enemyHero, allyHero uint64, after float64, act func(s *scene, brig, foe, ally *Player)) (*scene, float64) {
	t.Helper()
	log := &failLog{t: t}
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Log = log; d.Collision = modelFloorLibrary(t, practice([2]int{2, 1})) },
		sceneHero{"Brig", heroNamed(t, "Brigitte"), 0}, sceneHero{"Foe", enemyHero, 1}, sceneHero{"Ally", allyHero, 0})
	brig, foe, ally := s.order[0], s.order[1], s.order[2]
	s.acked = map[*Player]int{} // each client acknowledges what it is sent (D.Va's mech needs it)
	idle := func(sec float64) {
		s.drive(sec, actor{brig, steady(input{})}, actor{foe, steady(input{})}, actor{ally, steady(input{})})
	}
	idle(1)
	leaveServedRoom(t, s.a, brig)
	at := brig.mover.Position
	if err := s.a.m.Teleport(foe, [3]float64{at[0], at[1], at[2] + 2}); err != nil {
		t.Fatal(err)
	}
	if err := s.a.m.Teleport(ally, [3]float64{at[0] + 1.5, at[1], at[2]}); err != nil {
		t.Fatal(err)
	}
	idle(0.3)
	if _, err := s.a.m.FillUltimate(brig, 1); err != nil {
		t.Fatal(err)
	}
	idle(0.2)
	s.drive(0.016, actor{brig, steady(input{buttons: btnUltimate})})
	idle(1.5)
	bv, _ := s.a.m.bodyPools(brig.body)
	if bv.Now[1] <= 50 {
		t.Fatalf("Rally gave Brigitte no armour: pools %v", bv.Now)
	}
	act(s, brig, foe, ally)
	idle(after)
	return s, bv.Now[1]
}

// s105Hit lowers the foe to 5% and has Brigitte press buttons at him (held) until he dies, two seconds at most.
func s105Hit(buttons int) func(s *scene, brig, foe, ally *Player) {
	return func(s *scene, brig, foe, ally *Player) {
		s.a.m.combat.LowerTo(foe.body, 0.05)
		at := foe.mover.Position
		y, p := aimFromEye(brig, [3]float64{at[0], at[1] + 1, at[2]})
		for i := 0; i < 4 && !s.a.m.combat.IsDead(foe); i++ {
			s.drive(0.5, actor{brig, steady(input{buttons: buttons, held: true, yaw: y, pitch: p})})
		}
		if !s.a.m.combat.IsDead(foe) {
			s.t.Fatalf("the foe is alive after 2 s: %.0f", s.a.m.combat.VitalsOf(foe).Total())
		}
	}
}

func s105Kill(s *scene, victim, killer *Player) {
	s.t.Helper()
	if !s.a.m.combat.Kill(victim, killer) {
		s.t.Fatalf("the kill of %s was refused", victim.name)
	}
}

// Catches (s105, user report from another server: "killing an enemy while Brigitte's Rally is active" broke her hero logic:
// looping primary fire, no reload): a kill while Rally runs (graph 0x12C1's armour on her and the ally) must fail no statescript
// (the kill's Eliminated 0x93 to her graphs 0x1259/0x0EE3/0x1D8/0x1C7/0x1CA, the assist's, the push credit's) and must not end
// Rally: three seconds after it Brigitte still holds her Rally armour. Kills by the flail, Whip Shot, outright, the ally's
// kill inside her aura, an assist (her flail hits, the ally kills), a kill by the world after her push (credited to her).
func TestS105AKillWhileRallyRunsFailsNoStatescript(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		act  func(s *scene, brig, foe, ally *Player)
	}{
		{"Flail", s105Hit(btnPrimary)},
		{"WhipShot", s105Hit(btnShift)},
		{"Outright", func(s *scene, brig, foe, ally *Player) { s105Kill(s, foe, brig) }},
		{"AllysKillInTheAura", func(s *scene, brig, foe, ally *Player) { s105Kill(s, foe, ally) }},
		{"Assist", func(s *scene, brig, foe, ally *Player) {
			at := foe.mover.Position
			y, p := aimFromEye(brig, [3]float64{at[0], at[1] + 1, at[2]})
			s.drive(1, actor{brig, steady(input{buttons: btnPrimary, held: true, yaw: y, pitch: p})}) // Inspire on too
			s105Kill(s, foe, ally)
		}},
		{"PushedIntoTheWorld", func(s *scene, brig, foe, ally *Player) {
			s.a.m.combat.RecordPush(nodes.PushRecord{Victim: foe.body, Instigator: brig.body})
			if !s.a.m.combat.KillByWorld(foe) {
				s.t.Fatal("the world's kill was refused")
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, armour := s105Rally(t, strikeHero, strikeHero, 3, c.act)
			brig := s.order[0]
			if bv, _ := s.a.m.bodyPools(brig.body); bv.Now[1] < armour {
				t.Errorf("Brigitte's Rally armour fell from %.0f to %.0f after the kill", armour, bv.Now[1])
			}
		})
	}
}

// Catches (s105 case a over every victim): Brigitte's flail kill of an enemy of every hero while Rally runs fails no statescript.
func TestS105RallyKillOfEveryHeroFailsNoStatescript(t *testing.T) {
	t.Parallel()
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "" {
			continue
		}
		t.Run(h.Name, func(t *testing.T) {
			t.Parallel()
			s105Rally(t, h.GUID, strikeHero, 3, func(s *scene, brig, foe, ally *Player) {
				s.a.m.combat.LowerTo(foe.body, 0.02)
				at := foe.mover.Position
				y, p := aimFromEye(brig, [3]float64{at[0], at[1] + 1, at[2]})
				for i := 0; i < 4 && !s.a.m.combat.IsDead(foe); i++ {
					s.drive(0.5, actor{brig, steady(input{buttons: btnPrimary, held: true, yaw: y, pitch: p})})
				}
				if !s.a.m.combat.IsDead(foe) {
					s105Kill(s, foe, brig)
				}
			})
		})
	}
}

// Catches (s105 case b): a player inside Rally dies while it runs (the 0x12C1 armour pool on him is let go with his body) and
// respawns: an ally of every hero killed by the enemy, and Brigitte herself (her Rally's states go with her script). No
// statescript fails and the dead player comes back within 12 s.
func TestS105ADeathInsideRallyFailsNoStatescript(t *testing.T) {
	t.Parallel()
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "" {
			continue
		}
		t.Run(h.Name, func(t *testing.T) {
			t.Parallel()
			s, _ := s105Rally(t, strikeHero, h.GUID, 12, func(s *scene, brig, foe, ally *Player) { s105Kill(s, ally, foe) })
			if ally := s.order[2]; s.a.m.combat.IsDead(ally) || !ally.hasBody {
				t.Errorf("the ally killed inside Rally has not come back 12 s later")
			}
		})
	}
	t.Run("BrigitteHerself", func(t *testing.T) {
		t.Parallel()
		s, _ := s105Rally(t, strikeHero, strikeHero, 12, func(s *scene, brig, foe, ally *Player) { s105Kill(s, brig, foe) })
		if brig := s.order[0]; s.a.m.combat.IsDead(brig) || !brig.hasBody {
			t.Errorf("Brigitte killed during her Rally has not come back 12 s later")
		}
	})
}

// Catches (user report 2026-11-14: "rally only gives 50 temp armor instead of 100"): Rally's armour (graph 0x12C1) grows to
// 100 on top of each hero's own armour. Its cap reads the armour of its own parts alone (n4 STUConfigVarGetEntityHealth names the identifier
// its pools carry); read as the whole armour list, Brigitte's own 50 counted and a Reinhardt's 200 left no room at all.
func TestRallyGivesAHundredArmourOnTopOfTheHerosOwn(t *testing.T) {
	s, _ := s105Rally(t, heroNamed(t, "Reinhardt"), heroNamed(t, "Reinhardt"), 4, func(s *scene, brig, foe, ally *Player) {})
	for _, c := range []struct {
		p    *Player
		want float64
	}{{s.order[0], 50 + 100}, {s.order[2], 200 + 100}} {
		v, _ := s.a.m.bodyPools(c.p.body)
		if v.Now[1] != c.want {
			t.Errorf("%s: armour %.1f four seconds into Rally, want %.0f (pools %+v)", c.p.Name(), v.Now[1], c.want, v)
		}
	}
}
