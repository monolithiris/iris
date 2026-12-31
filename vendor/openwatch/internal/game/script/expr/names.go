// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
)

// Names are what the evaluator and the runtime read of a version's tables: the classes, fields and attributes of the role
// table (data/statescript_roles_174.json), the variables, parameters, messages and assets of the identifier table
// (data/statescript_ids_174.json) and the numbers of the client-constants table they answer with. A composition root
// builds them once (NewNames) and gives them to the components it makes through their configuration; a context answers
// them (Context.Names).
type Names struct {
	scaleSetting int     // the host entity's setting STUConfigVarGetRulesetHealthScalar reads (ids settings.scale)
	tutorialMode uint64  // the game mode STUConfigVarIsInTutorialMode tests for (ids mode.tutorial)
	candidateVar int     // the variable (and parameter) a filter's condition reads the entity under test from (ids filter.candidate)
	heroTag      uint64  // the target tag every hero body carries (ids tag.hero)
	auraBegun    uint64  // the game message an aura's instance gets with each application (ids message.aura_begun)
	leaderScore  int     // the entity variable a free-for-all's players are put in order of (ids deathmatch.score)
	headBelow    float64 // how far under the eye a capsule's head starts (constants combat.head_below)
	critical     uint64  // the hit-volume region that is a body's head (ids combat.critical_region)
	botPoses     BotPoseNames
	sight        SightNames
	sightFilter  uint64  // the filter asset of a TrackTargets state's sight rays when it names none (ids query.sight_filter)
	blastFilter  uint64  // the filter asset of an explosion that names none (ids combat.blast_filter)
	shotFilter   uint64  // the cast filter asset of a volley that names none (ids combat.shot_filter)
	hitCandidate int     // the parameter an impact's filter condition reads the body met from (ids hit.candidate)
	hitSource    int     // and the shooter's body (ids hit.source)
	phasedVar    int     // the entity variable that holds a body out of what its enemies do (ids entity.phased)
	depletedVar  int     // the owner variable set on a held body whose health ran out (ids body.depleted)
	spawnLift    float64 // how far over a body's feet its spawn point is answered (constants natives.spawn_lift)
	pushWindow   float64 // the seconds a push stays the credit of a death that follows it (constants combat.push_window)
	healed       uint64  // the game message the one healed is told of a heal (ids message.healed)
	detonated    uint64  // the game message a flown projectile's entity is told of its explosion (ids message.detonated)
	calledOut    uint64  // the game message the entity a player's callout names is told of it (ids message.called_out)
	flightEnded  uint64  // the game message a flown projectile's entity is told when its flight is over (ids message.flight_ended)
	healerParam  int     // its healer (ids param.healer)
	madeEntity   uint64  // the game message a maker is told of the entity its volley left (ids message.made_entity)
	madeParam    int     // that entity (ids param.made_entity)
	ultCharge    uint64  // the ultimate charge graph's own message that adds to the charge (ids message.ult_charge)
	ultAmount    int     // its amount (ids param.ult_charge_amount)
	ultSet       uint64  // the message that sets the charge to a share of the cost (ids message.ult_set)
	ultShare     int     // that share (ids param.ult_set_share)
	ultHeld      int     // the mech charge D.Va's pilot keeps (ids body.ult_held)
	ultHeldCost  int     // and the mech's cost (ids body.ult_held_cost)
	partPool     int     // the pool field of an entry of a hit's param.pools (ids pools.part_pool)
	partAmount   int     // and its amount field (ids pools.part_amount)
	respawnTime  uint64  // the game message a mode graph tells the bodies their respawn wait by (ids message.respawn_time)
	respawnParam int     // its seconds (ids param.respawn_seconds)
	respawnElse  float64 // the wait of a mode whose graph tells none (constants combat.respawn_fallback)
	moveTo       MoveToNumbers
	spawnRoom    SpawnRoomNames
	controlPoint int
	controlLock  int
	objective    ObjectiveNames

	// Control's mode graph round point variables (ids control.round_points, control.round)
	controlRoundPoints, controlRound int

	spawn    SpawnNames
	wallTest WallTestNumbers
	probes   ProbeNumbers
	grapple  GrappleNames
	volley   VolleyNames
	spread   SpreadNames
	ai       AINames

	// serverMove and serverPosition are the state classes of the role table's server_move and server_position families: a
	// server-only node of the first moves the body, and while the second is on the owner's client holds its body for the
	// server's states (driver.BodyScript.ServerMoves).
	serverMove, serverPosition map[string]bool

	// nativeDefaults are the native_default classes' answers (NativeDefaults); scaleClass the entity scale's class.
	nativeDefaults map[string]Value
	scaleClass     string
	// entityFacts are the asked classes that ask a fact of an entity, with the field that names the entity.
	entityFacts map[string]string

	wouldStackToTop, stackVar, stackPriority string // role var_would_stack_to_top
	localToWorld, frameEntity, framePoint    string // role local_to_world

	findEntity, findAny, findAll, findNone, findFilter string // role find_entity_by_tags
	noticeSet, noticeEntity                            string // role notice_targets
	valueTotal, frameSeconds, entityVelocity           string // roles value_record_total, frame_seconds, entity_velocity
	ownedCount, ownedOwner, ownedDef                   string // role owned_entity_count
	enumConst, enumValue                               string // role enum_constant
	everyone                                           string // role everyone_set

	fold                                               string // role list_fold
	foldInit, foldList, foldStep, foldResult           string
	foldAccumulator, foldElement, foldIndex, foldCount int
}

// NewNames are the names of a version's tables. A table that lacks one is a broken build and panics, as the tables' own
// readers do.
func NewNames(id *ids.Table, r *roles.Table, c *clientconst.Table) *Names {
	n := &Names{
		scaleSetting: id.Var("settings.scale"),
		tutorialMode: id.Asset("mode.tutorial"),
		candidateVar: id.Var("filter.candidate"),
		heroTag:      id.Asset("tag.hero"),
		auraBegun:    id.Message("message.aura_begun"),
		leaderScore:  id.Var("deathmatch.score"),
		headBelow:    c.Metres("combat.head_below"),
		critical:     id.Asset("combat.critical_region"),
		botPoses: BotPoseNames{Graph: id.Graph("bots.pose_graph"), Armed: id.Var("bots.armed"), ArmedClip: id.Asset("bots.pose_armed"),
			UnarmedClip: id.Asset("bots.pose_unarmed"), GunKept: c.Number("bots.gun_kept")},
		sight: SightNames{Centre: id.Asset("query.sight_centre_hard_point"), High: id.Asset("query.sight_high_hard_point"),
			Low: c.Number("query.sight_low"), HighShare: c.Number("query.sight_high"), SideHeight: c.Number("query.sight_side_height"),
			SideWidth: c.Number("query.sight_side_width")},
		sightFilter:  id.Asset("query.sight_filter"),
		blastFilter:  id.Asset("combat.blast_filter"),
		shotFilter:   id.Asset("combat.shot_filter"),
		hitCandidate: id.Param("hit.candidate"),
		hitSource:    id.Param("hit.source"),
		phasedVar:    id.Var("entity.phased"),
		depletedVar:  id.Var("body.depleted"),
		spawnLift:    c.Metres("natives.spawn_lift"),
		pushWindow:   c.Seconds("combat.push_window"),
		healed:       id.Message("message.healed"),
		detonated:    id.Message("message.detonated"),
		calledOut:    id.Message("message.called_out"),
		flightEnded:  id.Message("message.flight_ended"),
		healerParam:  id.Param("param.healer"),
		madeEntity:   id.Message("message.made_entity"),
		madeParam:    id.Param("param.made_entity"),
		ultCharge:    id.Message("message.ult_charge"),
		ultAmount:    id.Param("param.ult_charge_amount"),
		ultSet:       id.Message("message.ult_set"),
		ultShare:     id.Param("param.ult_set_share"),
		ultHeld:      id.Var("body.ultimate_held"),
		ultHeldCost:  id.Var("body.ultimate_held_cost"),
		partPool:     id.Var("pools.part_pool"),
		partAmount:   id.Var("pools.part_amount"),
		respawnTime:  id.Message("message.respawn_time"),
		respawnParam: id.Param("param.respawn_seconds"),
		respawnElse:  c.Seconds("combat.respawn_fallback"),
		moveTo: MoveToNumbers{
			Cap: c.Number("nodes.moveto.cap_default"), Progress: c.Metres("nodes.moveto.progress_default"),
			Stuck: c.Seconds("nodes.moveto.stuck_default"), RefuseNear: c.Metres("nodes.moveto.refuse_near"),
			StopPastGraph: c.Word("nodes.moveto.stop_past_graph"),
		},
		controlPoint: id.Graph("map.control_point"),
		controlLock:  id.Var("control.lock"),
		objective: ObjectiveNames{
			PointGraph: id.Graph("map.control_point"), PointBodies: [2]int{id.Var("objective.point_bodies.0"), id.Var("objective.point_bodies.1")},
			PayloadGraph: id.Graph("map.payload"), PayloadBodies: [2]int{id.Var("objective.payload_attackers"), id.Var("objective.payload_defenders")},
		},

		controlRound: id.Var("control.round"), controlRoundPoints: id.Var("control.round_points"),

		spawnRoom: SpawnRoomNames{
			Graph: id.Graph("map.spawn_room"), TeamVar: id.Var("map.spawn_room_team"), Message: id.Message("message.spawn_room"),
			HealGraph: id.Graph("spawn_room.heal_graph"), HealNode: id.Node("spawn_room.heal"),
			BoxWidth: c.Metres("match.room.box_width"), BoxHeight: c.Metres("match.room.box_height"),
		},
		spawn: SpawnNames{
			TagsVar: id.Var("mode.spawn_tags"), Manager: id.Graph("mode.spawn_manager"), AllVar: id.Var("spawn_manager.all_tags"),
			PhaseEnd: id.Graph("map.logic.phase_end"), Phase: id.Var("mode.phase"), PhaseEndVar: id.Var("mode.phase_end"),
			FreeTag: id.Asset("tag.free_spawn"), Candidates: []int{id.Var("spawn_manager.candidates.0"), id.Var("spawn_manager.candidates.1")},
		},
		wallTest: WallTestNumbers{
			AngleDefault: c.Number("nodes.walltest.angle_default"), Degree: F32(c.Number("nodes.walltest.degree")),
			StepsDefault: c.Count("nodes.walltest.steps_default"),
		},
		probes:  ProbeNumbers{Epsilon: F32(c.Metres("nodes.probe.epsilon")), Half: c.Number("nodes.probe.half")},
		grapple: newGrappleNames(r, c),
		volley:  newVolleyNames(id, r, c),
		spread:  newSpreadNames(r),
		ai:      newAINames(r, id),

		serverMove:     classSet(r, "server_move"),
		serverPosition: classSet(r, "server_position"),

		nativeDefaults: NativeDefaults(r, c),
		scaleClass:     r.Class("native_default.entity_scale"),

		wouldStackToTop: r.Class("var_would_stack_to_top"),
		stackVar:        r.Field("var_would_stack_to_top", "variable"),
		stackPriority:   r.Field("var_would_stack_to_top", "priority"),
		localToWorld:    r.Class("local_to_world"),
		frameEntity:     r.Field("local_to_world", "entity"),
		framePoint:      r.Field("local_to_world", "point"),

		findEntity:     r.Class("find_entity_by_tags"),
		findAny:        r.Field("find_entity_by_tags", "any"),
		findAll:        r.Field("find_entity_by_tags", "all"),
		findNone:       r.Field("find_entity_by_tags", "none"),
		findFilter:     r.Field("find_entity_by_tags", "filter"),
		noticeSet:      r.Class("notice_targets"),
		noticeEntity:   r.Field("notice_targets", "entity"),
		valueTotal:     r.Class("value_record_total"),
		frameSeconds:   r.Class("frame_seconds"),
		entityVelocity: r.Class("entity_velocity"),
		ownedCount:     r.Class("owned_entity_count"),
		ownedOwner:     r.Field("owned_entity_count", "controller"),
		ownedDef:       r.Field("owned_entity_count", "definition"),
		enumConst:      r.Class("enum_constant"),
		enumValue:      r.Field("enum_constant", "value"),
		everyone:       r.Class("everyone_set"),

		fold:            r.Class("list_fold"),
		foldInit:        r.Field("list_fold", "initial"),
		foldList:        r.Field("list_fold", "list"),
		foldStep:        r.Field("list_fold", "step"),
		foldResult:      r.Field("list_fold", "result"),
		foldAccumulator: r.Attr("list_fold", "accumulator"),
		foldElement:     r.Attr("list_fold", "element"),
		foldIndex:       r.Attr("list_fold", "index"),
		foldCount:       r.Attr("list_fold", "count"),
	}
	n.entityFacts = make(map[string]string, len(entityFacts)+1)
	for class, field := range entityFacts {
		n.entityFacts[class] = field
	}
	// its velocity (HYPOTHESIS: the lead position of a target is its place plus this times four frames)
	n.entityFacts[n.entityVelocity] = "m_entity"
	return n
}

// classSet is the classes of a role family (roles.Table.Members).
func classSet(r *roles.Table, family string) map[string]bool {
	set := map[string]bool{}
	for _, m := range r.Members(family) {
		set[m.Class] = true
	}
	return set
}

// ServerMoveClasses are the state classes whose server-only nodes move the body (the role family server_move); none without
// Names.
func (n *Names) ServerMoveClasses() map[string]bool {
	if n == nil {
		return nil
	}
	return n.serverMove
}

// ServerPositionClasses are the state classes during which the owner's client holds its body for the server's states (the
// role family server_position); none without Names.
func (n *Names) ServerPositionClasses() map[string]bool {
	if n == nil {
		return nil
	}
	return n.serverPosition
}

// names are the names a context answers; a context with none is a component made outside a composition root.
func names(ctx Context) *Names {
	n := ctx.Names()
	if n == nil {
		panic("expr: the context has no Names: the composition root builds them (expr.NewNames) and gives them through the configuration")
	}
	return n
}

// MoveToNumbers are the client's numbers of a MoveTo that holds the body (its mover's modifier class 1): the defaults its configure gives
// a field the node leaves out (the exit caps, the progress distance, the stuck time), the distance within which its enter refuses
// a destination behind the body, and the graph whose flight stops past its destination (client constants nodes.moveto.*).
type MoveToNumbers struct {
	Cap, Progress, Stuck, RefuseNear float64
	StopPastGraph                    uint64
}

// MoveTo are the client's numbers of a MoveTo that holds the body.
func (n *Names) MoveTo() MoveToNumbers { return n.moveTo }

// WallTestNumbers are the client's numbers of a wall test (STUStatescriptStateTrackSlamming): the half angle of a node that gives none (degrees), the
// radians of a degree it turns the angle into, and the steps of a trial of a node that gives none (client constants
// nodes.walltest.*).
type WallTestNumbers struct {
	AngleDefault, Degree float64
	StepsDefault         int
}

// WallTest are the client's numbers of a wall test.
func (n *Names) WallTest() WallTestNumbers { return n.wallTest }

// ProbeNumbers are the client's numbers of the wall sweep (STUStatescriptStateValidateWidth) and the ground probe (STUStatescriptStateValidateColumnHeight): the floor of the
// sweep's lengths and what the probe divides its width by (client constants nodes.probe.*).
type ProbeNumbers struct {
	Epsilon, Half float64
}

// Probes are the client's numbers of the wall sweep and the ground probe.
func (n *Names) Probes() ProbeNumbers { return n.probes }

// GrappleNames are the grapple's (role grapple, STUStatescriptStateExtender) fields by their role names, and the client's numbers of its tick
// and its aim start (client constants nodes.grapple.*): the fan's offset and the normal limit of a node that
// gives none, the least distance and fraction of a fan's hit, how near 1 the direction's y may be before the fan's first offset
// is crossed with +z, and the category of the aim start's clip sweep. Class is the role's class, whose outputs the frames send
// bound to the state (driver.outputWriter).
type GrappleNames struct {
	Class                                   string
	Fields                                  map[string]string
	FanOffsetDefault, NormalLimitDefault    float64
	FanLeast, FanLeastFraction, UpTolerance float64
	ClipCategory                            int
}

func newGrappleNames(r *roles.Table, c *clientconst.Table) GrappleNames {
	class := r.Class("grapple")
	fields := make(map[string]string, len(r.Roles["grapple"].Fields))
	for role := range r.Roles["grapple"].Fields {
		fields[role] = r.Field("grapple", role)
	}
	return GrappleNames{
		Class: class, Fields: fields, FanOffsetDefault: c.Metres("nodes.grapple.fan_offset_default"),
		NormalLimitDefault: c.Number("nodes.grapple.normal_limit_default"), FanLeast: c.Metres("nodes.grapple.fan_least"),
		FanLeastFraction: c.Number("nodes.grapple.fan_least_fraction"), UpTolerance: c.Number("nodes.grapple.up_tolerance"),
		ClipCategory: int(c.Word("nodes.grapple.aim_clip_category")),
	}
}

// Grapple are the grapple's field names and the client's numbers of its tick and aim start.
func (n *Names) Grapple() GrappleNames { return n.grapple }

// VolleyNames are the weapon volley's (role weapon_volley) and its projectile entity's (weapon_projectile_entity, constant_asset)
// fields by their role names, the definition a projectile entity whose literal stores none stands for (ids
// projectile.default_definition), and the frames the predicted projectiles run by (client constants projectiles.*).
type VolleyNames struct {
	Class                                                             string
	LocalPrediction, Sync, Projectile, Lifetime, PerShot, Rate, Burst string
	Landing                                                           string
	// LandingDefinition and LandingScript are the landing spec's (role landing_spec) entity definition and the graph literal
	// it runs on the entity it leaves.
	LandingDefinition, LandingScript                   string
	EntityClass, Definition, LiteralClass, LiteralGUID string
	DefaultDefinition                                  uint64
	// ReportWindow is the frames after a shot in which an owner frame may report it, Unreported those after which a shot no
	// frame reported gets its lease, ReleaseMargin those after the server's projectile ended before the release of the
	// client's copy (ServerMargin for a copy of which nothing of the client's flies ahead), TurnAhead those ahead of the
	// server's tick a turn's or a finish's state is stamped; FinishFlags the two bits a finished state reads.
	ReportWindow, Unreported, ReleaseMargin, ServerMargin, TurnAhead int
	FinishFlags                                                      uint64
	// OwnShare is the share of an explosion's damage its shooter takes when the explosion names no m_selfModifyHealthScalar (the table's
	// combat.own_share_default: CODE).
	OwnShare float64
}

func newVolleyNames(id *ids.Table, r *roles.Table, c *clientconst.Table) VolleyNames {
	f := func(field string) string { return r.Field("weapon_volley", field) }
	return VolleyNames{
		Class: r.Class("weapon_volley"), LocalPrediction: f("local_prediction"), Sync: f("sync"), Projectile: f("projectile_entity"),
		Lifetime: f("lifetime"), PerShot: f("per_shot"), Rate: f("rate"), Burst: f("burst"), Landing: f("landing"),
		LandingDefinition: r.Field("landing_spec", "definition"), LandingScript: r.Field("landing_spec", "script"),
		EntityClass: r.Class("weapon_projectile_entity"), Definition: r.Field("weapon_projectile_entity", "definition"),
		LiteralClass: r.Class("constant_asset"), LiteralGUID: r.Field("constant_asset", "guid"),
		DefaultDefinition: id.Asset("projectile.default_definition"),
		ReportWindow:      c.Ticks("projectiles.report_window"), Unreported: c.Ticks("projectiles.unreported"),
		ReleaseMargin: c.Ticks("projectiles.release_margin"), ServerMargin: c.Ticks("projectiles.server_margin"),
		TurnAhead: c.Ticks("projectiles.turn_ahead"), FinishFlags: c.Word("projectiles.finish_flags"),
		OwnShare: c.Number("combat.own_share_default"),
	}
}

// SpreadNames are the classes and fields of a volley muzzle's spread models (the role table's spread_rings, spread_ring and
// spread_random): the ring model lays a shot's projectiles on rings about the aim, the random model turns each a random angle
// within the shot's spread.
type SpreadNames struct {
	Rings, RingList, RingSpread, RingJitter, RingOffset, RingShare, RingCount string
	Random, RandomShots, RandomMin, RandomMax, RandomAspect, RandomRecovery   string
	RandomOverride                                                            string
}

func newSpreadNames(r *roles.Table) SpreadNames {
	return SpreadNames{
		Rings: r.Class("spread_rings"), RingList: r.Field("spread_rings", "rings"), RingSpread: r.Field("spread_rings", "spread"),
		RingJitter: r.Field("spread_rings", "jitter"), RingOffset: r.Field("spread_rings", "offset"),
		RingShare: r.Field("spread_ring", "share"), RingCount: r.Field("spread_ring", "count"),
		Random: r.Class("spread_random"), RandomShots: r.Field("spread_random", "shots"), RandomMin: r.Field("spread_random", "min"),
		RandomMax: r.Field("spread_random", "max"), RandomAspect: r.Field("spread_random", "aspect"),
		RandomRecovery: r.Field("spread_random", "recovery"), RandomOverride: r.Field("spread_random", "override"),
	}
}

// Spread are the spread models' classes and fields.
func (n *Names) Spread() SpreadNames { return n.spread }

// Volley are the weapon volley's field names, the class default of its projectile entity and the projectiles' frames.
func (n *Names) Volley() VolleyNames { return n.volley }

// EntityVelocity is the asked class that gives an entity's velocity (its mover's, for a body; role entity_velocity).
func (n *Names) EntityVelocity() string { return n.entityVelocity }

// Everyone is "everyone" (STUStatescriptGameMessageTargetBroadcast, role everyone_set), the target of a held message that every listener hears.
func (n *Names) Everyone() string { return n.everyone }

// FindEntity is the class of FindEntityByTags (role find_entity_by_tags).
func (n *Names) FindEntity() string { return n.findEntity }

// WouldStackToTop is the class of role var_would_stack_to_top (WouldStackToTopClass in 1.74).
func (n *Names) WouldStackToTop() string { return n.wouldStackToTop }

// FindEntityFields are its fields of the any-of, all-of and none-of tags.
func (n *Names) FindEntityFields() (anyOf, allOf, noneOf string) {
	return n.findAny, n.findAll, n.findNone
}

// OwnedCount is the class of the count of a controller's entities of a definition (role owned_entity_count).
func (n *Names) OwnedCount() string { return n.ownedCount }

// FilterCandidate is the variable a filter's condition reads the entity under test from (an entry's filter: the sender).
func (n *Names) FilterCandidate() int { return n.candidateVar }

// HeroTag is the target tag every hero body carries (STUTargetTagComponent of the heroes' definitions): the searches of a
// mode's objects (a control point's TrackTargets) look for it.
func (n *Names) HeroTag() uint64 { return n.heroTag }

// AuraBegun is the game message an aura's instance gets with each application.
func (n *Names) AuraBegun() uint64 { return n.auraBegun }

// Detonated is the game message the engine sends a flown projectile's entity when its explosion goes off (message.detonated,
// HYPOTHESIS in the table), after commit 9563c797.
func (n *Names) Detonated() uint64 { return n.detonated }

// CalledOut is the game message the engine sends the entity a player's callout names (message.called_out, 0xC08: STUStatescriptActionCallOutInWorldTarget,
// which has no client class), from the caller's entity: the objectives' graphs take it (0xE8E n163: "<player> wants to attack /
// defend the objective", and the caller's voice criteria). HYPOTHESIS: no graph or asset names it, so the action is its one sender.
func (n *Names) CalledOut() uint64 { return n.calledOut }

// FlightEnded is the game message a flown projectile's entity is told when its flight is over, however it ended (message.flight_ended,
// HYPOTHESIS in the table for what raises it; the data is in the table's evidence).
func (n *Names) FlightEnded() uint64 { return n.flightEnded }

// LeaderScore is the controller variable the Deathmatch ranking graph reads.
func (n *Names) LeaderScore() int { return n.leaderScore }

// HeadBelow is how far under the eye the head of a body without hit volumes starts (combat.head_below, HYPOTHESIS).
func (n *Names) HeadBelow() float64 { return n.headBelow }

// CriticalRegion is the hit-volume region that is a body's head: the region its health component pairs with its critical
// multiplier.
func (n *Names) CriticalRegion() uint64 { return n.critical }

// BotPoseNames are what picks the clip a training bot stands in, whose first frame poses its hit volumes and its guns: its
// presentation graph and that graph's armed flag, the armed and the unarmed pose's clips, and the share of its gun's side
// offset a shot keeps at the point it aims at (bots.gun_kept). After commit 3f81ba07.
type BotPoseNames struct {
	Graph, Armed           int
	ArmedClip, UnarmedClip uint64
	GunKept                float64
}

// BotPoses are the training bots' poses (BotPoseNames).
func (n *Names) BotPoses() BotPoseNames { return n.botPoses }

// SightNames are the points of a target the client's sight test casts to after the rays the search lists: the
// centre hard point and the high one, the shares of the target's height of its low and high points
// and of its side rays' height and width. After
// commit f10286ad.
type SightNames struct {
	Centre, High                          uint64
	Low, HighShare, SideHeight, SideWidth float64
}

// Sight are the sight test's points (SightNames).
func (n *Names) Sight() SightNames { return n.sight }

// SightFilter is the filter asset a TrackTargets state's sight rays cast with when its m_lineOfSightFilter names none (the sight test
// ).
func (n *Names) SightFilter() uint64 { return n.sightFilter }

// ImpactFilterParams are the parameters an impact's filter condition reads the body met and the shooter's body from.
func (n *Names) ImpactFilterParams() (candidate, source int) { return n.hitCandidate, n.hitSource }

// PhasedVar is the entity variable IsPhased: while it is true on a body, its enemies' shots and packages leave it out.
func (n *Names) PhasedVar() int { return n.phasedVar }

// DepletedVar is the owner variable the engine sets on a body a StateUnkillable holds once its health ran out: the client
// derives it, so it is never sent (driver.BodyScript.NotSent).
func (n *Names) DepletedVar() int { return n.depletedVar }

// SpawnLift is how far over a body's feet STUConfigVarGetEntityBasePosition answers the point a new entity is made at when the body's mover is not
// to hand (the constants' natives.spawn_lift, CODE: answers Mover_BodyPosition, the feet plus the stance's
// pogo, 0.5 on every 1.74 hero body; driver.BodyWorld takes the mover's own lift when the command gives it).
func (n *Names) SpawnLift() float64 { return n.spawnLift }

// PushWindow is how long, in seconds, a push stays the credit of a death that follows it.
func (n *Names) PushWindow() float64 { return n.pushWindow }

// Healed is the game message the one healed is told of a heal, and the parameter of its healer.
func (n *Names) Healed() (message uint64, healer int) { return n.healed, n.healerParam }

// MadeEntity is the game message the server tells a maker the entity its volley left with, and the parameter that holds it
// (message.made_entity, param.made_entity: Orisa's 0x0BD7 n18 keeps her barrier for the HUD from it).
func (n *Names) MadeEntity() (message uint64, entity int) { return n.madeEntity, n.madeParam }

// UltCharge is the ultimate charge graph's own message that adds to the charge, and the parameter of its amount (0x0B8B n20
// takes it into v499; n19 adds it times the rule 9532 while no ultimate runs and the charging is on).
func (n *Names) UltCharge() (message uint64, amount int) { return n.ultCharge, n.ultAmount }

// UltSet is the message that sets a body's charge to a share of its cost, and the parameter of the share (0x0B8B n94, n96; D.Va's
// pilot takes it for her mech, 0x0B49 n28).
func (n *Names) UltSet() (message uint64, share int) { return n.ultSet, n.ultShare }

// UltHeld are the variables of the mech charge D.Va's pilot keeps and of the mech's cost (0x026A n147, n148).
func (n *Names) UltHeld() (charge, cost int) { return n.ultHeld, n.ultHeldCost }

// PoolPart is the two fields of an entry of a hit's param.pools: the pool's identifier and what it took (0x0B8B n83).
func (n *Names) PoolPart() (pool, amount int) { return n.partPool, n.partAmount }

// SpawnRoomNames are what the match reads a spawn room by: the room's graph and its team variable (map.spawn_room 0xD62,
// map.spawn_room_team 1777), the mode's message that makes it its team's room while held up (message.spawn_room 0x724), the
// team body script's heal of a body in its room (spawn_room.heal, a ModifyHealth node of spawn_room.heal_graph 0xC8E), and the
// box set around a room whose placeable names no area the data holds (match.room.box_width and box_height, HYPOTHESIS, gap-spawn-room-volumes).
type SpawnRoomNames struct {
	Graph, TeamVar      int
	Message             uint64
	HealGraph, HealNode int
	BoxWidth, BoxHeight float64
}

// SpawnRoom are the spawn room's names.
func (n *Names) SpawnRoom() SpawnRoomNames { return n.spawnRoom }

// ControlPoint is a control point's graph (ids map.control_point 0x0E8E): it reads who stands in its zone from the two zone
// messages (control.zone.0 and .1).
func (n *Names) ControlPoint() int { return n.controlPoint }

// ControlLock is the control point's lock (control.lock 0x27AC): a sync var of the point's entry state n1 (0xE8E), which takes it
// from the mode's state message 0x79E to the point it names (Control's round point, Assault's phase end); unset on a point the
// mode has not named, true while that point is locked.
func (n *Names) ControlLock() int { return n.controlLock }

// ObjectiveNames are the lists an objective keeps of the bodies on it, the ones its own contest reads: a control point's
// living bodies in its zone by team (objective.point_bodies.0 and .1, entity variables of map.control_point 0x0E8E, kept
// while the mode holds the point unlocked) and a cart's attackers and defenders in its reach (objective.payload_attackers and
// _defenders, instance variables of map.payload 0x1225, kept while its phase runs).
type ObjectiveNames struct {
	PointGraph, PayloadGraph int
	PointBodies              [2]int
	PayloadBodies            [2]int
}

// Objective are the objectives' presence lists.
func (n *Names) Objective() ObjectiveNames { return n.objective }

// ControlRound are Control's mode graph's round point variables (0xEC2): its points by round tag (control.round_points 0x27B4)
// and the round's index into them (control.round 0x27A2); the mode's state message 0x79E (n225, n226, n295: target #10164[#10146]) goes to points[index].
func (n *Names) ControlRound() (points, index int) { return n.controlRoundPoints, n.controlRound }

// SpawnNames are what the first phase's spawn points are read by (modescript.SpawnTags): the mode entity's spawn tags by team
// (mode.spawn_tags), the spawn manager's graph (mode.spawn_manager 0xC8F) and its all-of tags (spawn_manager.all_tags), the phase
// end's graph (map.logic.phase_end) and its phase (mode.phase), the mode graph's variable that holds the current phase's end
// (mode.phase_end), and the free-for-all points' tag (tag.free_spawn).
type SpawnNames struct {
	TagsVar, Manager, AllVar, PhaseEnd, Phase, PhaseEndVar int
	FreeTag                                                uint64
	// Candidates are the spawn manager's candidate lists by team (spawn_manager.candidates.0 and .1).
	Candidates []int
}

// Spawn are the spawn points' names.
func (n *Names) Spawn() SpawnNames { return n.spawn }

// RespawnTime is the game message a mode graph tells the bodies their respawn wait by, the parameter of its seconds, and the
// wait of a mode whose graph sends it with no constant (combat.respawn_fallback, HYPOTHESIS, gap-death-view).
func (n *Names) RespawnTime() (message uint64, param int, fallback float64) {
	return n.respawnTime, n.respawnParam, n.respawnElse
}

// BlastFilter is the filter asset an explosion's record takes when the explosion names none.
func (n *Names) BlastFilter() uint64 { return n.blastFilter }

// ShotFilter is the cast filter asset a volley's record takes when the volley's m_rayCastType names none.
func (n *Names) ShotFilter() uint64 { return n.shotFilter }

// EntityScale is what STUConfigVarGetEntityScale answers for an entity the server keeps no scale of (the table's natives.entity_scale).
func (n *Names) EntityScale() float64 { return Float(n.nativeDefaults[n.scaleClass]) }

// nativeDefault is the answer of a native_default class; false for any other class.
func (n *Names) nativeDefault(class string) (Value, bool) {
	v, ok := n.nativeDefaults[class]
	return v, ok
}
