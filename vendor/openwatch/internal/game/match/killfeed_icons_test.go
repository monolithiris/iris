// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
)

// 0x01CF shares the killer, crit flag and loadout with the client that runs the feed pulser.
func TestKillFeedIconInputsReachTheViewer(t *testing.T) {
	const (
		feedGraph  = 0x01CF
		feedPulser = 108
		killerVar  = 0x0188
		critVar    = 0x071D
		loadoutVar = 0x2454
		hook       = 0x0B9000000000007D
		shotguns   = 0x0B90000000000013
		primalRage = 0x0B9000000000002C
	)
	sizes := [2]int{1, 1}
	for _, tc := range []struct {
		name    string
		shooter uint64
		victim  uint64
		rangeM  float64
		buttons int
		pitch   int
		ult     bool
		world   bool
		crit    bool
		loadout expr.Value
	}{
		{name: "Chain Hook", shooter: guidname.HeroRoadhog, victim: guidname.HeroRoadhog, rangeM: 10, buttons: btnShift, loadout: expr.Asset{GUID: hook}},
		{name: "Primal Rage", shooter: guidname.HeroWinston, victim: guidname.HeroAna, rangeM: 2, buttons: btnPrimary, ult: true, loadout: expr.Asset{GUID: primalRage}},
		{name: "Normal", shooter: guidname.HeroReaper, victim: guidname.HeroZarya, rangeM: 2, buttons: btnPrimary, pitch: 1800, loadout: expr.Asset{GUID: shotguns}},
		{name: "Headshot", shooter: guidname.HeroReaper, victim: guidname.HeroZarya, rangeM: 2, buttons: btnPrimary, pitch: -1400, crit: true, loadout: expr.Asset{GUID: shotguns}},
		{name: "World", shooter: guidname.HeroRoadhog, victim: guidname.HeroRoadhog, rangeM: 10, world: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
				sceneHero{"Shooter", tc.shooter, 0}, sceneHero{"Victim", tc.victim, 1})
			shooter, victim := s.order[0], s.order[1]
			s.placeFrom(shooter, shooter, [3]float64{0, 0, 30})
			s.placeFrom(victim, shooter, [3]float64{0, 0, tc.rangeM})
			c := s.a.m.combat
			view := newRemoteView(t, s.a, shooter, victim.body, victim.hero.GUID)
			seen := false
			view.frame = func(_ int, f *decode.Frame) {
				if f.Refused || seen {
					return
				}
				for id, inst := range f.Instances {
					pulse := inst.States[feedPulser]
					if view.client.Instances[id] != feedGraph || !pulse.Active || pulse.Payload["fresh"] != true {
						continue
					}
					seen = true
					wantKiller := shooter.body
					if tc.world {
						wantKiller = victim.body // 0x01CF n65/n67 send no killer when this value is the victim.
					}
					if got := view.client.Vars[[2]int{id, killerVar}]; got != (expr.Entity{ID: wantKiller}) {
						t.Errorf("killfeed killer = %v, want body %08X", got, wantKiller)
					}
					if got := view.client.Vars[[2]int{id, critVar}]; got != tc.crit {
						t.Errorf("killfeed WasCrit = %v, want %v", got, tc.crit)
					}
					if got := view.client.Vars[[2]int{id, loadoutVar}]; got != tc.loadout {
						t.Errorf("killfeed loadout = %v, want %v", got, tc.loadout)
					}
				}
			}
			s.a.onTick = func() { view.take(s.a.tick) }
			s.a.run(0.2)
			if tc.ult {
				if _, err := s.a.m.FillUltimate(shooter, 1); err != nil {
					t.Fatal(err)
				}
				s.drive(1.3, actor{shooter, steady(input{buttons: btnUltimate})}, actor{victim, steady(input{})})
			}
			if tc.world {
				if !c.KillByWorld(victim) {
					t.Fatal("world kill was refused")
				}
			} else {
				if !c.SetHealthTo(victim.body, 1) {
					t.Fatal("could not lower the living victim's health")
				}
				s.drive(1.3, actor{shooter, steady(input{buttons: tc.buttons, pitch: tc.pitch})}, actor{victim, steady(input{})})
			}
			s.a.run(0.4)
			if !c.IsDead(victim) || !seen {
				t.Fatalf("victim dead = %v, fresh killfeed pulse received = %v", c.IsDead(victim), seen)
			}
		})
	}
}
