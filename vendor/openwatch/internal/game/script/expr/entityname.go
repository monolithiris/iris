// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"

	"openwatch/internal/casc"
	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/guidname"
)

// The gp2 classes: the angle between two directions (STUConfigVarGetVec2AnglesBetweenVec3s), and three questions about an entity that the server
// answers from the stock evaluators' failure paths and leaves the rest to the host (Asker.Fact).

// AngleDeltaClass is STUConfigVarGetVec2AnglesBetweenVec3s {m_vecFrom: a direction, m_vecTo: another}: evaluates both as vectors
// (default (0,0,0)); either squared length below 1.1754944e-36 writes (0,0,0) and fails (no
// value). Each is normalised (rsqrt with one Newton step) when |len^2 - 1| > 0.008; its yaw is atan2(x, z)
// when x or z is not 0, else 0, and its pitch asin(clamp(-y, -1, 1)). The answer is the vector
// (wrap(yaw2 - yaw1), wrap(pitch2 - pitch1), 0) in degrees (* 57.29578, wraps a difference into
// [-pi, pi]; writes x and y, z 0) (PROVEN gp2).
const AngleDeltaClass = "STUConfigVarGetVec2AnglesBetweenVec3s"

// EntityVoiceClass is STUConfigVarGetEntityGender {m_entity}: looks m_entity up and
// answers the int at +0x8c of its component 78; an entity the world does not hold, or one
// without component 78, gives no value.
const EntityVoiceClass = "STUConfigVarGetEntityGender"

// EntityPlayerNameClass is STUConfigVarGetEntityHeroName {m_entity, m_upperCase}: looks m_entity up (vt+0x168); an entity the
// world does not hold writes the empty string and succeeds; a held one writes
// the name string of its player record.
const EntityPlayerNameClass = "STUConfigVarGetEntityHeroName"

// EntityNameClass is STUConfigVarGetEntityName {m_entity, m_upperCase}: evaluates m_entity; the null id (low 29 bits all
// set) gives no value (PROVEN gp2), else looks the id up
// (vt+0x168): not held, no value; held, builds the name: first the entity's string variable
// 0x0D80000000002FCD when set, then component lookups (
// ; not traced). The host answers a held entity carrying component 29 with the BattleTag it sends there (HYPOTHESIS
// for the component step; graph 1FC0's elimination label names a training bot by its notice controller's component 29).
// CCECB92D (a list of config vars m_configVars) has no runtime record: its STU holds only the STU plumbing
// , so no evaluator writes a value for it; its only placement is a view-model
// member.
const EntityNameClass = "STUConfigVarGetEntityName"

// ConfigVarListClass is STUConfigVarTuxViewModelArray {m_configVars}: no stock evaluator (see EntityNameClass's note): no value (PROVEN gp3:
// no runtime impl record in the stock catalog, the factory sets only the STU). The UX layer
// reads its m_configVars as data (OpenWatchClient ow-ui presenter.rs), which the server does not run.
const ConfigVarListClass = "STUConfigVarTuxViewModelArray"

// EntityWrapperClass is STUConfigVarGetHealthPvEProgressionScalar {m_entity}: no stock evaluator, returns no value.
// Its 60 uses are all the m_scalar of HealthPool states (a float 1.0 in the other pools), a state the client never runs
// (nodes/pools.go); the hero's health scale they stand for is applied by the match (match.healthScale), not read from this value.
const EntityWrapperClass = "STUConfigVarGetHealthPvEProgressionScalar"

// NoRecordClasses are config-var classes with no runtime record of their own or of any ancestor below STUConfigVar. A
// runtime record is the static block {new, ctor, evaluator, STU token} (STUConfigVarVec3Comp's, STUConfigVar's
// D05AEF31); no qword outside the class descriptors points at these classes' tokens or their ancestors'
// (STUConfigVarBoolBase, 1413B6A1, E896B267, 54FD3952, 7639CFC1, 1361E674, A30EF84D, 319619ED, F9C57875). The node factory
// climbs the parent chain on a miss up to STUConfigVar's ConfigVarBaseImpl, whose evaluator is
// "; ret": no value (as EntityWrapperClass, STUConfigVarGetScoreStat, STUConfigVarGetNumSeenBy).
var NoRecordClasses = [...]string{
	"STUConfigVarGetTeamTacticalInfluenceAtPosition",
	"STUConfigVarGetMissionCommonScriptFromAIMission",
	"STUConfigVarGetTimeUntilNextAllySpawn",
	"STUConfigVarGetStat",
	"STUConfigVarIsBreakableAtFullHealth",
	"STUConfigVarGetEscortPos",
	"STUConfigVarGetAICapPointProgress",
	"STUConfigVarCanHitWithBallisticProjectile",
	"STUConfigVarDifficultyNum",
	"STUConfigVarGetCapPointOwningTeam",
	"STUConfigVarGetClosestMatchingInfluenceVolume",
	"STUConfigVarGetUniquePOTGID",
	"STUConfigVarGetAIHintVolumePrimaryAxis",
	"STUConfigVarGetRandomSpawnLocEntityID",
	"STUConfigVarGetAISquadPayload",
	"STUConfigVarGetNumAIPursuingObjective",
	"STUConfigVarSpectatorBodyList",
	"STUConfigVarGetAIPropAvgVelocity",
	"STUConfigVarAIPropPosition",
	"STUConfigVarHasEscortPos",
	"STUConfigVarAIGetNumConsecutivePathFindFailures",
	"STUConfigVarIsEntityOnCapPoint",
	"STUConfigVarGetCurrentAIStance",
	"STUConfigVarGetMissionFlowScriptFromAIMission",
	"STUConfigVarGetActiveCostForSpawnFamily",
	"STUConfigVarGetTacticalVolumeCentroid",
	"STUConfigVarAITestNoPathStuckOnSmallIsland",
	"STUConfigVarGetEstimatedCostRemainingForSpawnFamily",
	"STUConfigVarGetParametricMoverPreviousCheckpoints",
	"STUConfigVarCGLogicMaybeCacheEvaluateOnce",
	"STUConfigVarGetAISquadDestination",
	"STUConfigVarGetAIDestination",
	"STUConfigVarAIStance",
	"STUConfigVarPlayOfTheGameEntity",
	"STUConfigVarAIGetNumConsecutivePathFollowFailures",
	"STUConfigVarGetMissionSpecificScriptFromAIMission",
	"STUConfigVarAIFindPathableRoot",
	"STUConfigVarGetAIOwningSpawnFountain",
	"STUConfigVarSegmentIntersectsWithKillShape",
	"STUConfigVarGetFlowFromHandle",
	"STUConfigVarGetGameInfoSnapshotInterval",
	"STUConfigVarGetAIHintVolumeActive",
	"STUConfigVarGetKnockerback",
	"STUConfigVarIsPositionOnMainPathIsland",
	"STUConfigVarGetTacticalVolumeID",
	"STUConfigVarIsCapPointUnderAttack",
	"STUConfigVarGetFixedRNGInitialIndex",
	"STUConfigVarAIFindDirectionToMainPathIsland",
	"STUConfigVarGetSpawnBotHerores",
	"STUConfigVarGetAISquadCapPoint",
	"STUConfigVarAICantBeClassifiedToPathArea",
	"STUConfigVarAIHasSquadDestination",
	"STUConfigVarGetNumAIBotEntities",
	"STUConfigVarGetAIPathDestinationPos",
	"STUConfigVarGetNumAISpawnDataEntities",
}

// NoValueEvaluatorClasses are the config-var classes whose evaluator slot (+0x20) is, "; ret":
// no value. The other 17 schema classes are data classes (read as
// fields, never evaluated) and are not listed.
var NoValueEvaluatorClasses = [...]string{"STUConfigVarGetReplayErrorStrings", "STUConfigVarGatherGameParticipantBodies", "STUConfigVarInternalOnly"}

// FalseEvaluatorClasses are the config-var classes that unconditionally evaluate to false regardless of context.
// STUConfigVarIsGameModeLegacy and STUConfigVarIsInternalBuild are answered in the runtime (runtime.World.Native) and are not listed here.
var FalseEvaluatorClasses = [...]string{
	"STUConfigVarIsPlatformMac",
	"STUConfigVarIsCurrentPvPPhaseSetupOrMain",
	"STUConfigVarIsBetaBuild",
	"STUConfigVarPsPlusPurchasePromptEnabled",
	"STUConfigVarIsPlatformXboxOne",
	"STUConfigVarIsPlatformXBL",
	"STUConfigVarIsPlatformOrbis",
	"STUConfigVarIsConsoleActiveUserValid",
	"STUConfigVarHasPSPlusPurchaseDiscount",
	"STUConfigVarHasPSPlus",
	"STUConfigVarIsPlatformPSN",
	"STUConfigVarIsPlatformNSO",
	"STUConfigVarIsPlatformSwitch",
	"STUConfigVarIsHotReloading",
	"STUConfigVarIsPlatformConsole",
}

// ResourceEntityClass is STUConfigVarGetAIDifficultyGUID {m_resourceKey, m_controllerID}, a STUConfigVarResource over an entity: no value, as
// EntityWrapperClass. Its 9 uses (m_resourceKey null in all) are BooleanSwitch and
// "Yes or no" conditions, a Switch and two text parameters, which then read no value.
const ResourceEntityClass = "STUConfigVarGetAIDifficultyGUID"

// KeyBindingLabelClass is STUConfigVarGetPhysicalButtonAssetForLogicalButton: the key the local player bound to an input. CODE evaluator reads the
// client's input binding table; with no table it hands
// the id 0 and succeeds, so the server, which holds no bindings, answers Asset(0). 345 of its 347 uses are HUD
// texts (UX presenters, tips) the server does not evaluate.
const KeyBindingLabelClass = "STUConfigVarGetPhysicalButtonAssetForLogicalButton"

// KeyLabelTextClass is STUConfigVarGetPhysicalButtonForLogicalButton: the text of the key the local player bound to an input. CODE evaluator
// reads the same binding table; with no table it hands the empty string and
// succeeds, so the server answers "".
const KeyLabelTextClass = "STUConfigVarGetPhysicalButtonForLogicalButton"

// LowViolenceClass is STUConfigVarIsLowViolenceModeEnabled (no fields): whether the local client shows low violence. CODE evaluator asks
// service 9 through: true when its +0x2BE (the player's low-violence
// option; the options page publishes its inverse as 0x0D8000000000874F ShowLowViolenceOption) or its +0x1341
// is set; always answered (al=1).
// The server holds no local player's options: it answers false, the value of a client whose lobby sends no
// ForceLowViolence (ours sends none) and whose option is off (HYPOTHESIS for the option: a client preference the client
// does not report). Its uses are hit specs' m_hiddenWhileStuckToTarget (Hanzo's arrows, 0x0B9).
const LowViolenceClass = "STUConfigVarIsLowViolenceModeEnabled"

// MaterialTierClass is STUConfigVarIsUsingColorblindTeamColor (no fields): whether the local client's selected material tier is 2. CODE evaluator
// asks the context for the local game client (vt+0x70 vt+0x240): with none it answers nothing (returns 0; a
// listener re-polls with code 46); with one it answers Bool(the client-manager table's selected tier (+0x390, service +0x140
// read through) == 2) and re-polls with 48. The tier is a client-side choice made in the table's ctor
// with no network writer. The server is no game client and holds no such table: it answers nothing, as
// does without one. Its uses are client presentation (effects, cosmetic entities, the team-colour switches 0x623 n15
// and 0x1A5A n93/n109, the screen flash 0x1A5A n43).
const MaterialTierClass = "STUConfigVarIsUsingColorblindTeamColor"

// LocalClientEntityClass is STUConfigVarGetGlobalEntity (no fields): an entity of the local game client. CODE evaluator asks the
// context for the local game client (vt+0x70 vt+0x240, as MaterialTierClass): when it is the manager, or of
// type with a non-null vt+0x110, it answers the entity id vt+0x110's object gives (vt[0], written as an entity by
// ); otherwise, and with no game client, the null id, answered. Its uses read the entity's
// HasActiveScreen (29350) for screen-bound UI (0x284, 0x180A, 0xC1F). The server is no game client: the null entity.
const LocalClientEntityClass = "STUConfigVarGetGlobalEntity"

// InQueueClass is STUConfigVarInMatchmaking (no fields): whether the local client is in a matchmaking queue. CODE evaluator
// answers, the state builds from the client's matchmaking service (: +0x380 set 8, a search
// started before +0x398 4, +0xB8 == 4 with +0x78 bit 1 2, ...) being not 0; always answered. The server is no queuing
// client and holds no such service: it answers false. Its uses are menu screens (0x0B82 n41, the search screen) the
// server does not run.
const InQueueClass = "STUConfigVarInMatchmaking"

// HeroIconClass is STUConfigVarGetHeroIcon {m_hero (m_hero, +0x20), m_portrait (+0x28), m_useLargeIcon (+0x30)}: evaluates
// m_hero and m_portrait as assets and m_useLargeIcon as a bool, each unset as 0/false. No hero, or a GUID
// that res_get does not load as an STUHero, writes Asset(0) and succeeds (
// with rdx 0, al 1). Else, with m_useLargeIcon set, the answer is the hero's image 0x0D800000000040C8 (: the record's
// m_portraits entry with that m_id, its m_texture; 0 when none matches); without it, the image keyed by m_portrait, except
// that key 0x0D800000000040C9 first takes the local player's own value for the hero when
// that is not 0. The server has no local player: it answers the table (HYPOTHESIS that the player value is
// 0 for a stock profile; it is a client preference, not server data). The hero records' tables come from the install
// (data/game_heroes_174.json "images", dumped from STUHero m_portraits).
const HeroIconClass = "STUConfigVarGetHeroIcon"

// heroIcon is HeroIconClass's value; false leaves it to Native (a context that does not hold the hero record).
func heroIcon(o Config, ctx Context) (Value, bool) {
	hero, _ := Evaluate(o["m_hero"], ctx).(Asset)
	if hero.GUID == 0 || casc.AssetType(hero.GUID) != 0x075 {
		return Asset{0}, true
	}
	key := uint64(guidname.IdentifierHeroImageLarge)
	if !Truthy(Evaluate(o["m_useLargeIcon"], ctx)) {
		a, _ := Evaluate(o["m_portrait"], ctx).(Asset)
		key = a.GUID
	}
	images, ok := ctx.(HeroImages)
	if !ok {
		return nil, false
	}
	texture, known := images.HeroImage(hero.GUID, key)
	if !known {
		return nil, false
	}
	return Asset{texture}, true
}

// angleDelta is AngleDeltaClass's value. Each vector is read with the default (0, 0, 1) for one absent, failing or no vector
func angleDelta(o Config, ctx Context) Value {
	a, b := vecOrForward(o["m_vecFrom"], ctx), vecOrForward(o["m_vecTo"], ctx)
	yawA, pitchA, ok := dirAngles(a)
	if !ok {
		return nil
	}
	yawB, pitchB, ok := dirAngles(b)
	if !ok {
		return nil
	}
	const deg = float32(57.29578)
	return Vec3{X: float64(wrapPi(yawB-yawA) * deg), Y: float64(wrapPi(pitchB-pitchA) * deg)}
}

// dirAngles are a direction's yaw and pitch as takes them; false for a vector too short to normalise.
func dirAngles(v Vec3) (yaw, pitch float32, ok bool) {
	x, y, z := float32(v.X), float32(v.Y), float32(v.Z)
	l2 := x*x + y*y + z*z
	if l2 < 1.1754944e-36 {
		return 0, 0, false
	}
	if d := l2 - 1; d > 0.008 || d < -0.008 {
		r := float32(1 / math.Sqrt(float64(l2)))
		x, y, z = x*r, y*r, z*r
	}
	if x != 0 || z != 0 {
		yaw = float32(math.Atan2(float64(x), float64(z)))
	}
	s := -y
	if s > 1 {
		s = 1
	} else if s < -1 {
		s = -1
	}
	return yaw, clientmath.Asinf(s), true
}

// wrapPi is 's wrap of an angle difference into [-pi, pi].
func wrapPi(d float32) float32 {
	const pi, tau = float32(math.Pi), float32(2 * math.Pi)
	if d <= pi && d >= -pi {
		return d
	}
	if d > 0 {
		d -= tau
	} else {
		d += tau
	}
	if d > 3*pi || d < -3*pi {
		d = float32(math.Mod(float64(d), float64(tau)))
	}
	if d > pi {
		d -= tau
	} else if d < -pi {
		d += tau
	}
	return d
}

// entityQuestion is the value of EntityVoiceClass, EntityPlayerNameClass and EntityNameClass: the stock failure answers for
// the null id and an entity the world does not hold, else the host's fact; ok false leaves the class to Native.
func entityQuestion(class string, o Config, ctx Context) (Value, bool) {
	entity := ToEntity(Evaluate(o["m_entity"], ctx))
	if NoEntity(entity) || !ctx.EntityValid(entity) {
		switch class {
		case EntityPlayerNameClass:
			return "", true
		case EntityNameClass:
			// the null id fails; any other id the world does not hold fails in: its lookup (vt+0x168 at
			//) gives null and jumps to the return with al = 0 (PROVEN gp3)
			return nil, true
		}
		return nil, true
	}
	if a, ok := ctx.(Asker); ok && a.Asks() {
		if v, known := a.Fact(class, entity, o); known {
			return v, true
		}
	}
	if class == EntityVoiceClass {
		// component 78 is not modelled on the server: a held entity reads as one without it (HYPOTHESIS)
		return nil, true
	}
	return nil, false
}
