// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Command rulesetnames writes internal/game/script/rulesets/names.json from the player's install: the names the Workshop
// text export gives the game ruleset settings ("Score To Win: 6", "Biotic Grenade Cooldown Time: 50%") and their choices.
//
// A schema entry (.0C6 STUGameRulesetSchemaEntry, key m_globalVar) is named by its m_displayText; one of a hero's ability
// is named after the hero's loadout on its logical button (m_assignment m_logicalButton; .09E m_name): alone, or in the
// entry's format m_loadoutFormatText ("%1$s Cooldown Time", "Ultimate Generation (%1$s)", which the export writes without the
// parentheses: boxing.txt's "Ultimate Generation Nano Boost"). A name is listed with the heroes (.075) or game modes
// (.0C5) whose m_gameRulesetSchemas give it; a name with one key in every schema needs no owner.
//
// usage: rulesetnames <client executable or install folder> > internal/game/script/rulesets/names.json
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

type reader struct {
	src *gamedata.Source
	reg *schema.Registry
}

func (r reader) doc(g uint64) *stu.Instance {
	raw, err := r.src.Open(g)
	if err != nil {
		return nil
	}
	doc, err := stu.Decode(raw, r.reg)
	if err != nil || len(doc.Instances) == 0 {
		return nil
	}
	return doc.Instances[0]
}

func (r reader) field(inst *stu.Instance, name string) any {
	if inst == nil || inst.Class == nil {
		return nil
	}
	for _, f := range r.reg.Fields(inst.Class) {
		if f.Name == name {
			return inst.Fields[f.Hash]
		}
	}
	return nil
}

func (r reader) ref(inst *stu.Instance, name string) uint64 {
	if a, ok := r.field(inst, name).(stu.AssetRef); ok {
		return a.GUID
	}
	return 0
}

func (r reader) inst(inst *stu.Instance, name string) *stu.Instance {
	x, _ := r.field(inst, name).(*stu.Instance)
	return x
}

func (r reader) list(inst *stu.Instance, name string) []any {
	x, _ := r.field(inst, name).([]any)
	return x
}

// text is a text asset's (0x0DE) text.
func (r reader) text(g uint64) string {
	if g>>48 != graphmap.TypeText {
		return ""
	}
	raw, err := r.src.Open(g)
	if err != nil || len(raw) < 2 {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(raw[2:]), "\x00"))
}

type entry struct {
	key          int
	name, format string
	button       uint64
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: rulesetnames <client executable or install folder>")
		os.Exit(2)
	}
	root, err := casc.GameRoot(os.Args[1])
	if err != nil {
		fail(err)
	}
	src, err := gamedata.OpenSource(root)
	if err != nil {
		fail(err)
	}
	reg, err := schema.Builtin()
	if err != nil {
		fail(err)
	}
	r := reader{src, reg}
	schemas := map[uint64][]entry{}
	choices := map[string]string{}
	for _, g := range src.OfType(graphmap.StoredType(0x0C6)) {
		for _, raw := range r.list(r.doc(g), "m_entries") {
			e, _ := raw.(*stu.Instance)
			key := r.ref(e, "m_globalVar")
			if e == nil || key == 0 {
				continue
			}
			en := entry{key: int(key & 0xFFFF), name: r.text(r.ref(e, "m_displayText")), format: r.text(r.ref(e, "m_loadoutFormatText")),
				button: r.ref(r.inst(e, "m_assignment"), "m_logicalButton")}
			for _, c := range r.list(r.inst(e, "m_value"), "m_choices") {
				ci, _ := c.(*stu.Instance)
				if id := r.ref(ci, "m_identifier"); id != 0 {
					if name := r.text(r.ref(ci, "m_displayText")); name != "" {
						choices[fmt.Sprintf("0x%04X", id&0xFFFF)] = name
					}
				}
			}
			schemas[g] = append(schemas[g], en)
		}
	}
	owners := map[string]map[int]map[uint64]bool{} // name -> key -> owners
	add := func(name string, key int, owner uint64) {
		name = strings.Join(strings.Fields(name), " ")
		if name == "" {
			return
		}
		if owners[name] == nil {
			owners[name] = map[int]map[uint64]bool{}
		}
		if owners[name][key] == nil {
			owners[name][key] = map[uint64]bool{}
		}
		owners[name][key][owner] = true
	}
	for _, g := range src.OfType(graphmap.StoredType(0x075)) {
		hero := r.doc(g)
		loadouts := map[uint64]string{}
		for _, raw := range r.list(hero, "m_heroLoadout") {
			if a, ok := raw.(stu.AssetRef); ok {
				l := r.doc(a.GUID)
				if b := r.ref(l, "m_logicalButton"); b != 0 {
					loadouts[b] = r.text(r.ref(l, "m_name"))
				}
			}
		}
		for _, raw := range r.list(hero, "m_gameRulesetSchemas") {
			a, _ := raw.(stu.AssetRef)
			for _, e := range schemas[a.GUID] {
				add(e.name, e.key, g)
				ability := loadouts[e.button]
				switch {
				case ability != "" && e.format != "":
					add(strings.ReplaceAll(strings.NewReplacer("(%1$s)", "%1$s").Replace(e.format), "%1$s", ability), e.key, g)
				case ability != "" && e.name == "":
					add(ability, e.key, g)
				}
			}
		}
	}
	for _, g := range src.OfType(graphmap.StoredType(0x0C5)) {
		for _, raw := range r.list(r.doc(g), "m_gameRulesetSchemas") {
			a, _ := raw.(stu.AssetRef)
			for _, e := range schemas[a.GUID] {
				add(e.name, e.key, g)
			}
		}
	}
	type named struct {
		Key    string   `json:"key"`
		Owners []string `json:"owners,omitempty"`
	}
	out := struct {
		Settings map[string][]named `json:"settings"`
		Choices  map[string]string  `json:"choices"`
	}{map[string][]named{}, choices}
	for name, keys := range owners {
		for key, set := range keys {
			n := named{Key: fmt.Sprintf("0x%04X", key)}
			if len(keys) > 1 { // a name with several keys keeps who names each
				for o := range set {
					n.Owners = append(n.Owners, fmt.Sprintf("0x%016X", o))
				}
				sort.Strings(n.Owners)
			}
			out.Settings[name] = append(out.Settings[name], n)
		}
		sort.Slice(out.Settings[name], func(i, j int) bool { return out.Settings[name][i].Key < out.Settings[name][j].Key })
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "rulesetnames:", err)
	os.Exit(1)
}
