// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// The stored GUID types (bits 48 to 59) of the resources the collection reads: a file type n is stored as the twelve
// bits of n-1 in reverse order.
const (
	TypeGraph         = 0x580 // 01B
	TypeEntity        = 0x400 // 003
	TypeHero          = 0x2E0 // 075
	TypeStatus        = 0x4A0 // 053
	TypeMode          = 0x230 // 0C5
	TypeVibrate       = 0xD50 // 0AC
	TypePriority      = 0xC40 // 024
	TypeValue         = 0xF48 // 130
	TypeMapChunk      = 0xDD0 // 0BC
	TypeLoadout       = 0xB90 // 09E (StoredType): STULoadout, an ability's record (its texture m_texture, STUConfigVarGetLoadoutIcon reads it)
	TypeLogicalButton = 0xA90 // 096: STUInputLogicalButton
	TypeAIProfile     = 0xB50 // 0AE: authored AI difficulty profile values and parent profile
	// TypeEnumeration is 114, STUEnumeration: an enumeration's options (m_options, each m_id an identifier). An Enumeration
	// config var with a type and no id is the type's first option (the client's 0xCCC3F0 into 0x17C7320).
	TypeEnumeration = 0xC88
	// TypeGenericSettings is 054: the generic settings, one record per class, which the game finds by its class, not by a
	// reference (no asset of the install names 0x0CA0000000000128, STUGenericSettings_AITeamEnemyDamageKillData: every type
	// folder of the second decode searched). Every one is kept as a record: the ones a config var's stock evaluator or the
	// server reads as a table (they name no graph): 0x1A5 the logical buttons' textures (STUGenericSettings_CommWheel, read by
	// STUConfigVarGetTextureForLogicalButton's 0x44a820), 0x13B the PvE star scores per mode and difficulty
	// (STUGenericSettings_PVEScoring, read by STUConfigVarGetCurrentGameModeScoreArray's 0xd9bf20 through 0xd9c020), 0x004 the
	// nameplates' settings (STUGenericSettings_Nameplates: the range and the health bar's timeout the server holds a bot's
	// plate by), 0x128 the AI's team pain (combat's team pain service); and the Workshop catalogue and the stock AI
	// behaviours, whose graphs are followed as well (WorkshopCatalogue, GenericAIBehaviors).
	TypeGenericSettings = 0xCA0
	// TypeCritInfo is 03B (GUIDs 0x05C0...): STUCritInfo, the multiplier (m_damageMult) a definition's health component pairs
	// with a hit volume's part label (STUHealthComponent m_critRegions: {m_partLabel, m_critInfo}). Three in the install: 0x15
	// (2), 0x2D and 0x39 (4).
	TypeCritInfo = 0x5C0
)

// The AI's configuration records (StoredType of their file types). The PvE spawning system reads them on the server alone (the
// client registers their classes and builds none: STUAIMission, STUAIEcology, STUSpawnMakeup and STUAIHeroBundle have no vtable):
//   - TypeAIMission (10D): STUAIMission, a mission's three scripts with their schema values (m_missionCommonScript,
//     m_missionSpecificScript, m_missionFlowScript), which a map's placed loader hands the mode (STUConfigVarAIMission);
//   - TypeAIEcology (0D6): STUAIEcology, the units a mission spawns (m_roster), their spawn performances and its makeups, which a
//     graph makes active (STUConfigVarAIEcology);
//   - TypeSpawnMakeup (0F8): STUSpawnMakeup, the spawn tables a spawn request picks from by identifier, with their costs;
//   - TypeAIHeroBundle (0D7): STUAIHeroBundle, a unit kind: its hero, spawn cost and extra scripts;
//   - TypeAISpawnPayload (0DC): STUAISpawnPayload, what an old-form spawn request may spawn (a STUStatescriptStateRegisterSpawnRequest's
//     m_availableEncounters and m_availableSpawnPayloads name them): its units by roster id, count and spawn method, and the
//     graph that makes them (m_spawnScript: Retribution's 0x113F and 0x13CE).
const (
	TypeAIMission      = 0x308
	TypeAIEcology      = 0xAB0
	TypeSpawnMakeup    = 0xEF0
	TypeAIHeroBundle   = 0x6B0
	TypeAISpawnPayload = 0xDB0
)

// spawnLocationClass is the instance data of a smart object's spawn location, a clients' placeable whose definition the
// collection keeps.
const spawnLocationClass = "STUAISmartObjectSpawnLocationInstanceData"

// aiRecordTypes are the configuration record types the collection keeps once something it keeps names them.
var aiRecordTypes = []uint64{TypeAIMission, TypeAIEcology, TypeSpawnMakeup, TypeAIHeroBundle, TypeAISpawnPayload}

// aiRecordRefs are the AI configuration records among a list of references.
func aiRecordRefs(guids []uint64) []uint64 {
	var out []uint64
	for _, typ := range aiRecordTypes {
		out = append(out, refsOf(guids, typ)...)
	}
	return sortedUnique(out)
}

// WorkshopCatalogue are the generic settings (054) that define the Workshop: 0x154 the events and the condition
// (STUGenericSettingsCustomGameConditions), 0x155 the actions (STUGenericSettingsCustomGameActions), 0x162 the values, enums and built-in strings (STUGenericSettingsCustomGameValues),
// 0x19D a second action list naming the same graphs (STUGenericSettingsCustomGameActionsInInstance), 0x1D5 the extensions (STUGenericSettingsCustomGameExtensions).
var WorkshopCatalogue = []uint64{guidname.DataEventsAsset, guidname.DataActionsAsset, guidname.DataValuesAsset, guidname.DataActionsInInstanceAsset, guidname.DataExtensionsAsset}

// GenericAIBehaviors is the generic setting (054) 0x123, STUGenericSettings_GenericAIBehaviors: the stock behaviour graphs an AI
// hero may run, m_useTeleporterBehavior 0xC09 (a move desire through a teleporter), m_warmupIdleBehavior 0xC15 (idle with waits)
// and m_hideFromThreatBehavior 0xC21 (a path out of a registered threat's sight). The client loads it as a generic setting;
// no graph, record or definition names it (whole-install reference index, specs/xml-crosscheck.md 2.2), so it is a root of
// its own. Class and field names: the console build's registrations 0xD0D7CF, 0xCC9C9F, 0xCC9CE8, 0xCC9D31.
const GenericAIBehaviors = 0x0CA0000000000123

// SpectatorEntities are the definitions the match makes for a spectator whose graphs it runs: its camera (0123.003), whose
// graph 0B6B starts the free cam 055A (match's cameraScript). No graph or map names them, so they are roots here.
var SpectatorEntities = []uint64{guidname.EntityCamera}

// Source is where the collection finds resources: an install's manifests.
type Source interface {
	Open(guid uint64) ([]byte, error)
	OfType(typ uint64) []uint64
}

// Hero is a roster line: the hero's GUID, name and playable body. NPC marks a hero record outside the playable roster (a
// training or mission character, SpawnRoster): its body is kept as a body (a bot can be it) and as the entity definition a
// graph may also make, which only a body outside the roster is.
type Hero struct {
	GUID uint64
	Name string
	Body uint64
	NPC  bool
}

// Body is a playable body: its hero and name, then the graphs of its statescript component and its weapons.
type Body struct {
	GUID   uint64
	Record Object
}

// Result is what the collection keeps.
type Result struct {
	Bodies   []Body // in the order of the roster, then the extra bodies
	Missing  []int  // graphs named but not held
	Graphs   []Object
	Entities map[string]Object
	Auras    map[string]Object
	Records  map[string]Object
	// Rulesets are the defaults of the game ruleset schemas and the schemas each hero and mode lists (Mapper.Rulesets).
	Rulesets Object
	// Modes are the game modes' graphs, teams' scripts and ruleset values (Mapper.Modes).
	Modes Object
	// HeroControls are the settings of the heroes that their graphs find in owner variables (Mapper.HeroControls).
	HeroControls Object
	// SkinWeapons holds each authored skin theme's regular and golden weapon assets.
	SkinWeapons map[string][2]string
	// Maps are, for each map, the placed entities the server has to make that run graphs, the chunk's own data or the definition
	// naming them: place in the chunk, definition, identifier, frame (position, rotation, scale), and for each graph the variables
	// the map sets on it (placeables.go).
	Maps Object
	// Points are, for each map, the placed entities the server has to make that carry target tags, the spawn points among them, with
	// place, rotation, tags and spawn teams, in chunk order (placeables.go).
	Points Object
	// ClientPoints are, for each map, the placeables its clients make (a client id) that carry target tags, in the points section's
	// form: the server makes none of them, but its graphs find them by tag (Storm Rising's spawn requests name the reference points
	// tagged 0x6F1 and the vehicle spawners tagged 0x6FF, which are such placeables: Havana 0xAFE, placeables 1045 and 1651).
	ClientPoints Object
	// Placeables are, for each map, the placeables of its entity chunk, the server's and the clients' own, that carry component
	// instance data, in chunk order: their frame, their own id ("uuid", which the teUUID references of the others' data name),
	// their client id ("client", left out for the server's) and every instance of their data in the generic form ("instances",
	// mapdata.go), but a class of countsOnly on a client's placeable, which PlaceableCounts counts. A PvE spawner's data is the one
	// the points section also gives a tagged spawner (Point.PvESpawner).
	Placeables Object
	// PlaceableCounts are, for each map, what its data holds that the sections keep as numbers (mapdata.go): its placeables of
	// every kind over all its chunks, the instances of the classes kept as counts, what the in-place reader left out, the blobs
	// that did not decode.
	PlaceableCounts Object
	// Areas are, for each map, every area of its area chunk with its shapes, in chunk order (mapdata.go).
	Areas Object
	// MapRecords are the maps' own records (002) as their words, with the assets at +0xF0 and +0x118 (mapdata.go).
	MapRecords Object
	// Statics are, for each map and in chunk order, the placed entities the server has to make that run no graph, neither the
	// chunk's nor the definition's: a Maps entry without graphs (placeables.go). Which of them a client needs, one with a model or
	// one its loading waits for, is for the reader to decide.
	Statics Object
	// MapEntities are the maps' own entity definitions (002 +0xF0), by map GUID (mapentity.go).
	MapEntities map[string]string
	// FirstEntities are the first entity of each map, by map GUID (firstentity.go).
	FirstEntities map[string]int
	// MapNames are the event versions' names and the maps' source paths, by map GUID, from their headers (mapnames.go).
	MapNames Object
	// MapMusic are the assets the map headers name in m_musicTease, by header GUID (mapnames.go).
	MapMusic map[string]string
	// Routes are the chains of waypoints of each map with a payload or anything else that follows a path, made from the instance data
	// (props.Routes). They name a placeable by its flat index.
	Routes map[string]*props.RouteSet
	// KillVolumes are, for each map that has any, its damage areas with the boxes of each (volumes.go).
	KillVolumes map[string][]any
	// Breakables are, for each map that has any, the placeables that own bits of its field of breakable zones: the field's length, the
	// definitions and the slots (breakables.go).
	Breakables map[string]Object
	// Definitions are the placed definitions whose model matters to the server, for it makes them or they are breakable props: their
	// flags, their model, and the health of the model's zones for a breakable prop (models.go).
	Definitions Object
	// IdlePoses are the mean pose of each bone of every idle animation file a definition names (models.go).
	IdlePoses Object
	// Comms is the data behind the wheel, the emotes and the voice lines: options, unlocks, the voice sets of every definition that
	// speaks with their lines and stimuli, and the target tags of the playable bodies (comms.go).
	Comms Object
	// BlendSets are all the blend-tree sets, by GUID (Mapper.BlendSets): which clip a body or a map object plays for an alias and how
	// long it is, for an Anim state that has no duration.
	BlendSets map[string]*animset.Set
	// ModelSets are the blend-tree sets the model components of the bodies, the entities the graphs make and the modelled
	// definitions name, by definition GUID (Mapper.ModelSets).
	ModelSets Object
	// ModelLooks are what picks the visibility sets of the models of the props the maps' clients make (Mapper.ModelLooks):
	// "definitions", each definition's model component look and own sets, and "looks", the sets of each look they or a
	// placeable's instance data name.
	ModelLooks Object
	// Skeletons are the skeletons and hit volumes of the bodies' and the made entities' models, by model GUID (Skeletons);
	// ClipPoses the first frame of every clip the bodies' own sets play, on the bones that move their hard points and hit
	// volumes (ClipPoses).
	Skeletons, ClipPoses Object
	// ClipMotion is what those clips do past their first frame, and which of them are delta clips (clipMotion).
	ClipMotion Object
	// AimSheets are the aim sheets the sets' aim grids pose a body with, by clip file GUID (AimSheets).
	AimSheets Object
	// BakedRigs are the baked rigs of the sets bodies are posed with, by set GUID (BakedRigs).
	BakedRigs Object
	// EffectViewers are the viewers each effect a remote-synced Play-effect action names plays for, by effect GUID
	// (Mapper.EffectViewers).
	EffectViewers Object
	// RayFilters are the install's cast filter assets, by GUID (rayfilters.go); RayReceivers the ray-cast receivers of the
	// bodies and entity definitions the data holds, with which definition names which (Mapper.RayReceivers).
	RayFilters, RayReceivers Object
	// Stats are the install's stat assets, by GUID: the stat event each counter counts and what each derived stat totals
	// (stats.go).
	Stats Object
	// GameRulesets are the queue cards' premade rulesets and the rulesets each card lists (gamerulesets.go).
	GameRulesets Object
	Issues       []string
}

const guidIndexMask = 0xFFFFFFFFFFFF

// refs are the asset references a decoded asset holds, as the GUIDs of everything its root reaches: instances
// reached through embedded and inline fields, arrays and hash maps, each once; a field the asset does not hold counts
// with its initializer's GUID.
func (m *Mapper) refs(doc *stu.Doc) []uint64 {
	if len(doc.Instances) == 0 {
		return nil
	}
	return m.instanceRefs(doc.Instances[0])
}

// AllRefs are the asset references every instance of a decoded asset holds (not only those its root reaches), each
// GUID once: what a whole-install reference index records (cmd/refsidx).
func (m *Mapper) AllRefs(doc *stu.Doc) []uint64 {
	var out []uint64
	for _, inst := range doc.Instances {
		out = append(out, m.instanceRefs(inst)...)
	}
	return sortedUnique(out)
}

// instanceRefs are the asset references an instance reaches, as refs counts them.
func (m *Mapper) instanceRefs(root *stu.Instance) []uint64 {
	var out []uint64
	seen := map[*stu.Instance]bool{}
	var visit func(inst *stu.Instance)
	var value func(x any)
	value = func(x any) {
		switch t := x.(type) {
		case stu.AssetRef:
			out = append(out, t.GUID)
		case []any:
			for _, e := range t {
				value(e)
			}
		case stu.HashMap:
			for _, e := range t {
				if e.Value != nil {
					visit(e.Value)
				}
			}
		case *stu.Instance:
			if t != nil {
				visit(t)
			}
		}
	}
	visit = func(inst *stu.Instance) {
		if inst == nil || inst.Class == nil || seen[inst] {
			return
		}
		seen[inst] = true
		for _, f := range m.reg.Fields(inst.Class) {
			raw, present := inst.Fields[f.Hash]
			if present {
				value(raw)
				continue
			}
			if s, ok := f.Default.(string); ok && strings.HasPrefix(f.Type, "teStructuredDataAssetRef") && !f.Array {
				var g uint64
				if _, err := fmt.Sscanf(s, "0x%x", &g); err == nil && g != 0 {
					out = append(out, g)
				}
			}
		}
	}
	visit(root)
	return out
}

// refsOf are the references of a type among a list (the GUIDs themselves, full).
func refsOf(guids []uint64, typ uint64) []uint64 {
	var out []uint64
	for _, g := range guids {
		if g>>48&0xFFF == typ && g != 0xFFFFFFFFFFFFFFFF {
			out = append(out, g)
		}
	}
	return out
}

// namedEntities are the entity definitions a written record names, those of a client's path default too (view.pathDefault),
// which the asset does not hold and refs does not count: Pharah's launcher 0x0023 n8 names no projectile, and the client's
// default for one is her rocket 0x0400000000000033.
func namedEntities(x any) []uint64 {
	var out []uint64
	switch t := x.(type) {
	case Object:
		for _, e := range t {
			out = append(out, namedEntities(e)...)
		}
	case []any:
		for _, e := range t {
			out = append(out, namedEntities(e)...)
		}
	case string:
		if g, err := strconv.ParseUint(t, 0, 64); err == nil && len(t) == len("0x0400000000000033") {
			return refsOf([]uint64{g}, TypeEntity)
		}
	}
	return out
}

// madeDefinition is the entity definition a placeable's override sets (STUConfigVarEntityDefinition); 0 for any other override.
func madeDefinition(o Object) uint64 {
	value, _ := o["m_value"].(Object)
	if value["$"] != "STUConfigVarEntityDefinition" {
		return 0
	}
	text, _ := value["m_entityDef"].(string)
	d, _ := strconv.ParseUint(text, 0, 64)
	return d
}

func (m *Mapper) decode(src Source, guid uint64) (*stu.Doc, error) {
	raw, err := src.Open(guid)
	if err != nil {
		return nil, err
	}
	return stu.Decode(raw, m.reg)
}

func (v *view) assetIndex(inst *stu.Instance, name string) any {
	if ref, ok := v.field(inst, name).(stu.AssetRef); ok && ref.GUID != 0 {
		return int(ref.GUID & guidIndexMask)
	}
	return nil
}

// eyeFields are the fields of STUFirstPersonComponent a body's record keeps: the eye's height above the feet, standing and crouching
// (the mover's Eye and EyeCrouched). The rest of the component is the camera's.
var eyeFields = []string{stuname.M_playerCameraStandHeight, stuname.M_playerCameraCrouchHeight}

// bodyRecord is a playable body: the initial graphs of its statescript components in order, with their schema
// overrides, the entries of their schemas (m_initialGlobalValues, "schema": the entity variables the client's component start 0xBE8E10
// writes with 0xBE98C0 after it made the graphs; left out for none), the manager and weapon scripts of its weapon component, the fields of its STUCharacterMoverComponent
// ("mover") and the eye heights of its STUFirstPersonComponent ("eye"); each key is left out for a definition without that
// component. A body with a mover and no first-person component (the bots' bodies) has no eye: the client's eye height
// 0xD9F3F0 gives it its caller's default, not the component's (package mover, MoverData.NoFirstPerson).
func (m *Mapper) bodyRecord(doc *stu.Doc, hero string, name string) (Object, map[int]bool) {
	v := m.newView(doc)
	graphs := []any{}
	weapons := []any{}
	schema := []any{}
	var manager, mover, eye any
	used := map[int]bool{}
	var walk func(inst *stu.Instance, seen map[*stu.Instance]bool)
	walk = func(inst *stu.Instance, seen map[*stu.Instance]bool) {
		if inst == nil || inst.Class == nil || seen[inst] {
			return
		}
		seen[inst] = true
		if m.reg.IsA(inst.Class, stuname.STUStatescriptComponent) {
			for _, e := range v.list(v.instance(inst, "m_initialGlobalValues"), "m_entries") {
				if entry, _ := e.(*stu.Instance); entry != nil {
					schema = append(schema, v.object(entry))
				}
			}
		}
		switch {
		case m.reg.IsA(inst.Class, stuname.STUStatescriptComponent) && v.field(inst, stuname.M_initialGraphs) != nil:
			for _, e := range v.list(inst, stuname.M_initialGraphs) {
				entry, _ := e.(*stu.Instance)
				if entry == nil {
					continue
				}
				rec := Object{"graph": v.assetIndex(entry, "m_graph")}
				v.fields(entry, map[string]bool{"m_graph": true}, rec)
				graphs = append(graphs, rec)
				if g, ok := rec["graph"].(int); ok {
					used[g] = true
				}
			}
		case m.reg.IsA(inst.Class, stuname.STUCharacterMoverComponent) && mover == nil:
			mover = v.fieldsOf(inst, nil)
		case m.reg.IsA(inst.Class, stuname.STUFirstPersonComponent) && eye == nil:
			eye = v.fieldsOf(inst, eyeFields)
		case m.reg.IsA(inst.Class, stuname.STUWeaponComponent):
			manager = v.assetIndex(inst, "m_managerScript")
			if g, ok := manager.(int); ok {
				used[g] = true
			}
			for _, w := range v.list(inst, "m_weapons") {
				weapon, _ := w.(*stu.Instance)
				script := v.assetIndex(weapon, "m_script")
				weapons = append(weapons, script)
				if g, ok := script.(int); ok {
					used[g] = true
				}
			}
		}
		for _, f := range m.reg.Fields(inst.Class) {
			x, ok := inst.Fields[f.Hash]
			if !ok {
				continue
			}
			switch t := x.(type) {
			case *stu.Instance:
				walk(t, seen)
			case []any:
				for _, e := range t {
					if c, ok := e.(*stu.Instance); ok {
						walk(c, seen)
					}
				}
			case stu.HashMap:
				for _, e := range t {
					walk(e.Value, seen)
				}
			}
		}
	}
	if len(doc.Instances) > 0 {
		walk(doc.Instances[0], map[*stu.Instance]bool{})
	}
	rec := Object{"hero": hero, "name": name, "graphs": graphs, "manager": manager, "weapons": weapons}
	if cf := componentFields(v, doc); len(cf) > 0 {
		rec["componentFields"] = cf
	}
	if len(schema) > 0 {
		rec["schema"] = schema
	}
	if mover != nil {
		rec["mover"] = mover
	}
	if eye != nil {
		rec["eye"] = eye
	}
	// m_defaultController is the definition of the entity's AI controller (the training bots' bodies 1403/143E/146E/14ED name ...1404,
	// B.O.B. 25C3's 25CB): an entity of its own whose graphs play this one as their pawn (the C++ server's docs/ training-bots.md 15.1).
	// A hero body names it as an entity does, so both records carry it.
	if c := controllerOf(v, doc); c != 0 {
		rec["controller"] = guidText(c)
	}
	// m_aiController is the definition of the AI that plays the entity when no player does: every hero's gameplay entity 0x1 and
	// D.Va's mech name 0x1853, whose graphs (0x456, 0xC04, 0xD81, 0xC83) the Workshop's dummy bots and the Practice Range's
	// training partner run (the C++ server's docs/ training-partner.md 3, dva.md 2).
	if a := rootRef(v, doc, stuname.M_aiController); a != 0 {
		rec["ai"] = guidText(a)
	}
	return rec, used
}

// rootRef is the asset a definition's root names in the field (0: none).
func rootRef(v *view, doc *stu.Doc, field string) uint64 {
	if len(doc.Instances) == 0 {
		return 0
	}
	if ref, ok := v.field(doc.Instances[0], field).(stu.AssetRef); ok {
		return ref.GUID
	}
	return 0
}

// controllerOf is the AI controller definition a definition names (m_defaultController on its root; 0: none).
func controllerOf(v *view, doc *stu.Doc) uint64 {
	if len(doc.Instances) == 0 {
		return 0
	}
	if ref, ok := v.field(doc.Instances[0], stuname.M_defaultController).(stu.AssetRef); ok {
		return ref.GUID
	}
	return 0
}

// componentFields are every field of every component of a definition's m_componentMap, schema-driven (view.fields: the
// asset's value or the field's default, a reference as its GUID text), keyed by the component's class; a class the map holds
// twice keeps the first. The server reads the ones it acts on through graph.Body.ComponentField; fd1 found the loader kept
// only the class names (22 of 133 present component fields read).
func componentFields(v *view, doc *stu.Doc) Object {
	out := Object{}
	if len(doc.Instances) == 0 {
		return out
	}
	hm, _ := v.field(doc.Instances[0], "m_componentMap").(stu.HashMap)
	for _, e := range hm {
		if e.Value == nil || e.Value.Class == nil {
			continue
		}
		if _, twice := out[e.Value.Class.Name]; twice {
			continue
		}
		fields := Object{}
		v.fields(e.Value, nil, fields)
		out[e.Value.Class.Name] = fields
	}
	return out
}

// entityRecord is an entity definition that is no body: a body's record without hero and name, with its component
// classes, sorted, and the definitions its child data names. Its model is in another section, which models.go writes.
func (m *Mapper) entityRecord(doc *stu.Doc) (Object, map[int]bool, []uint64) {
	rec, used := m.bodyRecord(doc, "", "")
	delete(rec, "hero")
	delete(rec, "name")
	v := m.newView(doc)
	root := doc.Instances[0]
	components := []any{}
	if hm, ok := v.field(root, "m_componentMap").(stu.HashMap); ok {
		var names []string
		for _, e := range hm {
			if e.Value != nil && e.Value.Class != nil {
				names = append(names, e.Value.Class.Name)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			components = append(components, n)
		}
	}
	rec["components"] = components
	children := []any{}
	for _, c := range v.list(root, "m_childEntityData") {
		inst, _ := c.(*stu.Instance)
		if ref, ok := v.field(inst, "m_child").(stu.AssetRef); ok && ref.GUID != 0 {
			children = append(children, guidText(ref.GUID))
		} else {
			children = append(children, nil)
		}
	}
	rec["children"] = children
	all := m.refs(doc)
	for _, g := range refsOf(all, TypeGraph) {
		used[int(g&guidIndexMask)] = true
	}
	return rec, used, refsOf(all, TypeEntity)
}

// auraRecord is a status record: the graph that runs on the target, from whichever of m_applicationScript and m_auraScript is set, and
// every field of the record.
func (m *Mapper) auraRecord(doc *stu.Doc) (Object, any, error) {
	v := m.newView(doc)
	root := doc.Instances[0]
	rec := Object{}
	var graph any
	var set []any
	for _, name := range []string{stuname.M_applicationScript, stuname.M_auraScript} {
		if g := v.assetIndex(root, name); g != nil {
			set = append(set, g)
		}
	}
	if len(set) > 1 {
		return nil, nil, fmt.Errorf("both graph fields are set")
	}
	if len(set) == 1 {
		graph = set[0]
	}
	rec["graph"] = graph
	v.fields(root, nil, rec)
	return rec, graph, nil
}

// Dump is a record's root object in the generic form (every field named as the schema names it, a reference as its GUID text);
// nil when the asset's root class is not known. It is for a developer who looks at a record (cmd/owdump record).
func (m *Mapper) Dump(doc *stu.Doc) any { return m.recordValue(doc) }

// ComponentFields are the fields of every component of a definition's m_componentMap, keyed by class (componentFields),
// which Dump leaves out: the generic form keeps only that a hash map is there (hashMap).
func (m *Mapper) ComponentFields(doc *stu.Doc) Object { return componentFields(m.newView(doc), doc) }

// recordValue is a record's root object in the generic form.
func (m *Mapper) recordValue(doc *stu.Doc) any {
	v := m.newView(doc)
	if len(doc.Instances) == 0 || doc.Instances[0].Class == nil {
		return nil
	}
	root := doc.Instances[0]
	out := Object{"$": root.Class.Name}
	v.fields(root, nil, out)
	return out
}

// namedAreas gives each placeable the boxes of the area its target tag data names, from the map's area chunk (kind 0x0A); chunk is
// the GUID of the chunk the placeables are from. An area that chunk does not have gives none from it. The issues name an area chunk
// that does not read.
func namedAreas(src Source, chunk uint64, all []placed, others *otherAreas) []string {
	var issues []string
	var areas map[[16]byte][]box
	for i := range all {
		if all[i].areaID == ([16]byte{}) {
			continue
		}
		if areas == nil {
			raw, err := src.Open(ChunkGUID(chunkAreas, chunk))
			if err == nil {
				areas, err = areasOf(raw)
			}
			if err != nil {
				// the areas in front of the damage stay in use
				issues = append(issues, fmt.Sprintf("area chunk of map chunk %016X: %v", chunk, err))
			}
			if areas == nil { // not tried again
				areas = map[[16]byte][]box{}
			}
		}
		all[i].area = areas[all[i].areaID]
		if all[i].area == nil {
			all[i].area = others.find(all[i].areaID, all[i].position)
		}
	}
	return issues
}

// Collect keeps every graph that can be reached from the roster's bodies, the status records, the game modes and the entities the
// maps place for the server, over graph references and over the entity definitions that graphs and definitions name; and every record
// of the three types a config variable can name.
//
// A graph no body names is reached from what does name it: a mode record (0C5) lists its scripts (controllers, hero select, HUD), a
// graph the ones it starts, a definition its script's (the health pack's). No index is written down in the code.
//
// What is named but does not read, for the install's storage lacks it, is dropped with everything only it names. Result.Missing lists
// such graphs, but not such definitions.
func (m *Mapper) Collect(src Source, roster []Hero) (*Result, error) {
	// roster lists the playable bodies: the heroes' own, then the others a graph makes for a player to move into.
	res := &Result{Entities: map[string]Object{}, Auras: map[string]Object{}, Records: map[string]Object{}, Points: Object{}, ClientPoints: Object{}}
	type bodyEntry struct {
		guid       uint64
		hero, name string
		npc        bool
	}
	var owned []bodyEntry
	for _, h := range roster {
		owned = append(owned, bodyEntry{h.Body, fmt.Sprintf("0x%016X", h.GUID), h.Name, h.NPC})
	}
	var graphQueue []int
	var entityQueue []uint64
	var recordQueue []uint64 // AI configuration records (aiRecordTypes)
	bodyGUIDs := map[uint64]bool{}
	receivers := map[uint64]uint64{} // by definition, a body's or an entity's (Mapper.RayReceivers)
	for _, b := range owned {
		doc, err := m.decode(src, b.guid)
		if err != nil {
			return nil, fmt.Errorf("body %016X: %w", b.guid, err)
		}
		receivers[b.guid] = m.receiverOf(doc)
		rec, used := m.bodyRecord(doc, b.hero, b.name)
		if model := m.componentRef(doc, stuname.STUModelComponent, "m_model"); model != 0 {
			rec["model"] = guidText(model) // its model component's model: the skeleton its hard points are read from (Skeletons)
		}
		if b.npc {
			rec["npc"] = true // a graph may make this definition too: the entity pass below keeps its record
			entityQueue = append(entityQueue, b.guid)
		}
		if c := controllerOf(m.newView(doc), doc); c != 0 {
			entityQueue = append(entityQueue, c) // its AI controller's record (graphs) for the bot's brain
		}
		// its AI definition's record (m_aiController, rec["ai"]): the graphs a hero bot's AI controller runs (match.heroAIGraphs).
		// 14 of the 31 gameplay bodies name an AI of their own (Zenyatta 0x1468, Mercy 0x195B, Torbjörn 0x1667, ...) that no
		// graph names, so only the ones sharing 0x1853/0x118E were read before (ce1).
		if a := rootRef(m.newView(doc), doc, stuname.M_aiController); a != 0 {
			entityQueue = append(entityQueue, a)
		}
		res.Bodies = append(res.Bodies, Body{GUID: b.guid, Record: rec})
		bodyGUIDs[b.guid] = !b.npc
		var ids []int
		for g := range used {
			ids = append(ids, g)
		}
		sort.Ints(ids)
		graphQueue = append(graphQueue, ids...)
	}
	// hero bodies, from the heroes (075)
	heroBodies := map[uint64]uint64{}
	res.SkinWeapons = map[string][2]string{}
	for _, g := range src.OfType(TypeHero) {
		doc, err := m.decode(src, g)
		if err != nil || len(doc.Instances) == 0 {
			continue
		}
		hero := doc.Instances[0]
		v := m.newView(doc)
		if ref, ok := v.field(hero, "m_gameplayEntity").(stu.AssetRef); ok && ref.GUID != 0 {
			heroBodies[g] = ref.GUID
		}
		for _, raw := range v.list(hero, "m_skinThemes") {
			header, _ := raw.(*stu.Instance)
			theme := v.ref(header, "m_theme")
			if theme == 0 {
				continue
			}
			var pair [2]string
			for i, raw := range v.list(header, "m_heroWeapons") {
				if i == len(pair) {
					break
				}
				if weapon, ok := raw.(stu.AssetRef); ok && weapon.GUID != 0 {
					pair[i] = guidText(weapon.GUID)
				}
			}
			if pair[0] != "" {
				res.SkinWeapons[guidText(theme)] = pair
			}
		}
	}
	for _, g := range src.OfType(TypeStatus) {
		doc, err := m.decode(src, g)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("status %016X: %v", g, err))
			continue
		}
		rec, graph, err := m.auraRecord(doc)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("status %016X: %v", g, err))
			continue
		}
		res.Auras[guidText(g)] = rec
		if gi, ok := graph.(int); ok {
			graphQueue = append(graphQueue, gi)
		}
	}
	for _, g := range src.OfType(TypeMode) {
		doc, err := m.decode(src, g)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("mode %016X: %v", g, err))
			continue
		}
		all := m.refs(doc)
		var gs []int
		for _, r := range refsOf(all, TypeGraph) {
			gs = append(gs, int(r&guidIndexMask))
		}
		sort.Ints(gs)
		graphQueue = append(graphQueue, gs...)
		entityQueue = append(entityQueue, sortedUnique(refsOf(all, TypeEntity))...)
	}
	// the Workshop catalogue (generic settings 054): its records, and every graph it names (the 211 action graphs, the
	// condition 0x14A4) for the rule executor to run (internal/game/workshop; docs/WORKSHOP.md)
	// and the stock AI behaviours (GenericAIBehaviors), kept the same way; their records are kept with every generic setting's
	// (TypeGenericSettings)
	for _, g := range append(slices.Clone(WorkshopCatalogue), GenericAIBehaviors) {
		doc, err := m.decode(src, g)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("generic setting %016X: %v", g, err))
			continue
		}
		var gs []int
		for _, r := range refsOf(m.refs(doc), TypeGraph) {
			gs = append(gs, int(r&guidIndexMask))
		}
		sort.Ints(gs)
		graphQueue = append(graphQueue, gs...)
	}
	// Mission configuration records are additional graph roots. Read their
	// nested schema overrides before computing the graph/entity closure.
	configuredGraphs, configuredEntities := m.collectConfigRecords(src, res, TypeMissionDefinition)
	graphQueue = append(graphQueue, configuredGraphs...)
	entityQueue = append(entityQueue, configuredEntities...)
	for _, extension := range []uint16{0x0D6, 0x0F8, 0x0D7} { // ecology, makeup and hero bundle
		roots, definitions := m.collectConfigRecords(src, res, StoredType(extension))
		graphQueue = append(graphQueue, roots...)
		entityQueue = append(entityQueue, definitions...)
	}
	// server are the definitions of the entities the maps place for the server to make. Whether one runs graphs is known only once its
	// definition is read.
	server := map[uint64]bool{}
	made := map[uint64]bool{}                                          // the definitions the placed graphs make (madeDefinition)
	serverPlaced := map[uint64][]placed{}                              // by map
	definitionTags := map[uint64][]uint64{}                            // the answers Mapper.definitionTags keeps, by definition
	movements := map[uint64][]props.Placeable{}                        // every placeable of a map's entity chunk, for its routes and kill volumes
	propDefinitions, propLooks := map[uint64]bool{}, map[uint64]bool{} // the client-made props' definitions and instance looks
	others := &otherAreas{src: src}
	res.Placeables, res.PlaceableCounts, res.Areas = Object{}, Object{}, Object{}
	placeCounts := map[uint64]*mapCounts{} // Result.PlaceableCounts, by map
	countsOf := func(mapGUID uint64) *mapCounts {
		if placeCounts[mapGUID] == nil {
			placeCounts[mapGUID] = newMapCounts()
		}
		return placeCounts[mapGUID]
	}
	for _, g := range src.OfType(TypeMapChunk) {
		kind, mapGUID := g>>32&0xFFFF, guidname.TypeMap|g&0xFFFFFFFF
		raw, err := src.Open(g)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("map chunk %016X: %v", g, err))
			continue
		}
		if issue := countsOf(mapGUID).chunk(kind, g, raw); issue != "" {
			res.Issues = append(res.Issues, issue)
		}
		if kind == chunkAreas {
			areas, err := areaRecords(raw)
			if err != nil {
				res.Issues = append(res.Issues, fmt.Sprintf("map chunk %016X: %v", g, err))
			}
			res.Areas[guidText(mapGUID)] = areas
		}
		if kind != chunkEntities {
			continue
		}
		if all, err := props.EntityChunk(raw); err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("map chunk %016X: the routes and kill volumes: %v", g, err))
		} else {
			movements[mapGUID] = all
			for _, p := range all {
				if p.ClientID != 0 {
					propDefinitions[p.Definition] = true
					if p.Look != 0 {
						propLooks[p.Look] = true
					}
				}
			}
		}
		placed, issues, err := placeables(raw)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("map chunk %016X: %v", g, err))
			continue
		}
		res.Issues = append(res.Issues, prefixed(fmt.Sprintf("map chunk %016X", g), issues)...)
		res.Issues = append(res.Issues, namedAreas(src, g, placed, others)...)
		for _, p := range placed {
			// the graphs the placeable's own component data names beside its statescript component's: an AI spawner's bot
			// graphs, which no definition names (after LeSqueed's vm-casc-parser commit c6a7e5c6 graphmap/collect.go)
			// and the AI records its data names (a mission's placed loader names its STUAIMission in its schema)
			records, decoded := m.instanceRecords(p, countsOf(mapGUID))
			for _, inst := range decoded {
				all := m.instanceRefs(inst)
				for _, r := range refsOf(all, TypeGraph) {
					graphQueue = append(graphQueue, int(r&guidIndexMask))
				}
				recordQueue = append(recordQueue, aiRecordRefs(all)...)
			}
			var pveSpawner Object
			for _, r := range records {
				if o := r.(Object); o["$"] == stuname.STUAIPvESpawnComponentInstanceData && pveSpawner == nil {
					pveSpawner = Object{}
					for k, v := range o {
						if k != "$" {
							pveSpawner[k] = v
						}
					}
				}
			}
			if len(records) > 0 {
				list, _ := res.Placeables[guidText(mapGUID)].([]any)
				res.Placeables[guidText(mapGUID)] = append(list, p.placeableRecord(records))
			}
			if p.client != 0 {
				// A smart object's spawn location is the clients' own placeable, but its definition's
				// STUAISmartObjectSpawnLocationComponent names what a fight spawns there (m_spawnPerformanceID, a performance of
				// the ecology): the server's encounter runtime reads it, so the definition is kept.
				if slices.ContainsFunc(records, func(r any) bool { return r.(Object)["$"] == spawnLocationClass }) {
					entityQueue = append(entityQueue, p.definition)
				}
				// A client's own placeable makes no server entity, but a tagged one is still a place the graphs ask about: Uprising's
				// 0xD48 hands 0xD56 its capture area by tag (0x3E0; without it the capture took all of its 25 m search radius), Storm
				// Rising's spawn requests their reference points. They are kept apart from the points the server makes.
				if len(p.tags) == 0 {
					p.tags = m.definitionTags(src, p.definition, definitionTags)
				}
				if len(p.tags) > 0 {
					list, _ := res.ClientPoints[guidText(mapGUID)].([]any)
					res.ClientPoints[guidText(mapGUID)] = append(list, p.point())
				}
				continue
			}
			p.tags = mergedTags(p.tags, m.definitionTags(src, p.definition, definitionTags))
			server[p.definition] = true
			serverPlaced[mapGUID] = append(serverPlaced[mapGUID], p)
			if len(p.tags) > 0 {
				list, _ := res.Points[guidText(mapGUID)].([]any)
				point := p.point()
				if pveSpawner != nil {
					point["pve_spawner"] = pveSpawner
				}
				res.Points[guidText(mapGUID)] = append(list, point)
			}
			for _, graph := range p.graphs {
				graphQueue = append(graphQueue, int(graph.guid&guidIndexMask))
				for _, o := range graph.overrides {
					if d := madeDefinition(o); d != 0 {
						made[d] = true
					}
				}
			}
		}
	}
	for g, c := range placeCounts {
		res.PlaceableCounts[guidText(g)] = c.record()
	}
	// the maps' own entities (002 +0xF0): the server makes each at map load, so their definitions and graphs are kept
	var mapDefs []uint64
	res.MapEntities, mapDefs = MapEntities(src)
	entityQueue = append(entityQueue, mapDefs...)
	// the maps' records, with the entity definitions some hold at +0x118 (no server code makes them; kept with their graphs)
	var secondDefs []uint64
	var recordIssues []string
	res.MapRecords, secondDefs, recordIssues = MapRecords(src)
	res.Issues = append(res.Issues, recordIssues...)
	entityQueue = append(entityQueue, secondDefs...)
	entityQueue = append(entityQueue, SpectatorEntities...)
	var defs []uint64
	for d := range server {
		defs = append(defs, d)
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i] < defs[j] })
	entityQueue = append(entityQueue, defs...)

	graphs := map[int]Object{}
	missing := map[int]bool{}
	missingEntities := map[uint64]bool{}
	missingRecords := map[uint64]bool{}
	for len(graphQueue) > 0 || len(entityQueue) > 0 || len(recordQueue) > 0 {
		for len(recordQueue) > 0 {
			guid := recordQueue[0]
			recordQueue = recordQueue[1:]
			if _, done := res.Records[guidText(guid)]; done || missingRecords[guid] {
				continue
			}
			doc, err := m.decode(src, guid)
			if err != nil {
				missingRecords[guid] = true
				res.Issues = append(res.Issues, fmt.Sprintf("AI record %016X: %v", guid, err))
				continue
			}
			if v, ok := m.recordValue(doc).(Object); ok {
				res.Records[guidText(guid)] = v
			}
			all := m.refs(doc)
			for _, r := range refsOf(all, TypeGraph) {
				graphQueue = append(graphQueue, int(r&guidIndexMask))
			}
			entityQueue = append(entityQueue, sortedUnique(refsOf(all, TypeEntity))...)
			for _, h := range sortedUnique(refsOf(all, TypeHero)) {
				if body, ok := heroBodies[h]; ok {
					entityQueue = append(entityQueue, body)
				}
			}
			recordQueue = append(recordQueue, aiRecordRefs(all)...)
		}
		for len(graphQueue) > 0 {
			index := graphQueue[0]
			graphQueue = graphQueue[1:]
			if _, done := graphs[index]; done || missing[index] {
				continue
			}
			guid := uint64(TypeGraph)<<48 | uint64(index)
			doc, err := m.decode(src, guid)
			if err != nil {
				missing[index] = true
				continue
			}
			rec, issues, err := m.Graph(index, doc)
			if err != nil {
				return nil, err
			}
			res.Issues = append(res.Issues, prefixed(fmt.Sprintf("graph %04X", index), issues)...)
			graphs[index] = rec
			all := m.refs(doc)
			var next []int
			for _, r := range refsOf(all, TypeGraph) {
				next = append(next, int(r&guidIndexMask))
			}
			sort.Ints(next)
			graphQueue = append(graphQueue, next...)
			entityQueue = append(entityQueue, sortedUnique(append(refsOf(all, TypeEntity), namedEntities(rec)...))...)
			recordQueue = append(recordQueue, aiRecordRefs(all)...)
			for _, h := range sortedUnique(refsOf(all, TypeHero)) {
				if body, ok := heroBodies[h]; ok {
					entityQueue = append(entityQueue, body)
				}
			}
		}
		for len(entityQueue) > 0 {
			guid := entityQueue[0]
			entityQueue = entityQueue[1:]
			key := guidText(guid)
			if _, done := res.Entities[key]; done || bodyGUIDs[guid] || missingEntities[guid] {
				continue
			}
			doc, err := m.decode(src, guid)
			if err != nil {
				missingEntities[guid] = true
				continue
			}
			rec, used, named := m.entityRecord(doc)
			res.Entities[key] = rec
			receivers[guid] = m.receiverOf(doc)
			var ids []int
			for g := range used {
				ids = append(ids, g)
			}
			sort.Ints(ids)
			graphQueue = append(graphQueue, ids...)
			entityQueue = append(entityQueue, sortedUnique(named)...)
		}
	}
	counts, issues := FirstEntities(src)
	res.FirstEntities = make(map[string]int, len(counts))
	for g, n := range counts {
		res.FirstEntities[guidText(g)] = n
	}
	res.Issues = append(res.Issues, issues...)
	res.MapNames, issues = m.MapNames(src)
	res.Issues = append(res.Issues, issues...)
	res.MapMusic, _ = m.MapMusic(src) // the headers' issues are MapNames'
	// modelled are the definitions whose model the server reads: the ones it makes, the breakable props, and the entities the
	// graphs make, whose shapes a cast meets (match's entity stage).
	modelled := map[uint64]bool{}
	for d := range server {
		modelled[d] = true
	}
	for key := range res.Entities {
		if d, err := strconv.ParseUint(key, 0, 64); err == nil {
			modelled[d] = true
		}
	}
	zoned := map[uint64]bool{} // the breakable props, whose zones' health is read from the model
	// A placeable can choose what its graph makes, as the Black Forest spawners choose their doors. Nothing else names that
	// definition, so it is read here, with its zones when it is a breakable prop.
	for d := range made {
		modelled[d], zoned[d] = true, true
	}
	res.Routes, res.KillVolumes, res.Breakables = map[string]*props.RouteSet{}, map[string][]any{}, map[string]Object{}
	for mapGUID, all := range movements {
		for _, p := range all {
			if p.BitCount > 0 {
				modelled[p.Definition], zoned[p.Definition] = true, true
			}
		}
		first, ok := counts[mapGUID]
		if !ok {
			continue // without its first entity no placeable of the map can be named
		}
		key := guidText(mapGUID)
		if record := breakables(all); record != nil {
			res.Breakables[key] = record
		}
		if routes := props.Routes(all, first); routes != nil {
			res.Routes[key] = routes
		}
		volumes, found := killVolumes(src, mapGUID, all, first)
		res.Issues = append(res.Issues, found...)
		if len(volumes) > 0 {
			res.KillVolumes[key] = volumes
		}
	}
	res.Definitions, issues = m.definitionRecords(src, modelled, zoned)
	res.Issues = append(res.Issues, issues...)
	res.IdlePoses, issues = idlePoses(src, res.Definitions)
	res.Issues = append(res.Issues, issues...)
	setDefinitions := make([]uint64, 0, len(res.Bodies)+len(modelled))
	for _, b := range res.Bodies {
		setDefinitions = append(setDefinitions, b.GUID)
	}
	for d := range modelled {
		setDefinitions = append(setDefinitions, d)
	}
	res.ModelSets, issues = m.ModelSets(src, setDefinitions)
	res.Issues = append(res.Issues, issues...)
	res.ModelLooks = m.ModelLooks(src, keysOf(propDefinitions), keysOf(propLooks))
	res.Maps, res.Statics = Object{}, Object{}
	for mapGUID, list := range serverPlaced {
		var running, still []any
		for _, p := range list {
			// the graphs can be the chunk's for this placeable or its definition's
			if len(p.graphs) > 0 || runsGraphs(res.Entities[guidText(p.definition)]) {
				running = append(running, p.record())
			} else {
				still = append(still, p.still())
			}
		}
		if len(running) > 0 {
			res.Maps[guidText(mapGUID)] = running
		}
		if len(still) > 0 {
			res.Statics[guidText(mapGUID)] = still
		}
	}
	for i := range graphs {
		res.Graphs = append(res.Graphs, graphs[i])
	}
	sort.Slice(res.Graphs, func(i, j int) bool { return res.Graphs[i]["index"].(int) < res.Graphs[j]["index"].(int) })
	var viewerIssues []string
	res.EffectViewers, viewerIssues = m.EffectViewers(src, res.Graphs) // after the graphs are all in
	res.Issues = append(res.Issues, viewerIssues...)
	for i := range missing {
		res.Missing = append(res.Missing, i)
	}
	sort.Ints(res.Missing)
	for _, typ := range []uint64{TypeVibrate, TypePriority, TypeValue, TypeLoadout, TypeLogicalButton, TypeAIProfile, TypeEnumeration, TypeGenericSettings, TypeCritInfo} {
		for _, g := range src.OfType(typ) {
			doc, err := m.decode(src, g)
			if err != nil {
				res.Issues = append(res.Issues, fmt.Sprintf("record %016X: %v", g, err))
				continue
			}
			reader := m
			if typ == TypeAIProfile {
				profileReader := *m
				profileReader.Maps = true // the values are held in STUAITuning.m_valMap
				reader = &profileReader
			}
			if v := reader.recordValue(doc); v != nil {
				res.Records[guidText(g)] = v.(Object)
			}
		}
	}
	rules, err := m.Rulesets(src)
	if err != nil {
		return nil, err
	}
	res.Rulesets = rules
	if res.HeroControls, err = m.HeroControls(src); err != nil {
		return nil, err
	}
	schemas, _ := rules["schemas"].(Object)
	if res.Modes, err = m.Modes(src, schemas); err != nil {
		return nil, err
	}
	if res.GameRulesets, err = m.GameRulesets(src, schemas); err != nil {
		return nil, err
	}
	if res.Comms, issues, err = m.Comms(src, bodyGUIDs); err != nil {
		return nil, err
	}
	res.Issues = append(res.Issues, issues...)
	var setIssues []string
	res.BlendSets, setIssues = m.BlendSets(src)
	res.Issues = append(res.Issues, setIssues...)
	for definition := range res.Entities {
		rec, _ := res.Definitions[definition].(Object)
		if rec != nil && rec["clips"] != nil {
			continue
		}
		setKey, _ := res.ModelSets[definition].(string)
		set := res.BlendSets[setKey]
		if set == nil {
			continue
		}
		clips, found := playedClipsOf(src, set)
		res.Issues = append(res.Issues, found...)
		if clips == nil {
			continue
		}
		if rec == nil {
			rec = Object{}
			res.Definitions[definition] = rec
		}
		rec["clips"] = clips
	}
	for key, raw := range res.Definitions { // a carrying map object with no baked clips: the clips its model's set plays (setClipsOf)
		rec, _ := raw.(Object)
		if rec == nil || rec["clips"] != nil {
			continue
		}
		if flags, _ := rec["flags"].(string); !strings.Contains(flags, "C") || !strings.ContainsAny(flags, "VIP") {
			continue
		}
		setKey, _ := res.ModelSets[key].(string)
		set := res.BlendSets[setKey]
		if set == nil {
			continue
		}
		clips, found := setClipsOf(src, set)
		res.Issues = append(res.Issues, found...)
		if clips != nil {
			rec["clips"] = clips
		}
	}
	models := make([]uint64, 0, len(res.Bodies)+len(res.Entities))
	for _, b := range res.Bodies {
		if model := guidOfValue(b.Record["model"]); model != 0 {
			models = append(models, model)
		}
	}
	for key := range res.Entities { // the entities the graphs make: a hard point of theirs is asked for too (STUConfigVarGetEntityHardPointPosition)
		if rec, _ := res.Definitions[key].(Object); rec != nil {
			if model := guidOfValue(rec["model"]); model != 0 {
				models = append(models, model)
			}
		}
	}
	var bones map[uint64][]uint32
	res.Skeletons, bones, setIssues = Skeletons(src, models)
	res.Issues = append(res.Issues, setIssues...)
	res.ClipPoses, res.ClipMotion, setIssues = ClipPoses(src, m.playedClips(src, res.Bodies, res.ModelSets, res.BlendSets, bones))
	res.Issues = append(res.Issues, setIssues...)
	res.BakedRigs = BakedRigs(res.BlendSets, res.ModelSets, res.Bodies)
	res.AimSheets, setIssues = AimSheets(src, res.BlendSets)
	res.Issues = append(res.Issues, setIssues...)
	var rayIssues []string
	res.RayFilters, rayIssues = m.RayFilters(src)
	res.Issues = append(res.Issues, rayIssues...)
	res.RayReceivers, rayIssues = m.RayReceivers(src, receivers)
	res.Issues = append(res.Issues, rayIssues...)
	var statIssues []string
	res.Stats, statIssues = m.Stats(src)
	res.Issues = append(res.Issues, statIssues...)
	return res, nil
}

// runsGraphs says whether an entity definition's record starts a graph; false for no record.
func runsGraphs(record Object) bool {
	graphs, _ := record["graphs"].([]any)
	return slices.ContainsFunc(graphs, func(item any) bool {
		entry, _ := item.(Object)
		return entry["graph"] != nil
	})
}

func sortedUnique(in []uint64) []uint64 {
	seen := map[uint64]bool{}
	var out []uint64
	for _, g := range in {
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func prefixed(prefix string, issues []string) []string {
	var out []string
	for _, i := range issues {
		out = append(out, prefix+": "+i)
	}
	return out
}

// JSON is the collection in the form graph.Parse reads: {"version", "bodies", "missing", "graphs", "entities", "auras",
// "records", ...the sections after them, "rayFilters", "rayReceivers", "stats" and "gameRulesets" last}, the bodies in the
// roster's order and the rest by key.
func (r *Result) JSON() ([]byte, error) {
	var buf bytes.Buffer
	put := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		buf.Write(b)
		return nil
	}
	buf.WriteString(`{"version":1,"bodies":{`)
	for i, b := range r.Bodies {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.WriteString(`"` + guidText(b.GUID) + `":`)
		if err := put(b.Record); err != nil {
			return nil, err
		}
	}
	buf.WriteString(`},"missing":`)
	missing := r.Missing
	if missing == nil {
		missing = []int{}
	}
	if err := put(missing); err != nil {
		return nil, err
	}
	for _, part := range []struct {
		key string
		val any
	}{{"graphs", r.Graphs}, {"entities", r.Entities}, {"auras", r.Auras}, {"records", r.Records},
		{"rulesets", r.Rulesets}, {"modes", r.Modes}, {"heroControls", r.HeroControls}, {"skinWeapons", r.SkinWeapons}, {"maps", r.Maps}, {"points", r.Points}, {"clientPoints", r.ClientPoints},
		{"placeables", r.Placeables}, {"placeableCounts", r.PlaceableCounts}, {"areas", r.Areas}, {"mapRecords", r.MapRecords}, {"statics", r.Statics}, {"firstEntities", r.FirstEntities}, {"mapEntities", r.MapEntities}, {"mapNames", r.MapNames}, {"mapMusic", r.MapMusic}, {"routes", r.Routes},
		{"killVolumes", r.KillVolumes}, {"breakables", r.Breakables}, {"definitions", r.Definitions}, {"idlePoses", r.IdlePoses}, {"comms", r.Comms}, {"blendSets", r.BlendSets}, {"modelSets", r.ModelSets}, {"modelLooks", r.ModelLooks}, {"effectViewers", r.EffectViewers}, {"skeletons", r.Skeletons}, {"clipPoses", r.ClipPoses}, {"clipMotion", r.ClipMotion}, {"aimSheets", r.AimSheets},
		{"bakedRigs", r.BakedRigs}, {"rayFilters", r.RayFilters}, {"rayReceivers", r.RayReceivers}, {"stats", r.Stats}, {"gameRulesets", r.GameRulesets}} {
		buf.WriteString(`,"` + part.key + `":`)
		if err := put(part.val); err != nil {
			return nil, err
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}
