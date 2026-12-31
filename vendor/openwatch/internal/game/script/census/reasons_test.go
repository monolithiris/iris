// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package census_test

import "openwatch/internal/game/stu/stuname"

// lacks are the worlds that lack an interface on purpose, by "interface world", each with why. The reason starts with what it rests on:
//
//	PATH: the node has another way that works in that world (read in the code).
//	DATA: the node does what the data needs without it.
//	OPEN: nobody has read what the client does for this class in this world; the node does nothing there. A list of work, not a finding.
var lacks = reasons()

// optional are the interfaces that narrow another: a world that is not one keeps the node's whole behaviour, so it needs no
// reason; a world that lacks the interface it narrows has that one's reason.
var optional = map[string]string{
	"nodes.AIClassTaker": "narrows nodes.AIWorld: a world that is no AIClassTaker takes every class of AI state (aiState.world, nodes/ai.go)",
	"runtime.MaskReader": "narrows runtime.MaskTester: a world that is no MaskReader is asked PassesMasksOf, which reads the filter's masks itself (runtime.MasksOf)",
}

func reasons() map[string]string {
	all := map[string]string{}
	add := func(reason string, keys ...string) {
		for _, key := range keys {
			all[key] = reason
		}
	}
	add("PATH: the target search takes the base list through TargetSearcher (chooseTargets); this interface only widens it to pawns and map entities",
		"nodes.TeamWorld body", "nodes.TeamWorld made", "runtime.PawnFinder body", "runtime.PawnFinder made", "runtime.MapEntityFinder body", "runtime.MapEntityFinder made")
	add("PATH: flags come through FlagIndex (runtime.FlagDirectoryOf, nodes.bodiesPassing); passingMasks stays direct-only because FlagsOf answers 0 for what is not a body",
		"runtime.FlagDirectory body", "runtime.FlagDirectory made")
	add("PATH: tags come through TagIndex (runtime.DirectoryOf); the full directory is only asked by playstate.go:59 and the expr gates of "+stuname.STUConfigVarDoesEntityHaveTag+" and "+stuname.STUConfigVarIsValueSpecified,
		"runtime.Directory body", "runtime.Directory made")
	add("PATH: the send falls back to a plain message to the target", "nodes.Broadcaster made")
	add("OPEN: the made world keeps no mover for STUStatescriptStateSetMoverPosition; 0F68 n22 (m_defaultBodySpawnPerformanceGraph) puts a made unit at #10632's place during its Wait n21, which the client does from the state while the server's place of the unit stays (missions are on hold)",
		"nodes.MoverPlacer made")
	add("PATH: the body's EntityMaker makes the entity first", "nodes.EntitySpawner body")
	add("PATH: StateModifyHealth goes through the PackageModifier first (pickups.go:212); this is its fallback", "nodes.HealthModifier body", "nodes.HealthModifier made")
	add("PATH: StateModifyHealth goes through the PackageModifier first, whose combat path gives the package's push; the pusher is asked only on the HealthModifier fallback", "nodes.PackagePusher body", "nodes.PackagePusher made")
	add("OPEN: a map object's world gives a ModifyHealth package's amount and not its push; only the mode entity's world pushes (the mode's blasts)", "nodes.PackagePusher map")
	add("OPEN: on a body that is no AI the state aborts (aifire.go:38-47), client behaviour unread", "nodes.ComponentWorld body")
	add("PATH: a body's controller is a player, whose targeting table no world reads; the check passes and the component test decides (aifire.go weaponHeld)", "nodes.WeaponTableWorld body")
	add("PATH: the state finishes without the notice (waits.go:141), which only tells the world of an unpredicted end", "nodes.UnpredictedEnder made", "nodes.UnpredictedEnder map", "nodes.UnpredictedEnder mode")
	add("PATH: an entity other than the script's own is not hidden and showhide.go warns of it, so it is not silent", "nodes.HideWorld made")
	add("PATH: the one graph is 0x0456, the hero AI's, which the server runs as a bot's AI controller in a body world (match/herobrain.go wires its Chat); "+
		"it is filed under made only because 0x0C0E n1 compares an entity's definition with 0x118E, which holds it: no node makes 0x118E",
		"nodes.Chatter made")
	add("PATH: a PlayScript's graph runs in the world of the entity m_targets names (launch.go, LaunchOn), not the launcher's: the census files it "+
		"under the launcher's world. 0x0D1D is played by the mode's 0x0D1C n12 on var 38, the unit it made, whose body world keeps its aspects",
		"nodes.AspectWorld mode")
	add("PATH: as for AspectWorld mode, a PlayScript's graph: 0x0CBC is played by 0x0C95 n2 on GetPrimaryPossessedEntity(GetOwner), the unit's body "+
		"(0x0C95 itself by the mode's 0x0CBA n9 on var 38, the unit), and its n129 names GetOwner, that body, whose body world resolves it",
		"nodes.FriendlyResolver mode")
	add("PATH: these worlds are EntityMakers, so CreateEntity makes the entity through makeEntity first (createEntityState.OnBegin), "+
		"which reads m_rotationYaw itself (nodes/entities.go): the turn a SpawnTurner gives a spawner's entity",
		"nodes.SpawnTurner body", "nodes.SpawnTurner mode")
	add("PATH: moveTo.FramesLeft answers false without it (heldflight.go), and only a body's landing window reads it (driver/landing.go); these worlds hold no flight either (FlightHolder)",
		"nodes.FlightPeeker made", "nodes.FlightPeeker mode")

	add("OPEN: the stick's answer was removed from made entities so a trap touching a body lives (tag 0x2BD only on Mei's ice); the node warns once and stays plain; map and Mei's-ice answers are not modelled, stock's answer is not in the client", "nodes.StickWorld made")
	add("PATH: TrackMovement reads MovementWorld (movement.go:188) when the world keeps no step-before-the-frame movement (TrackedMovementWorld is the body's command-frame view, s113)", "nodes.TrackedMovementWorld mode")
	add("PATH: the place falls back to Placer.Teleport at once (motion_timed.go place); OwnPlacer only delays it for a body whose owner's client runs the state",
		"nodes.OwnPlacer made")
	add("OPEN: an entity a body's or the mode's CreateEntity makes keeps the facing SpawnEntity gives it; only map objects turn it by m_rotationYaw (TurnSpawned); client behaviour for these makers unread",
		"nodes.SpawnTurner body", "nodes.SpawnTurner mode")
	const open = "OPEN: made entity without this world, client behaviour unread"
	add(open, "nodes.AimWorld made", "nodes.Aimer made", "nodes.BodyDriver made", "nodes.BodyMover made", "nodes.BodyPusher made", "nodes.Capsuled made", "nodes.Carrier made",
		"nodes.CriterionHolder made", "nodes.FlightHolder made", "nodes.HealthKeeper made", "nodes.PickupFinder made", "nodes.PlacementWorld made",
		"nodes.PoolReader made", "nodes.Possession made", "nodes.ReplayWorld made", "nodes.ScaleWorld made", "nodes.WallTester made", "nodes.YawWorld made",
		"runtime.EntityFramer made", "runtime.EyeWorld made")
	add("OPEN: body without this world, client behaviour unread (0x0C90 n220)", "nodes.ValueKeeper body")
	const openMap = "OPEN: map object without this world, client behaviour unread"
	add(openMap, "nodes.AIWorld map", "nodes.BodyDriver map", "nodes.BodyPusher map", "nodes.Carrier map", "nodes.ConcealWorld map", "nodes.CriterionHolder map", "nodes.EntityLister map",
		"nodes.FilteredRayWorld map", "nodes.FireScorer map", "nodes.MovementWorld map", "nodes.NodeLocator map",
		"nodes.HintWorld map", "nodes.PointWorld map", "nodes.PropShooter map", "nodes.PropStriker map", "nodes.RayCaster map", "nodes.SightWorld map",
		"nodes.StatTracker map", "nodes.TaggedWorld map", "nodes.TargetMeasurer map", "nodes.TargetSearcher map", "nodes.WalkWorld map", "runtime.EyeWorld map")
	add("OPEN: the world gives no entity's rotation, so TrackTargets adds m_posOffset unturned (route.go centre); it matters only for an offset "+
		"to the side or ahead (0x1422 n5 and 0x140E n6 on a body, 0x0C5E n11 in the mode), client behaviour unread",
		"nodes.RotationWorld body", "nodes.RotationWorld made", "nodes.RotationWorld mode")
	add("OPEN: 0x01CB n16 and n72 (the death graph) on a made entity get the asked entity itself for its pets (getAllPets), client behaviour unread", "nodes.PetLister made")
	add("DATA: none of a map graph's TrackStat nodes names a secondary stat (0x0C43 n13 and n44, 0x0CDE n106 and n180, 0x1143 n32)", "nodes.SecondaryStatTracker map")
	const openMode = "OPEN: mode without this world, client behaviour unread"
	add(openMode, "nodes.AIWorld mode", "nodes.AimWorld mode", "nodes.Aimer mode", "nodes.BodyDriver mode", "nodes.BodyMover mode", "nodes.BodyPusher mode",
		"nodes.Capsuled mode", "nodes.Carrier mode", "nodes.ConcealWorld mode", "nodes.CriterionHolder mode", "nodes.EffectLinkWorld mode", "nodes.EngineSpawner mode",
		"nodes.EntitySpawner mode", "nodes.FireScorer mode", "nodes.FlightHolder mode", "nodes.InvincibleWorld mode", "nodes.MovementWorld mode",
		"nodes.NodeLocator mode", "nodes.PackageModifier mode", "nodes.Placer mode", "nodes.PoolReader mode", "nodes.PoolWorld mode", "nodes.PropShooter mode", "nodes.PetScriptStarter mode", "nodes.PropStriker mode",
		"nodes.RayCaster mode", "nodes.TargetMeasurer mode", "nodes.TeamWorld mode", "nodes.UnkillableWorld mode", "nodes.YawWorld mode",
		"runtime.EntityFramer mode", "runtime.EyeWorld mode", "runtime.MapEntityFinder mode", "runtime.PawnFinder mode")
	return all
}
