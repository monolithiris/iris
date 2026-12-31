// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package nodes has the node classes the runtime models: state classes (what they do at begin, end, on timers,
// button edges and variable changes, what they give linked variables, and their owner-frame payload) and the actions
// and conditions.
//
// Semantics: read in the PC client, field meanings from the
// client's STU type objects (field hash -> offset, matched to the offsets the class code reads). A state class not
// listed here is a plain state: it begins, follows its plugs and stays active until something ends it, which is what
// the presentation classes (UXPresenter, DataFlowMapping, Effect, ...) do on a server.
package nodes

import (
	"sync"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// ms is the client's float constant for a millisecond, 0.0010000000475.
func ms() float64 { return expr.F32(0.001) }

// reevaluate is the timer parameter of BooleanSwitch / Switch / Watch that re-evaluates.
const reevaluate = 1

// Register adds every node class of this package to a registry.
func Register(r *runtime.Registry) {
	registerSwitches(r)
	registerBlendSet(r)
	registerAnimSelect(r)
	registerObjectives(r)
	registerStack(r)
	registerViewLock(r)
	registerCollisionAnimation(r)
	registerDeflect(r)
	registerButtons(r)
	registerWaits(r)
	registerMotion(r)
	registerVolley(r)
	registerAbility(r)
	registerStructure(r)
	registerPresentation(r)
	registerPreload(r)  // preload.go
	registerAssetUse(r) // preload.go
	registerRoute(r)
	registerActions(r)
	registerConditions(r)
	registerPickups(r)
	registerDummyBots(r)
	registerGrapple(r)
	registerEntities(r)
	registerPick(r)
	registerPointFinder(r)
	registerSpawn(r)
	registerLaunch(r)
	registerPlayState(r)
	registerAuras(r)
	registerArrayKeyCounter(r) // arraykeycounter.go
	registerInArea(r)
	registerShockwave(r)
	registerSpeech(r)
	registerFriendly(r)    // friendly.go
	registerFindGrapple(r) // findgrapple.go
	registerSpray(r)
	registerTeams(r)
	registerOrders(r)
	registerCharacterPriority(r) // priority.go
	registerLedger(r)
	registerPools(r)
	registerEntityLists(r)
	registerTakeSlot(r)
	registerScore(r)
	registerStatEvents(r)
	registerGraphOverrides(r)
	registerCriteria(r)
	registerEntityVars(r)
	registerMovement(r)
	registerFlight(r) // flightpath.go
	registerHolds(r)
	registerHeroFilter(r) // herofilter.go
	registerAIFire(r)
	registerAI(r)
	registerAspects(r)
	registerPvESpawn(r)
	registerFlowTrackers(r)
	registerMatchEnd(r)
	registerEndSequence(r)
	registerAFK(r)
	registerForEach(r)
	registerPlacement(r)
	registerProbePlace(r)
	registerPlacementAim(r)
	registerTrace(r)
	registerPossession(r)
	registerTeleport(r)
	registerDropshipMover(r) // dropship.go
	registerStick(r)
	registerConceal(r)
	registerSetInvisible(r)
	registerShowHide(r)
	registerPerTarget(r)
	registerModeStage(r)
	registerProxyExit(r)
	registerSteps(r)
	registerRandomPick(r)
	registerValueLink(r)
	registerSubScriptOverrides(r)
	registerMission(r)
	registerBotAnimation(r)
	registerProbes(r)
	registerWallTest(r)
	registerMoverParams(r)
	registerPhysics(r)
	registerCredits(r)
	registerCodeValues(r)
	registerNamedEvents(r)
	registerSource(r)
	registerHeldFactors(r)
	registerTimedMoves(r)
	registerFrontend(r)
	registerUXChildren(r)
	registerKeepValues(r)
	registerDrive(r)
	registerPush(r)
	registerLeap(r)
	registerGameSpeed(r)
	registerProjectileSpeed(r)
	registerPresentationRoles(r) // last: only the presentation classes no other file models
}

// New is a registry with every node class of this package.
func New() *runtime.Registry {
	r := runtime.NewRegistry()
	Register(r)
	return r
}

// Shared is New made once, for every script that runs the classes as they are. Scripts may share it: its maps are written only
// while New fills them, and no registered factory or handler keeps state of its own (each factory makes a new state). Nothing may
// change it (State, Replace, Handler, MarkStub); a test that changes classes takes New.
var Shared = sync.OnceValue(New)

// shotTime is when shot k (0-based) leaves the gun, in ms after the volley start: R((k / rate) * 1000) in float32
func shotTime(k int, rate float64) int {
	return expr.RoundHalfAway(expr.F32(expr.F32(float64(k)/rate) * 1000.0))
}

func secondsToMS(v expr.Value) int {
	return expr.RoundHalfAway(expr.F32(expr.Float(v) * 1000.0))
}

// stateOf is the runtime behaviour of a state as the class T, nil when it is another class.
func stateOf[T any](s *runtime.State) (T, bool) {
	t, ok := s.H.(T)
	return t, ok
}
