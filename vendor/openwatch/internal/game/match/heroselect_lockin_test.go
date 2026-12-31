// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// Hero select's lock (288B): the client's Pressed Hero / Pressed Lock commands (65D0, 65D1 -> n1046 -> n1055) send 1361 with the
// browsed hero when the client's CanUseHero passes, the lock is off (e.#2114) and the screen is up (e.#2438), and set its own
// IsHeroLocked (#17598, the button's lock look). The server's n1227 takes 1361: a hero, in a spawn room (STUConfigVarGetHeroSelectCanSelectHero), that
// CanUse passes (STUConfigVarIsHeroPlayable) -> e.#13161 := it, e.#2114 := true; one CanUse refuses -> 1399 back, whose client n1773 clears
// #17598. A 1361 of no hero (Change Hero, 65D3 -> n1028) -> e.#2114 := false. The client's n1763 copies every e.#2114 it is sent
// into #17598, so a lock the server does not keep shows on the client as "selected, not locked".
const (
	lockedVar     = 0x842  // e.#2114 LockedHeroSelection
	selectHeroVar = 0x3369 // e.#13161 HeroSelectHero
)

// heroLock is a player's lock and locked hero on the server (the controller graph's entity variables) and as his client last got them.
type heroLock struct {
	server, client         bool
	serverHero, clientHero uint64
}

func lockState(a *bench, view *clientview.Client, p *Player) heroLock {
	var l heroLock
	if p.controller != nil {
		if v := p.controller.Comp.EntityVar(lockedVar, false); v != nil {
			l.server = expr.Truthy(v.Value())
		}
		if v := p.controller.Comp.EntityVar(selectHeroVar, false); v != nil {
			if h, ok := v.Value().(expr.Asset); ok {
				l.serverHero = h.GUID
			}
		}
	}
	l.client = expr.Truthy(view.Var(p.entity, 0, lockedVar))
	if h, ok := view.Var(p.entity, 0, selectHeroVar).(expr.Asset); ok {
		l.clientHero = h.GUID
	}
	return l
}

type lockCase struct {
	name string
	make func(t *testing.T) (*bench, bool) // the bench and whether the player's team has one of each hero
	role [3]int                            // queued roles of the players (role queue)
}

func lockCases() []lockCase {
	find := func(t *testing.T, mapGUID, mode uint64, kind string, ffa bool, sizes []int) catalog.GameMap {
		game, ok := testDeps(t).Maps.Find(mapGUID, mode, kind, ffa, sizes)
		if !ok {
			t.Skipf("no map %X mode %X", mapGUID, mode)
		}
		return game
	}
	escort := func(t *testing.T) catalog.GameMap {
		return find(t, guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	}
	return []lockCase{
		{name: "quick play", make: func(t *testing.T) (*bench, bool) { return newBench(t, escort(t)), true }},
		{name: "role queue", make: func(t *testing.T) (*bench, bool) {
			return newBenchCard(t, escort(t), guidname.CardCompetitiveSeason32, nil), true
		},
			role: [3]int{2, 2, 3}},
		{name: "custom game", make: func(t *testing.T) (*bench, bool) { return newCustomBench(t, escort(t), Custom{On: true}), true }},
		{name: "deathmatch", make: func(t *testing.T) (*bench, bool) {
			return newBenchWith(t, find(t, guidname.MapTempleOfAnubis, deathmatchMode, "", true, []int{8}), nil), false
		}},
	}
}

// A player locks a hero in on every mode a player can play: the pick is held (e.#2114) on the server and on his client, a
// re-pick after the lock changes the locked hero, Change Hero lifts it, and a pick in the assemble's last second still locks.
func TestHeroSelectLocksAPickInEveryMode(t *testing.T) {
	t.Parallel()
	for _, tc := range lockCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, teams := tc.make(t)
			teamOf := func(i int) int {
				if !teams {
					return i
				}
				return []int{0, 0, 1}[i]
			}
			var ps []*Player
			for i, name := range []string{"Ann", "Bob", "Cid"} {
				p := a.add(gamehost.PlayerSpec{Account: uint64(i + 1), Name: name, Team: teamOf(i), Role: tc.role[i]})
				box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
				p.Attach(box)
				a.boxes[p] = box
				ps = append(ps, p)
			}
			views := make([]*clientview.Client, len(ps))
			for i, p := range ps {
				views[i] = viewOf(t, a, p)
				a.ackDelay(p, 2, nil)
			}
			for _, p := range ps {
				a.spawn(p)
			}
			check := func(i int, want bool, hero uint64, what string) {
				t.Helper()
				l := lockState(a, views[i], ps[i])
				t.Logf("%s: %s server lock %v hero %X, client lock %v hero %X (controller %v)", what, ps[i].name, l.server, l.serverHero,
					l.client, l.clientHero, ps[i].controller != nil)
				if l.server != want || l.client != want {
					t.Errorf("%s: %s's lock server %v client %v, want %v", what, ps[i].name, l.server, l.client, want)
				}
				if want && (l.serverHero != hero || l.clientHero != hero) {
					t.Errorf("%s: %s's locked hero server %X client %X, want %X", what, ps[i].name, l.serverHero, l.clientHero, hero)
				}
			}
			first, second := chargeHero, strikeHero // a tank, then a damage hero
			if tc.role[0] == 0 {
				a.pick(ps[0], first)
				a.run(1)
				check(0, true, first, "a free hero")
				a.pick(ps[0], second)
				a.run(1)
				check(0, true, second, "a re-pick after the lock")
				a.pick(ps[0], 0)
				a.run(1)
				check(0, false, 0, "change hero")
				a.pick(ps[0], first)
				a.run(1)
				check(0, true, first, "a pick after change hero")
			} else {
				a.pick(ps[0], first)
				a.run(1)
				check(0, true, first, "a free hero of the queued role")
				a.pick(ps[0], second)
				a.run(1)
				check(0, true, first, "a hero of another role (refused, the lock stays)")
			}
			// Bob, Ann's teammate (a tank too on the role queue), takes the hero Ann holds: the hero limit (one per team, 0C90 #8430 =
			// 1, #10476 the teammates' heroes, n179's block list) refuses it; in Deathmatch Ann is no teammate and the hero is his
			a.pick(ps[1], first)
			a.run(1)
			if teams {
				check(1, false, 0, "a hero a teammate holds")
			} else {
				check(1, true, first, "a hero another player holds (no team)")
			}
			free := uint64(guidname.HeroSoldier76)
			if tc.role[1] == 2 {
				free = guidname.HeroWinston
			}
			a.pick(ps[1], free)
			a.run(1)
			check(1, true, free, "a free hero after a held one")
			// Cid locks in the assemble's last second
			if r := a.m.modePlay.mode; r != nil {
				if left, ok := r.Seconds(); ok && left > 1.5 {
					t.Logf("assemble: %.1f s left, run to its last second", left)
					a.run(left - 0.8)
				}
			}
			cid := uint64(guidname.HeroMercy)
			a.pick(ps[2], cid)
			a.run(0.3)
			check(2, true, cid, "a pick in the last second")
		})
	}
}
