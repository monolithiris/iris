// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/services"
)

func TestHeroSettingsAreReadPerTeamAndPerHero(t *testing.T) {
	speed := jamcodec.Message{"+0x0": uint64(math.Float32bits(2)), "+0x4": uint64(0x2531), "+0x6": uint64(2)}
	mode := jamcodec.Message{"+0xC0": []any{
		jamcodec.Message{"+0x18": []any{speed}, "+0x0": []any{}},
		jamcodec.Message{"+0x18": []any{}, "+0x48": []any{uint16(0x29)}, "+0x62": true, "+0x0": []any{
			jamcodec.Message{"+0x0": []any{speed}, "+0x18": uint64(0x29)},
		}},
	}}
	got := heroSettings(mode)
	if !slices.Equal(got[1].Roster, []uint64{guidname.HeroGenji}) || !got[1].RosterEnabled || len(got[0].Roster) != 0 {
		t.Fatalf("got rosters %+v and %+v, want team 2's of Genji alone", got[0], got[1])
	}
	want := gamehost.HeroSetting{ID: 0x2531, Kind: gamehost.SettingFloat, Bits: math.Float32bits(2)}
	if len(got[0].General) != 1 || got[0].General[0] != want {
		t.Fatalf("got team 1's settings %+v, want %+v", got[0].General, want)
	}
	if heroes := got[1].Heroes[guidname.HeroGenji]; len(heroes) != 1 || heroes[0] != want {
		t.Fatalf("got team 2's Genji settings %+v, want %+v", got[1].Heroes, want)
	}
}

// A hero's settings go on the team of the entry they name: a mode entry once the settings have modes, a map entry's
// game setup before; a second item for the same hero takes the first one's place; an entry or a team the settings do
// not have is refused. The parts the client is sent carry the items apart from their mode.
func TestHeroItemsGoOnTheirEntrysTeam(t *testing.T) {
	item := func(hero uint64, bits uint32) jamcodec.Message {
		return jamcodec.Message{"+0x0": []any{jamcodec.Message{"+0x0": uint64(bits), "+0x4": uint64(0x2531), "+0x6": uint64(2)}}, "+0x18": hero}
	}
	part := func(entry, team uint64, it jamcodec.Message) jamcodec.Message {
		return jamcodec.Message{"+0x78": it, "+0x98": entry, "+0x9C": team}
	}
	twoTeams := func() []any { return []any{jamcodec.Message{}, jamcodec.Message{}} }
	settings := jamcodec.Message{roomMapList: []any{jamcodec.Message{"+0x0": jamcodec.Message{"+0xC0": twoTeams()}}}}
	if !putHeroItem(settings, part(0, 1, item(0x29, 1))) {
		t.Fatal("an item for a map's game setup was refused")
	}
	if got := heroSettings(jamcodec.MessageAt(jamcodec.ListAt(settings, roomMapList)[0].(jamcodec.Message), "+0x0")); len(got[1].Heroes) != 1 {
		t.Fatalf("got %+v on the map's teams, want Genji on team 2", got)
	}
	settings[roomModeList] = []any{jamcodec.Message{"+0xC0": twoTeams()}}
	for _, bits := range []uint32{1, 2} {
		if !putHeroItem(settings, part(0, 0, item(0x29, bits))) {
			t.Fatal("an item for a mode was refused")
		}
	}
	mode := jamcodec.ListAt(settings, roomModeList)[0].(jamcodec.Message)
	if got := heroSettings(mode)[0].Heroes[uint64(guidname.TypeHero)|0x29]; len(got) != 1 || got[0].Bits != 2 {
		t.Fatalf("got Genji's settings %+v, want the second item's alone", got)
	}
	for _, bad := range []jamcodec.Message{part(1, 0, item(0x29, 1)), part(0, 2, item(0x29, 1)), {"+0x98": uint64(0), "+0x9C": uint64(0)}} {
		if putHeroItem(settings, bad) {
			t.Errorf("took %v, want it refused", bad)
		}
	}
	modes, parts := heroItemParts([]any{mode})
	if len(parts) != 1 || jamcodec.UintAt(parts[0], "+0x98") != 0 || jamcodec.UintAt(parts[0], "+0x9C") != 0 {
		t.Fatalf("got parts %v, want Genji's item on entry 0, team 0", parts)
	}
	if got := heroSettings(modes[0].(jamcodec.Message)); len(got[0].Heroes[uint64(guidname.TypeHero)|0x29]) != 0 {
		t.Fatalf("the mode sent still holds Genji's item: %+v", got)
	}
	if len(heroSettings(mode)[0].Heroes) != 1 {
		t.Fatal("making the parts took the item off the room's own mode")
	}
}

// The after-match helpers: a shuffle keeps each team's count, the next map follows in order and wraps or is another one
// at random, and a two-sided mode's map is done after two matches unless Competitive Rules play both sides in one.
func TestTheAfterMatchHelpers(t *testing.T) {
	entry := func(m uint64, mode uint64) jamcodec.Message {
		return jamcodec.Message{"+0x138": m, "+0x0": jamcodec.Message{"+0xB0": mode}}
	}
	assault := uint64(guidname.ModeAssault)
	modeEntry := jamcodec.Message{"+0xB0": assault, "+0xC0": []any{}}
	room := &services.CustomRoom{
		Settings: jamcodec.Message{roomMapList: []any{entry(1, assault), entry(2, assault), entry(3, assault)}, roomModeList: []any{modeEntry}},
		Slots: map[uint64]services.CustomSlot{
			10: {Section: services.SectionTeams, Team: 0}, 11: {Section: services.SectionTeams, Team: 0, Slot: 1},
			12: {Section: services.SectionTeams, Team: 1}, 13: {Section: services.SectionSpectators},
		},
	}
	shuffleTeams(room, func(n int) int { return n - 1 })
	counts := [2]int{}
	for _, id := range []uint64{10, 11, 12} {
		counts[room.Slots[id].Team]++
	}
	if counts != [2]int{2, 1} || room.Slots[13].Section != services.SectionSpectators {
		t.Fatalf("after the shuffle the teams hold %v and the spectator sits at %+v; want [2 1] and the spectator kept", counts, room.Slots[13])
	}
	room.MapGUID = 3
	if got := nextMap(room, InOrderNextMapRule, nil)[0]; got != 1 {
		t.Errorf("the map after 3 in order is %d, want 1", got)
	}
	if got := nextMap(room, RandomNextMapRule, func(n int) int { return n - 1 })[0]; got == 3 {
		t.Error("a random next map is the same one")
	}
	room.MapsPlayed = map[uint64]int{1: 2, 2: 1, 3: 1}
	if got := nextMap(room, CalculateNextMapRule, nil)[0]; got != 2 {
		t.Errorf("the calculated map after 3, with 1 played most, is %d, want 2", got)
	}
	room.MapsPlayed = map[uint64]int{1: 1, 2: 1, 3: 1}
	if got := nextMap(room, CalculateNextMapRule, nil)[0]; got != 1 {
		t.Errorf("the calculated map after 3, every map played alike, is %d, want the next in order, 1", got)
	}
	if got := matchesPerMap(room); got != 2 {
		t.Errorf("an Assault map is done after %d matches, want 2", got)
	}
	modeEntry["+0xD8"] = []any{jamcodec.Message{"+0x0": uint64(1), "+0x4": uint64(competitiveRulesKey), "+0x6": uint64(0)}}
	if got := matchesPerMap(room); got != 1 {
		t.Errorf("with Competitive Rules an Assault map is done after %d matches, want 1", got)
	}
}

// The Workshop's next map goes first in the snapshot without taking the same map's entries in its other modes with it: the
// client keeps a map once for each mode (mapEntryKey), and keeps the snapshot it is sent.
func TestTheNextMapFirstKeepsItsOtherModes(t *testing.T) {
	entry := func(mapGUID, mode uint64) jamcodec.Message {
		return jamcodec.Message{"+0x138": mapGUID, "+0x0": jamcodec.Message{"+0xB0": mode}}
	}
	inX, inY, other := entry(0x0800000000000001, 1), entry(0x0800000000000001, 2), entry(0x0800000000000002, 1)
	got := nextMapFirst([]any{inX, inY, other}, inY)
	want := []jamcodec.Message{inY, inX, other}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: the map's entry in its other mode was dropped", len(got), len(want))
	}
	for i, e := range got {
		if mapEntryKey(e.(jamcodec.Message)) != mapEntryKey(want[i]) {
			t.Fatalf("entry %d is %v, want %v", i, mapEntryKey(e.(jamcodec.Message)), mapEntryKey(want[i]))
		}
	}
}
