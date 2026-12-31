// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// Opening loot boxes against the real 1.74 catalog.
//
// Every store entry in the hero and account catalogs has a price and an event: 0 for the base pool, 1-6 for a
// seasonal event, -1 for items that never drop from boxes (challenge rewards among them). Icons have no price,
// as the game never sold them, but they drop. Rarity and item type come from the extracted unlock list.

var duplicateCredits = map[string]int{"Common": 5, "Rare": 15, "Epic": 50, "Legendary": 200}

var lootableTypes = map[string]bool{
	"Skin": true, "Emote": true, "VictoryPose": true, "VoiceLine": true, "Spray": true, "HighlightIntro": true, "Icon": true,
}

type rarityOdds struct {
	rarity string
	chance float64
}

// Chance of each rarity for an ordinary slot, and for the one slot that is at least rare. They give the odds
// of the game's own "average chance from containers" screen for a whole box: some common item 99%, rare 94%
// (here 95%), epic 18.5%, legendary 7.5%.
var (
	slotOdds       = []rarityOdds{{"Legendary", 0.0193}, {"Epic", 0.0498}, {"Rare", 0.10}}
	guaranteedOdds = []rarityOdds{{"Legendary", 0.0193}, {"Epic", 0.0498}}
)

const (
	slotsPerBox = 4
	// lowStock: a profile with fewer boxes left is refilled with the starter set.
	lowStock = 5
)

// creditDrop is a currency unlock a slot can give instead of an item. Credits drop in place of an item of the
// same rarity (STUUnlock_Currency 0A5/088B-088D; 500 is the chest full of coins), so a box keeps the rarity
// odds of the game's odds screen. Retail's share of credits in a rarity is not known: here half of the
// legendary slots hold the 500 (as often as a legendary item) and 1 in 20 rare or epic slots holds 50 or 150.
type creditDrop struct {
	guid   uint64
	amount int
}

var creditDrops = map[string]creditDrop{
	"Rare":      {guidname.UnlockCreditsRare, 50},
	"Epic":      {guidname.UnlockCreditsEpic, 150},
	"Legendary": {guidname.UnlockCreditsLegendary, 500},
}

func defaultCreditShare() map[string]float64 {
	return map[string]float64{"Rare": 0.05, "Epic": 0.05, "Legendary": 0.5}
}

// Rand is the random numbers a box uses; *rand.Rand from math/rand/v2 has them.
type Rand interface {
	Float64() float64
	IntN(n int) int
	Shuffle(n int, swap func(i, j int))
}

// Drop is one slot of an opened box.
type Drop struct {
	Hero      uint64
	Unlock    uint64
	Credits   int // credits given for a duplicate
	Order     int
	Highlight int // the event box type for an event slot, else 0
	Duplicate bool
	New       bool
	Rarity    string
	Amount    int // credits given in place of an item; 0 for an item
	IsCredit  bool
}

// BoxOpening is the result of opening one box.
type BoxOpening struct {
	Drops   []Drop
	BoxName string
}

// BoxIDFromRequest is the box id in a client "open box" request.
func BoxIDFromRequest(value content.Message) (uint64, error) {
	outer, ok := value["+0x78"].(content.Message)
	if !ok {
		return 0, errors.New("services: an open box request has no +0x78")
	}
	ids, ok := outer["+0x0"].([]any)
	if !ok || len(ids) == 0 {
		return 0, errors.New("services: an open box request has no box id")
	}
	id, ok := jamcodec.Uint(ids[0])
	if !ok {
		return 0, fmt.Errorf("services: a box id is %v", ids[0])
	}
	return id, nil
}

// BoxResultMessage is message 24305: what the client shows after a box opens.
func BoxResultMessage(boxID [2]uint64, drops []Drop) content.Message {
	items := make([]any, len(drops))
	for i, d := range drops {
		items[i] = content.Message{
			"+0x0": d.Hero, "+0x8": d.Unlock, "+0x10": d.Credits, "+0x14": d.Order, "+0x18": d.Highlight,
			"+0x1C": d.Duplicate, "+0x1D": d.New,
		}
	}
	return content.Message{"+0x78": content.Message{
		"+0x0": items, "+0x18": content.Message{"+0x0": []any{boxID[0], boxID[1]}}, "+0x28": 0,
	}}
}

// LootBoxEngine opens boxes.
type LootBoxEngine struct {
	collection *content.Collection
	rng        Rand
	log        func(format string, args ...any)

	pools     map[poolKey][]uint64
	heroPools map[heroPoolKey][]uint64

	// Set by tests to fix what a box rolls.
	rollRarities func(alwaysLegendary bool) []string
	creditShare  map[string]float64
}

type poolKey struct {
	event  int
	rarity string
}

type heroPoolKey struct{ hero, rarity string }

// NewLootBoxEngine builds the drop pools from the collection's store entries. rng is the source of random
// numbers; log (may be nil) reports pool sizes and refills.
func NewLootBoxEngine(collection *content.Collection, items *catalog.ItemDB, rng Rand, log func(string, ...any)) *LootBoxEngine {
	e := &LootBoxEngine{
		collection: collection, rng: rng, log: log,
		pools: map[poolKey][]uint64{}, heroPools: map[heroPoolKey][]uint64{}, creditShare: defaultCreditShare(),
	}
	e.rollRarities = e.rollSlotRarities
	for _, guid := range collection.StoreGUIDs() {
		entry, _ := collection.StoreEntry(guid)
		event, _ := jamcodec.Int(entry["+0x16"])
		price, _ := jamcodec.Int(entry["+0x14"])
		unlock := items.Get(guid)
		if event < 0 || unlock == nil || !lootableTypes[unlock.Type] {
			continue
		}
		if price <= 0 && unlock.Type != "Icon" {
			continue
		}
		k := poolKey{int(event), unlock.Rarity}
		e.pools[k] = append(e.pools[k], guid)
		if event == 0 && unlock.Hero != "" {
			hk := heroPoolKey{unlock.Hero, unlock.Rarity}
			e.heroPools[hk] = append(e.heroPools[hk], guid)
		}
	}
	if log != nil {
		keys := make([]string, 0, len(e.pools))
		for k, pool := range e.pools {
			keys = append(keys, fmt.Sprintf("%d/%s: %d", k.event, k.rarity, len(pool)))
		}
		sort.Strings(keys)
		log("Loot box pools by event/rarity: %v", keys)
	}
	return e
}

func (e *LootBoxEngine) rollRarity(guaranteed, legendary bool) string {
	if legendary {
		return "Legendary"
	}
	odds := slotOdds
	if guaranteed {
		odds = guaranteedOdds
	}
	roll := e.rng.Float64()
	for _, o := range odds {
		if roll < o.chance {
			return o.rarity
		}
		roll -= o.chance
	}
	if guaranteed {
		return "Rare"
	}
	return "Common"
}

// rollSlotRarities rolls one guaranteed slot and three ordinary ones, in random order.
func (e *LootBoxEngine) rollSlotRarities(alwaysLegendary bool) []string {
	rarities := []string{e.rollRarity(true, alwaysLegendary)}
	for i := 1; i < slotsPerBox; i++ {
		rarities = append(rarities, e.rollRarity(false, false))
	}
	e.rng.Shuffle(len(rarities), func(i, j int) { rarities[i], rarities[j] = rarities[j], rarities[i] })
	return rarities
}

// rollSlotEvents rolls the pool event of each slot. In an event box the first slot is always from the event.
func (e *LootBoxEngine) rollSlotEvents(event int) []int {
	events := make([]int, slotsPerBox)
	for slot := range events {
		if event != 0 && (slot == 0 || e.rng.Float64() < 0.5) {
			events[slot] = event
		}
	}
	return events
}

// rollCredits is the currency a slot gives instead of an item of its rarity, if any. Never in an event slot,
// nor in place of the legendary item a legendary box promises.
func (e *LootBoxEngine) rollCredits(rarity string, slotEvent int, promised bool) (creditDrop, bool) {
	share, ok := e.creditShare[rarity]
	if slotEvent != 0 || promised || !ok {
		return creditDrop{}, false
	}
	if e.rng.Float64() < share {
		return creditDrops[rarity], true
	}
	return creditDrop{}, false
}

// pick is an item of the rarity from the event pool, then the base pool.
//
// Like the real game, it prefers items the player does not own yet. A duplicate only drops when every
// candidate of that rarity is already owned.
func (e *LootBoxEngine) pick(event int, rarity string, isOwned func(uint64) bool) uint64 {
	var pools [][]uint64
	for _, poolEvent := range []int{event, 0} {
		if pool := e.pools[poolKey{poolEvent, rarity}]; len(pool) > 0 {
			pools = append(pools, pool)
		}
	}
	if len(pools) == 0 {
		pools = [][]uint64{e.pools[poolKey{0, "Common"}]}
	}
	for _, pool := range pools {
		var unowned []uint64
		for _, g := range pool {
			if !isOwned(g) {
				unowned = append(unowned, g)
			}
		}
		if len(unowned) > 0 {
			return unowned[e.rng.IntN(len(unowned))]
		}
	}
	return pools[0][e.rng.IntN(len(pools[0]))]
}

// pickHeroItem is an item for a hero's box (the Wrecking Ball box), which only holds that hero's items from the
// base pool. It prefers items the player does not own yet, like pick.
func (e *LootBoxEngine) pickHeroItem(hero, rarity string, isOwned func(uint64) bool) uint64 {
	pool := e.heroPools[heroPoolKey{hero, rarity}]
	var unowned []uint64
	for _, g := range pool {
		if !isOwned(g) {
			unowned = append(unowned, g)
		}
	}
	if len(unowned) > 0 {
		pool = unowned
	}
	return pool[e.rng.IntN(len(pool))]
}

// takeBox removes the box from the profile and returns its type and name. An unknown id opens a standard box.
func takeBox(p *accounts.Profile, boxID uint64) (int, string) {
	for i, box := range p.LootBoxes {
		if uint64(box.ID) == boxID {
			p.LootBoxes = append(p.LootBoxes[:i:i], p.LootBoxes[i+1:]...)
			return box.Type, box.Name
		}
	}
	return 0, "Standard"
}

func (e *LootBoxEngine) refillIfLow(p *accounts.Profile) {
	if len(p.LootBoxes) >= lowStock {
		return
	}
	more, next := catalog.StarterBoxes(p.NextBoxID)
	p.NextBoxID = next
	p.LootBoxes = append(p.LootBoxes, more...)
	if e.log != nil {
		e.log("Box stock was low, added %d boxes", len(more))
	}
}

func countStats(p *accounts.Profile, rarities []string, credits int) {
	if p.Stats == nil {
		p.Stats = map[string]int{}
	}
	p.Stats["boxes_opened"]++
	for _, r := range rarities {
		if r == "Legendary" {
			p.Stats["legendaries_dropped"]++
		}
	}
	p.Stats["credits_earned_from_duplicates"] += credits
}

// Open opens a box: it removes it from the profile, adds the drops and credits, and updates the stats. Without
// refill a low stock stays low. The caller saves the profile.
func (e *LootBoxEngine) Open(boxID uint64, p *accounts.Profile, refill bool) BoxOpening {
	boxType, boxName := takeBox(p, boxID)
	kind, known := catalog.BoxTypeByID(boxType)
	event, hero, legendary := 0, "", false
	if known {
		event, hero, legendary = kind.Event, kind.HeroName, kind.Legend
	}
	rarities := e.rollRarities(legendary)
	events := e.rollSlotEvents(event)
	promised := -1
	if legendary {
		promised = slices.Index(rarities, "Legendary")
	}

	// Worked out once per box: asking the collection for each candidate made a box take seconds.
	box := &openingBox{p: p, owned: e.collection.OwnedSet(p), hero: hero, boxType: boxType}

	var drops []Drop
	credits := 0
	for order, rarity := range rarities {
		slotEvent := events[order]
		if credit, ok := e.rollCredits(rarity, slotEvent, order == promised); ok {
			p.Credits += credit.amount
			drops = append(drops, Drop{Unlock: credit.guid, Order: order, Rarity: rarity, Amount: credit.amount, IsCredit: true})
			continue
		}
		drop := e.dropItem(box, order, rarity, slotEvent)
		credits += drop.Credits
		drops = append(drops, drop)
	}

	p.Credits += credits
	countStats(p, rarities, credits)
	if refill {
		e.refillIfLow(p)
	}
	return BoxOpening{Drops: drops, BoxName: boxName}
}

// openingBox is what the slots of one box share: the profile, the items it owns (growing as the box gives new ones),
// the hero a hero box is for, and the box type.
type openingBox struct {
	p       *accounts.Profile
	owned   map[uint64]bool
	hero    string
	boxType int
}

func (b *openingBox) isOwned(guid uint64) bool { return b.p.UnlockAll || b.owned[guid] }

// dropItem rolls an item for one slot; a new one is added to the profile, a duplicate pays credits.
func (e *LootBoxEngine) dropItem(b *openingBox, order int, rarity string, slotEvent int) Drop {
	var guid uint64
	if b.hero != "" {
		guid = e.pickHeroItem(b.hero, rarity, b.isOwned)
	} else {
		guid = e.pick(slotEvent, rarity, b.isOwned)
	}
	duplicate := b.isOwned(guid)
	dupCredits := 0
	if duplicate {
		dupCredits = duplicateCredits[rarity]
	}
	if !duplicate {
		b.owned[guid] = true
		b.p.UnlockedItems = append(b.p.UnlockedItems, fmt.Sprintf("0x%016X", guid))
	}
	highlight := 0
	if slotEvent != 0 {
		highlight = b.boxType
	}
	heroGUID, _ := e.collection.HeroOf(guid)
	return Drop{
		Hero: heroGUID, Unlock: guid, Credits: dupCredits, Order: order, Highlight: highlight,
		Duplicate: duplicate, New: !duplicate, Rarity: rarity,
	}
}

// OpenAll opens every box in the profile and returns how many were opened and the newly unlocked item GUIDs.
func (e *LootBoxEngine) OpenAll(p *accounts.Profile) (int, []uint64) {
	var granted []uint64
	ids := make([]uint64, len(p.LootBoxes))
	for i, b := range p.LootBoxes {
		ids[i] = uint64(b.ID)
	}
	for _, id := range ids {
		for _, d := range e.Open(id, p, false).Drops {
			if d.New {
				granted = append(granted, d.Unlock)
			}
		}
	}
	return len(ids), granted
}
