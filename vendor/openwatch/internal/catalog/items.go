// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

// Unlock metadata (types, rarity, categories) from data/lobby_items_174.json.
//
// An unlock is guidname.TypeUnlock | index at run time, a hero guidname.TypeHero | index and a skin theme
// guidname.TypeSkinTheme | index.

// Unlock is one cosmetic item.
type Unlock struct {
	GUID       uint64
	Type       string
	Rarity     string
	Hero       string // the owner hero's name; empty for items that belong to no hero
	Source     string // the group the item is listed in: LevelUnlocks, LootBoxesUnlocks, OtherUnlocks, ...
	BoxType    string // for a loot box item: the box's event ("Base", "Winter", ...)
	Categories []string
	SkinTheme  uint64 // for a skin: the skin theme GUID the client loads to show it
	Pair       uint64 // for a paired league team skin: the companion skin of the same hero and team that unlocks with it
	Golden     bool   // a hero's golden weapon
}

// ItemDB holds all cosmetic unlocks and heroes of the client, by GUID.
type ItemDB struct {
	Unlocks       map[uint64]*Unlock
	HeroNames     map[uint64]string
	HeroClasses   map[uint64]string // "Tank", "Damage" or "Support"
	TeamSkinPairs map[uint64]uint64

	order     []uint64 // unlocks in the order of the data file
	heroOrder []uint64
}

// itemsFile is the data file: each unlock is a row of the columns named in the file.
type itemsFile struct {
	Heroes  [][3]string       `json:"heroes"` // GUID, name, role
	Columns []string          `json:"columns"`
	Unlocks []json.RawMessage `json:"unlocks"`
}

var itemColumns = []string{"guid", "type", "rarity", "hero", "source", "box", "categories", "theme", "pair", "golden"}

// LoadItems reads data/lobby_items_174.json in dataDir. A missing file counts as empty.
func LoadItems(dataDir string) (*ItemDB, error) {
	db := &ItemDB{
		Unlocks:       map[uint64]*Unlock{},
		HeroNames:     map[uint64]string{},
		HeroClasses:   map[uint64]string{},
		TeamSkinPairs: map[uint64]uint64{},
	}
	var file itemsFile
	found, err := jsonx.ReadFile(filepath.Join(dataDir, "lobby_items_174.json"), &file)
	if err != nil || !found {
		return db, err
	}
	for _, h := range file.Heroes {
		id, err := guid.Parse(h[0])
		if err != nil {
			return nil, fmt.Errorf("catalog: hero %q: %w", h[0], err)
		}
		if _, seen := db.HeroNames[id]; !seen {
			db.heroOrder = append(db.heroOrder, id)
		}
		db.HeroNames[id], db.HeroClasses[id] = h[1], h[2]
	}
	if strings.Join(file.Columns, ",") != strings.Join(itemColumns, ",") {
		return nil, fmt.Errorf("catalog: the items file has the columns %v", file.Columns)
	}
	for i, raw := range file.Unlocks {
		u, err := readUnlock(raw)
		if err != nil {
			return nil, fmt.Errorf("catalog: unlock %d: %w", i, err)
		}
		if _, seen := db.Unlocks[u.GUID]; seen {
			continue
		}
		db.Unlocks[u.GUID] = u
		db.order = append(db.order, u.GUID)
		if u.Pair != 0 {
			db.TeamSkinPairs[u.GUID] = u.Pair
		}
	}
	return db, nil
}

func readUnlock(raw json.RawMessage) (*Unlock, error) {
	var (
		id, kind, rarity, hero, source, box, theme, pair string
		categories                                       []string
		golden                                           bool
	)
	row := []any{&id, &kind, &rarity, &hero, &source, &box, &categories, &theme, &pair, &golden}
	if err := json.Unmarshal(raw, &row); err != nil {
		return nil, err
	}
	if len(row) != len(itemColumns) {
		return nil, fmt.Errorf("a row of %d values", len(row))
	}
	u := &Unlock{Type: kind, Rarity: rarity, Hero: hero, Source: source, BoxType: box, Categories: categories, Golden: golden}
	var err error
	if u.GUID, err = guid.Parse(id); err != nil {
		return nil, err
	}
	if !IsType(u.GUID, guidname.TypeUnlock) {
		return nil, fmt.Errorf("%s is not an unlock", id)
	}
	if u.Rarity == "" {
		u.Rarity = "Common"
	}
	if u.Categories == nil {
		u.Categories = []string{}
	}
	for _, link := range []struct {
		text string
		to   *uint64
	}{{theme, &u.SkinTheme}, {pair, &u.Pair}} {
		if link.text == "" {
			continue
		}
		if *link.to, err = guid.Parse(link.text); err != nil {
			return nil, err
		}
	}
	return u, nil
}

// All returns every unlock in the order of the data file. Some lists the lobby builds follow that order.
func (db *ItemDB) All() []*Unlock {
	out := make([]*Unlock, len(db.order))
	for i, guid := range db.order {
		out[i] = db.Unlocks[guid]
	}
	return out
}

// Get returns the unlock with this GUID, or nil.
func (db *ItemDB) Get(guid uint64) *Unlock { return db.Unlocks[guid] }

// Describe is a readable line for logs.
func (db *ItemDB) Describe(guid uint64) string {
	u := db.Unlocks[guid]
	if u == nil {
		return fmt.Sprintf("0x%016X", guid)
	}
	owner := ""
	if u.Hero != "" {
		owner = u.Hero + " "
	}
	return fmt.Sprintf("%s%s 0x%016X (%s)", owner, u.Type, guid, u.Rarity)
}

// HeroName is the hero's name, or its GUID in hex for one the data does not know.
func (db *ItemDB) HeroName(heroGUID uint64) string {
	if name, ok := db.HeroNames[heroGUID]; ok {
		return name
	}
	return fmt.Sprintf("0x%016X", heroGUID)
}

// HeroByName finds a hero by name, ignoring case and surrounding spaces.
func (db *ItemDB) HeroByName(name string) (uint64, bool) {
	wanted := strings.ToLower(strings.TrimSpace(name))
	for _, guid := range db.heroOrder {
		if strings.ToLower(db.HeroNames[guid]) == wanted {
			return guid, true
		}
	}
	return 0, false
}
