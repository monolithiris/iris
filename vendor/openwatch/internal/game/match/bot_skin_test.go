// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/gamehost"
)

func TestABotKeepsARandomSkinOfItsHero(t *testing.T) {
	const hero = uint64(0x02E0000000000003)
	list := []gamehost.Skin{{Theme: 0x0A500000000016F7}, {Theme: 0x0A50000000001C96}, {Theme: 0x0A50000000001D0A}}
	m := &Match{deps: &Deps{BotSkins: map[uint64][]gamehost.Skin{hero: list}}, seed: 42}
	a := &Player{account: 1}
	a.bot = &heroBot{}
	first := m.assignBotSkin(a, hero)
	if first.Theme == 0 {
		t.Fatal("a bot of a hero with skins got none")
	}
	inList := false
	for _, s := range list {
		if s.Theme == first.Theme {
			inList = true
		}
	}
	if !inList {
		t.Fatalf("skin %+v is not one of the hero's %v", first, list)
	}
	if again := m.assignBotSkin(a, hero); again != first {
		t.Fatalf("respawn changed the skin from %+v to %+v", first, again)
	}
	b := &Player{account: 2}
	b.bot = &heroBot{}
	if second := m.assignBotSkin(b, hero); second.Theme == first.Theme {
		t.Fatalf("two bots of the hero got the same skin %+v while three were on offer", first)
	}
	if none := m.assignBotSkin(&Player{account: 3, bot: &heroBot{}}, 0x02E00000000000FF); none.Theme != 0 {
		t.Fatalf("a hero with no skins got %+v", none)
	}
}
