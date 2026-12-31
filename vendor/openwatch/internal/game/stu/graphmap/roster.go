// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// ExtraBody is a body a player can move into though no hero record has it as its gameplay entity, and the hero it belongs to. The
// install does not say which bodies these are: one of them comes from a graph its hero runs, others belong to the records of heroes
// nobody plays and are placed by a map's spawners. A small data file lists them (ReadExtraBodies).
type ExtraBody struct {
	Body, Hero uint64
}

// Roster gives the playable bodies: the playable heroes' in the order of their GUIDs, each with the body its record names, then the
// extra bodies in their own order. A hero's name is the text of m_externalName in the install's locale.
//
// HYPOTHESIS: a hero record (075) is a playable hero's when m_isPlaytestReady is set. All 32 heroes of the shipped hero list have it
// and the 23 other records do not; a hero of the game's list without it would refute this.
func (m *Mapper) Roster(src Source, extra []ExtraBody) ([]Hero, error) {
	var out []Hero
	ids := src.OfType(TypeHero)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		doc, err := m.decode(src, id)
		if err != nil || len(doc.Instances) == 0 {
			return nil, fmt.Errorf("hero %016X: %v", id, err)
		}
		v, root := m.newView(doc), doc.Instances[0]
		if v.number(root, stuname.M_isPlaytestReady, 0) == 0 {
			continue
		}
		body := v.ref(root, "m_gameplayEntity")
		if body == 0 {
			return nil, fmt.Errorf("hero %016X is playable and has no gameplay entity", id)
		}
		out = append(out, Hero{GUID: id, Name: m.heroName(src, v, root), Body: body})
	}
	for _, e := range extra {
		doc, err := m.decode(src, e.Hero)
		if err != nil || len(doc.Instances) == 0 {
			return nil, fmt.Errorf("extra body %016X: hero %016X: %v", e.Body, e.Hero, err)
		}
		out = append(out, Hero{GUID: e.Hero, Name: m.heroName(src, m.newView(doc), doc.Instances[0]), Body: e.Body})
	}
	return out, nil
}

// SpawnRoster is every hero record (075) of the install, the training and mission characters among them, in the order of
// their GUIDs: the heroes a bot can be. A record names its gameplay entity; one that names none, or whose entity is not in the
// install, is an error and no hero is invented for it. A record with no name text is named by its GUID.
func (m *Mapper) SpawnRoster(src Source) ([]Hero, error) {
	var out []Hero
	ids := src.OfType(TypeHero)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		doc, err := m.decode(src, id)
		if err != nil || len(doc.Instances) == 0 {
			return nil, fmt.Errorf("spawn hero %016X: %v", id, err)
		}
		v, root := m.newView(doc), doc.Instances[0]
		h := Hero{GUID: id, Name: m.heroName(src, v, root), Body: v.ref(root, "m_gameplayEntity")}
		if h.Body == 0 {
			return nil, fmt.Errorf("spawn hero %016X has no gameplay entity", id)
		}
		if _, err := m.decode(src, h.Body); err != nil {
			return nil, fmt.Errorf("spawn hero %016X body %016X: %w", id, h.Body, err)
		}
		if h.Name == "" {
			h.Name = fmt.Sprintf("NPC %016X", id)
		}
		out = append(out, h)
	}
	return out, nil
}

// heroName is the text a hero record's m_externalName names, "" when it names none that reads.
func (m *Mapper) heroName(src Source, v *view, hero *stu.Instance) string {
	guid := v.ref(hero, stuname.M_externalName)
	if guid == 0 {
		return ""
	}
	raw, err := src.Open(guid)
	if err != nil {
		return ""
	}
	return textOf(raw)
}

// HeroName reads a hero's name from the source's text locale.
func (m *Mapper) HeroName(src Source, hero uint64) string {
	doc, err := m.decode(src, hero)
	if err != nil || len(doc.Instances) == 0 {
		return ""
	}
	return m.heroName(src, m.newView(doc), doc.Instances[0])
}

// textOf is the string of a text resource (0DE): two header bytes, the UTF-8 text and a zero byte, which may be missing.
func textOf(raw []byte) string {
	if len(raw) < 2 {
		return ""
	}
	return strings.TrimSuffix(string(raw[2:]), "\x00")
}

// ExtraBodiesFile is the data file of the extra bodies: a list of objects with the GUIDs "body" and "hero". Roster keeps its order.
const ExtraBodiesFile = "game_extra_bodies_174.json"

// ParseExtraBodies reads the content of the ExtraBodiesFile. A GUID is hex text, with or without 0x in front.
func ParseExtraBodies(raw []byte) ([]ExtraBody, error) {
	var rows []struct{ Body, Hero string }
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("graphmap: extra bodies: %w", err)
	}
	var out []ExtraBody
	for _, row := range rows {
		body, bodyErr := strconv.ParseUint(strings.TrimPrefix(row.Body, "0x"), 16, 64)
		hero, heroErr := strconv.ParseUint(strings.TrimPrefix(row.Hero, "0x"), 16, 64)
		if bodyErr != nil || heroErr != nil {
			return nil, fmt.Errorf("graphmap: extra bodies: %q or %q is no GUID", row.Body, row.Hero)
		}
		out = append(out, ExtraBody{Body: body, Hero: hero})
	}
	return out, nil
}

// ReadExtraBodies reads the ExtraBodiesFile of a data folder.
func ReadExtraBodies(dataDir string) ([]ExtraBody, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, ExtraBodiesFile))
	if err != nil {
		return nil, err
	}
	return ParseExtraBodies(raw)
}
