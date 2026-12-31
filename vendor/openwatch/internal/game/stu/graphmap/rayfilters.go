// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"sort"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu"
)

// The stored GUID types of the cast filter assets (class STURayCastType, which the graphs' filter config vars name in
// m_rayCastType) and the ray-cast receivers (STURayCastReceiver, which a definition's STURayCastReceiverComponent names).
const (
	TypeRayFilter   = 0x690
	TypeRayReceiver = 0xE90
)

// rayFilterRecord is a cast filter asset (STURayCastType) with each field the asset leaves out at its schema default:
// {"entities": m_includeMask, "layers": m_excludeMask, "shapes": m_tankMask, "include": m_collideWith, "category": m_category,
// "entries": m_gameplayFilters}. The two STUDominoFlags structs are their thirteen byte flags in the struct's order (+0 to +12), nil
// when the asset leaves the struct out; the entries are each STURayCastGameplayFilter's m_def (STURayCastGameplayFilterDef) as {"a", "b", "m10",
// "m18", "held", "else"}. What the client makes of them (the fold of the flags into a category word, the entity rules) is
// package rayfilter's.
func (m *Mapper) rayFilterRecord(doc *stu.Doc) Object {
	v := m.newView(doc)
	root := doc.Instances[0]
	rec := Object{
		"entities": word(v.fieldValue(root, "m_includeMask")),
		"layers":   word(v.fieldValue(root, "m_excludeMask")),
		"shapes":   word(v.fieldValue(root, "m_tankMask")),
		"include":  v.flagStruct(v.instance(root, "m_collideWith")),
		"category": v.flagStruct(v.instance(root, "m_category")),
	}
	entries := []any{}
	for _, item := range v.list(root, "m_gameplayFilters") {
		e := v.instance(asInstance(item), "m_def")
		if e == nil {
			continue
		}
		entries = append(entries, Object{
			"a": word(v.fieldValue(e, "m_collisionFilterIncludeMask")), "b": word(v.fieldValue(e, "m_collisionFilterExcludeMask")),
			"m10": word(v.fieldValue(e, "m_gameplayFilterIncludeMask")), "m18": word(v.fieldValue(e, "m_gameplayFilterExcludeMask")),
			"held": word(v.fieldValue(e, "m_resultPass")), "else": word(v.fieldValue(e, "m_resultFail")),
		})
	}
	rec["entries"] = entries
	return rec
}

// flagStruct is an inline struct of byte flags as its fields in the class's order, each at the asset's value or its default;
// nil for a struct the asset leaves out.
func (v *view) flagStruct(inst *stu.Instance) any {
	if inst == nil || inst.Class == nil {
		return nil
	}
	out := []any{}
	for _, f := range v.m.reg.Fields(inst.Class) {
		out = append(out, word(v.fieldValue(inst, f.Name)))
	}
	return out
}

// word is an integer or enum field in the generic form as a word (0 for any other value).
func word(x any) uint64 {
	switch t := x.(type) {
	case uint64:
		return t
	case int64:
		return uint64(t)
	case int:
		return uint64(t)
	case float64:
		return uint64(int64(t))
	case bool:
		if t {
			return 1
		}
	}
	return 0
}

// RayFilters are the install's cast filter assets, by GUID (rayFilterRecord): every asset of the type, so that the ones the
// graphs name, the ones the client casts with when a node names none (the blast's 0x.19, the sight
// test's 0x.2D, the placement's 0x.16 and and 0x.C9) and the ones the
// receivers' overrides list are all there without a list of them.
func (m *Mapper) RayFilters(src Source) (Object, []string) {
	out := Object{}
	var issues []string
	for _, g := range src.OfType(TypeRayFilter) {
		doc, err := m.decode(src, g)
		if err == nil && (len(doc.Instances) == 0 || doc.Instances[0].Class == nil || doc.Instances[0].Class.Name != "STURayCastType") {
			err = fmt.Errorf("not a cast filter")
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("ray filter %016X: %v", g, err))
			continue
		}
		out[guidText(g)] = m.rayFilterRecord(doc)
	}
	return out, issues
}

// receiverOf is the ray-cast receiver of an entity of the definition, as the client's RayReceiver_Result finds it in
// the definition's components by class hash: the asset its STURayCastReceiverComponent names in
// m_raycastReceiver; else, for a definition with an STUBreakableComponent, the receiver 0x.A3; else,
// for one with an STUHealthComponent, the receiver 0x.15; else 0, none (the
// client's constant answer). MEASURED live: a training
// bot's body (STUHealthComponent, no receiver component) answers 0 to Swift Strike's filter 0x...29 and 7 to the default
// shot filter 0x...01, as receiver 0x...15 does.
func (m *Mapper) receiverOf(doc *stu.Doc) uint64 {
	if r := m.componentRef(doc, "STURayCastReceiverComponent", "m_rayCastReceiver"); r != 0 {
		return r
	}
	v := m.newView(doc)
	switch {
	case v.component("STURayCastReceiverComponent") != nil:
		return 0
	case v.component("STUBreakableComponent") != nil:
		return guidname.ReceiverBreakable
	case v.component("STUHealthComponent") != nil:
		return guidname.ReceiverHealth
	}
	return 0
}

// RayReceivers are the ray-cast receivers of the definitions (receiverOf, by definition): {"receivers": {GUID: {"friend",
// "foe", "overrides": [{"filters": [GUID...], "friend", "foe"}...]}}, "definitions": {definition: receiver}}, each result the
// STURayCastReceiverResult's m_flags (its default 0 for a result the asset leaves out), the overrides in order.
func (m *Mapper) RayReceivers(src Source, definitions map[uint64]uint64) (Object, []string) {
	names := Object{}
	used := map[uint64]bool{}
	for def, r := range definitions {
		if r != 0 {
			names[guidText(def)] = guidText(r)
			used[r] = true
		}
	}
	// Every receiver asset of the install, not only the ones a definition names: the client gives an entity without a
	// receiver component the receiver 0x.A3 or 0x.15 by its other components (RayReceiver_Result, the
	// constants and), so those assets must be read too.
	for _, g := range src.OfType(TypeRayReceiver) {
		used[g] = true
	}
	assets := make([]uint64, 0, len(used))
	for r := range used {
		assets = append(assets, r)
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i] < assets[j] })
	receivers := Object{}
	var issues []string
	for _, r := range assets {
		doc, err := m.decode(src, r)
		if err == nil && (len(doc.Instances) == 0 || doc.Instances[0].Class == nil || doc.Instances[0].Class.Name != "STURayCastReceiver") {
			err = fmt.Errorf("not a ray-cast receiver")
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("ray receiver %016X: %v", r, err))
			continue
		}
		v := m.newView(doc)
		root := doc.Instances[0]
		flags := func(inst *stu.Instance, name string) uint64 {
			return word(v.fieldValue(v.instance(inst, name), "m_flags"))
		}
		overrides := []any{}
		for _, item := range v.list(root, "m_perTypeOverrides") {
			o := asInstance(item)
			if o == nil {
				continue
			}
			filters := []any{}
			for _, ref := range v.list(o, "m_forTypes") {
				if a, ok := ref.(stu.AssetRef); ok && a.GUID != 0 {
					filters = append(filters, guidText(a.GUID))
				}
			}
			overrides = append(overrides, Object{"filters": filters, "friend": flags(o, "m_allyResult"), "foe": flags(o, "m_enemyResult")})
		}
		receivers[guidText(r)] = Object{"friend": flags(root, "m_defaultAllyResult"), "foe": flags(root, "m_defaultEnemyResult"), "overrides": overrides}
	}
	return Object{"receivers": receivers, "definitions": names}, issues
}
