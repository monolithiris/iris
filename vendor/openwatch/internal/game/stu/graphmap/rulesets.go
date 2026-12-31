// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"sort"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// The classes of a ruleset schema's entry values, by what they hold.
const (
	rulesetInt   = stuname.STUGameRulesetSchemaValueInt
	rulesetEnum  = stuname.STUGameRulesetSchemaValueEnum
	rulesetBool  = stuname.STUGameRulesetSchemaValueBool
	rulesetFloat = stuname.STUGameRulesetSchemaValueFloat
)

// rulesetValue is the default an entry's value class holds: a bool or an int as itself, a float as {"float": x}, an
// enum choice as {"asset": GUID} of the choice's identifier.
func (v *view) rulesetValue(entry *stu.Instance) (any, bool) {
	value := v.instance(entry, "m_value")
	if value == nil || value.Class == nil {
		return nil, false
	}
	switch value.Class.Name {
	case rulesetInt:
		return int64(v.number(value, "m_default", 0)), true
	case rulesetFloat:
		return Object{"float": v.number(value, "m_default", 0)}, true
	case rulesetBool:
		return v.number(value, "m_default", 0) != 0, true
	case rulesetEnum:
		return Object{"asset": guidText(v.ref(value, "m_default"))}, true
	}
	return nil, false
}

// refList is the GUIDs an array of asset references holds.
func (v *view) refList(inst *stu.Instance, name string) []uint64 {
	var out []uint64
	for _, x := range v.list(inst, name) {
		if r, ok := x.(stu.AssetRef); ok && r.GUID != 0 {
			out = append(out, r.GUID)
		}
	}
	return out
}

// Rulesets are the defaults GetGameRulesetValue answers with: the game ruleset schemas of the install (a file type
// 0x0C6) and the schemas each hero (0x075) and game mode (0x0C5) lists. Schemas are named by the low 16 bits of their
// GUID and keys, which are identifiers, by the low 32 bits of theirs, both as hex text; heroes and modes by GUID.
func (m *Mapper) Rulesets(src Source) (Object, error) {
	schemas := Object{}
	for _, g := range src.OfType(StoredType(0x0C6)) {
		doc, err := m.decode(src, g)
		if err != nil {
			return nil, fmt.Errorf("ruleset schema %016X: %w", g, err)
		}
		if len(doc.Instances) == 0 {
			continue
		}
		v := m.newView(doc)
		entries := Object{}
		for _, e := range v.list(doc.Instances[0], "m_entries") {
			entry, _ := e.(*stu.Instance)
			if entry == nil {
				continue
			}
			key := v.ref(entry, stuname.M_globalVar)
			if key == 0 {
				continue
			}
			if value, ok := v.rulesetValue(entry); ok {
				entries[fmt.Sprintf("0x%04X", key&0xFFFFFFFF)] = value
			}
		}
		schemas[fmt.Sprintf("0x%04X", g&0xFFFF)] = entries
	}
	lists := func(fileType uint16) (Object, error) {
		out := Object{}
		guids := src.OfType(StoredType(fileType))
		sort.Slice(guids, func(i, j int) bool { return guids[i] < guids[j] })
		for _, g := range guids {
			doc, err := m.decode(src, g)
			if err != nil {
				return nil, fmt.Errorf("ruleset list of %016X: %w", g, err)
			}
			if len(doc.Instances) == 0 {
				continue
			}
			var ids []int
			for _, s := range m.newView(doc).refList(doc.Instances[0], "m_gameRulesetSchemas") {
				ids = append(ids, int(s&0xFFFF))
			}
			if len(ids) > 0 {
				out[guidText(g)] = ids
			}
		}
		return out, nil
	}
	heroes, err := lists(0x075)
	if err != nil {
		return nil, err
	}
	modes, err := lists(0x0C5)
	if err != nil {
		return nil, err
	}
	return Object{"schemas": schemas, "heroes": heroes, "modes": modes}, nil
}
