// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// The final wave only ends after its last boss dies. CBA n9 plays 0xC95 on each
// boss's controller, which plays 0xCBC on that boss. The mode still owns the win.
func TestJunkensteinClearsItsFinalWave(t *testing.T) {
	const (
		endlessMode     = guidname.TypeMode | 0x2A
		defendersVar    = 8618
		finalClearedVar = 8493
		endlessBossTag  = uint64(0x0D60000000000464)
	)
	for _, tc := range []struct {
		name         string
		mode         uint64
		card         uint64
		waves, final int
		clock        float64
		wantBosses   int
	}{
		{"Standard", guidname.ModeJunkensteinsRevenge, 0x3C, 0xCB3, 0xCC0, 0.25, 3},
		{"Endless", endlessMode, 0x43, 0x1062, 0x10E1, 60*27 - 0.25, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, ok := testDeps(t).Maps.Find(guidname.MapJunkensteinsRevenge, tc.mode, "Junkenstein's Revenge", false, []int{4})
			if !ok {
				t.Fatal("match unavailable")
			}
			a := newBenchCard(t, game, guidname.TypeCard|tc.card, serverOnly(func(d *Deps) { d.Rand = expr.NewRand(1) }))
			p := a.join(1, "Defender", 0)
			a.spawn(p)
			a.pick(p, guidname.HeroSoldier76)
			r := a.m.modePlay.mode
			if r == nil || r.Graph != 0xC8C {
				t.Fatal("mode graph 0xC8C did not start")
			}
			advance := func(seconds float64) {
				for end := a.now + seconds; a.now < end; {
					if p.hasBody && !a.m.combat.IsDead(p) {
						a.m.combat.ScriptHealth(p.body, 500)
					}
					a.run(0.1)
				}
			}
			for waited := 0.0; a.m.stage() < 2 && !a.m.over() && waited < 45; waited += 0.5 {
				advance(0.5)
			}
			if a.m.stage() != 2 || !p.hasBody || p.hero.GUID != guidname.HeroSoldier76 || !r.Raised(guidname.MessagePlaying) || r.Comp.Running(tc.waves) == nil {
				t.Fatalf("stage=%d body=%v hero=%X playing=%v wave %X=%v", a.m.stage(), p.hasBody, p.hero.GUID, r.Raised(guidname.MessagePlaying), tc.waves, r.Comp.Running(tc.waves) != nil)
			}
			advance(0.25)
			defenders := r.Inst.FindVar(expr.InstanceScope, defendersVar, false)
			var listed bool
			if defenders != nil {
				list, _ := defenders.Value().(expr.Array)
				for _, defender := range list {
					listed = listed || expr.ToEntity(defender) == p.body
				}
			}
			if !listed {
				t.Fatalf("defender body %X missing from C8C n231's list: %v", p.body, defenders)
			}
			t.Logf("stage 2 uses wave graph %X and counts defender %X", tc.waves, p.body)
			// Standard counts down. Endless counts up to 27 minutes.
			if _, err := a.m.SetRemainingTime(p, tc.clock); err != nil {
				t.Fatal(err)
			}
			bosses := func() []*entities.Entity {
				var list []*entities.Entity
				if a.m.made != nil {
					for e := range a.m.made.Each() {
						if !e.Body || e.Died() || a.m.madeTeam(e) != 1 {
							continue
						}
						id, ok := a.m.made.ControllerOf(e.ID)
						if !ok {
							continue
						}
						ctrl := a.m.made.Get(id)
						if ctrl == nil || e.Script() == nil {
							continue
						}
						if script := e.Script().Comp.Running(0xCBC); script == nil || script.From != ctrl.ID {
							continue
						}
						switch ctrl.Definition & 0xFFFF {
						case 0x172E, 0x1959, 0x16FB, 0x1DD3:
							list = append(list, e)
						}
					}
				}
				return list
			}
			for waited := 0.0; len(bosses()) < tc.wantBosses && !a.m.over() && waited < 16; waited += 0.25 {
				advance(0.25)
			}
			list := bosses()
			if a.m.stage() != 3 || a.m.over() || r.Comp.Running(tc.final) == nil || len(list) != tc.wantBosses {
				t.Fatalf("stage=%d over=%v final %X=%v bosses running CBC from their controllers=%d want %d seconds=%v", a.m.stage(), a.m.over(), tc.final, r.Comp.Running(tc.final) != nil, len(list), tc.wantBosses, r.EntityVar(GameModeEntity, 1303))
			}
			for _, e := range list {
				if tc.mode == endlessMode {
					tags, _ := r.TagsOf(e.ID)
					if !tags[endlessBossTag] {
						t.Fatalf("boss %X does not carry tag 464", e.ID)
					}
				}
			}
			t.Logf("stage 3 runs %X and made %d controlled bosses", tc.final, len(list))
			for i, e := range list {
				if a.m.over() || expr.Truthy(r.EntityVar(GameModeEntity, finalClearedVar)) {
					t.Fatalf("mode cleared its final wave with %d bosses left", len(list)-i)
				}
				if !a.m.combat.ScriptHealthFrom(e.ID, p.body, -50000, true) {
					t.Fatalf("combat could not damage boss %X", e.ID)
				}
				advance(0.25)
				if !e.Died() && a.m.made.Get(e.ID) != nil {
					t.Fatalf("boss %X did not die through its health pools: %v", e.ID, e.PoolsNow())
				}
			}
			for waited := 0.0; !a.m.over() && waited < 50; waited += 0.5 {
				advance(0.5)
			}
			team, named := a.m.wonBy()
			if !expr.Truthy(r.EntityVar(GameModeEntity, finalClearedVar)) || !a.m.over() || !named || team != 0 {
				t.Fatalf("final clear=%v over=%v winner=%d named=%v stage=%d live bosses=%d", r.EntityVar(GameModeEntity, finalClearedVar), a.m.over(), team, named, a.m.stage(), len(bosses()))
			}
			// C8C n221's subject is the boss that fell last: the line is the one of its hero.
			if len(narrated(a, p, lineWon)) == 0 {
				t.Error("the narrator did not tell the win")
			}
			t.Logf("the final graph cleared the wave and C8C awarded team %d the match", team)
		})
	}
}
