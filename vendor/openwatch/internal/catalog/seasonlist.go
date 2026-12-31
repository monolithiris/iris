// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// data/lobby_seasons_174.json: the competitive season list the ranked state (36300 +0x98) carries, one object per
// competitive card (0C7) under "cards", in the order the list goes out:
//
//	"name", "description" text ids (07C, written 0x0DE...) the client shows for the season: Competitive Play's
//	                       "WELCOME TO" notice prints the name; 0 for a card without them
//	"dates" four UTC times, the entry's +0x20 (start), +0x28, +0x30 (end) and +0x38
//	"tiers" the reward tiers (+0x0): the unlocks of each and its lowest and highest rating
//	"maps" the card's maps (+0xD8)
//	"lists" the other id lists by field offset: +0x50 and +0x68 each an icon and a spray of the
//	                       Competitive category; +0x80, +0x98 and +0xC0 hold hero (075) and map ids
//	"ids", "numbers", "flags" the other single fields by offset (+0xB0 and +0xB8; +0x110 and +0x114, 50 and 10
//	                       on most cards, 25 and 5 on the role queue seasons; +0x11C); an id left out is 0
//	"unlisted" true for a card the state's card list (+0xC8) leaves out
//
// The season number (+0x118) and the parent and child cards (+0xF0, +0xF8) are the queue table's.

package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

const seasonListFile = "lobby_seasons_174.json"

// SeasonTier is one reward tier of a season: its unlocks and the ratings it spans.
type SeasonTier struct {
	Unlocks   []uint64
	Low, High int
}

// SeasonCard is one competitive card's entry of the season list.
type SeasonCard struct {
	Card              uint64
	Name, Description uint64   // text ids (07C)
	Dates             [4]int64 // Unix seconds of +0x20, +0x28, +0x30 and +0x38
	Tiers             []SeasonTier
	Maps              []uint64
	Lists             map[uint32][]uint64 // by field offset
	IDs               map[uint32]uint64   // by field offset
	Numbers           map[uint32]int      // by field offset
	Flags             map[uint32]bool     // by field offset
	Unlisted          bool
}

// The entry's date fields, in the order of SeasonCard.Dates.
const (
	SeasonStart = 0
	SeasonEnd   = 2
)

type seasonCardJSON struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Dates       []string `json:"dates"`
	Tiers       []struct {
		Unlocks []string `json:"unlocks"`
		Low     int      `json:"low"`
		High    int      `json:"high"`
	} `json:"tiers"`
	Maps     []string            `json:"maps"`
	Lists    map[string][]string `json:"lists"`
	IDs      map[string]string   `json:"ids"`
	Numbers  map[string]int      `json:"numbers"`
	Flags    map[string]bool     `json:"flags"`
	Unlisted bool                `json:"unlisted"`
}

// LoadSeasonList reads the competitive season list, in file order. A missing file means none.
func LoadSeasonList(dataDir string) ([]SeasonCard, error) {
	var file struct {
		Cards jsonx.Object `json:"cards"`
	}
	found, err := jsonx.ReadFile(filepath.Join(dataDir, seasonListFile), &file)
	if err != nil || !found {
		return nil, err
	}
	out := make([]SeasonCard, 0, len(file.Cards))
	for _, m := range file.Cards {
		card, err := parseSeasonCard(m.Key, m.Value)
		if err != nil {
			return nil, fmt.Errorf("catalog: season card %s: %w", m.Key, err)
		}
		out = append(out, card)
	}
	return out, nil
}

func parseSeasonCard(key string, raw json.RawMessage) (SeasonCard, error) {
	var in seasonCardJSON
	if err := json.Unmarshal(raw, &in); err != nil {
		return SeasonCard{}, err
	}
	var c SeasonCard
	var err error
	if c.Card, err = guid.Parse(key); err != nil {
		return c, err
	}
	if c.Name, err = guid.Parse(in.Name); err != nil {
		return c, fmt.Errorf("name: %w", err)
	}
	if c.Description, err = guid.Parse(in.Description); err != nil {
		return c, fmt.Errorf("description: %w", err)
	}
	if len(in.Dates) != len(c.Dates) {
		return c, fmt.Errorf("%d dates, want %d", len(in.Dates), len(c.Dates))
	}
	for i, text := range in.Dates {
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return c, fmt.Errorf("date %d: %w", i, err)
		}
		c.Dates[i] = at.Unix()
	}
	for _, t := range in.Tiers {
		unlocks, err := parseGUIDs(t.Unlocks)
		if err != nil {
			return c, fmt.Errorf("tier unlocks: %w", err)
		}
		c.Tiers = append(c.Tiers, SeasonTier{Unlocks: unlocks, Low: t.Low, High: t.High})
	}
	if c.Maps, err = parseGUIDs(in.Maps); err != nil {
		return c, fmt.Errorf("maps: %w", err)
	}
	c.Lists = map[uint32][]uint64{}
	for off, ids := range in.Lists {
		n, err := parseOffset(off)
		if err != nil {
			return c, err
		}
		if c.Lists[n], err = parseGUIDs(ids); err != nil {
			return c, fmt.Errorf("list %s: %w", off, err)
		}
	}
	c.IDs = map[uint32]uint64{}
	for off, id := range in.IDs {
		n, err := parseOffset(off)
		if err != nil {
			return c, err
		}
		if c.IDs[n], err = guid.Parse(id); err != nil {
			return c, fmt.Errorf("id %s: %w", off, err)
		}
	}
	if c.Numbers, err = byOffset(in.Numbers); err != nil {
		return c, err
	}
	if c.Flags, err = byOffset(in.Flags); err != nil {
		return c, err
	}
	c.Unlisted = in.Unlisted
	return c, nil
}

func parseGUIDs(texts []string) ([]uint64, error) {
	out := make([]uint64, len(texts))
	for i, text := range texts {
		g, err := guid.Parse(text)
		if err != nil {
			return nil, err
		}
		out[i] = g
	}
	return out, nil
}

// parseOffset reads a field offset written "0x50".
func parseOffset(text string) (uint32, error) {
	hex, ok := strings.CutPrefix(text, "0x")
	if !ok {
		return 0, fmt.Errorf("field offset %q has no 0x", text)
	}
	n, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("field offset %q: %w", text, err)
	}
	return uint32(n), nil
}

func byOffset[T any](in map[string]T) (map[uint32]T, error) {
	out := make(map[uint32]T, len(in))
	for off, v := range in {
		n, err := parseOffset(off)
		if err != nil {
			return nil, err
		}
		out[n] = v
	}
	return out, nil
}

// DateSeconds is a packed game date (teStructuredDataDateAndTime) in Unix seconds. A season card's asset and message 36300 hold
// their dates so, and content.STUDatetime writes them. From the high end: the years after 2000 (bit 36 up), then month, day, hour,
// minute and second.
func DateSeconds(value uint64) int64 {
	year := int(value >> 36)
	month := int(value >> 32 & 0xF)
	day := int(value >> 27 & 0x1F)
	hour := int(value >> 22 & 0x1F)
	minute := int(value >> 16 & 0x3F)
	second := int(value >> 10 & 0x3F)
	return time.Date(2000+year, time.Month(month), day, hour, minute, second, 0, time.UTC).Unix()
}
