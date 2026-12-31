// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
)

// The config vars of the classes that ask about the game or an entity: the client's evaluators read the game's settings
// and its mode, and of an entity its position, facing, speed, mover, health, On Fire, held buttons, controller and maker. They
// are asked through Asker. A context without one, one whose Asks is false and one that does not know the fact leave the class
// to Native, as before these classes were modelled. PawnClass is the exception: it then reads its entity as that entity
// itself, which is the older reading.

// Asker is a context that answers the asked classes.
type Asker interface {
	// Asks reports whether the asked classes are answered.
	Asks() bool
	// Setting is the game's setting of a key, nil when the game has none.
	Setting(key int) Value
	// GameMode is the game mode's GUID, 0 when it is not known.
	GameMode() uint64
	// Fact is what the class asks of an entity; false when the context does not know it. cfg is the config var.
	Fact(class string, entity uint32, cfg Config) (Value, bool)
}

// entityFacts are the classes that ask a fact of an entity, with the field that names the entity; Names adds the role
// table's entity_velocity (its velocity) to them.
var entityFacts = map[string]string{
	"STUConfigVarGetEntityYaw":                         "m_entity",           // its yaw in degrees
	"STUConfigVarGetEntityVisualYawInDegrees":          "m_entity",           // its transform's yaw in degrees (0xCD4990)
	"STUConfigVarGetEntityPitch":                       "m_entity",           // its pitch in degrees
	"STUConfigVarGetEntityVisualPitchInDegrees":        "m_entity",           // its movement state's pitch in degrees (0xcdba20)
	"STUConfigVarGetEntityPosition":                    "m_entity",           // its place
	"STUConfigVarGetProjectileLogicalPosition":         "m_projectileID",     // its place too, the entity in m_projectileID (PlaceClass2: Junkrat's 0x096A n37, the mine)
	"STUConfigVarGetEntityVelocityVector":              "m_entity",           // its movement velocity, where m_queryRigidBody is not set
	"STUConfigVarGetEntityVisualMovementSpeedScalar":   "m_entity",           // its mover's speed scale
	"STUConfigVarGetEntityCombinedMaxHealth":           "m_entity",           // its maximum health
	"STUConfigVarHasHighlightStat":                     "m_entity",           // whether it (or its controller) is On Fire
	"STUConfigVarGetPrimaryPossessorEntity":            "m_entity",           // the entity that controls it (component 44)
	"STUConfigVarIsEntityAIBot":                        "m_controllerEntity", // whether it carries component 92, which a bot's definition carries and no hero's
	HumanControlledClass:                               "m_entity",           // whether its player record carries component 75 and not 92 (a human player's)
	CharacterMoverClass:                                "m_entity",           // whether it carries component 31, the character mover's (0xcf3cb0)
	"STUConfigVarAIIsPathFollowing":                    "m_entity",           // whether it is the primary possessor's (0xcc80b0 -> host entity vt+0x250 = 0xd14700)
	"STUConfigVarGetPetMaster":                         "m_petEntity",        // the owner its pet component names
	"STUConfigVarGroundPitch":                          "m_entity",           // the ground's pitch under its points
	TeamClass:                                          "m_target",           // its team: bits 23 to 27 of component 26's filter word, -1 for no team
	FilterClass:                                        "m_entity",           // whether it passes m_filter (the client's test 0xd0da20)
	PawnClass:                                          "m_entity",           // the body a player entity possesses: component 44, slot 2
	ViewTargetClass:                                    "m_entity",           // the entity a player entity looks through (component 44, slot 1)
	"STUConfigVarGetEntityFacingVector":                "m_entity",           // its facing as a direction: where it looks (the view, with the pitch)
	"STUConfigVarGetEntityVisualFacingVector":          "m_entity",           // its aim forward: the same direction
	"STUConfigVarGetEntityForwardVector":               "m_entity",           // its forward axis: the level direction of its yaw
	"STUConfigVarGetEntityHeadPos":                     "m_entity",           // its eye (an entity id: the entity whose eye it is)
	"STUConfigVarGetEntityHardPointPosition":           "m_entity",           // where the hard point m_hardPoint of its model is in the world
	HasHardPointClass:                                  "m_entity",           // whether its model has the hard point m_hardPoint
	AIUnflaggedClass:                                   "m_controllerEntity", // whether its definition's component 92 has m_isNotFullTeammate clear
	"STUConfigVarGetEntityVisualHardPointPosition":     "m_entity",           // the same from its model's unposed hard point (0xCEBE60 -> 0xD21470)
	"STUConfigVarGetEntityHardPointZAxis":              "m_entity",           // the way the hard point m_hardPoint of its model points (+z, 0xCD5480 -> 0xD19180 row 2)
	"STUConfigVarGetEntityVisualHardPointZAxisYaw":     "m_entity",           // the yaw of that axis in degrees (0xCD00F0 -> 0xD20CD0 row 2, atan2f(x, z) * 57.29578)
	"STUConfigVarGetEntityKnockbackScalar":             "m_entity",           // its knockback scale (the mover's mod 26: 1 with none)
	"STUConfigVarGetEntityHero":                        "m_entity",           // the hero its player plays
	"STUConfigVarGetEntityCombinedHealth":              "m_entity",           // its current health, all pools
	"STUConfigVarGetEntityCombinedRestorableHealth":    "m_entity",           // its flagged current health
	"STUConfigVarGetEntityCombinedMaxRestorableHealth": "m_entity",           // its flagged most health
	"STUConfigVarGetEntityHealth":                      "m_entity",           // its amount in one pool
	"STUConfigVarGetEntityCurrentRestorableHealth":     "m_entity",           // its flagged amount in one pool
	"STUConfigVarGetEntityMaxRestorableHealth":         "m_entity",           // its flagged most in one pool
	"STUConfigVarGetEntityLeftVector":                  "m_entity",           // its left/right axis
	"STUConfigVarGetEntityUpVector":                    "m_entity",           // its up axis: row 1 of its transform (0xcee410 -> 0xd1b5e0)
	"STUConfigVarGetEntityCollisionRadius":             "m_entity",           // its capsule radius (0xceead0 -> 0xd17470), EntityFacts.Radius
	HeadAimClass:                                       "m_targeter",         // the way its aim updater's head points (0xcdd220 -> 0xd15800), EntityFacts.HeadAim
	ParticipantSlotClass:                               "m_entity",           // its component 74's slot byte (0xcf2120), EntityFacts.Slot
	GravityClass:                                       "m_entity",           // its mover's gravity vector (0xce3eb0 -> 0xbbede0), EntityFacts.GravityScale
	TeamlessSpectatorClass:                             "m_entity",           // whether it is a spectator with no team (0xcec6c0 -> 0xc1ecd0)
}

// HeadAimClass is STUConfigVarGetAIFacingVector {m_targeter}: the world way the aim parameter updater (STUAnimParamUpdater_Turret) of the entity's blend set
// points its head; the zero vector for an entity without that updater or an id that names none (0xD15800's default, a4).
const HeadAimClass = "STUConfigVarGetAIFacingVector"

// ParticipantSlotClass is STUConfigVarGetEntitySlot {m_entity}: CODE 0xCF2120 evaluates m_entity to an id (no value for the null id or
// one whose low 29 bits are all set), looks the entity up (ctx vt+0x60 -> vt+0x168; none: no value), and when it carries
// component 74 (getter 0xBCB8E0: word 1 bit 10) watches it (0x1B7FD30) and writes the signed byte at +0xF2 as an int
// (0xF66E10), else writes -1; both succeed. INFERRED that +0xF2 is field 2 of the component (field 6, the in-spawn-room
// byte, is +0xF6: heroselect classInSpawnRoom; world.components gives field 2 the type s8): the player's slot.
const ParticipantSlotClass = "STUConfigVarGetEntitySlot"

// GravityClass is STUConfigVarGetGravity {m_entity}: CODE 0xCE3EB0 needs the world (ctx vt+0x60; none: no value), evaluates m_entity to
// an id (0xF64C20; none: the invalid id) and looks it up (vt+0x168). With an entity that carries the mover, component 0x1F
// (0xBC0440: word 0 bit 31), it writes 0xBBEDE0's vector: the mover's up (+0xB0) times the gravity scale (+0x4A0) times
// 0x1B53BD0's world gravity, -10 (0xC1200000), or 0 when the mover's +0x458 record is null, its +0x1A8 is 1 or the
// +0x1B0 object's flags +0x3C & ~2 are 0. With no entity or no mover it writes the constant 0x266AFD0 (-10 x4) times
// 0x3241790 (0, 1, 0, 0): (0, -10, 0). Always succeeds once the world is there.
const GravityClass = "STUConfigVarGetGravity"

// GravityOf is GravityClass's vector for a mover's gravity scale (nil: no entity or no mover). The server's movers stand up
// along +y (mover.groundGravity), so the vector is up times (-10 * scale). HYPOTHESIS: 0x1B53BD0's three branches that give
// 0 are not modelled (the server's in-air step applies the same gravity, mover/tick.go).
func GravityOf(scale *float64) Vec3 {
	g := F32(-10)
	if scale != nil {
		g = F32(g * F32(*scale))
	}
	return Vec3{X: F32(0 * g), Y: g, Z: F32(0 * g)}
}

// The evaluators for an entity's team, filter test and pawn, and their neighbours.
const (
	// TeamClass is the team of the entity m_target.
	TeamClass = "STUConfigVarGetTeam"
	// TeamSlotsClass is STUConfigVarGetGameModeTeamSize (0xCE48D0): the places the game's team list gives the team m_team.
	TeamSlotsClass = "STUConfigVarGetGameModeTeamSize"
	// ParticipantAtClass is STUConfigVarGetPlayerAtSlot {m_slot (+0x10), m_team (+0x18)}, ints (0xF65260; unset 0). CODE 0xCCD100: the world
	// (ctx vt+0x90) walks its participants (0xDA26D0: the entity list 0x6AC390 kind 0x8000000C) for the one whose team (component
	// 26 0xBCACB0, 0x5D9570) is m_team and whose slot byte (+0xF2, as STUConfigVarGetEntitySlot reads it) is m_slot, and answers that entity;
	// none: the null entity (0xF66C80 of 0x3241288). Echo's Duplicate (0x19EB n364) finds its target's participant by them.
	// The found branch (0xCCD353..0xCCD741) watches the entity's components (0x1B7FD30) and answers its id (entity +0xB0, 0xF66C80).
	ParticipantAtClass = "STUConfigVarGetPlayerAtSlot"
	// EntityAtSlotClass is STUConfigVarGetEntityAtSlot {m_slot (+0x10), m_team (+0x18)}, ints. CODE 0xCC7190 (console twin): the
	// same walk as ParticipantAtClass (0x26D70A0: the participants, kind 0x8000000C, whose team bit of the filter word is m_team
	// and whose slot byte +0xF2 is m_slot), then 0x26D9150 takes the found entity's component 44, the entity it possesses
	// (0x24A9180) and that entity's component 43 (the possessable's), whose entity it answers; none: the null entity. So a
	// player's pawn (INFERRED that 0x24A9180 gives the primary possessed). Its readers are the spectator camera's 1165 n22 and
	// n24 (Spectate Player 1 to 12), which keep it in #8154 for the lock-on list #375.
	EntityAtSlotClass = "STUConfigVarGetEntityAtSlot"
	// CameraBookmarkClass is STUConfigVarGetCameraBookmark {m_entity (+0x10), m_bookmarkIdx (+0x18)}. CODE 0x941C80 (console):
	// the spectator component of m_entity, the entry of the map's GUID and the index (0x26E36C0; the game server's 20312 fills
	// it), answered as a map {#17771 found, #1629 position, #634 facing, #9362 the f32: the field of view, which
	// SaveCameraBookmark sends as its m_cameraFov}, the vectors zero and found false
	// without one. Its reader is 0D04 n34 (Static Camera 1 to 9), whose 0x6D4 sends the camera there (0D08).
	CameraBookmarkClass = "STUConfigVarGetCameraBookmark"
	// SpectateOptionsClass is STUConfigVarUXAreSpectateOptionsSet {m_spectatorEntity (+0x10), m_option (+0x18), m_forwardChaining
	// (+0x20)}: whether the spectator's options hold the mask (evaluateSpecial, SpectateOptionsSet).
	SpectateOptionsClass = "STUConfigVarUXAreSpectateOptionsSet"
	// KilledByClass is STUConfigVarGetKiller {m_entity (+0x10)}. CODE 0xCF4680: m_entity looked up (none: no value), its health component
	// (51, 0xBCC870; none: no value), then 0xBCBF00: dead (maximum vt+0x78 != 0 and |amount vt+0x70| <= 1.1920929e-07) answers
	// the entity id at the component's +0x4A0 (0xF66C80), alive the null entity. +0x4A0 is replicated field 50 of the health
	// state (desc_HealthState 0x30D8720, teEntityID CC6E9AB5 at +0x440; the state sits at the component's +0x60, the state copy
	// 0xC30BF0), which only the server writes: the player entity credited with the death (combat.Vitals.KilledBy). The respawn
	// graph 0xC8E n115 compares it with the body's controller (STUConfigVarGetPrimaryPossessorEntity) under Respawn As Random Hero (0x228F): a death by
	// another resets the controller's hero (0x669), a death of its own asks the spawn (0x685).
	KilledByClass = "STUConfigVarGetKiller"
	// FilterClass is whether the entity m_entity passes the filter m_filter.
	FilterClass = "STUConfigVarGetEntityPassesFilter"
	// PawnClass is the evaluator 0xcedbd0: it looks m_entity up in the world and answers the third entity field (+0xd8, the primary
	// possessable) of its component 44, the player's possession data. An entity without that component, or a player who has no
	// body yet, gives the null entity. When m_entity finds nothing (a null id never does) there is no value, and the client
	// watches the entity table (0xbdba60) to ask again later.
	PawnClass = "STUConfigVarGetPrimaryPossessedEntity"
	// CurrentPossessableClass is the evaluator 0xCE7660: the body an entity's component 44 names as controlled now (+0xD0).
	CurrentPossessableClass = "STUConfigVarGetEntityCurrentPossessable"

	// ViewTargetClass is the evaluator 0xCD47B0 (vt 0x2661d00 slot 4): the entity m_entity names, its component 44's second
	// entity field (+0xd4, m_currentViewTarget, the accessor 0x24A93B0), the invalid id first (0xcd47ed) for an entity
	// without that component (INFERRED from the start of the listing). The spectator camera's graph 055A asks it of the
	// camera's possessor (n50: ViewTarget(PrimaryPossessor(Owner)) == Owner, the free cam against following).
	ViewTargetClass = "STUConfigVarGetEntityViewTarget"
)

// DefinitionAsker is a context that knows the entity definition an entity was made from (STUConfigVarGetEntityDefinition).
type DefinitionAsker interface {
	DefinitionOf(entity uint32) (uint64, bool)
}

// ButtonClass is STUConfigVarIsLogicalButtonHeld {m_entity, m_logicalButton}: whether the button is down on the entity's statescript.
// CODE 0xccf4a0: no value for the null (invalid) id, a missing entity or one without component 47 (statescript). It tests the
// host's list of held buttons (0x1b8d940), the one IfButton tests, and watches the host's command state so that a change asks
// again. It is a level and not an edge, and a DisableLogicalButton block does not change it.
const ButtonClass = "STUConfigVarIsLogicalButtonHeld"

// ButtonAsker is a context that knows the buttons an entity holds (driver.BodyWorld).
type ButtonAsker interface {
	// ButtonHeld is whether the entity holds the button; known is false for an entity without a statescript.
	ButtonHeld(entity uint32, button int) (held, known bool)
}

// buttonHeld answers ButtonClass. false: the context cannot, and the class is left to Native.
func buttonHeld(o Config, ctx Context) (Value, bool) {
	asker, ok := ctx.(ButtonAsker)
	if !ok || !asks(ctx) {
		return nil, false
	}
	entity := ToEntity(Evaluate(o["m_entity"], ctx))
	button := Int(Evaluate(o["m_logicalButton"], ctx))
	if NoEntity(entity) {
		return nil, true
	}
	if held, known := asker.ButtonHeld(entity, button); known {
		return held, true
	}
	return nil, true
}

// NoEntity reports whether an id names no entity: 0, or an id that ValidEntity refuses (the low 29 bits all set; the client's
// test 0xceedc0). No world holds such an entity, so its team is -1 wherever it is asked.
func NoEntity(id uint32) bool { return id == 0 || !ValidEntity(id) }

// velocityFlag is the field that sends STUConfigVarGetEntityVelocityVector another way; set, the class is not answered.
const velocityFlag = "m_queryRigidBody"

// asks reports whether a context answers the asked classes.
func asks(ctx Context) bool {
	a, ok := ctx.(Asker)
	return ok && a.Asks()
}

// AreaClass is STUConfigVarIsPointInArea {m_point, m_entity}: whether a position is inside the volume of any entity of a list.
const AreaClass = "STUConfigVarIsPointInArea"

// evaluateAsked is an asked class's value; ok is false for any other class or one the context leaves to Native. c is o's compiled
// reading, nil for a config var made in code.
func evaluateAsked(class string, o Config, ctx Context, c *compiled) (Value, bool) {
	a, ok := ctx.(Asker)
	if !ok || !a.Asks() {
		return unsetEntityAnswer(class, o, ctx)
	}
	switch class {
	case "STUConfigVarGetRulesetHealthScalar": // the host entity's variable 0x254B as a float, else its pet master's, else 1.0
		// STOCK 0xcc9a80 (gp8): the entity's own variable first; unset, the entity its pet component (72, word1 bit 0x100)
		// names at +0xd8 (0xda7bd0), its variable 0x254B: a pet reads its master's scale (PetOwnerClass is the same +0xd8)
		self := ToEntity(ctx.Owner())
		if v, known := a.Fact(class, self, o); known { // the world's: 0033 hands 0x254B to the engine, and no graph writes it
			return F32(Float(v)), true
		}
		key := names(ctx).scaleSetting
		if v := ctx.Var(EntityScope, key); v != nil {
			return F32(Float(v)), true
		}
		if !NoEntity(self) {
			if master, known := a.Fact(PetOwnerClass, self, Config{"$": PetOwnerClass}); known {
				if id := ToEntity(master); !NoEntity(id) && id != self {
					if v := ctx.Member(id, key); v != nil {
						return F32(Float(v)), true
					}
				}
			}
		}
		// STOCK 0xc1bbb0 (gp14): no game-setting step; neither var -> the constant 1.0 (0xc1beb5, [0x25e17c0])
		return 1.0, true
	case "STUConfigVarIsValueSpecified": // whether m_value holds a value; with no m_value false
		inner, has := o["m_value"]
		if !has || inner == nil {
			return false, true
		}
		return Evaluate(inner, ctx) != nil, true
	case ParticipantAtClass: // the participant of team m_team at slot m_slot: the world's Fact, the team as the entity
		team, slot := ToInt(Evaluate(o["m_team"], ctx), 0), ToInt(Evaluate(o["m_slot"], ctx), 0)
		return a.Fact(class, uint32(int32(team)), Config{"$": class, "m_slot": slot})
	case EntityAtSlotClass: // the pawn of team m_team's participant at slot m_slot: the world's Fact, the team as the entity
		team, slot := ToInt(Evaluate(o["m_team"], ctx), 0), ToInt(Evaluate(o["m_slot"], ctx), 0)
		return a.Fact(class, uint32(int32(team)), Config{"$": class, "m_slot": slot})
	case CameraBookmarkClass: // m_entity's static camera m_bookmarkIdx: the world's Fact
		id := ToEntity(Evaluate(o["m_entity"], ctx))
		return a.Fact(class, id, Config{"$": class, "m_bookmarkIdx": ToInt(Evaluate(o["m_bookmarkIdx"], ctx), 0)})
	case KilledByClass: // who the dead m_entity was killed by: the world's Fact; no entity: no value
		id := ToEntity(Evaluate(o["m_entity"], ctx))
		if !ValidEntity(id) {
			return nil, false
		}
		return a.Fact(class, id, o)
	case TeamSlotsClass: // the places of the team m_team (-1 without one) in the game's team list: the world's Fact, the team as the entity
		team := -1
		if o["m_team"] != nil {
			team = ToInt(Evaluate(o["m_team"], ctx), -1)
		}
		return a.Fact(class, uint32(int32(team)), o)
	case PlayerSettingClass: // the player's saved value of a player setting, else the table's default (player_setting.go)
		return playerSetting(o, a)
	case PossessionListClass: // m_entity's component 44 (controlled body, primary possessable): the world's Fact; no entity: none
		id := ToEntity(Evaluate(o["m_entity"], ctx))
		if NoEntity(id) {
			return Array{}, true
		}
		return a.Fact(class, id, o)
	case ControlledBodyClass: // the body m_entity's component 44 names: the world's Fact; the null id: the null id
		id := ToEntity(Evaluate(o["m_entity"], ctx))
		if NoEntity(id) {
			return Entity{}, true
		}
		return a.Fact(class, id, o)

	case PlayerNeutralClass: // whether m_entity's player is neutral: the world's Fact; the null or invalid id: no value
		id := ToEntity(Evaluate(o["m_entity"], ctx))
		if NoEntity(id) {
			return nil, true
		}
		return a.Fact(class, id, o)
	case TeamHostileClass: // whether the team m_team is hostile to the instance's player: the world's Fact, the team as the entity
		team := -1
		if o["m_team"] != nil {
			team = ToInt(Evaluate(o["m_team"], ctx), -1)
		}
		return a.Fact(class, uint32(int32(team)), o)
	case AreaClass: // whether a point (the asking context's: a filter's candidate) is in an entity's area, where the world says
		point, isVec := Evaluate(o["m_point"], ctx).(Vec3)
		if !isVec {
			return nil, false
		}
		list, isList := Evaluate(o["m_entity"], ctx).(Array)
		if !isList {
			list = Array{Evaluate(o["m_entity"], ctx)}
		}
		known := false
		for _, e := range list {
			if inside, ok := a.Fact(class, ToEntity(e), Config{"point": point}); ok {
				known = true
				if Truthy(inside) {
					return true, true
				}
			}
		}
		if known {
			return false, true
		}
		return nil, false
	case "STUConfigVarIsInTutorialMode": // whether the game is the tutorial
		mode := a.GameMode()
		if mode == 0 {
			return nil, false
		}
		return mode == names(ctx).tutorialMode, true
	}
	field, ok := c.entityField(class, o, names(ctx))
	if !ok {
		return nil, false
	}
	if class == "STUConfigVarGetEntityVelocityVector" && Truthy(Evaluate(o[velocityFlag], ctx)) {
		return nil, false
	}
	if field.value == nil {
		// an unset entity field is the null id (0x3241288), never the asking entity: the evaluators look it up and fail
		// (0xcf3510 -> 0xd23300, 0xcf12a0 -> 0xd17ae0, 0xccc750, 0xcedbd0, 0xce47d0; dq9, dq15, dq16)
		return NoEntityAnswer(class)
	}
	value := field.evaluate(ctx)
	if v, isVec := value.(Vec3); isVec && class == "STUConfigVarGetEntityPosition" {
		// 0xccc750: m_entity names no entity the world holds; read as a vector (0x8f6de0) it is answered when not zero (dq9)
		if v == (Vec3{}) {
			return nil, true
		}
		return v, true
	}
	entity := ToEntity(value)
	if class == TeamClass && NoEntity(entity) {
		return -1, true
	}
	if !ValidEntity(entity) {
		return NoEntityAnswer(class) // the invalid id: the world lookup fails (0xd24f40; dq9, dq16)
	}
	return a.Fact(class, entity, o)
}

// factField is the field of an entity fact that names its entity: its value, and the value's Reading when it has one.
type factField struct {
	value any
	read  Reading
}

func (f factField) evaluate(ctx Context) Value {
	if f.read.Has() {
		return f.read.Evaluate(ctx)
	}
	return Evaluate(f.value, ctx)
}

// entityField is the entity field of an entity fact's config var o (n.entityFacts), false for a class that asks none. c is o's
// compiled reading, nil for a config var made in code: it holds the field of a class of entityFacts, which n.entityFacts copies
// bar the role table's entity_velocity, read here as n has it.
func (c *compiled) entityField(class string, o Config, n *Names) (factField, bool) {
	if c != nil && class != n.entityVelocity {
		if c.fact == nil {
			return factField{}, false
		}
		return *c.fact, true
	}
	field, ok := n.entityFacts[class]
	if !ok {
		return factField{}, false
	}
	return factField{value: o[field]}, true
}

// unsetEntityAnswer is an entity fact's answer in a world that does not ask (a map object's, the mode's) when the config var
// leaves its entity field unset: the evaluators read the unset field as the null id (0x3241288) and look it up whichever
// world asks, so the answer is NoEntityAnswer's there too, not a gap for Native (map object graph 0x265F n7 reads
// STUConfigVarGetEntityFacingVector with no m_entity: 0xcc94d0 -> 0xd18780 fails the lookup, unanswered; census cv1). A set field, and the pawn
// class (read as the entity itself where the world does not ask), stay with Native.
func unsetEntityAnswer(class string, o Config, ctx Context) (Value, bool) {
	n := ctx.Names()
	if n == nil || class == PawnClass {
		return nil, false
	}
	field, ok := n.entityFacts[class]
	if !ok || (class == "STUConfigVarGetEntityVelocityVector" && Truthy(Evaluate(o[velocityFlag], ctx))) {
		return nil, false
	}
	if o[field] != nil {
		// a field that evaluates to no entity is the null id as well: the evaluator's own read of it fails (0xceedc0 takes
		// the null id when the field's expression has no value: a message's param that was not given, 0xCE8 n304's param(142))
		if class == "STUConfigVarGetEntityPosition" || !NoEntity(ToEntity(Evaluate(o[field], ctx))) {
			return nil, false
		}
		// only a fact with a known answer for no entity: the others stay unanswered, as a read of the graph with no entity at
		// hand (a data read's self) must still see the expression's own numbers (0x1DB n4's speed 50 * the speed scale of self)
		if v, ok := NoEntityAnswer(class); !ok || v == nil {
			return nil, false
		}
	}
	return NoEntityAnswer(class)
}

// CharacterMoverClass is STUConfigVarDoesEntityHaveCharacterMoverComponent {m_entity} (evaluator 0xCF3CB0): whether the entity carries component 31
// (STUCharacterMoverComponent): its id looked up in the world (ctx vt+0x60, vt+0x168), then Entity_HasComponent 0x182C470
// with 0x1F, written as a bool (0xF66AF0). An invalid id (0x3241288, or low 29 bits all set) or an entity the world does not
// hold: false, still answered (the evaluator returns 1).
const CharacterMoverClass = "STUConfigVarDoesEntityHaveCharacterMoverComponent"

// NoEntityAnswer is an entity fact's answer for the null id (an unset or invalid entity field; dq16): unanswered, except
// the classes whose stock evaluator answers anyway: the team -1 (0xceedc0, dq7), the filter test false (0xcf4340 ->
// 0xd0da20, dq10), whether it is a bot false (0xcdb700, dq2), its controller and its pet owner the null entity (0xcd1940 ->
// 0xda7f10, dq2; 0xce2cf0 -> 0xd1bee0, dq15), the one-list pool getters 0 (0xd1ac30 and its siblings, driver.NoPools).
func NoEntityAnswer(class string) (Value, bool) {
	switch class {
	case TeamClass:
		return -1, true
	case FilterClass, "STUConfigVarIsEntityAIBot", PrimaryPossessorClass, HasHardPointClass, CharacterMoverClass, HumanControlledClass:
		return false, true
	case "STUConfigVarGetPrimaryPossessorEntity", PetOwnerClass:
		return Entity{}, true
	case "STUConfigVarGetEntityHealth", "STUConfigVarGetEntityCurrentRestorableHealth", "STUConfigVarGetEntityMaxRestorableHealth", MovePitchClass:
		return 0.0, true
	case "STUConfigVarGetEntityCombinedHealth", "STUConfigVarGetEntityCombinedRestorableHealth", "STUConfigVarGetEntityCombinedMaxRestorableHealth",
		"STUConfigVarGetEntityCombinedMaxHealth":
		// the sums write 0 for the null id and succeed (0xd177c0 @0xd17ace, 0xd18110 @0xd18406, 0xd17e00 @0xd180f6, 0xd17ae0 @0xd17af7;
		// the maximum health's 0xd17aea -> 0xd17de7)
		return F32(0), true
	case VelocityClass:
		return Vec3{}, true
	}
	return nil, true
}

// HumanControlledClass is STUConfigVarIsEntityPlayerControlled {m_entity (+0x10)}: a bool. CODE, evaluator 0xCC9BF0 (its tail obfuscated, read with
// deob.sh): m_entity evaluated (the null id 0x3241288 when unset), looked up in the world's entity table (0xCC9CE0); a held
// entity gives 0xDA6910(entity, 0), the player record of its component 43 or 44 (the same record STUConfigVarHasHighlightStat reads +0x1D2
// of), and the answer is that record's component test 0x182C470 with 0x4B (component 75, the hero a possession names) set and
// 0x5C (component 92, an AI controller's) clear (0xCC9F77..0xCC9F9B: dl = 1). No entity, an unheld one or no record: false
// (0xCC9D0D: dl = 0); every path writes and succeeds (0xF66AF0, al = 1). So: an entity a human player controls (his body or
// his player entity); a training bot's or a PvE enemy's controller carries 92, a made entity has no record. HYPOTHESIS
// (s16-human-controlled): the record 0xDA6910 gives is the controlling player entity (driver.EntityFacts.Controller).
const HumanControlledClass = "STUConfigVarIsEntityPlayerControlled"

// MovePitchClass is STUConfigVarGetEntityVisualPitchInDegrees {m_entity (A83C2C26)}: CODE 0xcdba20 evaluates m_entity, looks it up (vt+0x168), takes its
// movement component (28, 0xbe76f0) and writes the int16 at its state +0x42 (0xc61f70: x 9.58738e-05, 2 pi / 65536) times
// 57.29578 (0x262bd0c) at 0xcdbd3e: the pitch in degrees, down positive, of any entity. No entity or no movement component:
// it writes 0.0 (0xcdbd56). The pitch at state +0x42 is the mover's (mover.go EyeHeight). Reinhardt's Earthshatter foe read it.
const MovePitchClass = "STUConfigVarGetEntityVisualPitchInDegrees"

// PrimaryPossessorClass is STUConfigVarAIIsPathFollowing {m_entity (A83C2C26)}: a bool. CODE 0xcc80b0 evaluates m_entity (the null id
// 0x3241288 when unset) and asks the host entity (ctx vt+0x30) its vt+0x250, 0xd14700 (slot 74 of the entity vtables
// 0x262e740 and 0x266d1b8): the world lookup (vt+0x70 -> vt+0x168) of the id fails -> 0 (false), so the null entity and an
// entity the world does not hold are false (PROVEN). For a held entity it checks component 86 (0xbc3020: word 1 bit 22) of it
// and of the entity the world's vt+0x240 gives (0xda5e40); which entity that is was not read (scriptedit: "the primary
// player"). B92 n10 (the training shooter's "at home") asks it with no entity: false, so home is the distance alone.
const PrimaryPossessorClass = "STUConfigVarAIIsPathFollowing"

// TeamlessSpectatorClass is STUConfigVarGetEntityIsOmniscientSpectator {m_entity (A83C2C26, +0x10)}: a bool. STOCK evaluator 0xcec6c0 (impl vt 0x2663c78
// slot 4) evaluates m_entity as an id (0xf64c20); the null id (0x3241288) or the invalid id (low 29 bits all ones) leaves it
// without a value (0xceccda), as does an entity the world lookup (vt+0x168, then 0xda8520) does not give. For a held entity
// 0xc1ecd0 answers: the component of mask word 0 bit 25 (0xbcacb0) has its filter word at +0x58 with bit 28 (the spectator
// bit) set and none of the team bits 23 to 27 (0xb8af40 returns -1); without that component it is false. The objective HUD
// (0x1FEB n25) and the fire score (0x1CF n64) ask it of the local player: team 0 / no score for a spectator.
const TeamlessSpectatorClass = "STUConfigVarGetEntityIsOmniscientSpectator"

// ControlledBodyClass is STUConfigVarGetEntityGameModeParticipantPossessable {m_entity (A83C2C26, +0x10)}: an entity, the body an entity's possession names (the
// Workshop maps players to it: Kill's target STUConfigVarArrayMap{list, STUConfigVarGetEntityGameModeParticipantPossessable{entity}}, the C++ server's docs/ workshop-as-dictionary.md).
// STOCK evaluator 0xcc90f0 (impl vt 0x2660b10, gp15): m_entity (unset: the null id) looked up in the world (vt+0x60 ->
// vt+0x168; not held: the null id after a re-poll registration); its component 44 (0xbd59a0, bit 0x2C; none: the null id);
// 0xda6c30 answers slot 0 (+0xd0, 0xbd4710) when it resolves to an entity with component bit 25 (filter), else slot 2
// (+0xd8, 0xbd5370) on the same test, else the null id. Always a value.
const ControlledBodyClass = "STUConfigVarGetEntityGameModeParticipantPossessable"

// EntityRedirectClass is STUConfigVarGetCGLogicNonPlayerEntity {m_entity (+0x10)}: an entity. STOCK evaluator 0xce3a40 (c22): a held entity with component
// 44 answers ControlledBodyClass's body (0xda6c30); one without it, and an id the world lacks, the id itself; the null id the
// null id. A world's Fact answers it only for an entity it knows to carry component 44 (evaluateSpecial).
const EntityRedirectClass = "STUConfigVarGetCGLogicNonPlayerEntity"

// PossessionListClass is STUConfigVarGetPrimaryAndCurrentPossessedEntities {m_entity (+0x10)}: a list of entities, an entity's possession. STOCK evaluator 0xcf2ee0 (impl
// vt 0x26645a8 slot 5, tb12): m_entity (null: the invalid id) is looked up in the world (vt+0x60 -> vt+0x168); with component 44
// (bit 0x2C, 0xbd59a0) the list gets the record's controlled body (0xbd4a90, +0xd0) and its primary possessable (0xbd56f0, +0xd8)
// when that differs; an entity without component 44 lists nothing, and an id the world lacks only reports (0xbdba60) and lists
// nothing. The client's arm is the same (REWatch ow-script facts.rs, 3740fc1). 0x265F n29 relays the computer's pick 0x1214 from its
// section-126 child on the player to STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner}: the player's entity, so the player's body, whose section-12 child takes it.
const PossessionListClass = "STUConfigVarGetPrimaryAndCurrentPossessedEntities"

// PlayerNeutralClass is STUConfigVarGetEntityIsSpectator {m_entity (A83C2C26, +0x10)}: a bool, whether the entity's player is neutral. STOCK
// evaluator 0xce5e50 (impl vt 0x2663380, gp14): it evaluates m_entity (0xf64c20); the null id (0x3241288) or the invalid
// id (low 29 bits all set) gives no value (0xce6206); else it looks the entity up (vt+0x168; not held: no value, 0xce618f),
// takes its player record (0xda8520) and answers 0xc1f000 on it: bit 28 of the filter word (the neutral/spectator bit).
const PlayerNeutralClass = "STUConfigVarGetEntityIsSpectator"

// TeamHostileClass is STUConfigVarIsCosmeticallyHostileTeam {m_team (+0x10)}: a bool, whether the team is hostile to the instance entity's player (the
// payload HUD colours the attacking team by it, the C++ server's docs/ payload.md). STOCK 0x935da0 (gp13, deob): no context entity
// (ctx vt+0x90) leaves it without a value; no player (vt+0x70 -> 0x978a30 -> 0x582b10) is false; m_team is an int, -1
// without one (0xf65260); the answer is 0xc1cb00(team, player, 0xc1ecd0(player) = TeamlessSpectatorClass): a teamless
// spectator sees team 1 as hostile; a neutral player (bit 28, 0xc1f000) any team but its own (0xc1b570); else -1 or 4 on
// either side is hostile, the same team not, another team hostile. 0xc1cb00's first path (a non-empty list in the local
// player's record +0x140, answering team == entry +0x18) is the client's own view; the server has no such list
// (HYPOTHESIS: empty for a playing client).
const TeamHostileClass = "STUConfigVarIsCosmeticallyHostileTeam"

// HasHardPointClass is STUConfigVarGetEntityHasHardPoint {m_entity (+0x10), m_hardPoint (+0x18)}: a bool, whether the entity's model has the hard
// point. CODE 0xcf14f0 -> 0xd1a160: world lookup (vt+0x168; not held: false), component 1 (none: false), 0x1afec80: its
// entity's component 4 -> 0x1ae6520: +0x1b8 set and 0x17ad5e0 finds the point among the 0x30-byte entries of +0xd8 (count byte
// +0x131, key +0x20). That table being the model's hard points is INFERRED from the field and the class's use (Torbjorn's
// 0x168C n62 asks it of self, hard point 0x10).
const HasHardPointClass = "STUConfigVarGetEntityHasHardPoint"

// AIUnflaggedClass is STUConfigVarIsEntityFullAITeamMember {m_controllerEntity (+0x10)}: CODE 0xce2650: the entity (null id by default) looked up (vt+0x168;
// not held: no value); its definition (+0x30, typed 0x2d903d8; 0x16ec160) looked for the component of hash 0x76AF64F0 (STUAIBot)
// (component 92, STUAIBot) in the map at +0x38; found with byte +0x8 (m_isNotFullTeammate) zero: true, else false. What the flag
// means is not read; 33 definitions have it 0, 15 have it 1.
const AIUnflaggedClass = "STUConfigVarIsEntityFullAITeamMember"

// PetOwnerClass is STUConfigVarGetPetMaster {m_petEntity}: the owner an entity's pet component (72) names, +0xd8, else the null entity,
// for any entity (0xce2cf0 -> 0xd1bee0, dq15).
const PetOwnerClass = "STUConfigVarGetPetMaster"

// VelocityClass is STUConfigVarGetEntityVelocityVector {m_entity, m_queryRigidBody}: an entity's velocity. CODE 0xcf28b0 hands 0xd1fd80 the world, the
// id and the flag and succeeds when it does; 0xd1fd80 always returns 1 (al=1 at 0xd202ea): a world lookup (vt+0x168) that
// fails, or an entity 0x182c470 rejects, writes the zero vector (0xd202e4), so an entity without a mover (a made entity) or
// one the world does not hold reads (0,0,0), never null (PROVEN me10).
const VelocityClass = "STUConfigVarGetEntityVelocityVector"

// AskedEntity is the entity an asked class names; false for a class that names none.
func AskedEntity(class string, cfg Config, ctx Context) (uint32, bool) {
	field, ok := names(ctx).entityFacts[class]
	if !ok || cfg[field] == nil {
		return 0, false
	}
	return ToEntity(Evaluate(cfg[field], ctx)), true
}

// AskedPoints are a ground-pitch question's points (m_offset: a vector or a list of vectors) and the height of its casts
// (m_height, 2 when absent).
func AskedPoints(cfg Config, ctx Context) ([]Vec3, float64, bool) {
	height := 2.0
	if h := cfg["m_height"]; h != nil {
		height = F32(Float(Evaluate(h, ctx)))
	}
	var points []Vec3
	switch p := data.Obj(cfg["m_offset"]); data.Str(p["$"]) {
	case "STUConfigVarVec3":
		points = append(points, vec3Literal(data.Obj(p["m_value"]), true))
	case "STUConfigVarArray":
		for _, item := range data.Lst(p["m_configVars"]) {
			o := data.Obj(item)
			if data.Str(o["$"]) != "STUConfigVarVec3" {
				return nil, 0, false
			}
			points = append(points, vec3Literal(data.Obj(o["m_value"]), true))
		}
	default:
		return nil, 0, false
	}
	return points, height, true
}

// LoadoutTextureClass is STUConfigVarGetLoadoutIcon {m_loadout (C68C8155, +0x20)}: the texture of a loadout (an ability). STOCK evaluator
// 0xce8be0 (impl vt 0x26637a8 slot 4, gp2): it evaluates m_loadout, resolves the asset, type-checks it as STULoadout (is-a
// 0x2da34e0, desc 07A0E32F) and answers Asset(its texture m_texture: table +0x48, guid +0x50); Asset(0) on any failure, so
// it always gives a value. The loadout records are the host's (LoadoutTextures); a context without them answers Asset(0).
const LoadoutTextureClass = "STUConfigVarGetLoadoutIcon"

// LoadoutTextures is a context that knows the loadout records' textures.
type LoadoutTextures interface {
	// LoadoutTexture is the texture GUID of the loadout asset; false when the asset is not a loadout the context knows.
	LoadoutTexture(loadout uint64) (uint64, bool)
}

// loadoutTexture is LoadoutTextureClass's value: Asset(texture) or Asset(0).
func loadoutTexture(o Config, ctx Context) Value {
	asset, ok := Evaluate(o["m_loadout"], ctx).(Asset)
	if !ok || asset.GUID == 0 {
		return Asset{}
	}
	if host, ok := ctx.(LoadoutTextures); ok {
		if texture, ok := host.LoadoutTexture(asset.GUID); ok {
			return Asset{GUID: texture}
		}
	}
	return Asset{}
}

// LoadoutFactClass is STUConfigVarGetLoadoutInfo {m_loadout (+0x10), m_type (+0x18, LoadoutInfoType)}: a fact of a loadout (an ability).
// STOCK evaluator 0xCEE7B0 (impl vt 0x2663EE0): it evaluates m_loadout as an object (0xF65540: an asset's GUID, a list's
// first item; else 0), loads it (0x173BA30), type-checks it as STULoadout (is-a 0x2DA34E0) and answers by m_type: 0 whether
// its m_category (+0x88) is 3 (UltimateAbility), a bool; 1 its m_name (+0x10, the reference's GUID, 0xF67090), an asset;
// 2 whether one of its m_tagFilters target tags (+0x68, 16-byte references, GUID at +0x8) is guidname.TagLoadoutTarget (the constant at
// 0xCEE88A), a bool. No loadout, or another type: no value. The REWatch client reads it the same way (ow-formats cfg.rs).
const LoadoutFactClass = "STUConfigVarGetLoadoutInfo"

// LoadoutUltimateCategory is the m_category of an ultimate ability (LoadoutCategory UltimateAbility).
const LoadoutUltimateCategory = 3

// LoadoutFacts is what STUConfigVarGetLoadoutInfo reads of a loadout record.
type LoadoutFacts struct {
	Category int64
	Name     uint64
	Tags     []uint64
}

// Loadouts is a context that knows the loadout records.
type Loadouts interface {
	// LoadoutFacts is the loadout's category, name and target tags; false when the asset is not a loadout the context knows.
	LoadoutFacts(loadout uint64) (LoadoutFacts, bool)
}

// loadoutFact is LoadoutFactClass's value.
func loadoutFact(o Config, ctx Context) Value {
	guid := firstAssetGUID(Evaluate(o["m_loadout"], ctx))
	host, ok := ctx.(Loadouts)
	if guid == 0 || !ok {
		return nil
	}
	l, ok := host.LoadoutFacts(guid)
	if !ok {
		return nil
	}
	switch data.Int(o["m_type"]) {
	case 0:
		return l.Category == LoadoutUltimateCategory
	case 1:
		return Asset{GUID: l.Name}
	case 2:
		return slices.Contains(l.Tags, guidname.TagLoadoutTarget)
	}
	return nil
}

// MapMusicClass is STUConfigVarGetMapTease {m_map (4E87690F, +0x20)}: the music a map's header names. STOCK evaluator 0xCD87A0 (impl vt
// 0x26621B0): it evaluates m_map as an object (0xF65540: an asset's GUID, a list's first item; else 0), makes the GUID of type
// 09F (0x43C520(0x9E): the bit-reversed type field 0x790) with the map's low 32 bits, loads it (0x173BA30), type-checks it as
// an STUMapHeader (is-a 0x2DACCD8) and answers Asset(the GUID at +0x80: m_musicTease, o 0x78, its reference's GUID); Asset(0)
// on any failure, so it always gives a value. The mode music graphs read it of the current map (0xE6B n191: STUConfigVarGetMap).
const MapMusicClass = "STUConfigVarGetMapTease"

// MapHeaderType is the type field (bits 48 to 59) of a map header's GUID (09F).
const MapHeaderType = 0x790

// MapMusics is a context that knows the map headers' m_musicTease.
type MapMusics interface {
	// MapHeaderMusic is the asset the header names; false for a header the context does not know or one that names none.
	MapHeaderMusic(header uint64) (uint64, bool)
}

// mapMusic is MapMusicClass's value: Asset(music) or Asset(0).
func mapMusic(o Config, ctx Context) Value {
	header := uint64(MapHeaderType)<<48 | firstAssetGUID(Evaluate(o["m_map"], ctx))&0xFFFFFFFF
	if host, ok := ctx.(MapMusics); ok {
		if music, ok := host.MapHeaderMusic(header); ok {
			return Asset{GUID: music}
		}
	}
	return Asset{}
}

// OwnedOfDefinitionClass is STUConfigVarGetNumPets {m_petMaster (+0x10) entity, m_petEntityType (+0x18) entity definition}: how many entities of
// the definition the entity has. STOCK evaluator 0xccf2d0 (impl vt 0x2661478 slot 4): it evaluates m_petEntityType (0xf65540; none:
// no value) and m_petMaster as an entity id (0xf64c20; the null id or the invalid id, low 29 bits all ones: no value), then
// 0xd24a20 looks the entity up in the asking world's entity table (id & 0xfff buckets); an entity the world does not have
// answers 0, one it has asks 0xc6cda0 (the entity's component at +0x58 picked through the +0x88 mask words) for its count of
// the definition, and the count is set as an int (0xf66e10). Symmetra's HUD (0x157E n17 StateStack, #1674) reads it with
// m_petMaster = GetOwner's controller and m_petEntityType = her turret 0x0400000000002658. HYPOTHESIS for the relation: the
// entities the entity made or masters (the component 0xc6cda0 picks is not named); the host's OwnedOfDefinition answers it.
const OwnedOfDefinitionClass = "STUConfigVarGetNumPets"

// DefinitionCounter is a context that knows how many entities of a definition an entity has (OwnedOfDefinitionClass).
type DefinitionCounter interface {
	// OwnedOfDefinition is the count; known is false where the context does not know the entity (stock: 0).
	OwnedOfDefinition(entity uint32, definition uint64) (count int, known bool)
}

// ownedOfDefinition is OwnedOfDefinitionClass's value; ok is false for a context that does not count definitions, which leaves
// the class to Native as before.
func ownedOfDefinition(o Config, ctx Context) (Value, bool) {
	counter, ok := ctx.(DefinitionCounter)
	if !ok {
		return nil, false
	}
	def, _ := Evaluate(o["m_petEntityType"], ctx).(Asset)
	if def.GUID == 0 {
		return nil, true
	}
	entity := ToEntity(Evaluate(o["m_petMaster"], ctx))
	if NoEntity(entity) {
		return nil, true
	}
	count, known := counter.OwnedOfDefinition(entity, def.GUID)
	if !known {
		count = 0
	}
	return I32(int64(count)), true
}

// AskedEntityFields is the table of the classes that ask a fact of an entity and the field that names it (a copy).
func AskedEntityFields() map[string]string {
	out := make(map[string]string, len(entityFacts))
	for class, field := range entityFacts {
		out[class] = field
	}
	return out
}

// LocalTeamClass is STUConfigVarGetLocalPlayerPossessedViewTeam (no members): the team of the local player's view. LocalViewClass is STUConfigVarGetLocalPlayerPossessedView
// (GetLocalPlayerPossessedView), the entity it starts from.
const (
	LocalTeamClass = "STUConfigVarGetLocalPlayerPossessedViewTeam"
	LocalViewClass = "STUConfigVarGetLocalPlayerPossessedView"
)

// localTeam is LocalTeamClass's value. CODE 0x929890: ctx vt+0x40 (the local player) and 0x6ec360 find the entity as
// LocalViewClass's evaluator 0x936bf0 does; it looks the entity up and writes its team (0x96b570), -1 when the world holds
// none; with no local player it fails and writes nothing. A world that asks (a body's: the server stands for its owner's
// client) gives its view's team; a map object's or the mode's world has no local player on the server, so no value, quietly
// (as STUStatescriptGameMessageTargetSpecific's BD82DDBE): the Dorado spawn wall 0x0FA8 n6 reads it per viewer for m_firstPersonInvisible, which each client
// evaluates with its own team.
func localTeam(ctx Context) Value {
	a, ok := ctx.(Asker)
	if !ok || !a.Asks() {
		return nil
	}
	view := ToEntity(ctx.Native(Config{"$": LocalViewClass}))
	if view == 0 {
		return nil
	}
	if !ValidEntity(view) {
		return -1
	}
	team, known := a.Fact(TeamClass, view, Config{"$": TeamClass})
	if !known {
		return nil
	}
	return team
}

// SpectateOptionsSet is SpectateOptionsClass on a spectator component's flags (0xCE6960): m_forwardChaining 0 asks every bit
// of the mask m_option set, 1 any of them.
func SpectateOptionsSet(flags uint64, o Config) bool {
	mask := uint64(data.Int(o["m_option"]))
	if data.Int(o["m_forwardChaining"]) == 0 {
		return flags&mask == mask
	}
	return flags&mask != 0
}
