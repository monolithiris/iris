// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/schema"
)

// The server-only AI and engine-query states, and the states that only carry configuration for an engine system (after
// commit c6a7e5c6 internal/game/script/nodes/ai.go).
//
// The client keeps no behaviour of its own for these classes: most have no implementation record (the shared stub), and the
// ones with code only file a request, with its priority, in the entity's AI components and withdraw it at the end. The move
// STUStatescriptStateAIMoveDesire inserts itself into component 88's desire list,
// keyed by its STUStatescriptStackPriority level (+8) and a sequence number whose sign is the priority's tie flag (+12);
// the facing states STUStatescriptStateAIFaceAim, STUStatescriptStateAIFaceVelocity (AIFaceVelocity) and STUStatescriptStateAIFaceVector
// (AIFaceVector) share slot 12 that makes a request (slot 55) and files it with the body's
// STUAIMovementComponent, aborting the state when there is none (docs
// game/systems/training-bots.md section 10.1). What the requests make the bot do is the server engine's: a bot's AI controller
// reads the states that are on and drives the pawn by them. The graph's part is what this file models: while the state is on, its config (evaluated,
// and again when a variable it reads changes) is a request the engine's AI reads; the state's output variables are the engine's
// to write; and an event the engine raises runs the state's plugs (the move, the counter, the behaviours, the mover
// controller). A world that is no AIWorld, or takes no AI, leaves the states plain, as they were before. The classes, their
// kinds, the config fields each reads and the output variables the engine writes are the ai family of the role table
// (expr.Names.AI: the kind in the attribute "kind", the config fields as "in.NN" and the outputs as "out.NN"), each with its
// evidence. Two members of the family are modelled elsewhere: the candidates STUStatescriptStateRegisterEntitySpawnLocations (the point finder) and the fire
// request STUStatescriptStateAIFaceAim (aifire.go, which makes it a request in a world that takes AI). The history keeper STUStatescriptStateHistoryBuilder is a
// request with a handle of its own. The PvE spawning system's
// STUStatescriptStateRegisterSpawnRequest and STUStatescriptStateAIDeclareSpawnFamily are the mission's, not a bot's: pvespawn.go tells the world of them; the flow trackers
// STUStatescriptStateTrackAtoB and STUStatescriptStateTrackFlowProgress write their own outputs (flowtrack.go).

// aiStateClasses are the classes this file registers: the ai family less the six above, the capsule probe STUStatescriptStateTrackLastValidatedPosition
// (probe_place.go) and the movement aspect STUStatescriptStateMovementAspect_JumpDown (aspect.go: its height is its entity's, not a request with a
// controller's AI) (TestTheAIStatesAreTheRoleFamily).
var aiStateClasses = []string{
	"STUStatescriptStatePathGoal_UseRegisteredSpawnLocationList", "STUStatescriptStateEnableStatTracking", "STUStatescriptStateAIBotEndOfMatchVoting", "STUStatescriptStatePathConstraint_TowardTarget", "STUStatescriptStateAISoundListener", "STUStatescriptStatePathGoal_HintVolume", "STUStatescriptStateCounter",
	"STUStatescriptStatePathConstraint_ForceRegionLevelExpansion", "STUStatescriptStatePathGoal_TacticalVisibility", "STUStatescriptStateForceNonLocalStatsMirroring", "STUStatescriptStateAIOrientationBasic", "STUStatescriptStateSuppressMovementPrediction", "STUStatescriptStateAIForceThrottleAccel",
	"STUStatescriptStateDoNotPerceiveAllies", "STUStatescriptStateSuppressRewindToKillersPerspective", "STUStatescriptStatePathGoal_PreferNearFriendLocations", "STUStatescriptStateEnableHighlightRequests", "STUStatescriptStateCharacterMoverInterference", "STUStatescriptStateTacticalFlow", "STUStatescriptStateMoveMutatorMirrorTarget",
	"STUStatescriptStateTargetSelectorProperty", "STUStatescriptStatePathGoal_DistanceTraveled", "STUStatescriptStateAddBaseTeamPain", "STUStatescriptStateAIFaceVelocity", "STUStatescriptStateAIUseAggessiveLookahead", "STUStatescriptStateAISuppressVelocityHistory", "STUStatescriptStateTether", "STUStatescriptStateAIUseSingleGroundRay", "STUStatescriptStateAIBehavior",
	"STUStatescriptStateSuspendAIFiring", "STUStatescriptStateSimpleMoveTo", "STUStatescriptStateDontStickyProjectilesToBones", "STUStatescriptStatePathGoal_DistanceEnvelope", "STUStatescriptStatePathConstraint_DistanceFromTarget", "STUStatescriptStateGameModeReady",
	"STUStatescriptStateDoNotObserveOthers", "STUStatescriptStatePathGoal_AtTarget", "STUStatescriptStatePathGoal_LOS", "STUStatescriptStateAimRotate", "STUStatescriptStatePhysicsPusher", "STUStatescriptStateOverridePerceptionRange", "STUStatescriptStateHistoryBuilder",
	"STUStatescriptStateUsePetMasterForControllerLookup", "STUStatescriptStateAIPressButton", "STUStatescriptStateAIGetAverageRecentMovementDirection", "STUStatescriptStateForceAIFiring", "STUStatescriptStatePathGoal_AvoidEnemyLocations", "STUStatescriptStatePathGoal_Random", "STUStatescriptStateAimLead", "STUStatescriptStateForceAimDir",
	"STUStatescriptStateAIMoveDesire", "STUStatescriptStateScriptedFlight", "STUStatescriptStatePathConstraint_AvoidFear", "STUStatescriptStateSetPosition", "STUStatescriptStateAIFaceVector", "STUStatescriptStatePathGoal_Distance",
	// mt1: the server-only bot states (no client impl record; plain codec winner), requests of kind request/behaviour/marker
	"STUStatescriptStateSpatialRegistryReservation", "STUStatescriptStateCanSeeTargetFilter", "STUStatescriptStatePathGoal_AvoidEnemyInfluence", "STUStatescriptStatePathGoal_CapturePoint", "STUStatescriptStateAIClaimHealthpack", "STUStatescriptStateAISpawnSmartObjectLocs", "STUStatescriptStateTargetSelectorRange", "STUStatescriptStateAIAccuracyMod",
	"STUStatescriptStateAIFitLocomotionAnimation", "STUStatescriptStateAIRequestStakeoutAssignment", "STUStatescriptStateLockSlotToCurrentHero", "STUStatescriptStatePathGoal_PreferZone", "STUStatescriptStatePathConstraint_Distance", "STUStatescriptStatePathGoal_InTacFlowEnvelope", "STUStatescriptStateAimBallistic", "STUStatescriptStateAITrackRegisteredThreats",
	"STUStatescriptStateForwardModifyHealth", "STUStatescriptStatePathGoal_AvoidSpawnPoison", "STUStatescriptStatePathGoal_SpatialRegistry", "STUStatescriptStateAlliesTargetFilter", "STUStatescriptStateAIRequestAndStartFight", "STUStatescriptStateTargetSelectorCanSee", "STUStatescriptStateOnlyPerceiveChestHardpoint", "STUStatescriptStateAIIgnorePointLocker",
	"STUStatescriptStateAIOverrideMouseAimParams", "STUStatescriptStateAIJoinDPSFamily", "STUStatescriptStateTargetSelectorDamagedFrom", "STUStatescriptStateRequestHintVolume", "STUStatescriptStatePathGoal_BehindWallUpDown", "STUStatescriptStateDoNotFireWhileAirborne", "STUStatescriptStateAIPlayerCommand",
	"STUStatescriptStateAIFight", "STUStatescriptStatePathGoal_InsideAreaList", "STUStatescriptStateTargetSelectorHealthPercentage", "STUStatescriptStatePathGoal_TacticalVolume", "STUStatescriptStateAIEncounter", "STUStatescriptStateLimitedAIPerceptionList", "STUStatescriptStateAIIgnoreStaticObstacles", "STUStatescriptStateMovementAspect_Fly",
	"STUStatescriptStateAIDPSFalloffCurve", "STUStatescriptStateAIScaleDesiredDPS", "STUStatescriptStateTargetSelectorTeamPainFrom", "STUStatescriptStatePathConstraint_BehindWallUpDown", "STUStatescriptStateVectorRotator", "STUStatescriptStateTargetSelectorScriptedBonus", "STUStatescriptStateAIRequestEscortSlot", "STUStatescriptStateTargetSelectorInFOV", "STUStatescriptStateAIHitReactions",
	"STUStatescriptStateRangeEnvelopeTargetFilter", "STUStatescriptStateTrackHealthpacks", "STUStatescriptStatePathGoal_AvoidEnemyFOVApproximate", "STUStatescriptStateTargetSelectorSeenTime", "STUStatescriptStateCGLogicRegisterChasedVar",
	// mt12: the bot preferences
	"STUStatescriptStateMoveMutatorAvoidEdges", "STUStatescriptStateMoveMutatorBoidSeparation", "STUStatescriptStateMoveMutatorSineWave",
	// the formation preference: the same begin, refresh and end, its request built
	// by from m_ignoreBeyondDistance and m_leader (driver.MoveMutators); the Trooper's controller 0x102F n87
	"STUStatescriptStateMoveMutatorFormation",
	// mt14: the bot behaviour STUStatescriptStateAIOrientationMouseSimulation
	"STUStatescriptStateAIOrientationMouseSimulation",
	// the pawn's default facing (client begin writes the AI movement component's +0x220 and +0x225, end puts its own back;
	// driver/ai_facing.go)
	"STUStatescriptStateDefaultAIFacing",
	// mt14: the bot stage STUStatescriptStateDisableRagdollReset
	"STUStatescriptStateDisableRagdollReset",
	// s1: the entity change STUStatescriptStateSuspendAIPerception (no client impl record; plain codec winner), a request of its entity m_onEntity
	"STUStatescriptStateSuspendAIPerception",
}

// The classes with a behaviour of their own beyond being a request (their roles: ai.move, ai.counter,
// ai.controller_behaviour, ai.mover, ai.history).
const (
	aiHistoryClass   = "STUStatescriptStateHistoryBuilder"
	aiMoveClass      = "STUStatescriptStateAIMoveDesire"
	aiCounterClass   = "STUStatescriptStateCounter"
	aiBehaviourClass = "STUStatescriptStateAIBehavior"
	aiMoverClass     = "STUStatescriptStateTether"
	aiAimClass       = "STUStatescriptStateAIFaceVector"
	aiOrderClass     = "STUStatescriptStateAIFaceVelocity"
	aiFlyClass       = "STUStatescriptStateScriptedFlight" // moves its entity too (flight.go)
	aiPlaceClass     = "STUStatescriptStateSimpleMoveTo"   // moves its entity too (flight.go)
)

// AIState is one AI or query state that is on, as the engine's AI sees it.
type AIState struct {
	// Class is the state's STU class and Kind what it is (the role's attribute "kind").
	Class, Kind string
	// Entity is the entity whose script runs the state: the AI's controller for a bot's graphs.
	Entity uint32
	// Key names the state: the instance, the state and its activation counter. Requests with one key are one state.
	Key [3]int
	// Fields are the config the state evaluates, by field name without the "m_" prefix; an array for a list.
	Fields map[string]expr.Value
	// Out writes one of the state's output variables (field name without "m_"); false when the node names none.
	Out func(field string, value expr.Value) bool
	// Event raises one of the state's events (the move's: 1 failed, 2 reset, 3 arrived, 4 the fourth, 5 and 6 turn its
	// m_pathFollowingSubgraph subgraph on and off); nil for a state that has none.
	Event func(code int)
	// Read evaluates a config field of the state's node (full name, "m_"), with the parameter param reading value (param 0: none):
	// the fields a target selector asks per candidate.
	Read func(field string, param int, value expr.Value) expr.Value
	// ReadIn evaluates a field of a structure the node holds, now (m_shape's m_position, which follows the engine's own state).
	ReadIn func(owner, field string) expr.Value
	// Repaths counts the pulses into the move's m_findNewPath: each asks for a new destination (aiMove).
	Repaths int
}

// AIWorld is a world whose engine runs the AI: it is told which AI states are on and with what.
type AIWorld interface {
	// TakesAI reports whether the world has an AI at all: a world that has none is treated as one that is not an AIWorld,
	// so its states run as they did before and read nothing they would not have read.
	TakesAI() bool
	// AIState says an AI state is on with its config evaluated now (on true; again each time the config changes), or no
	// longer on (false).
	AIState(s AIState, on bool)
}

func registerAI(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		base := aiState{Base: runtime.Base{State: s}}
		switch s.Node.Class {
		case aiMoveClass:
			m := &aiMove{aiState: base}
			m.events = m.event
			return m
		case aiCounterClass:
			c := &aiCounter{aiState: base}
			c.events = c.event
			return c
		case aiBehaviourClass:
			b := &aiBehaviour{aiState: base}
			b.extra, b.events = b.measures, b.event
			return b
		case aiMoverClass:
			return &aiMover{aiState: base}
		case aiHistoryClass:
			return &historyKeeper{aiState: base}
		case aiFlyClass:
			return &aiFly{aiState: base}
		case aiPlaceClass:
			return &aiPlace{aiState: base}
		case aiAimClass, aiOrderClass:
			// They begin through the fire request's begin (vq25: FC16FF45 slot 12 calls, 84B48F1A slot 12
			// is), so they carry its host gate: off a bot's body they end at once.
			return &aiFireState{aiState: base}
		}
		return &base
	}, aiStateClasses...)
}

// aiState is an AI state: its config is a request while it is on.
type aiState struct {
	runtime.Base
	issued bool
	last   map[string]expr.Value
	// repaths is what request gives AIState.Repaths.
	repaths int
	// extra adds fields the engine's choice reads to the evaluated config; events is what the request's Event raises.
	extra  func(fields map[string]expr.Value)
	events func(code int)
	// recheck is the reads of the last evaluation (runtime.Recheck): a poll whose reads all answer as before evaluates the same
	// fields, so it is not evaluated again. A class whose extra reads its own state (aiBehaviour.selected) forgets it on a change.
	recheck runtime.Recheck
}

// spec is the state's class in the ai family.
func (a *aiState) spec() expr.AISpec {
	spec, _ := a.Inst.Comp.Names().AI().Spec(a.Node.Class)
	return spec
}

// evaluate reads the state's config now; a variable it reads is watched (a change asks the world again).
func (a *aiState) evaluate() map[string]expr.Value {
	spec := a.spec()
	out := make(map[string]expr.Value, len(spec.Ins))
	for _, name := range spec.Ins {
		cfg := a.Field(name)
		if cfg == nil {
			continue
		}
		key := name[2:]
		if list, ok := cfg.(data.List); ok {
			var items expr.Array
			for _, item := range list {
				items = append(items, a.Evaluate(item, true))
			}
			out[key] = items
			continue
		}
		if name == "m_priority" { // a StackPriority (STUConfigVarStackPriority): its record's level and tie rule rank the request
			out[key] = a.StackPriority(cfg)
			continue
		}
		if g, ok := heldGUID(cfg); ok { // an asset reference the node holds itself (ai.engage m_forWeapon: "0x0D8000000000023A")
			out[key] = expr.Asset{GUID: g}
			continue
		}
		if _, plain := cfg.(json.Number); plain { // a number the node holds itself, not a config var
			out[key] = data.Float(cfg)
			continue
		}
		if dataRecord(cfg) {
			continue
		}
		out[key] = a.EvalField(name, true)
	}
	if a.Node.Class == pathEnvelopeClass {
		a.envelopeExtras(out)
	}
	if a.Node.Class == "STUStatescriptStateAimLead" {
		// This names a local on the weapon graph, not a value on the controller.
		// Some aim states use a literal identifier and others name the same kind
		// of local with a dynamic variable (0x0DEE n13 and n14).
		cfg := a.Field("m_projectileSpeedIdentifier")
		if ref, ok := expr.Lvalue(cfg); ok {
			out["projectileSpeedIdentifier"] = expr.Asset{GUID: uint64(ref.ID)}
		} else if id := a.Evaluate(cfg, false); id != nil {
			out["projectileSpeedIdentifier"] = id
		}
	}
	if a.Node.Class == "STUStatescriptStateAIDPSFalloffCurve" {
		times, values := expr.CompiledCurve(a.Field("m_animCurve"))
		out["m_timeKeys"], out["m_valueKeys"] = times, values
	}
	if a.extra != nil {
		a.extra(out)
	}
	return out
}

// EnvelopePawnCenter distinguishes an explicitly authored pawn centre from a
// target query that returned the pawn because it has no target.
const EnvelopePawnCenter = "pawn_center"

func (a *aiState) envelopeExtras(out map[string]expr.Value) {
	out[EnvelopePawnCenter] = data.Str(data.Obj(a.Field("m_envelopeCenterWS"))["$"]) == expr.PawnClass
	truth := func(name string) bool {
		cfg := a.Field(name)
		if _, plain := cfg.(json.Number); plain {
			return data.Float(cfg) != 0
		}
		return cfg != nil && expr.Truthy(a.Evaluate(cfg, true))
	}
	out[EnvelopeFeather], out[EnvelopeSkipValid] = truth("m_featherPreference"), truth("m_skipForDestinationValidation")
	out[EnvelopeFeatherKind] = float64(FeatherKind(a.Field("m_featherPreferenceType")))
	if frequency := a.Field("m_overrideSampleFrequency"); frequency != nil {
		out[EnvelopeFrequency] = float64(expr.Int(a.Evaluate(frequency, true)))
	}
	if radial := data.Obj(a.Field("m_optionalRadialSampling")); radial != nil {
		number := func(name string) float64 { return expr.Float(a.Evaluate(radial[name], true)) }
		out[EnvelopeRadialMax], out[EnvelopeRadialArc], out[EnvelopeRadialRings] = number("m_maxRadius"), number("m_approxArcLengthPerSample"), number("m_numRings")
		out[EnvelopeRadialCentre] = expr.Truthy(a.Evaluate(radial["m_sampleCenter"], true))
	}
}

// dataRecord reports whether a field holds a data record and no config var: an STU instance whose class the schema knows
// and does not derive from STUConfigVar. Four request fields hold one (their role types STURadialSamplerParameters,
// STUGoalFitShape, STUAISpatialRegistryShape, STUAnimCurve, all under STUInstance): the engine reads the record's own
// fields (envelopeExtras, AIState.ReadIn, the falloff curve's keys), and a record evaluated whole only asked the world a
// class no evaluator exists for (no runtime record: the schema's class is no STUConfigVar).
func dataRecord(cfg any) bool {
	class, _ := data.Obj(cfg)["$"].(string)
	if class == "" {
		return false
	}
	registry, err := schema.Builtin()
	if err != nil {
		return false
	}
	c, known := registry.ByName(class)
	return known && !registry.IsA(c, "STUConfigVar")
}

// heldGUID is the asset GUID a node holds as a hex string in a field (no config var); false for anything else.
func heldGUID(cfg any) (uint64, bool) {
	s, ok := cfg.(string)
	if !ok || !strings.HasPrefix(s, "0x") {
		return 0, false
	}
	g, err := strconv.ParseUint(s[2:], 16, 64)
	return g, err == nil
}

func (a *aiState) request(fields map[string]expr.Value) AIState {
	spec := a.spec()
	return AIState{
		Class: a.Node.Class, Kind: spec.Kind, Entity: a.Inst.Comp.Entity,
		Key: [3]int{a.Inst.ID, a.Index, a.Counter}, Fields: fields,
		Read: func(field string, param int, value expr.Value) expr.Value {
			if param != 0 {
				defer a.Inst.WithParam(param, value)()
			}
			cfg := a.Field(field)
			if list, ok := cfg.(data.List); ok { // a list the node holds itself, of config vars (m_entitiesAllowlist)
				var items expr.Array
				for _, item := range list {
					items = append(items, a.Inst.Evaluate(item, nil))
				}
				return items
			}
			return a.EvalFieldRef(field, false)
		},
		ReadIn: func(owner, field string) expr.Value {
			return a.Inst.EvaluateRef(data.Obj(a.Field(owner))[field], nil)
		},
		Out: func(field string, value expr.Value) bool {
			if !slices.Contains(spec.Outs, "m_"+field) {
				return false
			}
			target, ok := expr.Lvalue(a.Field("m_" + field))
			if !ok {
				return false
			}
			a.Inst.Write(target, true, value)
			return true
		},
		Event: a.events, Repaths: a.repaths,
	}
}

// AIClassTaker is an AIWorld that takes only some classes of AI state: a made body with no AI engine, whose own graphs'
// DefaultAIFacing state writes its facing record. A state of a class it does not take runs as in a world with no AI: its
// config is not evaluated for a request no one reads.
type AIClassTaker interface {
	TakesAIClass(class string) bool
}

func (a *aiState) world() (AIWorld, bool) {
	w, ok := a.Inst.Comp.World.(AIWorld)
	if !ok || !w.TakesAI() {
		return w, false
	}
	if taker, some := w.(AIClassTaker); some && !taker.TakesAIClass(a.Node.Class) {
		return w, false
	}
	return w, true
}

func (a *aiState) send(on bool, req AIState) {
	if w, ok := a.world(); ok {
		w.AIState(req, on)
	}
}

func (a *aiState) OnEnter() {
	if _, ok := a.world(); !ok {
		return
	}
	a.recheck.Record(a.State, func() { a.last = a.evaluate() })
	a.issued = true
	a.send(true, a.request(a.last))
}

func (a *aiState) DependencyChanged() {
	if !a.issued || a.recheck.Same(a.State) {
		return
	}
	var now map[string]expr.Value
	a.recheck.Record(a.State, func() { now = a.evaluate() })
	if sameFields(now, a.last) {
		return
	}
	a.last = now
	a.send(true, a.request(now))
}

func (a *aiState) OnEnd(finished bool) {
	a.recheck.Forget()
	if !a.issued {
		return
	}
	a.issued = false
	a.send(false, a.request(a.last))
}

// sameFields reports whether two evaluations hold the same values.
func sameFields(a, b map[string]expr.Value) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		w, ok := b[k]
		if !ok || !expr.Same(v, w) {
			return false
		}
	}
	return true
}

// aiMove is the AI's move (STUStatescriptStateAIMoveDesire). The engine's events
// act only while the state is on: 1 adds one to the counter m_out_numConsecutiveFailures and runs m_onPathFindFailed, 2 clears the counter and runs
// m_onPathFound, 3 runs m_onPathFollowArrived, 4 runs m_onPathFollowFailed, and 5 / 6 run and end the subgraph of m_pathFollowingSubgraph: CODE, the
// handler's jump table reads the plugs at +0x138, +0x140, +0x148 and +0x150 (driver/ai.go). When each is raised is the engine's (the
// server's); the plugs are what the graph wired, so the graph decides what follows.
//
// The subgraph has a running flag: event 5 runs it only when the flag is off and
// event 6 and the end stop it only when it is on, so a repeated 5 does not begin it again. Event 5 first asks the owner's AI
// component whether the subgraph should run and stops it on a no; that answer is not
// modelled (the server answers yes).
type aiMove struct {
	aiState
	sub bool // the subgraph's running flag
}

// aiMoveFindPlug is the move's m_findNewPath: a pulse into it asks the engine for a new path (0xB6F n6, a patrol's wait, ends in
// it). CODE: the client's input-plug hook takes an execute while the state is on and calls component 88's
// (the desire list the begin filed it in); what the engine does on the request is the server's.
const aiMoveFindPlug = "m_findNewPath"

// PlugEnter asks for a new destination on a pulse into m_findNewPath; any other plug is the base's.
func (m *aiMove) PlugEnter(inputPath string) bool {
	if inputPath != aiMoveFindPlug {
		return m.aiState.PlugEnter(inputPath)
	}
	// 19BD n7 and C88 n11 have only a findNewPath input. The first
	// pulse starts the authored request so its goals and arrival plug run.
	graph := m.Inst.Graph.Index
	if !m.Active && (graph == 0x19BD && m.Node.Pos == 7 || graph == 0xC88 && m.Node.Pos == 11) {
		if _, ai := m.world(); ai {
			return m.aiState.PlugEnter("m_beginPlug")
		}
	}
	if m.Active && m.issued {
		m.repaths++
		m.send(true, m.request(m.last))
	}
	return true
}

func (m *aiMove) OnEnd(finished bool) {
	m.aiState.OnEnd(finished)
	if m.sub {
		m.sub = false
		m.Inst.ExitSubgraph(m.Node, "m_pathFollowingSubgraph")
	}
}

func (m *aiMove) event(code int) {
	if !m.Active || m.Ending {
		return
	}
	counter, hasCounter := expr.Lvalue(m.Field("m_out_numConsecutiveFailures"))
	switch code {
	case 1:
		if hasCounter {
			m.Inst.Write(counter, true, expr.Int(m.Inst.FindVar(counter.Scope, counter.ID, true).Value())+1)
		}
		m.Inst.Follow(m.Node, "m_onPathFindFailed", m.State)
	case 2:
		if hasCounter {
			m.Inst.Write(counter, true, 0)
		}
		m.Inst.Follow(m.Node, "m_onPathFound", m.State)
	case 3:
		m.Inst.Follow(m.Node, "m_onPathFollowArrived", m.State)
	case 4:
		m.Inst.Follow(m.Node, "m_onPathFollowFailed", m.State)
	case 5:
		if !m.sub {
			m.sub = true
			m.Inst.Follow(m.Node, "m_pathFollowingSubgraph", m.State)
		}
	case 6:
		if m.sub {
			m.sub = false
			m.Inst.ExitSubgraph(m.Node, "m_pathFollowingSubgraph")
		}
	}
}

// aiCounter is STUStatescriptStateCounter: an engine-kept counter and flag whose
// output variable the state clears at its end when m_resetCurrentCountWhenStateEnds holds (CODE, the client's exit: unless the host's flag
// 0x400 says the end is a teardown, it evaluates the node's +264 and on true zeroes its int and bool and writes the variable at
// +232). Its plugs are the engine's events: Event(1..8) runs the n-th of its six plugs, then m_onAbortPlug and
// m_onFinishedPlug.
type aiCounter struct{ aiState }

var counterPlugs = []string{"m_lessThanPlug", "m_lessThanEqPlug", "m_eqPlug", "m_greaterThanEqPlug", "m_greaterThanPlug", "m_notEqPlug", "m_onAbortPlug",
	"m_onFinishedPlug"}

func (c *aiCounter) event(code int) {
	if c.Active && !c.Ending && code >= 1 && code <= len(counterPlugs) {
		c.Inst.Follow(c.Node, counterPlugs[code-1], c.State)
	}
}

func (c *aiCounter) OnEnd(finished bool) {
	if data.Truthy(c.Field("m_resetCurrentCountWhenStateEnds")) && !c.Inst.Teardown {
		if v, ok := expr.Lvalue(c.Field("m_out_CurrentCount")); ok {
			c.Inst.Write(v, true, 0)
		}
	}
	c.aiState.OnEnd(finished)
}

// aiMover is STUStatescriptStateTether, STUStatescriptStateTether (role ai.tether), the state that hangs the rope on the body's mover
// (mover/rope.go). CODE, the class's read raw: it has no event handler of its own (slot 18 is the base's
// , `ret`), so no engine event ends it; its begin and end hang and drop the modifier (the
// continuous movement-mod base), slot 53 follows m_onFinishedPlug (node +0x170) when the state finishes
// , and its update (slot 14, called each instance update by
// ss_inst_tick_states) reads the movement state's rope block (+0xC0, present when flag 0x1000 is set) and aborts the
// state when its status is 2, the rope broken (mover.ropeAfterMove). That is the one way the class ends
// itself; the server's update reads the status the mover's step left (RopeHolder).
type aiMover struct {
	aiState
	broke bool // the abort is asked for
}

// RopeHolder is a world whose mover hangs the rope: RopeStatus is the status of the rope block of the state the key names
// (1 held, 2 broken), 0 while that state's rope is not hung.
type RopeHolder interface {
	RopeStatus(key [3]int) int
}

// ropeBroken is the rope block's status of a broken rope.
const ropeBroken = 2

func (m *aiMover) OnEnter() {
	m.broke = false
	m.aiState.OnEnter()
	m.Ticks()
}

func (m *aiMover) Tick() {
	if !m.Active || m.Ending || m.broke {
		return
	}
	if holder, ok := m.Inst.Comp.World.(RopeHolder); ok && holder.RopeStatus([3]int{m.Inst.ID, m.State.Index, m.State.Counter}) == ropeBroken {
		m.broke = true
		m.Request(runtime.Abort, 0)
	}
}

// aiBehaviour is STUStatescriptStateAIBehavior, the behaviour of a bot's controller. The engine's event 2 selects it and 1 deselects it, as the
// client's handler takes them: a select runs its plug m_behaviorActiveSubgraph, a deselect ends the states of that plug and follows
// m_onBehaviorDeactivated. What the engine chooses by is the behaviour's utility and conditions, which the request carries evaluated as
// "utility" and "holds"; PickBehaviour is that choice.
type aiBehaviour struct {
	aiState
	selected bool
}

// The behaviour's events, as the client's handler takes them.
const (
	BehaviourDeselect = 1
	BehaviourSelect   = 2
)

func (b *aiBehaviour) OnEnter() {
	b.selected = false
	b.aiState.OnEnter()
}

// The fields of a behaviour's request the engine chooses by (PickBehaviour): its utility, capped; its cap; whether its
// conditions hold; whether it is the one selected now.
const (
	BehaviourUtility  = "utility"
	BehaviourCap      = "cap"
	BehaviourHolds    = "holds"
	BehaviourSelected = "selected"
)

// measures puts the behaviour's utility, its cap and whether its conditions hold into its request. INFERRED, the whole
// formula: the client has no code that reads a utility factor, the cap or the controller's inertia bonus (static analysis `absence`
// of STUAIBehaviorUtilityFactor and STUAIBehaviorComponent: no PC, no console runtime record, only their
// getters reference them; `field-uses` of m_globalUtilityCap, m_utilityFactors, m_preConditions, m_currentUtility,
// m_maxNormalizedClamp and m_currentScoreInertiaBonus: no native access). The client's behaviour code (:
// , the event handler, the end) only runs the select and deselect the server's choice
// raises and keeps the selected behaviour in STUAIBehaviorComponent +0xD0. So the reading is the fields' names:
// - each factor (STUAIBehaviorUtilityFactor, 101 in the data's 70 behaviours) counts only while its m_factorPrecondition
// holds (23 set it; one with none always counts);
// - its value is m_currentUtility over m_maxExpectedUtility (1 in 80 of the 101; a scale of 0 leaves the value as is),
// clamped to [m_minNormalizedClamp, m_maxNormalizedClamp] where the factor sets them (13 and 22 do);
// - the behaviour's utility is the product of the values that count, at most m_globalUtilityCap (1 in 65, 0.95 in 2,
// 0.98 and 0.99 once, an expression once); a behaviour with no factor has utility 1;
// - a condition list (m_preConditions, in 55 behaviours) must all hold.
//
// OPEN: m_factorBehavior (the enum STUAIBehaviorUtilityFactorType: FACTOR_ALWAYS 0, FACTOR_POSITIVE_ONLY 1,
// FACTOR_NEGATIVE_ONLY 2; 1 on 5 factors and 2 on 12, none of a unit of the three missions' controllers but the hero-bodied
// units' 0x06FE n45) is read as FACTOR_ALWAYS: no reading of the other two fits every factor that sets them (0x0C7F's
// "1 clamped to 0.95, positive only" and 0x06FE's "1 - #7281 while #7281 > 0, negative only" rule out "only raises" and
// "only while the precondition fails").
func (b *aiBehaviour) measures(fields map[string]expr.Value) {
	utility := float32(1)
	for _, item := range data.Lst(b.Field("m_utilityFactors")) {
		c := data.Obj(item)
		if pre := c["m_factorPrecondition"]; pre != nil && !expr.Truthy(b.Evaluate(pre, true)) {
			continue
		}
		value := float32(expr.Float(b.Evaluate(c["m_currentUtility"], true)))
		if scale := float32(expr.Float(b.Evaluate(c["m_maxExpectedUtility"], true))); scale != 0 {
			value /= scale
		}
		if low := c["m_minNormalizedClamp"]; low != nil {
			value = max(value, float32(expr.Float(b.Evaluate(low, true))))
		}
		if high := c["m_maxNormalizedClamp"]; high != nil {
			value = min(value, float32(expr.Float(b.Evaluate(high, true))))
		}
		utility *= value
	}
	limit := float32(math.Inf(1))
	if cfg := b.Field("m_globalUtilityCap"); cfg != nil {
		limit = float32(expr.Float(b.Evaluate(cfg, true)))
	}
	holds := true
	for _, cfg := range data.Lst(b.Field("m_preConditions")) {
		if !expr.Truthy(b.Evaluate(cfg, true)) {
			holds = false
		}
	}
	fields[BehaviourUtility] = float64(min(utility, limit))
	fields[BehaviourCap] = float64(limit)
	fields[BehaviourHolds] = holds
	fields[BehaviourSelected] = b.selected
}

func (b *aiBehaviour) event(code int) {
	if !b.Active || b.Ending {
		return
	}
	switch code {
	case BehaviourSelect:
		if !b.selected {
			b.selected = true
			b.recheck.Forget() // measures reads it
			b.Inst.Follow(b.Node, "m_behaviorActiveSubgraph", b.State)
		}
	case BehaviourDeselect:
		if b.selected {
			b.selected = false
			b.recheck.Forget()
			b.Inst.ExitSubgraph(b.Node, "m_behaviorActiveSubgraph")
			b.Inst.Follow(b.Node, "m_onBehaviorDeactivated", nil)
		}
	}
}

func (b *aiBehaviour) OnEnd(finished bool) {
	if b.selected {
		b.selected = false
		b.Inst.ExitSubgraph(b.Node, "m_behaviorActiveSubgraph")
	}
	b.aiState.OnEnd(finished)
}

// PickBehaviour is the engine's choice among the behaviour requests that are on for a controller: the highest score among
// those whose conditions hold and whose utility is above zero. The
// score of a behaviour is its utility (measures); the one selected now scores its utility plus the controller's inertia bonus
// (STUAIBehaviorComponent.m_currentScoreInertiaBonus, 0.1 on every one of the data's 51 controllers), at most its cap
// (m_globalUtilityCap). INFERRED (no client code: measures): the bonus is added to the running behaviour's score to keep it
// from flipping with a challenger of nearly its worth (the name; the common reading of a utility system's inertia), and the
// global cap bounds that sum as well (a cap below 1, as 0x06FE n45's 0.98, then keeps the behaviour under one of utility 1
// even while it runs). If the cap clips the bonus and ties the scores, higher authored utility wins (0x19BD n1 over
// 0x162B n18). Other ties keep the selected behaviour, else the first. Scores are float32, as in the data.
func PickBehaviour(requests []AIState, kind string, inertia float64) (AIState, bool) {
	var best AIState
	found := false
	var bestScore, bestUtility float32
	var bestClipped bool
	for _, r := range requests {
		if r.Kind != kind || !expr.Truthy(r.Fields[BehaviourHolds]) {
			continue
		}
		utility := float32(expr.Float(r.Fields[BehaviourUtility]))
		if utility <= 0 {
			// Worth nothing is never chosen, even alone: 0xE5C's reveal scores #9647 ? 0.95 : 0, and a unit made with no reveal
			// asked for played its spawn animation and made its spawn prop 0x1A0F in the middle of a fight whenever nothing else held.
			continue
		}
		score := utility
		running := expr.Truthy(r.Fields[BehaviourSelected])
		clipped := false
		if running {
			score += float32(inertia)
			if raw, capped := r.Fields[BehaviourCap]; capped {
				limit := float32(expr.Float(raw))
				clipped = score > limit
				score = min(score, limit)
			}
		}
		winsTie := false
		if found && score == bestScore {
			if (clipped || bestClipped) && utility != bestUtility {
				winsTie = utility > bestUtility
			} else {
				winsTie = running && !expr.Truthy(best.Fields[BehaviourSelected])
			}
		}
		if !found || score > bestScore || winsTie {
			best, bestScore, bestUtility, bestClipped, found = r, score, utility, clipped, true
		}
	}
	return best, found
}

// historyKeeper is the rewinding body's trail recorder (STUStatescriptStateHistoryBuilder). Beside the request for its buffer it holds a handle to
// itself in its out variable (m_out_Handle, entity scope, listed with the write flag in the sync lists of the keeper and of the
// rewinder that reads it): the client's rewinder reads that variable through the reader
// (kind word 2, the state's index at word 2), finds the keeper state through it and takes its ring; without the handle the
// rewinder has no ring and is inert. The kind and the layout are the client's reading; that the server must write it is the
// cosmetic entity's and the anim's pattern (a state's handle in its out variable). After commits
// 40475da8 and 27999f25, whose readings these are.
//
// The handle stays when the keeper ends. The keeper ends in the frame the rewinder begins (graph 0x1A: the rewinder's stack
// st7 sets v62, which turns the switch st8 holding the keeper off), so a variable cleared at the end reaches the client in the
// same chunk as the rewinder's begin, and the rewinder reads nothing: MEASURED in vm's 2026-10-14 17:39 session (the rewind at
// frame 22817: the chunk carried var 29347 = none with state 0 on and 4 off, the client's V row of frame 22820 has 29347 of
// kind 255, and the body stood still). The client itself never clears it: the keeper's end slot is the empty nullsub (its
// : begin at +0, the nullsub at +8; the rewinder's own end, sits at +8 of its
// ), and the reader asks only that the state at the handle's index be a keeper, not that it
// be on, while the ring it reads (+448, head +464) is reset only by the keeper's begin
// and by the physics world's flag, never at its end.
//
// Beside the transform the keeper keeps its entity's health, which the rewinder that reads it restores at its end
// (rewind.OnEnd): the keeper's two modes
// (STUStatescriptHistoryType, the schema's type of both fields: NONE 0, VERBATIM 1, MIN 2, MAX 3)
// are the transform's, m_movementHistoryType at +272 (VERBATIM in 0x1A n5), which the client
// reads (its tick samples the transform only when it is not 0, and the rewinder's tick
// reads it back), and m_healthHistoryType at +276 (MAX, in all seven instances of the class), which only the
// server's health restore uses. HYPOTHESIS
// (gap-rewind-health): the second field is the health's mode, MAX the restore that only raises (RestorePools), and the rewind's
// own graph says a rewind restores health: 0x1A n47 keeps the health (STUConfigVarGetEntityCurrentRestorableHealth kind 0) in v1932 at the rewinder's begin and n48 in v7109 at its end, and n51 counts the
// stat 0x3E7 (n49) only when v7109 is the higher. The samples are taken as the client takes the transform's: at most every
// max(1/rate, 0.01) s while the keeper is on, the ring the client's size (HistoryCapacity), and kept when the keeper ends
// (the rewinder begins in that frame and reads them at its end).
//
// The transform (m_movementHistoryType not 0) is the body's place at the sample, which the rewinder takes the body back to: its begin
// asks the ring for the entry back seconds before the newest (place, below), its tick eases the
// ring's time from the newest entry's to that entry's over the rewind's length (on (now - begin) / length, the
// remaining share of the way each tick) and samples the ring there, so the hold ends on that entry's place exactly;
// its end cuts the ring at that entry.
type historyKeeper struct {
	aiState
	v       *runtime.Var
	samples []historySample
	due     int // the time (ms) of the next sample
}

// historySample is one entry of the keeper's ring: its time (ms), the entity's pools and its place (each when kept).
type historySample struct {
	at              int
	pools           [3]float64
	place           expr.Vec3
	hasPools, moved bool
}

// HealthKeeper is the world's side of a history keeper's health and of its rewinder's restore: an entity's pools now, and
// its pools raised to a value (each kind at most its maximum); false when the entity has none.
type HealthKeeper interface {
	PoolsNow(entity uint32) ([3]float64, bool)
	RestorePools(entity uint32, to [3]float64) bool
}

// HistoryCapacity is the number of entries the client allocates for a history keeper whose fields were evaluated: one more
// than the whole of duration times rate, and at least one.
func HistoryCapacity(fields map[string]expr.Value) int {
	n := int(expr.F32(expr.Float(fields["historyDuration"]) * expr.Float(fields["samplesPerSec"])))
	return max(n+1, 1)
}

func (h *historyKeeper) OnEnter() {
	h.aiState.OnEnter()
	h.v = nil
	if target, ok := expr.Lvalue(h.Field("m_out_Handle")); ok {
		h.v = h.Link(target, 0, 0.0, true, false)
	}
	if h.healthMode() != 0 || h.transformMode() != 0 {
		if n := HistoryCapacity(h.capacityFields()); len(h.samples) > n {
			h.samples = h.samples[len(h.samples)-n:]
		}
		h.due = h.Now()
		h.Ticks()
		h.sample()
	}
}

// healthMode is the keeper's m_healthHistoryType (0: no health is kept).
func (h *historyKeeper) healthMode() int { return int(data.Float(h.Field("m_healthHistoryType"))) }

// transformMode is the keeper's m_movementHistoryType.
func (h *historyKeeper) transformMode() int { return int(data.Float(h.Field("m_movementHistoryType"))) }

// index is the ring's entry back seconds before the newest (ringIndex at the keeper's rate m_samplesPerSec, +0x100).
func (h *historyKeeper) index(back float64) int {
	return ringIndex(len(h.samples), back, expr.Float(h.EvalField("m_samplesPerSec", false)))
}

// ringIndex is the entry of a ring of n entries (oldest 0) back seconds before the newest, as the client's finds
// it: back times the rate in f32, none under 0, taken off the newest entry's index, plus 0.5 and floored; before the oldest
// gives the oldest. -1 for an empty ring.
func ringIndex(n int, back, rate float64) int {
	if n == 0 {
		return -1
	}
	samples := max(expr.F32(expr.F32(back)*expr.F32(rate)), 0)
	i := int(math.Floor(expr.F32(expr.F32(float64(n-1)-samples) + 0.5)))
	return max(i, 0)
}

// place is where a rewind of back seconds takes the body: the place of the ring's entry back seconds before the newest
// (index). false when the keeper keeps no place or the entry has none: the client's rewinder then has no entry (
// gives -1 for an empty ring, its begin and tick bail at -1) and moves nothing.
func (h *historyKeeper) place(back float64) (expr.Vec3, bool) {
	i := h.index(back)
	if i < 0 || h.transformMode() == 0 || !h.samples[i].moved {
		return expr.Vec3{}, false
	}
	return h.samples[i].place, true
}

// cut is the rewind's end: the entry back seconds before the newest becomes the newest; when that is the oldest,
// or back is under f32 epsilon, the ring is emptied (head and tail -1).
func (h *historyKeeper) cut(back float64) {
	i := h.index(back)
	if i < 0 {
		return
	}
	if i == 0 || expr.F32(back) < 1.1920929e-07 {
		h.samples = nil
		return
	}
	h.samples = h.samples[:i+1]
}

// capacityFields are the duration and rate HistoryCapacity reads, evaluated now.
func (h *historyKeeper) capacityFields() map[string]expr.Value {
	return map[string]expr.Value{
		"historyDuration": h.EvalField("m_historyDuration", false), "samplesPerSec": h.EvalField("m_samplesPerSec", false),
	}
}

func (h *historyKeeper) Tick() { h.sample() }

// sample keeps the entity's pools and place when the next sample is due, and moves
// the due time on by max(1/rate, 0.01) s from where it was, so the samples keep the rate on average.
func (h *historyKeeper) sample() {
	if h.Now() < h.due {
		return
	}
	s := historySample{at: h.Now()}
	if keeper, ok := h.Inst.Comp.World.(HealthKeeper); ok && h.healthMode() != 0 {
		s.pools, s.hasPools = keeper.PoolsNow(h.Inst.Comp.Entity)
	}
	if placer, ok := h.Inst.Comp.World.(Placer); ok && h.transformMode() != 0 {
		s.place, s.moved = placer.Stands(h.Inst.Comp.Entity)
	}
	if !s.hasPools && !s.moved {
		return
	}
	fields := h.capacityFields()
	step := 0.01
	if rate := expr.Float(fields["samplesPerSec"]); rate > 0 {
		step = max(step, 1/rate)
	}
	h.due += max(secondsToMS(expr.F32(step)), 1) // from the last due time, not from now
	h.samples = append(h.samples, s)
	if n := HistoryCapacity(fields); len(h.samples) > n {
		h.samples = h.samples[len(h.samples)-n:]
	}
}

// restoreTo is the pools a rewind of back seconds restores, by the keeper's health mode: the most of each kind over the
// samples of the last back seconds before the keeper ended for mode 3 (HYPOTHESIS, gap-rewind-health: the one mode the
// install uses differs from the transform's 1; refuted by a retail rewind after a heal and a hit within its seconds that ends
// at the lower health), else the sample back seconds before (the transform's way). false when the keeper keeps no health or
// has no sample.
func (h *historyKeeper) restoreTo(back float64) ([3]float64, bool) {
	mode := h.healthMode()
	if mode == 0 || len(h.samples) == 0 {
		return [3]float64{}, false
	}
	newest := h.samples[len(h.samples)-1].at
	from := newest - secondsToMS(expr.F32(back))
	var out [3]float64
	for i := len(h.samples) - 1; i >= 0; i-- {
		s := h.samples[i]
		if s.at < from && i != len(h.samples)-1 {
			break
		}
		if !s.hasPools {
			continue
		}
		if mode != 3 {
			out = s.pools // the oldest within the window, at the end of the walk
			continue
		}
		for k := range out {
			out[k] = max(out[k], s.pools[k])
		}
	}
	return out, true
}

func (h *historyKeeper) OnEnd(finished bool) {
	if h.v != nil {
		v := h.v
		h.v = nil
		h.Unlink(v, true) // the handle stays for the rewinder that begins in this frame (above)
	}
	h.aiState.OnEnd(finished)
}

// Output is the keeper's handle: {kind 2, instance, state}.
func (h *historyKeeper) Output(slot int) expr.Value {
	return expr.Handle{Kind: 2, Instance: h.Inst.ID, State: h.Index}
}
