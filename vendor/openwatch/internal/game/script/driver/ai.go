// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// AIHooks is what the match gives the script of a bot's controller for the AI states (after commit
// c6a7e5c6 internal/game/script/driver/ai.go). Request nil is a world with no AI: its AI states are plain.
type AIHooks struct {
	// Request is told the AI states that are on (nodes.AIState). It may write the state's outputs and raise its events through
	// the request.
	Request func(s nodes.AIState, on bool)
	// Classes, when set, names the classes of AI state Request takes: a state of another class runs as in a world with
	// no AI, its config not evaluated. Nil: every class.
	Classes func(class string) bool
	// Hint is the entity of the map's AI hint point an identifier names (the config var of the role ai.config.hint_entity);
	// false for an identifier no hint point of the map has.
	Hint func(identifier uint64) (uint32, bool)
	// Place is where an entity the AI names stands (a hint point, the controller's pawn); false for one it does not know.
	Place func(entity uint32) (expr.Vec3, bool)
	// Pools are the health of an entity the AI names (the controller's pawn: the patrol 0xB8E n7 runs its behaviour while
	// the pawn's health, STUConfigVarGetEntityCombinedHealth, is above 0); false for one it does not know.
	Pools func(entity uint32) (Pools, bool)
	// Movement supplies the controlled pawn's state to controller graphs.
	// A controller has no mover of its own; TrackMovement names its pawn.
	Movement func(entity uint32) (nodes.Movement, bool)
	// Stop clears the current route when a controller executes StopPathing.
	Stop func()
	// FireTarget is the entity a controller's AI fire control (component 70, STUAITargetingComponent) holds in a slot
	// (expr.FireTargetClass, comp +0x258 entries of 0x18 bytes, +0xC slot, +0x10 entity; no entry
	// the invalid id); target 0 is an empty slot; false for an entity it does not know.
	FireTarget func(entity uint32, slot int) (uint32, bool)
	// Record says whether a controller's AI fire control holds a record of a target (expr.AIRecordAsker: component 70's
	// table at +0x98), of any target for target 0; false known for an entity it does not know.
	Record func(entity, target uint32) (held, known bool)
	// Sight answers the authored AICanSeeTarget condition from the host's
	// perception records (or its visibility query), separately from target ownership.
	Sight func(perceiver, target uint32) (seen, known bool)
	// Engine is the AI engine of the controller the world runs (Controller), whose counts of failed ways answer
	// PathFindFailuresClass and PathFollowFailuresClass of it; nil: none.
	Engine     *AIEngine
	Controller uint32
	// Difficulty is the identifier of the difficulty the AI plays at (expr.ResourceEntityClass); 0: none.
	Difficulty uint64
	// SeenBy counts the bodies within a distance that see an entity (STUConfigVarGetNumSeenBy); nil: it has no value.
	SeenBy func(SeenByQuery) (int, bool)
	// Volume is the tactical volume a side holds nearest a place (STUConfigVarGetClosestMatchingInfluenceVolume); nil, or -1: none.
	Volume func(VolumeQuery) int
	// Navigation answers the navigation facts the controller's graphs ask (NavigationAnswer); nil: they have no value.
	Navigation AINavigation
}

// VolumeQuery is what STUConfigVarGetClosestMatchingInfluenceVolume asks: the volume nearest At with no more enemies than MostEnemies and at
// least Advantage more allies than enemies. A health pack in it takes PackBonus off its squared distance.
type VolumeQuery struct {
	At                                expr.Vec3
	MostEnemies, Advantage, PackBonus float64
	MainIsland, NoSpawns              bool
}

// SeenByQuery is what STUConfigVarGetNumSeenBy asks: who of the entity's side and of the other see it, within a distance.
type SeenByQuery struct {
	Entity                       uint32
	Allies, Enemies, ExcludeDead bool
	Within                       float64
}

const (
	seenByClass          = "STUConfigVarGetNumSeenBy"
	nextSpawnClass       = "STUConfigVarGetTimeUntilNextAllySpawn"         // seconds
	influenceVolumeClass = "STUConfigVarGetClosestMatchingInfluenceVolume" // the map volume a side holds with an advantage (AIHooks.Volume)
)

// AICanSee implements runtime.AISeer: the record of the controller's table where its engine perceives (the client's +0x90),
// else the match's hook.
func (w *BodyWorld) AICanSee(perceiver, target uint32) (bool, bool) {
	if e := w.AI.Engine; e != nil && perceiver == w.AI.Controller && e.Perceives() {
		return e.Sees(target), true
	}
	if w.AI.Sight == nil {
		return false, false
	}
	return w.AI.Sight(perceiver, target)
}

// AIRecord implements runtime.AIRecorded: the controller's table where its engine perceives, else the match's hook; false
// without one.
func (w *BodyWorld) AIRecord(entity, target uint32) (bool, bool) {
	if e := w.AI.Engine; e != nil && entity == w.AI.Controller && e.Perceives() {
		if target == 0 {
			return len(e.recordOrder) > 0, true
		}
		_, held := e.records[target]
		return held, true
	}
	if w.AI.Record == nil {
		return false, false
	}
	return w.AI.Record(entity, target)
}

// FireTarget implements runtime.FireTargeted through the match's hook; false without one.
func (w *BodyWorld) FireTarget(entity uint32, slot int) (uint32, bool) {
	if w.AI.FireTarget == nil {
		return 0, false
	}
	return w.AI.FireTarget(entity, slot)
}

var _ nodes.AIWorld = (*BodyWorld)(nil)

// TakesAI implements nodes.AIWorld: only a world the match gave an AI.
func (w *BodyWorld) TakesAI() bool { return w.AI.Request != nil }

var _ nodes.AIClassTaker = (*BodyWorld)(nil)

// TakesAIClass implements nodes.AIClassTaker: every class, or those AI.Classes names when the match set it.
func (w *BodyWorld) TakesAIClass(class string) bool {
	return w.AI.Classes == nil || w.AI.Classes(class)
}

// AIState implements nodes.AIWorld.
func (w *BodyWorld) AIState(s nodes.AIState, on bool) {
	if w.AI.Request != nil {
		w.AI.Request(s, on)
	}
}

func (w *BodyWorld) StopPathing() {
	if w.AI.Stop != nil {
		w.AI.Stop()
	}
}

// hintPoint answers the hint-entity config var where the match gave the AI its hint points; false otherwise. An identifier the
// map has no hint point of is no entity (the invalid one). HYPOTHESIS (gap-training-bots; the role's evidence): the value is the hint point's entity,
// whose place the move's target and face point read through STUConfigVarGetEntityPosition; the client's evaluator was not read.
func (w *BodyWorld) hintPoint(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if w.AI.Hint == nil || instance == nil {
		return nil, false
	}
	names := instance.Comp.Names().AI()
	id, _ := instance.Evaluate(cfg[names.HintIdentifier], nil).(expr.Asset)
	entity, ok := w.AI.Hint(id.GUID)
	if !ok {
		w.Warn.Once(names.HintEntity, "an AI hint point the map does not have")
		return expr.Entity{}, true
	}
	return expr.Entity{ID: entity}, true
}

// AIEngine is the server's side of one AI controller: the AI states its graphs have on (nodes.AIState, through AIHooks.Request)
// read as what the pawn it plays is to do now (Intent), the behaviour the engine selects among those on (Choose), and the move's
// events the walk raises (Arrived, Failed). The client has no code for these states (their classes are the shared stub, or a
// begin that only files a request with the entity's AI component: docs, training-bots section 10.1), so the reading of
// each field is the role table's (the ai family, expr.Names.AI), with its evidence. What the engine does with an intent (the
// way, the walk, the turn, the button) is the match's.
type AIEngine struct {
	// MainSlot makes slot 0 the slot the controller fights with while a state of it is on: a hero's AI holds an aim state for each of its
	// abilities (Ana's 0x0C5B: 0 her rifle at an enemy, 1 at an ally, 2 the dart, 3 the grenade, 4 Nano Boost), and the latest of
	// them was the ally's.
	MainSlot   bool
	names      expr.AINames
	on         map[[3]int]nodes.AIState
	order      [][3]int // the keys in the order their states came on
	engageSlot engageSlotLookup
	// the move (its key) and the target it was told it reached: one event per target
	arrivedKey    [3]int
	arrivedTarget expr.Vec3
	arrivedOnce   bool
	arrivedRepath int
	foundOnce     bool // PathFound's: the move, repath and target it last raised the found event for
	foundKey      [3]int
	foundRepath   int
	foundTarget   expr.Vec3
	// findFailures and followFailures are the path searches that found no way since the last that found one, and the walks
	// along a found way that gave up since the last arrival (PathFailures).
	findFailures, followFailures int
	// heading is the place the host walks the move to (Heading), wayEnd the end of the way it found for it (WayFound), each with
	// the move and repath it was for (Destination, PathDestination).
	heading, wayEnd moveMark
	// the perception table (ai_perception.go): the records by entity in the order they were made, and the last Perceive's
	// time and pawn place
	perceives   bool
	records     map[uint32]*targetRecord
	recordOrder []uint32
	perceivedAt float64
	pawnAt      expr.Vec3
	// orientations is the pawn's orientation list (ai_orientation.go), top first.
	orientations []Orientation
	// facing is the default facing record the controller's graphs write (ai_facing.go).
	facing FacingRecord
	// inertia is the controller's STUAIBehaviorComponent.m_currentScoreInertiaBonus (SetInertiaBonus): what the behaviour
	// selected now adds to its score in Choose.
	inertia float64
}

// SetInertiaBonus gives the engine its controller's inertia bonus (STUAIBehaviorComponent.m_currentScoreInertiaBonus, 0.1 on
// every controller of the data): the score the behaviour that runs gains against a challenger (nodes.PickBehaviour). An
// engine never given one keeps none.
func (e *AIEngine) SetInertiaBonus(bonus float64) { e.inertia = bonus }

// moveMark is a place the host gave for one move (its key) and repath.
type moveMark struct {
	at     expr.Vec3
	key    [3]int
	repath int
	set    bool
}

// of is the place when it was given for the move that is on now.
func (k moveMark) of(e *AIEngine) (expr.Vec3, bool) {
	move, ok := e.latest(e.names.Move)
	if !ok || !k.set || k.key != move.Key || k.repath != move.Repaths {
		return expr.Vec3{}, false
	}
	return k.at, true
}

// mark is a place given now for the move that is on; unset with none on.
func (e *AIEngine) mark(at expr.Vec3) moveMark {
	move, ok := e.latest(e.names.Move)
	if !ok {
		return moveMark{}
	}
	return moveMark{at: at, key: move.Key, repath: move.Repaths, set: true}
}

// Heading tells the engine the place its host walks the move that is on to: the move's target or the point the host solved
// its path goals at (Destination); placed false: it has none (no point fits the move's goals).
func (e *AIEngine) Heading(goal expr.Vec3, placed bool) {
	e.heading = moveMark{}
	if placed {
		e.heading = e.mark(goal)
	}
}

// Destination is the place the host walks the move that is on to (Heading); false with no move on or none given for it.
func (e *AIEngine) Destination() (expr.Vec3, bool) { return e.heading.of(e) }

// WayFound tells the engine the end of the way its host found for the move that is on (PathDestination). A search that
// finds no way and a walk that gives up drop it (Failed, FollowFailed).
func (e *AIEngine) WayFound(end expr.Vec3) { e.wayEnd = e.mark(end) }

// ClearWay forgets a stopped path without raising a failure.
func (e *AIEngine) ClearWay() { e.wayEnd = moveMark{} }

// PathDestination is the end of the way the host found for the move that is on and walks it along (WayFound); false with
// none.
func (e *AIEngine) PathDestination() (expr.Vec3, bool) { return e.wayEnd.of(e) }

// The server-only counts of an AI's failed ways: STUConfigVarAIGetNumConsecutivePathFindFailures and
// STUConfigVarAIGetNumConsecutivePathFollowFailures {m_controllerEntity}, ints. No client code: both are in no PC and the console
// registers no runtime record (expr.NoRecordClasses), so only the game's server answered them. INFERRED from their names and
// from the client's own count of the same events on the move state (: event 1, the search failed, adds one to
// m_out_numConsecutiveFailures, event 2, a way found, zeroes it): a search that finds no way adds one to the first and one
// that finds a way zeroes it; a walk that gives up adds one to the second and an arrival zeroes it. Their one graph, the
// AI's unstick behaviour 0x0C83 n5, presses its buttons while the first is at least 2 or the second at least 5.
const (
	PathFindFailuresClass   = "STUConfigVarAIGetNumConsecutivePathFindFailures"
	PathFollowFailuresClass = "STUConfigVarAIGetNumConsecutivePathFollowFailures"
)

// PathFailures are the engine's counts of failed ways (PathFindFailuresClass, PathFollowFailuresClass).
func (e *AIEngine) PathFailures() (find, follow int) { return e.findFailures, e.followFailures }

// PathFailureAnswer is the answer of either class from an engine's counts; false for any other class.
func PathFailureAnswer(class string, e *AIEngine) (expr.Value, bool) {
	find, follow := e.PathFailures()
	switch class {
	case PathFindFailuresClass:
		return find, true
	case PathFollowFailuresClass:
		return follow, true
	}
	return nil, false
}

// NewAIEngine is an engine with no state on.
func NewAIEngine(names expr.AINames) *AIEngine {
	return &AIEngine{names: names, on: map[[3]int]nodes.AIState{}}
}

// AITargetEntity is the shared target read by authored NPC controllers (1158
// n53, among others) and by their pawn through GetPrimaryPossessorEntity.
const AITargetEntity = 1650

// PublishTargetSlot keeps the controller's shared target and its target-change message consistent. Target scoring is a server service;
// these are the two interfaces the original graphs consume, independent of the pawn's type. The message names the fire-control slot that
// changed (0x0C6F n16, 0x0BBB n41 and n43, 0x0D9F n3).
func (e *AIEngine) PublishTargetSlot(comp *runtime.Component, sender, target uint32, slot int) {
	comp.Set(AITargetEntity, expr.Entity{ID: target})
	e.NotifyTargetSlot(comp, sender, target, slot)
}

// NotifyTargetSlot sends a slot change without replacing the controller's shared attack target.
func (e *AIEngine) NotifyTargetSlot(comp *runtime.Component, sender, target uint32, slot int) {
	comp.SendMessage(e.names.TargetMessage, &runtime.Params{ByID: map[int]expr.Value{
		e.names.TargetFlag: float64(slot), e.names.TargetEntity: expr.Entity{ID: target},
	}}, sender)
}

// engageState is the engage state the controller fights with: the latest that is on, and with MainSlot the latest of fire-control
// slot 0 when one is on.
func (e *AIEngine) engageState() (nodes.AIState, bool) {
	if e.MainSlot {
		for i := len(e.order) - 1; i >= 0; i-- {
			if s := e.on[e.order[i]]; s.Kind == e.names.Engage && int(expr.Float(s.Fields[e.names.EngageSlot])) == 0 {
				return s, true
			}
		}
	}
	return e.latest(e.names.Engage)
}

type engageSlotLookup struct {
	fields         map[string]expr.Value
	key            [3]int
	cached, active bool
}

// Request implements AIHooks.Request.
func (e *AIEngine) Request(s nodes.AIState, on bool) {
	if s.Class == AimBallisticClass { // its role names it a plain request, and it takes a target and fires as AimRotate and AimLead do
		s.Kind = e.names.Engage
	}
	e.orient(s, on)
	e.facing.File(s, on)
	if slot := &e.engageSlot; slot.cached {
		engage := on && s.Kind == e.names.Engage
		if engage && slot.active && slot.key == s.Key {
			slot.fields = s.Fields
		} else if engage || slot.active && slot.key == s.Key {
			*slot = engageSlotLookup{}
		}
	}
	if !on {
		delete(e.on, s.Key)
		e.order = slices.DeleteFunc(e.order, func(k [3]int) bool { return k == s.Key })
		return
	}
	if _, was := e.on[s.Key]; !was {
		e.order = append(e.order, s.Key)
	}
	e.on[s.Key] = s
}

// latest is the state of a kind that came on last; false for none.
func (e *AIEngine) latest(kind string) (nodes.AIState, bool) {
	for i := len(e.order) - 1; i >= 0; i-- {
		if s := e.on[e.order[i]]; s.Kind == kind {
			return s, true
		}
	}
	return nodes.AIState{}, false
}

// Choose selects the behaviour the engine picks among those on (nodes.PickBehaviour: the highest score whose conditions
// hold, the running one's raised by the inertia bonus) and deselects the one it replaces: the behaviour's events 2 and 1, as
// the client's handler takes them (2: runs m_behaviorActiveSubgraph; 1: the subgraph ends, then
// m_onBehaviorDeactivated, and clears STUAIBehaviorComponent +0xD0).
func (e *AIEngine) Choose() {
	var behaviours []nodes.AIState
	for _, k := range e.order {
		if s := e.on[k]; s.Kind == e.names.Behaviour && s.Event != nil {
			behaviours = append(behaviours, s)
		}
	}
	best, ok := nodes.PickBehaviour(behaviours, e.names.Behaviour, e.inertia)
	for _, s := range behaviours {
		if expr.Truthy(s.Fields[nodes.BehaviourSelected]) && (!ok || s.Key != best.Key) {
			s.Fields[nodes.BehaviourSelected] = false
			s.Event(nodes.BehaviourDeselect)
		}
	}
	if ok && !expr.Truthy(best.Fields[nodes.BehaviourSelected]) {
		best.Event(nodes.BehaviourSelect)
		if s, still := e.on[best.Key]; still { // the request's fields were evaluated before the select
			s.Fields[nodes.BehaviourSelected] = true
		}
	}
}

// AIIntent is what the states that are on ask of the pawn.
type AIIntent struct {
	// Move says a move is on; Target is the place it goes to (HasTarget false: none named yet), Arrive the distance from it
	// within which the move has arrived (the client's 0.5 m when the move names none: HasArrive false).
	Move bool
	// MoveKey names the move desire that is on, Repaths how many new destinations it has asked for; GoalSeconds is its
	// m_secondsPerUpdate (the client's default and floor: moveSeconds) and GoalRefresh its m_updateDestValid.
	MoveKey     [3]int
	Repaths     int
	GoalSeconds float64
	// GoalRetrySeconds is the period between failed path attempts (m_secondsPerRepathOnFailure, moveSeconds).
	GoalRetrySeconds float64
	GoalRefresh      bool
	Target           expr.Vec3
	HasTarget        bool
	// TargetEnds says Target is a path goal's place (STUStatescriptStatePathGoal_AtTarget m_targetLoc), the place the move's path
	// ends, and not only the way it heads (STUStatescriptStatePathConstraint_TowardTarget).
	TargetEnds bool
	Arrive     float64
	HasArrive  bool
	// Aim is the way the pawn aims (an aim-along state is on: HasAim).
	Aim    expr.Vec3
	HasAim bool
	// Fire says a trigger is on while a fire request names the input to press (Input, an identifier).
	Fire  bool
	Input uint64
	// FireNeedsSight is the fire request's m_onlyIfTargetKnown (STUStatescriptStateAIFaceAim, set on all 24 of the data's): the
	// request holds only while the controller's targeting component has a target in the request's aim channel (FireChannel,
	// m_aimChannelToFace, 9999 when unset) whose record it sees. CODE: the request maker and the poll
	// keep the flag at the request's +0x2C and the channel at +0x28; the request's test (its helper
	// slot 3) is true when the flag is off, else finds the channel's target and its record in
	// the component's table (+0xA8 size, +0xB0 buckets) and asks the record's +0x90 (seen) to be non-zero.
	FireNeedsSight bool
	FireChannel    int
	// Held says an order is the top of the pawn's command slot (AIEngine.slotTop): the order's value names nothing in any
	// graph of the install (m_faceRawVel is unset in all 7 order nodes), so the pawn takes no fire from below it.
	Held bool
}

// slotTop is the top request of the pawn's command slot: among the orders, fire and face requests that are on, the highest
// priority level; an equal level goes above the earlier ones when its record says so, below them else (the stack's rule,
// runtime insertLink). false when none is on.
func (e *AIEngine) slotTop() (nodes.AIState, bool) {
	var top nodes.AIState
	var level float64
	found := false
	for _, k := range e.order {
		s := e.on[k]
		if s.Kind != e.names.Order && s.Kind != e.names.Fire && s.Kind != e.names.Face {
			continue
		}
		p, _ := s.Fields[e.names.Priority].(expr.Priority)
		if !found || p.Level > level || (p.Level == level && p.Above) {
			top, level, found = s, p.Level, true
		}
	}
	return top, found
}

// FaceVector returns the direction of the pawn's winning unbased FaceVector request (0x0BBB n21).
func (e *AIEngine) FaceVector(pawn uint32) (expr.Vec3, bool) {
	s, ok := e.slotTop()
	if !ok || s.Kind != e.names.Face || expr.ToEntity(s.Fields["bodyEntity"]) != pawn || expr.ToEntity(s.Fields["baseEntity"]) != 0 {
		return expr.Vec3{}, false
	}
	v, ok := s.Fields["vectorPS"].(expr.Vec3)
	return v, ok && (v.X != 0 || v.Z != 0)
}

// Engage is the engage state that is on (role ai.engage): the input it presses while a target is held and the distance a foe
// is taken within; false when none is on or it names no input.
func (e *AIEngine) Engage() (input uint64, within float64, ok bool) {
	s, on := e.engageState()

	if !on {
		return 0, 0, false
	}
	id, named := s.Fields[e.names.EngageInput].(expr.Asset)
	if !named {
		return 0, 0, false
	}
	return id.GUID, expr.Float(s.Fields[e.names.EngageRange]), true
}

// EngageFire is the latest aiming request's attack input when its authored
// distance, fire condition and suspension permit it.
func (e *AIEngine) EngageFire(distance float64) (uint64, bool) {
	s, found := e.engageState()
	input, ok := s.Fields[e.names.EngageInput].(expr.Asset)
	if !found || !ok || e.Blocked(input.GUID) || distance > engageReach(s, e.names.EngageRange) {
		return 0, false
	}
	if s.Read != nil {
		if distance < expr.Float(s.Read("m_minRange", 0, nil)) {
			return 0, false
		}
		if condition := s.Read("m_extraFireCondition", 0, nil); condition != nil && !expr.Truthy(condition) {
			return 0, false
		}
	}
	return input.GUID, true
}

// Engagement is one engage state that is on (role ai.engage, or a class of its kind such as ai.engage_lead): the input it
// presses while its controller holds a target within Within of the pawn.
type Engagement struct {
	Input  uint64
	Within float64
	// Epsilon is the state's m_targetAngleEpsilonRadians (STUStatescriptStateAimBase) and EpsilonSet whether the node sets it:
	// the press waits until the pawn's aim is within that angle of where it aims (AimTolerance). The data's 82 aim states set
	// it on 7: 0.034 on 0x08F2, 0x0DF0 and 0x0EA2 n19, 0.5235 on n20 of the same three graphs, 0.05235 on 0x00CE n5.
	Epsilon    float64
	EpsilonSet bool
	// MinRange is the state's m_minRange: no press while the target is nearer (EngageFire's test); 0 where the node leaves it
	// unset (8 on 0x0C7C n17).
	MinRange float64
	// Slot is the state's fire-control slot (m_targetingID): whose target it is for.
	Slot int
	// Withheld is true while the state's m_extraFireCondition is set and false (EngageFire's test): the Heavy Assault's aim
	// states 0x1251 n26 / n29 name global #9134.
	Withheld bool
}

// Engages are all the engage states that are on and name an input, oldest first. A controller can hold several at once: the
// turret controller 0x0070 runs n4 (STUStatescriptStateAimRotate, bots.fire_input 0x23A, 40 m) beside n5 (STUStatescriptStateAimLead, 0x250, 40 m), Torbjorn's
// AI 0x0C7C n14 (0x23A, 60 m) beside n19 (0x1F8A, 8 m); each presses its own input, so none hides another (as Engage's latest
// alone did: the turret's n5 hid n4's fire input). Made controllers press the definition's logical fire buttons. A filler keeps the
// latest state alone (Engage): a hero AI's paired primary/secondary states (Moira 0x23A / 0x250) are alternatives, and pressing
// both lost Moira's heal (TestVsAIMoiraAndEchoFillersFight); which one the engine picks is not derived (OPEN).
// An input a false hint holds released (Blocked) is left out: the engine does not press it.
func (e *AIEngine) Engages() []Engagement {
	var out []Engagement
	for _, g := range e.engagements() {
		if !e.Blocked(g.Input) {
			out = append(out, g)
		}
	}
	return out
}

// Blocked reports whether an input hint (STUStatescriptStateSuspendAIFiring) holds all inputs (m_suspendAll) or a named
// input (m_forWeapon) released. The data states the rule: the turret controllers hold one on the fire input 0x23A
// (m_suspendAll 0, m_onEntity the owner) from their entry until their pawn is fully deployed (Symmetra's sentry 0x0191 n8,
// aborted by n28 once the pawn's #639 >= 1; Torbjorn's turret 0x0070 n12, aborted by n35), so a turret in flight or still
// unfolding does not fire. The class has no client code (the shared AI stub), so what holding means, no press of that input,
// is the name's (INFERRED).
func (e *AIEngine) Blocked(input uint64) bool {
	if e.names.Hint == "" {
		return false
	}
	for _, k := range e.order {
		s := e.on[k]
		if s.Kind != e.names.Hint {
			continue
		}
		if expr.Truthy(s.Fields[e.names.HintAllow]) {
			return true
		}
		if id, ok := s.Fields[e.names.HintInput].(expr.Asset); ok && id.GUID == input {
			return true
		}
	}
	return false
}

// engagements are the engage states that are on and name an input, oldest first, blocked or not.
func (e *AIEngine) engagements() []Engagement {
	var out []Engagement
	for _, k := range e.order {
		s := e.on[k]
		if s.Kind != e.names.Engage {
			continue
		}
		if id, named := s.Fields[e.names.EngageInput].(expr.Asset); named {
			g := Engagement{Input: id.GUID, Within: engageReach(s, e.names.EngageRange), Slot: int(expr.Float(s.Fields[e.names.EngageSlot]))}
			if s.Read != nil {
				if v := s.Read(aimEpsilonField, 0, nil); v != nil {
					g.Epsilon, g.EpsilonSet = expr.Float(v), true
				}
				g.MinRange = expr.Float(s.Read("m_minRange", 0, nil))
				if condition := s.Read("m_extraFireCondition", 0, nil); condition != nil && !expr.Truthy(condition) {
					g.Withheld = true
				}
			}
			out = append(out, g)
		}
	}
	return out
}

// aimEpsilonField is STUStatescriptStateAimBase's angle gate (Engagement.Epsilon).
const aimEpsilonField = "m_targetAngleEpsilonRadians"

// aimToleranceDefault is cos 10 degrees, 0.98480773: the tolerance the targeting
// component's factory stores when the cosine of the angle it is given is not positive.
const aimToleranceDefault = float32(0.98480773)

// AimTolerance is the cosine an engage state's aim must reach before it presses. CODE, the 's factory
// (the PC build lacks it): the fire-control record's +0x8C takes cosf of the angle (the import named by
// its NID), or cos 10 degrees when that cosine is not positive (vcmpltss 0 < cos, vblendvps). INFERRED, two points the client
// does not show: that the angle is m_targetAngleEpsilonRadians (the state's begin that passes it is in neither build), and
// what an unset epsilon passes, taken as the factory's own 10 degrees (A1: cos 0 = 1, an exact aim, cannot be what an unset
// field means). The Archives units' aim states leave it unset (the Trooper's 0x11E3 n29, the Heavy Assault's 0x1251 n26 and
// n29, the Eradicator's 0xD9F n31).
func (g Engagement) AimTolerance() float32 {
	if !g.EpsilonSet {
		return aimToleranceDefault
	}
	if c := cosf(float32(g.Epsilon)); 0 < c {
		return c
	}
	return aimToleranceDefault
}

// engageReach is the distance an engage state takes a foe within: its maxRange. RECONSTRUCTION: for a state whose node leaves
// maxRange unset (the field is null, 6 of the install's aim states) the data gives no number and the state has no client code, so
// no distance limit is the reading it rests on: 0xD9F n29, the only aim state an Eradicator's combat graph turns on, is such a
// state, and the 2019 recording shows Eradicators firing at range, which a reach of 0 would never allow.
func engageReach(s nodes.AIState, field string) float64 {
	v, set := s.Fields[field]
	if !set {
		return math.Inf(1)
	}
	return expr.Float(v)
}

// EngageReach is the widest distance of the engage states that are on (Engages): how far a controller takes a target; false
// when none is on.
func (e *AIEngine) EngageReach() (float64, bool) {
	all := e.engagements() // a blocked input still takes its target: only the press waits
	reach := 0.0
	for _, g := range all {
		reach = max(reach, g.Within)
	}
	return reach, len(all) > 0
}

// EngageSlots are the fire-control slots of the engage states that are on, each once, oldest first.
func (e *AIEngine) EngageSlots() []int {
	var slots []int
	for _, g := range e.engagements() { // a blocked input still takes its target: only the press waits
		if !slices.Contains(slots, g.Slot) {
			slots = append(slots, g.Slot)
		}
	}
	return slots
}

// EngageSlot is the fire-control slot of the latest engage state that is on (its m_targetingID, ExprNames EngageSlot: 0 when the
// node leaves it unset); false when none is on.
func (e *AIEngine) EngageSlot() (int, bool) {
	slot := &e.engageSlot
	if !slot.cached && len(e.order) != 0 {
		s, active := e.engageState()
		*slot = engageSlotLookup{fields: s.Fields, key: s.Key, cached: true, active: active}
	}
	if !slot.active {
		return 0, false
	}
	return int(expr.Float(slot.fields[e.names.EngageSlot])), true
}

// KeepsTarget reports whether a state that is on names the entity the controller holds for the engine's target pick (STUStatescriptStateTargetSelectorScriptedBonus
// m_forEntity = the target variable 0x0218: turrets 0x0070 n40, 0x0191 n33, B.O.B. 0x153A n21, all under the controller's first
// stage with m_scriptedModifier 11; 31 of the install's 59 name that variable, the rest other entity variables). The pick then keeps
// that entity while it can be taken at all. HYPOTHESIS: the class is the shared AI stub, so only the data says so, and how much
// m_scriptedModifier weighs against a nearer foe (values 1 to 1000, unit unknown) is not modelled: the held entity always wins.
func (e *AIEngine) KeepsTarget(target uint32) bool {
	if target == 0 || e.names.TargetBias == "" {
		return false
	}
	for _, k := range e.order {
		s := e.on[k]
		if s.Class != e.names.TargetBias {
			continue
		}
		if named, ok := s.Fields[e.names.TargetBiasEntity].(expr.Entity); ok && named.ID == target {
			return true
		}
	}
	return false
}

// The sound listener (STUStatescriptStateAISoundListener, STUStatescriptStateAISoundListener: its role is ai.sound_listener) and the
// fields the engine uses: m_location, m_radiusWeaponFire, m_outLastHeardSoundTime and m_outLastHeardEntity.
const (
	soundListenerClass = "STUStatescriptStateAISoundListener"
	listenLocation     = "location"
	listenWeaponFire   = "radiusWeaponFire"
	listenOutTime      = "outLastHeardSoundTime"
	listenOutEntity    = "outLastHeardEntity"
)

// The path goals an AIMoveDesire is solved against: StatePathGoal_DistanceEnvelope's m_envelopeCenterWS, m_envelopeMin,
// m_envelopeMax, m_minPreference, m_maxPreference and m_rejectOutsideEnvelope, and StatePathGoal_LOS's m_maxPreference.
const (
	pathEnvelopeClass = "STUStatescriptStatePathGoal_DistanceEnvelope"
	pathLOSClass      = "STUStatescriptStatePathGoal_LOS"
)

// PathEnvelope is one distance envelope that is on: stay Min to Max from Center (an entity or a point).
type PathEnvelope struct {
	Center           expr.Value
	Min, Max         float64
	MinPref, MaxPref float64
	Reject           bool
	PawnCenter       bool // the graph explicitly names its pawn as the centre
	// Feather and FeatherKind shape the preference inside the envelope (nodes.EnvelopePreference); SkipValid is
	// m_skipForDestinationValidation: the envelope picks a destination but does not invalidate one.
	Feather     bool
	FeatherKind int
	SkipValid   bool
	// Frequency is its STUAISampleFrequency (0: none named); Radial its m_optionalRadialSampling, nil for none.
	Frequency int
	Radial    *RadialSampling
}

// RadialSampling is STURadialSamplerParameters: rings out to MaxRadius, a sample every ArcLength along each, and the centre when
// Centre says so.
type RadialSampling struct {
	MaxRadius, ArcLength float64
	Rings                int
	Centre               bool
}

func radialOf(fields map[string]expr.Value) *RadialSampling {
	if _, ok := fields[nodes.EnvelopeRadialMax]; !ok {
		return nil
	}
	return &RadialSampling{MaxRadius: expr.Float(fields[nodes.EnvelopeRadialMax]), ArcLength: expr.Float(fields[nodes.EnvelopeRadialArc]),
		Rings: int(expr.Float(fields[nodes.EnvelopeRadialRings])), Centre: expr.Truthy(fields[nodes.EnvelopeRadialCentre])}
}

// PathGoals are the distance envelopes that are on and the preference of a line of sight goal (0: none is on).
func (e *AIEngine) PathGoals() (envelopes []PathEnvelope, losPreference float64) {
	for _, k := range e.order {
		s := e.on[k]
		switch s.Class {
		case pathEnvelopeClass:
			envelopes = append(envelopes, PathEnvelope{
				Center: s.Fields["envelopeCenterWS"], PawnCenter: expr.Truthy(s.Fields[nodes.EnvelopePawnCenter]), Min: expr.Float(s.Fields["envelopeMin"]), Max: expr.Float(s.Fields["envelopeMax"]),
				MinPref: expr.Float(s.Fields["minPreference"]), MaxPref: expr.Float(s.Fields["maxPreference"]), Reject: expr.Truthy(s.Fields["rejectOutsideEnvelope"]),
				Feather: expr.Truthy(s.Fields[nodes.EnvelopeFeather]), FeatherKind: int(expr.Float(s.Fields[nodes.EnvelopeFeatherKind])),
				SkipValid: expr.Truthy(s.Fields[nodes.EnvelopeSkipValid]), Frequency: int(expr.Float(s.Fields[nodes.EnvelopeFrequency])),
				Radial: radialOf(s.Fields),
			})
		case pathLOSClass:
			losPreference = max(losPreference, expr.Float(s.Fields["maxPreference"]))
		}
	}
	return envelopes, losPreference
}

// StatesOf are the states that are on of the classes, in the order they came on.
func (e *AIEngine) StatesOf(classes map[string]bool) []nodes.AIState {
	var out []nodes.AIState
	for _, k := range e.order {
		if s := e.on[k]; classes[s.Class] {
			out = append(out, s)
		}
	}
	return out
}

// PerceptionRange applies active perception requests to the service's default
// viewing range. A suspended controller cannot acquire or see a target.
func (e *AIEngine) PerceptionRange(controller uint32, within float64) (float64, bool) {
	for _, key := range e.order {
		state := e.on[key]
		switch state.Class {
		case "STUStatescriptStateSuspendAIPerception":
			if expr.ToEntity(state.Fields["onEntity"]) == controller {
				return 0, false
			}
		case "STUStatescriptStateOverridePerceptionRange":
			if radius := state.Fields["perceptionRange"]; radius != nil {
				within = expr.Float(radius)
			}
		}
	}
	return within, true
}

// Listens reports whether a sound listener is on.
func (e *AIEngine) Listens() bool {
	for _, k := range e.order {
		if e.on[k].Class == soundListenerClass {
			return true
		}
	}
	return false
}

// Hear tells the sound listeners that are on of a weapon fired at a place: a listener within its m_radiusWeaponFire of it takes
// the time and the shooter, which is what ends an ambush (0xEB6 n2 tests #10385 > 0). Only weapon fire is modelled.
func (e *AIEngine) Hear(seconds float64, shooter uint32, from expr.Vec3) {
	for _, k := range e.order {
		s := e.on[k]
		at, placed := s.Fields[listenLocation].(expr.Vec3)
		if s.Class != soundListenerClass || !placed || s.Out == nil {
			continue
		}
		radius := expr.Float(s.Fields[listenWeaponFire])
		dx, dy, dz := at.X-from.X, at.Y-from.Y, at.Z-from.Z
		if radius <= 0 || dx*dx+dy*dy+dz*dz > radius*radius {
			continue
		}
		s.Out(listenOutTime, seconds)
		s.Out(listenOutEntity, expr.Entity{ID: shooter})
	}
}

// AimRates is how fast the states that are on let the pawn's aim turn, radians a second about the vertical (yaw) and across
// it (pitch): the rates of the top orientation record when it is a basic one,
// else the latest engage state's while the controller holds a target, then the latest aim-along state's; false when none
// on names both (0x0070 n53). The engage and aim-along states' m_yawRadiansPerSecond / m_pitchRadiansPerSecond read as rates,
// HYPOTHESIS: those classes have no client code, so the data alone says so. The turret 0x0070 multiplies 6 and 8 by (1 - #6074), the freeze amount Mei's graph 0xB77 holds (a
// frozen pawn stops, which a cone would not); 0xCE gives 3.14 and 3.14, 0xC7F 1000 and 1000 (no limit). The numbers the heavy
// units turn by (Eradicator 0xD9F n33 1.5 and 12, Detonator 0xECF n4 1 and 12, Trooper 0x11E3 n28 4 and 12) are their
// orientation states' (STUStatescriptStateAIOrientationBasic), read first.
func (e *AIEngine) AimRates(engaged bool) (yaw, pitch float64, ok bool) {
	if o, on := e.Orientation(); on && o.Kind == OrientationBasic {
		return float64(o.YawRate), float64(o.PitchRate), true
	}
	kinds := []string{e.names.AimAlong}
	if engaged {
		kinds = []string{e.names.Engage, e.names.AimAlong}
	}
	for _, kind := range kinds {
		for i := len(e.order) - 1; i >= 0; i-- {
			s := e.on[e.order[i]]
			y, p := s.Fields[e.names.AimYawRate], s.Fields[e.names.AimPitchRate]
			if s.Kind == kind && y != nil && p != nil {
				return expr.Float(y), expr.Float(p), true
			}
		}
	}
	return 0, 0, false
}

// AimTurnRates are the rates the aim of the latest engage state that is on turns by, radians a second about the vertical
// (yaw) and across it (pitch): its m_yawRadiansPerSecond and m_pitchRadiansPerSecond (STUStatescriptStateAimRotate, inherited
// by AimLead and AimBallistic; the Trooper's 0x11E3 n29: 2 and 12). In the the AimRotate update turns
// the aim (AimTurn) by its aim object's +0x24 (yaw) and +0x28 (pitch); that the state's begin fills those two from these
// fields is INFERRED from the names, the begin being in neither build. All 82 aim states of the data set both. They are not
// the orientation record's rates (Orientation, the Trooper's n28: 4 and 12), a different client object. False when no
// engage state is on or it names neither.
func (e *AIEngine) AimTurnRates() (yaw, pitch float32, ok bool) {
	s, on := e.latest(e.names.Engage)
	if !on {
		return 0, 0, false
	}
	y, p := s.Fields[e.names.AimYawRate], s.Fields[e.names.AimPitchRate]
	if y == nil || p == nil {
		return 0, 0, false
	}
	return float32(expr.Float(y)), float32(expr.Float(p)), true
}

// AimLead is what the lead of an AimLead engage state reads (STUStatescriptStateAimLead; the 's aim object +0x2C
// to +0x3C, which its update reads: the field-to-offset match is INFERRED from their order and use, the begin that
// fills them being in neither build).
type AimLead struct {
	// WeaponGraph is the graph of m_weaponGraph and SpeedVar the low 16 bits of m_projectileSpeedIdentifier: the projectile
	// speed is that local variable of the graph's instance on the aiming entity (keys the variable by the instance
	// and those bits; the turret's 0x0070 n5 names 0x00BB's #591, which its volley n1 flies at). 0 when the state names none.
	WeaponGraph uint64
	SpeedVar    int
	// Ballistic reads the weapon graph's gravity and vertical aim offset.
	Ballistic             bool
	GravityVar, OffsetVar int
	// Multiplier is m_leadTargetMultiplier, what the target's velocity is scaled by (+0x38). The data sets it on 2 of the 27
	// AimLead states (0.1 on 0x185D n31, 0.2 on 0xD9F n31) and on 3 of the 11 AimBallistic (0.9, 0.95, 0.95); the class has no
	// default of its own. Unset, 1: INFERRED, the neutral value of a scale of
	// the velocity, every authored value being below it.
	Multiplier float32
	// IgnoreVertical is m_ignoreTargetVerticalVelocity (+0x3C): the velocity's y is dropped.
	IgnoreVertical bool
}

// aimLeadClass is the engage state that leads its target.
const aimLeadClass = "STUStatescriptStateAimLead"

// AimBallisticClass is the engage request that solves a projectile arc.
const AimBallisticClass = "STUStatescriptStateAimBallistic"

// AimLead reads the latest engage request for weapon, or the latest request
// of any weapon when weapon is zero. A newer AimRotate for the same weapon
// replaces its earlier lead.
func (e *AIEngine) AimLead(weapon uint64) (AimLead, bool) {
	for _, key := range slices.Backward(e.order) {
		s := e.on[key]
		if s.Kind != e.names.Engage {
			continue
		}
		if input, _ := s.Fields[e.names.EngageInput].(expr.Asset); weapon == 0 || input.GUID == weapon {
			return aimLeadOf(s)
		}
	}
	return AimLead{}, false
}

func aimLeadOf(s nodes.AIState) (AimLead, bool) {
	ballistic := s.Class == AimBallisticClass
	if (s.Class != aimLeadClass && !ballistic) || s.Read == nil {
		return AimLead{}, false
	}
	lead := AimLead{Multiplier: 1, Ballistic: ballistic}
	if g, ok := s.Fields["weaponGraph"].(expr.Asset); ok {
		lead.WeaponGraph = g.GUID
	} else if g, ok := s.Read("m_weaponGraph", 0, nil).(string); ok {
		lead.WeaponGraph, _ = strconv.ParseUint(strings.TrimPrefix(g, "0x"), 16, 64)
	}
	slot := func(field string) int {
		id, _ := s.Fields[field].(expr.Asset)
		return int(id.GUID & 0xFFFF)
	}
	lead.SpeedVar = slot("projectileSpeedIdentifier")
	if ballistic {
		lead.GravityVar = slot("projectileGravAccelIdentifier")
		lead.OffsetVar = slot("verticalAimOffsetIdentifier")
	}
	if v := s.Read("m_leadTargetMultiplier", 0, nil); v != nil {
		lead.Multiplier = float32(expr.Float(v))
	}
	lead.IgnoreVertical = expr.Truthy(s.Read("m_ignoreTargetVerticalVelocity", 0, nil))
	return lead, true
}

// The face-aim request's fields its test reads (AIIntent.FireNeedsSight), and the channel its maker takes when
// m_aimChannelToFace gives none (: ss_value_to_int(9999)).
const (
	fireNeedsSightField = "onlyIfTargetKnown"
	fireChannelField    = "aimChannelToFace"
	noAimChannel        = 9999
)

// The move desire's request as the client sets it up: m_secondsPerUpdate 1 s when unset or not a
// number, never under 0.2 s into +0x1D0; m_secondsPerRepathOnFailure 1 s by default, never under 0.5 s
// into +0x1D4; m_overrideArrivalRadius 0.5 m by default into +0x1D8. (Its m_overrideSampleSize goes to
// +0x1DC, 0 by default, and m_priority to +0x1C8: no PC code reads either after, the path service being the 's.)
const (
	moveSecondsDefault = 1.0
	moveUpdateFloor    = 0.2
	moveRepathFloor    = 0.5
	moveArriveDefault  = 0.5
)

// moveSeconds is a period of the move's request: its value, 1 s for none, never under the floor.
func moveSeconds(v expr.Value, floor float64) float64 {
	seconds := moveSecondsDefault
	if v != nil {
		seconds = float64(float32(expr.Float(v)))
	}
	return max(seconds, floor)
}

// Intent reads the states that are on.
func (e *AIEngine) Intent() AIIntent {
	var in AIIntent
	n := e.names
	if move, ok := e.latest(n.Move); ok {
		in.Move = true
		in.MoveKey, in.Repaths = move.Key, move.Repaths
		in.GoalRefresh = expr.Truthy(move.Fields["updateDestValid"])
		in.GoalSeconds = moveSeconds(move.Fields["secondsPerUpdate"], moveUpdateFloor)
		in.GoalRetrySeconds = moveSeconds(move.Fields["secondsPerRepathOnFailure"], moveRepathFloor)
		in.Arrive = moveArriveDefault
		if v, ok := move.Fields[n.Arrive]; ok && v != nil {
			in.Arrive, in.HasArrive = expr.Float(v), true
		}
		if t, ok := e.latest(n.Target); ok {
			in.Target, in.HasTarget = t.Fields[n.TargetPlace].(expr.Vec3)
		}
		// STUStatescriptStatePathGoal_AtTarget is a path goal, the place the move's path ends (m_targetLoc), not a point to face:
		// it wins over the target position (STUStatescriptStatePathConstraint_TowardTarget, the way it heads), which names the
		// same point beside it in the bot patrols (0xB8E n3/n4) and is absent from the moves whose only place it is (0xC04 n6,
		// 0xDC7 n7, 0x193E n4). Neither class has client code: the reading is the names'.
		if g, ok := e.latest(n.AtTarget); ok {
			if at, placed := g.Fields[n.AtTargetPlace].(expr.Vec3); placed {
				in.Target, in.HasTarget, in.TargetEnds = at, true, true
			}
		}
	}
	if aim, ok := e.latest(n.AimAlong); ok {
		in.Aim, in.HasAim = aim.Fields[n.AimWay].(expr.Vec3)
	}
	if top, ok := e.slotTop(); ok && top.Kind == n.Order {
		in.Held = true
		return in
	}
	if _, ok := e.latest(n.Trigger); ok {
		if fire, ok := e.latest(n.Fire); ok {
			if id, ok := fire.Fields[n.FireField].(expr.Asset); ok && !e.Blocked(id.GUID) {
				in.Fire, in.Input = true, id.GUID
				in.FireNeedsSight, in.FireChannel = expr.Truthy(fire.Fields[fireNeedsSightField]), noAimChannel
				if channel, set := fire.Fields[fireChannelField]; set && channel != nil {
					in.FireChannel = expr.Int(channel)
				}
			}
		}
	}
	return in
}

// ButtonPress is a press-button state that is on (role ai.button): the logical button, the entity it is pressed on, and whether one
// activation of the state is one press (m_singlePress: the graphs re-enter the state for the next one, 0xDF0 n28 through n27).
type ButtonPress struct {
	Key    [3]int
	Button int
	Entity uint32
	Single bool
}

// ButtonPresses are the press-button states that are on, in the order they came on.
func (e *AIEngine) ButtonPresses() []ButtonPress {
	var out []ButtonPress
	for _, k := range e.order {
		s := e.on[k]
		if s.Kind != e.names.Button {
			continue
		}
		on, _ := s.Fields[e.names.ButtonEntity].(expr.Entity)
		out = append(out, ButtonPress{Key: k, Button: expr.Int(s.Fields[e.names.ButtonInput]), Entity: on.ID, Single: expr.Truthy(s.Fields[e.names.ButtonSingle])})
	}
	return out
}

// The move's events (nodes.aiMove). CODE, which code is which: the client's handler (STUStatescriptStateAIMoveDesire slot 18,
// , a six-case jump table) follows m_onPathFindFailed (+0x138) for 1, m_onPathFound (+0x140) for 2,
// m_onPathFollowArrived (+0x148) for 3 and m_onPathFollowFailed (+0x150) for 4 (the offsets the class's field registration
// gives each name). When they are raised is the server's: no code of
// the client posts them; the server raises 1
// and 3 from its walk (in the patrol 0xB8E the arrived one leads to the 1 s pause before the next point, the failed one to a 2 s
// retry).
const (
	aiMoveFailed       = 1
	aiMovePathFound    = 2
	aiMoveArrived      = 3
	aiMoveFollowFailed = 4
	aiMoveFollowStart  = 5
	aiMoveFollowEnd    = 6
)

// Following starts or ends the authored path-following subgraph.
func (e *AIEngine) Following(active bool) {
	if move, ok := e.latest(e.names.Move); ok && move.Event != nil {
		event := aiMoveFollowEnd
		if active {
			event = aiMoveFollowStart
		}
		move.Event(event)
	}
}

// Arrived raises the move's arrived event (3, m_onPathFollowArrived, m_onPathFollowArrived) once for the target it has now.
func (e *AIEngine) Arrived() {
	e.ArrivedAt(e.Intent().Target)
}

// ArrivedAt uses the actual destination when the host solved an envelope.
func (e *AIEngine) ArrivedAt(target expr.Vec3) {
	move, ok := e.latest(e.names.Move)
	if !ok || move.Event == nil {
		return
	}
	if e.arrivedOnce && e.arrivedKey == move.Key && e.arrivedRepath == move.Repaths && e.arrivedTarget == target {
		return
	}
	e.arrivedKey, e.arrivedRepath, e.arrivedTarget, e.arrivedOnce = move.Key, move.Repaths, target, true
	e.followFailures = 0
	move.Event(aiMoveArrived)
}

// Failed raises the move's could-not-get-there event (1, m_onPathFindFailed, m_onPathFindFailed).
func (e *AIEngine) Failed() {
	e.wayEnd = moveMark{}
	if move, ok := e.latest(e.names.Move); ok && move.Event != nil {
		e.foundOnce = false
		e.findFailures++
		move.Event(aiMoveFailed)
	}
}

// PathFound raises the move's path-found event (2, m_onPathFound, m_onPathFound: the client's handler also zeroes
// m_out_numConsecutiveFailures) once for the move, repath and target it has now, as Arrived is raised.
func (e *AIEngine) PathFound() {
	e.PathFoundAt(e.Intent().Target)
}

// PathFoundAt uses the actual destination when the host solved an envelope.
func (e *AIEngine) PathFoundAt(target expr.Vec3) {
	move, ok := e.latest(e.names.Move)
	if !ok || move.Event == nil {
		return
	}
	if e.foundOnce && e.foundKey == move.Key && e.foundRepath == move.Repaths && e.foundTarget == target {
		return
	}
	e.foundKey, e.foundRepath, e.foundTarget, e.foundOnce = move.Key, move.Repaths, target, true
	e.findFailures = 0
	move.Event(aiMovePathFound)
}

// FollowFailed raises the move's path-follow-failed event (4, m_onPathFollowFailed, m_onPathFollowFailed): a path was found and the
// walk along it gave up. The next path found for the same target is told again.
func (e *AIEngine) FollowFailed() {
	e.wayEnd = moveMark{}
	if move, ok := e.latest(e.names.Move); ok && move.Event != nil {
		e.foundOnce, e.arrivedOnce = false, false
		e.followFailures++
		move.Event(aiMoveFollowFailed)
	}
}
