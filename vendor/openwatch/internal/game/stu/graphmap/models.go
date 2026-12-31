// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/anim"
	"openwatch/internal/game/props"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// keyed is a Source that also knows the content key of a resource the install stores as a file of its own (gamedata.Source.CKey), by
// which the collision library reads the model files.
type keyed interface {
	CKey(guid uint64) ([16]byte, bool)
}

// componentRef is the asset an asset reference field of the definition's component of a class names, 0 for none.
func (m *Mapper) componentRef(doc *stu.Doc, class, field string) uint64 {
	v := m.newView(doc)
	if c := v.component(class); c != nil {
		if ref, ok := v.field(c, field).(stu.AssetRef); ok {
			return ref.GUID
		}
	}
	return 0
}

// flagLetters are the flags that say only that a definition has a component of a class, in the order they are written. V, R, K and X
// take more than that and are found in flagsOf.
var flagLetters = []struct {
	letter byte
	class  string
}{
	{'S', stuname.STUStatescriptComponent},
	{'E', "STUEscortComponent"},
	{'I', idleComponent},
	{'L', "STULocalIdleAnimComponent"},
	{'T', targetTagClass},
	{'C', stuname.STUMovingPlatform},
	{'P', stuname.STUUnsynchronizedMoverComponent},
}

// enteredClasses are the components that put a placeable of the definition on the list the client's loading waits on (flag W):
// the map load's functor 0x78B9A0 walks a placeable's definition's components and appends the placeable, with its first
// identifier, when one is of type 58 or 94 (CODE: the type byte 0xF525E0 gives, compared at 0x78BA96); the classes of those two
// types are these (MEASURED d38: every placeable of the C++ server's entry lists, the removed data/game_maps_174.json's "placeables" of 95
// maps, has a definition with one of them, and no other placeable of those maps has).
var enteredClasses = []string{stuname.STUSpawnComponent, stuname.STURequiredMirroredPlaceableComponent}

// flagsOf are the letters that say what a definition is made of; the map objects ask for them (mapobjs.Table.Has). In order M V R S E
// I L T C P W K X: M a model (a model component that names one), V the movement component the heroes have (STUMirroredAnimComponent, or
// STUParametricMovementComponent, which lifts and the payload cart have in its place and for which the client makes the same component),
// R STURigidBodyMoverComponent (physics props), S a statescript component, E an escort, I and L a mirrored and a local idle
// animation, T target tags, C the marker that
// it can carry a hero (STUMovingPlatform, component 0x4D), P STUUnsynchronizedMoverComponent (client component 0x62, no fields: one of the four the client's ground
// parent rule 0xC3A250 accepts beside the marker, mapobjs.Table.Carries), W a component that makes the client's loading wait for the server to create its
// placeables (enteredClasses), K a breakable configuration that the client alone simulates (m_clientOnly) and X one
// it marks as indestructible (m_indestructible).
//
// The extractor these letters come from was also meant to give R for a model component with a rigid body configuration, but found none:
// its table definition_components (removed since) has the same letters for all 854 definitions the server asks about, though some do
// have such a configuration (the car 0x12D7). HYPOTHESIS: of these the client makes a movement record only for
// STURigidBodyMoverComponent; a recording with a movement record of a static object that has the configuration and not the
// component would refute it.
func (m *Mapper) flagsOf(doc *stu.Doc, model uint64) string {
	if len(doc.Instances) == 0 {
		return ""
	}
	v := m.newView(doc)
	has := map[string]bool{}
	var clientOnly, indestructible bool
	components, _ := v.field(doc.Instances[0], "m_componentMap").(stu.HashMap)
	for _, e := range components {
		if e.Value == nil || e.Value.Class == nil {
			continue
		}
		has[e.Value.Class.Name] = true
		if e.Value.Class.Name != stuname.STUModelComponent {
			continue
		}
		config := v.instance(e.Value, "m_breakableConfig")
		clientOnly = clientOnly || v.number(config, "m_clientOnly", 0) != 0
		indestructible = indestructible || v.number(config, stuname.M_indestructible, 0) != 0
	}
	var letters []byte
	add := func(letter byte, on bool) {
		if on {
			letters = append(letters, letter)
		}
	}
	add('M', model != 0)
	add('V', has[stuname.STUMirroredAnimComponent] || has[stuname.STUParametricMovementComponent])
	add('R', has[stuname.STURigidBodyMoverComponent])
	for _, f := range flagLetters {
		add(f.letter, has[f.class])
	}
	add('W', slices.ContainsFunc(enteredClasses, func(class string) bool { return has[class] }))
	add('K', clientOnly)
	add('X', indestructible)
	return string(letters)
}

// ComponentClasses are the classes of a definition's (003) components in the order of its m_componentMap: what the client makes an
// entity of it from (chapters 3.1 and 3.2 of the C++ server's WIRE-VALIDATOR.md). The end-to-end test holds the creates against them.
func (m *Mapper) ComponentClasses(src Source, definition uint64) ([]string, error) {
	doc, err := m.decode(src, definition)
	if err != nil {
		return nil, err
	}
	if len(doc.Instances) == 0 {
		return nil, fmt.Errorf("definition %016X has no instance", definition)
	}
	var out []string
	components, _ := m.newView(doc).field(doc.Instances[0], "m_componentMap").(stu.HashMap)
	for _, e := range components {
		if e.Value != nil && e.Value.Class != nil {
			out = append(out, e.Value.Class.Name)
		}
	}
	return out, nil
}

// animationFile is the GUID the install opens an animation (006) by: 0x0A00 on top of the low 48 bits of the one a definition names.
func animationFile(guid uint64) uint64 { return 0x0A00<<48 | guid&guidIndexMask }

// definitionRecords are what the asked-for definitions are made of and their models. They are the ones a map places for the server to
// make, and the breakable props. By GUID text: {"flags" (flagsOf), "model": the model file m_model of its STUModelComponent names,
// "modelKey": that file's content key, when the install stores it as a file of its own, "idle": the animation file its
// STUMirroredIdleAnimComponent names (m_idleAnimation), when it has one, on which its bodies hang, "clips": the
// animation clips its aliases play and the pose each puts on the bones its collision hangs on (clipsOf), when it has them, "idleClip":
// the idle animation of those bones over its length (idleClipOf), when it has one that moves, "zones": the
// health of each damage zone of the model and "zoneLevels" the damage level of each, for a breakable prop (the definitions in
// zoned) that the client does not break alone (flag K) and whose model has zones}. A definition that does not read, or has neither flags nor a model, has no record.
func (m *Mapper) definitionRecords(src Source, definitions, zoned map[uint64]bool) (Object, []string) {
	out := Object{}
	var issues []string
	keys, _ := src.(keyed)
	for _, d := range sortedUnique(keysOf(definitions)) {
		doc, err := m.decode(src, d)
		if err != nil {
			issues = append(issues, fmt.Sprintf("definition %016X: %v", d, err))
			continue
		}
		model := m.componentRef(doc, stuname.STUModelComponent, "m_model")
		flags := m.flagsOf(doc, model)
		if model == 0 && flags == "" {
			continue
		}
		rec := Object{"flags": flags}
		clips, found := m.clipsOf(src, doc, d)
		issues = append(issues, found...)
		if clips != nil {
			rec["clips"] = clips
		}
		if model == 0 {
			out[guidText(d)] = rec
			continue
		}
		rec["model"] = guidText(model)
		if idle := m.componentRef(doc, idleComponent, "m_idleAnimation"); idle != 0 {
			rec["idle"] = guidText(animationFile(idle))
		}
		idleClip, found := m.idleClipOf(src, doc, d)
		issues = append(issues, found...)
		if idleClip != nil {
			rec["idleClip"] = idleClip
		}
		if keys != nil {
			if key, ok := keys.CKey(model); ok {
				rec["modelKey"] = hex.EncodeToString(key[:])
			}
		}
		if zoned[d] && !strings.Contains(flags, "K") {
			raw, err := src.Open(model)
			var zones []props.Zone
			if err == nil {
				zones, _, err = props.ModelZones(raw, m.zoneDefaults())
			}
			if err != nil {
				issues = append(issues, fmt.Sprintf("definition %016X: the zones of its model: %v", d, err))
			} else if len(zones) > 0 {
				health, levels := make([]int, len(zones)), make([]int, len(zones))
				for i, z := range zones {
					health[i], levels[i] = z.Health, z.Level
				}
				rec["zones"], rec["zoneLevels"] = health, levels
			}
		}
		out[guidText(d)] = rec
	}
	return out, issues
}

// zoneDefaults are what a damage zone (STUDamageZone) holds for a field its model leaves out: the schema's initializers of
// m_hitPoints (the health, 100) and m_damageClass (the level, 0). MEASURED in the install: of the 280 breakable models' zones
// none stores a health of 100 and 24 leave the field out, which the constructor's 100 fills; 31 store a level (2, 3, 10 or
// 11) and the rest leave it at 0.
func (m *Mapper) zoneDefaults() props.Zone {
	var z props.Zone
	c, ok := m.reg.ByHash(props.HashZone)
	if !ok {
		return z
	}
	if f, ok := m.reg.Field(c, props.FieldZoneHealth); ok {
		z.Health = defaultInt(f.Default)
	}
	if f, ok := m.reg.Field(c, props.FieldZoneLevel); ok {
		z.Level = defaultInt(f.Default)
	}
	return z
}

// defaultInt is a schema default read as an integer (0 for none or another kind).
func defaultInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}

// idlePoses are the mean poses of the idle animations the definitions' records name ("idle"), by the file's GUID text: bone id
// (decimal text) -> {"position": [x y z], "rotation": [x y z w]}, each the mean of the bone's keys and left out when it has none of
// that kind; a bone with a track and no key of either is an empty record. An animation that does not read is left out and named in
// the issues.
func idlePoses(src Source, definitions Object) (Object, []string) {
	named := map[string]bool{}
	var files []string
	for _, item := range definitions {
		rec, _ := item.(Object)
		if idle, _ := rec["idle"].(string); idle != "" && !named[idle] {
			named[idle] = true
			files = append(files, idle)
		}
	}
	sort.Strings(files)
	out := Object{}
	var issues []string
	for _, file := range files {
		var raw []byte
		var bones map[uint32]anim.Bone
		guid, err := strconv.ParseUint(strings.TrimPrefix(file, "0x"), 16, 64)
		if err == nil {
			raw, err = src.Open(guid)
		}
		if err == nil {
			bones, err = anim.Means(raw)
		}
		if err != nil {
			issues = append(issues, fmt.Sprintf("idle animation %s: %v", file, err))
			continue
		}
		poses := Object{}
		for id, bone := range bones {
			pose := Object{}
			if bone.HasPosition {
				pose["position"] = floatList(bone.Position[:])
			}
			if bone.HasRotation {
				pose["rotation"] = floatList(bone.Rotation[:])
			}
			poses[fmt.Sprint(id)] = pose
		}
		out[file] = poses
	}
	return out, issues
}

// mergedTags are a placement's own target tags and its definition's, each once: a placeable carries both. DATA: Uprising's payload
// (definition 0x17B4) is placed with 0x2A0 and 0x30E, and the Slicers' 0xD79 n32 finds it by 0x340, which only its definition lists.
func mergedTags(own, definition []uint64) []uint64 {
	merged := slices.Clone(own)
	for _, tag := range definition {
		if !slices.Contains(merged, tag) {
			merged = append(merged, tag)
		}
	}
	return merged
}

// definitionTags are the target tags a definition's STUTargetTagComponent gives its entities (m_targetTags), none for a definition
// without one or that does not read; cache keeps the answers. A control point's capture ring (graph 0xB78) has only these: its
// definition carries the tag 0x302 that the point's TrackTargets (0xE8E pos 7) looks for.
func (m *Mapper) definitionTags(src Source, definition uint64, cache map[uint64][]uint64) []uint64 {
	if tags, known := cache[definition]; known {
		return tags
	}
	var tags []uint64
	if doc, err := m.decode(src, definition); err == nil {
		tags = m.newView(doc).targetTags()
	}
	cache[definition] = tags
	return tags
}

// ModelSets are the blend-tree sets the model components of the definitions name (STUModelComponent m_animBlendTreeSet, an
// 0x021 GUID: the set an entity's own model plays its animations from), by definition GUID; a definition with none is left
// out. After LeSqueed's vm-casc-parser commit b1a43d5d (graphmap.Mapper.ModelBlendSet, which vm's models library read from
// the install at run time): an Anim state with no duration of its own plays its clip from this set after the ApplyBlendSet
// sets (nodes.animLength).
func (m *Mapper) ModelSets(src Source, definitions []uint64) (Object, []string) {
	out := Object{}
	var issues []string
	for _, d := range sortedUnique(definitions) {
		doc, err := m.decode(src, d)
		if err != nil {
			issues = append(issues, fmt.Sprintf("definition %016X: %v", d, err))
			continue
		}
		if set := m.componentRef(doc, "STUModelComponent", "m_animBlendTreeSet"); set != 0 {
			out[guidText(d)] = guidText(set)
		}
	}
	return out, issues
}

// EffectViewers are the viewers any component of an effect plays for (props.EffectViewers), by effect GUID, for every effect a
// remote-synced Play-effect action (STUStatescriptActionEffect with a remote-sync place) of the graphs names as a constant: the
// observers tell another client to play an action only when its effect shows on another client's view (observers.OthersSee),
// after LeSqueed's vm-casc-parser commit 76712d0a, which read the effects from the install at run time. An effect that cannot be
// read or has no component is left out.
func (m *Mapper) EffectViewers(src Source, graphs []Object) (Object, []string) {
	var effects []uint64
	for _, g := range graphs {
		nodes, _ := g["nodes"].([]any)
		for _, item := range nodes {
			n, _ := item.(Object)
			if n == nil || n["class"] != "STUStatescriptActionEffect" || intOf(n["remote"]) < 0 {
				continue
			}
			fields, _ := n["fields"].(Object)
			cfg, _ := fields["m_effect"].(Object)
			if effect := guidOfValue(cfg["m_effect"]); effect != 0 {
				effects = append(effects, effect)
			}
		}
	}
	out := Object{}
	var issues []string
	for _, effect := range sortedUnique(effects) {
		raw, err := src.Open(effect)
		if err != nil {
			issues = append(issues, fmt.Sprintf("effect %016X: %v", effect, err))
			continue
		}
		if viewers, ok := props.EffectViewers(raw); ok {
			out[guidText(effect)] = int(viewers)
		}
	}
	return out, issues
}

// intOf is an integer a record holds, of whichever width the schema read it in (-1 for none).
func intOf(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int8:
		return int(x)
	case int16:
		return int(x)
	case int32:
		return int(x)
	case int64:
		return int(x)
	case uint8:
		return int(x)
	case uint16:
		return int(x)
	case uint32:
		return int(int32(x))
	case uint64:
		return int(int64(x))
	case float64:
		return int(x)
	}
	return -1
}

// guidOfValue is a GUID a record holds, as text or as a number; 0 for none.
func guidOfValue(v any) uint64 {
	switch x := v.(type) {
	case uint64:
		return x
	case string:
		g, err := strconv.ParseUint(strings.TrimPrefix(x, "0x"), 16, 64)
		if err == nil {
			return g
		}
	}
	return 0
}

// ModelLooks are what picks the visibility sets of the models the maps' clients make for their props (props.LookSets), after
// LeSqueed's vm-casc-parser commit a428c1e3 (extract/looks.go, which wrote them to a table of its own): "definitions" has, for
// each definition given that has a model component, the component's look and its own sets (STUModelComponent m_look and
// m_enabledGeoSets, role model.component); "looks" has the sets of every look one of those definitions or a placeable's instance data
// names (STUModelLook m_enabledGeoSets, role model.look; the instance data's look, STUModelComponentInstanceData m_look, is read
// from the entity chunk, props.Placeable.Look). A set is the GUID of its asset (the client matches its low 32 bits against the
// model's MDLC ids, props.ModelSetIDs); a look without sets is an empty list. A definition or a look that cannot be read is left
// out (its placements keep every part).
func (m *Mapper) ModelLooks(src Source, definitions, instanceLooks []uint64) Object {
	refs := func(list []any) []any {
		out := []any{}
		for _, item := range list {
			if ref, ok := item.(stu.AssetRef); ok && ref.GUID != 0 {
				out = append(out, guidText(ref.GUID))
			}
		}
		return out
	}
	looks := map[uint64]bool{}
	for _, l := range instanceLooks {
		looks[l] = true
	}
	defs := Object{}
	for _, d := range sortedUnique(definitions) {
		doc, err := m.decode(src, d)
		if err != nil {
			continue
		}
		v := m.newView(doc)
		c := v.component("STUModelComponent")
		if c == nil {
			continue
		}
		entry := Object{}
		if ref, ok := v.field(c, "m_look").(stu.AssetRef); ok && ref.GUID != 0 {
			looks[ref.GUID] = true
			entry["look"] = guidText(ref.GUID)
		}
		if sets := refs(v.list(c, stuname.M_enabledGeoSets)); len(sets) > 0 {
			entry["sets"] = sets
		}
		defs[guidText(d)] = entry
	}
	out := Object{}
	for _, l := range sortedUnique(keysOf(looks)) {
		doc, err := m.decode(src, l)
		if err != nil {
			continue
		}
		v := m.newView(doc)
		sets := []any{}
		for _, inst := range doc.Instances {
			if inst != nil && inst.Class != nil && inst.Class.Name == "STUModelLook" {
				sets = refs(v.list(inst, stuname.M_enabledGeoSets))
				break
			}
		}
		out[guidText(l)] = sets
	}
	return Object{"definitions": defs, "looks": out}
}

// keysOf are a set's members, in no order.
func keysOf(set map[uint64]bool) []uint64 {
	out := make([]uint64, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out
}
