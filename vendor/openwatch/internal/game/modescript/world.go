// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/fixedrand"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// directory is the entities of a run that have a component, and what they share: the signals held for the world, the tags the graphs
// gave, and the host's answers (Config).
type directory struct {
	comps      map[uint32]*runtime.Component
	order      []uint32 // the entities in the order they were added
	mapGUID    uint64
	setVersion uint64
	// pointOf is the index in points of the first point of each entity (set once with points).
	pointOf map[uint32]int
	// messages are the undelivered messages' lines in the order they were first sent, seen the same lines.
	messages []string
	seen     map[string]bool
	// held is what keeps each world signal up: one source for each state that sends it, in the order they came.
	held    map[uint64][]runtime.Delivery
	deliver func(target uint32, message uint64, params *runtime.Params, sender uint32) bool // Config.Deliver
	signal  func(target uint32, change nodes.SignalChange, d runtime.Delivery)              // Config.Signal
	launch  func(entity uint32) *runtime.Component                                          // Config.Launch
	auraOn  func(entity uint32) *runtime.Component                                          // Config.AuraOn
	// dummyBots is Config.DummyBots.
	dummyBots nodes.DummyBotWorld

	hosted Hosted // Config.Hosted
	// tags are the tags the graphs gave entities, counted, as two states may give an entity the same one.
	tags map[uint32]map[uint64]int
	// gone are the entities a graph destroyed: no tag finds them.
	gone map[uint32]bool
	// taggedKept is, by tag, the map's points and the entities the graphs tagged that carry it, and taggedAsked all those entities: only
	// addTags, removeTags and a destroy change what they answer (dropKeptTags), and every map object's filter asks each frame.
	taggedKept  map[uint64][]uint32
	taggedAsked map[uint32]bool
	// tagLists is TagList's answer, by entity, for the entities whose tags the directory holds (a point, or a tag a graph gave);
	// dropped with taggedKept
	tagLists map[uint32][]uint64
	destroy  func(entity uint32)                           // Config.Destroy
	end      nodes.MatchEnder                              // Config.End
	pawn     func(entity uint32) (pawn uint32, known bool) // Config.Pawn
	// facts is what the match knows (nil: it knows nothing, as an offline run); noise are the table words classPick took,
	// by index, shared by every entity of the run.
	facts Facts
	// mission is what a PvE mission's graphs ask (nil: not a mission).
	mission     Mission
	noise       map[int]uint32
	picks       map[int]uint32                                 // Config.Picks
	onPick      func(int, uint32)                              // Config.OnPick
	team        func(entity uint32) (team int, known bool)     // Config.Team
	points      []Point                                        // Config.Points, in the order of the map's entity chunk
	entities    func() []uint32                                // Config.Entities
	entityFacts func(entity uint32) (driver.EntityFacts, bool) // Config.EntityFacts
	entityTags  func(entity uint32) ([]uint64, bool)           // Config.EntityTags
	// hostTags is Config.HostTags.
	hostTags runtime.Tagger
	clear    func(from, to expr.Vec3) bool // Config.Clear
	// ground is the host's walkable floor (Config.Ground).
	ground func(at expr.Vec3) (expr.Vec3, bool)
	// everyCard is Config.EveryCard.
	everyCard bool
	// walkable is Config.Walkable.
	walkable func(center expr.Vec3, travel float64) ([]nodes.WalkPoint, bool)
	// volumes is Config.Volumes.
	volumes func() driver.Volumes
	// speak takes the voice lines (Config.Speak); nil: none is taken.
	speak func(nodes.Speech) (float64, bool)
	// statEvent takes the stat events the graphs raise (Config.StatEvent); nil: none is counted.
	statEvent func(entity uint32, event int, amount float64) bool
	// stat takes the stats the graphs track (Config.Stat, nodes.StatTracker); nil: none is tracked.
	stat func(entity uint32, stat uint64, amount float64, secondary bool) bool
	// teamIndex keeps the team indices the graphs give (Config.TeamIndex); nil: none is kept.
	teamIndex func(entity uint32, team int) bool
	// orders takes the engine orders (Config.Orders); nil: none is taken.
	orders func(o nodes.Order)
	// makeReplay and playOfTheGame are Config.MakeReplay and Config.PlayOfTheGame; nil: no replay, no answer.
	makeReplay    func(o nodes.Order) (int, bool)
	playOfTheGame func() (start, end float64, ok bool)
	customGame    func() bool // Config.CustomGame
	search        func(s *runtime.State) []uint32
	afk           nodes.AFKWorld
	spawnAI       func(identifier uint64)
	// modifyHealth applies the graphs' ModifyHealth states (Config.ModifyHealth); nil: none is applied.
	modifyHealth func(target, instigator uint32, amount float64, lethal bool)
	// setHealth sets an entity's pools (Config.SetHealth); nil: none is set.
	setHealth func(entity uint32, amount float64) bool
	// push and blast are Config.Push and Config.Blasts; nil: no push, no blast.
	push  func(s *runtime.State, modify data.Object, target uint32)
	blast func(e nodes.Explosion)
	// pools answers the health pool natives (Config.Pools); nil: none is known.
	pools func(entity uint32) (driver.Pools, bool)
	// maker makes the entities the graphs' creating nodes ask for (Config.Maker); nil: none is made.
	maker nodes.EntityMaker
	// overrideGraphs takes the graph tables (Config.OverrideGraphs); nil: none is applied.
	overrideGraphs func(key *runtime.State, o nodes.GraphOverride, on bool)
}

// newDirectory is a directory of nothing.
func newDirectory() *directory {
	return &directory{
		comps: map[uint32]*runtime.Component{}, seen: map[string]bool{}, held: map[uint64][]runtime.Delivery{},
		noise: map[int]uint32{}, tags: map[uint32]map[uint64]int{}, gone: map[uint32]bool{},
	}
}

// add puts an entity's component in the directory.
func (d *directory) add(entity uint32, comp *runtime.Component) {
	d.comps[entity] = comp
	d.order = append(d.order, entity)
}

// has reports whether an entity has a component in the directory; a destroyed one has none any more.
func (d *directory) has(entity uint32) bool { return d.comps[entity] != nil }

// World is what the graphs of one entity of the run, the mode entity or a map's, ask outside that entity: the mode's ruleset values
// (the record's over the schemas' defaults) and the other entities of the directory. What it cannot do it writes down, each kind
// apart: the config var classes it has no value for, which are null, and the messages nobody took.
type World struct {
	runtime.BaseWorld
	mode              graph.Mode
	entity, settings  uint32 // whose world it is, and the mode entity
	dir               *directory
	factsWord         func(entity uint32) (uint64, bool) // PassesMasksOf's word of the host's facts
	asked, unanswered map[string]bool                    // config var classes (Native)
	trainingComplete  func()
	playersLoaded     func() bool
}

func (w *World) CompleteHeroSwitchTraining() {
	if w.trainingComplete != nil {
		w.trainingComplete()
	}
}

var (
	_ runtime.World            = (*World)(nil)
	_ nodes.Signals            = (*World)(nil)
	_ nodes.TaggedWorld        = (*World)(nil)
	_ nodes.Broadcaster        = (*World)(nil)
	_ nodes.HealthModifier     = (*World)(nil)
	_ nodes.HealthSetter       = (*World)(nil)
	_ nodes.PackagePusher      = (*World)(nil)
	_ nodes.Exploder           = (*World)(nil)
	_ nodes.EntityDestroyer    = (*World)(nil)
	_ nodes.MatchEnder         = (*World)(nil)
	_ nodes.StatEventAdder     = (*World)(nil)
	_ nodes.StatTracker        = (*World)(nil)
	_ nodes.TeamIndexWorld     = (*World)(nil)
	_ nodes.OrderWorld         = (*World)(nil)
	_ nodes.GraphOverrideWorld = (*World)(nil)
	_ runtime.Directory        = (*World)(nil)
	_ runtime.Tagger           = (*World)(nil)
	_ runtime.FlagDirectory    = (*World)(nil)
	_ nodes.EntityLister       = (*World)(nil)
	_ nodes.PointWorld         = (*World)(nil)
	_ nodes.SightWorld         = (*World)(nil)
	_ nodes.Launcher           = (*World)(nil)
	_ nodes.Speaker            = (*World)(nil)
	_ nodes.TimedSpeaker       = (*World)(nil)
)

// newWorld is the world of one entity of a run of the mode; settings is the mode entity.
func newWorld(store *graph.Store, mode graph.Mode, entity, settings uint32, dir *directory) *World {
	return &World{
		BaseWorld: runtime.BaseWorld{Mode: mode.GUID, Rules: store.Rulesets()},
		mode:      mode, entity: entity, settings: settings, dir: dir, asked: map[string]bool{}, unanswered: map[string]bool{},
	}
}

var _ runtime.MaskTester = (*World)(nil)

// PassesMasksOf implements runtime.MaskTester: the mask test of a candidate for an entity of the run (the mode entity, a map
// object) on the host's facts (driver.Entities.Masks, as ListEntities' filter test), which the lists the graphs keep ask
// (p110_word3). Not settled in a run without the host's facts.
func (w *World) PassesMasksOf(filter data.Object, asker, candidate uint32) (pass, settled bool) {
	facts := w.dir.entityFacts
	if facts == nil || !expr.ValidEntity(candidate) {
		return false, false
	}
	if data.Int(filter[stuname.M_acceptBitmask]) == speakerKind && w.dir.facts != nil && data.Int(filter[stuname.M_requiresBitmask]) == 0 {
		return w.dir.facts.FlagsOf(candidate)&speakerKind != 0, true // no word holds it: the match's flags do (match.speakerFlag)
	}
	if w.factsWord == nil { // the one closure for the run's every test
		w.factsWord = func(entity uint32) (uint64, bool) {
			f, known := w.dir.entityFacts(entity)
			return f.Word, known
		}
	}
	return driver.Entities{Asker: asker, Word: w.factsWord, Facts: facts}.Masks(filter, candidate)
}

var _ runtime.MaskReader = (*World)(nil)

// PassesReadMasksOf implements runtime.MaskReader: PassesMasksOf of a filter whose masks are read (runtime.FilterMasks), as a list
// asks it of each candidate. A read mask is data.Int of its field, 0 for none, so masks[0] and masks[1] are the two fields
// PassesMasksOf reads.
func (w *World) PassesReadMasksOf(filter data.Object, masks [6]uint64, asker, candidate uint32) (pass, settled bool) {
	facts := w.dir.entityFacts
	if facts == nil || !expr.ValidEntity(candidate) {
		return false, false
	}
	if masks[0] == speakerKind && w.dir.facts != nil && masks[1] == 0 {
		return w.dir.facts.FlagsOf(candidate)&speakerKind != 0, true
	}
	if w.factsWord == nil {
		w.factsWord = func(entity uint32) (uint64, bool) {
			f, known := w.dir.entityFacts(entity)
			return f.Word, known
		}
	}
	return driver.Entities{Asker: asker, Word: w.factsWord, Facts: facts}.ReadMasks(masks, candidate)
}

// speakerKind is the filter's kind 0x80000, the entities that speak (Retribution's speaker pool, 0x105C n137).
const speakerKind = 0x80000

// PassesEntryFilter implements runtime.EntryFilterer: only the filter's conditions are tested, for neither words nor tags are looked
// up here.
func (w *World) PassesEntryFilter(inst *runtime.Instance, filter data.Object, sender uint32) bool {
	return driver.PassesEntryFilter(inst, filter, sender, nil, nil)
}

// Ruleset is the mode's value of a rule: its record's, else the schemas' default.
func (w *World) Ruleset(key int) expr.Value {
	if value, ok := w.mode.Values[key]; ok {
		return value
	}
	return w.BaseWorld.Ruleset(key)
}

// Setting is Ruleset under the name the asked classes use (runtime.Asked).
func (w *World) Setting(key int) expr.Value { return w.Ruleset(key) }

// The config var classes the modes' graphs evaluate that this world answers, found by running them
// (TestEveryClassTheModeGraphsAskIsKnown). Any other is null and listed (Runner.Unanswered).
const (
	// classListInner is the container a map entry holds: a list of its m_configVars, as the list STUConfigVarArray is (expr answers
	// both in every world since LeSqueed's vm-casc-parser commit b576bfbf; HYPOTHESIS: a list too; refuted by a graph that
	// reads such a container as something else).
	classListInner = stuname.STUConfigVarArrayDeep
	// classMap is a map: a list of STUConfigVarObjectKVPair {m_identifier, m_value}, in order. An item's key is the number of its
	// identifier, and it is read as a member (the fold at the end of 0x180A pos 53 reads id(215), the seconds, and id(2579), the
	// no-fade flag). CODE: 0x1b78c00.
	classMap = stuname.STUConfigVarObject
	// classSettings is the entity that holds the game's settings: the mode entity (practice-range.md section 3, by the Training Partner
	// rule). HYPOTHESIS for every other graph; refuted by a message sent to it that only another entity listens for.
	classSettings = stuname.STUConfigVarGetMasterEntity
	// classConsole and classFalse have one evaluator, 0xcef730, which writes false (Gibraltar's name for it is
	// ConfigVar_ConstFalse_IsConsole).
	classConsole = stuname.STUConfigVarIsInternalBuild
	classFalse   = stuname.STUConfigVarIsGameModeLegacy
	// classNullResource gives the resource with id 0 (0xceb0e0), which reads as false.
	classNullResource = stuname.STUConfigVarGetCurPvPPhase
	// classCompetitive is STUConfigVarUseRankedRules (0xcdd1d0): the ruleset value 0x2548, looked up by 0xd9d2c0 in the lobby's
	// overrides and then in the mode, -1 when neither has it. The evaluator fails without a value.
	classCompetitive = runtime.CompetitiveClass
	// classLeast and classElement are runtime's array evaluators, which every world answers.
	classLeast   = runtime.ClassLeast
	classElement = runtime.ClassElement
	// classPick is STUConfigVarGetFixedRNGInt (0xcd0dd0): a whole number from m_startOfRange to m_endOfRange,
	// both included, taken from the client's fixed table of 16,384 random numbers (RVA 0x32419d0) at m_index (an int, 0 when not
	// set): the table's entry at index and 0x3fff, modulo the number of values, plus the lower bound (0x184b220; fixedrand.Int).
	// A Control match's first place is such a number.
	classPick = stuname.STUConfigVarGetFixedRNGInt
	// classBodies is the bodies of the game's players in the order of its player list, the match's slots (0xce2e40). For each player
	// m_alwaysGetPrimaryBody chooses: 0 the body it controls, 1 its hero (sounds.md 13.2).
	classBodies = stuname.STUConfigVarGameParticipantsBodyList
	// classTeamSlots is how many places the team m_team has (0xce48d0), the lobby entry's +0x61; 0 when 0xd9db40 finds no such team,
	// as for the default, team -1.
	classTeamSlots = stuname.STUConfigVarGetGameModeTeamSize
	// classTeamFull is whether that team has at least as many players as places (0xce9e10).
	classTeamFull = stuname.STUConfigVarIsGameModeTeamFull
	// classPosition is where m_entity is (0xccc750), with no value for an entity that is nowhere. It is one of the asked classes, so
	// Fact answers it.
	classPosition = stuname.STUConfigVarGetEntityPosition
	// classController is STUConfigVarGetPrimaryPossessorEntity, the entity that controls an entity (component 44's possessor): one of the asked classes
	// (expr's asked table, field m_entity), so the world answers it through Fact.
	classController = stuname.STUConfigVarGetPrimaryPossessorEntity
	// classTeamPlayers is STUConfigVarGetNumPlayersOnTeam: how many players the team m_teamIdx has in the match (Facts.TeamPlayers), the number
	// Elimination's round end compares with the team's living bodies (0xD0B pos 28 and 29: the team had players and has none
	// alive) and the presentation entities take from the team's slots for its empty ones. HYPOTHESIS for the meaning, from those
	// uses (the role mode.team_players_alt): no field names it, and the client registers the class with an
	// evaluator not read. After LeSqueed's vm-casc-parser commit 3e2fe804 (modescript/world.go classTeamPlayersAlt), which answers
	// STUConfigVarIsGameModeTeamFull as the same count; this tree keeps STUConfigVarIsGameModeTeamFull as the client's evaluator 0xce9e10 reads it (classTeamFull).
	classTeamPlayers = stuname.STUConfigVarGetNumPlayersOnTeam
	// classAllPlayers is STUConfigVarGameParticipantsList: every player of the match, as their entities (the controllers): Deathmatch's first
	// assignment of its player list (0xF73 n264, the list 0x1D8E that a player's 0x873 adds itself to and its 0x872 leaves) and the
	// Yeti Hunt's stat awards and player list (0x112A n234, n235, n239, n298). HYPOTHESIS for the meaning (the role
	// mode.all_players): the Workshop's "All Players"; the class has no field and no client code (its hash is in no code). After
	// LeSqueed's vm-casc-parser commit 76d6b88c.
	classAllPlayers = stuname.STUConfigVarGameParticipantsList
	// classMapListsMode is STUConfigVarIsGameModeSupportedByCurrentMap: whether the map lists the game mode m_gamemode as one of its own (the role
	// mode.map_lists_mode). Skirmish's graph asks it of the attack and Control modes to lay out the rooms the map was made for
	// (0xD76 pos 44 and 46). CODE, evaluator 0xCF3860: false first (0xCF388A); with the world's map header resolved (asset
	// type 0x9E, 0xCF38F1-0xCF393A) and the mode evaluated to an asset (0x90C030), true when the header's
	// m_supportedGameModes (+0x38) holds it (0xCF3960-0xCF3992) or when it is the mode 0x0230000000000045 (0xCF3998);
	// it always succeeds. After LeSqueed's vm-casc-parser commit 7d35ad25.
	classMapListsMode = stuname.STUConfigVarIsGameModeSupportedByCurrentMap
	// modeOnEveryMap is the one mode 0xCF3860 takes as supported by every map whose header resolves (0xCF3998).
	modeOnEveryMap uint64 = 0x0230000000000045
	// classAIBots is STUConfigVarGetNumAIBotEntities and classAISpawned STUConfigVarGetNumAISpawnDataEntities: integers with no
	// field (STUConfigVarIntBase, size 0x10: no team, no filter). Server-only: the client builds no record for either (expr's
	// NoRecordClasses; Swiss absence: no PC vtable, no console runtime record, no string), so it answers nothing for them. INFERRED
	// from their names and the data, by the AIFacts the match keeps: classAIBots counts the entities that carry STUAIBot
	// (component 92), the mark the client's own STUConfigVarIsEntityAIBot tests (CODE 0xCDB700, console 0x25F5720: the entity's
	// component STUAIBot), which the data puts on the AI controllers (every body's m_defaultController that has one, the hero
	// bodies' and the units' alike), never on a body; classAISpawned the units that carry the mirrored MECAISpawnData (FC5232C8:
	// m_spawnJobID, m_ownerEncounterID, m_sourceEncounterID, m_sourceFightIdx, m_sourceSpawnMakeupIdx), which only a spawn job
	// fills. A dead unit counts until its body goes: 0x0E62 n6 destroys the dead unit's body and n92 then its controller (4 s
	// after its death while the master's #14603 is at least 9, n88 -> n89, else 8 s, n7). Their only askers are 0x100B n289 and
	// n306 and 0x197B n187 and n200, StateStacks onto the synced #14603 and #14726; #14603 is read by 0x128A n57 (an encounter
	// entry whose longest is over ends while it is at most #14606, 10) and 0x0E62 n88; #14726 by no graph.
	classAIBots    = "STUConfigVarGetNumAIBotEntities"
	classAISpawned = "STUConfigVarGetNumAISpawnDataEntities"
)

// competitiveRules is the ruleset key classCompetitive reads.
const competitiveRules = 0x2548

// teamNone is the team of a class whose m_team is not set, the client's default.
const teamNone = -1

// Native answers a config var class about the world (the constants above). A class it does not know goes to the base world, and is
// written down when that has no answer either.
func (w *World) Native(cfg expr.Config, instance *runtime.Instance) expr.Value {
	class, _ := cfg["$"].(string)
	w.asked[class] = true
	if class == "STUConfigVarGetMap" && w.dir.mapGUID != 0 {
		return expr.Asset{GUID: w.dir.mapGUID}
	}
	if v, ok := driver.EntityStep(cfg, instance, w); ok { // the entity steps, through the mode's entity list
		return v
	}
	if m := w.dir.mission; m != nil {
		if host, ok := m.(interface {
			PvESpawnFact(expr.Config, *runtime.Instance) (expr.Value, bool)
		}); ok {
			if value, known := host.PvESpawnFact(cfg, instance); known {
				return value
			}
		}
		switch class {
		case driver.DifficultyPickClass:
			// a number by the mission's difficulty: Storm Rising's survival caps its family 0x4AF8 by it (0x1B54 n100: 300, 400, 500
			// at Hard, Expert, ...), as the bodies' world answers it (driver.BodyWorld)
			if id, has := m.Difficulty(); has && instance != nil {
				if k := slices.Index(difficultyIdentifiers, id); k >= 0 {
					return driver.DifficultyPick(cfg, instance, k+1)
				}
			}
		case starsClass:
			if instance != nil {
				id, _ := instance.Evaluate(cfg[stuname.M_difficulty], nil).(expr.Asset)
				list := expr.Array{}
				for _, v := range m.StarThresholds(id.GUID) {
					list = append(list, v)
				}
				return list
			}
		}
	}
	switch class {
	case difficultyClass:
		if mission := w.dir.mission; mission != nil {
			if id, known := mission.Difficulty(); known {
				return expr.Asset{GUID: id}
			}
		}
		if facts, ok := w.dir.facts.(interface{ ModeDifficulty() (uint64, bool) }); ok {
			if id, known := facts.ModeDifficulty(); known {
				return expr.Asset{GUID: id}
			}
		}
	case stuname.STUConfigVarGetPlayerResponsible:
		if facts, ok := w.dir.facts.(interface{ PlayerOf(uint32) (uint32, bool) }); ok && instance != nil {
			entity := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
			player, _ := facts.PlayerOf(entity)
			return expr.Entity{ID: player}
		}
	case classCustomGame:
		if w.dir.customGame != nil {
			return w.dir.customGame()
		}
		return nil
	case classPOTGEnd, classPOTGStart:
		if w.dir.playOfTheGame != nil {
			if start, end, ok := w.dir.playOfTheGame(); ok {
				if class == classPOTGEnd {
					return expr.F32(end)
				}
				return expr.F32(start)
			}
		}
		return nil
	case classListInner:
		list := expr.Array{}
		for _, item := range data.Lst(cfg["m_configVars"]) {
			list = append(list, instance.Evaluate(item, nil))
		}
		return list
	case classMap:
		var items []expr.MapItem
		for _, pair := range data.Lst(cfg[stuname.M_pairs]) {
			if entry := data.Obj(pair); entry != nil {
				// 0x1b78c00 reads each entry's value by its reference (vt+0x28), into a temporary that starts as Int 0 (tag 2):
				// a list value (a STUConfigVarArrayDeep step list) stays whole, and an entry with no value holds Int 0.
				var value expr.Value
				if cfg := entry["m_value"]; cfg != nil {
					value = instance.EvaluateRef(cfg, nil)
				}
				if value == nil {
					value = int(0)
				}
				items = append(items, expr.MapItem{Key: int(data.GUID(entry["m_identifier"]) & 0xFFFF), Value: value})
			}
		}
		return expr.Map{Items: items}
	case classPoolMost:
		if instance != nil {
			if v, known := w.health(class, expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)), cfg); known {
				return v
			}
		}
		return nil
	case classSettings:
		return expr.Entity{ID: w.settings}
	case classConsole, classFalse:
		return false
	case classNullResource:
		return expr.Asset{}
	case classCompetitive:
		return w.Ruleset(competitiveRules)
	case runtime.ServerClass:
		return w.playersLoaded == nil || w.playersLoaded()
	case classLeast:
		return runtime.Least(cfg, instance)
	case classElement:
		return runtime.Element(cfg, instance)
	case classPick:
		return w.pick(cfg, instance)
	case classBodies:
		list := expr.Array{} // empty and not null without a match
		if w.dir.facts != nil {
			for _, e := range w.dir.facts.PlayerBodies(expr.Truthy(instance.Evaluate(cfg[stuname.M_alwaysGetPrimaryBody], nil))) {
				list = append(list, expr.Entity{ID: e})
			}
		}
		return list
	case driver.HostileClass:
		if hostile, ok := driver.Hostile(cfg, instance, w.dir.entityFacts); ok {
			return hostile
		}
	case driver.FriendlyClass:
		if friendly, ok := driver.Friendly(cfg, instance, w.dir.entityFacts); ok {
			return friendly
		}
	case classAllPlayers:
		if w.dir.facts == nil {
			return nil
		}
		list := expr.Array{}
		for _, e := range w.dir.facts.Players() {
			list = append(list, expr.Entity{ID: e})
		}
		return list
	case classTeamPlayers:
		team := instance.Evaluate(cfg[stuname.M_teamIdx], nil)
		if w.dir.facts == nil || team == nil {
			return nil
		}
		return w.dir.facts.TeamPlayers(expr.Int(team))
	case classMapListsMode:
		if w.dir.facts == nil { // no match: the map header is not known
			return nil
		}
		mode, isAsset := instance.Evaluate(cfg["m_gameMode"], nil).(expr.Asset)
		if !isAsset || mode.GUID == 0 {
			return false // no mode asset: 0xCF3954 leaves the false written first
		}
		return mode.GUID == modeOnEveryMap || w.dir.facts.MapListsMode(mode.GUID)
	case classTeamSlots:
		if team, ok := w.team(cfg, instance); ok {
			return w.slots(team)
		}
		return nil
	case classTeamFull:
		if team, ok := w.team(cfg, instance); ok {
			return w.slots(team) <= w.dir.facts.TeamPlayers(team)
		}
		return nil
	case classAIBots, classAISpawned:
		if ai, ok := w.dir.facts.(AIFacts); ok {
			if class == classAIBots {
				return ai.AIBotEntities()
			}
			return ai.AISpawnDataEntities()
		}
	}
	v := w.BaseWorld.Native(cfg, instance)
	if v == nil {
		w.unanswered[class] = true
	}
	return v
}

// PlayerBodies implements nodes.PlayerBodiesWorld: the players' bodies.
func (w *World) PlayerBodies() []uint32 {
	if w.dir.facts == nil {
		return nil
	}
	return w.dir.facts.PlayerBodies(true)
}

// PvESpawnState implements nodes.PvESpawnWorld for a mission that runs the spawning system.
func (w *World) PvESpawnState(s *runtime.State, on bool) {
	if spawner, ok := w.dir.mission.(nodes.PvESpawnWorld); ok {
		spawner.PvESpawnState(s, on)
	}
}

// TracksFlow implements nodes.FlowWorld for a mission that measures the players' flow itself.
func (w *World) TracksFlow(s *runtime.State, on bool) bool {
	if tracker, ok := w.dir.mission.(nodes.FlowWorld); ok {
		return tracker.TracksFlow(s, on)
	}
	return false
}

// BootPlayer implements nodes.AFKWorld.
func (w *World) BootPlayer(player uint32, reason int) {
	if w.dir.afk != nil {
		w.dir.afk.BootPlayer(player, reason)
	}
}

// ResetAFKTimer implements nodes.AFKWorld.
func (w *World) ResetAFKTimer(player uint32) {
	if w.dir.afk != nil {
		w.dir.afk.ResetAFKTimer(player)
	}
}

// AFKWarn implements nodes.AFKWorld.
func (w *World) AFKWarn(player uint32, active bool, countdownSeconds float64) {
	if w.dir.afk != nil {
		w.dir.afk.AFKWarn(player, active, countdownSeconds)
	}
}

// PauseAFK implements nodes.AFKWorld.
func (w *World) PauseAFK(player uint32, key *runtime.State, paused bool) {
	if w.dir.afk != nil {
		w.dir.afk.PauseAFK(player, key, paused)
	}
}

// SetAFKSettings implements nodes.AFKWorld.
func (w *World) SetAFKSettings(key *runtime.State, settings nodes.AFKSettings, on bool) {
	if w.dir.afk != nil {
		w.dir.afk.SetAFKSettings(key, settings, on)
	}
}

// difficultyIdentifiers are the missions' difficulty identifiers, Normal to Legendary (the mode graphs' switch on #6751: Retribution's 0x100B n77).
var difficultyIdentifiers = []uint64{guidname.IdentifierDifficultyNormal, guidname.IdentifierDifficultyHard, guidname.IdentifierDifficultyExpert,
	guidname.IdentifierDifficultyLegendary}

// Mission is what a PvE mission's graphs ask of the match.
type Mission interface {
	// Difficulty is the identifier STUConfigVarGetDifficulty answers (0x100B n322 sets #6751e from it, n77 turns it into #9948e 0 to 3).
	Difficulty() (uint64, bool)
	// StarThresholds are the team scores that light its stars, lowest first.
	StarThresholds(difficulty uint64) []float64
}

const (
	// difficultyClass is STUConfigVarGetDifficulty, the mission's difficulty identifier.
	difficultyClass = stuname.STUConfigVarGetDifficulty
	// starsClass is STUConfigVarGetCurrentGameModeScoreArray {m_difficulty: the difficulty identifier}: the stars' score thresholds (0x1462 n53 into #8650e,
	// synced by n182; n45 lights star #39 while the chased score #8651 >= #8650[#39], up to the cap #8753; 0x14CD n92/n95 the
	// same on the end screen). The table is the client's (no asset of the install holds one).
	starsClass = stuname.STUConfigVarGetCurrentGameModeScoreArray
)

// Fact implements runtime.Asked: where an entity is (Facts.Position), the body it possesses (0xcedbd0: the null entity for the
// directory's own, which have no component 44, and Config.Pawn's answer for a player), its team, and the classes below. The rest is the
// base world's.
func (w *World) Fact(class string, entity uint32, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if driver.IsHealthClass(class) {
		if v, known := w.health(class, entity, cfg); known {
			return v, true
		}
		return w.BaseWorld.Fact(class, entity, cfg, instance)
	}
	switch class {
	case expr.AreaClass:
		p, isVec := cfg["point"].(expr.Vec3)
		if !isVec {
			break
		}
		if inside, known := w.insideArea(entity, p); known {
			return inside, true
		}
	case expr.FilterClass: // 0x1457 n11, 0x14DA n4: whether a player's pawn passes the filter (alive), in the asking context
		if filter := data.Obj(cfg["m_filter"]); filter != nil && instance != nil && w.dir.mission != nil {
			if pass, settled := w.PassesMasksOf(filter, instance.Comp.Entity, entity); settled {
				return pass, true
			}
		}
	case classPosition:
		if w.dir.facts != nil {
			if at, known := w.dir.facts.Position(entity); known {
				return at, true
			}
		}
		for _, p := range w.dir.points {
			if p.Entity == entity { // a marker's place (from main, modeWorld positionClass: 0xB57 n105 makes its target at 0x1D4's)
				return expr.Vec3{X: expr.F32(p.Position.X), Y: expr.F32(p.Position.Y), Z: expr.F32(p.Position.Z)}, true
			}
		}
	case classHardPoint:
		// where a hard point of an entity's model is (CODE 0xCF5440 -> 0xD19970, the class's own evaluator, as a body's world
		// answers it): Lucioball's 0F9D asks the players' bodies'; no write for an entity the host does not place
		if h, ok := w.dir.facts.(HardPointFacts); ok && h != nil && instance != nil {
			if hp, isAsset := instance.Evaluate(cfg["m_hardPoint"], nil).(expr.Asset); isAsset {
				if at, found := h.HardPoint(entity, hp.GUID); found {
					return at, true
				}
			}
		}
	case classYaw:
		if yaw, ok := w.facing(entity); ok {
			return expr.F32(yaw), true
		}
	case driver.ViewDirection: // STUConfigVarGetEntityFacingVector
		if w.dir.entityFacts != nil {
			if facts, ok := w.dir.entityFacts(entity); ok && facts.View != nil {
				return *facts.View, true
			}
		}
		fallthrough
	case classForward:
		if f, ok := w.forward(entity); ok {
			return f, true
		}
	case classLeft:
		if l, ok := w.left(entity); ok {
			return l, true
		}
	case expr.TeamClass:
		// The host's answer, for the entities outside the directory: the spawn manager needs the team of the player whose request it
		// has. The directory's own entities have no team here.
		if w.dir.team != nil {
			if team, known := w.dir.team(entity); known {
				return team, true
			}
		}
	case classController:
		// The entity that controls the entity (STUConfigVarGetPrimaryPossessorEntity): a player's body or entity gives the player's entity; an entity the
		// match does not know gives the null entity. After LeSqueed's vm-casc-parser commit 7d35ad25 (modescript/world.go,
		// modeHost.ControllerOf).
		if w.dir.facts != nil {
			if controller, known := w.dir.facts.ControllerOf(entity); known {
				return expr.Entity{ID: controller}, true
			}
			return expr.Entity{}, true
		}
	case expr.PetOwnerClass:
		// The owner an entity's pet component (72) names (STUConfigVarGetPetMaster, 0xCE2CF0 -> 0xD1BEE0): for every entity, the null
		// entity without one. The match's entities' facts give a made entity's master (driver.EntityFacts.PetMaster); the
		// directory's own entities and an entity the match does not know have no component 72.
		if w.dir.entityFacts != nil && !w.dir.has(entity) {
			if facts, known := w.dir.entityFacts(entity); known {
				return expr.Entity{ID: facts.PetMaster}, true
			}
		}
		return expr.Entity{}, true
	case stuname.STUConfigVarGetEntityHero:
		// 0xCDF220 reads the entity's hero, or asset zero for an entity without one.
		if w.dir.entityFacts != nil {
			if facts, known := w.dir.entityFacts(entity); known && facts.Hero != nil {
				return expr.Asset{GUID: *facts.Hero}, true
			}
		}
		if w.EntityValid(entity) {
			return expr.Asset{}, true
		}
	case expr.ParticipantSlotClass:
		// STUConfigVarGetEntitySlot (stock 0xCF2120): component 74's slot byte, -1 for an entity without it, as a body's world
		// answers it (driver ParticipantSlotClass); the directory's own entities have no component 74. Destroy All Dummy Bots
		// (0x2115 n3) takes each dummy bot away by its slot. Elimination's 0xD6F n1 plays 0xD70 on the mode entity.
		// It reads the player's hero (n8, n30) and slot (n18) from the controller.
		if w.dir.has(entity) {
			return -1, true
		}
		if w.dir.entityFacts != nil {
			if facts, known := w.dir.entityFacts(entity); known {
				if facts.Slot != nil {
					return *facts.Slot, true
				}
				return -1, true
			}
		}
	case expr.PossessionListClass:
		// STUConfigVarGetPrimaryAndCurrentPossessedEntities (stock 0xcf2ee0): the directory's own entities have no component 44 and list nothing; the match's
		// entities as their facts say (driver.PossessionList); an entity the match does not know: not settled
		if w.dir.has(entity) {
			return expr.Array{}, true
		}
		if w.dir.entityFacts != nil {
			if facts, known := w.dir.entityFacts(entity); known {
				return driver.PossessionList(facts), true
			}
		}
		return nil, false
	case expr.ControlledBodyClass:
		// STUConfigVarGetEntityGameModeParticipantPossessable (stock 0xcc90f0 -> 0xda6c30): a player entity's controlled body, else its pawn, as a body's world answers
		// it (driver ControlledBodyClass); the directory's own entities have no component 44: the null id. The Workshop's Damage
		// (0x1483) and Kill (0x1482) aim their ModifyHealth at it from the mode entity: unanswered, they hurt no one.
		if w.dir.has(entity) {
			return expr.Entity{}, true
		}
		if w.dir.entityFacts != nil {
			if facts, known := w.dir.entityFacts(entity); known && facts.Player && facts.Controlled != 0 {
				return expr.Entity{ID: facts.Controlled}, true
			}
		}
		if w.dir.pawn != nil {
			if pawn, known := w.dir.pawn(entity); known {
				return expr.Entity{ID: pawn}, true
			}
		}
		return nil, false
	case expr.EntityRedirectClass:
		// STUConfigVarGetCGLogicNonPlayerEntity (stock 0xce3a40): a player's entity (component 44) gives ControlledBodyClass's body; any
		// other gives its own id (expr). The Workshop's damage and healing over time (0x1D46 n10, 0x1D49 n22) aim at it.
		if w.dir.entityFacts != nil {
			if facts, known := w.dir.entityFacts(entity); known && facts.Player {
				return w.Fact(expr.ControlledBodyClass, entity, cfg, instance)
			}
		}
		return nil, false
	case expr.PawnClass:
		if w.dir.has(entity) {
			return expr.Entity{}, true
		}
		if w.dir.pawn != nil {
			if pawn, known := w.dir.pawn(entity); known {
				return expr.Entity{ID: pawn}, true
			}
		}
		return nil, false
	}
	return w.BaseWorld.Fact(class, entity, cfg, instance)
}

// team is the team a class names (m_team), teamNone when it names none; false when the match's teams are not known.
func (w *World) team(cfg expr.Config, instance *runtime.Instance) (int, bool) {
	if w.dir.facts == nil {
		return 0, false
	}
	if cfg["m_team"] == nil {
		return teamNone, true
	}
	return expr.ToInt(instance.Evaluate(cfg["m_team"], nil), teamNone), true
}

// slots is how many places a team has, 0 for a team the game does not have.
func (w *World) slots(team int) int {
	n, _ := w.dir.facts.TeamSlots(team)
	return n
}

// pick answers classPick. A number is taken from the table once for each index and kept for the run.
func (w *World) pick(cfg expr.Config, instance *runtime.Instance) expr.Value {
	index := expr.Int(instance.Evaluate(cfg["m_index"], nil)) & 0x3fff
	low := expr.Int(instance.Evaluate(cfg[stuname.M_startOfRange], nil))
	high := expr.Int(instance.Evaluate(cfg[stuname.M_endOfRange], nil))
	noise, taken := w.dir.noise[index]
	if !taken {
		if pinned, is := w.dir.picks[index]; is {
			noise = pinned
		} else {
			noise = fixedrand.Word(index)
		}
		w.dir.noise[index] = noise
		if w.dir.onPick != nil {
			w.dir.onPick(index, noise)
		}
	}
	return expr.I32(int64(fixedrand.Range(noise, int32(low), int32(high))))
}

// SendMessage gives a message to an entity: to its component in the directory, else to the host. One that neither takes is written down
// once (Runner.Sent). The client's delivery is 0x1b91d70, which tests each entry's filter.
func (w *World) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	if comp := w.dir.comps[target]; comp != nil {
		comp.SendMessage(message, params, sender)
		return
	}
	if w.dir.deliver != nil && w.dir.deliver(target, message, params, sender) {
		return
	}
	line := fmt.Sprintf("%X to %08X", message, target)
	if !w.dir.seen[line] {
		w.dir.seen[line] = true
		w.dir.messages = append(w.dir.messages, line)
	}
}

// EntityVar is a variable of another entity: its entity variable, else an instance variable of one of its graphs (a route waypoint's
// door tag 0x3121 is one,
// from the waypoint's graph 0x121E; the hosted objects are read the same way, mapobjs.Set.EntityVar); null for a variable it has
// not set and for an entity that is not there. The settings entity's are no exception: the client's member (0x1B80C30) has no
// ruleset step, the graphs say so (valueOr(settings().id(9541), True), the schema's own value as the default; 0CBA n55 tests
// #6751 == 0), and GetGameRulesetValue asks the ruleset itself on a null (0xccfac0). The rules the mode record, card or custom
// game set are variables from the start (Runner's seed of mode.Values).
func (w *World) EntityVar(entity uint32, id int) expr.Value {
	comp := w.dir.comps[entity]
	if comp == nil {
		if ev, kept := w.dir.facts.(EntityVars); kept {
			if v, has := ev.EntityVarOf(entity, id); has {
				return v
			}
		}
		if w.dir.hosted != nil {
			return w.dir.hosted.Var(entity, id)
		}
		return nil
	}
	if v := comp.EntityVar(id, false); v != nil && v.Value() != nil {
		return v.Value()
	}
	if entity != w.settings {
		for _, inst := range comp.Instances() {
			if v := inst.FindVar(expr.InstanceScope, id, false); v != nil && v.Value() != nil {
				return v.Value()
			}
		}
	}
	return nil
}

// EntityVars is a Facts that keeps variables of entities outside the directory for the mode entity's graphs: the Workshop's
// player variables (0xFF7F + i of a player's entity), which the action graphs running on the settings entity read and write
// (Set Player Variable, STUStatescriptActionCGLogicSetVar on another entity).
type EntityVars interface {
	EntityVarOf(entity uint32, id int) (expr.Value, bool)
	WriteEntityVar(entity uint32, id int, value expr.Value) bool
}

// WriteEntityVar writes a variable of an entity outside the directory through the Facts that keeps it (EntityVars,
// nodes.EntityVarWriter); false when none does.
func (w *World) WriteEntityVar(entity uint32, id int, value expr.Value) bool {
	if _, own := w.dir.comps[entity]; own {
		return false
	}
	ev, kept := w.dir.facts.(EntityVars)
	return kept && ev.WriteEntityVar(entity, id, value)
}

// PollsEntityVars makes a state of the mode's graphs that reads another entity's variable (a point's contest, a payload's
// progress) read it again every update (runtime.InstanceContext.Member): nothing tells the graph that the variable changed, as
// the variable is another component's. The point's attackers-on-it flag reached the overtime logic only so. After LeSqueed's
// vm-casc-parser commit 7d35ad25 (modescript/world.go modeWorld.PollsEntityVars).
func (w *World) PollsEntityVars() bool { return true }

// EntityValid reports whether an entity of the directory, a map point that stands, one the host runs or a player's entity or
// body that is in the match (Facts.ControllerOf) is the one given. Deathmatch's per-player script 0x104B keeps its player in the
// mode's list only while STUConfigVarGetEntityExists holds for it (its idle state n2 sends 0x873 on true and 0x872 on false): with the players
// unknown here none joined the list, and the ranking 0x105D n12 and the leader 0x105D n0 had nobody. HYPOTHESIS (the client
// resolves a player's entity as any other: the handle stands while the player is in the game); refuted by a recording whose
// mode lists no player.
func (w *World) EntityValid(entity uint32) bool {
	if w.dir.has(entity) || w.dir.isPoint(entity) || w.dir.hosted != nil && w.dir.hosted.Hosts(entity) {
		return true
	}
	if w.dir.facts != nil {
		if _, known := w.dir.facts.ControllerOf(entity); known {
			return true
		}
	}
	// any other entity the match has facts of (a made unit, a bot, a map object it knows): the client's lookup (vt+0x168)
	// finds every entity of the world, so GetEntityScale, IsMatchingAIGameplayType and FindOutlierEntity hold it here as a
	// body's world does (driver.BodyWorld.EntityValid)
	if w.dir.entityFacts != nil {
		_, known := w.dir.factTags(entity)
		return known
	}
	return false
}

// factTags are entityFacts' Tags and second answer: entityTags when the host gives it.
func (d *directory) factTags(entity uint32) ([]uint64, bool) {
	if d.entityTags != nil {
		return d.entityTags(entity)
	}
	facts, known := d.entityFacts(entity)
	return facts.Tags, known
}

// EntitySetVersion lets GetEntityExists readers observe the next directory or player roster change.
func (w *World) EntitySetVersion() uint64 { return w.dir.setVersion }

// DefinitionOf gives the definition of a map point or an entity known to the host.
func (w *World) DefinitionOf(entity uint32) (uint64, bool) {
	if w.dir.gone[entity] {
		return 0, false
	}
	if i, ok := w.dir.pointOf[entity]; ok {
		if definition := w.dir.points[i].Definition; definition != 0 {
			return definition, true
		}
	}
	if d, ok := w.dir.facts.(DefinitionFacts); ok {
		return d.DefinitionOf(entity)
	}
	return 0, false
}

var _ runtime.Defined = (*World)(nil)

// isPoint reports whether an entity is a point of the map that was not destroyed.
func (d *directory) isPoint(entity uint32) bool {
	return !d.gone[entity] && slices.ContainsFunc(d.points, func(p Point) bool { return p.Entity == entity })
}

// RaiseSignal implements nodes.Signals: a state holds a message up for an entity, or for the world. Each sending state is a source of
// its own, as the client's 0xd4c3e0 adds one for each (the world's under the invalid id), and the signal is up while one is
// left; which of them an entity listens to is its component's choice (Component.HoldMessage). The host is told after the directory.
func (w *World) RaiseSignal(target uint32, d runtime.Delivery) {
	if target != nodes.WorldTarget {
		w.signalTo(target, nodes.SignalUp, d)
		return
	}
	w.dir.keep(d)
	for _, comp := range w.dir.comps {
		comp.HoldMessage(d)
	}
	if w.dir.signal != nil {
		w.dir.signal(nodes.WorldTarget, nodes.SignalUp, d)
	}
}

// RefreshSignal implements nodes.Signals: a source that is up takes new parameters; one that is not is left alone.
func (w *World) RefreshSignal(target uint32, d runtime.Delivery) {
	if target != nodes.WorldTarget {
		w.signalTo(target, nodes.SignalRefresh, d)
		return
	}
	if !w.dir.kept(d) {
		return
	}
	w.dir.keep(d)
	for _, comp := range w.dir.comps {
		comp.RefreshHeld(d)
	}
	if w.dir.signal != nil {
		w.dir.signal(nodes.WorldTarget, nodes.SignalRefresh, d)
	}
}

// LowerSignal implements nodes.Signals: a state's source goes; the signal stays up while another state's is left.
func (w *World) LowerSignal(target uint32, d runtime.Delivery) {
	if target != nodes.WorldTarget {
		w.signalTo(target, nodes.SignalDown, d)
		return
	}
	if !w.dir.kept(d) {
		return
	}
	left := slices.DeleteFunc(w.dir.held[d.Message], func(s runtime.Delivery) bool { return s.From == d.From })
	if len(left) > 0 {
		w.dir.held[d.Message] = left
	} else {
		delete(w.dir.held, d.Message)
	}
	for _, comp := range w.dir.comps {
		comp.DropFrom(d.Message, d.From)
	}
	if w.dir.signal != nil {
		w.dir.signal(nodes.WorldTarget, nodes.SignalDown, d)
	}
}

// keep notes a source of a world signal, in the place of the one the same state already has.
func (d *directory) keep(s runtime.Delivery) {
	sources := d.held[s.Message]
	if i := slices.IndexFunc(sources, func(k runtime.Delivery) bool { return k.From == s.From }); i >= 0 {
		sources[i] = s
		return
	}
	d.held[s.Message] = append(sources, s)
}

// kept reports whether the state behind a source holds its message for the world now.
func (d *directory) kept(s runtime.Delivery) bool {
	return slices.ContainsFunc(d.held[s.Message], func(k runtime.Delivery) bool { return k.From == s.From })
}

// signalTo gives a change of a signal to one entity: to its component, else to the host. Two states can hold one message on one entity
// (0xF4A pos 326 and pos 327 both order a door with 0x702) and count as two sources.
func (w *World) signalTo(target uint32, change nodes.SignalChange, d runtime.Delivery) {
	if comp := w.dir.comps[target]; comp != nil {
		nodes.TakeSignal(comp, change, d)
		return
	}
	if w.dir.signal != nil {
		w.dir.signal(target, change, d)
	}
}

// sent is a copy of the undelivered messages' lines.
func (w *World) sent() []string { return slices.Clone(w.dir.messages) }

// TaggedEntities implements nodes.TaggedWorld: the map's points whose tags of now pass the filter, in the order of the map's chunk.
func (w *World) TaggedEntities(f nodes.TagFilter) []uint32 {
	var out []uint32
	for _, p := range w.dir.points {
		if tags, known := w.dir.tagsOf(p.Entity); known && f.Passes(tags) {
			out = append(out, p.Entity)
		}
	}
	return out
}

// ListEntities implements nodes.EntityLister, in entity order; false in a run whose host lists no entities. With tags, it takes the
// tagged points and objects (nodes.TaggedBy) and the host's entities that carry them; without, the host's entities alone, since the client
// lists the holders of component 0x19 and a placed object is taken to have none (HYPOTHESIS; refuted by a recording in which a filter
// alone lists one). The filter (driver.FilterTest) then takes out only the entities it settles against.
func (w *World) ListEntities(inst *runtime.Instance, tags nodes.TagFilter, hasTags bool, filter data.Object) ([]uint32, bool) {
	d := w.dir
	if d.entities == nil || d.entityFacts == nil {
		return nil, false
	}
	return ListEntities(w, d.entities, d.entityFacts, inst, tags, hasTags, filter), true
}

// filterTags are the tags a filter's tag lists (STUConfigVarFilter m_requireTargetTags ...) test an entity by: its own (the facts'), and the ones
// the graphs gave it (STUStatescriptActionAddTargetTags, ApplyTargetTags), which the directory holds. Uprising's final yard 0xE05 n7
// counts the OR14s by the tag 0x373 its waves give them (0xD1C n56): with the facts' tags alone it counted none and the yard never
// ended.
func filterTags(dir runtime.Directory, entityFacts func(uint32) (driver.EntityFacts, bool), entity uint32) ([]uint64, bool) {
	facts, known := entityFacts(entity)
	tags := facts.Tags
	given, ok := dir.TagsOf(entity)
	if !ok {
		return tags, known
	}
	for tag, on := range given {
		if on && !slices.Contains(tags, tag) {
			tags = append(slices.Clip(tags), tag)
		}
	}
	return tags, true
}

// ListEntities is the one-shot search over a directory of tags and the entities of the match, for an instance of any world.
func ListEntities(dir runtime.Directory, entities func() []uint32, entityFacts func(uint32) (driver.EntityFacts, bool), inst *runtime.Instance,
	tags nodes.TagFilter, hasTags bool, filter data.Object) []uint32 {
	var found []uint32
	if hasTags {
		found = nodes.TaggedBy(dir, tags)
		for _, entity := range entities() {
			if facts, known := entityFacts(entity); known && tags.Passes(facts.Tags) && !slices.Contains(found, entity) {
				found = append(found, entity)
			}
		}
	} else {
		found = slices.Clone(entities())
	}
	slices.Sort(found)
	found = slices.Compact(found)
	if filter == nil {
		return found
	}
	test := driver.Entities{
		Asker: inst.Comp.Entity,
		Word: func(entity uint32) (uint64, bool) {
			facts, known := entityFacts(entity)
			return facts.Word, known
		},
		Facts: entityFacts,
	}.Test(inst)
	test.Tags = func(entity uint32) ([]uint64, bool) { return filterTags(dir, entityFacts, entity) }
	return slices.DeleteFunc(found, func(entity uint32) bool {
		pass, _ := test.Run(filter, entity)
		return !pass
	})
}

// ListControlled implements driver.ControlLister for the mode's entity steps (ListControlledIn); false as ListEntities.
func (w *World) ListControlled(inst *runtime.Instance, filter data.Object) ([]driver.Controlled, bool) {
	d := w.dir
	if d.entities == nil || d.entityFacts == nil {
		return nil, false
	}
	return ListControlledIn(d.entities, d.entityFacts, inst, filter), true
}

// EntityFacts implements driver.PossessionFacts for the mode's entity steps (driver.StepCursor); false without the host's facts.
func (w *World) EntityFacts(entity uint32) (driver.EntityFacts, bool) {
	if w.dir.entityFacts == nil {
		return driver.EntityFacts{}, false
	}
	return w.dir.entityFacts(entity)
}

// ListControlledIn is the entity steps' walk (driver.ControlLister) over the entities of the match: each one whose facts carry
// component 44 (Player) with a controlled body, the body asked of the filter as ListEntities asks it, in entity order.
func ListControlledIn(entities func() []uint32, entityFacts func(uint32) (driver.EntityFacts, bool), inst *runtime.Instance,
	filter data.Object) []driver.Controlled {
	ids := slices.Clone(entities())
	slices.Sort(ids)
	ids = slices.Compact(ids)
	var test *driver.FilterTest
	if filter != nil {
		t := driver.Entities{
			Asker: inst.Comp.Entity,
			Word: func(entity uint32) (uint64, bool) {
				facts, known := entityFacts(entity)
				return facts.Word, known
			},
			Facts: entityFacts,
		}.Test(inst)
		test = &t
	}
	var out []driver.Controlled
	for _, id := range ids {
		facts, known := entityFacts(id)
		if !known || !facts.Player || facts.Controlled == 0 {
			continue
		}
		if test != nil {
			if pass, _ := test.Run(filter, facts.Controlled); !pass {
				continue
			}
		}
		out = append(out, driver.Controlled{Player: id, Body: facts.Controlled})
	}
	return out
}

// PlaceOf implements nodes.PointWorld, for the scorers that measure from an entity: a point of the map, an entity the match places, or
// the body of a player's entity.
func (w *World) PlaceOf(entity uint32) (expr.Vec3, bool) {
	for _, p := range w.dir.points {
		if p.Entity == entity {
			return p.Position, true
		}
	}
	if w.dir.facts == nil {
		return expr.Vec3{}, false
	}
	if at, known := w.dir.facts.Position(entity); known {
		return at, true
	}
	if w.dir.entityFacts != nil {
		if facts, known := w.dir.entityFacts(entity); known && facts.Pawn != 0 {
			return w.dir.facts.Position(facts.Pawn)
		}
	}
	return expr.Vec3{}, false
}

// Clear implements nodes.SightWorld through the host (Config.Clear).
func (w *World) Clear(from, to expr.Vec3) (clear, known bool) {
	if w.dir.clear == nil {
		return false, false
	}
	return w.dir.clear(from, to), true
}

// StandAt implements nodes.GroundWorld through the host (Config.Ground); false when the host knows no floor.
func (w *World) StandAt(at expr.Vec3) (expr.Vec3, bool) {
	if w.dir.ground == nil {
		return expr.Vec3{}, false
	}
	return w.dir.ground(at)
}

// EveryCardOn implements nodes.FlowCardsWorld (Config.EveryCard).
func (w *World) EveryCardOn() bool { return w.dir.everyCard }

// Walks reports whether the host gave the world its navigation (Config.Walkable): without it a point finder that looks about a
// place samples the ground (Config.Ground).
func (w *World) Walks() bool { return w.dir.walkable != nil }

// WalkableAround implements nodes.WalkWorld through the host's navigation (Config.Walkable); a run without one finds no points.
func (w *World) WalkableAround(center expr.Vec3, travel float64) ([]nodes.WalkPoint, bool) {
	if w.dir.walkable == nil {
		return nil, true
	}
	return w.dir.walkable(center, travel)
}

// tactical are the map's tactical volumes through the host (Config.Volumes); none without it.
func (w *World) tactical() driver.Volumes {
	if w.dir.volumes == nil {
		return driver.Volumes{}
	}
	return w.dir.volumes()
}

// TacticalVolumeID implements nodes.TacticalWorld on the map's tactical volumes.
func (w *World) TacticalVolumeID(at expr.Vec3) (int, bool) { return w.tactical().TacticalVolumeID(at) }

// VolumeVisibility implements nodes.VolumeWorld on the map's tactical volumes.
func (w *World) VolumeVisibility(from, to int) (float64, bool) {
	return w.tactical().VolumeVisibility(from, to)
}

// MainIslandVolume implements nodes.VolumeWorld on the map's tactical volumes.
func (w *World) MainIslandVolume(id int) bool { return w.tactical().MainIslandVolume(id) }

// HasVolumes implements nodes.VolumeWorld: whether the host gave the map's volumes with their visibility.
func (w *World) HasVolumes() bool { return w.tactical().HasVolumes() }

// insideArea is STUConfigVarIsPointInArea for an entity of the map's points: whether the point is in one of the boxes of its
// area; not known for an entity the map places with no area (a plain point) or that is no map point. CODE: the evaluator
// (0xCE7D20) reads the point (0xCE7D89), resolves each entity of its list (0xCE7DEE) and asks it (0xCE7E01 -> 0xDB4E40, a tail
// jump at 0xDB4E61 to 0x1ACDC50), which walks the entity's shape collection and answers true for the first shape whose test
// (its vtable +8, 0x1ACDC8E) is above zero: any shape of the area, whatever the entity.
func (w *World) insideArea(entity uint32, at expr.Vec3) (inside, known bool) {
	for _, p := range w.dir.points {
		if p.Entity == entity && len(p.Area) > 0 {
			return graph.ContainedIn(p.Area, [3]float64{at.X, at.Y, at.Z}), true
		}
	}
	return false, false
}

// InTaggedVolume implements nodes.HintWorld: whether a point is inside a volume of the map with the tag.
func (w *World) InTaggedVolume(tag uint64, at expr.Vec3) (inside, known bool) {
	for _, p := range w.dir.points {
		if len(p.Area) == 0 || !slices.Contains(p.Tags, tag) {
			continue
		}
		known = true
		if graph.ContainedIn(p.Area, [3]float64{at.X, at.Y, at.Z}) {
			return true, true
		}
	}
	return false, known
}

// Position is where an entity is: a point of the map, else what the match places.
func (w *World) Position(entity uint32) expr.Vec3 {
	for _, p := range w.dir.points {
		if p.Entity == entity {
			return p.Position
		}
	}
	// an entity the match places (a player's body at its feet, a made entity, a map object): the client's context position
	// (vt+0xF0) is the held entity's place, as GetEntityPosition answers it (Fact, classPosition)
	if w.dir.facts != nil {
		if at, ok := w.dir.facts.Position(entity); ok {
			return at
		}
	}
	return w.BaseWorld.Position(entity)
}

// Hosted is the map's entities that the host makes, moves, collides with and runs, in place of the directory.
type Hosted interface {
	// Hosts reports whether the host runs the entity and it is not gone.
	Hosts(entity uint32) bool
	// Var is a variable of one: its entity variable, else an instance variable of its graphs; nil when it has none.
	Var(entity uint32, id int) expr.Value
	// Entities are the ones that stand, in entity order.
	Entities() []uint32
}

// tagsOf are the tags an entity has now, the ones the map gives it (Config.Points) and the ones the graphs gave it;
// false for an entity that has neither or was destroyed. The list may be the point's own: it is read, not changed.
func (d *directory) tagsOf(entity uint32) ([]uint64, bool) { return d.tagsInto(entity, nil) }

// tagsInto is tagsOf with a list it has to make (the graphs gave tags) built in *scratch, which keeps it for the next call; nil
// scratch: a list of its own.
func (d *directory) tagsInto(entity uint32, scratch *[]uint64) ([]uint64, bool) {
	if d.gone[entity] {
		return nil, false
	}
	var tags []uint64
	known := false
	if d.pointOf == nil { // a directory made without Run's index (tests)
		for _, p := range d.points {
			if p.Entity == entity {
				tags, known = p.Tags, true
				break
			}
		}
	} else if i, ok := d.pointOf[entity]; ok {
		tags, known = d.points[i].Tags, true
	}
	own := false // tags is a list of its own, after the first tag the graphs gave: the point's list is never written
	for tag, n := range d.tags[entity] {
		if n > 0 && !slices.Contains(tags, tag) {
			if !own {
				if scratch == nil {
					tags = slices.Clip(tags)
				} else {
					tags = append((*scratch)[:0], tags...)
				}
				own = true
			}
			tags, known = append(tags, tag), true
		}
	}
	if own && scratch != nil {
		*scratch = tags
	}
	return tags, known
}

// carries is tagsOf asked of one tag, with no list made: whether the tag is among them, and tagsOf's known.
func (d *directory) carries(entity uint32, tag uint64) (has, known bool) {
	if d.gone[entity] {
		return false, false
	}
	if d.pointOf == nil { // a directory made without Run's index (tests)
		for _, p := range d.points {
			if p.Entity == entity {
				has, known = slices.Contains(p.Tags, tag), true
				break
			}
		}
	} else if i, ok := d.pointOf[entity]; ok {
		has, known = slices.Contains(d.points[i].Tags, tag), true
	}
	given := d.tags[entity]
	if given[tag] > 0 {
		return true, true
	}
	if !known {
		for _, n := range given {
			if n > 0 {
				return has, true
			}
		}
	}
	return has, known
}

// Tagged implements runtime.Directory: the entities that carry the tag now, in entity order.
func (w *World) Tagged(tag uint64) []uint32 {
	out := w.appendTagged(nil, tag)
	slices.Sort(out)
	return slices.Compact(out) // a host may list an entity twice
}

// appendTagged is Tagged at the end of out, in no order and with an entity the host lists twice twice.
func (w *World) appendTagged(out []uint32, tag uint64) []uint32 {
	out = append(out, w.dir.keptTagged(tag)...)
	if w.dir.entities != nil && w.dir.entityFacts != nil {
		// the host's bodies, bots and made entities by the tags their filters read (TagsOf): the tutorial's master 0xB41 n0
		// plays its player graph 0xB40 on the bodies tagged 0x109 once the body's 0x91B sent 0x1DB (main's bodiesTagged)
		for _, entity := range w.dir.entities() {
			if !w.dir.taggedAsked[entity] && w.hasTag(entity, tag) {
				out = append(out, entity)
			}
		}
	}
	return out
}

// keptTagged is the points and the entities the graphs tagged that carry the tag now.
func (d *directory) keptTagged(tag uint64) []uint32 {
	if d.taggedAsked == nil {
		d.taggedKept, d.taggedAsked = map[uint64][]uint32{}, make(map[uint32]bool, len(d.points)+len(d.tags))
		for _, p := range d.points {
			d.taggedAsked[p.Entity] = true
		}
		for entity := range d.tags {
			d.taggedAsked[entity] = true
		}
	}
	found, kept := d.taggedKept[tag]
	if kept {
		return found
	}
	for entity := range d.taggedAsked {
		if has, _ := d.carries(entity, tag); has {
			found = append(found, entity)
		}
	}
	d.taggedKept[tag] = found
	return found
}

// dropKeptTags forgets what keptTagged keeps: a graph changed a tag or destroyed an entity.
func (d *directory) dropKeptTags() {
	d.taggedKept, d.taggedAsked, d.tagLists = nil, nil, nil
}

// TagsOf implements runtime.Directory.
func (w *World) TagsOf(entity uint32) (map[uint64]bool, bool) {
	tags, ok := w.TagsRead(entity)
	if !ok {
		return nil, false
	}
	out := make(map[uint64]bool, len(tags))
	for _, tag := range tags {
		out[tag] = true
	}
	return out, true
}

// TaggedBy is runtime.TaggedBy of the world step by step, with each entity's tags read as a list (TagsRead): the mode reads its tag
// specs every tick (nodes.TaggedBy), and TagsOf makes a map for each entity.
func (w *World) TaggedBy(anyOf, allOf, noneOf []uint64) []uint32 {
	var room [32]uint32
	order := room[:0] // each candidate once, in entity order: the answer is sorted, and each entity is kept or not on its own
	for _, tag := range anyOf {
		order = w.appendTagged(order, tag)
	}
	if len(anyOf) == 0 && len(allOf) > 0 {
		order = w.appendTagged(order, allOf[0])
	}
	slices.Sort(order)
	order = slices.Compact(order)
	kept := order[:0]
	var scratch []uint64
	for _, e := range order {
		tags, known := w.TagsReadInto(e, &scratch)
		if !known {
			continue
		}
		keep := true
		for _, tag := range allOf {
			keep = keep && slices.Contains(tags, tag)
		}
		for _, tag := range noneOf {
			keep = keep && !slices.Contains(tags, tag)
		}
		if keep {
			kept = append(kept, e)
		}
	}
	return append([]uint32(nil), kept...)
}

// hasTag reports whether TagsOf of the entity holds the tag, with no map or list made.
func (w *World) hasTag(entity uint32, tag uint64) bool {
	has, ok := w.dir.carries(entity, tag)
	if !ok && w.dir.entityFacts != nil {
		if tags, found := w.dir.factTags(entity); found {
			return slices.Contains(tags, tag)
		}
	}
	return has
}

// TagList is TagsOf as the entity's tags sorted, each once, with no map made: the form a per-tick caller (the map entities a
// TrackTargets state lists every tick) wants.
func (w *World) TagList(entity uint32) ([]uint64, bool) {
	if tags, kept := w.dir.tagLists[entity]; kept {
		return tags, true
	}
	tags, held := w.dir.tagsInto(entity, nil)
	ok := held
	if !ok && w.dir.entityFacts != nil { // TagsReadInto's reading of the host's entities, which changes with no word to the directory
		tags, ok = w.dir.factTags(entity)
	}
	if !ok {
		return nil, false
	}
	tags = slices.Clone(tags) // sorted below: the list it reads is shared
	slices.Sort(tags)
	tags = slices.Clip(slices.Compact(tags))
	if held { // what tagsInto reads changes only where dropKeptTags is called
		if w.dir.tagLists == nil {
			w.dir.tagLists = map[uint32][]uint64{}
		}
		w.dir.tagLists[entity] = tags
	}
	return tags, true
}

// TagsRead is TagsOf as a list to read and not to change, in no order and with no map or copy made where the entity's list is
// at hand: the form a filter that tests every candidate wants (nodes.passing).
func (w *World) TagsRead(entity uint32) ([]uint64, bool) { return w.TagsReadInto(entity, nil) }

// TagsReadInto is TagsRead with a list it has to make built in *scratch (tagsInto): valid until the next call with the same scratch.
func (w *World) TagsReadInto(entity uint32, scratch *[]uint64) ([]uint64, bool) {
	tags, ok := w.dir.tagsInto(entity, scratch)
	if !ok && w.dir.entityFacts != nil {
		// a body, a bot or a made entity of the match: its tags as the bodies' filters read them, the ones their graphs hold
		// on it among them (match.filterFacts), after LeSqueed's vm-casc-parser commit 4976153d (match modeHost.TagsOf)
		var found []uint64
		if found, ok = w.dir.factTags(entity); ok {
			tags = found
		}
	}
	return tags, ok
}

// AddTags and RemoveTags implement runtime.Tagger: an ApplyTargetTags state gives an entity tags for the time it is on. A tag stays
// while another state still gives it.
func (w *World) AddTags(entity uint32, tags []uint64) {
	if w.dir.hostsTags(entity) {
		w.dir.hostTags.AddTags(entity, tags)
		return
	}
	w.dir.addTags(entity, tags)
}

func (w *World) RemoveTags(entity uint32, tags []uint64) {
	if w.dir.hostsTags(entity) {
		w.dir.hostTags.RemoveTags(entity, tags)
		return
	}
	w.dir.removeTags(entity, tags)
}

// hostsTags reports whether the host holds the tags of an entity: one of its own, whose filters read them (Config.HostTags).
func (d *directory) hostsTags(entity uint32) bool {
	return d.hostTags != nil && d.entities != nil && slices.Contains(d.entities(), entity)
}

// addTags counts tags up for an entity, removeTags down.
func (d *directory) addTags(entity uint32, tags []uint64) {
	given := d.tags[entity]
	if given == nil {
		given = map[uint64]int{}
		d.tags[entity] = given
	}
	for _, tag := range tags {
		given[tag]++
	}
	d.dropKeptTags()
}

func (d *directory) removeTags(entity uint32, tags []uint64) {
	d.dropKeptTags()
	given := d.tags[entity]
	for _, tag := range tags {
		if given[tag] > 0 {
			given[tag]--
		}
	}
}

// WithFlags and FlagsOf implement runtime.FlagDirectory from what the match knows (Facts).
func (w *World) WithFlags(mask uint32) []uint32 {
	if w.dir.facts == nil {
		return nil
	}
	return w.dir.facts.WithFlags(mask)
}

func (w *World) FlagsOf(entity uint32) uint32 {
	if w.dir.facts == nil {
		return 0
	}
	return w.dir.facts.FlagsOf(entity)
}

// Broadcast implements nodes.Broadcaster: a message for every entity, the directory's in the order they were added and then the ones the
// host runs. The sender hears it too. 0xCBB n70 launches the announcer, 0x3F2, on the mode entity, and its time calls are broadcasts of
// the mode graph on that same entity and nothing else (0xF4A nodes 102 to 106, 220 to 224, 228 and 229). A graph that must not hear
// itself says so with an entry filter: 0xCBB n124 passes 0x11E3 on only when the sender is not the owner, a filter it would not
// need if a sender were skipped.
func (w *World) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	for _, entity := range w.dir.order {
		if comp := w.dir.comps[entity]; comp != nil {
			comp.SendMessage(message, params, sender)
		}
	}
	if w.dir.hosted == nil || w.dir.deliver == nil {
		return
	}
	for _, entity := range w.dir.hosted.Entities() {
		w.dir.deliver(entity, message, params, sender)
	}
}

// Speak implements nodes.Speaker: the line that a VoiceLine state or a Criteria action asks for, of the mode's graphs (the announcer
// 0x3F2) or of a map object's, goes to Config.Speak.
func (w *World) Speak(s nodes.Speech) { w.SpeakFor(s) }

// SpeakFor implements nodes.TimedSpeaker: the host's answer, the line's length in seconds and whether one was said; none
// without a host.
func (w *World) SpeakFor(s nodes.Speech) (float64, bool) {
	if w.dir.speak == nil {
		return 0, false
	}
	return w.dir.speak(s)
}

// DestroyEntity implements nodes.EntityDestroyer: an entity of the map goes for good. It runs no more, hears nothing, and no tag finds
// it. Both deathmatch modes begin by destroying every entity with the tag 0x442, those of the spawn rooms (0xF60 n112 and n113, 0xF73
// n85 and n84). The settings entity stays whatever asks.
func (w *World) DestroyEntity(owner, entity uint32) {
	if entity == w.settings || w.dir.gone[entity] {
		return
	}
	w.dir.gone[entity] = true
	w.dir.setVersion++
	w.dir.dropKeptTags()
	delete(w.dir.comps, entity)
	if w.dir.destroy != nil {
		w.dir.destroy(entity)
	}
}

// GameOver, RoundOver, MatchRecord and SequenceOver implement nodes.MatchEnder through the host (Config.End).
func (w *World) GameOver(winner int) {
	if w.dir.end != nil {
		w.dir.end.GameOver(winner)
	}
}

func (w *World) RoundOver(winner int, flags [2]bool) {
	if w.dir.end != nil {
		w.dir.end.RoundOver(winner, flags)
	}
}

func (w *World) MatchRecord(fields map[string]expr.Value) {
	if w.dir.end != nil {
		w.dir.end.MatchRecord(fields)
	}
}

// RecordMatchStandings forwards the mode's final player order to the match.
func (w *World) RecordMatchStandings(controllers []uint32) {
	if recorder, ok := w.dir.end.(nodes.MatchStandingsRecorder); ok {
		recorder.RecordMatchStandings(controllers)
	}
}

func (w *World) SequenceOver() {
	if w.dir.end != nil {
		w.dir.end.SequenceOver()
	}
}

// MakeEntity implements nodes.EntityMaker through the host (Config.Maker): the entities the mode graphs' creating nodes ask for
// (0xB55 n5 makes the tutorial's guide 0x350B at the marker tagged 0x16D); false where the host makes none.
func (w *World) MakeEntity(m nodes.Making) (uint32, bool) {
	if w.dir.maker == nil {
		return 0, false
	}
	if m.HasTurn {
		// the mode's CreateEntity turns in degrees (from main, nodes.Making.Yaw): 0xB55 n57 gives its guide its marker's
		// STUConfigVarGetEntityYaw, so that she faces as the marker does
		a := m.Turn * math.Pi / 180
		m.Facing, m.HasFacing = expr.Vec3{X: math.Sin(a), Z: math.Cos(a)}, true
	}
	return w.dir.maker.MakeEntity(m)
}

// ReleaseEntity implements nodes.EntityMaker: the state that kept an entity the host made ended.
func (w *World) ReleaseEntity(maker, entity uint32) {
	if w.dir.maker != nil {
		w.dir.maker.ReleaseEntity(maker, entity)
	}
}

// Order implements nodes.OrderWorld: the run's engine orders go to the host (Config.Orders).
func (w *World) Order(o nodes.Order) bool {
	if w.dir.orders == nil {
		return false
	}
	w.dir.orders(o)
	return true
}

// The Play of the Game's server-only evaluators, read by its choosing graph 0xD94 (n3 into 0x1FFF, n5 into 0x1FFD; the C++ server's docs/
// kill-cam-and-highlights.md 6.2): no client class (missing_types.csv: config-var, 0 client uses), siblings of the On Fire score
// STUConfigVarGetScoreStat under STUConfigVarNumeric. HYPOTHESIS for the meaning (the play's end and start in match seconds): 0xD94's own arithmetic
// (start - 6, at least 10 s before the end, a 12 s replay from there) is what makes a window of them.
const (
	classCustomGame = "STUConfigVarIsCustomGame" // STUConfigVarIsCustomGame
	classPOTGEnd    = stuname.STUConfigVarGetServerTime
	classPOTGStart  = stuname.STUConfigVarPlayOfTheGameTime
)

// MakeReplay implements nodes.ReplayWorld: the end of the match's make replay (0xD94 n8) is the host's (Config.MakeReplay).
func (w *World) MakeReplay(o nodes.Order) (int, bool) {
	if w.dir.makeReplay == nil {
		return 0, false
	}
	return w.dir.makeReplay(o)
}

// SetTeamIndex implements nodes.TeamIndexWorld: the team indices of the run's graphs go to the host (Config.TeamIndex).
func (w *World) SetTeamIndex(entity uint32, team int) bool {
	return w.dir.teamIndex != nil && w.dir.teamIndex(entity, team)
}

// AddStatEvent implements nodes.StatEventAdder: the stat events of the run's graphs (a capture point's time on it) go to the
// host, which counts them for the player the entity is.
func (w *World) AddStatEvent(entity uint32, event int, amount float64) bool {
	return w.dir.statEvent != nil && w.dir.statEvent(entity, event, amount)
}

// TrackStat implements nodes.StatTracker: the stats a mode graph tracks (0x100B n239 0x61E on a won Story mission, Junkenstein's
// 0xC8C n122 0x450) go to the host, which adds them to the player the entity is, as a body's and the controller's TrackStat do.
func (w *World) TrackStat(entity uint32, stat uint64, amount float64) bool {
	return w.dir.stat != nil && w.dir.stat(entity, stat, amount, false)
}

func (w *World) TrackSecondaryStat(entity uint32, stat uint64, amount float64) bool {
	return w.dir.stat != nil && w.dir.stat(entity, stat, amount, true)
}

// OverrideGraphs implements nodes.GraphOverrideWorld: a graph table of the run's graphs goes to the host, which makes its bodies
// with it.
func (w *World) OverrideGraphs(key *runtime.State, o nodes.GraphOverride, on bool) {
	if w.dir.overrideGraphs != nil {
		w.dir.overrideGraphs(key, o, on)
	}
}

// LaunchOn implements nodes.Launcher: an entity of the directory runs on its own component, any other on the one the host
// runs for it (Config.Launch), nil for none.
func (w *World) LaunchOn(entity uint32) *runtime.Component {
	if c := w.dir.comps[entity]; c != nil {
		return c
	}
	if w.dir.launch != nil {
		return w.dir.launch(entity)
	}
	return nil
}

// AuraOn implements nodes.AuraWorld.
func (w *World) AuraOn(entity uint32) *runtime.Component {
	if w.dir.auraOn == nil {
		return nil
	}
	return w.dir.auraOn(entity)
}

// SearchTargets implements nodes.TargetSearcher through the host (Config.Search): a step graph of the tutorial waits for the
// player in a highlighted area (0xB5E's TrackTargets); false when the host searches none.
func (w *World) SearchTargets(s *runtime.State) ([]uint32, bool) {
	if w.dir.search == nil {
		return nil, false
	}
	return w.dir.search(s), true
}

// classYaw is STUConfigVarGetEntityYaw: the yaw in degrees of the entity m_entity (from main, modescript/reach.go): 0xB55 n57 makes the
// tutorial's guide face as the marker tagged 0x16D does.
const classYaw = stuname.STUConfigVarGetEntityYaw

// classForward is STUConfigVarGetEntityForwardVector {m_entity}: the entity's forward axis (CODE 0xccdd80: row 2 of its transform, +0x20).
const classForward = stuname.STUConfigVarGetEntityForwardVector

// classLeft is STUConfigVarGetEntityLeftVector {m_entity}: the entity's left axis, row 0 of the same transform. CODE 0xce8460
// evaluates m_entity (unset or failed: the null id) and asks 0xd1b5e0, which looks the id up (vt+0x168) and fills the 4x4
// matrix; a lookup that fails fails the evaluator (no value), else row 0 is written as a vector (0xe77550). Uprising's hack
// director 0x0D48 n145 asks it; the mode world left it to Native (null, 4 of 4 asks in the census).
const classLeft = stuname.STUConfigVarGetEntityLeftVector

// forward is the forward axis of a map point (its rotation applied to +Z: (2(xz+wy), 2(yz-wx), 1-2(x^2+y^2))) or of an
// entity the host knows the yaw of (upright: (sin yaw, 0, cos yaw)). Unanswered, Lucioball's mode graph 0F9D read the
// forward axis of the map entity 8000009B as null (nl4 e2e census).
func (w *World) forward(entity uint32) (expr.Vec3, bool) { return w.axis(entity, false) }

// left is the left axis of the same entities: the rotation applied to +X, (1-2(y^2+z^2), 2(xy+wz), 2(xz-wy)); upright, up
// cross forward, (cos yaw, 0, -sin yaw), as a body's world answers its own (driver axisNative).
func (w *World) left(entity uint32) (expr.Vec3, bool) { return w.axis(entity, true) }

// axis is the forward or left row of the transform of a map point, a hosted object or an entity the host knows the yaw of.
func (w *World) axis(entity uint32, left bool) (expr.Vec3, bool) {
	row := rotationForward
	if left {
		row = rotationLeft
	}
	for _, p := range w.dir.points {
		if p.Entity == entity {
			return row(p.Rotation), true
		}
	}
	if host, ok := w.dir.facts.(RotationFacts); ok {
		if turn, known := host.Rotation(entity); known {
			return row(turn), true
		}
	}
	if f, ok := w.dir.facts.(FacingFacts); ok && f != nil {
		if yaw, known := f.Facing(entity); known {
			r := yaw * math.Pi / 180
			if left {
				return expr.Vec3{X: expr.F32(math.Cos(r)), Z: expr.F32(-math.Sin(r))}, true
			}
			return expr.Vec3{X: expr.F32(math.Sin(r)), Z: expr.F32(math.Cos(r))}, true
		}
	}
	return expr.Vec3{}, false
}

func rotationForward(turn [4]float64) expr.Vec3 {
	x, y, z, q := turn[0], turn[1], turn[2], turn[3]
	return expr.Vec3{X: expr.F32(2 * (x*z + q*y)), Y: expr.F32(2 * (y*z - q*x)), Z: expr.F32(1 - 2*(x*x+y*y))}
}

func rotationLeft(turn [4]float64) expr.Vec3 {
	x, y, z, q := turn[0], turn[1], turn[2], turn[3]
	return expr.Vec3{X: expr.F32(1 - 2*(y*y+z*z)), Y: expr.F32(2 * (x*y + q*z)), Z: expr.F32(2 * (x*z - q*y))}
}

// RotationFacts gives the current transform rotation of a hosted object.
type RotationFacts interface {
	Rotation(entity uint32) ([4]float64, bool)
}

// FacingFacts are facts that know which way the match's entities face (a made entity, a player's body): the yaw in degrees.
// HardPointFacts are Facts that place a hard point (a node, by its whole id) of an entity's model in the world (classHardPoint).
type HardPointFacts interface {
	HardPoint(entity uint32, node uint64) (expr.Vec3, bool)
}

// classHardPoint is STUConfigVarGetEntityHardPointPosition {m_entity, m_hardPoint} (CODE 0xCF5440): one of the asked classes (expr's asked table).
const classHardPoint = stuname.STUConfigVarGetEntityHardPointPosition

type FacingFacts interface {
	Facing(entity uint32) (float64, bool)
}

// facing is the yaw in degrees of a map point (its rotation's turn about +Y) or of an entity the host knows.
func (w *World) facing(entity uint32) (float64, bool) {
	for _, p := range w.dir.points {
		if p.Entity == entity {
			x, y, z, q := p.Rotation[0], p.Rotation[1], p.Rotation[2], p.Rotation[3]
			return math.Atan2(2*(x*z+q*y), 1-2*(x*x+y*y)) * 180 / math.Pi, true
		}
	}
	if f, ok := w.dir.facts.(FacingFacts); ok && f != nil {
		return f.Facing(entity)
	}
	return 0, false
}

// classPoolMost is STUConfigVarGetEntityMaxHealth {m_entity, m_healthType}: one list's most (CODE 0xce5640 -> 0xd1af70, slot
// +0x78), which the asked table does not name, so the mode world answers it as a native. The tutorial's 0xB58 n1098 waits for
// its player's health back at its most (from main, modeWorld.pool).
const classPoolMost = stuname.STUConfigVarGetEntityMaxHealth

// health answers a health class of the mode's graphs (driver.IsHealthClass) as the client's evaluators do (driver.HealthAnswer)
// from the pools the match keeps of the entity (Config.Pools: every entity with health, a body, a made entity or a hosted map
// object): the null id gives 0, as 0xd1ac30, 0xd177c0 and 0xd17ae0 write 0 for it and succeed; an entity the match keeps
// no pools of is left unknown (the lookup fails: no value). Before, the mode world answered the combined health only in a
// mission and of the lists only GetEntityHealth and GetEntityMaxHealth, nil for a list outside the three (the client's 0).
func (w *World) health(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	if expr.NoEntity(entity) {
		return driver.NoPools(class)
	}
	if w.dir.pools == nil {
		return nil, false
	}
	pools, known := w.dir.pools(entity)
	if !known {
		return nil, false
	}
	return driver.HealthAnswer(class, cfg, pools)
}

// ModifyHealth implements nodes.HealthModifier through the host (Config.ModifyHealth, from main).
func (w *World) ModifyHealth(target, instigator uint32, amount float64, lethal bool) {
	if w.dir.modifyHealth != nil {
		w.dir.modifyHealth(target, instigator, amount, lethal)
	}
}

// SetHealth implements nodes.HealthSetter through the host (Config.SetHealth).
func (w *World) SetHealth(entity uint32, amount float64) bool {
	return w.dir.setHealth != nil && w.dir.setHealth(entity, amount)
}

// PushPackage implements nodes.PackagePusher through the host (Config.Push): the push a ModifyHealth state's package names.
func (w *World) PushPackage(s *runtime.State, modify data.Object, target uint32) {
	if w.dir.push != nil {
		w.dir.push(s, modify, target)
	}
}

// Explode implements nodes.Exploder through the host (Config.Blasts): a PhysicsExplosion state's blast, which pushes the map's
// physics props and breaks its breakable ones in its radius. false without a host's blasts.
func (w *World) Explode(e nodes.Explosion) bool {
	if w.dir.blast == nil {
		return false
	}
	w.dir.blast(e)
	return true
}

// SpawnAI implements nodes.AISpawner through the host (Config.SpawnAI): the map's AI spawner of the identifier makes its bot.
func (w *World) SpawnAI(identifier uint64) {
	if w.dir.spawnAI != nil {
		w.dir.spawnAI(identifier)
	}
}

var _ nodes.DummyBotWorld = (*World)(nil)

// CreateDummyBot implements nodes.DummyBotWorld through the host (Config.DummyBots); none made without one.
func (w *World) CreateDummyBot(owner uint32, bot nodes.DummyBot) (uint32, bool) {
	if w.dir.dummyBots == nil {
		return 0, false
	}
	return w.dir.dummyBots.CreateDummyBot(owner, bot)
}

// DestroyDummyBot implements nodes.DummyBotWorld through the host.
func (w *World) DestroyDummyBot(owner uint32, team, slot int) {
	if w.dir.dummyBots != nil {
		w.dir.dummyBots.DestroyDummyBot(owner, team, slot)
	}
}
