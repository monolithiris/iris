// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

const (
	heroSelectOnVar = 0x986  // e.#2438 HeroSelectActive (288B: n1463 / n1509 stack it true, n1704 / n1736 false)
	heroLimitVar    = 0x28EC // #10476 of 0C90: the hero limit's block list (n179 m_heroDenylist), the teammates' heroes (n1073..n1107)
	heroLimitCount  = 0x20F0 // #8432 of 0C90: n179's count m_heroDenylistMinOccurrences (n333 / n384 stack e.#8430 / e.#8431)

)

// clientVar is a variable as a client resolves it: the base its frames carried, unless a Stack state of the graph that writes
// it is on in the client's copy, whose m_value the client's own state puts over the base (the server sends a stacked
// variable's base and its bindings, driver.putVar; the frame resolver takes the output of each binding whose state
// is on). Of several on, the one of the highest 024 priority record wins, taken here by the record's index. With scope
// expr.EntityScope it is the entity's own variable, written by Stacks of graphIndex.
func clientVar(view *clientview.Client, entity uint32, graphIndex, scope, id int) expr.Value {
	own := graphIndex
	if scope == expr.EntityScope {
		own = 0
	}
	value := view.Var(entity, own, id)
	g := view.Decoder.Graphs.Graph(graphIndex)
	if g == nil {
		return value
	}
	best := uint64(0)
	found := false
	for _, n := range g.Nodes {
		if n.Class != "STUStatescriptStateStack" || n.State < 0 || !view.State(entity, graphIndex, n.State) {
			continue
		}
		ref, ok := expr.Lvalue(n.Field("m_out_Var"))
		if !ok || ref.Scope != scope || ref.ID != id {
			continue
		}
		prio := data.GUID(data.Obj(n.Field("m_priority"))["m_priority"]) & 0xFFFFFFFF
		if !found || prio >= best {
			best, found = prio, true
			value = view.EvalNode(entity, graphIndex, n.Pos, "m_value", nil)
		}
	}
	return value
}

// screenOn is e.#2438 on the server and on the player's client.
func screenOn(view *clientview.Client, p *Player) (server, client bool) {
	if p.controller != nil {
		if v := p.controller.Comp.EntityVar(heroSelectOnVar, false); v != nil {
			server = expr.Truthy(v.Value())
		}
	}
	return server, expr.Truthy(clientVar(view, p.entity, 0x288B, expr.EntityScope, heroSelectOnVar))
}

// clientBlocks is whether the hero limit refuses a hero on the player's client: n179's block list #10476 as the client holds
// it, cut at #8432, which CanUseHero asks before the team's lists.
func clientBlocks(view *clientview.Client, p *Player, hero uint64) bool {
	n := expr.ToInt(clientVar(view, p.entity, 0xC90, expr.InstanceScope, heroLimitCount), 1)
	count := 0
	for _, id := range expr.Tags(clientVar(view, p.entity, 0xC90, expr.InstanceScope, heroLimitVar)) {
		if id == hero {
			count++
		}
	}
	return count > 0 && count >= max(n, 1)
}

// The pre-match Assemble phase of a lobby-made match (quick play, role queue, custom game), with each player's client view:
// the maps load and the hero select screen is up (e.#2438, server and client) with no body; Ann locks a hero (1361 ->
// e.#2114 / #13161), which her teammate Bob's client then holds in the hero limit's block list (0C90 n179, #10476 cut at
// #8432: greyed out there) while Cid's, on the other team, does not; Bob's try of it is refused (no lock on either side)
// and a free hero locks; Cid locks one on the other team; Dan joins Cid's team during the assemble, gets the screen and
// Cid's hero in his block list, and his try of it is refused, so the assemble ends with Dan unlocked. At its end the
// locked players come with their locked heroes; Dan, per 0C90 n1682 (a body only for a locked selection), has none and keeps
// the screen, and a free hero he locks afterwards comes. A custom game has no timed assemble here: a lock comes at once.
func TestHeroSelectAssembleLockIn(t *testing.T) {
	t.Parallel()
	for _, tc := range lockCases() {
		if tc.name == "deathmatch" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, _ := tc.make(t)
			var ps []*Player
			var views []*clientview.Client
			join := func(spec gamehost.PlayerSpec) {
				p := a.add(spec)
				box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
				p.Attach(box)
				a.boxes[p] = box
				ps = append(ps, p)
				views = append(views, viewOf(t, a, p))
				a.ackDelay(p, 2, nil)
				a.spawn(p)
			}
			join(gamehost.PlayerSpec{Account: 1, Name: "Ann", Team: 0, Role: tc.role[0]})
			join(gamehost.PlayerSpec{Account: 2, Name: "Bob", Team: 0, Role: tc.role[1]})
			join(gamehost.PlayerSpec{Account: 3, Name: "Cid", Team: 1, Role: tc.role[2]})
			const ann, bob, cid, dan = 0, 1, 2, 3
			_, timed := a.m.modePlay.mode.Seconds()
			timed = timed && modeStage(a) == 1
			assembling := func() bool { left, ok := a.m.modePlay.mode.Seconds(); return ok && left > 0 && modeStage(a) == 1 }
			t.Logf("assemble: stage %d, timed %v", modeStage(a), timed)

			screen := func(i int, want bool, what string) {
				t.Helper()
				s, c := screenOn(views[i], ps[i])
				if s != want || c != want {
					t.Errorf("%s: %s's hero select screen server %v client %v, want %v", what, ps[i].name, s, c, want)
				}
			}
			lock := func(i int, want bool, hero uint64, what string) {
				t.Helper()
				l := lockState(a, views[i], ps[i])
				if l.server != want || l.client != want || (want && (l.serverHero != hero || l.clientHero != hero)) {
					t.Errorf("%s: %s's lock server %v %X client %v %X, want %v %X", what, ps[i].name, l.server, l.serverHero, l.client,
						l.clientHero, want, hero)
				}
			}
			greyed := func(i int, hero uint64, want bool, what string) {
				t.Helper()
				if got := clientBlocks(views[i], ps[i], hero); got != want {
					t.Errorf("%s: %s's client hero limit refuses %X: %v, want %v (client #10476 %v)", what, ps[i].name, hero, got, want,
						clientVar(views[i], ps[i].entity, 0xC90, expr.InstanceScope, heroLimitVar))
				}
			}
			body := func(i int, want bool, hero uint64, what string) {
				t.Helper()
				if ps[i].possessed != want || (want && ps[i].hero.GUID != hero) {
					t.Errorf("%s: %s's body %v hero %X, want %v %X", what, ps[i].name, ps[i].possessed, ps[i].hero.GUID, want, hero)
				}
			}

			for i := range ps {
				screen(i, true, "maps loaded")
				body(i, false, 0, "maps loaded")
				greyed(i, chargeHero, false, "maps loaded")
			}
			a.pick(ps[ann], chargeHero)
			a.run(1)
			lock(ann, true, chargeHero, "Ann's pick")
			greyed(bob, chargeHero, true, "a teammate's locked hero")
			greyed(cid, chargeHero, false, "the other team's locked hero")
			if timed {
				screen(ann, true, "a lock in the assemble")
				body(ann, false, 0, "a lock in the assemble")
			}

			a.pick(ps[bob], chargeHero)
			a.run(1)
			lock(bob, false, 0, "a hero a teammate locked")
			free := uint64(guidname.HeroSoldier76)
			if tc.role[bob] == 2 {
				free = guidname.HeroWinston
			}
			greyed(bob, free, false, "a free hero")
			a.pick(ps[bob], free)
			a.run(1)
			lock(bob, true, free, "a free hero")
			greyed(ann, free, true, "Bob's hero on Ann's client")

			a.pick(ps[cid], guidname.HeroMercy)
			a.run(1)
			lock(cid, true, guidname.HeroMercy, "Cid's pick")

			join(gamehost.PlayerSpec{Account: 4, Name: "Dan", Team: 1, Role: tc.role[cid]})
			if timed && !assembling() {
				t.Fatalf("Dan joined after the assemble (stage %d)", modeStage(a))
			}
			screen(dan, true, "a join during the assemble")
			body(dan, false, 0, "a join during the assemble")
			greyed(dan, guidname.HeroMercy, true, "a teammate's hero on a late joiner's client")
			greyed(dan, chargeHero, false, "the other team's hero on a late joiner's client")
			a.pick(ps[dan], guidname.HeroMercy)
			a.run(1)
			lock(dan, false, 0, "a late joiner's try of a teammate's hero")

			if left, ok := a.m.modePlay.mode.Seconds(); ok && timed {
				a.run(left + 2)
				if modeStage(a) == 1 {
					t.Fatalf("still assembling %.1f s after the timer", left+2)
				}
			}
			a.run(3)
			for i, hero := range map[int]uint64{ann: chargeHero, bob: free, cid: guidname.HeroMercy} {
				body(i, true, hero, "after the assemble")
				lock(i, true, hero, "after the assemble")
				screen(i, false, "after the assemble")
			}
			body(dan, false, 0, "unlocked at the assemble's end")
			screen(dan, true, "unlocked at the assemble's end")
			lock(dan, false, 0, "unlocked at the assemble's end")
			late := strikeHero
			if tc.role[cid] == 3 {
				late = guidname.HeroZenyatta
			}
			a.pick(ps[dan], late)
			a.run(3)
			lock(dan, true, late, "a lock after the assemble")
			body(dan, true, late, "a lock after the assemble")
		})
	}
}
