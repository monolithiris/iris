// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import "fmt"

// Loadout categories (STULoadout m_category): Tracer's records give 0 for her pistols, 1 for Blink and Recall, 3 for Pulse
// Bomb; Reinhardt's Steadfast (0x0B900000000002B9, no logical button) gives 2, the passives'.
const (
	LoadoutWeapon   = 0
	LoadoutAbility  = 1
	LoadoutPassive  = 2
	LoadoutUltimate = 3
)

// Loadout is one entry of a hero's kit: a loadout record (09E) the hero record's m_heroLoadout lists, its name text, its
// category, and the logical button its m_logicalButton record (0A9, STUInputLogicalButton) names (-1: none, as for a passive).
type Loadout struct {
	GUID     uint64
	Name     string
	Category int
	Button   int
}

// Kit is a hero record's loadouts in the order its m_heroLoadout lists them. A listed record the install does not hold
// is an error; nothing is invented for it.
func (m *Mapper) Kit(src Source, hero uint64) ([]Loadout, error) {
	doc, err := m.decode(src, hero)
	if err != nil || len(doc.Instances) == 0 {
		return nil, fmt.Errorf("kit of hero %016X: %v", hero, err)
	}
	v := m.newView(doc)
	var out []Loadout
	for _, g := range v.refList(doc.Instances[0], "m_heroLoadout") {
		ld, err := m.decode(src, g)
		if err != nil || len(ld.Instances) == 0 {
			return nil, fmt.Errorf("kit of hero %016X: loadout %016X: %v", hero, g, err)
		}
		lv, root := m.newView(ld), ld.Instances[0]
		l := Loadout{GUID: g, Category: int(lv.number(root, "m_category", -1)), Button: -1}
		if name := lv.ref(root, "m_name"); name != 0 {
			if raw, err := src.Open(name); err == nil {
				l.Name = textOf(raw)
			}
		}
		if b := lv.ref(root, "m_logicalButton"); b != 0 {
			if l.Button, err = m.buttonOf(src, b); err != nil {
				return nil, fmt.Errorf("kit of hero %016X: loadout %016X: %v", hero, g, err)
			}
		}
		out = append(out, l)
	}
	return out, nil
}

// LoadoutButton is the logical button of a loadout record (09E): its m_logicalButton record (0A9, STUInputLogicalButton) and that
// record's m_logicalButton, as the client's STUConfigVarGetLoadoutLogicalButton reads them off a gamepad (CODE: PC,
// console, an exact pair: the loadout's +0x30 asset, its +0x28 int); -1 for a loadout with none (a passive).
func (m *Mapper) LoadoutButton(src Source, loadout uint64) (int, error) {
	ld, err := m.decode(src, loadout)
	if err != nil || len(ld.Instances) == 0 {
		return -1, fmt.Errorf("loadout %016X: %v", loadout, err)
	}
	b := m.newView(ld).ref(ld.Instances[0], "m_logicalButton")
	if b == 0 {
		return -1, nil
	}
	return m.buttonOf(src, b)
}

// buttonOf is the m_logicalButton of an STUInputLogicalButton record.
func (m *Mapper) buttonOf(src Source, record uint64) (int, error) {
	bd, err := m.decode(src, record)
	if err != nil || len(bd.Instances) == 0 {
		return -1, fmt.Errorf("button %016X: %v", record, err)
	}
	return int(m.newView(bd).number(bd.Instances[0], "m_logicalButton", -1)), nil
}
