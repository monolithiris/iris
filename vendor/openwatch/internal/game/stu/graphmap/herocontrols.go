// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"slices"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// TypeHeroSettings is the GUID type of the generic settings, as stored. Of them the hero settings' class is the one
// (STUGenericSettings_HeroSettings, 0x0CA0000000000126) with the fields HeroControls reads.
const TypeHeroSettings = 0xCA0

// HeroControls are the options of the Controls page the hero graphs read as variables: {"common": the settings every hero has,
// "heroes": each hero's own by its GUID}, a setting as {"id", "float", "default"} (graph.Store.HeroControls).
func (m *Mapper) HeroControls(src Source) (Object, error) {
	common, heroes := []any{}, Object{}
	guids := src.OfType(TypeHeroSettings)
	slices.Sort(guids)
	for _, g := range guids {
		doc, err := m.decode(src, g)
		if err != nil {
			return nil, fmt.Errorf("hero settings %016X: %w", g, err)
		}
		if len(doc.Instances) == 0 {
			continue
		}
		v, root := m.newView(doc), doc.Instances[0]
		common = append(common, v.controls(root, stuname.M_globalSettings)...)
		for _, item := range v.list(root, "m_heroSpecificSettings") {
			entry := asInstance(item)
			if hero := v.ref(entry, "m_hero"); hero != 0 {
				heroes[guidText(hero)] = v.controls(entry, "m_settings")
			}
		}
	}
	return Object{"common": common, "heroes": heroes}, nil
}

// controls are the settings of a list that a variable stands for: the floats and the bools that name an identifier (the third kind of
// setting names none).
func (v *view) controls(inst *stu.Instance, name string) []any {
	out := []any{}
	for _, item := range v.list(inst, name) {
		setting := asInstance(item)
		if setting == nil || setting.Class == nil {
			continue
		}
		float := setting.Class.Name == "STUHeroSettingFloat"
		id := v.ref(setting, "m_identifier")
		if !float && setting.Class.Name != "STUHeroSettingBool" || id == 0 {
			continue
		}
		out = append(out, Object{"id": guidText(id), "float": float, "default": v.number(setting, "m_default", 0)})
	}
	return out
}
