// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

// GameHero is a hero the game server can play.
type GameHero struct {
	GUID uint64 // the 075 hero
	Name string
	Role string // "Tank", "Damage" or "Support"
	Body uint64 // the 003 entity the client plays as (the hero's m_gameplayEntity)
	// DefaultTheme is the first theme in STUHero.m_skinThemes.
	DefaultTheme uint64
	// Fallback marks the hero a player starts as whose hand-off names no hero of the table (Fallback).
	Fallback bool
	// NPC is a hero record outside the playable roster (a training or mission character): the hero select shows
	// none, and a player or a bot can be one.
	NPC bool
	// NoMover marks an NPC whose body has no character mover (the Gunship, the Boat): a bot can be it, a player cannot.
	NoMover bool
	// ByDifficulty marks an NPC whose stats the game gives per mission difficulty.
	ByDifficulty bool
	// Images is the hero record's image table (STUHero m_portraits: STUHeroPortrait {m_id, m_texture}, the 32-byte entries at
	// record +0xe0 that client 0xda0860 scans by m_id), m_id to m_texture.
	Images map[uint64]uint64
}

// GameHeroes are the heroes of data/game_heroes_174.json, in file order.
type GameHeroes struct {
	list   []GameHero
	byGUID map[uint64]GameHero
}

// LoadGameHeroes reads the hero table of the game server.
func LoadGameHeroes(dataDir string) (*GameHeroes, error) {
	var table jsonx.Object
	if _, err := jsonx.ReadFile(filepath.Join(dataDir, "game_heroes_174.json"), &table); err != nil {
		return nil, err
	}
	h := &GameHeroes{byGUID: map[uint64]GameHero{}}
	for _, m := range table {
		var entry struct {
			Name         string            `json:"name"`
			Class        string            `json:"class"`
			Body         string            `json:"body"`
			Fallback     bool              `json:"fallback"`
			DefaultTheme string            `json:"default_theme"`
			Images       map[string]string `json:"images"`
		}
		if err := json.Unmarshal(m.Value, &entry); err != nil {
			return nil, fmt.Errorf("hero %s: %w", m.Key, err)
		}
		id, err := guid.Parse(m.Key)
		if err != nil {
			return nil, fmt.Errorf("hero %s: %w", m.Key, err)
		}
		body, err := guid.Parse(entry.Body)
		if err != nil {
			return nil, fmt.Errorf("hero %s body: %w", m.Key, err)
		}
		hero := GameHero{GUID: id, Name: entry.Name, Role: entry.Class, Body: body, Fallback: entry.Fallback}
		if entry.DefaultTheme != "" {
			theme, err := guid.Parse(entry.DefaultTheme)
			if err != nil {
				return nil, fmt.Errorf("hero %s default theme: %w", m.Key, err)
			}
			hero.DefaultTheme = theme
		}
		for key, texture := range entry.Images {
			k, err := guid.Parse(key)
			if err != nil {
				return nil, fmt.Errorf("hero %s image %s: %w", m.Key, key, err)
			}
			t, err := guid.Parse(texture)
			if err != nil {
				return nil, fmt.Errorf("hero %s image %s: %w", m.Key, key, err)
			}
			if hero.Images == nil {
				hero.Images = map[uint64]uint64{}
			}
			hero.Images[k] = t
		}
		if _, seen := h.byGUID[id]; !seen {
			h.list = append(h.list, hero)
		} else {
			for i := range h.list {
				if h.list[i].GUID == id {
					h.list[i] = hero
				}
			}
		}
		h.byGUID[id] = hero
	}
	return h, nil
}

// All lists the heroes in file order.
func (h *GameHeroes) All() []GameHero { return append([]GameHero(nil), h.list...) }

// Fallback is the hero a player starts as whose hand-off names no hero of the table: the one the table marks, else its first.
// The mark is a hand value (the hero specs' fallbackHero, moved into the roster): the game's own default, what the hero
// select shows before a pick, is not read (UNKNOWN; task: read the lobby's or the mode's default hero in the install).
func (h *GameHeroes) Fallback() GameHero {
	for _, hero := range h.list {
		if hero.Fallback {
			return hero
		}
	}
	if len(h.list) == 0 {
		return GameHero{}
	}
	return h.list[0]
}

// Get returns the hero with this GUID.
func (h *GameHeroes) Get(guid uint64) (GameHero, bool) {
	hero, ok := h.byGUID[guid]
	return hero, ok
}

// plain keeps the lower case letters and digits of a name, so "Torbjörn", "torbjorn" and "T.orbjörn" meet.
func plain(text string) string {
	text = strings.NewReplacer("ö", "o", "ú", "u").Replace(strings.ToLower(text))
	var b strings.Builder
	for _, c := range text {
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Find returns a unique hero by name, name prefix, full GUID or three hex digits from the end of its GUID. An ambiguous
// selector never chooses a hero arbitrarily.
func (h *GameHeroes) Find(text string) (GameHero, bool) {
	matches := h.Match(text)
	if len(matches) == 1 {
		return matches[0], true
	}
	return GameHero{}, false
}

// Match returns the exact name matches first, else the hero of a full GUID, else the heroes whose GUID ends in the three
// hex digits, else the heroes whose name starts with the text, in table order so replies are stable.
func (h *GameHeroes) Match(text string) []GameHero {
	wanted := plain(text)
	if wanted == "" {
		return nil
	}
	var exact []GameHero
	for _, hero := range h.list {
		if plain(hero.Name) == wanted {
			exact = append(exact, hero)
		}
	}
	if len(exact) != 0 {
		return exact
	}
	if id, err := guid.Parse(strings.TrimSpace(text)); err == nil {
		if hero, ok := h.Get(id); ok {
			return []GameHero{hero}
		}
	}
	short := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "0x")
	var starts []GameHero
	if id, err := strconv.ParseUint(short, 16, 12); len(short) == 3 && err == nil {
		for _, hero := range h.list {
			if hero.GUID&0xFFF == id {
				starts = append(starts, hero)
			}
		}
		if len(starts) != 0 {
			return starts
		}
	}
	for _, hero := range h.list {
		if strings.HasPrefix(plain(hero.Name), wanted) {
			starts = append(starts, hero)
		}
	}
	return starts
}

// WithSpawnable is the table with the spawnable records added after the playable heroes: a record whose GUID the table has
// keeps the table's hero, any other is added as an NPC. The playable table stays what the hero select and the match's
// own heroes read; this one is what a bot is made from.
func (h *GameHeroes) WithSpawnable(records []GameHero) *GameHeroes {
	all := h.All()
	for _, r := range records {
		if _, known := h.Get(r.GUID); known {
			continue
		}
		r.NPC = true
		all = append(all, r)
	}
	return NewGameHeroes(all)
}

// NewGameHeroes is a hero table of the given heroes, in order (a later hero with the same GUID replaces an earlier one).
func NewGameHeroes(heroes []GameHero) *GameHeroes {
	h := &GameHeroes{byGUID: map[uint64]GameHero{}}
	for _, hero := range heroes {
		if _, seen := h.byGUID[hero.GUID]; !seen {
			h.list = append(h.list, hero)
		} else {
			for i := range h.list {
				if h.list[i].GUID == hero.GUID {
					h.list[i] = hero
				}
			}
		}
		h.byGUID[hero.GUID] = hero
	}
	return h
}
