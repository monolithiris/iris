// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"strings"

	"openwatch/internal/game/clientcomp"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Fact implements runtime.Asked: what a body's world knows of the entities the asked classes name. Of its own body (the
// body, or its partner, which GetOwner names): its facing (the body's, else the command's aim), its place, velocity and
// speed scale from the mover, its maximum health, whether it is On Fire, its controller and that it is no bot, and the ground's pitch
// under points round it; of its controller, its fire and that it is no bot; of a made entity, its place. The body's pose
// is answered first, the same in every graph (bodyPoseNative).
func (w *BodyWorld) Fact(class string, entity uint32, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if v, ok := w.bodyPoseNative(class, cfg, instance); ok {
		return v, true
	}
	self := w.isSelf(entity)
	controller := w.Controller != 0 && entity == w.Controller
	switch class {
	case "STUConfigVarGetEntityYaw":
		if self && w.Facing != nil {
			return yawDegrees(w.Facing[0]), true
		}
		if self && w.View != nil {
			return viewYawDegrees(*w.View), true
		}
		if v, ok := w.otherYaw(entity, self); ok {
			return v, true
		}
	case StartPosition:
		// CODE 0xCE47D0 -> 0xD1A410: of ANY entity the world holds, row 3 of its transform (the view's, else the world's) plus row 1 times 0xD9F3F0's
		// height (the mover's eye, 1.55 with none). The Native answer is the asker's own: a body's graph asking a bot's eye got its own.
		if at, ok := w.eyeOf(entity, self); ok {
			return at, true
		}
	case "STUConfigVarGetEntityPitch", expr.MovePitchClass:
		if self && w.Facing != nil {
			return wordDegrees(w.Facing[1]), true
		}
		if self && w.Look != nil {
			return wordDegrees(w.Look[1]), true
		}
		if class == "STUConfigVarGetEntityPitch" && !self {
			// a made entity's pitch (0xd1c220, no view component: its world rotation; MadeAngles). Unanswered, every
			// body's 026A n17 read the pitch of the made entities it was handed (dynamic var 38) as null (nl4 e2e census)
			if angles, ok := w.Made.(MadeAngles); ok {
				if d, held := angles.PitchDegrees(entity); held {
					return d, true
				}
			}
		}
		if class == expr.MovePitchClass {
			// 0xCDBA20: another entity's movement state, 0.0 with no movement component or no such entity
			if facts, ok := w.otherFacts(entity); ok && facts.Pitch != nil {
				return wordDegrees(*facts.Pitch), true
			}
			return 0.0, true
		}
		if !self {
			// STUConfigVarGetEntityPitch (0xd1c220) of a body or bot: its view's pitch, else its upright transform's 0
			if facts, ok := w.otherFacts(entity); ok && (facts.Pitch != nil || facts.Place != nil) {
				if facts.Pitch != nil {
					return wordDegrees(*facts.Pitch), true
				}
				return 0.0, true
			}
		}
	case expr.EntityPlayerNameClass:
		// the BattleTag of an entity carrying component 29, as the match sends it (EntityFacts.Name)
		if facts, ok := w.otherFacts(entity); ok && facts.Name != nil {
			return *facts.Name, true
		}
	case expr.EntityNameClass:
		// the client's builder 0xDA3F80 over what the match sends (EntityName); m_upperCase upper-cases it (0xD1BE50 tests it
		// by 0x90BFC0; the console's 0x20EA230 maps the copy)
		if name, ok := EntityName(entity, w.otherFacts, w.HeroNames); ok {
			if instance != nil && expr.Truthy(expr.Evaluate(cfg["m_upperCase"], instance.Context(nil))) {
				name = strings.ToUpper(name)
			}
			return name, true
		}
	case "STUConfigVarGetEntityUpVector":
		// another entity's up axis (0xcee410 -> 0xd1b5e0 row 1): a made entity's rotation (entities' answer for its own world), an upright body or bot
		if !self {
			if axes, ok := w.Made.(MadeUp); ok {
				if up, held := axes.UpOf(entity); held {
					return up, true
				}
			}
			if w.otherKnown(entity) {
				return expr.Vec3{Y: 1}, true
			}
		}
	case ViewDirection, aimForward:
		// STUConfigVarGetEntityFacingVector of another entity (evaluator 0xcc94d0 -> 0xd18780 on the entity m_entity names): a body the match
		// moves faces (sin yaw, 0, cos yaw), a placed entity its rotated +Z (as mapobjs facingOf). Unanswered, every
		// Practice Range training bot's controller read its pawn's facing as null (0BC1 n14 / 0B92 -> var 7139; nl2 golden
		// census). Level: the pitch of a training bot's view is not on the match's books (HYPOTHESIS, 0 pitch).
		// A body with no view of its own (an AI's body, which no command aims: 0xD7E n41 casts along it) answers as another does.
		if entity != 0 && (!self || w.View == nil) {
			if axes, ok := w.Made.(MadeUp); ok {
				if f, held := axes.ForwardOf(entity); held {
					return f, true // a made entity: its rotated +Z, not the asking body's view (the Native answer)
				}
			}
			if facts, ok := w.otherFacts(entity); ok && facts.View != nil {
				return *facts.View, true
			}
			if facts, ok := w.otherFacts(entity); ok && facts.Yaw != nil {
				return expr.Vec3{X: expr.F32(math.Sin(*facts.Yaw)), Z: expr.F32(math.Cos(*facts.Yaw))}, true
			}
			if w.RotationOf != nil {
				if q, ok := w.RotationOf(entity); ok {
					x, y, z, qw := q[0], q[1], q[2], q[3]
					return expr.Vec3{X: expr.F32(2 * (x*z + qw*y)), Y: expr.F32(2 * (y*z - qw*x)), Z: expr.F32(1 - 2*(x*x+y*y))}, true
				}
			}
		}
	case "STUConfigVarGetEntityPosition", "STUConfigVarGetProjectileLogicalPosition":
		if self && w.Origin != nil {
			return *w.Origin, true
		}
		if !self && w.Made != nil {
			if place, ok := w.Made.Place(entity); ok {
				return place, true
			}
		}
		if !self && w.AI.Place != nil {
			if place, ok := w.AI.Place(entity); ok {
				return place, true
			}
		}
		if !self {
			// a player's body or a training bot, where the match knows its feet (as Position answers them)
			if facts, ok := w.otherFacts(entity); ok && facts.Place != nil {
				p := facts.Place
				return expr.Vec3{X: expr.F32(p[0]), Y: expr.F32(p[1]), Z: expr.F32(p[2])}, true
			}
			// a map entity (a marker, an object) where the match places it for this body (PlaceOf)
			if w.PlaceOf != nil {
				if p, ok := w.PlaceOf(entity); ok {
					return expr.Vec3{X: expr.F32(p[0]), Y: expr.F32(p[1]), Z: expr.F32(p[2])}, true
				}
			}
		}
	case "STUConfigVarGetEntityVelocityVector", "STUConfigVarGetEntitySurfaceVelocityVector":
		// STUConfigVarGetEntitySurfaceVelocityVector (evaluator 0xcc79d0 -> 0xd1f7f0, its only caller; obfuscated) always writes a vector of the entity
		// m_entity: Symmetra's teleporter (0x15F5 n19) leads the exit's place by it times STUConfigVarGetCommandFrameDuration (0xcf26e0: a world
		// millisecond count * 0.001) * 4: it is the entity's velocity. PROVEN (hy2): 0xd1f7f0 needs component 28 (0xbe76f0,
		// the movement one), reaches an entity through 0xdab340/0xc63a90 and returns component 1's 16-byte vector +0x1d0
		// (0xd1fd34), zero when any step fails; its writer 0x1b0a370 (called at 0x1b58b58) stores (+0x160 - +0x1a0) * the
		// scene's +0x494 (0x1b0a677), the position now less the one before times 1 / (step * time scale) (0x1b58052:
		// 1 / (+0x490 * +0x488), 0 for no step), or the parent's (+0x288) +0x1d0 for an attached entity (0x1b0a52c), zero
		// with no parent (0x1b0a542) or when the update has no step (0x1b58b01),
		// a made entity's measured by the made set (below, entities.Set.measure, vl1); the self/facts answers come first.
		// Before lv9, unanswered, it was null, and place + null is the scalar 0 (vectorArith): the teleport went nowhere.
		if self && w.Velocity != nil {
			return *w.Velocity, true
		}
		if !self {
			if facts, ok := w.otherFacts(entity); ok && facts.Velocity != nil {
				v := facts.Velocity
				return expr.Vec3{X: expr.F32(v[0]), Y: expr.F32(v[1]), Z: expr.F32(v[2])}, true
			}
		}
		if class == "STUConfigVarGetEntitySurfaceVelocityVector" && w.Made != nil {
			// a made entity's: its place now minus the step before's over the step (entities.Set.measure, PROVEN vl1:
			// writer 0x1b0a370), its parent's when attached; a still entity (the teleporter's exit) reads zero
			if made, ok := w.Made.(interface {
				Velocity(entity uint32) (expr.Vec3, bool)
			}); ok {
				if v, ok := made.Velocity(entity); ok {
					return v, true
				}
			}
		}
		if class == expr.VelocityClass {
			// 0xd1fd80 writes (0,0,0) for an entity without a mover or one the world does not hold (expr.VelocityClass)
			return expr.Vec3{}, true
		}
	case expr.ParticipantSlotClass:
		if facts, ok := w.otherFacts(entity); ok {
			if facts.Slot != nil {
				return *facts.Slot, true
			}
			return -1, true
		}
	case expr.HeadAimClass:
		// CODE 0xD15800: the aim updater's direction, else (no such entity, no component 0x27, no updater) the zero vector
		if facts, ok := w.otherFacts(entity); ok && facts.HeadAim != nil {
			return *facts.HeadAim, true
		}
		return expr.Vec3{}, true
	case expr.GravityClass:
		// CODE 0xCE3EB0 (expr.GravityClass): the mover's gravity vector, (0, -10, 0) for no entity or one with no mover
		if facts, ok := w.otherFacts(entity); ok {
			return expr.GravityOf(facts.GravityScale), true
		}
	case "STUConfigVarGetEntityCollisionRadius":
		if facts, ok := w.otherFacts(entity); ok && facts.Radius != nil {
			return expr.F32(*facts.Radius), true
		}
	case "STUConfigVarGetEntityVisualMovementSpeedScalar":
		// nl7, CODE 0xCD3570 (the evaluator of m_entity, +0x10): an entity with a mover (component 0x1F) gives the mover's
		// float +0x4D8 (0xCD38CA), a held entity without one the constant 1.0 (0xCD38B5, rva 0x25E17C0), an id that is
		// invalid or names no held entity 0.0 (0xCD38E3, xorps); every path writes and succeeds, so the answer is never null.
		if self && w.SpeedScale != nil {
			return *w.SpeedScale, true
		}
		if facts, ok := w.otherFacts(entity); ok {
			switch {
			case facts.SpeedScale != nil:
				return expr.F32(*facts.SpeedScale), true
			case entity == 0:
				return expr.F32(0), true
			}
			return expr.F32(1), true
		}
		if self {
			// the body before the first command that names its mover's scale, in a world without the match's facts: a mover with
			// no mods (1, HYPOTHESIS: the client mover's +0x4D8 before its first step is not read)
			return expr.F32(1), true
		}
	case "STUConfigVarGetEntityKnockbackScalar":
		// the entity's knockback scale: the mover's mods scalar of index 0x1A, 1 with none (expr.entityFacts; the mover's
		// push uses the same, mover/knock.go). Unanswered it was null and Rocket Punch's struck body (0xD07 n66 and n59:
		// STUConfigVarGetEntityKnockbackScalar() > 0) took neither the throw n58 nor the wall test n43, so the wall slam n17 never came (rp1).
		// rp2: the client's evaluator 0xCDAD70 reads it of ANY entity the config names (A83C2C26, +0x10): the entity's
		// component's float +0x4DC (0xCDB0B5), and when the entity is null, unheld or has no such component it writes the
		// constant 1.0 (rva 0x25E17C0, 0xCDB0CA) and succeeds. So a training bot, a pet or a made body struck by a knockback
		// (Rocket Punch 0xD07 running in the bot's statescript) answers 1 or its own mods' scale, never null.
		if self && w.KnockScale != nil {
			return *w.KnockScale, true
		}
		if !self {
			if facts, ok := w.otherFacts(entity); ok && facts.KnockScale != nil {
				return expr.F32(*facts.KnockScale), true
			}
		}
		return expr.F32(1), true
	case "STUConfigVarGetEntityCombinedMaxHealth":
		if self && instance != nil {
			if v := instance.Comp.EntityVar(hudMaxHealth, false); v != nil && v.Value() != nil {
				return expr.Float(v.Value()), true
			}
		}
		// fx10: the client's evaluator 0xcf12a0 asks 0xd17ae0 of ANY entity m_entity names (self by default, 0xcf12e4): it
		// finds the entity's health component (0xbcc870 slot lookup) and answers its maximum (component vt+0x50,
		// 0xd17da6 -> 0xd17db0). Symmetra's Photon Barrier pet (graph 156B n20) asks its own, which no HUD var holds.
		if most, ok := w.maxHealthOf(entity, self); ok {
			return expr.F32(most), true
		}
		// nl7, CODE: 0xd17ae0 writes 0 and succeeds for a held entity without a health component: the component pointer
		// masked at 0xd17d87 is null, 0xd17d8a branches to 0xd17dc4 / 0xd17dc6 (P3.B179, P3.B202). A body's graph (0EE3) asks
		// a made entity before its HealthPool state; the body itself is held before its own; a player's entity is held and
		// carries no component 51. An entity the world does not hold fails without a write (0xd17b2b -> 0xd17dd7): no
		// answer here, so the evaluator's other world may answer it. Only a world that knows every body's pools
		// (BodyPools) can tell a held entity has none.
		if made, ok := w.Made.(MadeWithoutPools); ok && !self && made.HasNoPools(entity) {
			return expr.F32(0), true
		}
		if self && !w.HasPools {
			return expr.F32(0), true
		}
		if !self && entity != 0 && w.BodyPools != nil {
			if w.otherKnown(entity) {
				return expr.F32(0), true
			}
		}
	case "STUConfigVarHasHighlightStat":
		if (self || controller) && w.Fire != nil {
			return w.Fire.OnFire(), true
		}
		if facts, ok := w.otherFacts(entity); ok && facts.OnFire != nil {
			return *facts.OnFire, true
		}
		// 0xCD2370: the entity's record (0xDA6910: its 43's controller, else itself with 44) and that record's component 64
		// (0xBCAF90: word 1 bit 0), whose +0x1D2 it answers; with no record or no 64 it writes no value and succeeds
		// (0xCD26E5). A body with no On Fire of its own (a made body: the earlier path's OR14, whose 43 names its AI
		// controller, which has no 64) and any other entity the match knows without one are that case.
		if self || controller {
			return nil, true
		}
		if w.otherKnown(entity) {
			return nil, true
		}
	case turnClass:
		// STUConfigVarGetEntityVisualYawInDegrees of another entity (0xCD4990: component 28's transform, 0xC62940, atan2f(x, z) * 57.29578); no component or no entity: 0.0
		// (0xCD4CC6). bodyPoseNative answered the body's own above.
		if facts, ok := w.otherFacts(entity); ok && facts.Yaw != nil {
			return expr.F32(math.Atan2(math.Sin(*facts.Yaw), math.Cos(*facts.Yaw)) * 180 / math.Pi), true
		}
		return 0.0, true
	case "STUConfigVarGetPrimaryPossessorEntity":
		if entity == w.body {
			if w.Controller != 0 {
				return expr.Entity{ID: w.Controller}, true
			}
			if made, ok := w.Made.(runtime.Controlled); ok {
				if controller, known := made.ControllerOf(entity); known {
					return expr.Entity{ID: controller}, true
				}
			}
			// AI bodies without a separate controller keep their AI variables
			// on the body itself, including the target (#1650).
			if w.AIValues != nil {
				return expr.Entity{ID: w.body}, true
			}
		}
		if facts, ok := w.otherFacts(entity); ok {
			return expr.Entity{ID: facts.Controller}, true
		}
	case expr.CharacterMoverClass:
		// component 31 (0xcf3cb0 -> 0x182c470 with 0x1f): the client builds an entity with it from its definition's classes and
		// what the create reader adds (clientcomp.Created); an entity the client does not hold answers false
		if w.Components != nil {
			if classes, known := w.Components(entity); known {
				return clientcomp.Created(classes, clientcomp.CharacterMover), true
			}
		}
	case expr.HumanControlledClass:
		// the body's own: its controller (w.Controller, a player's entity; a bot's body has none) unless that is an AI's
		if entity == w.body && w.Controller != 0 {
			return !w.botController(w.Controller), true
		}
		if human, known := HumanControlled(entity, w.otherFacts); known {
			return human, true
		}
	case "STUConfigVarIsEntityAIBot":
		// whether the entity carries component 0x5C (0xbc1d30): a training bot's AI controller does (its definition ...1404),
		// its body and a player's body or entity do not. The match's facts answer every entity it knows, the body and its
		// controller too (a bot's gun asks it of DB742151(self), its controller: 0xBA3 n28's damage), else false for those.
		if (entity == w.body || entity == 0) && w.AIValues != nil { // a mission unit's body: its own AI (AIValues)
			return true, true
		}
		if controller && w.Played {
			// DATA: a unit's damage asks this of the body's possessor (0x102E n56), its animation set of the body's controller (0x1231 n31)
			asked, _ := cfg["m_controllerEntity"].(expr.Config)
			return asked["$"] == "STUConfigVarGetPrimaryPossessorEntity", true
		}
		if facts, ok := w.otherFacts(entity); ok {
			return facts.Bot, true
		}
		if entity == w.body || controller {
			return false, true
		}
	case expr.PrimaryPossessorClass:
		// 0xd14700: the entity's component 86 (STUAIMovementComponent, the AI mover's; word 1 bit 0x16), else that of 0xda5e40(entity, the world's vt+0x240), asks
		// 0xbc2dd0: its int +0x248 >= 0 and more. No such component: false (0xd14bf5), so a player, a body and a made entity. HYPOTHESIS, for a
		// training bot, which has it: false too, its +0x248 is not on the match's books.
		if w.otherKnown(entity) {
			return false, true
		}
	case "STUConfigVarGroundPitch":
		if self && instance != nil {
			return w.groundPitch(cfg, instance)
		}
	case expr.ParticipantAtClass:
		// the participant of team (the entity argument) at slot m_slot (expr.ParticipantAtClass); none: the null entity
		if w.ParticipantAt == nil {
			return nil, false
		}
		id, known := w.ParticipantAt(int(int32(entity)), expr.ToInt(cfg["m_slot"], 0))
		if !known {
			return nil, false
		}
		return expr.Entity{ID: id}, true
	case expr.EntityAtSlotClass:
		// the pawn of team (the entity argument)'s participant at slot m_slot (expr.EntityAtSlotClass); none: the null entity
		if w.ParticipantAt == nil {
			return nil, false
		}
		id, known := w.ParticipantAt(int(int32(entity)), expr.ToInt(cfg["m_slot"], 0))
		if !known {
			return nil, false
		}
		if id == 0 {
			return expr.Entity{}, true
		}
		return w.pawnOf(id)
	case expr.SpectateOptionsClass:
		// the options of the spectator entity against the mask (expr.SpectateOptionsClass)
		if w.SpectateOptions == nil {
			return nil, false
		}
		flags, known := w.SpectateOptions(entity)
		if !known {
			return nil, false
		}
		return expr.SpectateOptionsSet(flags, cfg), true
	case expr.CameraBookmarkClass:
		// the static camera m_bookmarkIdx as the client's evaluator answers it (expr.CameraBookmarkClass): a map of the found
		// flag, the position, the facing and the field of view (the 20312's f32, which 0D04 n37 sends the camera in 0x17BA and
		// 055A n237 makes its #9362), keyed by their identifiers
		if w.CameraBookmark == nil {
			return nil, false
		}
		position, facing, fov, found := w.CameraBookmark(expr.ToInt(cfg["m_bookmarkIdx"], 0))
		vec := func(v [3]float64) expr.Vec3 {
			return expr.Vec3{X: expr.F32(v[0]), Y: expr.F32(v[1]), Z: expr.F32(v[2])}
		}
		return expr.Map{Items: []expr.MapItem{
			{Key: expr.Asset{GUID: cameraBookmarkFound}, Value: found},
			{Key: expr.Asset{GUID: cameraBookmarkPosition}, Value: vec(position)},
			{Key: expr.Asset{GUID: cameraBookmarkFacing}, Value: vec(facing)},
			{Key: expr.Asset{GUID: cameraBookmarkFloat}, Value: expr.F32(fov)},
		}}, true
	case expr.KilledByClass:
		// expr.KilledByClass: no health component, no value; dead, the entity credited with the death; alive, the null entity
		if w.KilledBy == nil {
			return nil, false
		}
		killer, dead, known := w.KilledBy(entity)
		if !known {
			return nil, false
		}
		if !dead {
			killer = 0
		}
		return expr.Entity{ID: killer}, true
	case expr.TeamSlotsClass:
		// the places of the team m_team in the game's team list. CODE 0xCE48D0 (the class's evaluator) evaluates m_team (+0x10;
		// -1 without one) and asks 0xD9DB40, which answers the team list entry of that team (+0x60) its places (+0x61), else
		// the entry of team 5's, else 0 (expr.evaluateAsked passes the team as the entity).
		if w.TeamSlots == nil {
			return nil, false
		}
		n, _ := w.TeamSlots(int(int32(entity)))
		return n, true
	case hardPointClass, bodyHardPointClass:
		// where a hard point of the entity's model is in the world. CODE 0xCF5440 (the class's evaluator, slot 4 of its vtable
		// 0x266AED8): it evaluates the entity (+0x10, the invalid entity by default) and the hard point (+0x18, an asset) and
		// asks 0xD19970, which finds the entity's model component and poses its skeleton (a 0xDAA0-byte frame; the rest is junk
		// code) for the hard point's world place. Here the match's HardPoint (posed in the entity's
		// playing clip, match/models.go entityClip), else the body's own model in its bind pose (ModelNodeInWorld). False for an
		// entity whose model the world does not know.
		// STUConfigVarGetEntityVisualHardPointPosition (bodyHardPointClass, see models.go) answers the same: its 0xD21470 poses the hard point through 0x1AFCD30
		// as 0xD19970 does (gp5, PROVEN), so the match's posed HardPoint answers both.
		if instance == nil {
			break
		}
		if hardPoint, ok := expr.Evaluate(cfg["m_hardPoint"], instance.Context(nil)).(expr.Asset); ok {
			if at, ok := w.ModelNodeInWorld(entity, hardPoint.GUID); ok {
				return at, true
			}
		}
	case expr.HasHardPointClass:
		if instance == nil {
			break
		}
		hardPoint, isAsset := expr.Evaluate(cfg["m_hardPoint"], instance.Context(nil)).(expr.Asset)
		if !isAsset {
			return false, true
		}
		_, has := w.ModelNodeInWorld(entity, hardPoint.GUID)
		return has, true
	case expr.AIUnflaggedClass:
		if facts, ok := w.otherFacts(entity); ok {
			return facts.AIUnflagged, true
		}
	case hardPointForwardClass:
		// the way a hard point of the entity's model points in the world. CODE 0xCD5480 (the class's evaluator, vtable
		// 0x2661DA8; fields +0x10 entity, +0x18 hard point as STUConfigVarGetEntityHardPointPosition's) asks 0xD19180 for the hard point's world matrix
		// (rows at +0x00..+0x30, identity when the entity has no model) and gives row 2 (+0x20), the node's +z axis.
		// Reinhardt's Barrier Field (0x95 n51 Pet) is made at hard point 0x29 plus this axis * 0.2 and faces it (m_vPlacementForward).
		if instance == nil {
			break
		}
		if hardPoint, ok := expr.Evaluate(cfg["m_hardPoint"], instance.Context(nil)).(expr.Asset); ok {
			if f, ok := w.ModelNodeForward(entity, hardPoint.GUID); ok {
				return f, true
			}
		}
	case hardPointYawClass:
		// the yaw of that axis (CODE 0xCD00F0: 0xD20CD0's world matrix, row 2's atan2f(x, z) * 57.29578)
		if instance == nil {
			break
		}
		if hardPoint, ok := expr.Evaluate(cfg["m_hardPoint"], instance.Context(nil)).(expr.Asset); ok {
			if f, ok := w.ModelNodeForward(entity, hardPoint.GUID); ok {
				return expr.YawOfForward(f), true
			}
		}
	case expr.PawnClass:
		return w.pawnOf(entity)
	case expr.CurrentPossessableClass:
		// component 44 +0xD0 (0xCE7660): the body the player controls now, of a player entity the match knows; any other
		// entity is left to the pawn's answer
		if w.FilterFacts != nil {
			if facts, known := w.FilterFacts(entity); known && facts.Player {
				return expr.Entity{ID: facts.Controlled}, true
			}
		}
		return nil, false
	case expr.ViewTargetClass:
		if facts, ok := w.otherFacts(entity); ok {
			if facts.Player {
				return expr.Entity{ID: facts.ViewTarget}, true
			}
			return expr.Entity{}, true // no component 44: the invalid id (INFERRED, expr.ViewTargetClass)
		}
	case stuname.STUConfigVarGetRulesetHealthScalar:
		if w.HealthScale != nil {
			return w.HealthScale(entity)
		}
		return nil, false
	case petOwnerClass:
		// stock 0xce2cf0 -> 0xd1bee0 answers every entity: component 72 +0xd8, else the null entity (dq15/dq16)
		if self && w.HasPartner { // the player a body pet belongs to, for the pet and for the player himself
			return expr.Entity{ID: w.Partner}, true
		}
		if w.FilterFacts != nil && !self {
			if facts, known := w.FilterFacts(entity); known {
				return expr.Entity{ID: facts.PetMaster}, true
			}
		}
		return expr.Entity{}, true
	case teamClass:
		return w.entities().Team(entity)
	case expr.TeamlessSpectatorClass:
		// stock 0xcec6c0 -> 0xc1ecd0: the filter word has the spectator bit and no team bit; unknown word: not settled
		word, known := w.wordOf(entity)
		if !known {
			return nil, false
		}
		return word&runtime.SpectatorBit != 0 && runtime.TeamOf(word) == -1, true
	case filterClass:
		if instance == nil {
			return nil, false
		}
		if pass, settled := w.entities().PassesOf(cfg, entity, instance); settled {
			return pass, true
		}
		return nil, false
	case expr.PlayerSettingClass:
		// the player's saved value of the setting key (the entity): its 32 bits; none: the table's default (expr)
		if bits, ok := w.SavedSettings[entity]; ok {
			return int(uint32(bits)), true
		}
		return nil, false
	case expr.ControlledBodyClass:
		// stock 0xcc90f0 -> 0xda6c30 on component 44: its controlled body (slot 0, +0xd0) when held, else its primary
		// possessable (slot 2, +0xd8); without the component the null id. The slot-2 side is pawnOf's answer.
		v, known := w.pawnOf(entity)
		if known && w.FilterFacts != nil {
			if facts, ok := w.FilterFacts(entity); ok && facts.Player && facts.Controlled != 0 {
				return expr.Entity{ID: facts.Controlled}, true
			}
		}
		return v, known
	case expr.EntityRedirectClass:
		// stock 0xce3a40 (c22): an entity with component 44 (a player's entity: facts.Player) gives ControlledBodyClass's body;
		// without it, or unknown, not settled here: expr answers the id itself
		if w.FilterFacts != nil {
			if facts, ok := w.FilterFacts(entity); ok {
				if !facts.Player {
					return nil, false
				}
				return w.Fact(expr.ControlledBodyClass, entity, cfg, instance)
			}
		}
		if controller && entity != w.body {
			return expr.Entity{ID: w.body}, true
		}
		return nil, false
	case expr.PossessionListClass:
		// stock 0xcf2ee0 on component 44: its controlled body (slot 0, +0xd0) and its primary possessable (slot 2, +0xd8) when that
		// differs; an entity the match knows without the component lists nothing. An entity the match does not know: not settled.
		if w.FilterFacts == nil {
			return nil, false
		}
		facts, known := w.FilterFacts(entity)
		if !known {
			return nil, false
		}
		return PossessionList(facts), true
	case expr.PlayerNeutralClass:
		// stock 0xce5e50 -> 0xc1f000 on the entity's player record: bit 28 of its filter word; unknown word: not settled
		word, known := w.wordOf(entity)
		if !known {
			return nil, false
		}
		return word&runtime.SpectatorBit != 0, true
	case expr.TeamHostileClass:
		// stock 0x935da0 -> 0xc1cb00 on the body's player (the team is the entity); unknown word: not settled
		word, known := w.wordOf(w.body)
		if !known {
			return nil, false
		}
		return teamHostileTo(int(int32(entity)), word), true
	}
	return nil, false
}

// turnClass is STUConfigVarGetEntityVisualYawInDegrees {m_entity}: the yaw of an entity's movement transform, in degrees.
const turnClass = "STUConfigVarGetEntityVisualYawInDegrees"

// aimForward is STUConfigVarGetEntityVisualFacingVector {m_entity}: the same direction as ViewDirection (0xCE1710, expr.entityFacts).
const aimForward = "STUConfigVarGetEntityVisualFacingVector"

// MadeUp is the made set's answer to STUConfigVarGetEntityUpVector of an entity it holds (entities.Set.UpOf).
type MadeUp interface {
	UpOf(entity uint32) (expr.Vec3, bool)
	ForwardOf(entity uint32) (expr.Vec3, bool)
}

// MadeEyes is the made set's answer to STUConfigVarGetEntityHeadPos of an entity it holds (entities.Set.EyeOf).
type MadeEyes interface {
	EyeOf(entity uint32) (expr.Vec3, bool)
}

// madeEyeHeight is 0xD9F3F0's height with no mover (the constant it is called with, 0x2613564).
const madeEyeHeight = 1.55

// eyeOf is STUConfigVarGetEntityHeadPos's answer for another entity: a moved entity's by the match's facts, a made one by the made set, a placed one upright at its place
// plus the default height (0xD1A410). False for the body itself (Native answers it) and an entity the world holds none of.
func (w *BodyWorld) eyeOf(entity uint32, self bool) (expr.Value, bool) {
	if self {
		return nil, false
	}
	if facts, ok := w.otherFacts(entity); ok && facts.Place != nil && facts.Eye != nil {
		return expr.Vec3{X: expr.F32(facts.Place[0]), Y: expr.F32(facts.Place[1] + *facts.Eye), Z: expr.F32(facts.Place[2])}, true
	}
	if eyes, ok := w.Made.(MadeEyes); ok {
		if at, held := eyes.EyeOf(entity); held {
			return at, true
		}
	}
	if w.PlaceOf != nil {
		if p, ok := w.PlaceOf(entity); ok {
			return expr.Vec3{X: expr.F32(p[0]), Y: expr.F32(p[1] + madeEyeHeight), Z: expr.F32(p[2])}, true
		}
	}
	return nil, false
}

// teamHostileTo is 0xc1cb00's answer for a team and a player's filter word: a teamless spectator (0xc1ecd0) sees team 1 as
// hostile; a neutral one (bit 28, 0xc1f000) every team but its own; else no team (-1) or team 4 on either side is hostile,
// the same team is not, another team is.
func teamHostileTo(team int, word uint64) bool {
	own := runtime.TeamOf(word)
	if word&runtime.SpectatorBit != 0 {
		if own == -1 {
			return team == 1
		}
		return team != own
	}
	if team == -1 || own == -1 || team == 4 || own == 4 {
		return true
	}
	return team != own
}

// maxHealthOf is the sum of an entity's pool maxima (health, armour, shields) from what the world holds of it: the body's
// own pools once a HealthPool state began, a made entity's, a training bot's or another body's; false for none of them.
func (w *BodyWorld) maxHealthOf(entity uint32, self bool) (float64, bool) {
	sum := func(m [3]float64) float64 { return m[0] + m[1] + m[2] }
	if self && w.HasPools {
		return sum(w.Pools.Most), true
	}
	if made, ok := w.Made.(MadePools); ok {
		if _, most, ok := made.Pools(entity); ok {
			return sum(most), true
		}
	}
	if !self && w.AI.Pools != nil {
		if p, ok := w.AI.Pools(entity); ok {
			return sum(p.Most), true
		}
	}
	if !self && w.BodyPools != nil {
		if p, ok := w.BodyPools(entity); ok {
			return sum(p.Most), true
		}
	}
	return 0, false
}

// otherFacts are the match's facts of an entity other than the body, for the controller and AI questions (STUConfigVarGetPrimaryPossessorEntity,
// STUConfigVarIsEntityAIBot; CODE 0xCD1940 and 0xCDB700 in the roles table's reading), after LeSqueed's vm-casc-parser commit 4976153d
// (driver.otherFact): an aura's graph running in a bot's script asks them of its instigator, where they had no answer. The
// null entity has none: no controller, no AI.
func (w *BodyWorld) otherFacts(entity uint32) (EntityFacts, bool) {
	if w.FilterFacts == nil {
		return EntityFacts{}, false
	}
	if entity == 0 {
		return EntityFacts{}, true
	}
	return w.FilterFacts(entity)
}

// otherKnown is otherFacts' second answer alone (filterKnown).
func (w *BodyWorld) otherKnown(entity uint32) bool {
	return w.FilterFacts != nil && (entity == 0 || w.filterKnown(entity))
}

// HumanControlled is expr.HumanControlledClass (STUConfigVarIsEntityPlayerControlled) of an entity by the match's facts: its controlling player entity
// (Controller, the record 0xDA6910 gives) is known and carries no component 92 (Bot). An entity with no controller (a made
// entity) is false; known false when the facts know neither the entity nor its controller.
func HumanControlled(entity uint32, facts func(uint32) (EntityFacts, bool)) (human, known bool) {
	if entity == 0 || facts == nil {
		return false, entity == 0
	}
	f, ok := facts(entity)
	if !ok {
		return false, false
	}
	if f.Controller == 0 {
		return false, true
	}
	if f.Controller == entity {
		return !f.Bot, true
	}
	c, ok := facts(f.Controller)
	if !ok {
		return false, false
	}
	return !c.Bot, true
}

// botController says the entity is an AI's controller (component 92), as the match's facts know it.
func (w *BodyWorld) botController(entity uint32) bool {
	if entity == 0 {
		return false
	}
	facts, ok := w.otherFacts(entity)
	return ok && facts.Bot
}

// The identifiers of the static camera map (expr.CameraBookmarkClass; 0x941C80's ss_value_map_set keys).
const (
	cameraBookmarkFound    = 0x0D8000000000456B // #17771
	cameraBookmarkPosition = 0x0D8000000000065D // #1629
	cameraBookmarkFacing   = 0x0D8000000000027A // #634
	cameraBookmarkFloat    = 0x0D80000000002492 // #9362
)

// pawnOf is STUConfigVarGetPrimaryPossessedEntity (0xcedbd0): slot 2 of component 44, the player's own body whatever he
// controls, the null entity without the component. The match says who the players are and what their bodies are.
//
// A body with no partner is its own owner in the graphs (GetOwner gives itself) and stands for its player, so its pawn is
// itself. A pet belongs to somebody else: its partner is a player as any other. A world without FilterFacts knows its
// controller, whose body this is, and the settings entity and the made entities, which have no component 44; of the others it
// knows nothing.
func (w *BodyWorld) pawnOf(entity uint32) (expr.Value, bool) {
	if w.FilterFacts != nil {
		player, pawn, known, answered := false, uint32(0), false, false
		if w.PawnFacts != nil {
			player, pawn, known, answered = w.PawnFacts(entity)
		}
		if !answered {
			var facts EntityFacts
			facts, known = w.FilterFacts(entity)
			player, pawn = facts.Player, facts.Pawn
		}
		if known {
			switch {
			case player:
				if kept, ok := w.pawnValue.(expr.Entity); !ok || kept.ID != pawn {
					w.pawnValue = expr.Entity{ID: pawn}
				}
				return w.pawnValue, true
			case w.standsForPlayer(entity):
				return expr.Entity{ID: entity}, true
			}
			return expr.Entity{}, true
		}
	}
	switch {
	case w.Controller != 0 && entity == w.Controller && entity != w.body:
		return expr.Entity{ID: w.body}, true
	case w.standsForPlayer(entity):
		return expr.Entity{ID: entity}, true
	case entity == w.body, w.Settings != 0 && entity == w.Settings, w.Made != nil && w.Made.Exists(entity):
		return expr.Entity{}, true
	}
	return nil, false
}

// standsForPlayer reports whether an entity is this body and the graphs take it for its player: it has no partner. A player's
// entity that runs the controller graph is its own Controller and no body.
func (w *BodyWorld) standsForPlayer(entity uint32) bool {
	return entity == w.body && entity != w.Controller && !w.HasPartner
}

const (
	pitchRadian      float32 = 9.5873802e-5 // the s16 angle unit in radians
	degreesPerRadian float32 = 57.29578
)

// viewYawDegrees is the yaw of a view direction in degrees, in (-180, 180] as the client's own view yaw is.
func viewYawDegrees(view expr.Vec3) float64 {
	return expr.F32(math.Atan2(view.X, view.Z) * 180 / math.Pi)
}

// otherYaw is STUConfigVarGetEntityYaw of an entity other than the body. CODE evaluator 0xcf3510 -> 0xd23300: the entity's transform
// forward as atan2f(x, z) * 57.29578 (0xd23a8b) in float32 degrees; an unset m_entity (the null id 0x3241288) or an entity the
// world has none of is unanswered. Another body the match moves faces its Yaw (forward (sin yaw, 0, cos yaw)); a map entity
// (the spawn point a controller's StateHero faces, 0xC90 n0 `v17153 ? v17159 : C8C4C20D(v8370)`) its rotation's forward
// (the rotated +Z: (2(xz+wy), 2(yz-wx), 1-2(x^2+y^2))).
func (w *BodyWorld) otherYaw(entity uint32, self bool) (expr.Value, bool) {
	if self || entity == 0 {
		return nil, false
	}
	if angles, ok := w.Made.(MadeAngles); ok {
		// a made entity (nl4 e2e census: 026A n17 read the yaw of the made entities in its var 38 as null)
		if d, held := angles.YawDegrees(entity); held {
			return d, true
		}
	}
	if facts, ok := w.otherFacts(entity); ok && facts.Yaw != nil {
		return expr.F32(math.Atan2(math.Sin(*facts.Yaw), math.Cos(*facts.Yaw)) * 180 / math.Pi), true
	}
	if w.RotationOf != nil {
		if q, ok := w.RotationOf(entity); ok {
			x, y, z, qw := q[0], q[1], q[2], q[3]
			return expr.F32(math.Atan2(2*(x*z+qw*y), 1-2*(x*x+y*y)) * 180 / math.Pi), true
		}
	}
	return nil, false
}

// wordDegrees is an s16 angle in degrees, in float32 as the client's facing gives it.
func wordDegrees(units int) float64 {
	return expr.F32(expr.F32(float64(int16(units))*float64(pitchRadian)) * float64(degreesPerRadian))
}

// yawDegrees is STUConfigVarGetEntityYaw of the body facing a yaw word, in (-180, 180]: 0xd23300 reads the transform's forward row
// (clientRows, built from sinf/cosf through a quaternion) as atan2f(x, z) * 57.29578, not the word times the unit. MEASURED
// (kit sweep 2026-11-14): the word's product was 1-2 ulps off the client's #501 in Doomfist 0xB27, Hanzo, Reinhardt and
// Wrecking Ball rows, the forward's atan2 gave the client's bits in all five.
func yawDegrees(units int) float64 {
	_, _, forward := clientRows(int16(units), 0, 0)
	if d := float32(math.Atan2(float64(forward[0]), float64(forward[2]))) * degreesPerRadian; d > -180 {
		return float64(d)
	}
	return 180
}

// yawRadians is the body's yaw in radians: its facing's, else the command's view's.
// Yaw is the facing of the world's own body in radians (nodes.YawWorld); false for any other entity or no facing yet.
func (w *BodyWorld) Yaw(entity uint32) (float64, bool) {
	if entity != w.body {
		return 0, false
	}
	return w.yawRadians()
}

func (w *BodyWorld) yawRadians() (float64, bool) {
	if w.Facing != nil {
		return expr.F32(float64(int16(w.Facing[0])) * float64(pitchRadian)), true
	}
	if w.View != nil {
		return math.Atan2(w.View.X, w.View.Z), true
	}
	// no facing and no command yet (a graph's Entry at the spawn, D.Va's mech 0x26A at A0000201, cn1 census 14 reads): the
	// evaluator reads the entity's transform all the same (0xcf3510 -> 0xd23300), which the match's facts give as the yaw
	// its mover faces (EntityFacts.Yaw)
	if facts, ok := w.otherFacts(w.body); ok && facts.Yaw != nil {
		return *facts.Yaw, true
	}
	return 0, false
}

// groundPitch is STUConfigVarGroundPitch of the body: from each of its points (in the body's frame of its yaw, over its feet) a cast
// straight down its height; a hit's angle is the arcsine of the feet's drop to the hit over their distance, in degrees;
// the answer is the largest, or 90 with no point or with no more than half of them hitting. False with no map. The arcsine is the
// client's polynomial 0x5C7970 (called at 0xD2467D), not the true one: MEASURED (bb1, OW174_GROUNDPROBE on the Practice ramp), its hit less
// origin is the server's to the digit and its answer is 5.382 where math.Asin gives 5.988 degrees.
func (w *BodyWorld) groundPitch(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	yaw, faces := w.yawRadians()
	if w.Collision == nil || w.Origin == nil || !faces {
		return nil, false
	}
	points, height, ok := expr.AskedPoints(cfg, instance.Context(nil))
	if !ok {
		return nil, false
	}
	feet := *w.Origin
	s, c := math.Sin(yaw), math.Cos(yaw)
	best, hits := -10000.0, 0
	for _, p := range points {
		at := [3]float64{feet.X + p.X*c + p.Z*s, feet.Y + p.Y, feet.Z + p.Z*c - p.X*s}
		hit, found := w.Collision.RayHit(at, [3]float64{0, -1, 0}, height, 0, nil)
		if !found {
			continue
		}
		hits++
		dx, drop, dz := at[0]-feet.X, feet.Y-(at[1]-hit.Distance), at[2]-feet.Z
		length := math.Sqrt(dx*dx + drop*drop + dz*dz)
		ratio := 0.0
		if length > 0 {
			ratio = drop / length
		}
		best = math.Max(best, expr.F32(float64(clientmath.AsinPoly(float32(ratio)))*float64(degreesPerRadian)))
	}
	if len(points) == 0 || !(float64(hits)/float64(len(points)) > 0.5) {
		return 90.0, true
	}
	return best, true
}

// ControllerOf implements runtime.Controlled through Controllers.
func (w *BodyWorld) ControllerOf(entity uint32) (uint32, bool) {
	if w.Controllers == nil {
		return 0, false
	}
	return w.Controllers(entity)
}

var _ runtime.Controlled = (*BodyWorld)(nil)

// DefinitionOf implements runtime.Defined: the definition an entity was made from, as the match says (Definitions).
func (w *BodyWorld) DefinitionOf(entity uint32) (uint64, bool) {
	if w.Definitions == nil {
		return 0, false
	}
	return w.Definitions(entity)
}

var _ runtime.Defined = (*BodyWorld)(nil)

// ButtonHeld implements runtime.Buttoned through Buttons.
func (w *BodyWorld) ButtonHeld(entity uint32, button int) (held, known bool) {
	if w.Buttons == nil {
		return false, false
	}
	return w.Buttons(entity, button)
}

var _ runtime.Buttoned = (*BodyWorld)(nil)

// OwnedOfDefinition implements runtime.DefinitionCounted: how many entities of a definition an entity has, as the match says
// (Owned).
func (w *BodyWorld) OwnedOfDefinition(entity uint32, definition uint64) (int, bool) {
	if w.Owned == nil {
		return 0, false
	}
	return w.Owned(entity, definition)
}

var _ runtime.DefinitionCounted = (*BodyWorld)(nil)

// PossessionList is STUConfigVarGetPrimaryAndCurrentPossessedEntities of an entity the match knows (stock 0xcf2ee0): with component 44 its controlled body (slot 0,
// +0xd0), then its primary possessable (slot 2, +0xd8) when that differs; without component 44 nothing. Every world that knows
// the match's entities answers the class with it (the bodies', the controllers', the mode's, the map objects', the made
// entities').
func PossessionList(facts EntityFacts) expr.Array {
	if !facts.Player {
		return expr.Array{}
	}
	list := expr.Array{expr.Entity{ID: facts.Controlled}}
	if facts.Pawn != facts.Controlled {
		list = append(list, expr.Entity{ID: facts.Pawn})
	}
	return list
}

// PossessionFacts is a host that knows what the match's entities are (match.filterFacts): the worlds of the map objects and the
// made entities answer STUConfigVarGetPrimaryAndCurrentPossessedEntities from it.
type PossessionFacts interface {
	EntityFacts(entity uint32) (EntityFacts, bool)
}
