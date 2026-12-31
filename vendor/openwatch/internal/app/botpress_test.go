// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: the bot.press act must read its buttons, ticks, bot and face as the admin usage documents them, and refuse the rest.
func TestTheBotPressActReadsItsArguments(t *testing.T) {
	walking, err := parseBotPress(map[string]string{"buttons": "0", "ticks": "30", "walk": "0,-127"})
	if err != nil || walking.Forward != 0 || walking.Right != -127 {
		t.Fatalf("walk: %+v, %v", walking, err)
	}
	if _, err := parseBotPress(map[string]string{"buttons": "0", "ticks": "30", "walk": "128,0"}); err == nil {
		t.Fatal("a throttle over 127 was taken")
	}
	press, err := parseBotPress(map[string]string{"buttons": "0x02", "ticks": "30", "bot": "enemy"})
	if err != nil || press.Buttons != 2 || press.Ticks != 30 || press.Which.Team != gamehost.WhichEnemy || press.Keep {
		t.Fatalf("enemy press: %+v, %v", press, err)
	}
	press, err = parseBotPress(map[string]string{"buttons": "8", "ticks": "1", "bot": "0x6A", "face": "keep"})
	if err != nil || press.Buttons != 8 || press.Which.Entity != 0x6A || !press.Keep || press.Yaw != nil {
		t.Fatalf("keep press: %+v, %v", press, err)
	}
	press, err = parseBotPress(map[string]string{"buttons": "0x20", "ticks": "5", "face": "-90"})
	if err != nil || press.Which != (gamehost.BotWhich{}) || !press.Keep || press.Yaw == nil || *press.Yaw != -90 {
		t.Fatalf("yaw press: %+v, %v", press, err)
	}
	for _, bad := range []map[string]string{
		{"buttons": "fire", "ticks": "5"},
		{"buttons": "1", "ticks": "0"},
		{"buttons": "1", "ticks": "5", "bot": "foe"},
		{"buttons": "1", "ticks": "5", "face": "up"},
	} {
		if _, err := parseBotPress(bad); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
}

// Catches: the bodies act lists the NPC bodies a bot can play beside the playable heroes, and kind narrows it.
func TestTheBodiesActListsTheNPCBodies(t *testing.T) {
	heroes := catalog.NewGameHeroes([]catalog.GameHero{{GUID: guidname.HeroReinhardt, Name: "Reinhardt", Role: "Tank"}}).
		WithSpawnable([]catalog.GameHero{{GUID: 0x02E00000000001A0, Name: "Training Bot", Body: 0x0390000000000010}})
	all, npcs, playable := bodyRows(heroes, ""), bodyRows(heroes, "npc"), bodyRows(heroes, "hero")
	if len(all) != 2 || len(npcs) != 1 || !npcs[0].NPC || npcs[0].Body == "" || len(playable) != 1 || playable[0].NPC {
		t.Fatalf("all %+v npc %+v hero %+v", all, npcs, playable)
	}
	if hero, ok := heroes.Find(npcs[0].GUID); !ok || !hero.NPC {
		t.Fatalf("the bot act's lookup misses the NPC by its GUID %s", npcs[0].GUID)
	}
}
