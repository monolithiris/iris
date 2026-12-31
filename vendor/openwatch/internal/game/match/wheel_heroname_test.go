// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"

	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// Catches: a teammate's comm wheel line reading "Arend : Hello!" on every other client (owner report 2026-11-24), while the
// sender's own read "Arend (Genji): Hello!". The line's hero (0x5AD n78 and its siblings: STUConfigVarGetEntityHeroName of
// the sender's body) is the 75 +0xd0 of the body's possessor, and the
// lookup takes a body's own 44 before the possessor table: a body made with PlayerPath gets 29 and, by 29's mask, 44
// , so it was its own possessor and held no 75. Measured in a teammate's runtime state: the peer body A0000101
// itself, hero name ""; the client's own body A0000201 -> A0000200, "Mercy". The peer body must be made without PlayerPath and
// the client's possessor table must name the peer's player entity, whose possession update carries the hero in 75.
func TestAPeersBodyLeadsTheClientToThePeersHero(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{3, 3}), func(d *Deps) { d.Bots = &bots.Table{} })
	alpha, bravo := a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)
	viewOf(t, a, bravo)
	for _, p := range []*Player{alpha, bravo} {
		a.spawn(p)
	}
	a.pick(alpha, guidname.HeroGenji)
	a.pick(bravo, guidname.HeroMercy)
	a.run(60)
	box := a.boxes[bravo]
	sent := creates(t, box)
	body := sent[alpha.body].create
	if body == nil {
		t.Fatalf("Bravo's client has no create of Alpha's body %08X", alpha.body)
	}
	if body.Flags&world.PlayerPath != 0 {
		t.Errorf("Alpha's body is made with flags %02X: PlayerPath makes the body its own possessor, and its hero name empty", body.Flags)
	}
	link, ok := clientPossessors(t, box)[alpha.body]
	if !ok || link.controller != alpha.entity {
		t.Fatalf("Bravo's possessor table gives %+v (filed %v) for Alpha's body, want Alpha's entity %08X", link, ok, alpha.entity)
	}
	var hero uint64
	for _, u := range box.entities {
		if u.Entity != alpha.entity || u.Op != world.OpUpdate || box.records[u] == nil {
			continue
		}
		if c, err := servertest.ReadUpdate(box.records[u]); err == nil {
			if h, ok := c.Uint(75, 0); ok {
				hero = h
			}
		}
	}
	if hero != alpha.hero.GUID {
		t.Errorf("Alpha's entity's 75 on Bravo's client names hero %X, want %X", hero, alpha.hero.GUID)
	}
}
