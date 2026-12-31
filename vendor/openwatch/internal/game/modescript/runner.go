// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package modescript runs the statescript graph a game mode has, on the mode entity. The match uses it for the modes that have one
// (match/modeplay.go): it steps the run once a tick, tells it WorldSent when the first player enters the world, logs each stage, sends
// the clients its frames (match/modesend.go; not for the Practice Range), and takes the assembly for over when the graph lowers
// guidname.MessageAssembling. combat.ModeFrame, a frame written by hand, is still the default.
//
// The graph is the one the mode's 0C5 record names (m_masterScript; graph.Store.Mode). In the attack modes the engine's message 0x691
// starts its first stage. Two of its variables are read back: the stage, 0x3B, an instance variable in the attack modes and Control
// and an entity variable in others, and the seconds of the phase, 0x517, an entity variable that a ChaseVar counts down. The source is
// "The mode's own script" in the C++ server's document game-mode-and-controller.md.
//
// Beside the mode run the map's entities that have graphs (Config.Objects, MapObjects), each with its definition's graphs and the
// map's variables on a component of its own. They and the mode entity are the directory (world.go): a message for one reaches its
// component, and another entity's variable is read as its entity variable, else as an instance variable (World.EntityVar). The
// entities the host runs itself (Config.Hosted: doors, walls, carts, lifts) are not in it, for an entity runs in one place only; the
// graphs reach them by Hosted, Deliver and Signal.
//
// The phase ends are such entities. Each one's graph, 0xF4C, tells the mode its phase number with message 0x813, and the mode reads
// the time of the phase from the sender: the third stage's match time is the map's that way, and without the phase ends the graph
// passes from the setup straight to stage 5. A phase end also carries the spawn tags of its phase (variables 0x2935 and 0x2936), which
// the mode's graph hands to the teams (Runner.SpawnTag).
//
// A state that sends to STUStatescriptGameMessageTargetBroadcast holds its message up for the whole directory while it is on
// (World.RaiseSignal, Runner.Signals), and the host is told by Config.Signal (match/signal.go). The host also takes the messages for
// entities outside the directory (Config.Deliver) and brings theirs to the mode (Runner.Receive). A broadcast comes back to
// its sender: the announcer, 0x3F2, runs on the mode entity and hears the time calls no other way. Voice lines go to Config.Speak.
//
// The searches by tag (FindEntities) look through the map's tagged entities (Config.Points, MapPoints), so the spawn manager, graph
// 0C8F, answers a request 0x685 with 0x687 and a point that carries the tag of the player's team (nodes/pick.go; Config.Team says
// which team). The search that runs once, STUStatescriptActionFindEntities, lists the entities of the match as well (Config.Entities)
// and tests them by the client's filter on Config.EntityFacts, which the relation classes also read (World.ListEntities,
// World.Native). In the two deathmatch modes the point finder ranks the points instead (nodes/pointfinder.go), by where the players are
// (World.PlaceOf) and who sees what (Config.Clear).
//
// Which config var classes need an answer was found by running the modes' graphs (docs/KNOWN-GAPS.md, gap-match-rules). Answered are the
// ruleset values, lists, maps and target sets, the settings entity (the mode entity), the classes whose client evaluator settles them
// (world.go gives the addresses), and what the match knows, by Config.Facts: without it the body list is empty, and a class about a
// body or a team null. Every other class is null and named by Runner.Unanswered, and Runner.Sent lists the messages nobody took. An
// entity id is never made up.
//
// The clients' remote frames (H = 0) are written from this same component, by observers.Replica over a driver.Source{Comp, Frame}. The
// tests build full and delta frames that way and hold the full one against combat.ModeFrame. A write of the phase's time by a graph
// is held against its ChaseVar; the debug command's restarts it (Runner.SetSeconds).
package modescript

import (
	"fmt"
	"slices"
	"sort"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Variables and messages of the mode graphs.
const (
	// StageVar is the stage the mode is in: an instance variable of the mode graph in the attack modes, Control and Elimination. The
	// other modes keep a variable of the same number on the mode entity (Runner.Stage reads the instance's first). A mode graph
	// that only launches scripts onto its entity leaves it to the one of them that keeps it: Storm Rising's 0x19A3 plays its
	// mission's common script 0x197B, whose switch n7 is on #59 (1 to 4), and its two other scripts, which write no #59 (DATA).
	StageVar = 0x3B
	// StageAssemble is the stage of the teams' assembly in StageVar (the PvP graph's stages 0 waiting, 1 assemble, 2 setup, 3
	// match, 4 a round's end; a second round goes 4 -> 1 -> 2 -> 3: MEASURED in vm's session 2026-10-16 18:16:44, after
	// LeSqueed's vm-casc-parser commit 53c435bd).
	StageAssemble = 1
	// StageWaiting is the waiting stage in StageVar: the stage the engine's WorldSent (0x691) is the way out of, in place of the
	// graph's own rule (Runner.Waiting).
	StageWaiting = 0
	// TimerVar is the seconds left of the phase, an entity variable a ChaseVar counts down (game-mode-and-controller.md again).
	TimerVar = 0x517
	// SpawnTagsVar is the list, by team number, of the tag that the spawn points in use carry, an entity variable. The mode graph writes
	// it as a phase changes (0xF4A n83 and n118) from the phase end's variables: the attackers get its 0x2936 and the defenders its
	// 0x2935 (the C++ server's document death-and-respawn.md, 14.3), which the map's entity chunk sets (STUConfigVarTargetTag).
	SpawnTagsVar = 0x20AC
)

// Config is what a Runner needs.
type Config struct {
	Graphs *graph.Store
	// Names are the version tables' names the mode's script reads (runtime.Config.Names).
	Names *expr.Names
	// Mode is the mode's 0C5 GUID, whose record names the graph and the ruleset values.
	Mode uint64
	// Map is the map GUID the mode graph reads.
	Map uint64
	// Entity is the game mode entity.
	Entity uint32
	// Objects are the map's entities that run beside the mode, each on its own component (MapObjects).
	Objects []Object
	// Points are the map's tagged entities, the spawn points among them (MapPoints), which FindEntities searches.
	Points []Point
	// Log writes the runtime's lines (nil: nothing).
	Log func(format string, args ...any)
	// Deliver takes a message for an entity outside the directory; true when it was taken. One that is not, or that there is no Deliver
	// for, is written down (Runner.Sent).
	Deliver func(target uint32, message uint64, params *runtime.Params, sender uint32) bool
	// Pawn is the body an entity possesses, 0 while it has none; known for the players, their bodies and the bots (expr.PawnClass).
	Pawn func(entity uint32) (pawn uint32, known bool)
	// Team is the team of a player's entity, 0 or 1 (expr.TeamClass).
	Team func(entity uint32) (team int, known bool)
	// Signal is told each change of a signal for an entity outside the directory, and of one for the world once the directory's
	// components have it: a refresh brings the new parameters, a drop the message that goes. Nil: nobody outside hears of either.
	Signal func(target uint32, change nodes.SignalChange, d runtime.Delivery)
	// EntityGraphs are the graphs of the mode entity's own definition, run on the mode entity's component beside the mode's graph
	// (instances 2 on, after the mode's graph, instance 1). On a map whose +0xF0 names a definition that carries
	// STUPvPGameComponent (13 definitions, 22 of 130 maps: 003:F4A on Numbani, 003:12E0 on Lijiang Tower) that definition is the
	// stock game mode entity, and its graphs (B5 B8 1E1, 1E1 7EE 8F, 1E1 219 10F, 29 8F 1E1, 4A 1E1 C8A) are the mode entity's:
	// what is held on or sent to the mode entity reaches them in the one component (DefinitionGraphs). Nil: the mode's graph alone.
	EntityGraphs []ObjectGraph
	// Hosted are the map's entities the host runs; an entity is in these or in Objects, never in both. Nil: the host runs none.
	Hosted Hosted
	// AuraOn finds the target component of a mode aura. Nil disables mode auras.
	AuraOn func(entity uint32) *runtime.Component
	// Destroy is told of an entity a graph destroyed, once the directory has let go of it; nil: nobody is told.
	Destroy func(entity uint32)
	// End takes the graph's actions at the end of a match: the match is over, a round is over, the match's record. Nil: none is taken.
	End nodes.MatchEnder
	// Facts is what the match knows; nil: nothing is known.
	Facts Facts
	// Controllers answers GetEntityController in the mode graph when supplied.
	Controllers runtime.Controlled
	// PlayersLoaded reports when every participant has entered the map.
	PlayersLoaded func() bool
	// Roster is the hero roster the mode's and its objects' graphs ask (runtime.BaseWorld.Roster; nil: none known).
	Roster runtime.HeroRoster
	// Trained answers the training gate the mode's and its objects' graphs ask (runtime.BaseWorld.Trained; nil: done).
	Trained                    func() bool
	HeroSwitchTrainingComplete func()
	// Instance is the instance byte of the match's 20300 (runtime.BaseWorld.Instance); nil when not known.
	Instance func() int
	// Entities are the entities of the match in any order (the living bodies, the players' entities, the bots, the body pets), and
	// EntityFacts one entity's word, tags and owner (match.filterFacts). With both nil the searches and the relation classes have
	// nothing but the points' tags and the flags of Facts.
	Entities    func() []uint32
	EntityFacts func(entity uint32) (driver.EntityFacts, bool)
	// EntityTags is EntityFacts' Tags and second answer alone, made without the facts (nil: EntityFacts).
	EntityTags func(entity uint32) ([]uint64, bool)
	// HostTags holds the target tags a graph gives one of Entities, where EntityFacts reads them (nil: the directory keeps them).
	HostTags runtime.Tagger
	// Clear reports whether the map's collision leaves the line between two points free; nil: no line is traced, and the point finder's
	// sight scorer scores nothing.
	Clear func(from, to expr.Vec3) bool
	// Ground is the walkable floor at a point's x and z near its height (nodes.GroundWorld: the point finder's samples); nil: the world
	// knows no floor, and a finder with no registered candidates finds none.
	Ground func(at expr.Vec3) (expr.Vec3, bool)
	// EveryCard: a mission flow holds every card on from its begin (nodes.FlowCardsWorld); false: only the card of the step that
	// plays, as main has it.
	EveryCard bool
	// Walkable answers a point finder's search: the walkable points within travel metres of walk from a place; false while it looks.
	Walkable func(center expr.Vec3, travel float64) ([]nodes.WalkPoint, bool)
	// Volumes are the map's tactical volumes (nodes.VolumeWorld: the point finder's TacticalVisibility goal, the flow tracker's
	// volume); nil, or a zero driver.Volumes while the map's navigation loads: none.
	Volumes func() driver.Volumes
	// Rand is the random source of the graph's expressions (nil: expr.NewRand(1)).
	Rand expr.Rand
	// Picks pins the table words of STUConfigVarGetFixedRNGInt by index (Settings.ModePicks, OW174_MODE_PICKS: a replay takes the
	// recorded ones, so a Control match begins on the recorded place, 0xEC2 pos 105); OnPick hears each number the run
	// first takes (the input recording's "pick" line). Nil: the client's table (fixedrand), and nothing heard.
	Picks  map[int]uint32
	OnPick func(index int, noise uint32)
	// Speak takes the voice lines the graphs ask for (nodes.Speech: the entity whose graph asks is the one that speaks, the
	// announcer's the mode entity) and answer the line's length in seconds and whether one was said (a VoiceLine state lasts
	// that long, nodes.TimedSpeaker); nil: none is taken, as in the tests' offline runs.
	Speak func(nodes.Speech) (float64, bool)
	// Launch is the statescript component the host runs for an entity outside the directory (a player's hero body), nil
	// for none: what a per-target state (STUStatescriptStateForEachTarget) or a Workshop action graph run on the mode entity reaches of a player
	// (nodes.Launcher). Nil: no such component.
	Launch func(entity uint32) *runtime.Component
	// DummyBots makes and takes away the dummy bots the run's graphs ask for (nodes.DummyBotWorld: the Workshop's Create /
	// Destroy Dummy Bot 0x203A / 0x2080, whose action graphs run on the mode entity); nil: none is made.
	DummyBots nodes.DummyBotWorld
	// StatEvent counts a stat event the run's graphs raise for the player an entity is (nodes.StatEventAdder: the capture point's
	// 0x0E8E raises 17, 18, 41 and 42 for the bodies on it); nil: none is counted, as in the tests' offline runs.
	StatEvent func(entity uint32, event int, amount float64) bool
	// Stat adds a stat the run's graphs track (nodes.StatTracker: 0x100B n239/n240, 0xC8C n122/n187) to the player an entity is;
	// false: it is no player's. nil: none is tracked, as in the tests' offline runs.
	Stat func(entity uint32, stat uint64, amount float64, secondary bool) bool
	// TeamIndex keeps a team index the run's graphs give an entity (nodes.TeamIndexWorld); false: not one whose team the host
	// takes from a graph. nil: none is kept.
	TeamIndex func(entity uint32, team int) bool
	// Orders takes the engine orders of the run's server-only actions (nodes.OrderWorld); nil: none is taken.
	Orders func(o nodes.Order)
	// MakeReplay answers the run's make-replay actions (STUStatescriptActionGenerateReplayReel: the end of the match's 0xD94 n8, nodes.ReplayWorld) with the
	// replay id the host filed; nil or false: none is made and the output variable keeps its value.
	MakeReplay func(o nodes.Order) (int, bool)
	// PlayOfTheGame answers the Play of the Game's server-only evaluators STUConfigVarGetServerTime (the play's end) and STUConfigVarPlayOfTheGameTime (its
	// start), in match seconds (0xD94 n3/n5); nil or false: unanswered (n4 then takes neither plug, no replay is made).
	PlayOfTheGame func() (start, end float64, ok bool)
	// CustomGame answers STUConfigVarIsCustomGame (STUConfigVarIsCustomGame, mode graph 0x0F4A n547): whether the match is a custom game.
	// Nil: no answer, as before.
	CustomGame func() bool
	// Search runs a TrackTargets state's search of the run's graphs (nodes.TargetSearcher: the tutorial's highlighted areas, 0xB5E,
	// which its steps 0xB56 and 0xB59 wait on for the player); nil: none is run and the state finds nothing.
	Search func(s *runtime.State) []uint32
	// SpawnAI has the map's AI spawner of the identifier make its bot (from main: the Tutorial's 0xB57 and 0xB58, STUStatescriptActionStrobeAISpawners).
	SpawnAI func(identifier uint64)
	// ModifyHealth applies a ModifyHealth state of the run's graphs on an entity (from main, modeHost.ModifyHealth over
	// combat.ScriptHealth: the tutorial's Biotic Field lesson, 0xB58 n1272); a negative amount is damage. nil: none is applied.
	ModifyHealth func(target, instigator uint32, amount float64, lethal bool)
	// SetHealth sets an entity's pools together to an amount (nodes.HealthSetter: the Workshop's Set Player Health 0x2A32, over
	// combat.SetHealthTo); nil: none is set.
	SetHealth func(entity uint32, amount float64) bool
	// Push gives a target the push of a ModifyHealth state's package (nodes.PackagePusher: Retribution's breach blast 0x105C
	// n189 throws back the players in its cone); nil: none is given.
	Push func(s *runtime.State, modify data.Object, target uint32)
	// Blasts takes a PhysicsExplosion state's blast (nodes.Exploder: the breach's 0x105C n190, magnitude 120 over 20 m); nil:
	// none is taken and the state breaks nothing.
	Blasts func(e nodes.Explosion)
	// Pools are the health component the match keeps of an entity (a body's, a made entity's, a hosted map object's), false
	// where it keeps none (from main, modeHost.Pools: the tutorial's 0xB58 n1098 waits for its player's health back at its
	// most); the mode's graphs read every health class from it (World.health).
	Pools func(entity uint32) (driver.Pools, bool)
	// Maker makes the entities the run's creating nodes ask for (nodes.EntityMaker: the tutorial's guide 0x350B, made by 0xB55
	// n5, a STUStatescriptStateCreateEntity on the mode entity); nil: none is made, as in the tests' offline runs.
	Maker nodes.EntityMaker
	// Rules are the ruleset values the match plays the mode with over its record's own (its queue card's premade ruleset, a
	// custom game's): they become the mode entity's variables as the record's do, and the graphs' GetGameRulesetValue answers
	// them. Nil: the record's alone.
	Rules map[int]expr.Value
	// Mission answers what a PvE mission's graphs ask of the host (nil: not a mission).
	Mission Mission
	// OverrideGraphs takes the graph tables of the run's graphs (nodes.GraphOverrideWorld: the arcade modes' replacements of the
	// heroes' graphs); nil: they are not applied.
	OverrideGraphs func(key *runtime.State, o nodes.GraphOverride, on bool)
	// AFK receives STUStatescriptStateAFKSettings / PauseAFK / BootPlayer / ResetAFKTimer calls from mode scripts.
	AFK nodes.AFKWorld
}

// Runner is a mode's graph running on the mode entity.
type Runner struct {
	// Comp is the mode entity's statescript component and Inst the mode graph's instance.
	Comp *runtime.Component
	Inst *runtime.Instance
	// Graph is the index of the mode graph.
	Graph int
	// ClockOffset is the clients' clock (the server's ticks) minus the frames Step is given; Step gives it to every component
	// it runs (runtime.Component.ClockOffset).
	ClockOffset int

	world *World     // the mode entity's
	dir   *directory // every entity of the run
	// entity is the mode entity (Config.Entity).
	entity   uint32
	objects  []uint32       // the map's entities, in the order they are stepped
	received map[uint64]int // by message: how many nodes took it from Receive
}

// Start builds a run: a component for the mode entity with the mode's graph on it, and one for each of the map's entities with theirs.
// No graph runs before the first Step.
func Start(cfg Config) (*Runner, error) {
	refuse := func(why string) (*Runner, error) { return nil, fmt.Errorf("modescript: mode %#x %s", cfg.Mode, why) }
	mode, recorded := cfg.Graphs.Mode(cfg.Mode)
	switch {
	case !recorded:
		return refuse("has no record in the data")
	case mode.Graph == graph.NoGraph:
		return refuse("runs no graph of its own")
	}
	found := cfg.Graphs.Graph(mode.Graph)
	if found == nil {
		return refuse(fmt.Sprintf("has the graph %04X, which is not in the data", mode.Graph))
	}
	if len(cfg.Rules) > 0 {
		values := make(map[int]expr.Value, len(mode.Values)+len(cfg.Rules))
		for k, v := range mode.Values {
			values[k] = v
		}
		for k, v := range cfg.Rules {
			values[k] = v
		}
		mode.Values = values
	}
	registry := nodes.Shared()
	dir := newDirectory()
	dir.mapGUID = cfg.Map
	dir.deliver, dir.signal, dir.pawn, dir.facts = cfg.Deliver, cfg.Signal, cfg.Pawn, cfg.Facts
	dir.mission = cfg.Mission
	dir.launch = cfg.Launch
	dir.auraOn = cfg.AuraOn
	dir.dummyBots = cfg.DummyBots

	dir.team, dir.points = cfg.Team, cfg.Points
	dir.pointOf = make(map[uint32]int, len(cfg.Points))
	for i := len(cfg.Points) - 1; i >= 0; i-- {
		dir.pointOf[cfg.Points[i].Entity] = i // the first point of an entity wins
	}
	dir.hosted, dir.destroy, dir.end = cfg.Hosted, cfg.Destroy, cfg.End
	dir.ground = cfg.Ground
	dir.entities, dir.entityFacts, dir.entityTags, dir.hostTags, dir.clear, dir.speak = cfg.Entities, cfg.EntityFacts, cfg.EntityTags, cfg.HostTags, cfg.Clear, cfg.Speak
	dir.walkable, dir.everyCard, dir.volumes = cfg.Walkable, cfg.EveryCard, cfg.Volumes
	dir.statEvent, dir.stat, dir.overrideGraphs, dir.teamIndex, dir.orders, dir.search = cfg.StatEvent, cfg.Stat, cfg.OverrideGraphs, cfg.TeamIndex, cfg.Orders, cfg.Search
	dir.makeReplay, dir.playOfTheGame, dir.customGame = cfg.MakeReplay, cfg.PlayOfTheGame, cfg.CustomGame
	dir.spawnAI, dir.modifyHealth, dir.setHealth, dir.pools = cfg.SpawnAI, cfg.ModifyHealth, cfg.SetHealth, cfg.Pools
	dir.push, dir.blast = cfg.Push, cfg.Blasts
	dir.maker = cfg.Maker
	dir.picks, dir.onPick = cfg.Picks, cfg.OnPick
	dir.afk = cfg.AFK
	r := &Runner{Graph: mode.Graph, dir: dir, entity: cfg.Entity}
	r.world = newWorld(cfg.Graphs, mode, cfg.Entity, cfg.Entity, dir)
	r.world.Roster, r.world.Trained, r.world.Instance = cfg.Roster, cfg.Trained, cfg.Instance
	r.world.trainingComplete = cfg.HeroSwitchTrainingComplete
	r.world.playersLoaded = cfg.PlayersLoaded
	var modeWorld runtime.World = r.world
	if cfg.Controllers != nil {
		modeWorld = struct {
			*World
			runtime.Controlled
		}{r.world, cfg.Controllers}
	}
	r.Comp = runtime.NewComponent(runtime.Config{
		Entity: cfg.Entity, World: modeWorld, Registry: registry, Graphs: cfg.Graphs, Names: cfg.Names, Log: cfg.Log, Rand: cfg.Rand,
	})
	r.world.Warn = r.Comp.Warn()
	dir.add(cfg.Entity, r.Comp)
	// HYPOTHESIS: the engine makes the record's ruleset values variables of the mode entity before its graph is made. The graphs read
	// such keys as plain entity variables (0x13C0 n6 reads 0x6B8E). Refuted by a recorded client whose mode entity lacks one.
	for id, value := range mode.Values {
		r.Comp.Set(id, value)
	}
	var err error
	if r.Inst, err = r.Comp.Create(found, 1, nil, -1, nil, true); err != nil {
		return nil, err
	}
	for n, g := range cfg.EntityGraphs {
		graphFound := cfg.Graphs.Graph(g.Graph)
		if graphFound == nil {
			runtime.CensusLackedGraph("mode entity", g.Graph)
			continue
		}
		if _, err := r.Comp.Create(graphFound, n+2, nil, -1, g.Vars, true); err != nil {
			return nil, err
		}
	}
	for _, o := range cfg.Objects {
		if dir.has(o.Entity) {
			return nil, fmt.Errorf("modescript: entity %08X is placed twice", o.Entity)
		}
		world := newWorld(cfg.Graphs, mode, o.Entity, cfg.Entity, dir)
		world.Roster, world.Trained, world.Instance = cfg.Roster, cfg.Trained, cfg.Instance
		comp := runtime.NewComponent(runtime.Config{
			Entity: o.Entity, World: world, Registry: registry, Graphs: cfg.Graphs, Names: cfg.Names, Log: cfg.Log, Rand: cfg.Rand,
		})
		world.Warn = comp.Warn()
		for _, value := range o.EntityVars {
			comp.Set(value.ID, value.Value)
		}
		// The definition's and the map's variables lie over the graph's public schema, as a body's do (HYPOTHESIS,
		// runtime.Component.PublicDefaults). A map leaves the phase of its first phase end unset (instance variable 0x2934): the schema
		// of 0xF4C makes it 0, n8 copies it to the entity, and a waypoint tells the mode of it (0x121E n3, parameter 0x45E).
		comp.PublicDefaults = true
		for n, g := range o.Graphs {
			graphFound := cfg.Graphs.Graph(g.Graph)
			if graphFound == nil {
				runtime.CensusLackedGraph("mode object", g.Graph)
				continue
			}
			if _, err := comp.Create(graphFound, n+1, nil, -1, g.Vars, true); err != nil {
				return nil, err
			}
		}
		comp.SeedEntityVars(o.EntityVars) // its entries run in its first step
		dir.add(o.Entity, comp)
		r.objects = append(r.objects, o.Entity)
	}
	return r, nil
}

// Step runs one command frame (16 ms): the mode entity's graphs first, then the map's entities' in the order they were given.
func (r *Runner) Step(frame int) {
	// a game speed (STUStatescriptStateScaleTime) leaves the graph's clock alone: the client's waits read the statescript clock (frames
	// 0x1b71860 = mgr+0x10->+0x1d0, time now 0x1b92fe0 = +0x1e0, the timer post 0x1b9ef20 stamps it) and the speed list
	// (entity+0x188, reducer 0xd8e820) is read only by 0x5fcbd8, 0xb39178 and 0xbea8e5, none of them the statescript clock
	r.Comp.ClockOffset = r.ClockOffset
	r.Comp.RunFrame(frame, nil)
	for _, entity := range r.objects {
		if comp := r.dir.comps[entity]; comp != nil { // nil: it was destroyed
			comp.ClockOffset = r.ClockOffset
			comp.RunFrame(frame, nil)
		}
	}
}

// PlayersChanged marks a change to the player entities the host exposes to the run.
func (r *Runner) PlayersChanged() { r.dir.setVersion++ }

// Object is the component of one of the map's entities; nil for the mode entity and for an entity the run does not have.
func (r *Runner) Object(entity uint32) *runtime.Component {
	if entity == r.entity {
		return nil
	}
	return r.dir.comps[entity]
}

// Point is where the map's point (a marker) with the entity id stands; false for an entity that is no point of the map.
func (r *Runner) Point(entity uint32) (expr.Vec3, bool) {
	for _, p := range r.dir.points {
		if p.Entity == entity {
			return p.Position, true
		}
	}
	return expr.Vec3{}, false
}

// PointRotation is how the map's point with the entity id is turned (its placement's quaternion, x y z w); false for an
// entity that is no point of the map.
func (r *Runner) PointRotation(entity uint32) ([4]float64, bool) {
	for _, p := range r.dir.points {
		if p.Entity == entity {
			return p.Rotation, true
		}
	}
	return [4]float64{}, false
}

// PointDefinition is the definition of the map's point with the entity id; false for an entity that is no point of the map.
func (r *Runner) PointDefinition(entity uint32) (uint64, bool) {
	for _, p := range r.dir.points {
		if p.Entity == entity {
			return p.Definition, true
		}
	}
	return 0, false
}

// WorldSent gives the graph the engine's message that starts the first stage.
func (r *Runner) WorldSent() {
	r.Comp.SendMessage(guidname.MessageWorldSent, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
}

// Waiting says whether the graph is still in its waiting stage (StageWaiting) or keeps no stage yet (Retribution's 0x100B
// writes its 0x3B only on its way out of the stage, n36 / n1190). Junkenstein's Revenge has no waiting stage: its first stage is
// the team's assembly (0xC8C n11 holds the assemble message there), which the picks end.
func (r *Runner) Waiting() bool {
	stage, ok := r.Stage()
	return (!ok || stage == StageWaiting) && !r.Raised(guidname.MessageAssembling)
}

// Stage is the stage the mode is in (StageVar): the mode graph's own variable, else the mode entity's, else one of a script the graph
// launched onto its entity; false when none of them holds one.
func (r *Runner) Stage() (int, bool) {
	if v := stageOf(r.Inst); v != nil {
		return expr.Int(v), true
	}
	if v := r.Comp.EntityVar(StageVar, false); v != nil && v.Value() != nil {
		return expr.Int(v.Value()), true
	}
	if inst := r.launchedStage(); inst != nil {
		return expr.Int(stageOf(inst)), true
	}
	return 0, false
}

// StageInstance is the instance whose variables hold the stage: the mode graph's own, unless it keeps none and one of the scripts
// it launched onto its entity does.
func (r *Runner) StageInstance() *runtime.Instance {
	if stageOf(r.Inst) == nil {
		if inst := r.launchedStage(); inst != nil {
			return inst
		}
	}
	return r.Inst
}

// launchedStage is the first made of the scripts the mode graph launched onto its entity that holds a stage; nil for none.
func (r *Runner) launchedStage() *runtime.Instance {
	for _, inst := range r.Comp.Instances() {
		if inst != r.Inst && !inst.Stopped && !inst.Scope && inst.Parent == nil && stageOf(inst) != nil {
			return inst
		}
	}
	return nil
}

// stageOf is the stage an instance holds; nil for none.
func stageOf(inst *runtime.Instance) expr.Value {
	if v := inst.FindVar(expr.InstanceScope, StageVar, false); v != nil {
		return v.Value()
	}
	return nil
}

// SpawnTag is the tag the spawn points of a team carry now (SpawnTagsVar); false while the mode has set none for it.
func (r *Runner) SpawnTag(team int) (uint64, bool) {
	v := r.Comp.EntityVar(SpawnTagsVar, false)
	if v == nil {
		return 0, false
	}
	tags, _ := v.Value().(expr.Array)
	if team < 0 || team >= len(tags) {
		return 0, false
	}
	tag, ok := tags[team].(expr.Asset)
	return tag.GUID, ok
}

// Seconds is how many seconds the phase has left (TimerVar); false when the mode has no timer.
func (r *Runner) Seconds() (float64, bool) {
	if v := r.Comp.EntityVar(TimerVar, false); v != nil && v.Value() != nil {
		return expr.Float(v.Value()), true
	}
	return 0, false
}

// SetSeconds sets the seconds left, for the debug command, and has the ChaseVars that are on go on from them. A plain write would not:
// the client restarts a chase for another's write only under m_onVarInterrupt 1 (0x1b9f430), and the three chases of 0xF4A have 0,
// under which the write stays (0x1b981a0 to 0x1b97f50 case 1) and the stage still ends at its old time.
func (r *Runner) SetSeconds(seconds float64) {
	r.Inst.WriteRestarting(expr.VarRef{Scope: expr.EntityScope, ID: TimerVar}, seconds)
}

// Signals are the messages held up for the world now, sorted; nil for none.
func (r *Runner) Signals() []uint64 {
	var out []uint64
	for message := range r.dir.held {
		out = append(out, message)
	}
	slices.Sort(out)
	return out
}

// Held are all the sources of the world's signals, by message and then in the order they came: what a component made later has to be
// given.
func (r *Runner) Held() []runtime.Delivery {
	var out []runtime.Delivery
	for _, message := range r.Signals() {
		out = append(out, r.dir.held[message]...)
	}
	return out
}

// BestHeld is the current world signal source that an unfiltered listener takes.
func (r *Runner) BestHeld(message uint64) (runtime.Delivery, bool) {
	return runtime.BestSource(r.dir.held[message])
}

// Receive gives the mode's graphs a message from outside the run (a player's graph names the mode by STUConfigVarGetMasterEntity) and
// returns how many nodes took it.
func (r *Runner) Receive(message uint64, params *runtime.Params, sender uint32) int {
	took := r.Comp.SendMessage(message, params, sender)
	if r.received == nil {
		r.received = map[uint64]int{}
	}
	r.received[message] += took
	return took
}

// Received is how many nodes took the message from Receive so far.
func (r *Runner) Received(message uint64) int { return r.received[message] }

// Raised reports whether the message is held up for the world now.
func (r *Runner) Raised(message uint64) bool { return len(r.dir.held[message]) > 0 }

// Has reports whether an entity is in the directory; one that was destroyed no longer is.
func (r *Runner) Has(entity uint32) bool { return r.dir.has(entity) }

// Deliver gives a message to one entity of the directory; false when it is not there.
func (r *Runner) Deliver(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
	comp := r.dir.comps[target]
	if comp == nil {
		return false
	}
	comp.SendMessage(message, params, sender)
	return true
}

// BroadcastAll is a broadcast as the run's own graphs send one (World.Broadcast): the directory, then the host's entities.
func (r *Runner) BroadcastAll(message uint64, params *runtime.Params, sender uint32) {
	r.world.Broadcast(message, params, sender)
}

// Broadcast gives the directory a broadcast of an object the host runs: every entity in the order they were added, the sender not left
// out (World.Broadcast says why).
func (r *Runner) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	for _, entity := range r.dir.order {
		if comp := r.dir.comps[entity]; comp != nil {
			comp.SendMessage(message, params, sender)
		}
	}
}

// Signal takes a change of a signal that a state of an entity the host runs holds. It goes the way of the run's own signals, so one for
// the world comes back to the host by Config.Signal.
func (r *Runner) Signal(target uint32, change nodes.SignalChange, d runtime.Delivery) {
	give := r.world.RaiseSignal
	if change == nodes.SignalRefresh {
		give = r.world.RefreshSignal
	} else if change == nodes.SignalDown {
		give = r.world.LowerSignal
	}
	give(target, d)
}

// Tagged, TagsOf, AddTags and RemoveTags are the run's directory of tags for the host: which entities carry a tag, which tags an entity
// has, and the tags an ApplyTargetTags state of an entity the host runs gives and takes back.
func (r *Runner) Tagged(tag uint64) []uint32 { return r.world.Tagged(tag) }

func (r *Runner) TagsOf(entity uint32) (map[uint64]bool, bool) { return r.world.TagsOf(entity) }

// TagList is TagsOf as the tags sorted, each once (World.TagList).
func (r *Runner) TagList(entity uint32) ([]uint64, bool) { return r.world.TagList(entity) }

func (r *Runner) AddTags(entity uint32, tags []uint64) { r.world.AddTags(entity, tags) }

func (r *Runner) RemoveTags(entity uint32, tags []uint64) { r.world.RemoveTags(entity, tags) }

// EntityVar is a variable of an entity as the mode's graphs read it (World.EntityVar).
func (r *Runner) EntityVar(entity uint32, id int) expr.Value { return r.world.EntityVar(entity, id) }

// Sent are the messages nobody took, each once as "message to entity", in the order they were first sent.
func (r *Runner) Sent() []string { return r.world.sent() }

// Asked are the config var classes the mode's graphs asked of the world, sorted.
func (r *Runner) Asked() []string { return sortedKeys(r.world.asked) }

// Unanswered are the ones of them that had no answer at some time, sorted.
func (r *Runner) Unanswered() []string { return sortedKeys(r.world.unanswered) }

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// Speeds appends the game speed entries of the mode entity's and its objects' components (runtime.Component.Speeds) to dst.
func (r *Runner) Speeds(dst []*runtime.SpeedEntry) []*runtime.SpeedEntry {
	if r.Comp != nil {
		dst = append(dst, r.Comp.Speeds...)
	}
	for _, entity := range r.objects {
		if comp := r.dir.comps[entity]; comp != nil {
			dst = append(dst, comp.Speeds...)
		}
	}
	return dst
}
