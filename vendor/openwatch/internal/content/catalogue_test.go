// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
)

func TestTheNamesOfTheItemKinds(t *testing.T) {
	for text, want := range map[string]string{"Voice Line": "VoiceLine", "voice_line": "VoiceLine", "VoiceLine": "VoiceLine", " SKIN ": "Skin",
		"frame": "PortraitFrame", "portrait-frame": "PortraitFrame", "hat": "", "": ""} {
		if got, ok := KindType(text); got != want || ok != (want != "") {
			t.Errorf("%q is the type %q (%v), want %q", text, got, ok, want)
		}
	}
	for itemType, want := range map[string]string{"PortraitFrame": "frame", "LootBox": "LootBox"} {
		if got := KindName(itemType); got != want {
			t.Errorf("%s is called %q, want %q", itemType, got, want)
		}
	}
}

func itemIDs(items []*catalog.Unlock) []uint64 {
	var out []uint64
	for _, item := range items {
		out = append(out, item.GUID)
	}
	return out
}

// notOwned are the items among those chosen that a profile lacks.
func notOwned(c *Collection, p *accounts.Profile, f Filter) []uint64 {
	owned := c.OwnedSet(p)
	return slices.DeleteFunc(itemIDs(c.Select(f)), func(guid uint64) bool { return owned[guid] })
}

func TestSelectingItems(t *testing.T) {
	c := newFixture(t).content.Collection
	all := c.Select(Filter{})
	if len(all) == 0 || len(all) > len(c.storeEntries.keys) {
		t.Fatalf("%d items of %d entries", len(all), len(c.storeEntries.keys))
	}
	var skins, account []uint64
	for _, item := range all {
		if c.ListHero(item.GUID) == guidname.HeroTracer && item.Type == "Skin" {
			skins = append(skins, item.GUID)
		}
		if c.ListHero(item.GUID) == 0 {
			account = append(account, item.GUID)
		}
	}
	if got := itemIDs(c.Select(Filter{Hero: guidname.HeroTracer, OnlyHero: true, Kind: "Skin"})); len(skins) == 0 || !slices.Equal(got, skins) {
		t.Errorf("%d skins of the hero, want these %d in the list's order", len(got), len(skins))
	}
	if got := itemIDs(c.Select(Filter{OnlyHero: true})); len(account) == 0 || !slices.Equal(got, account) {
		t.Errorf("%d items of the account's own list, want %d", len(got), len(account))
	}
	if got := itemIDs(c.Select(Filter{Items: map[uint64]bool{skins[1]: true, skins[0]: true, 1: true}})); !slices.Equal(got, skins[:2]) {
		t.Errorf("the named items are %X, want %X", got, skins[:2])
	}
}

func TestGivingItems(t *testing.T) {
	c := newFixture(t).content.Collection
	p := accounts.Default()
	missing := notOwned(c, p, Filter{Hero: guidname.HeroTracer, OnlyHero: true, Kind: "Skin"})
	all := itemIDs(c.Select(Filter{Hero: guidname.HeroTracer, OnlyHero: true, Kind: "Skin"}))
	got := c.Give(p, all)
	if len(got) == 0 || !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(missing))) {
		t.Errorf("%d items were given, want the %d that were missing", len(got), len(missing))
	}
	owned := c.OwnedSet(p)
	for _, guid := range all {
		if !owned[guid] {
			t.Errorf("the account does not own %X", guid)
		}
	}
	before := p.Clone()
	if got := c.Give(p, all); len(got) != 0 || !reflect.DeepEqual(p, before) {
		t.Errorf("the second time %d items were given", len(got))
	}

	spray := notOwned(c, p, Filter{Kind: "Spray"})[0]
	if got := c.Give(p, []uint64{guidname.TypeUnlock | 0xFFFFFF, spray, spray}); !slices.Equal(got, []uint64{spray}) {
		t.Errorf("an unknown item and one item twice gave %X, want %X", got, spray)
	}
	p = accounts.Default()
	p.UnlockAll = true
	if got := c.Give(p, all); len(got) != 0 || len(p.UnlockedItems) != 0 {
		t.Errorf("an account that has everything was given %X", got)
	}
}

func TestALeagueSkinComesWithItsPartner(t *testing.T) {
	c := newFixture(t).content.Collection
	for _, item := range c.Select(Filter{Kind: "Skin"}) {
		if item.Pair == 0 {
			continue
		}
		p := accounts.Default()
		if got, want := c.Give(p, []uint64{item.GUID, item.Pair}), []uint64{item.GUID, item.Pair}; !slices.Equal(got, want) {
			t.Errorf("giving %X gave %X, want %X", item.GUID, got, want)
		}
		if got, want := c.Give(accounts.Default(), []uint64{item.GUID}), []uint64{item.GUID, item.Pair}; !slices.Equal(got, want) {
			t.Errorf("giving %X gave %X, want %X", item.GUID, got, want)
		}
		return
	}
	t.Fatal("no league skin is in the catalogue")
}

func TestTakingItems(t *testing.T) {
	c := newFixture(t).content.Collection
	p := accounts.Default()
	missing := notOwned(c, p, Filter{Hero: guidname.HeroTracer, OnlyHero: true, Kind: "Spray"})
	started := c.defaultHeroOwned[guidname.HeroTracer][0]
	c.Give(p, missing[2:3])
	before := p.Clone()

	c.Give(p, missing[:2])
	taken, kept := c.Take(p, []uint64{missing[0], started, missing[1], missing[0], missing[3]})
	if !slices.Equal(taken, missing[:2]) || !slices.Equal(kept, []uint64{started}) {
		t.Errorf("taken %X and kept %X, want %X and %X", taken, kept, missing[:2], started)
	}
	if !reflect.DeepEqual(p, before) {
		t.Errorf("the unlocks are %v, want %v as before the gift", p.UnlockedItems, before.UnlockedItems)
	}

	p.UnlockAll = true
	before = p.Clone()
	if taken, kept := c.Take(p, missing[:3]); len(taken) != 0 || !slices.Equal(kept, missing[:3]) || !reflect.DeepEqual(p, before) {
		t.Errorf("from an account that has everything: taken %X, kept %X", taken, kept)
	}
}

// An item that is taken comes off the hero that wears it. What the hero wears besides stays.
func TestATakenItemIsNoLongerWorn(t *testing.T) {
	c := newFixture(t).content.Collection
	const hero = guidname.HeroTracer
	p := accounts.Default()
	give := func(kind string, n int) []uint64 {
		t.Helper()
		items := notOwned(c, p, Filter{Hero: hero, OnlyHero: true, Kind: kind})[:n]
		c.Give(p, items)
		return items
	}
	skin, sprays, emote, icon := give("Skin", 1)[0], give("Spray", 2), give("Emote", 1)[0], give("Icon", 1)[0]
	tracer, other := guidText(hero), guidText(guidname.HeroReaper)
	sprayRing, emoteRing := listSlotByType["Spray"], listSlotByType["Emote"]
	p.IconGUID = accounts.GUID(icon)
	small := strings.ToLower(guidText(emote))
	p.Loadouts = map[string]map[string]any{
		tracer: {slotByType["Skin"]: guidText(skin), sprayRing: []any{guidText(sprays[0]), guidText(sprays[1])}, emoteRing: []any{small}},
		other:  {emoteRing: []any{}},
		"idle": {},
	}
	want := map[string]map[string]any{tracer: {sprayRing: []any{guidText(sprays[1])}}, other: {emoteRing: []any{}}, "idle": {}}
	if taken, _ := c.Take(p, []uint64{skin, sprays[0], emote, icon}); len(taken) != 4 {
		t.Fatalf("taken %X", taken)
	}
	if !reflect.DeepEqual(p.Loadouts, want) {
		t.Errorf("the heroes wear %v, want %v", p.Loadouts, want)
	}
	if p.IconGUID != guidname.UnlockDefaultIcon {
		t.Errorf("the icon is %X", uint64(p.IconGUID))
	}
	c.Take(p, sprays[1:])
	if _, ok := p.Loadouts[tracer]; ok {
		t.Errorf("a hero that wears nothing of its own has the entry %v", p.Loadouts[tracer])
	}
}

func TestTheChosenFrameCanBeTaken(t *testing.T) {
	c := newFixture(t).content.Collection
	p := accounts.Default()
	frame := notOwned(c, p, Filter{Kind: "PortraitFrame"})[0]
	c.Give(p, []uint64{frame})
	p.FrameGUID = accounts.GUID(frame)
	if taken, kept := c.Take(p, []uint64{frame}); !slices.Equal(taken, []uint64{frame}) || len(kept) != 0 {
		t.Errorf("taken %X, kept %X", taken, kept)
	}
	if p.FrameGUID != 0 || c.Owns(p, frame) {
		t.Errorf("the frame is still chosen (%X) or owned", uint64(p.FrameGUID))
	}
}

// An item of the starting set stays, so its entry in the unlocks and on the hero stay too.
func TestAnItemOfTheStartStaysAsItIs(t *testing.T) {
	c := newFixture(t).content.Collection
	p := accounts.Default()
	start := c.defaultHeroOwned[guidname.HeroTracer]
	item := start[slices.IndexFunc(start, func(guid uint64) bool { return c.ItemType(guid) == "Skin" })]
	p.ChangeUnlocks([]uint64{item}, false)
	p.Loadouts = map[string]map[string]any{guidText(guidname.HeroTracer): {slotByType["Skin"]: guidText(item)}}
	before := p.Clone()
	if taken, kept := c.Take(p, []uint64{item}); len(taken) != 0 || !slices.Equal(kept, []uint64{item}) || !reflect.DeepEqual(p, before) {
		t.Errorf("taken %X, kept %X, the profile has %v and wears %v", taken, kept, p.UnlockedItems, p.Loadouts)
	}
}
