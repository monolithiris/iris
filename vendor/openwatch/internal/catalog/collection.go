// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

// The client's own unlock lists, from data/lobby_collection_174.json: each hero's list in the order of its
// progression record (the hero's m_heroProgression, an 0EA STUProgressionUnlocks), and the account-wide list (icons, portrait frames and general sprays that no hero's list
// names). Each entry has the class of its unlock record, which decides the hero record's field it is worn in, and
// flags.

// Unlock classes (the hash of the unlock record's class).
const (
	ClassSkin      = "e05e4446"
	ClassIntro     = "8e77e8a1" // a highlight intro
	ClassPose      = "c6a72877" // a victory pose
	ClassWeapon    = "c23f89eb"
	ClassSpray     = "84515d93"
	ClassVoiceLine = "8a9d1f89"
	ClassEmote     = "0b517d2e"
	ClassIcon      = "54bc2188" // a player icon: account-wide, even when a hero's list names it
	ClassFrame     = "6fe91269" // a portrait frame
)

// Flags of an entry.
const (
	FlagWorn   = 1 // worn at the start: the first of its class in the hero's starting set
	FlagOwned  = 4 // owned at the start, not worn
	FlagDev    = 8 // a development team record
	startOwned = FlagWorn | FlagOwned
)

// CollectionEntry is one unlock of a list.
type CollectionEntry struct {
	GUID  uint64
	Class string
	Flags int
	Level int // a portrait frame's: the level that shows it; 0 otherwise
}

// StartOwned reports whether every account owns the entry from the start.
func (e CollectionEntry) StartOwned() bool { return e.Flags&startOwned != 0 }

// HeroList is one hero's unlock list.
type HeroList struct {
	Hero    uint64
	Unlocks []CollectionEntry
}

// CollectionData is the heroes' lists, in the client's order, and the account-wide list.
type CollectionData struct {
	Heroes  []HeroList
	Account []CollectionEntry
}

// LoadCollection reads data/lobby_collection_174.json in dataDir. A missing file means no lists.
func LoadCollection(dataDir string) (*CollectionData, error) {
	var file struct {
		Heroes []struct {
			Hero    string            `json:"hero"`
			Unlocks []json.RawMessage `json:"unlocks"`
		} `json:"heroes"`
		Account []json.RawMessage `json:"account"`
	}
	data := &CollectionData{}
	found, err := jsonx.ReadFile(filepath.Join(dataDir, "lobby_collection_174.json"), &file)
	if err != nil || !found {
		return data, err
	}
	for _, h := range file.Heroes {
		hero, err := guid.Parse(h.Hero)
		if err != nil || !IsType(hero, guidname.TypeHero) {
			return nil, fmt.Errorf("catalog: collection hero %q", h.Hero)
		}
		list := HeroList{Hero: hero}
		for _, raw := range h.Unlocks {
			e, err := readEntry(raw, false)
			if err != nil {
				return nil, fmt.Errorf("catalog: collection of %s: %w", h.Hero, err)
			}
			list.Unlocks = append(list.Unlocks, e)
		}
		data.Heroes = append(data.Heroes, list)
	}
	for _, raw := range file.Account {
		e, err := readEntry(raw, true)
		if err != nil {
			return nil, fmt.Errorf("catalog: account collection: %w", err)
		}
		data.Account = append(data.Account, e)
	}
	return data, nil
}

// readEntry reads [unlock, class, flags] or, in the account list, [unlock, class, flags, level].
func readEntry(raw json.RawMessage, withLevel bool) (CollectionEntry, error) {
	var (
		id, class    string
		flags, level int
	)
	row := []any{&id, &class, &flags}
	if withLevel {
		row = append(row, &level)
	}
	want := len(row)
	if err := json.Unmarshal(raw, &row); err != nil {
		return CollectionEntry{}, err
	}
	if len(row) != want {
		return CollectionEntry{}, fmt.Errorf("an entry of %d values", len(row))
	}
	n, err := guid.Parse(id)
	if err != nil || !IsType(n, guidname.TypeUnlock) {
		return CollectionEntry{}, fmt.Errorf("%q is not an unlock", id)
	}
	return CollectionEntry{GUID: n, Class: class, Flags: flags, Level: level}, nil
}

// Preload is the login's preload lists (20505), in the client registry's order.
type Preload struct {
	Heroes     []uint64 // 02E
	SkinThemes []uint64 // 0A5
	MapHeaders []uint64 // 079
}

// LoadPreload reads data/lobby_preload_174.json in dataDir. A missing file means empty lists.
func LoadPreload(dataDir string) (*Preload, error) {
	var file struct {
		Heroes     []string `json:"heroes"`
		SkinThemes []string `json:"skin_themes"`
		MapHeaders []string `json:"map_headers"`
	}
	p := &Preload{}
	found, err := jsonx.ReadFile(filepath.Join(dataDir, "lobby_preload_174.json"), &file)
	if err != nil || !found {
		return p, err
	}
	for _, list := range []struct {
		texts []string
		kind  uint64
		out   *[]uint64
	}{{file.Heroes, guidname.TypeHero, &p.Heroes}, {file.SkinThemes, guidname.TypeSkinTheme, &p.SkinThemes}, {file.MapHeaders, guidname.TypeMapHeader, &p.MapHeaders}} {
		for _, text := range list.texts {
			n, err := guid.Parse(text)
			if err != nil || !IsType(n, list.kind) {
				return nil, fmt.Errorf("catalog: preload entry %q", text)
			}
			*list.out = append(*list.out, n)
		}
	}
	return p, nil
}

// IsType reports whether a GUID has the type of base, its top twelve bits.
func IsType(guid, base uint64) bool { return guid>>52 == base>>52 }
