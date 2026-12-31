// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/rulesets"
	"openwatch/internal/jsonx"
	"openwatch/internal/settle"
)

// Body is a hero body's statescript: its component's initial graphs, its weapon manager and weapon scripts.
type Body struct {
	// NPC is a body of a hero record outside the playable roster (a training or mission character): a bot can be it, and a
	// graph can make the same definition as an entity (it is both, which a playable hero's body is not).
	NPC    bool
	GUID   uint64 // the 003 GUID
	Hero   uint64
	Name   string
	Graphs []BodyGraph
	// Schema are the entries of its statescript components' schemas (m_initialGlobalValues, STUStatescriptSchemaEntry in the generic
	// form): the entity variables the client's component start (0xBE8E10) writes with 0xBE98C0 once it made the graphs, before
	// they run (runtime.SchemaValues).
	Schema  data.List
	Manager int   // the weapon manager's graph index, NoGraph for none
	Weapons []int // the weapon scripts' graph indexes, NoGraph for an empty slot
	// Mover and Eye are fields, by name, of two of the definition's components: all of its STUCharacterMoverComponent's, and of
	// its STUFirstPersonComponent those that hold the eye heights. nil without the component. Package mover reads them.
	Mover, Eye data.Object
	// Model is the model its model component names (m_model, a 00C GUID; 0 for none): the skeleton its hard points and hit
	// volumes are read from (Skeleton).
	Model uint64
	// ComponentFields are the fields of each component of the definition (graphmap componentFields): class -> field name ->
	// value in the generic form; nil for a definition with no component map.
	ComponentFields map[string]data.Object
	// Controller is the definition of its AI controller (m_defaultController; 0: none): made with a made entity to play it
	// (entities.MakeEntity), and the brain of a training bot of this body (match.brainOf).
	Controller uint64
	// AI is the definition of the AI that plays it when no player does (m_aiController; 0: none): the graphs a hero bot's AI
	// controller runs (match.heroBrainOf).
	AI uint64
}

// ComponentField is a field of the definition's component of the class (nil when it has no such component or field).
func (b Body) ComponentField(class, field string) any {
	return b.ComponentFields[class][field]
}

// AutonomousController is the authored controller for a body without a player.
// Playable heroes name m_aiController; NPC bodies commonly name only
// m_defaultController. Neither requires a hero-specific controller table.
func (b Body) AutonomousController() uint64 {
	if b.AI != 0 {
		return b.AI
	}
	return b.Controller
}

// AIUnflagged is STUConfigVarIsEntityFullAITeamMember of an entity of the definition: it has component 92 (STUAIBot) with m_isNotFullTeammate clear.
func (b Body) AIUnflagged() bool {
	fields, has := b.ComponentFields["STUAIBot"]
	return has && data.Int(fields["m_isNotFullTeammate"]) == 0
}

// NoGraph is a graph index that names no graph (null in the data).
const NoGraph = -1

// ModeTeam is a team of a mode record: its number (4: free for all), its controller's and its bodies' graph (NoGraph: none) and
// the heroes it may play.
type ModeTeam struct {
	Team       int
	Controller int
	Body       int
	Heroes     HeroList
}

// HeroList is a team's m_availableHeroes: the object's class and its m_heroes. The zero value permits every hero.
type HeroList struct {
	Class  string
	Heroes []uint64
}

// Allows is the client's test 0xda0b10, which CanUseHero (0xda0c70) calls for the team entry's object: the Specific class (type
// 0x2d97b58, registered at 0x1f7f90) permits the listed heroes alone, so none for an empty list, NotSpecific (0x2d97b68, at
// 0x1f7ea0) all but those. Any other class permits all: the attack modes have STUGameModeAvailableHeroesAll, which has no list.
func (l HeroList) Allows(hero uint64) bool {
	switch l.Class {
	case "STUGameModeAvailableHeroesSpecific":
		return slices.Contains(l.Heroes, hero)
	case "STUGameModeAvailableHeroesNotSpecific":
		return !slices.Contains(l.Heroes, hero)
	}
	return true
}

// Mode is a game mode record (0C5, section "modes"): its own graph (NoGraph: it runs none), its type, its teams' graphs and the
// ruleset values it sets. Values merges the record's two lists, the second winning where both have a key; each value has the type
// that rulesets.ParseValue gives.
type Mode struct {
	GUID   uint64
	Graph  int
	Type   int
	Teams  []ModeTeam
	Values map[int]expr.Value
	// Identifiers are m_mapLayerActivationIdentifiers: a placeable with an identifier is made only in a mode that lists it, one
	// without in every mode.
	Identifiers []uint64
}

// BodyGraph is an initial graph of a body and its schema overrides.
type BodyGraph struct {
	Graph     int // NoGraph for an empty entry
	Overrides data.List
}

func newBody(guid uint64, record data.Object) Body {
	b := Body{GUID: guid, Hero: data.GUID(record["hero"]), Name: data.Str(record["name"]), Manager: NoGraph}
	b.NPC, _ = record["npc"].(bool)
	b.Schema = data.Lst(record["schema"])
	for class, fields := range data.Obj(record["componentFields"]) {
		if b.ComponentFields == nil {
			b.ComponentFields = map[string]data.Object{}
		}
		b.ComponentFields[class] = data.Obj(fields)
	}
	for _, item := range data.Lst(record["graphs"]) {
		o := data.Obj(item)
		bg := BodyGraph{Graph: NoGraph, Overrides: data.Lst(o["m_overrides"])}
		if o["graph"] != nil {
			bg.Graph = data.Int(o["graph"])
		}
		b.Graphs = append(b.Graphs, bg)
	}
	if record["manager"] != nil {
		b.Manager = data.Int(record["manager"])
	}
	b.Mover, b.Eye = data.Obj(record["mover"]), data.Obj(record["eye"])
	b.Model = data.GUID(record["model"])
	if record["controller"] != nil {
		b.Controller = data.GUID(record["controller"])
	}
	if record["ai"] != nil {
		b.AI = data.GUID(record["ai"])
	}
	for _, w := range data.Lst(record["weapons"]) {
		if w == nil {
			b.Weapons = append(b.Weapons, NoGraph)
		} else {
			b.Weapons = append(b.Weapons, data.Int(w))
		}
	}
	return b
}

// Entity is an entity definition that is not a hero body: its statescript as a body's (no hero, no name), its
// component classes (sorted) and the definitions its child entity data names.
type Entity struct {
	Body
	Components []string
	Children   []uint64
}

// Has reports whether the definition has a component of the class.
func (e Entity) Has(class string) bool { return slices.Contains(e.Components, class) }

// ComponentClasses are the classes of the body definition's m_componentMap, sorted: the keys of its componentFields, which
// graphmap writes for every component of the map (a body record carries no "components" list).
func (b Body) ComponentClasses() []string {
	classes := make([]string, 0, len(b.ComponentFields))
	for class := range b.ComponentFields {
		classes = append(classes, class)
	}
	slices.Sort(classes)
	return classes
}

// Placed is an entity of a map's entity chunk that the server makes and that runs graphs.
type Placed struct {
	Index      int // its place in the chunk; with the map's first entity added, the number both sides know it by
	Definition uint64
	Identifier uint64 // what a mode must list for it to be made (Mode.Identifiers); 0: every mode makes it
	Position   [3]float64
	Rotation   [4]float64 // x y z w
	Scale      [3]float64
	Area       []Box // the volume its target tag data names, in world space; nil: none
	// Graphs are the graphs the map gives it, with the variables it sets over the definition's (GraphsOf).
	Graphs []BodyGraph
	// Schema are the entries of its statescript instance data's schema (m_initialGlobalValues): the entity variables the map sets on it, which
	// the client's 0xBEA2D0 writes after the definition's (SchemaOf). An entity reference carries the placeable it names
	// ("m_placeable"), as a graph's override does.
	Schema       data.List
	EntitySchema data.List
}

// Static is an entity of a map's entity chunk that the server makes and for which neither the chunk nor the definition has a graph.
// Whether a client must be told to create it (it has a model, and the client's map entry does not make it) is for the reader to
// decide.
type Static struct {
	Index        int
	Definition   uint64
	Identifier   uint64
	Position     [3]float64
	Rotation     [4]float64
	Scale        [3]float64
	EntitySchema data.List // the entity variables the map sets on it, as Placed's
}

// Point is an entity of a map's entity chunk that the server makes and that has target tags, a spawn point among others. Its
// entity id is bit 0x80000000 with the sum of Index and the map's first entity.
type Point struct {
	Index      int
	Definition uint64
	Identifier uint64
	Position   [3]float64
	Rotation   [4]float64
	Scale      [3]float64
	Tags       []uint64
	Teams      []int // the teams that spawn at it: 0 and 1, or 4 for everybody
	Area       []Box
	PvESpawner data.Object
}

// AIPlaceable is a placeable of a map's entity chunk that carries instance data of the AI's spawning: its place in the chunk, its
// own id (UUID, the hex of its 16 bytes, which the teUUID references of the others' data name: a smart object's
// m_connectedEntityRefs, a waypoint's m_nextWaypoint), its definition and identifier, its client id (0: a placeable the server
// makes), its frame and that data by class (Instances: STUECAIEncounterInstanceData, STUAISmartObjectInstanceData,
// STUAISmartObjectSpawnLocationInstanceData, STUWaypointInstanceData, STUAIPvESpawnComponentInstanceData), each in the
// generic form of the data.
type AIPlaceable struct {
	Index      int
	UUID       string
	Definition uint64
	Identifier uint64
	Client     int
	Position   [3]float64
	Rotation   [4]float64
	Scale      [3]float64
	Instances  map[string]data.Object
}

// GraphsOf are the graphs a placed entity runs: its definition's in order, each with the definition's overrides and then the map's
// for that graph, so that the map's win; then the map's graphs that the definition does not have.
func (s *Store) GraphsOf(p Placed) []BodyGraph {
	byMap := make(map[int]data.List, len(p.Graphs))
	for _, g := range p.Graphs {
		byMap[g.Graph] = g.Overrides
	}
	definition, _ := s.Definition(p.Definition)
	own := make(map[int]bool, len(definition.Graphs))
	var out []BodyGraph
	for _, g := range definition.Graphs {
		if g.Graph == NoGraph {
			continue
		}
		if more := byMap[g.Graph]; len(more) > 0 && !own[g.Graph] {
			g.Overrides = append(slices.Clone(g.Overrides), more...) // the definition is every match's
		}
		own[g.Graph] = true
		out = append(out, g)
	}
	for _, g := range p.Graphs {
		if !own[g.Graph] {
			out = append(out, g)
		}
	}
	return out
}

// SchemaOf are the entity variables a placed entity starts with: its definition's schema entries, then the map's (a variable both
// set ends with the map's value), as the client's component start writes them (0xBE98C0, then the instance data's 0xBEA2D0).
func (s *Store) SchemaOf(p Placed) data.List {
	definition, _ := s.Definition(p.Definition)
	if len(p.Schema) == 0 {
		return definition.Schema
	}
	return append(slices.Clone(definition.Schema), p.Schema...)
}

// Aura is a status record (053, STUAura): the graph its aura runs on the entity it is put on (whichever of
// m_applicationScript and m_auraScript is set, NoGraph for none), its m_applicationCountdown (seconds) and m_applicationLifetime, and every field.
type Aura struct {
	GUID     uint64
	Graph    int
	Lifetime float64
	Reapply  int
	Fields   data.Object
}

// PerApplication reports whether the record's graph is its m_applicationScript (and it has no m_auraScript): the script
// of one application, so each application runs its own instance (runtime.Component.ApplyAura): 41 of the install's 65
// records; the counting auras (Cold Snap 0x026C, Power Outage 0x0286, Rapid Discord 0x0270) name an m_auraScript that reads
// the applications in force.
func (a Aura) PerApplication() bool {
	return data.GUID(a.Fields["m_applicationScript"]) != 0 && data.GUID(a.Fields["m_auraScript"]) == 0
}

// Store is the graph data, with each graph built on first use.
type Store struct {
	records map[int][]byte // each graph's JSON by its index, nil once it is decoded
	bodies  map[uint64]Body
	// entities are the entity definitions as their JSON, each packed (packRecords) until it is first asked for (EntityDef), then
	// decoded into decodedEntities: decoded all at once they were a fifth of the live heap the collector marks at every
	// collection (MEASURED 2026-12-19: 495k objects of the graph data's 1.7M; a match asks for a few hundred of the install's).
	entities        map[uint64][]byte
	decodedEntities sync.Map // uint64 -> Entity
	allEntities     func() map[uint64]Entity
	auras           map[uint64]Aura
	order           []uint64 // the bodies in the file's order (the first body of a hero is the one it plays)
	missing         []int
	// byGUID are the records as their JSON, each packed until it is first asked for (record), then decoded into decodedRecords;
	// recordClass is each one's class, read at the parse (RecordsOfClass): decoded all at once they were the graph data's
	// second largest share of what the collector marks (MEASURED 2026-12-19, 132k objects).
	byGUID         map[uint64][]byte
	recordClass    map[uint64]string
	decodedRecords sync.Map // uint64 -> Record
	allRecords     func() map[uint64]Record
	children       map[uint64][]uint64 // a record -> the records whose m_parent names it, ascending
	rulesets       *rulesets.Table
	premade        *rulesets.PremadeSet // the queue cards' rulesets (Premade)
	modes          map[uint64]Mode
	routes         *perMap[*props.RouteSet]
	breaks         *perMap[*Breakables]
	volumes        *perMap[[]KillVolume]
	models         map[uint64]Model                     // by definition
	flags          map[uint64]string                    // by definition
	poses          map[uint64]map[uint32]props.BonePose // by animation file, then by bone
	clips          map[uint64]map[uint64]*Clip          // by definition, then by alias
	idles          map[uint64]*Clip                     // by definition: the idle animation of the bones its collision hangs on, when it moves
	// mapParts are each map's placeables, tagged points and the clients' points, as their JSON until the map is first asked for
	// (part): decoded for every map at once they held generic schemas and overrides for maps no match plays.
	mapParts   *mapParts
	statics    *perMap[[]Static]
	mapPlaced  *perMap[[]MapPlaceable] // by map (Placeables)
	mapCounts  *perMap[MapCounts]      // by map (MapCounts)
	mapAreas   *perMap[[]MapArea]      // by map (MapAreas)
	mapRecords map[uint64]MapRecord    // by map (MapRecord)
	first      map[uint64]int          // each map's first entity
	mapEnts    map[uint64]uint64       // each map's own entity definition (002 +0xF0)
	mapNames   map[uint64]mapName      // the event versions' names and the maps' source paths, from their headers
	mapMusic   map[uint64]uint64       // the asset each map header names in m_musicTease, by header GUID

	heroControls   map[uint64][]Control // by hero (herocontrols.go)
	commonControls []Control
	skinWeapons    map[uint64][2]uint64
	comms          []byte                     // the communication tables, undecoded (Comms)
	blendSets      map[uint64]json.RawMessage // the blend-tree sets not decoded yet, by GUID (BlendSet)
	modelSets      map[uint64]uint64          // the set each definition's model component names (ModelBlendSet)
	modelLooks     modelLooks                 // the props' looks and visibility sets (LookSets)
	effectViewers  map[uint64]uint8           // the viewers each remote-synced Play effect's effect plays for (EffectViewers)
	blendDecoded   map[uint64]*animset.Set
	skeletons      map[uint64]json.RawMessage // the bodies' models' skeletons and hit volumes, decoded when asked for (Skeleton)
	clipPoses      map[uint64]json.RawMessage // the first frames of the bodies' sets' clips, decoded when asked for (ClipPose)
	clipMotions    map[uint64]json.RawMessage // what those clips do past the first frame, decoded when asked for (ClipPoseAt)
	motionDecoded  map[uint64]*clipMotion
	skelDecoded    map[uint64]*skeletonEntry
	poseDecoded    map[uint64]map[uint32]props.BonePose
	rigsRaw        map[uint64]json.RawMessage // the baked rigs of the sets bodies are posed with, by set GUID, decoded when asked for
	rigs           map[uint64]*props.BakedRig
	aimSheets      map[uint64]json.RawMessage // the sets' aim sheets by clip file GUID, decoded when asked for (AimSheet)
	aimDecoded     map[uint64]*props.Sheet
	rayFilters     []byte              // the cast filter assets, in rayfilter's form (RayFilters)
	rayReceivers   []byte              // the ray-cast receivers, in rayfilter's form (RayReceivers)
	statEvents     map[int][]uint64    // the stats a stat event adds to, by the event (StatsOf)
	statKinds      map[uint64]statKind // how the career keeps each stored stat (StatKind)
	statBests      map[uint64]uint64   // the total each stored best is the best of, by the best (BestOf)
	statRatioBests map[uint64]uint64
	// statDerived are the operator and operands of each derived stat (Derivation).
	statDerived map[uint64]derivation

	mu       sync.RWMutex // guards graphs, records and the decoded assets: matches run at once and read them all the time, so a read shares it
	graphs   map[int]*Graph
	decoding sync.Mutex              // one graph is decoded at a time
	decoded  []atomic.Pointer[Graph] // the graphs by their index: what graphs holds, read without a lock
}

// graphRecords is the text of each element of the "graphs" array, in order: slices of the input, no copies.
type graphRecords [][]byte

// UnmarshalJSON splits the array without decoding its elements. An element that is no object is kept, for Parse to refuse.
func (r *graphRecords) UnmarshalJSON(b []byte) error {
	*r = nil
	at := skipSpace(b, 0)
	if at >= len(b) || b[at] != '[' {
		return nil
	}
	for at = skipSpace(b, at+1); at < len(b) && b[at] != ']'; {
		end := valueEnd(b, at)
		*r = append(*r, b[at:end])
		at = skipSpace(b, end+1)
	}
	return nil
}

// readFloats writes a list of len(out) numbers into out; false for any other value, which writes nothing.
func readFloats(out []float32, v any) bool {
	list := data.Lst(v)
	if len(list) != len(out) {
		return false
	}
	for i, f := range list {
		out[i] = float32(data.Float(f))
	}
	return true
}

// Parse reads the graph data's JSON, already decompressed. The store goes on holding raw, so the caller must not change it.
func Parse(raw []byte) (*Store, error) {
	var file struct {
		Graphs   graphRecords               `json:"graphs"`
		Bodies   jsonx.Object               `json:"bodies"`
		Entities jsonx.Object               `json:"entities"`
		Auras    jsonx.Object               `json:"auras"`
		Records  jsonx.Object               `json:"records"`
		Missing  []int                      `json:"missing"`
		Rulesets json.RawMessage            `json:"rulesets"`
		Modes    jsonx.Object               `json:"modes"`
		Maps     jsonx.Object               `json:"maps"`
		Points   jsonx.Object               `json:"points"`
		Clients  jsonx.Object               `json:"clientPoints"`
		Statics  rawMaps                    `json:"statics"`
		Placed   rawMaps                    `json:"placeables"`
		Counts   rawMaps                    `json:"placeableCounts"`
		Areas    rawMaps                    `json:"areas"`
		MapRecs  map[string]data.Object     `json:"mapRecords"`
		First    map[string]int             `json:"firstEntities"`
		MapEnts  map[string]string          `json:"mapEntities"`
		Names    map[string]mapName         `json:"mapNames"`
		Music    map[string]string          `json:"mapMusic"`
		Routes   rawMaps                    `json:"routes"`
		Volumes  rawMaps                    `json:"killVolumes"`
		Breaks   rawMaps                    `json:"breakables"`
		Defs     map[string]data.Object     `json:"definitions"`
		Poses    map[string]data.Object     `json:"idlePoses"`
		Controls json.RawMessage            `json:"heroControls"`
		Weapons  map[string][2]string       `json:"skinWeapons"`
		Comms    json.RawMessage            `json:"comms"`
		Sets     map[string]json.RawMessage `json:"blendSets"`
		Own      map[string]string          `json:"modelSets"`
		Looks    modelLooks                 `json:"modelLooks"`
		Viewers  map[string]uint8           `json:"effectViewers"`
		Skels    map[string]json.RawMessage `json:"skeletons"`
		Firsts   map[string]json.RawMessage `json:"clipPoses"`
		Motion   map[string]json.RawMessage `json:"clipMotion"`
		Aims     map[string]json.RawMessage `json:"aimSheets"`
		Rigs     map[string]json.RawMessage `json:"bakedRigs"`
		Filters  json.RawMessage            `json:"rayFilters"`
		Receives json.RawMessage            `json:"rayReceivers"`
		Stats    map[string]statRecord      `json:"stats"`
		Premade  json.RawMessage            `json:"gameRulesets"`
	}
	// not a json.Decoder: the buffer it keeps would be a second copy of the text, 56 MB of garbage
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	s := &Store{
		decoded: make([]atomic.Pointer[Graph], 1<<16), records: map[int][]byte{}, bodies: map[uint64]Body{}, entities: map[uint64][]byte{}, auras: map[uint64]Aura{},
		missing: file.Missing, modes: map[uint64]Mode{}, first: map[uint64]int{}, mapNames: map[uint64]mapName{}, byGUID: map[uint64][]byte{}, recordClass: map[uint64]string{}, children: map[uint64][]uint64{}, graphs: map[int]*Graph{},
	}
	if len(file.Weapons) > 0 {
		s.skinWeapons = make(map[uint64][2]uint64, len(file.Weapons))
		for theme, pair := range file.Weapons {
			s.skinWeapons[data.GUID(theme)] = [2]uint64{data.GUID(pair[0]), data.GUID(pair[1])}
		}
	}
	if len(file.Rulesets) > 0 {
		table, err := rulesets.Parse(file.Rulesets)
		if err != nil {
			return nil, err
		}
		s.rulesets = table
	}
	if len(file.Premade) > 0 {
		premade, err := rulesets.ParsePremade(file.Premade)
		if err != nil {
			return nil, err
		}
		s.premade = premade
	}
	for _, member := range file.Modes {
		mode, err := parseMode(member)
		if err != nil {
			return nil, err
		}
		s.modes[mode.GUID] = mode
	}
	parts, err := newMapParts(file.Maps, file.Points, file.Clients)
	if err != nil {
		return nil, err
	}
	parts.areasOf = s.MapAreas
	s.mapParts = parts
	for key, first := range file.First {
		s.first[data.GUID(key)] = first
	}
	s.mapEnts = map[uint64]uint64{}
	for key, def := range file.MapEnts {
		s.mapEnts[data.GUID(key)] = data.GUID(def)
	}
	for key, name := range file.Names {
		s.mapNames[data.GUID(key)] = name
	}
	s.mapMusic = map[uint64]uint64{}
	for key, music := range file.Music {
		s.mapMusic[data.GUID(key)] = data.GUID(music)
	}
	s.models, s.flags, s.clips, s.idles = map[uint64]Model{}, map[uint64]string{}, map[uint64]map[uint64]*Clip{}, map[uint64]*Clip{}
	for key, o := range file.Defs {
		if clips := readClips(o); len(clips) > 0 {
			s.clips[data.GUID(key)] = clips
		}
		if idle, ok := o["idleClip"]; ok {
			if c := readClip(data.Obj(idle)); c.Samples() > 1 {
				s.idles[data.GUID(key)] = c
			}
		}
		if flags := data.Str(o["flags"]); flags != "" {
			s.flags[data.GUID(key)] = flags
		}
		if model := data.GUID(o["model"]); model != 0 {
			m := Model{GUID: model, Idle: data.GUID(o["idle"])}
			for _, z := range data.Lst(o["zones"]) {
				m.Zones = append(m.Zones, data.Int(z))
			}
			for _, z := range data.Lst(o["zoneLevels"]) {
				m.ZoneLevels = append(m.ZoneLevels, data.Int(z))
			}
			if raw, err := hex.DecodeString(data.Str(o["modelKey"])); err == nil && len(raw) == len(m.Key) {
				copy(m.Key[:], raw)
				m.HasKey = true
			}
			s.models[data.GUID(key)] = m
		}
	}
	s.poses = make(map[uint64]map[uint32]props.BonePose, len(file.Poses))
	for key, bones := range file.Poses {
		poses := make(map[uint32]props.BonePose, len(bones))
		for text, v := range bones {
			bone, err := strconv.ParseUint(text, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("graph: idle pose %s: bone %q: %w", key, text, err)
			}
			o := data.Obj(v)
			var pose props.BonePose
			pose.HasPosition = readFloats(pose.Position[:], o["position"])
			pose.HasRotation = readFloats(pose.Rotation[:], o["rotation"])
			poses[uint32(bone)] = pose
		}
		s.poses[data.GUID(key)] = poses
	}
	s.volumes = newPerMap("kill volumes", file.Volumes, killVolumesOf)
	s.routes = newPerMap("routes", file.Routes, jsonOf[*props.RouteSet])
	s.breaks = newPerMap("breakables", file.Breaks, breakablesOf)
	s.statics = newPerMap("statics", file.Statics, staticsOf)
	s.mapPlaced = newPerMap("placeables", file.Placed, mapPlaceablesOf)
	s.mapCounts = newPerMap("placeable counts", file.Counts, mapCountsOf)
	s.mapAreas = newPerMap("areas", file.Areas, mapAreasOf)
	s.mapRecords = mapRecordsOf(file.MapRecs)
	s.comms = file.Comms
	s.rayFilters, s.rayReceivers = file.Filters, file.Receives
	statEvents, statKinds, statBests, err := statEventsOf(file.Stats)
	if err != nil {
		return nil, err
	}
	s.statEvents, s.statKinds, s.statBests = statEvents, statKinds, statBests
	if s.statDerived, err = derivationsOf(file.Stats); err != nil {
		return nil, err
	}
	s.effectViewers = map[uint64]uint8{}
	for effect, viewers := range file.Viewers {
		g, err := strconv.ParseUint(strings.TrimPrefix(effect, "0x"), 16, 64)
		if err != nil {
			return nil, fmt.Errorf("graph: effect viewers %q: %w", effect, err)
		}
		s.effectViewers[g] = viewers
	}
	if s.skeletons, err = byGUID("skeleton", file.Skels); err != nil {
		return nil, err
	}
	if s.clipPoses, err = byGUID("clip pose", file.Firsts); err != nil {
		return nil, err
	}
	if s.clipMotions, err = byGUID("clip motion", file.Motion); err != nil {
		return nil, err
	}
	if s.aimSheets, err = byGUID("aim sheet", file.Aims); err != nil {
		return nil, err
	}
	if s.rigsRaw, err = byGUID("baked rig", file.Rigs); err != nil {
		return nil, err
	}
	s.modelLooks = file.Looks
	s.modelSets = map[uint64]uint64{}
	for definition, set := range file.Own {
		d, err1 := strconv.ParseUint(strings.TrimPrefix(definition, "0x"), 16, 64)
		g, err2 := strconv.ParseUint(strings.TrimPrefix(set, "0x"), 16, 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("graph: model set %q: %q", definition, set)
		}
		s.modelSets[d] = g
	}
	if s.blendSets, err = byGUID("blend set", file.Sets); err != nil {
		return nil, err
	}
	if len(file.Controls) > 0 {
		if err := s.parseControls(file.Controls); err != nil {
			return nil, err
		}
	}
	for _, member := range file.Records {
		var fields data.Object
		if err := data.Decode(member.Value, &fields); err != nil {
			return nil, err
		}
		guid := data.GUID(member.Key)
		if guid == 0 {
			return nil, fmt.Errorf("graph: the record %q has no GUID for a key", member.Key)
		}
		s.byGUID[guid], s.recordClass[guid] = member.Value, data.Str(fields["$"])
		if parent := data.GUID(fields["m_parent"]); parent != 0 {
			s.children[parent] = append(s.children[parent], guid)
		}
	}
	if err := packRecords(s.byGUID); err != nil {
		return nil, err
	}
	s.allRecords = sync.OnceValue(func() map[uint64]Record {
		all := make(map[uint64]Record, len(s.byGUID))
		for guid := range s.byGUID {
			all[guid], _ = s.record(guid)
		}
		return all
	})
	careers, _ := s.record(careerStatListings)
	s.statRatioBests = ratioBestsOf(file.Stats, careers)
	for _, list := range s.children {
		slices.Sort(list)
	}
	for _, member := range file.Auras {
		var record data.Object
		if err := data.Decode(member.Value, &record); err != nil {
			return nil, err
		}
		guid := data.GUID(member.Key)
		a := Aura{GUID: guid, Graph: NoGraph, Lifetime: data.Float(record["m_applicationCountdown"]), Reapply: data.Int(record["m_applicationLifetime"]),
			Fields: record}
		if record["graph"] != nil {
			a.Graph = data.Int(record["graph"])
		}
		s.auras[guid] = a
	}
	// Of each graph only the index is read now: the thousand of them take more than 300 MB decoded, and a process needs few.
	for _, record := range file.Graphs {
		var head struct {
			Index json.Number `json:"index"`
		}
		if err := json.Unmarshal(record, &head); err != nil {
			return nil, fmt.Errorf("graph: a graph record that is no object: %w", err)
		}
		s.records[data.Int(head.Index)] = record
	}
	// The records are slices of raw, which they would keep alive whole (about 120 MB); compressed copies let it go.
	if err := packRecords(s.records); err != nil {
		return nil, err
	}
	for _, member := range file.Bodies {
		var record data.Object
		if err := data.Decode(member.Value, &record); err != nil {
			return nil, err
		}
		guid := data.GUID(member.Key)
		s.bodies[guid] = newBody(guid, record)
		s.order = append(s.order, guid)
	}
	for _, member := range file.Entities {
		if !json.Valid(member.Value) {
			var record data.Object
			return nil, data.Decode(member.Value, &record)
		}
		guid := data.GUID(member.Key)
		s.entities[guid] = member.Value
		// only a definition with the three components below can be a body: the rest is read when it is asked for
		var head struct {
			Components []any `json:"components"`
		}
		if json.Unmarshal(member.Value, &head) != nil || !slices.Contains(head.Components, any("STUFirstPersonComponent")) {
			continue
		}
		e, err := decodeEntity(guid, member.Value)
		if err != nil {
			return nil, err
		}
		// A definition with a character mover and a first-person component is a body a player moves into and sees from (the
		// install's 3 of 1.74: Junkrat's RIP-Tire 039C, which his graph 0234 makes and possesses, and two hero variants), though
		// no hero record names it as its gameplay entity: it is a body pet as an NPC body is (entities.Set.make, startBody),
		// with the body's statescript wired by the host. It is not added to BodyGUIDs: no player or bot spawns as it. It has a
		// model: the spectator camera 0123.003 has the mover, first person and statescript but no model, a view and no body.
		if _, isBody := s.bodies[guid]; !isBody && len(e.Body.Mover) > 0 && slices.Contains(e.Components, "STUFirstPersonComponent") &&
			slices.Contains(e.Components, "STUStatescriptComponent") && slices.Contains(e.Components, "STUModelComponent") {
			b := e.Body
			b.NPC = true
			s.bodies[guid] = b
		}
	}
	if err := packRecords(s.entities); err != nil {
		return nil, err
	}
	s.allEntities = sync.OnceValue(func() map[uint64]Entity {
		all := make(map[uint64]Entity, len(s.entities))
		for guid := range s.entities {
			all[guid], _ = s.EntityDef(guid)
		}
		return all
	})
	s.bodies, s.clips, s.idles, s.auras = settle.Data(s.bodies), settle.Data(s.clips), settle.Data(s.idles), settle.Data(s.auras)
	return s, nil
}

// decodeEntity is an entity definition read from its JSON.
func decodeEntity(guid uint64, raw []byte) (Entity, error) {
	var record data.Object
	if err := data.Decode(raw, &record); err != nil {
		return Entity{}, err
	}
	e := Entity{Body: newBody(guid, record)}
	for _, class := range data.Lst(record["components"]) {
		e.Components = append(e.Components, data.Str(class))
	}
	for _, child := range data.Lst(record["children"]) {
		e.Children = append(e.Children, data.GUID(child))
	}
	return e, nil
}

// EntityOf is EntityDef's definition, the zero one when the data has none (as an index of Entities was).
func (s *Store) EntityOf(guid uint64) Entity {
	e, _ := s.EntityDef(guid)
	return e
}

// EntityDef is the entity definition of a 003 GUID (an entity's, not a body's: Definition reads both), decoded the first time it
// is asked for; false when the data has none.
func (s *Store) EntityDef(guid uint64) (Entity, bool) {
	if e, ok := s.decodedEntities.Load(guid); ok {
		return e.(Entity), true
	}
	packed, ok := s.entities[guid]
	if !ok {
		return Entity{}, false
	}
	text, err := unpackRecord(packed)
	if err != nil {
		return Entity{}, false
	}
	e, err := decodeEntity(guid, text)
	if err != nil { // Parse read it as JSON
		return Entity{}, false
	}
	got, _ := s.decodedEntities.LoadOrStore(guid, settle.Data(e))
	return got.(Entity), true
}

// SkinWeapon selects the authored regular or golden weapon for a skin theme.
func (s *Store) SkinWeapon(theme uint64, golden bool) uint64 {
	if s == nil {
		return 0
	}
	weapons := s.skinWeapons[theme]
	if golden && weapons[1] != 0 {
		return weapons[1]
	}
	return weapons[0]
}

// Placed are the entities with graphs that a map has the server make, in the order of its entity chunk; nil for a map the data has
// none for. A map is named by the GUID of its 002 asset (0x08...).
func (s *Store) Placed(mapGUID uint64) []Placed { return s.mapParts.part(mapGUID).placed }

// Points are the entities with target tags that a map has the server make, the spawn points among them, as Placed gives its.
func (s *Store) Points(mapGUID uint64) []Point { return s.mapParts.part(mapGUID).points }

// ClientPoints are the map's tagged placeables its clients make (graphmap.Result.ClientPoints): places the graphs find by tag, which
// the server makes no entity of.
func (s *Store) ClientPoints(mapGUID uint64) []Point { return s.mapParts.part(mapGUID).clientPoints }

// pointOf is a point of the points sections.
func pointOf(record data.Object) Point {
	point := Point{
		Index:      data.Int(record["index"]),
		Definition: data.GUID(record["definition"]),
		Identifier: data.GUID(record["identifier"]),
		Area:       boxesOf(record["area"]),
		PvESpawner: data.Obj(record["pve_spawner"]),
	}
	point.Position, point.Rotation, point.Scale = frameOf(record)
	for _, tag := range data.Lst(record["tags"]) {
		point.Tags = append(point.Tags, data.GUID(tag))
	}
	for _, team := range data.Lst(record["teams"]) {
		point.Teams = append(point.Teams, data.Int(team))
	}
	return point
}

// Statics are the entities without graphs that a map has the server make, in chunk order; nil for a map the data has none for.
func (s *Store) Statics(mapGUID uint64) []Static { return s.statics.get(mapGUID) }

// Routes are the routes of a map's payloads and path followers, which graphmap finds in its entity chunk (props.Routes); nil for a
// map without any.
func (s *Store) Routes(mapGUID uint64) *props.RouteSet { return s.routes.get(mapGUID) }

// Model is the model of a placed definition.
type Model struct {
	GUID   uint64   // the model file
	Key    [16]byte // its content key (casc.Install.Read), when HasKey
	HasKey bool     // whether the install has the model as a file of its own
	Idle   uint64   // the animation file its bodies hang on; 0: none
	// Zones are the health of each of its damage zones, for a breakable prop whose breaking is not left to the client alone.
	Zones []int
	// ZoneLevels are the damage level of each zone (graphmap's "zoneLevels"), beside Zones.
	ZoneLevels []int
}

// Flags are the letters graphmap (flagsOf) gives a definition that a map places and the server makes or breaks; "" for any other.
// M: a model; V: a hero movement component; R: a physics prop; S: a statescript; E: an escort; I: a mirrored idle animation; L: a
// local idle animation; T: target tags; C: marked as able to carry heroes; K: a breakable configuration only the client
// simulates; X: a breakable configuration that makes the zone indestructible.
func (s *Store) Flags(definition uint64) string { return s.flags[definition] }

// IdlePose is the pose, by bone id, in which a definition's idle animation holds its model's bones (the mean of each track), which the
// client hangs the model's physics bodies on (props.ModelShapesPosed). A definition without one holds the first key of the clip
// its blend tree's base plays with every parameter 0 (animset.Set.ClipAt of Aliases[0]), when the definition keeps that clip:
// Dorado's payload cart 0x2738 (set 0x4C6 falls through its kind-8 branches to alias 0x...7F, clip 0x34FB) hangs its bodies on
// bone 2 at 1.0606 m there, not the bind pose's 0.7595. MEASURED by glorp-doom (props.IdlePoses.Rest, check 21, 2026-11-02): the
// client's slam point on the cart is 0.3016 m over the bind pose's top, the same in seven slams. INFERRED: that every model under a
// blend tree with no idle animation holds its base clip's first key (glorp-doom named the cart alone). nil for neither.
func (s *Store) IdlePose(definition uint64) map[uint32]props.BonePose {
	if pose := s.poses[s.models[definition].Idle]; pose != nil {
		return pose
	}
	set := s.BlendSet(s.ModelBlendSet(definition))
	if set == nil || len(set.Aliases) == 0 {
		return nil
	}
	clip, ok := set.ClipAt(set.Aliases[0], 0, nil)
	if !ok {
		return nil
	}
	for _, c := range s.clips[definition] {
		if c.File == clip {
			return c.Poses(0)
		}
	}
	return nil
}

// ModelOf is the model of a placed definition whose model the server reads: one it makes, or a breakable prop. False for any other.
func (s *Store) ModelOf(definition uint64) (Model, bool) {
	m, ok := s.models[definition]
	return m, ok
}

// ModelDefinitions are the definitions ModelOf answers whose model has its content key (the ones the collision library reads a
// model file for), in order.
func (s *Store) ModelDefinitions() []uint64 {
	out := make([]uint64, 0, len(s.models))
	for definition, m := range s.models {
		if m.HasKey {
			out = append(out, definition)
		}
	}
	slices.Sort(out)
	return out
}

// KillVolumes are the damage areas of a map's entity chunk, in chunk order; nil for a map without any.
func (s *Store) KillVolumes(mapGUID uint64) []KillVolume { return s.volumes.get(mapGUID) }

// BreakSlot is a breakable prop of a map and its bits in the map's field of zones.
type BreakSlot struct {
	Chunk      int // its place in the entity chunk; with the map's first entity added, its flat index
	Bit, Bits  int // its first bit and how many it has
	Definition uint64
	Client     bool // it has a client id: the client makes it
	Position   [3]float64
	Rotation   [4]float64
	Scale      [3]float64
}

// Breakables are the breakable props of a map.
type Breakables struct {
	NBits int         // the length of the field, a bit for each zone
	Slots []BreakSlot // in the order of their bits
}

// Breakables are a map's breakable props; nil for a map without any. Whether the client alone breaks a prop, and the health of its
// zones, are its definition's (Flags, ModelOf).
func (s *Store) Breakables(mapGUID uint64) *Breakables { return s.breaks.get(mapGUID) }

// MapHeadersWithMusic are the map headers the data has an m_musicTease for, in order.
func (s *Store) MapHeadersWithMusic() []uint64 {
	out := make([]uint64, 0, len(s.mapMusic))
	for h := range s.mapMusic {
		out = append(out, h)
	}
	slices.Sort(out)
	return out
}

// MapsWithBreakables are the maps Breakables answers for, in order.
func (s *Store) MapsWithBreakables() []uint64 { return slices.Sorted(slices.Values(s.breaks.maps())) }

// MapsWithKillVolumes are the maps KillVolumes answers for, in order.
func (s *Store) MapsWithKillVolumes() []uint64 { return slices.Sorted(slices.Values(s.volumes.maps())) }

// MapsWithRoutes are the maps Routes answers for, in order.
func (s *Store) MapsWithRoutes() []uint64 { return slices.Sorted(slices.Values(s.routes.maps())) }

// Volume is the volume of an entity a map places, in world space; nil for an entity the map did not place or that names no area.
func (s *Store) Volume(mapGUID uint64, entity uint32) []Box {
	first, ok := s.first[mapGUID]
	if !ok || entity&0x80000000 == 0 {
		return nil
	}
	return s.mapParts.part(mapGUID).areas[int(entity&0x7FFFFFFF)-first]
}

// MapEntity is a map's own entity definition (the map asset's +0xF0, graphmap.MapEntities): the entity the server makes at map
// load; false for a map that sets none.
func (s *Store) MapEntity(mapGUID uint64) (uint64, bool) {
	def, ok := s.mapEnts[mapGUID]
	return def, ok && def != 0
}

// FirstEntity is a map's first entity number (graphmap.FirstEntities): a placed entity's id is 0x80000000 with its place in the
// chunk plus this number. False for a map the data has none for.
func (s *Store) FirstEntity(mapGUID uint64) (int, bool) {
	first, ok := s.first[mapGUID]
	return first, ok
}

// mapName is what a map's header names it by (graphmap.MapNames).
type mapName struct {
	Event  string   `json:"event"`
	File   string   `json:"file"`
	Barred *float64 `json:"barred"`
}

// BarredHeight is a map record's height under which the client's query 0xC1F280 bars every point: the float at +0x204 of the map's
// 002 asset (graphmap.MapNames, "barred"; the record's copy 0x1B56CE0 from the asset at +0xF0, its +0x114); barred.Height (-10000,
// the record's constructor) for a nil store or a map the data gives none.
func (s *Store) BarredHeight(mapGUID uint64) float64 {
	if s != nil {
		if h := s.mapNames[mapGUID].Barred; h != nil {
			return *h
		}
	}
	return -10000
}

// MapName is the name an event version of a map has of its own in its header (graphmap.MapNames: "Hanamura (Winter)"); false for
// a map whose header names none.
func (s *Store) MapName(mapGUID uint64) (string, bool) {
	name := s.mapNames[mapGUID].Event
	return name, name != ""
}

// MapFile is a map's path in the game's sources as its header names it (m_mapName: "Maps\London\London - Kings Row -
// Archives"); "" when the data has none.
func (s *Store) MapFile(mapGUID uint64) string { return s.mapNames[mapGUID].File }

// MapHeaderMusic is the asset the map header names in m_musicTease (graphmap.MapMusic); false for a header the data does not
// have or one that names none.
func (s *Store) MapHeaderMusic(header uint64) (uint64, bool) {
	music, ok := s.mapMusic[header]
	return music, ok && music != 0
}

// Rulesets are the ruleset defaults; nil when the data has none, and a nil table answers nil for every key.
func (s *Store) Rulesets() *rulesets.Table {
	if s == nil {
		return nil
	}
	return s.rulesets
}

// Graph is the graph with a 16-bit index (0x13C1), nil when the server does not have it. Every match asks for one all the time, so a
// graph that is decoded costs no lock, and decoding one (long, for a big graph) holds up only those that ask for a graph that is not.
func (s *Store) Graph(index int) *Graph {
	if index >= 0 && index < len(s.decoded) {
		if g := s.decoded[index].Load(); g != nil {
			return g
		}
	}
	s.mu.Lock()
	g, ok := s.graphs[index]
	_, known := s.records[index]
	s.mu.Unlock()
	if ok {
		return g
	}
	if !known {
		return nil
	}
	s.decoding.Lock()
	defer s.decoding.Unlock()
	s.mu.Lock()
	g, ok = s.graphs[index]
	raw := s.records[index]
	s.mu.Unlock()
	if ok {
		return g // another decoded it meanwhile
	}
	text, err := unpackRecord(raw)
	var v any
	if err == nil {
		v, err = data.DecodeShared(text)
	}
	record, _ := v.(data.Object)
	if err != nil || record == nil {
		panic(fmt.Sprintf("graph: graph %04X does not decode after Parse read it: %v", index, err))
	}
	g = settle.Data(newGraph(record))
	s.mu.Lock()
	s.graphs[index] = g
	s.records[index] = nil
	s.mu.Unlock()
	if index >= 0 && index < len(s.decoded) {
		s.decoded[index].Store(g)
	}
	return g
}

// DecodeAll decodes every graph now: all of them take about a second and 320 MB (2026-11-02), and a match that meets a graph for the
// first time in a fight then does not wait for it. It decodes the bodies' blend sets, skeletons, clips, baked rigs and aim sheets
// too: a body's first spawn decoded its own inside a tick (a round's start spawns every body in one tick: about 25 ms of it,
// 2026-11-23).
func (s *Store) DecodeAll() {
	for _, index := range s.Indexes() {
		s.Graph(index)
	}
	data.ForgetShared() // every graph is decoded: what finds a copy is not needed again
	s.mu.Lock()
	sets, models, clips, motions, rigs, sheets := keysOf(s.blendSets), keysOf(s.skeletons), keysOf(s.clipPoses),
		keysOf(s.clipMotions), keysOf(s.rigsRaw), keysOf(s.aimSheets)
	s.mu.Unlock()
	for _, g := range sets {
		decodeContained(func() { s.BlendSet(g) })
	}
	for _, g := range models {
		decodeContained(func() { s.Skeleton(g) })
	}
	for _, g := range clips {
		decodeContained(func() { s.ClipPose(g) }) // the keys are clip files, and props.ClipGUID of a clip file is the file
	}
	for _, g := range motions {
		decodeContained(func() { s.motionOf(g) })
	}
	for _, g := range rigs {
		decodeContained(func() { s.BakedRig(g) })
	}
	for _, g := range sheets {
		decodeContained(func() { s.AimSheet(g) })
	}
}

// decodeContained runs one of DecodeAll's body decodes and drops its panic: an entry that does not decode was decoded only
// when a body used it, so it must not stop the server's start. Each decode panics before it keeps its result and deletes the
// raw entry, and unlocks by defer, so a later use of that entry panics as it always did.
func decodeContained(decode func()) {
	defer func() { _ = recover() }()
	decode()
}

func keysOf(m map[uint64]json.RawMessage) []uint64 { return slices.Collect(maps.Keys(m)) }

// Indexes are the indexes of every graph, ascending.
func (s *Store) Indexes() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]int, 0, len(s.records))
	for index := range s.records {
		out = append(out, index)
	}
	slices.Sort(out)
	return out
}

// Bodies are the hero bodies by their 003 GUID.
func (s *Store) Bodies() map[uint64]Body { return s.bodies }

// BodyGUIDs are the bodies' GUIDs in the file's order.
func (s *Store) BodyGUIDs() []uint64 { return s.order }

// Entities are the entity definitions that are not bodies, by their 003 GUID.
//
// It decodes every definition, which stay live: a match asks for one at a time (EntityDef).
func (s *Store) Entities() map[uint64]Entity {
	if s.allEntities == nil {
		return nil
	}
	return s.allEntities()
}

// EffectViewers are the viewers any component of an effect plays for (props.ViewOwn, ViewOwnWorld, ViewOthers), for the effects
// the remote-synced Play-effect actions name; false for an effect the data does not give (one that is not a constant, or has
// no component).
func (s *Store) EffectViewers(effect uint64) (uint8, bool) {
	if s == nil {
		return 0, false
	}
	v, ok := s.effectViewers[effect]
	return v, ok
}

// modelLooks is the graph data's "modelLooks" (graphmap.Mapper.ModelLooks): each definition's model component look and own
// visibility sets, and each look's sets, by GUID text.
type modelLooks struct {
	Definitions map[string]struct {
		Look string   `json:"look"`
		Sets []string `json:"sets"`
	} `json:"definitions"`
	Looks map[string][]string `json:"looks"`
}

// LookSets are the visibility sets a placement of the definition shows, with the look its instance data names (0: none); known
// is false for a definition or a look the data does not have (props.LookSets). The component's own sets stand over any look;
// else the instance's look stands over the definition's (HYPOTHESIS, after LeSqueed's vm-casc-parser commit a428c1e3: the
// client's pick of the look its model component loads is not read; every Practice Range railing names the definition's own
// look or none; gap-physics-props).
func (s *Store) LookSets(definition, look uint64) (sets []uint64, known bool) {
	if s == nil {
		return nil, false
	}
	d, ok := s.modelLooks.Definitions[fmt.Sprintf("0x%016X", definition)]
	if !ok {
		return nil, false
	}
	if len(d.Sets) > 0 {
		return guidsOf(d.Sets), true
	}
	if look == 0 {
		look, _ = strconv.ParseUint(strings.TrimPrefix(d.Look, "0x"), 16, 64)
	}
	if look == 0 {
		return nil, true
	}
	names, ok := s.modelLooks.Looks[fmt.Sprintf("0x%016X", look)]
	if !ok {
		return nil, false
	}
	return guidsOf(names), true
}

// guidsOf are GUID texts as numbers (a text that is none reads as 0).
func guidsOf(texts []string) []uint64 {
	out := make([]uint64, 0, len(texts))
	for _, t := range texts {
		n, _ := strconv.ParseUint(strings.TrimPrefix(t, "0x"), 16, 64)
		out = append(out, n)
	}
	return out
}

// ModelBlendSet is the blend-tree set a definition's model component names (STUModelComponent m_animBlendTreeSet): the set
// its entity's own model plays from; 0 when the data names none.
func (s *Store) ModelBlendSet(definition uint64) uint64 {
	if s == nil {
		return 0
	}
	return s.modelSets[definition]
}

// BlendSet is a blend-tree set (an 0x021 asset) in animset's form, decoded when it is first asked for; nil for one the data does
// not have.
func (s *Store) BlendSet(guid uint64) *animset.Set {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	set, ok := s.blendDecoded[guid]
	_, held := s.blendSets[guid]
	s.mu.RUnlock()
	if ok || !held {
		return set
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if set, ok = s.blendDecoded[guid]; ok {
		return set // another decoded it meanwhile
	}
	raw, ok := s.blendSets[guid]
	if !ok {
		return nil
	}
	set = &animset.Set{}
	if err := json.Unmarshal(raw, set); err != nil {
		panic(fmt.Sprintf("graph: blend set %016X does not decode: %v", guid, err))
	}
	if s.blendDecoded == nil {
		s.blendDecoded = map[uint64]*animset.Set{}
	}
	set = settle.Data(set)
	s.blendDecoded[guid] = set
	delete(s.blendSets, guid)
	return set
}

// RayFilters are the install's cast filter assets (stu/graphmap, rayfilters.go), as the JSON text rayfilter.Parse reads;
// nil for a file without them.
func (s *Store) RayFilters() []byte { return s.rayFilters }

// RayReceivers are the ray-cast receivers of the definitions the data holds (stu/graphmap, rayfilters.go), as the JSON text
// rayfilter.ParseReceivers reads; nil for a file without them.
func (s *Store) RayReceivers() []byte { return s.rayReceivers }

// Premade are the queue cards' premade rulesets (stu/graphmap, gamerulesets.go); nil for a file without them, which holds
// none.
func (s *Store) Premade() *rulesets.PremadeSet { return s.premade }

// StatsOf are the stats a stat event of the number adds to (a STUStatEvent value), ascending: the counters whose
// m_primaryEvent it is and the per-match totals over one of them (StatsOf(44) is the counter 0x...31D and the board's
// Objective Time 0x...327). None for an event no stat counts, and for a file without the stats.
func (s *Store) StatsOf(event int) []uint64 { return s.statEvents[event] }

// StatKind is how the career keeps a stored stat (derived 0): its m_updateType (0 a sum, 1 the highest, 2 the lowest) and
// m_timeframe (3 the lifetime, 2 one game, 1 one life, 6 one run). False for a derived stat, which the client computes, and for
// a stat the data does not have.
func (s *Store) StatKind(stat uint64) (update, frame int, ok bool) {
	k, ok := s.statKinds[stat]
	return k.update, k.frame, ok
}

// BestOf is the stored total a stored best is the best of (stu/graphmap bestSources: the total of the best's name, "Damage
// Blocked" of "Damage Blocked - Most in Game"); false for a stat that is no best of a total, and for a file without the pairs.
func (s *Store) BestOf(best uint64) (total uint64, ok bool) {
	total, ok = s.statBests[best]
	return total, ok
}

const careerStatListings = 0x0CA00000000001AC

// StatRatioBests lists the stored best ratios and their corresponding total ratios when the career lists a pair.
func (s *Store) StatRatioBests() map[uint64]uint64 { return s.statRatioBests }

func ratioBestsOf(records map[string]statRecord, listings Record) map[uint64]uint64 {
	var out map[uint64]uint64
	for id, stat := range records {
		if stat.Derived == 0 && stat.Op == 1 && stat.Update == 1 {
			if out == nil {
				out = map[uint64]uint64{}
			}
			out[data.GUID(id)] = 0
		}
	}
	for _, raw := range data.Lst(listings.Fields["m_statListings"]) {
		item := data.Obj(raw)
		best := data.GUID(item["m_statBest"])
		if _, ok := out[best]; !ok {
			continue
		}
		if ref := item["m_statTotal"]; records[data.Str(ref)].Op == 1 && records[data.Str(ref)].Derived != 0 {
			out[best] = data.GUID(ref)
		}
	}
	return out
}

// Derivation is how the client computes a derived stat (derived 1) from others: its operator and its operands (with 0 when it
// has one). MEASURED (stat assets of build 104319): 0 the total of of (the board's Eliminations 0x...25 over 0x...1F), 1 the
// ratio of over with (Weapon Accuracy 0x...2F, Shots Hit over 0x...5F3). INFERRED from the names: 2 of less with (0x...42C,
// Games Played less Games Won), 3 of plus with (0x...5F3, Shots Hit plus Shots Missed). False for a stored stat, and for a
// file without the stats.
func (s *Store) Derivation(stat uint64) (op int, of, with uint64, ok bool) {
	d, ok := s.statDerived[stat]
	return d.op, d.of, d.with, ok
}

// derivation is a derived stat's operator and operands (Derivation).
type derivation struct {
	op       int
	of, with uint64
}

// derivationsOf are the derived stats' operators and operands (Derivation).
func derivationsOf(records map[string]statRecord) (map[uint64]derivation, error) {
	out := map[uint64]derivation{}
	parse := func(text string) (uint64, error) {
		if text == "" {
			return 0, nil
		}
		return strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64)
	}
	for text, r := range records {
		if r.Derived == 0 {
			continue
		}
		guid, err := parse(text)
		if err != nil {
			return nil, fmt.Errorf("graph: stat %q: %w", text, err)
		}
		of, err := parse(r.Of)
		if err != nil {
			return nil, fmt.Errorf("graph: stat %q: of %w", text, err)
		}
		with, err := parse(r.With)
		if err != nil {
			return nil, fmt.Errorf("graph: stat %q: with %w", text, err)
		}
		out[guid] = derivation{r.Op, of, with}
	}
	return out, nil
}

// statRecord is a stat asset as the graph data has it (stu/graphmap, stats.go).
type statRecord struct {
	Event   int    `json:"event"`
	Derived int    `json:"derived"`
	Op      int    `json:"op"`
	Of      string `json:"of"`
	With    string `json:"with"`
	Update  int    `json:"update"`
	Frame   int    `json:"frame"`
	BestOf  string `json:"best_of"`
}

// statKind is a stored stat's update type and time frame (StatKind).
type statKind struct{ update, frame int }

// statEventsOf are the stats each event adds to, and the kind of each stored stat: a counter (derived 0) counts its
// m_primaryEvent, and a derived stat of operator 0 over one counter and no second stat totals it (the board's per-match
// numbers: 0x...327 over 0x...31D). A derived stat of another operator (Weapon Accuracy 0x...2F, operator 1 over two stats: a
// ratio) is not a sum of events and is left to whoever keeps it, and so is a stored stat of operator 1 (MEASURED: the eight
// accuracy bests, 0x...1BB Weapon Accuracy - Best in Game of event 10 among them, a match's ratio kept at its highest). The third
// map is each stored best's total (BestOf).
func statEventsOf(records map[string]statRecord) (map[int][]uint64, map[uint64]statKind, map[uint64]uint64, error) {
	out := map[int][]uint64{}
	kinds := map[uint64]statKind{}
	bests := map[uint64]uint64{}
	counters := map[uint64]int{}
	parse := func(text string) (uint64, error) { return strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64) }
	for text, r := range records {
		if r.Derived != 0 {
			continue
		}
		guid, err := parse(text)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("graph: stat %q: %w", text, err)
		}
		kinds[guid] = statKind{r.Update, r.Frame}
		if r.BestOf != "" {
			total, err := parse(r.BestOf)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("graph: stat %q: best of %w", text, err)
			}
			bests[guid] = total
		}
		if r.Op != 0 {
			continue
		}
		counters[guid] = r.Event
		out[r.Event] = append(out[r.Event], guid)
	}
	for text, r := range records {
		if r.Derived == 0 || r.Op != 0 || r.With != "" || r.Of == "" {
			continue
		}
		guid, err := parse(text)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("graph: stat %q: %w", text, err)
		}
		of, err := parse(r.Of)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("graph: stat %q: %w", text, err)
		}
		if event, ok := counters[of]; ok {
			out[event] = append(out[event], guid)
		}
	}
	for event := range out {
		slices.Sort(out[event])
	}
	return out, kinds, bests, nil
}

// Comms is the text of the "comms" section, for comms.Parse: the communication wheel, emotes and voice lines that graphmap's
// comms.go collects. nil when the data has no such section.
func (s *Store) Comms() []byte { return s.comms }

// Definition is the entity definition of a 003 GUID, whether an entity's or a body's (a body's has no component list);
// false when the data has neither.
func (s *Store) Definition(guid uint64) (Entity, bool) {
	if e, ok := s.EntityDef(guid); ok {
		return e, true
	}
	if b, ok := s.bodies[guid]; ok {
		return Entity{Body: b}, true
	}
	return Entity{}, false
}

// Missing are the graphs a kept graph names that are not in the data.
func (s *Store) Missing() []int { return slices.Clone(s.missing) }

// Aura is the status record of a 053 GUID; false when the data has none.
func (s *Store) Aura(guid uint64) (Aura, bool) {
	a, ok := s.auras[guid]
	return a, ok
}

// Auras are the status records by their 053 GUID.
func (s *Store) Auras() map[uint64]Aura { return s.auras }

// parseMode reads a member of the "modes" section.
func parseMode(member jsonx.Member) (Mode, error) {
	var record data.Object
	if err := data.Decode(member.Value, &record); err != nil {
		return Mode{}, err
	}
	guid := data.GUID(member.Key)
	if guid == 0 {
		return Mode{}, fmt.Errorf("graph: the mode %q has no GUID for a key", member.Key)
	}
	m := Mode{GUID: guid, Graph: data.Int(record["graph"]), Type: data.Int(record["type"]), Values: map[int]expr.Value{}}
	for _, v := range data.Lst(record["identifiers"]) {
		m.Identifiers = append(m.Identifiers, data.GUID(v))
	}
	for _, item := range data.Lst(record["teams"]) {
		o := data.Obj(item)
		team := ModeTeam{Team: data.Int(o["team"]), Controller: data.Int(o["controller"]), Body: data.Int(o["body"])}
		if heroes := data.Obj(o["heroes"]); heroes != nil {
			team.Heroes.Class = data.Str(heroes["class"])
			for _, hero := range data.Lst(heroes["list"]) {
				team.Heroes.Heroes = append(team.Heroes.Heroes, data.GUID(hero))
			}
		}
		m.Teams = append(m.Teams, team)
	}
	for _, list := range []string{"values", "values2"} {
		for key, raw := range data.Obj(record[list]) {
			k, err := strconv.ParseUint(key, 0, 32)
			if err != nil {
				return Mode{}, fmt.Errorf("graph: mode %s: key %q: %w", member.Key, key, err)
			}
			encoded, err := json.Marshal(raw)
			if err != nil {
				return Mode{}, err
			}
			value, err := rulesets.ParseValue(encoded)
			if err != nil {
				return Mode{}, fmt.Errorf("graph: mode %s: the value of key %s: %w", member.Key, key, err)
			}
			m.Values[int(k)] = value
		}
	}
	return m, nil
}

// Mode is the game mode record of a 0C5 GUID; false when the data has none.
func (s *Store) Mode(guid uint64) (Mode, bool) {
	if s == nil {
		return Mode{}, false
	}
	m, ok := s.modes[guid]
	return m, ok
}

// Modes are the game mode records by their GUID; empty when the data has none.
func (s *Store) Modes() map[uint64]Mode {
	if s == nil {
		return nil
	}
	return s.modes
}

// killVolumesOf reads a map's part of the "killVolumes" section.
func killVolumesOf(raw []byte) ([]KillVolume, error) {
	var list data.List
	if err := data.Decode(raw, &list); err != nil {
		return nil, err
	}
	out := make([]KillVolume, 0, len(list))
	for _, item := range list {
		record := data.Obj(item)
		v := KillVolume{Placeable: data.Int(record["placeable"]), Identifier: data.GUID(record["identifier"]),
			Amount: data.Float(record["amount"]), Area: boxesOf(record["area"])}
		for i, flag := range data.Lst(record["flags"]) {
			if i < len(v.Flags) {
				v.Flags[i] = byte(data.Int(flag))
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// staticsOf reads a map's part of the "statics" section.
func staticsOf(raw []byte) ([]Static, error) {
	var list data.List
	if err := data.Decode(raw, &list); err != nil {
		return nil, err
	}
	out := make([]Static, 0, len(list))
	for _, item := range list {
		record := data.Obj(item)
		st := Static{Index: data.Int(record["index"]), Definition: data.GUID(record["definition"]), Identifier: data.GUID(record["identifier"]),
			EntitySchema: data.Lst(record["entity_schema"])}
		st.Position, st.Rotation, st.Scale = frameOf(record)
		out = append(out, st)
	}
	return out, nil
}

// breakablesOf reads a map's part of the "breakables" section: {"nbits", "defs", "slots"}, each slot one flat list (graphmap,
// breakables.go).
func breakablesOf(raw []byte) (*Breakables, error) {
	var record data.Object
	if err := data.Decode(raw, &record); err != nil {
		return nil, err
	}
	defs, slots := data.Lst(record["defs"]), data.Lst(record["slots"])
	out := &Breakables{NBits: data.Int(record["nbits"]), Slots: make([]BreakSlot, 0, len(slots))}
	for k, item := range slots {
		v := data.Lst(item)
		if len(v) != 15 {
			return nil, fmt.Errorf("graph: breakable slot %d has %d values, not 15", k, len(v))
		}
		def := data.Int(v[3])
		if def < 0 || def >= len(defs) {
			return nil, fmt.Errorf("graph: breakable slot %d names definition %d of %d", k, def, len(defs))
		}
		slot := BreakSlot{Chunk: data.Int(v[0]), Bit: data.Int(v[1]), Bits: data.Int(v[2]), Definition: data.GUID(defs[def]), Client: data.Int(v[4]) != 0}
		for i := range slot.Position {
			slot.Position[i], slot.Scale[i] = data.Float(v[5+i]), data.Float(v[12+i])
		}
		for i := range slot.Rotation {
			slot.Rotation[i] = data.Float(v[8+i])
		}
		out.Slots = append(out.Slots, slot)
	}
	return out, nil
}

// AllPlaced are the entities every map places.
func (s *Store) AllPlaced() []Placed {
	var out []Placed
	for _, m := range s.mapParts.maps() {
		out = append(out, s.Placed(m)...)
	}
	return out
}
