// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"fmt"
	"math"
	"openwatch/internal/game/script/graph"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/rayfilter"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/vec"
)

const (
	// SettleFrames is 0.25 s after the first owner frame, before the first C = 1 frame.
	SettleFrames = 16
	// MaxGap is how many frames a client's script runs at most from its start up to its first command, and, with a record more,
	// how many command frames a client may have the server step at once (match: its commands.Pace.MaxCredit).
	MaxGap = 256
	// PlayerCatchUp is how many missed command frames a Run of a client's script runs at most after its first command
	// (Config.CatchUp unset). A client whose datagrams were lost for a while had every missed frame run, up to MaxGap of the
	// body's graph and again of the controller's, in the tick its next command came. What was due in the frames it skips runs
	// in the first it runs (Run), as for a bot (ServerCatchUp). The match logs a capped gap (Match.noteSkipped). 64 is the
	// mover's fill of a gap (mover.repeat frames with the last command, as many again without its keys), so the graphs step
	// every frame the body moves in.
	PlayerCatchUp = 64
	// ServerCatchUp is how many command frames a late Run of a server-driven script runs at most (Config.CatchUp): a bot's,
	// whose frames no client sends. The server skips the ticks it missed (server.nextTickAfter); a script that ran every missed
	// frame made the next tick later in proportion, the vs-AI death spiral of 2026-10-30 (six bots, ticks of 2 s). What was due
	// in the frames it skips runs in the first it runs (Run), as for a client's long gap.
	ServerCatchUp = 4
	// MaxShots is how many shots stay on the component's list for combat.
	MaxShots = 256
	// MaxReports is how many owner frames stay on the reports list for projectiles.
	MaxReports = 128
)

const (
	volleyClass = "STUStatescriptStateWeaponVolley"
	// ViewDirection is STUConfigVarGetEntityFacingVector {m_entity}: used 148 times as a direction (a dash's m_direction, TrackRay,
	// PhysicsExplosion), so taken to be the entity's view direction (unverified). Without it a dash got null: one way
	// always.
	ViewDirection = "STUConfigVarGetEntityFacingVector"
	// StartPosition is STUConfigVarGetEntityHeadPos {m_entity}: the start of a cast, track or explosion (148 uses): taken to be the
	// eye (unverified).
	StartPosition = "STUConfigVarGetEntityHeadPos"
	// onFireQuestion is STUConfigVarHasHighlightStat {m_entity}: whether the entity's player is on fire, the flag the client reads
	// from the player's component 64 (field 36).
	onFireQuestion = "STUConfigVarHasHighlightStat"
	eyeHeight      = 1.55 // m: the standing eye of a body whose own is not given (Command.Eye)
	bodyRadius     = 0.5  // m: the standing capsule (mover data: stand_radius)
	floorNormal    = 0.7  // a surface whose normal points up more than this is ground, which does not stop a dash
)

// skipKillCamQuestion asks whether the player of m_entity goes without his kill cam: in the death script 0x1CB (n64) and in the
// body graph 0xD6E of a mode's team (n13), beside the custom game's switch 0x2545. True goes to the Wait n67 and the death
// spectating, false to the kill cam. The client's own getter says false (0x93ca10); the server's answer is combat's
// (SkipsKillCam). Null counts as false: unanswered, each death took the kill cam's way, which ends nowhere without a replay.
const skipKillCamQuestion = "STUConfigVarSkipKillCamForPlayer"

// bodyRays are the heights above the feet a MoveTo looks for walls and ceilings at.
var bodyRays = [4]float64{0.3, 0.8, 1.3, 1.8}

// Message is a game message the graphs sent to the partner.
type Message struct {
	ID     uint64
	Params *runtime.Params
	Sender uint32
}

// BodyWorld is what the body's graphs ask outside the body. Config vars the server cannot compute answer what the
// owning client sees in a normal game; the others are null (logged once).
type BodyWorld struct {
	runtime.BaseWorld
	body uint32
	// Throttles is the command being run: (forward, right), -127..127.
	Throttles [2]int
	// View is the command's view direction (nil: not given, answers null).
	View *expr.Vec3
	// Look is the command's yaw and pitch in s16 angle units (nil: not given).
	Look *[2]int
	// Facing is the body's yaw and pitch in s16 angle units, which a turn state or a view lock may hold off the command's
	// (nil: the command's).
	Facing *[2]int
	// Origin is where the body stands (the mover's position), nil: not given.
	Origin *expr.Vec3
	// Drawn is where the owner's client draws the body (nil: Origin): the finder's begin search starts there (FindAim).
	Drawn *expr.Vec3
	// Model is the body's model (graph.Body.Model) and Animations the models' nodes under the sets' clips (package models): where
	// a hard point of the body is under the clip an alias plays (PosedNodeInWorld). nil or 0: none is known.
	Model      uint64
	Animations Animations
	// HardPoint is where a node of an entity's model is in the world in its skeleton's bind pose, as the match places the
	// entities it knows (ModelNodeInWorld); nil: the body's own alone, from Model.
	HardPoint func(entity uint32, node uint64) (expr.Vec3, bool)
	// HardPointForward is the way such a node's +z axis points in the world (STUConfigVarGetEntityHardPointZAxis); nil: the body's own alone.
	HardPointForward func(entity uint32, node uint64) (expr.Vec3, bool)
	// Velocity and SpeedScale are the mover's velocity and speed scale after the command (nil: not given).
	Velocity   *expr.Vec3
	SpeedScale *float64
	// KnockScale is the mover's knockback scale (STUConfigVarGetEntityKnockbackScalar; nil: not given).
	KnockScale *float64
	// Movement is the body's movement state after the command (nil: not given).
	Movement *nodes.Movement
	// Tracked is the body's movement state TrackMovement reads: the step before the command's (Command.Tracked); nil:
	// Movement.
	Tracked *nodes.Movement
	// MoverMoves says the match's mover moves the body for the mover-controller states (a timed move, mover/timedmove.go):
	// their nodes do not move it themselves.
	MoverMoves bool
	// Drive drives the body by held keys and turns it to face an entity for the graphs (nodes.BodyDriver: the tutorial's guide
	// under AutoInput); nil: the world takes no drive.
	Drive nodes.BodyDriver
	// FindTagged looks an entity up by its tags for the entity of a tag (runtime.TagFinder); nil: the world cannot look.
	FindTagged func(anyOf, allOf, noneOf []uint64) (uint32, bool)
	// PlaceOf is where the match places a map entity (a marker, an object) for the place of an entity (STUConfigVarGetEntityPosition); nil: none.
	PlaceOf func(entity uint32) ([3]float64, bool)
	// RotationOf is the rotation (x, y, z, w) the match gives a map entity (a map object, a point of the mode, a static object)
	// for the yaw of an entity (STUConfigVarGetEntityYaw, 0xcf3510); nil: none.
	RotationOf func(entity uint32) ([4]float64, bool)
	// Controller is the player's entity that controls the body (0: not given).
	Controller uint32
	// AIValues is the body's AI difficulty profile when its controller is an AI with one (a mission unit: its parent
	// definition's STUAIDifficultyProfile at the difficulty, archives.Profile): the values by identifier (01C) that
	// STUConfigVarGetAITuningValue reads, and STUConfigVarIsEntityAIBot (the AI bot test) answers true. Nil: a player's body, not an AI.
	AIValues map[uint64]float64
	// Played: a person plays the unit the AIValues are of. Its damage reads them; to every other question the body is no AI's.
	Played bool
	// CommandButtons are the command's buttons (the body's input this tick); an AI body's fire request (STUConfigVarIsEntityPlayerControlled) is its fire
	// button (bit 0x01).
	CommandButtons int
	// Safe reports whether a point is safe ground (STUConfigVarIsPositionOnMainPathIsland: no damage area of the map kills there; nil: not answered).
	Safe func(point [3]float64) bool
	// Difficulty is a PvE mission's difficulty, 1 (Normal) to 4 (Legendary), which difficultyPick answers by; 0: none.
	Difficulty int
	// Controllers gives an entity's controller (component 43) where that is not what the class reads by itself: 0 for an entity
	// nobody controls, as its player possesses another; known false (nil: always): the class reads the entity.
	Controllers func(entity uint32) (controller uint32, known bool)
	// Definitions says which entity definition an entity was made from (a hero body's, a made entity's).
	Definitions func(entity uint32) (definition uint64, known bool)
	// HeroNames gives a hero record's m_externalName text (graph.Body.Name of the body it names), false for none: the
	// name the client builds for an AI's controller and a player without a component 29 name (EntityName).
	HeroNames func(hero uint64) (string, bool)
	// Components are the component classes of the definition an entity was made from (a hero body's, a training bot's, a made
	// entity's), as the data holds it; known false for an entity the match does not know or a definition the data lacks.
	Components func(entity uint32) (classes []string, known bool)
	// Owned says how many entities of a definition an entity has (STUConfigVarGetNumPets, stock 0xccf2d0): the made entities of the
	// definition it made or masters, or its controlled body made or masters; known false for an entity the match does not know
	// (nil: the class is left to Native).
	Owned func(entity uint32, definition uint64) (count int, known bool)
	// Pets are the entities whose pet master is an entity (nodes.PetLister, STUStatescriptActionGetAllPets): the ones Owned counts,
	// of every definition; known false for an entity the match does not know (nil: none are known).
	Pets func(master uint32) (pets []uint32, known bool)
	// TeamSlots is the places the game's team list gives a team (the lobby's team list, +0x61; modescript.Facts.TeamSlots):
	// the team-slots class STUConfigVarGetGameModeTeamSize reads it. nil: no team list is known, and the class is left to Native.
	TeamSlots func(team int) (slots int, known bool)
	// ParticipantAt is the participant entity (component 74) of a team whose slot is the given one (expr.ParticipantAtClass,
	// STUConfigVarGetPlayerAtSlot); known false where the match keeps no participants. nil: the class is left to Native.
	ParticipantAt func(team, slot int) (entity uint32, known bool)
	// CameraBookmark is the static camera of an index (expr.CameraBookmarkClass): where it stands, the direction it looks
	// in and its field of view; false for an index without one. nil: the class is left to Native.
	CameraBookmark func(index int) (position, facing [3]float64, fov float64, ok bool)
	// SpectateOptions are the flags of an entity's spectator component (84, +0x68: expr.SpectateOptionsClass); known false for
	// an entity the world keeps none of. nil: every flag is clear.
	SpectateOptions func(entity uint32) (flags uint64, known bool)
	// MoverPlace puts an entity's mover at a position (nodes.MoverPlacer: STUStatescriptStateSetMoverPosition, a MovementMod's
	// place operation) and reports whether it did. nil: no mover is placed, the client's own move stands (a body's).
	MoverPlace func(entity uint32, at [3]float64) bool
	// Flights is the points of a flight from start to goal (nodes.FlightPather: STUStatescriptActionGetFlightPathToPosition,
	// a class only the game server had); false for none. nil: none.
	Flights func(start, goal [3]float64) ([][3]float64, bool)
	// OwnView puts the view of the spectator whose camera the entity is on that camera, the free cam (nodes.SelfSpectator:
	// STUStatescriptActionSpectateSelf), and reports whether the entity is one. nil: no spectator.
	OwnView func(entity uint32) bool
	// KilledBy is an entity's health component field 50 (expr.KilledByClass): the entity credited with its death, whether it
	// is dead, and known false when it has no health component; nil: no value.
	KilledBy func(entity uint32) (killer uint32, dead, known bool)
	// Buttons says whether another entity holds a button (expr.ButtonClass); nil: known of none.
	Buttons func(entity uint32, button int) (held, known bool)
	// Viewed is the body whose view the owner's client has while a possession state gave it another's (component 44 slot 1),
	// for GetLocalPlayerPossessedView; nil: none.
	Viewed func() (body uint32, held bool)
	// Possessions takes what the possession states give and take back; nil: they do nothing.
	Possessions nodes.Possession
	// DummyBots makes and takes away the match's dummy bots for a Create / Destroy Dummy Bot of the graphs (nodes.DummyBotWorld): the
	// bots are the game's, whatever entity's graph asks (the stock client has no impl of either action; the Practice Range computer's
	// re-pick runs them in its section-12 child on the player's body, 0x265F n8/n5). nil: none is made, and both actions only go on.
	DummyBots nodes.DummyBotWorld
	// PlayerBodies are the players' bodies (STUConfigVarGameParticipantsBodyList, stock 0xce2e40 walks the player-info components 0x4A): with hero each
	// player's hero (component 44 slot 2), else the body each controls (slot 0); nil: the class answers null, as before.
	PlayerBodies func(hero bool) []uint32
	// TagIndex is the match's directory of target tags a tag spec read in the body's graphs goes through (runtime.TagDirectoryWorld:
	// STUConfigVarFindEntities as a value, 0C7A n10/n160/n162/n300/n309; the client's tag spec value 0xcde880 asks the world's tag index
	// in any graph); nil: a tag spec reads null, as before nl6. The body's entity collections stay plain (no Directory).
	TagIndex runtime.Directory
	// MoveParent is the entity an entity's mover has made its parent (STUConfigVarGetSurfaceEntity, stock 0xcd5950); known false for an entity
	// whose mover the match does not run (nil: none is known).
	MoveParent func(entity uint32) (parent uint32, known bool)
	// Has reports whether the body's own client has an entity with the health component the server sends it (combat's viewer
	// test); nil: none beyond what it holds (OwnerHolds).
	Has func(entity uint32) bool
	// Settings is the entity of the mode's settings, to which the graphs send messages (STUConfigVarGetMasterEntity): the mode entity
	// when the match runs the mode's graph; 0: null.
	Settings uint32
	// settingsBox and modeBox are Native's answers for Settings and Mode, boxed once while those stay the same
	settingsBox, modeBox expr.Value
	// SavedSettings are the player's saved settings by key (BodyScript.settings): STUConfigVarGetLocalPPlayerSetting reads them.
	SavedSettings map[uint32]uint64
	// Listeners are the entities that run a script in the match (the mode entity, the bodies, the bots'), ascending: the
	// server's answer to "everyone" (STUStatescriptGameMessageTargetBroadcast, role everyone_set) and so to the notice targets (STUConfigVarSeenByEntitiesList) built on it
	// (nil: the class answers null, as before).
	Listeners func() []uint32
	// HiddenFrom says whether entity a is hidden from entity b by a's Set Invisible states (STUConfigVarIsEntityInvisible); known false for an
	// entity the match knows holds none (nil: the class answers null, as before).
	HiddenFrom func(a, b uint32) (hidden, known bool)
	// Moves takes the dashes and rewinds the graphs ask of the body (nil: none is taken).
	Moves func(KitMove)
	// Restore raises an entity's pools to a rewind's (nodes.HealthKeeper; nil: none is raised).
	Restore func(entity uint32, to [3]float64) bool
	// Pushes takes the velocity entries the graphs push the body with; they name no frame, the taker sets it (nil: none taken).
	Pushes func([]mover.VelocityEntry)
	// Concealed hides the body from the entities that are not on the team while the state (key) is on, and answers whether it can;
	// nil: the states have no effect.
	Concealed func(team int, key *runtime.State, on bool) bool
	// Eye is how far over the feet the body's eyes are now (0: eyeHeight): the start of its casts and tracks.
	Eye float64
	// Collision is the map's collision, nil: not loaded.
	Collision Collision
	// Nav is the map's navigation, nil: none (a grapple that wants a ledge then finds none: LedgeAim).
	Nav *nav.Grid
	// Filters are the install's cast filter assets, which give a cast the category it meets the map in (castCategory); nil:
	// none, every cast in the collision's own.
	Filters *rayfilter.Table
	// Frames is where an entity the match poses stands and how it is turned now (a map object with shapes, where the client has it),
	// false for one it does not pose (nil: none is known; trace.go).
	Frames func(entity uint32) (expr.Frame, bool)
	// CarrierFrames is Frames for the entity a placement aim found its floor on: false for one whose floor goes out as a world
	// point (nil: Frames).
	CarrierFrames func(entity uint32) (expr.Frame, bool)
	// Objects reports whether an entity is one of the map's objects that stand now (a platform, a door, the cart); nil: none is.
	Objects func(entity uint32) bool
	// Slide moves the body's physics capsule by a displacement through the map and returns the new feet (nil: the
	// rays of MoveToward stop it).
	Slide func(displacement [3]float64) ([3]float64, bool)
	// Capsule is the mover's offset of a MoveTo's point off a surface of a normal (mover.CapsuleOffset) and CastCapsule its cast
	// of the body's capsule from one point toward another (mover.CastCapsule); HeldStatus the status of the mover's held flight
	// a key names (mover.PullStatus) and HeldLeft how many ticks on it arrives (mover.PullFramesLeft). nil: not given (held.go).
	Capsule     func(normal [3]float64) [3]float64
	CastCapsule func(from, to [3]float64) ([3]float64, bool)
	HeldStatus  func(key [3]int) int
	HeldLeft    func(key [3]int) (int, bool)
	// RopeStatusOf is the status of the rope block of the mover's rope a key names (mover.RopeStatus); nil: not given.
	RopeStatusOf func(key [3]int) int
	// FallLeft is how many ticks on, at most most, the body's fall lands (mover.FallFramesLeft); nil: not given (landing.go). It may
	// answer as mover.FallFramesIn(within, sure) does instead, for a caller to whom a landing after within is none and every landing
	// at sure or sooner one answer, and none without looking where matters (asked only then) says no landing changes the answer.
	FallLeft func(most, within, sure int, matters func() bool) (int, bool)
	// EyeOffset gives the body's mover the offset of its eye height a statescript state sets (mover.SetEyeOffset); nil: not
	// given (mover_params.go).
	EyeOffset func(offset float64)
	// InputPush hangs the Push states' push on the body's mover (mover.SetInputPush; nodes.InputPushWorld); nil: not given.
	InputPush func(push mover.InputPush)
	// WallAhead runs a wall test's trial move of the body's mover (mover.WallProgress); nil: not given (walltest.go).
	WallAhead func(trial mover.WallTrial) (float64, bool)
	// flight is the held flight a MoveTo has given the mover (nodes.FlightHolder), flightKey its state's activation; nil: none.
	flight    *nodes.HeldFlight
	flightKey [3]int
	// Moved says a MoveTo, a TeleportTo or an Attach (while it holds and when it ends) changed Origin and the mover has not taken
	// that yet (TakeMove).
	Moved bool
	// Unpredicted says a node the owner's client does not run moved the body since the script last took it (a TeleportTo:
	// BodyScript.ServerMoves).
	Unpredicted bool
	// Placed is where a state the owner's client runs itself put the body (a timed teleport's place, nodes.OwnPlacer), for the
	// mover to take before the next command's step (TakePlaced); nil: none.
	Placed *expr.Vec3
	// UnpredictedEnd says the server ended a state of the body that the owner's client does not end itself (a stopwatch without
	// m_predictFinish: nodes.UnpredictedEnder) since the script last took it (BodyScript.EndInFlight).
	UnpredictedEnd bool
	// UnpredictedEndGraph and UnpredictedEndNode are the graph index and node of the last such end (the "[endinflight]" lines).
	UnpredictedEndGraph, UnpredictedEndNode int
	// UnpredictedEndQueued is the component time (ms) the last such end's finish was queued at: the chunks from then on carry it.
	UnpredictedEndQueued int
	// applied are the owner's client's acknowledgements of the body's chunks, oldest first (AppliedAt).
	applied []appliedChunk
	// Undecided names the evaluations of the body that read an apply frame the owner's client may have taken a frame later,
	// since the script last took them (CorrectUndecided); the owner then gets the body's state (BodyScript.ServerMoves).
	Undecided []nodes.UndecidedCause
	// Carried counts the Attach states that hold the body on another entity (nodes.Carrier); it takes no pushes while there is one.
	Carried int
	// MarkerPlace is where a placed marker of the map stands (query.Markers), for a TeleportTo to it; nil: no markers.
	MarkerPlace func(entity uint32) (expr.Vec3, bool)
	// ServerMoves turns on the moves that no client makes (nodes.Placer): on for every body of a match
	// (wireKitMoves), off where a client's prediction is played again (answer keys).
	ServerMoves bool
	// Partner is the body's owner: the entity for the messages the body sends to its owner. They wait in the
	// outbox for the match to deliver. Other entities' messages are not delivered (the base world logs them once).
	Partner    uint32
	HasPartner bool
	outbox     []Message
	// Made are the entities the graphs' creating nodes make (package entities); nil: none are made.
	Made Made
	// Destroy is told of an entity the graphs destroy (a summoned training bot's own graphs take it away; from main); nil: none.
	Destroy func(owner, entity uint32)
	// Deliver takes the game messages to an entity that has no route (a health pack's pad); it reports whether it did.
	Deliver func(target uint32, message uint64, params *runtime.Params, sender uint32) bool
	// Hold puts a message up on another entity's script (on) or takes it down, and answers whether the match runs one for that
	// entity; nil: it runs none, and the message is sent once.
	Hold func(target uint32, d runtime.Delivery, on bool) bool
	// Refresh gives a message Hold put up on an entity's script new parameters (runtime.Refresher); nil: the script keeps the
	// parameters it was raised with.
	Refresh func(target uint32, d runtime.Delivery)
	// Pickup is the entity of the pickup of a kind that a body standing at a position touches, for the pickup finder
	// (STUStatescriptStateTrackRegisteredItems) of this script's body or of its partner; false for none (nil: none is touched). The position is the
	// script's own (Origin), so a partner or a pet that has a script of its own is found where it stands.
	Pickup func(kind int, at [3]float64) (uint32, bool)
	// Known are the other entities that exist (the ones the body's graphs made or were told of).
	Known map[uint32]bool
	// Withheld are the (graph, state) the client does not get.
	Withheld map[[2]int]bool
	// Pools are the body's health component's, HasPools says it has one; without it the pool questions have no answer. The
	// HealthPool states make it as they begin and end (held), until combat tells its own (told: BodyScript.SetPools).
	Pools    Pools
	HasPools bool
	held     heldPools
	told     bool
	// Fire is the On Fire of the player the body belongs to, which the graphs ask about (nil: not known, null).
	Fire *onfire.Tracker
	// SkipsKillCam says whether the player of an entity goes without the kill cam, from combat's record of the death; nil: null.
	SkipsKillCam func(entity uint32) bool
	// KillCamReplay is the replay id of the kill cam the match sent for an entity's death (nodes.ReplayWorld: the death
	// script's make replay writes it into 0x55E); false (nil: none) leaves the variable as it is.
	KillCamReplay func(entity uint32, seconds float64) (int32, bool)
	// Scored puts a graph's scored event's points on the On Fire of the player an entity is (nodes.FireScorer); nil: none.
	Scored func(target uint32, event uint64, points float64)
	// Launches is the statescript component the match runs for an entity, the body's own among them, where the graphs'
	// PlayScript launches go; nil: none is run and the action only follows its plug.
	Launches func(entity uint32) *runtime.Component
	// Auras is the same for the auras the graphs' ApplyAura states put on entities; nil: none is put.
	Auras func(entity uint32) *runtime.Component
	// Volume is the boxes of the map area a placed entity names, for STUConfigVarIsPointInArea (Inside); nil: no volumes (false).
	Volume func(entity uint32) []graph.Box
	// Areas says whether an entity is in an area (nodes.AreaWorld); nil: not known.
	Areas func(entity, area uint32) (in, known bool)
	// Blasts and PropShots are the physics world's side of the PhysicsExplosion and physics shot states (nodes.Exploder,
	// nodes.PropShooter): the map's breakable props they reach; nil: not taken.
	Blasts    func(nodes.Explosion)
	PropShots func(nodes.PropShot)
	// Strikes takes what a target search's health change does to the props in its volume (nodes.PropStriker); nil: not taken.
	Strikes func(s *runtime.State, damage float64, level int, due func(placeable int) bool)
	// Wave is where a ticked Shockwave runs (nodes.WaveFramer); nil: its band is not sent.
	Wave func(s *runtime.State) (nodes.WaveFrame, bool)
	// Search is the target search of the graphs' TrackTargets states; nil: none is run.
	Search func(s *runtime.State) []uint32
	// FilteredRay is the first entity a TrackRay's own filter takes along its ray (nodes.FilteredRayWorld); nil: none.
	FilteredRay func(s *runtime.State, q nodes.RayQuery, limit float64) (uint32, float64, bool)
	// Broadcasts gives a game message the graphs broadcast (STUStatescriptActionBroadcastGameMessage) to the match's map objects and the mode: Capture the
	// Flag's pickup aura 0xCF2, on the hero who touched a flag, tells the flags 0x6C3 (n1); nil: a broadcast goes nowhere. After
	// LeSqueed's vm-casc-parser commit ecebf592 (driver/engine.go EngineHooks.Broadcast).
	Broadcasts func(message uint64, params *runtime.Params, sender uint32)
	// TeleportOther puts another entity of the match at a place (a TeleportTo whose m_target is not the body: the charge's
	// release puts the caught enemy in front of the charger, 0x7D n108); false when the match does not move that entity.
	TeleportOther func(entity uint32, to expr.Vec3) bool
	// Distances measures a target search's targets (nodes.TargetMeasurer); nil: no distances are written.
	Distances func(s *runtime.State, targets []uint32) []float64
	// Modify gives a ModifyHealth state's package to an entity (the match's combat); nil: the states give nothing.
	Modify func(s *runtime.State, modify data.Object, target uint32, scale float64)
	// PoolBegin and PoolEnd are combat's side of the HealthPool states: the body holds the pool from the one to the other. nil:
	// combat is not told, and the states are plain.
	PoolBegin func(s *runtime.State, p nodes.Pool)
	PoolEnd   func(s *runtime.State)
	// PoolLeft is what a HealthPool state's pool holds now, and its handle (nodes.PoolReader); nil: not known.
	PoolLeft func(s *runtime.State) (now float64, handle uint64, ok bool)
	// Invincible and Unkillable have combat hold an entity so while a StateInvincible or a StateUnkillable (key) is on; nil:
	// nobody is held.
	Invincible func(entity uint32, key *runtime.State, on bool)
	Unkillable func(entity uint32, key *runtime.State, on bool)
	// HeroFilter keeps the hero select's "Filter categories" states that are on for an entity (nodes.HeroFilterWorld; nil f:
	// the state is off); nil: the states filter nothing.
	HeroFilter func(entity uint32, key *runtime.State, f *heroselect.Filter)
	// Pushed keeps who pushed whom (nodes.PushWorld), Linked the effect links (nodes.EffectLinkWorld): the match's combat; nil:
	// neither is kept.
	Pushed func(p nodes.PushRecord)
	Linked func(link nodes.EffectLink, on bool)
	// Stat adds to a stat of the player an entity is (the graphs' TrackStat, nodes.StatTracker); false: it is no player's. nil:
	// none are kept.
	Stat func(entity uint32, stat uint64, amount float64, secondary bool) bool
	// StatEvent counts a stat event the graphs raise for the player an entity is (nodes.StatEventAdder: Capture the Flag's body
	// script 0x0DAA's objective kill and time, a point's and a payload's time on them); false: it is no player's. nil: none
	// is counted.
	StatEvent func(entity uint32, event int, amount float64) bool
	// TeamIndex gives an entity a team index a graph names (nodes.TeamIndexWorld); false: not an entity whose team the match
	// takes from a graph. nil: none is given.
	TeamIndex func(entity uint32, team int) bool
	// Orders takes the engine orders of the server-only actions (nodes.OrderWorld); nil: none is taken.
	Orders func(o nodes.Order)
	// Criterion keeps a Statescript identifier held for an entity while a state holds it (nodes.CriterionHolder: the voice
	// lines' criteria); nil: none is kept.
	Criterion func(entity uint32, identifier uint64, key *runtime.State, on bool)
	// WriteVar writes a variable of an entity other than the script's own (nodes.EntityVarWriter: the controller's count of the
	// mode entity's 0x5760); false: not an entity the match writes. nil: none is written.
	WriteVar func(entity uint32, id int, value expr.Value) bool
	// AI is the AI of a bot's controller (AIHooks; the zero value: none).
	AI AIHooks
	// Aspects are the movement aspects the script's graphs hold (nodes.AspectWorld): what its entity's way may drop and jump up by.
	Aspects Aspects
	// BodyPools are the health pools of another body in the match (a player's or a hero bot's, its component 51, dead or
	// alive): the client's pool evaluators look any entity up in the world and read its component (0xd1ac30: entity found ->
	// its component's list slots). Mercy's Resurrect target filter (0xCA n90, condition health(candidate) == 0) asks it of
	// a dead ally. false: not a body the match holds pools for. nil: none is known.
	BodyPools func(entity uint32) (Pools, bool)
	// Others is the statescript component the match runs for another entity, whose variables the graphs read (an aura's
	// source's: a song aura reads its singer's choice of song); nil: none is known.
	Others func(entity uint32) *runtime.Component
	// Extra is what the world knows of another entity's variable that its component (Others) does not hold: the mode's graph
	// variables, a map object's public ones, a player's controller's (a body reads its controller's: DB742151(self).id(20769),
	// 0xC8E n133); called last, for a variable no component of the entity answered.
	Extra func(entity uint32, id int) expr.Value
	// Belongs is the body an entity belongs to (STUConfigVarGetHeroResponsible): a made entity's master's; nil: every entity its own.
	Belongs func(entity uint32) uint32
	// Filter is the body's filter word on the clients (component 26); 0: not known. The entity filters the graphs put on
	// their own body read this word (Entities.Passes).
	Filter uint64
	// Team is the body's team bits (0x800000 team 0, 0x1000000 team 1), which its aim finder casts as where Filter is
	// withheld (the communication off: as its mover still queries as its team); 0: Filter's.
	Team uint64
	// FilterFacts are an entity's filter word as the body's client has it and its target tags, for the entity filters:
	// another entity's word, and any entity's tags (the body's own among them); false for an entity not known, and nil:
	// none is known (those filters answer false, as before).
	FilterFacts func(entity uint32) (EntityFacts, bool)
	// HealthScale is the health scale of an entity's rules, a pet's its master's (STUConfigVarGetRulesetHealthScalar); false for none known.
	HealthScale func(entity uint32) (expr.Value, bool)
	// FilterKnown is FilterFacts' second answer alone, made without the facts: whether an entity is valid is asked of the bodies
	// many times a tick. Nil: FilterFacts.
	FilterKnown func(entity uint32) bool
	// FilterTags is FilterFacts' Tags and second answer alone, made without the facts (nil: FilterFacts).
	FilterTags func(entity uint32) ([]uint64, bool)
	// PawnFacts are FilterFacts' Player and Pawn alone, for an entity it answers without building every fact (pawnOf asks an
	// entity's pawn many times a tick); answered false: ask FilterFacts. Nil: FilterFacts.
	PawnFacts func(entity uint32) (player bool, pawn uint32, known, answered bool)
	pawnValue expr.Value // last pawn id already boxed for the evaluator
	// Teams is the team of an entity FilterFacts does not know but the match holds (a map object of any kind: the team bits
	// of the word its client has), for the team evaluator (Entities.Team); nil or false: not known.
	Teams func(entity uint32) (team int, known bool)
	// ObjectTags are the target tags of a map object the match runs (its placement's, its definition's and those graphs gave
	// it), for the grapple's attach test where FilterFacts does not know the object (PassesAttachFilter); nil: none known.
	ObjectTags func(entity uint32) (map[uint64]bool, bool)
	// Tags keeps the target tags the graphs give an entity while their ApplyTargetTags states are on (STUStatescriptStateApplyTargetTags, and the
	// add and remove actions), which the match's FilterFacts then tell every script; nil: the tags given are not kept.
	Tags runtime.Tagger
	// Comms answers the config vars of the communication wheel's graphs; nil: none.
	Comms Answerer
	// Select answers for the graphs of a player's hero select controller; nil: none.
	Select Answerer
	// HeroOf is the hero a player's entity or body plays (STUConfigVarGetEntityHero, stock 0xcdf220: the id at +0xd0 of its component 75),
	// 0 before the first pick; false for an entity that is not a player's (left to the other answers); nil: none.
	HeroOf func(entity uint32) (uint64, bool)
	// Speech takes the graphs' asks for voice lines and answers the line's length in seconds and whether one was said
	// (nodes.TimedSpeaker); nil: none is taken.
	Speech func(nodes.Speech) (float64, bool)
	// Chat puts an AI's chat line before the players (nodes.Chatter); nil: none is said.
	Chat func(nodes.ChatLine)
	// Friendly lets a body's mover stop resolving its collisions with its team's bodies and resolve them again
	// (nodes.FriendlyResolver); nil: they stay resolved.
	Friendly func(body uint32, on bool)
	// Spawn makes a player's body for a StateHero and Respawn puts a dead one back for the Respawn node (nodes.EngineSpawner);
	// nil: the match does neither.
	Spawn   func(nodes.HeroRequest)
	Respawn func(nodes.RespawnRequest)
	// Drop takes the controller's pawn away at its StateHero's end (nodes.PawnDropper; nil: the pawn stays).
	Drop func(controller uint32)
	// AFK handles the AFK and BootPlayer nodes for a player's script (nodes.AFKWorld; nil: ignored).
	AFK nodes.AFKWorld
	// factors are the scales and factor tables the graphs' states hold (held_factors.go).
	factors heldFactors
}

// Answerer answers config vars the world knows; false for a class it does not answer.
type Answerer interface {
	Native(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool)
}

var (
	_ nodes.Launcher         = (*BodyWorld)(nil)
	_ nodes.AuraWorld        = (*BodyWorld)(nil)
	_ nodes.TargetSearcher   = (*BodyWorld)(nil)
	_ nodes.PackageModifier  = (*BodyWorld)(nil)
	_ nodes.InvincibleWorld  = (*BodyWorld)(nil)
	_ nodes.ConcealWorld     = (*BodyWorld)(nil)
	_ nodes.UnkillableWorld  = (*BodyWorld)(nil)
	_ nodes.HeroFilterWorld  = (*BodyWorld)(nil)
	_ nodes.PoolWorld        = (*BodyWorld)(nil)
	_ nodes.StatTracker      = (*BodyWorld)(nil)
	_ nodes.StatEventAdder   = (*BodyWorld)(nil)
	_ nodes.TeamIndexWorld   = (*BodyWorld)(nil)
	_ nodes.OrderWorld       = (*BodyWorld)(nil)
	_ nodes.CriterionHolder  = (*BodyWorld)(nil)
	_ nodes.EntityVarWriter  = (*BodyWorld)(nil)
	_ nodes.Speaker          = (*BodyWorld)(nil)
	_ nodes.TimedSpeaker     = (*BodyWorld)(nil)
	_ nodes.Chatter          = (*BodyWorld)(nil)
	_ nodes.FriendlyResolver = (*BodyWorld)(nil)
	_ nodes.Aimer            = (*BodyWorld)(nil)
	_ nodes.FireScorer       = (*BodyWorld)(nil)
	_ nodes.EngineSpawner    = (*BodyWorld)(nil)
	_ nodes.PawnDropper      = (*BodyWorld)(nil)
	_ nodes.Exploder         = (*BodyWorld)(nil)
	_ nodes.PropShooter      = (*BodyWorld)(nil)
	_ nodes.PropStriker      = (*BodyWorld)(nil)
	_ nodes.Broadcaster      = (*BodyWorld)(nil)
	_ nodes.AFKWorld         = (*BodyWorld)(nil)
)

// BootPlayer implements nodes.AFKWorld.
func (w *BodyWorld) BootPlayer(player uint32, reason int) {
	if w.AFK != nil {
		w.AFK.BootPlayer(player, reason)
	}
}

// ResetAFKTimer implements nodes.AFKWorld.
func (w *BodyWorld) ResetAFKTimer(player uint32) {
	if w.AFK != nil {
		w.AFK.ResetAFKTimer(player)
	}
}

// AFKWarn implements nodes.AFKWorld.
func (w *BodyWorld) AFKWarn(player uint32, active bool, countdownSeconds float64) {
	if w.AFK != nil {
		w.AFK.AFKWarn(player, active, countdownSeconds)
	}
}

// PauseAFK implements nodes.AFKWorld.
func (w *BodyWorld) PauseAFK(player uint32, key *runtime.State, paused bool) {
	if w.AFK != nil {
		w.AFK.PauseAFK(player, key, paused)
	}
}

// SetAFKSettings implements nodes.AFKWorld.
func (w *BodyWorld) SetAFKSettings(key *runtime.State, settings nodes.AFKSettings, on bool) {
	if w.AFK != nil {
		w.AFK.SetAFKSettings(key, settings, on)
	}
}

// Broadcast implements nodes.Broadcaster through Broadcasts.
func (w *BodyWorld) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	if w.Broadcasts != nil {
		w.Broadcasts(message, params, sender)
	}
}

// Explode implements nodes.Exploder.
func (w *BodyWorld) Explode(e nodes.Explosion) bool {
	if w.Blasts == nil {
		return false
	}
	w.Blasts(e)
	return true
}

// StrikeProps implements nodes.PropStriker.
func (w *BodyWorld) StrikeProps(s *runtime.State, damage float64, level int, due func(int) bool) bool {
	if w.Strikes == nil {
		return false
	}
	w.Strikes(s, damage, level, due)
	return true
}

// ShootProps implements nodes.PropShooter.
func (w *BodyWorld) ShootProps(s nodes.PropShot) bool {
	if w.PropShots == nil {
		return false
	}
	w.PropShots(s)
	return true
}

// SpawnHero implements nodes.EngineSpawner through Spawn.
func (w *BodyWorld) SpawnHero(r nodes.HeroRequest) {
	if w.Spawn != nil {
		w.Spawn(r)
	}
}

// DropPawn implements nodes.PawnDropper.
func (w *BodyWorld) DropPawn(controller uint32) {
	if w.Drop != nil {
		w.Drop(controller)
	}
}

// RespawnPawns implements nodes.EngineSpawner through Respawn.
func (w *BodyWorld) RespawnPawns(r nodes.RespawnRequest) {
	if w.Respawn != nil {
		w.Respawn(r)
	}
}

// Speak implements nodes.Speaker.
func (w *BodyWorld) Speak(s nodes.Speech) { w.SpeakFor(s) }

// SpeakFor implements nodes.TimedSpeaker (Speech); none said without it.
func (w *BodyWorld) SpeakFor(s nodes.Speech) (float64, bool) {
	if w.Speech == nil {
		return 0, false
	}
	return w.Speech(s)
}

// ResolveFriendly implements nodes.FriendlyResolver.
func (w *BodyWorld) ResolveFriendly(body uint32, on bool) {
	if w.Friendly != nil {
		w.Friendly(body, on)
	}
}

// SayChat implements nodes.Chatter.
func (w *BodyWorld) SayChat(line nodes.ChatLine) {
	if w.Chat != nil {
		w.Chat(line)
	}
}

// ScoreFire implements nodes.FireScorer.
func (w *BodyWorld) ScoreFire(target uint32, event uint64, points float64) {
	if w.Scored != nil {
		w.Scored(target, event, points)
	}
}

// Aim implements nodes.Aimer: the body's eyes and its view, as the casts start from them.
func (w *BodyWorld) Aim(entity uint32) (expr.Vec3, expr.Vec3, bool) {
	if entity != w.body || w.Origin == nil || w.View == nil {
		return expr.Vec3{}, expr.Vec3{}, false
	}
	eye := w.Eye
	if eye <= 0 {
		eye = eyeHeight
	}
	return expr.Vec3{X: w.Origin.X, Y: expr.F32(w.Origin.Y + eye), Z: w.Origin.Z}, *w.View, true
}

// LaunchOn implements nodes.Launcher.
func (w *BodyWorld) LaunchOn(entity uint32) *runtime.Component {
	if w.Launches == nil {
		return nil
	}
	return w.Launches(entity)
}

// AuraOn implements nodes.AuraWorld.
func (w *BodyWorld) AuraOn(entity uint32) *runtime.Component {
	if w.Auras == nil {
		return nil
	}
	return w.Auras(entity)
}

// InArea implements nodes.AreaWorld through Areas.
func (w *BodyWorld) InArea(entity, area uint32) (in, known bool) {
	if w.Areas == nil {
		return false, false
	}
	return w.Areas(entity, area)
}

// SearchTargets implements nodes.TargetSearcher.
func (w *BodyWorld) SearchTargets(s *runtime.State) ([]uint32, bool) {
	if w.Search == nil {
		return nil, false
	}
	return w.Search(s), true
}

// WaveFrame implements nodes.WaveFramer.
func (w *BodyWorld) WaveFrame(s *runtime.State) (nodes.WaveFrame, bool) {
	if w.Wave == nil {
		return nodes.WaveFrame{}, false
	}
	return w.Wave(s)
}

// RayEntities implements nodes.FilteredRayWorld.
func (w *BodyWorld) RayEntities(s *runtime.State, q nodes.RayQuery, limit float64) (uint32, float64, bool) {
	if w.FilteredRay == nil {
		return 0, 0, false
	}
	return w.FilteredRay(s, q, limit)
}

// MeasureTargets implements nodes.TargetMeasurer through Distances.
func (w *BodyWorld) MeasureTargets(s *runtime.State, targets []uint32) []float64 {
	if w.Distances == nil {
		return nil
	}
	return w.Distances(s, targets)
}

// ModifyPackage implements nodes.PackageModifier.
func (w *BodyWorld) ModifyPackage(s *runtime.State, modify data.Object, target uint32, scale float64) {
	if w.Modify != nil {
		w.Modify(s, modify, target, scale)
	}
}

// BeginPool implements nodes.PoolWorld: the state's pool is a part of the body's health component until EndPool.
func (w *BodyWorld) BeginPool(s *runtime.State, p nodes.Pool) {
	w.held.begin(s, p)
	w.holdPools()
	if w.PoolBegin != nil {
		w.PoolBegin(s, p)
	}
}

// EndPool implements nodes.PoolWorld.
func (w *BodyWorld) EndPool(s *runtime.State) {
	w.held.end(s)
	w.holdPools()
	if w.PoolEnd != nil {
		w.PoolEnd(s)
	}
}

// PoolNow implements nodes.PoolReader through PoolLeft.
func (w *BodyWorld) PoolNow(s *runtime.State) (float64, uint64, bool) {
	if w.PoolLeft == nil {
		return 0, 0, false
	}
	return w.PoolLeft(s)
}

// SetHeroFilter implements nodes.HeroFilterWorld.
func (w *BodyWorld) SetHeroFilter(entity uint32, key *runtime.State, f *heroselect.Filter) {
	if w.HeroFilter != nil {
		w.HeroFilter(entity, key, f)
	}
}

// SetInvincible implements nodes.InvincibleWorld through Invincible.
func (w *BodyWorld) SetInvincible(entity uint32, key *runtime.State, on bool) {
	if w.Invincible != nil {
		w.Invincible(entity, key, on)
	}
}

// PushCredit implements nodes.PushWorld.
func (w *BodyWorld) PushCredit(p nodes.PushRecord) {
	if w.Pushed != nil {
		w.Pushed(p)
	}
}

// TrackStat implements nodes.StatTracker.
func (w *BodyWorld) TrackStat(entity uint32, stat uint64, amount float64) bool {
	return w.Stat != nil && w.Stat(entity, stat, amount, false)
}

func (w *BodyWorld) TrackSecondaryStat(entity uint32, stat uint64, amount float64) bool {
	return w.Stat != nil && w.Stat(entity, stat, amount, true)
}

// WriteEntityVar implements nodes.EntityVarWriter.
func (w *BodyWorld) WriteEntityVar(entity uint32, id int, value expr.Value) bool {
	return w.WriteVar != nil && w.WriteVar(entity, id, value)
}

// HoldCriterion implements nodes.CriterionHolder.
func (w *BodyWorld) HoldCriterion(entity uint32, identifier uint64, key *runtime.State, on bool) {
	if w.Criterion != nil {
		w.Criterion(entity, identifier, key, on)
	}
}

// AddStatEvent implements nodes.StatEventAdder.
func (w *BodyWorld) AddStatEvent(entity uint32, event int, amount float64) bool {
	return w.StatEvent != nil && w.StatEvent(entity, event, amount)
}

// Order implements nodes.OrderWorld.
func (w *BodyWorld) Order(o nodes.Order) bool {
	if w.Orders == nil {
		return false
	}
	w.Orders(o)
	return true
}

// MakeReplay implements nodes.ReplayWorld: the death script's make replay (STUStatescriptActionGenerateReplayReel, 0x1CB n2) of the body makes the kill
// cam of its death, of the node's length (KillCamReplay); the other graphs' (the end of the match) make none here.
func (w *BodyWorld) MakeReplay(o nodes.Order) (int, bool) {
	if w.KillCamReplay == nil {
		return 0, false
	}
	id, ok := w.KillCamReplay(o.Source, expr.Float(o.Fields["m_desiredReelLength"]))
	return int(id), ok
}

// SetTeamIndex implements nodes.TeamIndexWorld.
func (w *BodyWorld) SetTeamIndex(entity uint32, team int) bool {
	return w.TeamIndex != nil && w.TeamIndex(entity, team)
}

// EffectLink implements nodes.EffectLinkWorld.
func (w *BodyWorld) EffectLink(link nodes.EffectLink, on bool) {
	if w.Linked != nil {
		w.Linked(link, on)
	}
}

// Conceal implements nodes.ConcealWorld: the script's own body goes to the host that takes it (Concealed), any other entity the
// node names to the made entities (entities.Set), which send their own words. A world with neither cannot say it.
func (w *BodyWorld) Conceal(entity uint32, team int, key *runtime.State, on bool) bool {
	if w.Concealed != nil && entity == w.body {
		return w.Concealed(team, key, on)
	}
	if made, ok := w.Made.(nodes.ConcealWorld); ok {
		return made.Conceal(entity, team, key, on)
	}
	return false
}

// SetUnkillable implements nodes.UnkillableWorld.
func (w *BodyWorld) SetUnkillable(entity uint32, key *runtime.State, on bool) {
	if w.Unkillable != nil {
		w.Unkillable(entity, key, on)
	}
}

// ModifiesPackages implements nodes.PackageModifier: only a world that was given a Modify gives packages.
func (w *BodyWorld) ModifiesPackages() bool { return w.Modify != nil }

// NewBodyWorld is the world of a body: its hero, the game mode and the body entity.
func NewBodyWorld(hero, mode uint64, body uint32, warn *expr.Warner) *BodyWorld {
	return &BodyWorld{BaseWorld: runtime.BaseWorld{Hero: hero, Mode: mode, Warn: warn}, body: body, Known: map[uint32]bool{}}
}

// EntityVar is a variable of another entity. Those a pet's graphs read of its partner, or of the partner's pawn (the player's
// body), are written by no graph: each is #key of the pawn, a key of the hero's ruleset values, which the graph then
// reads with GetGameRulesetValue, which asks that entity's ruleset itself when the read is null (expr, dq11). A member alone
// answers a variable the entity holds and nothing else (0x1B80C30: the value is zeroed and set only from a variable found), so
// the RIP-Tire's switches on its owner's #9572 and #9521 stay off (0234 n48, n51). Another entity's variables are those of the component the match runs for it
// (Others), where it runs one, which is how an aura reads its source. The ruleset keys count for the partner and its pawn
// whether or not they have a component.
func (w *BodyWorld) EntityVar(entity uint32, id int) expr.Value {
	if id == DifficultyIndexVar && entity != 0 && entity == w.Settings && w.Difficulty > 0 {
		return float64(w.Difficulty - 1) // the body's own difficulty, which a command can ask for (0x143A n1)
	}
	if w.partnered(entity) {
		if v := w.written(entity, id); v != nil {
			return v
		}
		return w.extra(entity, id)
	}
	if w.Others != nil {
		if comp := w.Others(entity); comp != nil {
			if v := comp.EntityVar(id, false); v != nil && v.Value() != nil {
				return v.Value()
			}
			return w.extra(entity, id)
		}
	}
	if v := w.BaseWorld.EntityVar(entity, id); v != nil {
		return v
	}
	return w.extra(entity, id)
}

// extra is Extra's answer, nil when the world has none.
func (w *BodyWorld) extra(entity uint32, id int) expr.Value {
	if w.Extra == nil {
		return nil
	}
	return w.Extra(entity, id)
}

// written is what the graphs wrote to a variable of an entity the match runs a component for; nil without the component or
// the variable.
func (w *BodyWorld) written(entity uint32, id int) expr.Value {
	if w.Others == nil {
		return nil
	}
	if comp := w.Others(entity); comp != nil {
		if v := comp.EntityVar(id, false); v != nil {
			return v.Value()
		}
	}
	return nil
}

// partnered reports whether an entity is the body's partner, or the partner's pawn: the player's own body, whatever he controls.
func (w *BodyWorld) partnered(entity uint32) bool {
	if !w.HasPartner {
		return false
	}
	if entity == w.Partner {
		return true
	}
	if w.FilterFacts == nil {
		return false
	}
	facts, known := w.FilterFacts(w.Partner)
	return known && facts.Player && facts.Pawn == entity
}

// EntityVarLive implements runtime.LiveVars: the variables of another entity's component change while that component runs, so
// a state that read one looks again at every update.
func (w *BodyWorld) EntityVarLive(entity uint32) bool {
	if w.partnered(entity) {
		return false
	}
	return w.Others != nil && w.Others(entity) != nil
}

// MadeAngles is a Made that knows how its entities are turned, as the client's transform gives them: STUConfigVarGetEntityYaw (yaw,
// 0xcf3510 -> 0xd23300) and STUConfigVarGetEntityPitch (pitch, 0xd1c220 without a view component), float32 degrees; false for an entity
// it does not hold.
type MadeAngles interface {
	YawDegrees(entity uint32) (float64, bool)
	PitchDegrees(entity uint32) (float64, bool)
}

// Made is the made entities as a body's graphs reach them.
type Made interface {
	nodes.EntityMaker
	nodes.EntityDestroyer
	// Exists reports whether a made entity is there.
	Exists(entity uint32) bool
	// Version counts the entities made and taken away (runtime.SetVersioned).
	Version() uint64
	// Place is where a made entity is; false for an entity that is none.
	Place(entity uint32) (expr.Vec3, bool)
	// Facing is how far a made entity is turned about +Y, in radians; false for one whose turn is not known.
	Facing(entity uint32) (float64, bool)
}

// EntityValid is whether an entity exists: the partner, what the match told the body of (Known), a made entity that is there,
// and everything the match has facts of (FilterFacts: players, living bodies, bots, made bodies). INFERRED from its use in the
// graphs: STUConfigVarGetEntityExists asks about the world, not about what the asker knows of it. The team controller 0xC90 keeps
// hero select open (pos 65, with 0x738 held on the owner by pos 73) for as long as its pos 66 finds the pawn not valid.
func (w *BodyWorld) EntityValid(entity uint32) bool {
	if w.HasPartner && entity == w.Partner || w.Known[entity] || w.Made != nil && w.Made.Exists(entity) {
		return true
	}
	// the map's objects that stand: the claw's rope asks whether the object it caught is still there (0x14E4 n112,
	// #38 && !STUConfigVarGetEntityExists(#38)) and ends when it is not, so with the objects unknown a rope caught on a platform ended in the
	// tick it began (after LeSqueed's vm-casc-parser commit c28cde20)
	if w.Objects != nil && entity != 0 && w.Objects(entity) {
		return true
	}
	if w.FilterFacts != nil {
		return w.filterKnown(entity)
	}
	return false
}

// filterKnown is FilterFacts' second answer: FilterKnown when the world has it.
func (w *BodyWorld) filterKnown(entity uint32) bool {
	if w.FilterKnown != nil {
		return w.FilterKnown(entity)
	}
	_, known := w.FilterFacts(entity)
	return known
}

// EntitySetVersion implements runtime.SetVersioned with the made entities' count: the states that asked whether an entity is
// valid ask again when it changes.
func (w *BodyWorld) EntitySetVersion() uint64 {
	if w.Made == nil {
		return 0
	}
	return w.Made.Version()
}

// MakeEntity implements nodes.EntityMaker through Made.
func (w *BodyWorld) MakeEntity(m nodes.Making) (uint32, bool) {
	if w.Made == nil {
		return 0, false
	}
	return w.Made.MakeEntity(m)
}

// ReleaseEntity implements nodes.EntityMaker.
func (w *BodyWorld) ReleaseEntity(maker, entity uint32) {
	if w.Made != nil {
		w.Made.ReleaseEntity(maker, entity)
	}
}

func (w *BodyWorld) StartPetScripts(entity uint32) {
	if made, ok := w.Made.(nodes.PetScriptStarter); ok {
		made.StartPetScripts(entity)
	}
}

// DestroyEntity implements nodes.EntityDestroyer: a made entity goes; any other entity is left alone.
func (w *BodyWorld) DestroyEntity(owner, entity uint32) {
	if w.Made != nil {
		w.Made.DestroyEntity(owner, entity)
	}
	if w.Destroy != nil {
		w.Destroy(owner, entity)
	}
}

// PetsOf implements nodes.PetLister: the entity's pets, as the match says (Pets).
func (w *BodyWorld) PetsOf(master uint32) ([]uint32, bool) {
	if w.Pets == nil {
		return nil, false
	}
	return w.Pets(master)
}

var _ nodes.PetLister = (*BodyWorld)(nil)

// SendMessage puts a message to the partner in the outbox and offers any other to the match (Deliver); one the match does not
// take is dropped.
func (w *BodyWorld) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	if w.HasPartner && target == w.Partner {
		w.outbox = append(w.outbox, Message{message, params, sender})
		return
	}
	if w.Deliver != nil && w.Deliver(target, message, params, sender) {
		return
	}
	w.BaseWorld.SendMessage(target, message, params, sender)
}

// HoldOn implements runtime.Holder through Hold. The partner's outbox holds nothing up, so his message is sent once.
func (w *BodyWorld) HoldOn(target uint32, d runtime.Delivery) bool {
	if w.HasPartner && target == w.Partner || w.Hold == nil {
		return false
	}
	return w.Hold(target, d, true)
}

// RefreshOn implements runtime.Refresher: the partner's outbox holds nothing to refresh.
func (w *BodyWorld) RefreshOn(target uint32, d runtime.Delivery) {
	if w.HasPartner && target == w.Partner {
		return
	}
	if w.Refresh != nil {
		w.Refresh(target, d)
	}
}

// ReleaseOn implements runtime.Holder through Hold.
func (w *BodyWorld) ReleaseOn(target uint32, d runtime.Delivery) {
	if w.Hold != nil {
		w.Hold(target, d, false)
	}
}

// PickupFor implements nodes.PickupFinder: what the script's body, or its partner, touches where the script has it.
func (w *BodyWorld) PickupFor(body uint32, kind int) (uint32, bool) {
	if w.Pickup == nil || w.Origin == nil || !w.isSelf(body) {
		return 0, false
	}
	return w.Pickup(kind, [3]float64{w.Origin.X, w.Origin.Y, w.Origin.Z})
}

// TakeMessages are the messages the graphs sent to the partner since the last call.
func (w *BodyWorld) TakeMessages() []Message {
	messages := w.outbox
	w.outbox = nil
	return messages
}

// Position is a position the graphs ask for: the body's, where the mover has it. A dash's target is
// owner() + view * range; with the stub's (0, 0, 0) every dash headed for the same point.
func (w *BodyWorld) Position(entity uint32) expr.Vec3 {
	if entity == w.body && w.Origin != nil {
		return *w.Origin
	}
	if w.Made != nil {
		if place, ok := w.Made.Place(entity); ok {
			return place
		}
	}
	if w.AI.Place != nil {
		if place, ok := w.AI.Place(entity); ok {
			return place
		}
	}
	if entity != w.body {
		// another player's body (Guardian Angel's target 0x6E n118: (#536 + lead) - owner()), where the match knows its feet
		if facts, ok := w.otherFacts(entity); ok && facts.Place != nil {
			p := facts.Place
			return expr.Vec3{X: expr.F32(p[0]), Y: expr.F32(p[1]), Z: expr.F32(p[2])}
		}
	}
	return w.BaseWorld.Position(entity)
}

// MoveToward moves the body's feet toward target at its speed. The server's mover only follows the player's input, so
// it never knew a dash moved the body 15 m: its position stayed behind and every later dash target (owner() + view *
// range) started from the wrong place. The body stops one radius short of the map's collision (a dash's target can be
// a wall's surface: put there, the mover could not get the body out again and it fell through the floor).
// MoverCarries reports whether the match's mover carries the body for a timed move (BodyScript.TimedMove).
func (w *BodyWorld) MoverCarries() bool { return w.MoverMoves }

func (w *BodyWorld) MoveToward(target expr.Vec3, step float64) bool {
	if w.Origin == nil {
		return true
	}
	here := [3]float64{w.Origin.X, w.Origin.Y, w.Origin.Z}
	delta := [3]float64{target.X - here[0], target.Y - here[1], target.Z - here[2]}
	length := vec.Length(delta)
	if length < 1e-9 {
		return true
	}
	direction := [3]float64{delta[0] / length, delta[1] / length, delta[2] / length}
	step = math.Min(step, length)
	if w.Slide != nil {
		return w.slideToward(here, direction, step, length)
	}
	blocked := false
	if w.Collision != nil {
		heading := direction
		floor := func(normal [3]float64) bool { // a surface that faces up toward the ray: ground, not a wall
			side := normal[0]*heading[0] + normal[1]*heading[1] + normal[2]*heading[2]
			if side <= 0 {
				return normal[1] > floorNormal
			}
			return -normal[1] > floorNormal
		}
		for _, lift := range bodyRays { // from the knees to the head
			start := [3]float64{here[0], here[1] + lift, here[2]}
			if hit, ok := w.Collision.RayHit(start, heading, step+bodyRadius, 0, floor); ok && hit.Distance-bodyRadius < step {
				step, blocked = max(0, hit.Distance-bodyRadius), true
			}
		}
	}
	moved := expr.Vec3{
		X: expr.F32(here[0] + direction[0]*step), Y: expr.F32(here[1] + direction[1]*step), Z: expr.F32(here[2] + direction[2]*step),
	}
	grounded := w.keepAboveGround(here, &moved)
	w.Origin = &moved
	w.Moved = true
	if grounded { // a dash aimed into the floor slides along it: it is there when it is over its point
		return blocked || math.Hypot(target.X-float64(moved.X), target.Z-float64(moved.Z)) < 1e-3
	}
	return blocked || step >= length
}

// slideToward moves the body step metres along direction through the mover's own capsule (BodyWorld.Slide), so the map
// stops and bends the move as it does the client's body. It is over when the target is reached; a wall that holds
// the body does not end it (the state's own stuck rule does, nodes.moveTo), so the body slides along the wall toward
// the target as the client's does.
func (w *BodyWorld) slideToward(here, direction [3]float64, step, length float64) bool {
	to, _ := w.Slide([3]float64{direction[0] * step, direction[1] * step, direction[2] * step})
	w.Origin = &expr.Vec3{X: expr.F32(to[0]), Y: expr.F32(to[1]), Z: expr.F32(to[2])}
	w.Moved = true
	return step >= length-slideReach
}

const slideReach = 1e-3 // m: this close to the target it is there

// groundClimb is how far above the higher of the old and new feet the ground is looked for.
const groundClimb = 0.3

// keepAboveGround lifts the new feet onto the floor a dash went through. The walls stop a dash, but the floor the
// feet stand on does not (a dash along the ground would stop at once), so a dash aimed down went through it and the
// mover, finding the body under the map, let it fall. The floor is looked for from above both the old and the new
// feet, straight down to the new ones; it reports whether it lifted them.
func (w *BodyWorld) keepAboveGround(from [3]float64, to *expr.Vec3) bool {
	if w.Collision == nil {
		return false
	}
	top := math.Max(from[1], float64(to.Y)) + groundClimb
	start := [3]float64{float64(to.X), top, float64(to.Z)}
	hit, ok := w.Collision.RayHit(start, [3]float64{0, -1, 0}, top-float64(to.Y), 0, func(normal [3]float64) bool { return normal[1] <= floorNormal })
	if !ok {
		return false
	}
	if ground := top - hit.Distance; ground > float64(to.Y) {
		to.Y = expr.F32(ground)
		return true
	}
	return false
}

// TakeMove is the body's new position if a MoveTo moved it since the last call (the mover then goes there).
func (w *BodyWorld) TakeMove() ([3]float64, bool) {
	if !w.Moved {
		return [3]float64{}, false
	}
	w.Moved = false
	return [3]float64{w.Origin.X, w.Origin.Y, w.Origin.Z}, true
}

// PlaceMover implements nodes.MoverPlacer through MoverPlace: the script's own entity's place (Origin) goes there too, so the
// graphs read it in the same frame.
func (w *BodyWorld) PlaceMover(entity uint32, at expr.Vec3) bool {
	if w.MoverPlace == nil || !w.MoverPlace(entity, [3]float64{at.X, at.Y, at.Z}) {
		return false
	}
	if entity == w.body && w.Origin != nil {
		w.Origin = &at
	}
	return true
}

// SpectateSelf implements nodes.SelfSpectator through the hook OwnView.
func (w *BodyWorld) SpectateSelf(entity uint32) bool { return w.OwnView != nil && w.OwnView(entity) }

// FlightPath implements nodes.FlightPather through the hook Flights.
func (w *BodyWorld) FlightPath(start, goal expr.Vec3) (expr.Array, bool) {
	if w.Flights == nil {
		return nil, false
	}
	points, ok := w.Flights([3]float64{start.X, start.Y, start.Z}, [3]float64{goal.X, goal.Y, goal.Z})
	if !ok {
		return nil, false
	}
	path := make(expr.Array, len(points))
	for i, p := range points {
		path[i] = expr.Vec3{X: expr.F32(p[0]), Y: expr.F32(p[1]), Z: expr.F32(p[2])}
	}
	return path, true
}

// TakePlaced is where a state the owner's client runs put the body since the last call (Placed).
func (w *BodyWorld) TakePlaced() ([3]float64, bool) {
	if w.Placed == nil {
		return [3]float64{}, false
	}
	at := *w.Placed
	w.Placed = nil
	return [3]float64{at.X, at.Y, at.Z}, true
}

// Cast is a ray against the map's collision in the category of the filter asset (castCategory): (hit point, normal),
// nothing when nothing is in the way.
func (w *BodyWorld) Cast(origin, direction expr.Vec3, length float64, filter uint64) (point, normal expr.Vec3, hit bool) {
	if w.Collision == nil || length <= 0 {
		return
	}
	o, d := [3]float64{origin.X, origin.Y, origin.Z}, [3]float64{direction.X, direction.Y, direction.Z}
	found, ok := w.Collision.RayHit(o, d, length, w.castCategory(filter), nil)
	if !ok {
		return
	}
	// The hit point as it is: the dash's target is the cast's hit point (graph 0x1DB node 71), as the client computes
	// it. Lowering it by the eye's height, to dash exactly along the view, put it under his feet whenever the ray
	// pointed down (a platform's floor, a wall's base) and tilted the dash into the ground.
	point = expr.Vec3{
		X: expr.F32(o[0] + d[0]*found.Distance), Y: expr.F32(o[1] + d[1]*found.Distance), Z: expr.F32(o[2] + d[2]*found.Distance),
	}
	n := facingNormal(found, d)
	return point, expr.Vec3{X: expr.F32(n[0]), Y: expr.F32(n[1]), Z: expr.F32(n[2])}, true
}

// hiddenFromClass is STUConfigVarIsEntityInvisible {m_entity, m_viewer}: whether the first is hidden from the second (BodyWorld.HiddenFrom).
const hiddenFromClass = "STUConfigVarIsEntityInvisible"

// heroOfClass is STUConfigVarGetEntityHero {m_entity}: the hero an entity plays (heroselect classHeroOf).
const heroOfClass = "STUConfigVarGetEntityHero"

// settingsClass is the entity of the mode's settings (BodyWorld.Settings; modescript's classSettings).
const settingsClass = "STUConfigVarGetMasterEntity"

// safePointClass is the config var asking whether a point is safe ground (BodyWorld.Safe).
const safePointClass = "STUConfigVarIsPositionOnMainPathIsland"

// aiFireClass is the AI's fire request (BodyWorld.Buttons).
const aiFireClass = "STUConfigVarIsEntityPlayerControlled"

// difficultyPick is STUConfigVarDifficultyNum, a value of four int fields that the PvE incapacitation graph 0x125E reads for the revive time
// (n71: 3, 3, 4, 5) and its growth per down (n56): one per mission difficulty. INFERRED: the fields in their stored order are
// Normal, Hard, Expert, Legendary (the values only grow along it); the client's evaluator is not read.
const difficultyPick = "STUConfigVarDifficultyNum"

var difficultyFields = []string{"m_normalNum", "m_hardNum", "m_expertNum", "m_legendaryNum"}

// DifficultyIndexVar is the difficulty's index on the mode entity, 0 Normal to 3 Legendary (0x100B n77).
const DifficultyIndexVar = 9948

// DifficultyPickClass is difficultyPick, for the worlds of other packages that answer it.
const DifficultyPickClass = difficultyPick

// DifficultyPick is difficultyPick's answer at a mission difficulty (1 Normal to 4 Legendary): that difficulty's field.
func DifficultyPick(cfg expr.Config, instance *runtime.Instance, difficulty int) expr.Value {
	return instance.Evaluate(cfg[difficultyFields[min(max(difficulty, 1), len(difficultyFields))-1]], nil)
}

// Native answers the world's config vars.
// Setting implements runtime.Asked: an AI body's difficulty value of the key (m_varID of STUConfigVarGetAITuningValue: a Trooper's rifle 0x1961,
// default 20, the Normal profile 0x0B5...6C holds 1.6), else the ruleset's.
func (w *BodyWorld) Setting(key int) expr.Value {
	if w.AIValues != nil {
		if v, ok := w.AIValues[guidname.TypeIdentifier|uint64(uint32(key))]; ok {
			return v
		}
	}
	return w.BaseWorld.Setting(key)
}

func (w *BodyWorld) Native(cfg expr.Config, instance *runtime.Instance) expr.Value {
	class, _ := cfg["$"].(string)
	switch {
	case class == safePointClass && w.Safe != nil && instance != nil:
		// STUConfigVarIsPositionOnMainPathIsland(m_posWS point) -> bool: the incapacitation graph 0x125E keeps the last ground it was true of (n6, n5)
		// and puts a body that went down where it is false there (n86, n72, n80). Read as "no kill volume there" (INFERRED: the
		// only places the mission's graphs move a body back from are the canals' kill volumes).
		p, ok := instance.Evaluate(cfg["m_posWS"], nil).(expr.Vec3)
		return ok && w.Safe([3]float64{p.X, p.Y, p.Z})
	case class == aiFireClass && w.AIValues != nil && !w.Played:
		// STUConfigVarIsEntityPlayerControlled (no fields): the AI's fire request, which the units' weapons wait on (Enforcer 0x13EB n1: !#7681 ?
		// (#9134 || it) : it, before its button n2; Trooper 0x102E n85 keeps a burst while it holds). Read as the AI body's fire
		// button (INFERRED: the client's AI fire control 0x993B1B10 (STUAITargetingComponent) is native). Unanswered it read null: no Enforcer fired (live
		// round 22).
		return w.CommandButtons&0x01 != 0
	case class == difficultyPick && w.Difficulty > 0 && instance != nil:
		return DifficultyPick(cfg, instance, w.Difficulty)
	case class == expr.ResourceEntityClass && w.AI.Difficulty != 0:
		return expr.Asset{GUID: w.AI.Difficulty}
	case class == influenceVolumeClass && w.AI.Engine != nil:
		// 0x0D43 places Sombra's way back in the volume. No value would pass that graph's own test (n2: #8740 >= 0) and hold her on a
		// behaviour with no place to go.
		at, ok := expr.Value(nil), false
		if instance != nil {
			at = instance.Evaluate(cfg["m_position"], nil)
		}
		q := VolumeQuery{MostEnemies: math.Inf(1), Advantage: math.Inf(-1)}
		if q.At, ok = at.(expr.Vec3); !ok || w.AI.Volume == nil {
			return -1
		}
		if most := instance.Evaluate(cfg["m_optMaxEnemyInfluence"], nil); most != nil {
			q.MostEnemies = expr.Float(most)
		}
		if least := instance.Evaluate(cfg["m_optMinAllyAdvantage"], nil); least != nil {
			q.Advantage = expr.Float(least)
		}
		q.PackBonus = expr.Float(instance.Evaluate(cfg["m_optHealthPackInVolumeDistSqReduction"], nil))
		q.MainIsland = expr.Truthy(instance.Evaluate(cfg["m_mainIslandOnly"], nil))
		q.NoSpawns = expr.Truthy(instance.Evaluate(cfg["m_ignoreSpawnAreaVolumes"], nil))
		return w.AI.Volume(q)
	case class == nextSpawnClass && w.AI.Engine != nil:
		// shortcut: the server's own regroup waits for the team (match, planRegroup), so no ally is ever about to spawn; with the respawn
		// clock, 0x0778 waits near the spawn for one due within 4 s. No value would pass that test (n1) and hold every bot there.
		return 9999.0
	case class == seenByClass && w.AI.SeenBy != nil && instance != nil:
		q := SeenByQuery{Entity: expr.ToEntity(instance.Evaluate(cfg["m_observedEntity"], nil)), Within: math.Inf(1)}
		q.Allies = expr.Truthy(instance.Evaluate(cfg["m_includeAllies"], nil))
		q.Enemies = expr.Truthy(instance.Evaluate(cfg["m_includeEnemies"], nil))
		q.ExcludeDead = expr.Truthy(instance.Evaluate(cfg["m_excludeDead"], nil))
		if within := instance.Evaluate(cfg["m_withinRange"], nil); within != nil {
			q.Within = expr.Float(within)
		}
		if n, ok := w.AI.SeenBy(q); ok {
			return n
		}
	case w.AI.Navigation != nil && IsNavigationClass(class):
		// the navigation facts of an AI controller's graphs (ai_nav.go)
		if v, ok := NavigationAnswer(class, cfg, instance, w.AI.Navigation); ok {
			return v
		}
	case (class == PathFindFailuresClass || class == PathFollowFailuresClass) && w.AI.Engine != nil && instance != nil:
		// the counts of failed ways of the AI controller this world runs (AIEngine.PathFailures); another entity is not known
		if expr.ToEntity(instance.Evaluate(cfg["m_controllerEntity"], nil)) == w.AI.Controller {
			v, _ := PathFailureAnswer(class, w.AI.Engine)
			return v
		}
	}
	if class == teamClass || class == filterClass || class == bareFilterClass {
		// with the asked classes on, Fact answers these before Native is reached; this is for a world with them off (NoAsked)
		if v, ok := w.entities().Answer(class, cfg, instance); ok {
			return v
		}
	}
	if instance != nil && class == instance.Comp.Names().AI().HintEntity {
		if v, ok := w.hintPoint(cfg, instance); ok {
			return v
		}
	}
	if class == InsideClass && instance != nil {
		return Inside(cfg, instance, w.Volume)
	}
	if v, ok := EntityStep(cfg, instance, w); ok { // the death camera's target steps (entitystep.go)
		return v
	}
	switch {
	case class == StartPosition && w.Origin != nil:
		eye := w.Eye
		if eye <= 0 {
			eye = eyeHeight
		}
		return expr.Vec3{X: w.Origin.X, Y: expr.F32(w.Origin.Y + eye), Z: w.Origin.Z}
	case class == "STUConfigVarGetLocalPlayerPossessedView":
		if w.Viewed != nil {
			if body, held := w.Viewed(); held {
				return expr.Entity{ID: body}
			}
		}
		return expr.Entity{ID: w.body}
	case class == "STUConfigVarGetThrottle": // GetThrottle: the command's throttle bytes * f32(1/127)
		forward, right := w.Throttles[0], w.Throttles[1]
		return expr.Vec3{X: expr.F32(float64(right) * throttleUnit()), Y: expr.F32(float64(forward) * throttleUnit())}
	case class == ViewDirection && w.View != nil:
		return *w.View
	case class == settingsClass && w.Settings != 0:
		if e, ok := w.settingsBox.(expr.Entity); !ok || e.ID != w.Settings {
			w.settingsBox = expr.Entity{ID: w.Settings}
		}
		return w.settingsBox
	case w.Listeners != nil && instance != nil && class == instance.Comp.Names().Everyone():
		return w.everyone(cfg)
	case class == hiddenFromClass && w.HiddenFrom != nil && instance != nil:
		// Eval 0xccbf90 -> 0xc1db00 -> 0xc1db30 walks the Set Invisible states (STUStatescriptStateInvisible registry 0x2de0ad8) of m_entity
		// and tests them against m_viewer (the C++ server's docs/ barriers.md 7): "m_entity is hidden from m_viewer"
		a := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
		b := expr.ToEntity(instance.Evaluate(cfg["m_viewer"], nil))
		if hidden, known := w.HiddenFrom(a, b); known {
			return hidden
		}
	case class == "STUConfigVarGetGameMode": // GetGameMode: the match's mode (what component 114 announces)
		if a, ok := w.modeBox.(expr.Asset); !ok || a.GUID != w.Mode {
			w.modeBox = expr.Asset{GUID: w.Mode}
		}
		return w.modeBox
	case class == "STUConfigVarIsGameModeLegacy": // its evaluator always answers false
		return false
	case class == belongsQuestion:
		return w.belongsTo(cfg, instance)
	case class == filterClass: // the words, the condition and the tags left it open
		w.Warn.Once(class, "entity filters (STUConfigVarGetEntityPassesFilter) answer false")
		return false
	case class == "STUConfigVarDoesEntityHaveTag":
		if carries, ok := w.carriesTag(cfg, instance); ok {
			return carries
		}
	case class == HostileClass:
		if hostile, ok := w.hostile(cfg, instance); ok {
			return hostile
		}
	case class == FriendlyClass: // EvalFriendly (class 0xcead90): the Biotic Grenade's aura graph 0x0C71 n2 picks 0x0B99 for a friend
		if friendly, ok := Friendly(cfg, instance, w.FilterFacts); ok {
			return friendly
		}
	case class == onFireQuestion && w.Fire != nil && instance != nil &&
		w.isSelf(expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))):
		return w.Fire.OnFire()
	case class == heroOfClass && w.HeroOf != nil && instance != nil:
		// 0xcdf220: an entity the world holds answers its hero (component 75 +0xd0, else 0); every body's 25B4 n4 asks it
		// (9 sweep rows read null, sw1). Players only: made entities answer in package entities.
		if hero, ok := w.HeroOf(expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))); ok {
			return expr.Asset{GUID: hero}
		}
		// a held entity with neither component (a bot's controller, a bot): 0xcdf220 answers asset 0
		if w.otherKnown(expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))) {
			return expr.Asset{}
		}
	case class == skipKillCamQuestion && w.SkipsKillCam != nil && instance != nil:
		return w.SkipsKillCam(expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)))
	case class == ownerLinkClass && instance != nil && cfg["m_projectileID"] != nil:
		if v, ok := w.madeOwner(cfg, instance); ok {
			return v
		}
	case class == playerBodiesClass && w.PlayerBodies != nil:
		hero := instance != nil && expr.Truthy(instance.Evaluate(cfg["m_alwaysGetPrimaryBody"], nil))
		out := expr.Array{}
		for _, b := range w.PlayerBodies(hero) {
			out = append(out, expr.Entity{ID: b})
		}
		return out
	case class == moveParentClass && instance != nil:
		if v, ok := w.moveParent(cfg, instance); ok {
			return v
		}
	}
	if w.Comms != nil {
		if v, ok := w.Comms.Native(cfg, instance); ok {
			return v
		}
	}
	if w.Select != nil {
		if v, ok := w.Select.Native(cfg, instance); ok {
			return v
		}
	}
	if v, ok := w.placementNative(class, cfg, instance); ok {
		return v
	}
	if v, ok := w.bodyPoseNative(class, cfg, instance); ok {
		return v
	}
	if v, ok := w.axisNative(class, cfg, instance); ok {
		return v
	}
	if v, ok := w.barredBelowNative(class, cfg, instance); ok {
		return v
	}
	if v, ok := w.poolNative(class, cfg, instance); ok {
		return v
	}
	return w.BaseWorld.Native(cfg, instance)
}

// TagDirectory implements runtime.TagDirectoryWorld: the match's directory (TagIndex), false without one.
func (w *BodyWorld) TagDirectory() (runtime.Directory, bool) { return w.TagIndex, w.TagIndex != nil }

// FlagIndex implements runtime.FlagIndexWorld through the match's directory (TagIndex), false without one.
func (w *BodyWorld) FlagIndex() (runtime.FlagDirectory, bool) {
	flags, ok := w.TagIndex.(runtime.FlagDirectory)
	return flags, ok
}

// ListEntities implements nodes.EntityLister, the one-shot entity search STUStatescriptActionFindEntities (client: no world test, INFERRED: 0x123CC10 not read), through the match.
func (w *BodyWorld) ListEntities(inst *runtime.Instance, tags nodes.TagFilter, hasTags bool, filter data.Object) ([]uint32, bool) {
	if lister, ok := w.TagIndex.(nodes.EntityLister); ok {
		return lister.ListEntities(inst, tags, hasTags, filter)
	}
	return nil, false
}

// ListControlled implements ControlLister, the entity steps' walk, through the match; false when the match gives none.
func (w *BodyWorld) ListControlled(inst *runtime.Instance, filter data.Object) ([]Controlled, bool) {
	if cl, ok := w.TagIndex.(ControlLister); ok {
		return cl.ListControlled(inst, filter)
	}
	return nil, false
}

// TaggedEntities implements nodes.TaggedWorld, the entity search state STUStatescriptStateFindEntities, through the match.
func (w *BodyWorld) TaggedEntities(f nodes.TagFilter) []uint32 {
	found, _ := w.ListEntities(nil, f, true, nil)
	return found
}

// playerBodiesClass is STUConfigVarGameParticipantsBodyList {m_alwaysGetPrimaryBody}: the players' bodies. Stock 0xce2e40 answers it in every script (sounds:
// the countdown's speakers, 1131); the hero body's graphs read null before nl5 (e2e census, A0000101 graph 1131).
const playerBodiesClass = "STUConfigVarGameParticipantsBodyList"

// moveParentClass is STUConfigVarGetSurfaceEntity {m_entity}: the entity an entity's movement is parented to (a lift, a cart it stands on).
const moveParentClass = "STUConfigVarGetSurfaceEntity"

// moveParent answers moveParentClass. Stock 0xcd5950 always writes an entity id: m_entity (+0x10, the invalid id by default)
// looked up in the world (vt+0x168); not found, the invalid id (0xcd5a3e..0xcd5a4c); with the mover component 0x1F, the id
// (+0xb0) of the parent 0xbbf2a0 finds from the movement state, else the invalid id (0xcd5cbc); without it component 0x1C's
// +0x380. Here the body's mover parent (mover.Parent), the invalid entity for an entity the world does not hold; any other
// entity is left unanswered.
func (w *BodyWorld) moveParent(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	entity := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
	if w.MoveParent != nil {
		if parent, known := w.MoveParent(entity); known {
			return expr.Entity{ID: parent}, true
		}
	}
	if !expr.ValidEntity(entity) || !w.EntityValid(entity) {
		return expr.Entity{ID: expr.InvalidEntity}, true
	}
	return nil, false
}

// OwnerHolds implements runtime.OwnerHolder: the entities the body's own client holds whose facts it answers as the server does,
// the body itself and the made entities it owns (an owner's client gets the create of what it places: Junkrat's Concussion Mine
// 0x0F9B, which 096A n10 asks STUConfigVarGetEntityCombinedHealth/STUConfigVarGetProjectileOwner of). HYPOTHESIS: a made entity's create has reached the client by the
// time its master's graphs ask of it (the create goes in the tick it is made).
func (w *BodyWorld) OwnerHolds(entity uint32) bool {
	if entity == 0 {
		return false
	}
	if entity == w.body {
		return true
	}
	owners, ok := w.Made.(MadeOwners)
	if !ok {
		return false
	}
	owner, ok := owners.OwnerLink(entity, 0)
	return ok && owner == w.body
}

// OwnerHas implements runtime.OwnerHaver: an entity the body's own client has, whose component 51 the server sends it.
func (w *BodyWorld) OwnerHas(entity uint32) bool { return w.Has != nil && w.Has(entity) }

// ownerLinkClass is STUConfigVarGetProjectileOwner {m_projectileID entity, m_ownerType mode}: the owner of an entity (stock evaluator 0xccfcc0).
const ownerLinkClass = "STUConfigVarGetProjectileOwner"

// MadeOwners answers ownerLinkClass for the made entities (entities.Set.OwnerLink).
type MadeOwners interface {
	OwnerLink(entity uint32, mode int) (owner uint32, ok bool)
}

// madeOwner is the owner of a made entity that a body's graph asks of: stock 0xccfcc0 looks the named entity up in the world
// (vt+0x60 -> vt+0x168) whichever graph asks, so the hero's graph reads the made entity's component 50 as the entity's own
// graphs do. Orisa's Halt! 0x0CCB n63 BooleanSwitch(STUConfigVarGetEntityExists(#5875) && STUConfigVarGetProjectileOwner(#5875, 0) == GetOwner) begins its
// true subgraph (n19 -> LogicalButton n6 -> n28 -> n31 -> n26 send 0x3F) only when the orb's owner is the asking body;
// unanswered (null) the switch stayed false and the orb never pulled. An owner gone from the world answers the invalid id
// (0xcd007f, 0xcd008e). False for an entity no made set holds (left to the base world).
func (w *BodyWorld) madeOwner(cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	owners, ok := w.Made.(MadeOwners)
	if !ok {
		return nil, false
	}
	entity := expr.ToEntity(instance.Evaluate(cfg["m_projectileID"], nil))
	owner, ok := owners.OwnerLink(entity, data.Int(cfg["m_ownerType"]))
	if !ok {
		return nil, false
	}
	if !w.EntityValid(owner) && owner != instance.Comp.Entity {
		return expr.Entity{ID: expr.InvalidEntity}, true
	}
	return expr.Entity{ID: owner}, true
}

// everyone is the server's answer to the "everyone" class (STUStatescriptGameMessageTargetBroadcast): stock holds a message sent to it under the entity
// 'none' (STUStatescriptStateSendGameMessage update 0xD4C3E0, board add 0xD9A770) and every listener of the kind hears it on any entity, the
// sender's own included (lookup 0xD9AA50 falls back to 'none' at 0xD9AC97). A server listener takes kind 1, which only the
// byte m_toGameAdmin (+8, schema default 1) writes: set (or absent), every entity that runs a script; clear, none. HYPOTHESIS
// (roles everyone_set) that vt+0x148 is the client's own instance; refuted by a server listener that hears a kind-16 record.
func (w *BodyWorld) everyone(cfg expr.Config) expr.Value { return Everyone(cfg, w.Listeners()) }

// Everyone is the answer to the "everyone" class (STUStatescriptGameMessageTargetBroadcast) of a world whose listeners are given, whichever entity's
// graph asks (a body's, a made entity's: the client's lookup 0xD9AA50 is the same for both): every listener when the byte
// m_toGameAdmin is set or absent, none when it is clear.
func Everyone(cfg expr.Config, listeners []uint32) expr.Value {
	out := expr.Array{}
	if b, set := cfg["m_toGameAdmin"]; set && b != nil && !data.Truthy(b) {
		return out
	}
	for _, e := range listeners {
		out = append(out, expr.Entity{ID: e})
	}
	return out
}

// isSelf reports whether a graph's entity is the one the graph is for: the body, or its partner (GetOwner of a body that
// has a partner reads that partner's entity where a plain body reads its own). Every question a graph asks about "itself"
// that the server answers from the body (its health, its place, what it touches) goes through here, so a partner's or a
// pet's script gets the same answers as a hero's.

// MovementOf implements nodes.MovementWorld: the match gives the script its own body's movement state and no other's.
func (w *BodyWorld) MovementOf(entity uint32) (nodes.Movement, bool) {
	if w.Movement == nil || entity != w.body {
		if w.AI.Movement != nil {
			return w.AI.Movement(entity)
		}
		return nodes.Movement{}, false
	}
	return *w.Movement, true
}

// TrackedMovementOf is the movement state the body's TrackMovement reads (nodes.TrackedMovementWorld): Tracked, else
// Movement.
func (w *BodyWorld) TrackedMovementOf(entity uint32) (nodes.Movement, bool) {
	if w.Tracked == nil || entity != w.body {
		return w.MovementOf(entity)
	}
	return *w.Tracked, true
}

func (w *BodyWorld) isSelf(entity uint32) bool {
	return entity == w.body || (w.HasPartner && entity == w.Partner)
}

func (w *BodyWorld) String() string { return fmt.Sprintf("<BodyWorld %08X>", w.body) }

var _ nodes.DummyBotWorld = (*BodyWorld)(nil)

// CreateDummyBot implements nodes.DummyBotWorld: the match's (DummyBots), none without it.
func (w *BodyWorld) CreateDummyBot(owner uint32, bot nodes.DummyBot) (uint32, bool) {
	if w.DummyBots == nil {
		return 0, false
	}
	return w.DummyBots.CreateDummyBot(owner, bot)
}

// DestroyDummyBot implements nodes.DummyBotWorld: the match's (DummyBots).
func (w *BodyWorld) DestroyDummyBot(owner uint32, team, slot int) {
	if w.DummyBots != nil {
		w.DummyBots.DestroyDummyBot(owner, team, slot)
	}
}
