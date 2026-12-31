// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

func TestPeerHeroPortraitUsesTheAuthoredClassicTheme(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	viewer := a.join(1, "viewer", 0)
	peer := a.join(2, "peer", 1)
	a.spawn(viewer)
	a.spawn(peer)
	a.run(2)
	a.pick(peer, guidname.HeroSoldier76)
	a.run(1)
	if !peer.hasBody || peer.hero.GUID != guidname.HeroSoldier76 {
		t.Fatal("peer did not spawn as Soldier: 76")
	}
	portrait := peerTheme(t, a.boxes[viewer].entities, peer.entity, 4)
	if portrait != guidname.SkinThemeSoldier76Classic {
		t.Errorf("peer portrait theme %016X, want Soldier: 76 Classic %016X", portrait, uint64(guidname.SkinThemeSoldier76Classic))
	}
}

func peerTheme(t *testing.T, updates []*world.EntityUpdate, entity uint32, field int) uint64 {
	t.Helper()
	var theme uint64
	for _, update := range updates {
		if update.Entity != entity || update.Op != world.OpUpdate {
			continue
		}
		record, err := update.Build(0)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := record.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		fields, err := servertest.ReadUpdate(raw)
		if err != nil {
			t.Fatal(err)
		}
		if value, ok := fields.Uint(75, field); ok {
			theme = value
		}
	}
	return theme
}

func TestHeroSelectPublishesAnEquippedSkinWithoutRepicking(t *testing.T) {
	t.Parallel()
	const hero, classic, alternate = guidname.HeroSoldier76, guidname.SkinThemeSoldier76Classic, 0x0A500000000016C8
	a, _ := lockCases()[0].make(t)
	p := a.join(1, "preview", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 2, nil)
	a.m.SkinChanged(p, hero, gamehost.Skin{Theme: classic})
	a.spawn(p)
	a.pick(p, hero)
	a.run(0.5)
	check := func(theme uint64) {
		t.Helper()
		if got := view.Var(p.entity, 0, 34707); got != (expr.Asset{GUID: theme}) {
			t.Errorf("preview theme %#v, want %016X", got, theme)
		}
		lock := lockState(a, view, p)
		if p.hasBody || !lock.client || lock.clientHero != hero {
			t.Errorf("body %v, pick %t %016X, want the same pawnless locked hero", p.hasBody, lock.client, lock.clientHero)
		}
	}
	check(classic)
	a.m.SkinChanged(p, hero, gamehost.Skin{Theme: alternate})
	a.run(0.5)
	check(alternate)
}

func TestHeroSelectPublishesTheEquippedWeaponAcrossPicks(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t)
	const soldier, tracer = guidname.HeroSoldier76, guidname.HeroTracer
	const classic, alternate = guidname.SkinThemeSoldier76Classic, 0x0A500000000016C8
	a, _ := lockCases()[0].make(t)
	p := a.join(1, "preview", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, 2, nil)
	a.spawn(p)
	a.pick(p, soldier)
	a.run(0.5)
	check := func(hero, weapon uint64) {
		t.Helper()
		if got := view.Var(p.entity, 0x288B, 0x8017); got != (expr.Asset{GUID: weapon}) {
			t.Errorf("hero %016X weapon preview %#v, want %016X", hero, got, weapon)
		}
		lock := lockState(a, view, p)
		if p.hasBody || !lock.client || lock.clientHero != hero {
			t.Errorf("body %v, pick %t %016X, want the pawnless hero %016X", p.hasBody, lock.client, lock.clientHero, hero)
		}
	}
	check(soldier, 0x0350000000002075)
	a.m.SkinChanged(p, soldier, gamehost.Skin{Theme: classic, Golden: true})
	a.run(0.25)
	check(soldier, 0x0350000000002076)
	a.m.SkinChanged(p, soldier, gamehost.Skin{Theme: alternate, Golden: true})
	a.run(0.25)
	check(soldier, 0x0350000000002078)
	a.pick(p, tracer)
	a.run(0.15)
	check(tracer, 0x0350000000002105)
	a.pick(p, soldier)
	a.run(0.15)
	check(soldier, 0x0350000000002078)
	a.m.SkinChanged(p, soldier, gamehost.Skin{Theme: alternate})
	a.run(0.25)
	check(soldier, 0x0350000000002077)
}

func TestLineupPublishesAPeersNewSkinWithoutReplacingTheTeamFrame(t *testing.T) {
	t.Parallel()
	const hero, classic, alternate = guidname.HeroSoldier76, guidname.SkinThemeSoldier76Classic, 0x0A500000000016C8
	a, peer := retributionBench(t, guidname.CardRetributionAllHeroesNormal)
	viewer := a.join(2, "viewer", 0)
	a.spawn(viewer)
	waitArchives(t, a, 80, a.m.lineupAcceptsPicks, "the All Heroes line-up")
	a.pick(peer, hero)
	a.run(0.2)
	shown := viewer.shown[peer.entity]
	if shown == nil || !shown.lineupPick || peer.hasBody || peer.picked.Get() != hero {
		t.Fatal("the viewer has no pending pick from the peer")
	}
	if got := peerTheme(t, a.boxes[viewer].entities, peer.entity, 1); got != classic {
		t.Fatalf("initial peer theme %016X, want %016X", got, uint64(classic))
	}
	before, frame := len(a.boxes[viewer].entities), shown.script.Last()
	a.m.SkinChanged(peer, hero, gamehost.Skin{Theme: alternate})
	a.run(0.2)
	if got := peerTheme(t, a.boxes[viewer].entities[before:], peer.entity, 1); got != alternate {
		t.Errorf("equipped peer theme %016X, want %016X", got, uint64(alternate))
	}
	if got := shown.script.Last(); got != frame {
		t.Errorf("a new theme replaced the team frame (chunk %d to %d)", frame, got)
	}
	t.Run("weapon only", func(t *testing.T) {
		gamedatatest.Game(t)
		before := len(a.boxes[viewer].entities)
		a.m.SkinChanged(peer, hero, gamehost.Skin{Theme: alternate, Golden: true})
		a.run(0.2)
		if got := peerTheme(t, a.boxes[viewer].entities[before:], peer.entity, 2); got != 0x0350000000002078 {
			t.Errorf("equipped peer weapon %016X, want the alternate theme's golden weapon", got)
		}
		if got := shown.script.Last(); got != frame {
			t.Errorf("equipping a weapon replaced the team frame (chunk %d to %d)", frame, got)
		}
	})
}

// Component 44's post hook removes the previous body's link. The
// kill feed (0xDEA n60) follows it to read the attacking player's hero.
func TestViewerKeepsCurrentPossessionAfterPacketLoss(t *testing.T) {
	for _, swap := range []bool{false, true} {
		a := newBenchWith(t, practice([2]int{1, 1}), nil)
		v, p := a.join(1, "viewer", 0), a.join(2, "attacker", 1)
		a.spawn(v)
		a.spawn(p)
		a.run(1)
		box := a.boxes[v]
		first := len(box.entities)
		a.pick(p, guidname.HeroReaper)
		a.run(0.3)
		if !p.hasBody {
			t.Fatal("no attacker body")
		}
		var dropped *world.EntityUpdate
		var body uint32
		var hero uint64
		deliver := func(u *world.EntityUpdate) {
			if u.Entity != p.entity || u.Op != world.OpUpdate {
				return
			}
			r, err := u.Build(0)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := r.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			c, err := servertest.ReadUpdate(raw)
			if err != nil {
				t.Fatal(err)
			}
			if slot := possessorSlot(c); slot != 0 {
				if dropped == nil {
					dropped = u
					return
				}
				body = slot
			}
			if h, ok := c.Uint(75, 0); ok {
				hero = h
			}
		}
		next := func() {
			for ; first < len(box.entities); first++ {
				deliver(box.entities[first])
			}
		}
		next()
		if dropped == nil {
			t.Fatal("no initial possession")
		}
		if swap {
			old := p.body
			winston, _ := a.m.deps.Heroes.Get(guidname.HeroWinston)
			a.m.switchHero(p, winston)
			a.run(.3)
			next()
			if p.body == old || body != p.body || hero != guidname.HeroWinston {
				t.Fatalf("viewer did not get new hero, body %08X, hero %X", body, hero)
			}
		}
		if dropped.Resend {
			deliver(dropped)
		} else if lost, ok := dropped.Stream.(interface{ Lost(int) }); ok {
			lost.Lost(dropped.ChunkLast)
		}
		a.run(.15)
		next()
		if body != p.body || hero != p.hero.GUID {
			t.Errorf("swap %v: viewer has body %08X hero %X, want %08X %X", swap, body, hero, p.body, p.hero.GUID)
		}
	}
}
