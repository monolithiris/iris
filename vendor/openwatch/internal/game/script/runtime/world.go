// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	"slices"
	"sort"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/rulesets"
)

// World is what the runtime asks outside its entity: the owner's hero and mode (for ruleset defaults), other
// entities, config vars the server cannot compute, and game messages to other entities. BaseWorld answers like an
// empty world; embed it and override what a world knows.
type World interface {
	Ruleset(key int) expr.Value
	EntityVar(entity uint32, id int) expr.Value
	// EntityValid reports whether an entity other than the component's own is known to exist.
	EntityValid(entity uint32) bool
	Position(entity uint32) expr.Vec3
	// MoveToward moves the body step metres toward target (a MoveTo state); true when it is there. The base world has
	// no body to move: it is there at once.
	MoveToward(target expr.Vec3, step float64) bool
	// Cast is a ray cast against the map with a filter asset (0: none, the casts' default): the hit point and the unit
	// normal of the first thing within length, or false (the base world has no map).
	Cast(origin, direction expr.Vec3, length float64, filter uint64) (point, normal expr.Vec3, hit bool)
	// Native is a config var the world answers; instance is the instance that read it.
	Native(cfg expr.Config, instance *Instance) expr.Value
	SendMessage(target uint32, message uint64, params *Params, sender uint32)
}

// Asked is a world that answers the config vars of the asked classes (expr.Asker): the game's settings and mode, and
// what it knows of entities (instance is the instance that asks). A world without it answers none of them.
type Asked interface {
	Asks() bool
	Setting(key int) expr.Value
	GameMode() uint64
	Fact(class string, entity uint32, cfg expr.Config, instance *Instance) (expr.Value, bool)
}

// Controlled is a world that knows the controllers of entities, their component 43 (expr.ControllerClass). ok is false
// where it knows nothing: the evaluator then reads the entity itself.
type Controlled interface {
	ControllerOf(entity uint32) (controller uint32, ok bool)
}

// Buttoned is a world that knows the buttons held on other entities' statescripts (expr.ButtonClass). known is false for
// an entity without a statescript.
type Buttoned interface {
	ButtonHeld(entity uint32, button int) (held, known bool)
}

// Holder is a world that keeps a message up on another entity for as long as a StateSendGameMessage that names it is on.
// To any other world the message goes one time, by World.SendMessage.
type Holder interface {
	// HoldOn raises the source, or renews it; true when the target has a script.
	HoldOn(target uint32, d Delivery) bool
	// ReleaseOn drops the source that d.From names.
	ReleaseOn(target uint32, d Delivery)
}

// Refresher is a Holder that gives a source it holds up on another entity new parameters (the sending state's parameters are
// expressions evaluated again at each step while it is on; the client's send state registers for an update every frame at its
// enter, 0xd4c050 -> 0x1b70090, and the receivers read the newest values: Component.RefreshHeld). A Holder without it keeps
// the parameters a source was raised with.
type Refresher interface {
	RefreshOn(target uint32, d Delivery)
}

// EntryFilterer is a world that tests a message entry's m_filter on the sender. The client's delivery 0x1b91d70 asks the
// component (vt+0x150, 0xd0da20), and an entry that is refused does not fire. In any other world every entry fires.
type EntryFilterer interface {
	PassesEntryFilter(inst *Instance, filter data.Object, sender uint32) bool
}

// TagFinder is a world that does not list its entities but can look one up by its tags, as the client's tag index does for the
// graphs of any entity (0xdb41b0, asked by the entity of a tag 0xcd3910 whatever entity runs the graph).
type TagFinder interface {
	// FirstTagged is the entity of lowest id that carries any of anyOf, all of allOf and none of noneOf (TaggedBy), 0 when none
	// does; false when the world cannot look.
	FirstTagged(anyOf, allOf, noneOf []uint64) (uint32, bool)
}

// Directory is a world that knows its entities by their target tags: the modes find the objects they talk to by them.
type Directory interface {
	// Tagged are the entities that carry the tag.
	Tagged(tag uint64) []uint32
	// TagsOf are the tags of an entity; false when it is not known.
	TagsOf(entity uint32) (map[uint64]bool, bool)
}

// TagDirectoryWorld is a world that is no Directory (its entity collections stay plain, nodes.knowsEntities) but reads a tag
// spec through the match's directory: the client's tag spec value (0xcde880 -> tag query 0xdb32e0 over the world's tag index
// 0xdb41b0) answers in whatever entity's graph asks, a hero body's too (0C7A, nl6).
type TagDirectoryWorld interface {
	TagDirectory() (Directory, bool)
}

// DirectoryOf is the directory a world reads tag specs through: the world itself when it is a Directory, else its
// TagDirectory; false when it knows none.
func DirectoryOf(w World) (Directory, bool) {
	if dir, ok := w.(Directory); ok {
		return dir, true
	}
	if t, ok := w.(TagDirectoryWorld); ok {
		return t.TagDirectory()
	}
	return nil, false
}

// TaggedBy is the entities that carry some tag of anyOf, every tag of allOf and none of noneOf, by ascending id. With no
// anyOf the first tag of allOf gives the candidates; with neither there are none. The tag specs read it
// (STUConfigVarFindEntities), and so do the one-shot search and STUConfigVarFindEntity.
func TaggedBy(dir Directory, anyOf, allOf, noneOf []uint64) []uint32 {
	found := map[uint32]bool{}
	var order []uint32
	add := func(entities []uint32) {
		for _, e := range entities {
			if !found[e] {
				found[e] = true
				order = append(order, e)
			}
		}
	}
	for _, tag := range anyOf {
		add(dir.Tagged(tag))
	}
	if len(anyOf) == 0 && len(allOf) > 0 {
		add(dir.Tagged(allOf[0]))
	}
	var out []uint32
	for _, e := range order {
		tags, known := dir.TagsOf(e)
		if !known {
			continue
		}
		keep := true
		for _, tag := range allOf {
			keep = keep && tags[tag]
		}
		for _, tag := range noneOf {
			keep = keep && !tags[tag]
		}
		if keep {
			out = append(out, e)
		}
	}
	slices.Sort(out)
	return out
}

// PlayerFlag is the filter flag of a hero body (m_acceptBitmask = 1 of a filter); a body carries its team's flag besides (0x800000 shifted
// left by the team: the pawn flags).
const PlayerFlag uint32 = 1

// FlagDirectory is a world that knows the filter flags of the bodies of the match: a filter with m_acceptBitmask keeps the entities that
// carry one of its flags, and a tag spec that names no tag but such a filter is every body that does (a control point's lists of the
// players in its reach).
type FlagDirectory interface {
	// WithFlags are the entities that carry any of the flags in mask, in entity order.
	WithFlags(mask uint32) []uint32
	// FlagsOf are an entity's flags; 0 for one that is no body.
	FlagsOf(entity uint32) uint32
}

// FlagIndexWorld is a world that is no FlagDirectory (a list it keeps may hold what is no body, which passingMasks would drop) but
// finds bodies by their flags through the match, as the client's tag spec and entity search do in whatever entity's graph asks.
type FlagIndexWorld interface {
	FlagIndex() (FlagDirectory, bool)
}

// FlagDirectoryOf is the directory a world finds bodies by flags through: the world itself when it is one, else its FlagIndex.
func FlagDirectoryOf(w World) (FlagDirectory, bool) {
	if dir, ok := w.(FlagDirectory); ok {
		return dir, true
	}
	if i, ok := w.(FlagIndexWorld); ok {
		return i.FlagIndex()
	}
	return nil, false
}

// Tagger is a world that lets a graph give an entity target tags (an ApplyTargetTags state) while the state is on.
type Tagger interface {
	AddTags(entity uint32, tags []uint64)
	RemoveTags(entity uint32, tags []uint64)
}

// Pawn is a hero's body as the target searches see it: who it is, its team, where its feet are and the filter flags a search
// tests (a player carries 0x800000 shifted left by its team: attackers, team 1, 0x1000000).
type Pawn struct {
	Entity   uint32
	Team     int
	Position expr.Vec3
	Flags    uint32
	// Parent is the entity the body stands on and is carried by (its movement state's parent): the riders of a lift.
	Parent uint32
	// Tags are the target tags the body carries (a hero's body carries the names' HeroTag).
	Tags []uint64
	// Radius and Height are the body's upright capsule (query.Facts: feet to top, the radius round its segment); 0 Height: none
	// known, and a search measures the body at a point (nodes.pawnTargets).
	Radius, Height float64
}

// RouteResetter is a route world that can put its entity back to the start of its route for the next walk (STUStatescriptActionRestartParametricMovers): the next
// route state that begins starts from the distance 0, whatever the progress variable holds.
type RouteResetter interface {
	ResetRoute()
	TakeReset() bool
}

// RouteRestarter is a route resetter that can put its entity at a distance along its route instead of its start (STUStatescriptActionRestartParametricMovers's
// m_initialDestination, the payload's 0x1225 n103 #12648): the next route state that begins starts from ResetDistance.
type RouteRestarter interface {
	ResetRouteTo(distance float32)
	ResetDistance() float32
}

// RouteJumper is a route world whose entity can be put a distance along its route: the route state on takes it on its next
// tick and writes it where it writes its own walk (the progress variable, the distance marker), so the graph reads it as a walk that
// got there. What it passes on the way is not told. A test's fast forward over a push it does not judge.
type RouteJumper interface {
	TakeJump() (float32, bool)
}

// PawnFinder is a world that knows the bodies of the match: the TrackTargets states search them.
type PawnFinder interface {
	Pawns() []Pawn
}

// MapEntityFinder is a PawnFinder that also knows the map's objects that stand, with their tags and places (Flags 0, Team
// -1, no Parent). TrackTargets states find them by their filter: a control point's search for tag 0x302 finds its ring.
type MapEntityFinder interface {
	MapEntities() []Pawn
}

// RouteEvent is an event waypoint of a route: the distance along the route, and the waypoint's entity.
type RouteEvent struct {
	Distance float32
	Entity   uint32
}

// RouteWorld is a world whose entity moves along a route (a payload): the route's length and checkpoints, the waypoints that send
// events, and where the entity is now.
type RouteWorld interface {
	// RouteLength is the length of the entity's route.
	RouteLength() float32
	// PhaseDistance is the distance along the route at which a phase starts, or with end the one at which it ends; false
	// for an end the route does not have.
	PhaseDistance(phase int, end bool) (float32, bool)
	// PhaseEnds are the ends of the phases in order: the checkpoints of the escort bar.
	PhaseEnds() []float32
	// RouteEvents are the event waypoints, in route order.
	RouteEvents() []RouteEvent
	// RoundStart is the least distance the entity may roll back to: where the round put it, which the graph's own latest
	// write to variable 0x1DF tells. seen is the variable's value now. When it is what WroteDistance reported last, a
	// movement state wrote it, and the bound stays.
	RoundStart(seen float32) float32
	// WroteDistance tells the world that a movement state just wrote this value to the variable.
	WroteDistance(distance float32)
	// Distance is how far along its route the entity is; Advance puts it at a distance.
	Distance() float32
	Advance(distance float32)
}

// RouteEventFloor is a route world that keeps, across the movement states of its entity, the farthest event waypoint the entity
// passed since the round placed it: the states never roll it back past that. USER-APPROVED RETAIL BEHAVIOUR (2026-11-12), not
// file-derived: "the payload never rolls back past the farthest checkpoint/route event passed this round" (the C++ server's docs/
// payload.md 23.4, HYPOTHESIS there). Neither graph 0x1225 (n8 rolls back at -0.3 * 0x25C7 with no condition on the distance)
// nor the client holds the rule: the client's STUStatescriptStateParametricMoveTo (vt 0x2670a38) keeps the base state's
// begin/end/update slots (0x1ce5640), so its walk is server-only code.
type RouteEventFloor interface {
	// PassedEvent tells the world the entity passed the event waypoint at distance.
	PassedEvent(distance float32)
	// EventFloor reports the farthest event waypoint and whether a waypoint has been passed.
	EventFloor() (float32, bool)
}

// LiveVars is a world whose other entities' variables can change while a state reads them (another component's). A
// world without it has only fixed ones (the ruleset keys a partner names).
type LiveVars interface {
	EntityVarLive(entity uint32) bool
}

// SetVersioned is a world whose entity set changes while graphs run; the number is another one after every entity that
// comes or goes. States that ask EntityValid are evaluated again once per change, as by the client's watch on global
// variable 0 (registered at 0xce4a60; 0xbdba60 to 0x1b72c10). In any other world the set counts as fixed.
type SetVersioned interface {
	EntitySetVersion() uint64
}

// BaseWorld is a World of nothing: the hero and mode of the owner only.
type BaseWorld struct {
	Hero, Mode uint64
	// Rules has the defaults of the rulesets (graph.Store.Rulesets); nil: no ruleset key has an answer.
	Rules *rulesets.Table
	Warn  *expr.Warner
	// NoAsked leaves the asked classes to Native, as before they were modelled (expr.Asker).
	NoAsked bool
	// Roster is the hero roster the world's graphs ask (HeroRoster): the client answers STUConfigVarGetHeroGameplayEntityDef (0xce7b80: the hero
	// record's +0x28) and STUConfigVarGetAllPlaytestReadyHeroes the same for every entity's graphs, a hero body's, a bot's, a made entity's, the
	// mode's; nil: the world does not know.
	Roster HeroRoster
	// Trained answers the training gate (TrainingGate) for the world's graphs: whether the accounts the world plays for have done
	// the Tutorial (the profile's flag the lobby sends as 24300 +0x79). Nil: done, as for an offline world or a world of no player.
	Trained func() bool
	// Instance is the instance byte of 20300 +0x78 (1 unranked, 9 ranked) for InstanceTypeClass; nil answers false.
	Instance func() int
}

// HeroBody implements HeroRoster through Roster; a world without one does not know.
func (w *BaseWorld) HeroBody(hero uint64) (uint64, bool) {
	if w.Roster == nil {
		return 0, false
	}
	return w.Roster.HeroBody(hero)
}

// RosterHeroes implements HeroRoster through Roster.
func (w *BaseWorld) RosterHeroes() (expr.Array, bool) {
	if w.Roster == nil {
		return nil, false
	}
	return w.Roster.RosterHeroes()
}

// Asks implements Asked.
func (w *BaseWorld) Asks() bool { return !w.NoAsked }

// Setting implements Asked: the ruleset's default of the key for the hero and mode, nil when no schema has it.
func (w *BaseWorld) Setting(key int) expr.Value { return w.Ruleset(key) }

// GameMode implements Asked.
func (w *BaseWorld) GameMode() uint64 { return w.Mode }

// Fact implements Asked: a world of nothing knows no entity.
func (w *BaseWorld) Fact(string, uint32, expr.Config, *Instance) (expr.Value, bool) {
	return nil, false
}

func (w *BaseWorld) Ruleset(key int) expr.Value { return w.Rules.Default(key, w.Hero, w.Mode) }

// RulesetFor is the ruleset default of key for another hero in the world's mode (0 = an entity without a hero: the mode's
// schemas only), for InstanceContext.EntityRuleset.
func (w *BaseWorld) RulesetFor(key int, hero uint64) expr.Value {
	return w.Rules.Default(key, hero, w.Mode)
}

func (w *BaseWorld) EntityVar(entity uint32, id int) expr.Value { return nil }

func (w *BaseWorld) EntityValid(entity uint32) bool { return false }

func (w *BaseWorld) Position(entity uint32) expr.Vec3 { return expr.Vec3{} }

func (w *BaseWorld) MoveToward(target expr.Vec3, step float64) bool { return true }

func (w *BaseWorld) Cast(origin, direction expr.Vec3, length float64, filter uint64) (expr.Vec3, expr.Vec3, bool) {
	return expr.Vec3{}, expr.Vec3{}, false
}

// TagSpecClass is a tag spec (STUConfigVarFindEntities): the entities that carry any of m_acceptTargetTags, all of m_requireTargetTags and none of
// m_rejectTargetTags, through its m_filter.
const TagSpecClass = "STUConfigVarFindEntities"

// TagSpecEntities resolves a tag spec in the world of an instance (package nodes sets it: nodes.tagSpecEntities); false when the
// world does not know its entities.
var TagSpecEntities func(instance *Instance, spec data.Object) ([]uint32, bool)

func (w *BaseWorld) Native(cfg expr.Config, instance *Instance) expr.Value {
	class, _ := cfg["$"].(string)
	switch class {
	case TrainingGate:
		return w.Trained == nil || w.Trained()
	case InstanceTypeClass:
		if w.Instance == nil {
			return false
		}
		kind, ok := instanceTypes[w.Instance()]
		return ok && kind == data.Int(cfg["m_instanceOfType"])
	case "STUConfigVarGetAutoBalanceScalar":
		// the slope reading (0xccdf50): the world's object (world vt+0x240, IsA 0x2d16760, then 0xd9ba60) gives its float at
		// +0x170; without it the constant at 0x25f5a48, 0.5, and it succeeds (al=1). The server models no such object
		// (HYPOTHESIS: a payload's, so every non-payload world reads 0.5; mapobjs answers a cart 0.5 too), so 0.5.
		// It feeds the respawn time: 0F4A n547 holds the mode's AutoBalanceScalar 0x71A5 from it, 0C8E n84 holds 0x2567 =
		// 0x2567 + clamp((0x71A5 or this - 0.5)*(+-2)*0x231A, 0, 0x231A), and the wait 0C8E n140 (timeout 0x2567) sends 0x640;
		// null left a dead body dead, so e.g. Symmetra's volley (157C n93 currentHealth > 0 -> n85) never fired.
		return expr.F32(0.5)
	case WorldObjectIndexClass:
		// STUConfigVarGetWinningTeam (0xcd7da0): the same world object (world vt+0x90, then 0xd9ba60) gives its int at +0x168, watched; without it
		// -1 (al=1). The server models no such object (HYPOTHESIS, as the slope reading above), so -1. 0x13C1 n504 / 0x0C90 n547
		// (server-only "Hold a value") hand it to code as identifier 0x3087 beside the team.
		return -1
	case ServerClass:
		return true
	case SnapshotIntervalClass:
		return expr.F32(SnapshotIntervalSeconds)
	case expr.LocalViewClass:
		// GetLocalPlayerPossessedView (0x936bf0) starts from ctx vt+0x40, the local player, and with none fails with no value. Only a
		// body's world stands for a client (its owner's: driver.BodyWorld answers it); a map object's, the mode's or a made entity's
		// world on the server has no local player, so no value, quietly (STUConfigVarGetLocalPlayerPossessedViewTeam, the view's team, reads it: graph 0x0FA8 n6).
		return instance.AnswerNone()
	case TagSpecClass:
		// a tag spec read as a value (0C7A n10/n160/n162/n300/n309 ArrayAdd/0A6BE10E/4C3509FB, the mode's 0F4A): its slot 4 is
		// the shared list evaluator 0x1b781a0, which fills a list through the class's slot 7 (vt+0x38, the tagged entities,
		// stock tag-spec value 0xcde880) and always writes it (0xf638a0), an empty list too. Unanswered, the census read null.
		if instance != nil && TagSpecEntities != nil {
			if found, ok := TagSpecEntities(instance, cfg); ok {
				out := expr.Array{}
				for _, e := range found {
					out = append(out, expr.Entity{ID: e})
				}
				return out
			}
		}
	case ModelReadyClass:
		// the client's 0xcde3d0 always writes: true for an entity it has none of or one without a model component (component
		// 4: presence bit 4 of word 0, 0x1aebb30), false only when the model's +0x1b8 is null while +0x370 is set (0xcde6d5..
		// 0xcde6e9). HYPOTHESIS that this is a model whose resource is still pending (the server holds every model), so
		// true. Unanswered, Lucioball's mode graph 0F9D n404 read null of the ball (#8153) every frame (nl4 e2e census)
		return true
	case HeroSelectHeldClass:
		return false
	case CompetitiveClass:
		// the client's evaluator 0xcdd1d0 reads the game ruleset's key 0x2548 through 0xd9d2c0 (the lobby's overrides, then the
		// mode's ruleset): the world that runs the graph knows those (its Ruleset), whichever world it is
		if instance != nil && instance.Comp != nil {
			if rules, ok := instance.Comp.World.(interface{ Ruleset(int) expr.Value }); ok {
				return rules.Ruleset(competitiveRules)
			}
		}
		return w.Ruleset(competitiveRules)
	case GameModeClass:
		// GetGameMode is a world fact, the same whichever world asks: the match's mode (MEASURED as the client's for a
		// player's own body, driver.BodyWorld). Map objects 0x0BF9 ask it too; there it was null (cn3 census: 13 reads)
		if w.Mode != 0 {
			return expr.Asset{GUID: w.Mode}
		}
		return nil
	case "STUConfigVarIsGameModeLegacy", "STUConfigVarIsInternalBuild":
		// constant evaluators, whichever world asks: STUConfigVarIsGameModeLegacy always answers false, STUConfigVarIsInternalBuild (is the
		// platform a console, 0xcef730) writes false and succeeds
		return false
	}
	if v, ok := arrayNative(class, cfg, instance); ok {
		return v
	}
	var names *expr.Names
	if instance != nil && instance.Comp != nil {
		names = instance.Comp.names
	}
	if instance != nil {
		instance.answeredDefault = true
	}
	return names.DefaultNative(cfg, w.Warn)
}

func (w *BaseWorld) SendMessage(target uint32, message uint64, params *Params, sender uint32) {
	w.Warn.Once(fmt.Sprintf("message%X", message), "game message %X to %08X is not delivered", message, target)
}

// ServerClass (STUConfigVarAllPlayersLoadedMap) is a condition with no fields and no client evaluator (stock.csv: STU descriptor only, no runtime
// record), so only the game's server ever evaluated it. One class has one evaluator, so it answers the same in every world:
// true, the server (INFERRED, main's serverClass). Its readers: the tutorial body graph 0x91B n4 (send 0x1DB to the mode, which
// the client never sends) and every mode graph's stage-0 rule "All Slots Filled" (0xF4A/0x29A6 n7, 0xEC2 n8, 0xD0B n238,
// 0xF60 n269, 0xF73 n211, 0xF9D n172, 0x112A n118, 0x1A59 n224), each "this && both teams full (STUConfigVarIsGameModeTeamFull) -> next stage".
const ServerClass = "STUConfigVarAllPlayersLoadedMap"

// SnapshotIntervalClass (STUConfigVarGetGameInfoSnapshotInterval, no fields) has no client evaluator either (the base STUConfigVar,
// whose getter 0x93ca10 gives no value): a server-only number. Its one reader is the Wait n3 of graph 0x11A6 (timeout 0x300E ? 0 :
// this), the loop that repeats the server-only round change event n1/n7/n10/n11 while the match plays. Read as 0 it ran about 500
// events in one tick at stage 3, and the drain's 1000-event stop (0x1B921F0, Instance.drain) took the whole instance down, with its
// n8/n9 stack of IsContested (0x8A4, a synced variable the objective HUD graphs 0xD4B and 0xFEF read) for the rest of the match
// (live 2026-11-28: every match, at stage 3; about 10000 record lines a night). The stock drain stops a 0 s loop too, so the
// retail value is above 0; which value is not known (HYPOTHESIS: a period in seconds). The events it repeats reach no client.
const SnapshotIntervalClass = "STUConfigVarGetGameInfoSnapshotInterval"

// SnapshotIntervalSeconds is what SnapshotIntervalClass answers: any value above 0 ends the loop; 30 keeps the server's record
// lines (modeEnder.MatchRecord) to two a minute.
const SnapshotIntervalSeconds = 30

// WorldObjectIndexClass is STUConfigVarGetWinningTeam (no fields): the int +0x168 of the world object 0xd9ba60 gives, -1 without one.
const WorldObjectIndexClass = "STUConfigVarGetWinningTeam"

// HeroSelectHeldClass (STUConfigVarIsProbe) is a condition with no fields: the hero select controller 0x288B n284 holds its screen
// open while it is false and the player is in a spawn room; map objects 0xCD5 n11/n13 and 0xD8E n1 keep themselves only when
// it equals their own 9127. The client has no record of its own for it: its factory climbs to the base 1482DDBB, whose
// evaluator 0x123cc10 is "xor al,al; ret" (fails, the result stays the zero value), so the client reads false. The server
// answers the client's value (agreement); what the game's server answered is not known (HYPOTHESIS: false, no data sets it).
// null read as false before (expr.Equal, Truthy), so no flow changes.
const HeroSelectHeldClass = "STUConfigVarIsProbe"

// ModelReadyClass is STUConfigVarGetEntityPhysicsIsReady {m_entity} (evaluator 0xcde3d0): a test of the entity's model component (BaseWorld.Native).
const ModelReadyClass = "STUConfigVarGetEntityPhysicsIsReady"

// CompetitiveClass (STUConfigVarUseRankedRules, evaluator 0xcdd1d0) is the game ruleset's Competitive Rules (key competitiveRules), which
// made entities' graphs (0x0029, 0x07EE, 0x0C36, 0x0D3A) read as well as the mode's.
const CompetitiveClass = "STUConfigVarUseRankedRules"

// GameModeClass (STUConfigVarGetGameMode, no fields) is GetGameMode: the match's mode asset.
const GameModeClass = "STUConfigVarGetGameMode"

const competitiveRules = 0x2548

// TrainingGate is asked in the Practice Range, by 0x13C0 n22 (its mode) and 0x13C1 n80 (its controller). The
// client has no evaluator for it. False:
// 0x13C0 n22 launches the announcer 0xBD6 before the doors open (n24), 0x13C1 n26 states Soldier: 76 (0x6E, the Tutorial's hero)
// by 0x6FE.
const TrainingGate = "STUConfigVarAccountCompletedHeroSwitchTraining"

// InstanceTypeClass asks which kind of instance the game is (BaseWorld.Instance).
const InstanceTypeClass = "STUConfigVarIsCurrentInstanceOfType"

// instanceTypes map the instance byte of 20300 +0x78 to STUInstanceType, as 0xD9DAB0 does. Other bytes are not known
// yet and answer false.
var instanceTypes = map[int]int{9: 5, 10: 5, 11: 6, 12: 6}

// Handler runs an action, condition or entry node now and reports whether it took a path. caller is the state whose
// plug walk reached a condition (nil for an action).
type Handler func(inst *Instance, node *graph.Node, caller *State) bool

// StateFactory makes the behaviour of a state of a node class.
type StateFactory func(s *State) Hooks

// Registry is the runtime's node classes: the factories of the state classes and the handlers of actions, conditions
// and entries. package nodes fills one; a duplicate registration is a bug and panics at startup.
type Registry struct {
	states   map[string]StateFactory
	handlers map[string]Handler
	// stubs are classes registered with the base behaviour only (a presentation state, an action that follows m_outPlug):
	// named, not modelled. The implementation list (cmd/covdump) reads them.
	stubs map[string]bool
}

// Entry classes run at Init (EntryClientOnlySharedVars agrees too), the entry class of game messages, and
// EntryPlayScript, which never runs at Init: a PlayScript launch runs it with the launch's parameters and sender.
const (
	entryClass        = "STUStatescriptEntry"
	entryClassOther   = "STUStatescriptEntryClientOnlySharedVars"
	messageEntryClass = "STUStatescriptEntryGameMessage"
	playEntryClass    = "STUStatescriptEntryPlayScript"
)

func isEntryClass(class string) bool { return class == entryClass || class == entryClassOther }

// NewRegistry is a registry that has the handlers of the plain entry classes.
func NewRegistry() *Registry {
	r := &Registry{states: map[string]StateFactory{}, handlers: map[string]Handler{}, stubs: map[string]bool{}}
	r.Handler(runEntry, entryClass, entryClassOther)
	return r
}

// State registers the factory of state classes.
func (r *Registry) State(factory StateFactory, classes ...string) {
	for _, class := range classes {
		if _, dup := r.states[class]; dup {
			panic("runtime: state class " + class + " is registered twice")
		}
		r.states[class] = factory
	}
}

// Replace changes the factory of state classes that are registered already: a test that needs an older or plainer
// class than the one nodes gives.
func (r *Registry) Replace(factory StateFactory, classes ...string) {
	for _, class := range classes {
		r.states[class] = factory
	}
}

// Classes are the node classes that have a state factory or a handler, in order.
func (r *Registry) Classes() []string {
	seen := map[string]bool{}
	var out []string
	for c := range r.states {
		seen[c] = true
		out = append(out, c)
	}
	for c := range r.handlers {
		if !seen[c] {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// Factory is the factory of a state class, nil when none is registered: a test that wraps a class.
func (r *Registry) Factory(class string) StateFactory { return r.states[class] }

// HandlerOf is the handler of a node class, nil when none is registered: owdump's class and hero reports name its code.
func (r *Registry) HandlerOf(class string) Handler { return r.handlers[class] }

// Handler registers the handler of node classes.
func (r *Registry) Handler(h Handler, classes ...string) {
	for _, class := range classes {
		if _, dup := r.handlers[class]; dup {
			panic("runtime: node class " + class + " has two handlers")
		}
		r.handlers[class] = h
	}
}

// MarkStub records registered classes whose behaviour is the base one only (what the runtime does unmodelled).
func (r *Registry) MarkStub(classes ...string) {
	for _, class := range classes {
		r.stubs[class] = true
	}
}

// Stub reports whether a class was registered as a stub (MarkStub).
func (r *Registry) Stub(class string) bool { return r.stubs[class] }

// Models reports whether the registry has a behaviour for a node class: a state factory, or a handler of actions, conditions and
// entries.
func (r *Registry) Models(class string) bool {
	_, state := r.states[class]
	_, handler := r.handlers[class]
	return state || handler
}

func runEntry(inst *Instance, node *graph.Node, caller *State) bool {
	return inst.Follow(node, "m_outPlug", nil)
}
