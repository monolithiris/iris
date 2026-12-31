// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package combat is shots, damage, death and respawn: what the server decides and what it tells the clients.
//
// What the client needs (read in the client unless marked):
//
//   - Health is component 51 (world.Pool): an op-2 update of a pool's field changes the bar on every client that has
//     the body. A body whose health pools (type 0) add up to 0 with a maximum above 0 is dead: the
//     client then sets flag 0x2000 on its movement state and the 3P animation takes the dead pose
//     004.015; flag 0x2000 in the records does the same.
//   - ClientInCombat 25001 {entity, u32 damage, u8 flags} u32 frame (handler client routine) tells the shooter of a
//     hit: it goes in his component 59's hit list (+0x12D0, records in frame order, not on his own body), which shows
//     the target's health bar for 5 s (client routine: int(1e6 / quanta) * 5 frames) and feeds the hit marker and its
//     sound (event 7). Bit 0 counts at +0x124, else +0x120 (critical by the OW2 cross-check). Bit 1 increments the
//     counter at +0x128 that LocalPlayerKillCount reads for the crosshair skull (see isMadeBarrier).
//   - ClientInCombat 25000 {kind, entity source, entity victim, the source's place, the point struck in the victim's
//     frame, the line, three flags, f32 amount, ..., u16 contact set at +0xCA, two floats at +0xD8} tells the victim of a
//     hit: the client draws its direction and hands the contact set, the source and the victim to the hit's impact,
//     which plays the effect of the material struck (armour, shields or the hero's own). Sent for a training bot's shots
//     (BotShooter), whose contact set is known.
//   - 25005 {u64, entity, entity victim, u8 score, bool assist} and 25004 {u8, entity}
//
// post 0F76.025 and 0F7B.025 / 0F7C.025 to the game mode entity's statescript (client routine,
//
//	  the first component-114 entity): its graph 1FC0 (a client-only child of 0CB6) shows "ELIMINATED: <name>"
//	  (1126.07C), "YOU WERE KILLED BY <name>" (1127.07C) or "YOU DIED" (1128.07C). So the mode entity carries 0CB6
//	  (ModeFrame); the kill feed 0DEA is its child too.
//	- The kill feed line: the dead body's 01CF takes game message 003E.025 (the body's "died": killer 0012, crit 0095,
//	  loadout 03E6, assists 03E7), pulses its ClientOnlyPulser st108, and every client's 01CF sends 0765.025 to the
//	  mode entity's 0DEA (DATA). So the server gives 003E.025 to the dead player's body script; its frames carry the
//	  line.
//
// What the server decides here:
//
//   - A shot is a volley's shot in the shooter's body script (nodes.WeaponVolley.Report): hitscan along the command's
//     aim from the eye (STUFirstPersonComponent m_playerCameraStandHeight = 1.55 m, crouched m_playerCameraCrouchHeight, DATA; unverified as the eye
//     height), or a projectile (m_projectileSpeed) flown each tick.
//   - Damage from the volley's hit definition (the graph data, evaluated by the body script): the ModifyHealth amount
//     (a rifle 20, a rocket 40 and 80 splash, quick melee 30), unverified: falloff from m_modifyHealthFalloffMinDist to m_modifyHealthFalloffMaxDist metres
//     down to m_modifyHealthScalarAtFalloffMaxDist (30 m, 50 m, 30 %), critical times m_critScalarOverride (2), splash scaled between the explosion rings
//     (1 m: 1.0, 3 m: 0.5). Shields, then armour (5 less a hit, at most half: unverified, OW1's rule; the client has
//     no damage code), then health.
//   - The graphs do every other harm and heal to heroes themselves: a ModifyHealth state (a swing, a dash, a quick melee, an
//     ability) gives its package to what its TrackTargets state holds, through Modify (modify.go), at once or over time, the
//     aura it carries with it. So the server has no table of graphs and radii. The Biotic Field is the exception (HealArea,
//     package projectiles). The statescript ignores what a dead player presses (the VM's owner_dead, as in the
//     client's LogicalButton client routine), so the dead do not shoot.
//   - An entity a StateInvincible holds takes no damage in any way: the damage is refused before its aura, the modifiers and
//     the pools (holds.go), except that of a package that says it hits even the invincible. Healing is let through.
//   - An entity a StateUnkillable holds is hurt as usual, but at zero health it does not die (holds.go); a made entity with
//     pools gets DepletedFlag as well (pets.go).
//   - A body pet (BodyPet) is a target with its master's team and credit, the master's own while they drive it. A hit on it
//     hurts nobody else: its pools, its script's health, its Damaged message and its death are its own (pets.go).
//   - Every body (a player's, a body pet's such as D.Va's mech, a training bot's) is hit in its model's hit volumes
//     (props.PoseHitVolumes under its pose, by the arena: VolumeArena), turned by its facing; a hit in a volume whose region the
//     body's crit table names (its health component's m_critRegions, CritTable) is at a head, critical by that region's crit
//     info. A model with no volumes is a capsule from the feet to the mover's height (radius the mover's, DATA; unverified as a
//     hitbox), a hit at or above the eye height less the client-constants table's combat.head_below critical by the crit
//     table's multiplier at the critical region (ids combat.critical_region).
//     After LeSqueed's vm-casc-parser commit 3f81ba07. Shots stop at the map's collision (the
//     mover's part of it, which the server keeps). Allies are not hit.
//   - Targets are where the shooter's client showed them: at the command's view time (the frame's time less the view
//     delay the command carries, client routine / client routine), from the server's own record of where each body was
//     in every tick (the records the clients got, bots too), between two ticks by a straight line (unverified: as the
//     client draws them), at most History ticks back. The record has the body's facing and its hit volumes under that tick's
//     pose too (a crouch stays down in a shot at the moment of it): the client's ring sample 0xC5BEE0 blends the whole movement
//     state of the two records around the time (0xC64F50), its facing and crouch word with its place, not its place alone.
//   - Respawn: heroes after the mode's time (Practice Range 3 s, PvP 10 s: the mode graphs' 06FD.025 to the body
//     script 0C8E, DATA), at the spawn point as a new body (the match's SwitchHero); training bots after the same wait
//     (their kit 0xBA8 counts it down, botDied; OW2 cross-check 2.98 s) as new entities at their spawner.
//
// The package knows the match only through Arena and Combatant; it never imports the match or the heroes.
package combat

import (
	"maps"
	"math"
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
)

// Messages to the clients.
const (
	TakenNotice       = messages.DamageTakenID // to the victim: a hit it took
	HitMessage        = messages.HitMessageID  // to the shooter: a hit
	DeathNotice       = messages.DeathNoticeID // to the dead player: who killed them
	KillNotice        = messages.KillNoticeID  // to the killer: whom they killed
	KilledBy          = 2                      // 25004 +0x78: "you were killed by" (0F7B.025); anything else "you died" (0F7C.025)
	Critical, Killing = 0x01, 0x02             // 25001 hit-marker flags
	// Dead is the movement-state flag: dead (the 3P anim's dead pose).
	Dead = 0x2000
	// DeadFlag is host #01DE, the body's dead flag, set in a training bot's statescript at its death. Its graphs read it
	// and 0BA8 and 0D24 sync it to the clients, where the bar graph's presenters follow it: the bar shows only while it
	// is false (0D24 n61), and n40 draws the dead body's marker. Without it the bar stays over the falling body.
	DeadFlag = 0x01DE
	// WoundedFlag is host #4E31, one of the terms the bar graph shows the bar on (0D24 n78) and which no graph writes:
	// set in a Friendly Bot's statescript while it is wounded, so that the allies the shooters wound show their bars
	// (INFERRED: what retail sets it on; Training Bots show theirs from the player's hit mark).
	WoundedFlag = 0x4E31
	// DepletedFlag is host #8398, true on a made entity that a StateUnkillable keeps at zero health. No graph writes it (the
	// C++ server's notes on the install, its mech document); 0x276 reads it in the first test of its entry for message 0011
	// (n131: `#33688 && !#842`), so it is the engine's: set at zero and cleared when health comes back (the C++ server's floor
	// flag). HYPOTHESIS: the clearing; refuted by a graph that needs it still true after such a heal.
	DepletedFlag = 0x8398
	// ModeUI is the mode's client UI graph: the kill feed 0DEA and the notices 1FC0 (client-only).
	ModeUI = 0x0CB6
)

// The parameters of guidname.MessageDamageDealt and guidname.MessageEliminated, as 0x1C7 copies them (n1: 0x13 to 0x150, 0x15 to 0x189, 0x3D to 0x1FE,
// 0x95 to 0x71D, 0x724 to 0x835; n130: 0x91 to 0x706, 0x15 to 0x189).
const (
	paramAmount, paramVictim, paramTags, paramKillingBlow = 0x0013, 0x0015, 0x003D, 0x0091
	// paramCredit is 0x6B, set on every training bot's elimination: a credit flag, as 0x1D8 and 0x0267 use it (times 100
	// and 5: a 1 or a 0), INFERRED; 003E's same parameter is read as the killing blow's damage (paramDamage).
	paramCredit = 0x006B
	// paramBlowTags is guidname.MessageEliminated's 0x355: the killing blow's tags, as the kill lines test them (eliminatedParams).
	paramBlowTags = 0x0355
	// paramSolo is guidname.MessageEliminated's 0x356: the final blow of a solo kill (eliminatedParams). Graph 0x19 (Reaper)
	// copies it into #7286 at its Eliminated entry (n82) and counts Waste Not, Want Not (criterion 1BC2) only while it is true
	// (n79). That it means "solo" is INFERRED: n79 is its only reader in the store, and the achievement is a solo kill one.
	// Refuted by a retail Eliminated carrying 0x356 true on a kill with an assist.
	paramSolo = 0x0356
	// paramEnvironmental is guidname.MessageEliminated's 0x142: the final blow of a death the world dealt (a kill volume, a fall
	// out of the map), the pusher's Environmental Kill. Clearing the Area (0x7B n29) and Hog Wild (0x1EF n43) count a kill only
	// while it is true, and 0x1D8 n4 scores the kill times 1.5 on it.
	paramEnvironmental = 0x0142
	// paramHitScale is 0x724, the scale the damage modifiers put on the hit (the dealer's damage dealt and the target's damage
	// taken, modScaleThrough): 0x1C7 switches on it for the sound's variant (n115 crit, n118 body: > 1 picks 0x2891 and 0x2893,
	// == 0 picks 0x2892 and 0x2894, else the usual 0x183B and 0x206). DATA for 0: its entry n155 (message 0x11A4, no amount)
	// sets #2101 = 0 for a hit that dealt none, and Sigma's Kinetic Grasp 1D02 n85 plays 0x2894 to the shooter whose projectile
	// it took. HYPOTHESIS that > 1 is an amplified hit (Mercy's boost, Nano Boost, Discord Orb): refuted by a retail recording
	// of a boosted hit with the usual sound. The ruleset's scale (Config.Scale) is left out.
	paramHitScale = 0x0724
	// paramPools is 0x624: the parts of the hit the temporary pools with an identifier took ({0x3EB8 the pool, 0x1F3 its
	// part}: poolParts), which 0x0B8B folds to leave out what an adaptive shield took (n83, pool 0x3EBB).
	paramPools = 0x0624
)

// guidname.MessageHealingGiven's parameters: the amount, the heal's tags and the entity healed (0x0B8B n31).
const healAmount, healTags, healTarget = 0x0040, 0x0041, 0x003F

// healedAmount is the "healed" message's second amount parameter (0x32C): 0x1C7 n146 (and 0xBA8 n35, 0x1537 n211) read the
// amount from it, the other receivers of the message from healAmount. The engine sends the message (no graph does); INFERRED that
// both carry what the heal gave: 0x1C7 only tests it above 0 (#20466, the healer's confirmation 18EB n5 -> n12).
const healedAmount = 0x032C

// FieldHealTags are the tags of the Biotic Field's heal (aura 0x25F's ModifyHealth, 0x0B3C pos 0), HealArea's.
var FieldHealTags = []uint64{guidname.IdentifierBioticFieldHeal}

// 003E.025's parameters, by the low 16 bits of their 026 identifiers (01CF rid4).
const (
	paramKiller, paramCrit, paramLoadout, paramAssists = 0x0012, 0x0095, 0x03E6, 0x03E7
	// Read from 01CF's graph data, not from the engine's sender (unverified): the credited attacker (the feed's
	// highlight of the local player's own kill, 3EE), the killing blow's damage, a flag 01CF does not use, and a
	// second array next to the assists.
	paramAttacker, paramDamage, paramFlag, paramAssistsMore = 0x00BD, 0x006B, 0x0142, 0x03E8
)

// 0011.025's parameters, by the same low 16 bits: the amount, the attacker, the hit's tags and its line (the body's own
// graphs read them; 003E.025 takes the attacker and the tags under the same two).
const hurtAmount, hurtBy, hurtTags, hurtLine = 0x0013, 0x0012, 0x003D, 0x0065

// BotShooter is a combatant whose shots are a training bot's: the place its shots come from as their victim's client
// is told it, and the contact set its shot's projectile names (the material of what it strikes chooses the impact the
// victim's client plays: tellTaken).
type BotShooter interface {
	Muzzle() Vec
	ContactSet() uint16
}

// A ShotLiner gives its shots' lines itself: where the next shot leaves from and its direction, in place of the eye and
// the command's aim (a training bot fires from its guns: the hard point its volley's muzzle names, MuzzleHardPoint, 0 for
// none). aimID selects the fire-control entry. fallback is the eye position,
// and a false result keeps that origin and the command's direction.
type ShotLiner interface {
	ShotLine(muzzle uint64, aimID int, fallback Vec) (origin, direction Vec, ok bool)
}

// A FireControlled shooter is a bot: a pawn whose AI controller has the fire control (component 70). The client gives its weapon
// one aim record per entry of the fire control's list, the origin at the hard point the entry names (the C++ server's docs/ training-bots.md
// 15.2 item 2), and a volley's shots take the record its m_aimID says (below).
type FireControlled interface {
	// FireControlPoint is the hard point of fire-control entry i; 0 for no such entry or one that names none.
	FireControlPoint(i int) uint64
}

// Driver is a player who can possess a pet. While they do, the shots start and aim at the pet, its script fires them and it is
// their first target entry; team and credit stay the player's. The body left behind is their second entry, which only the holds of
// its own graph protect.
type Driver interface {
	// Driving is the pet the controls drive; false while they drive none.
	Driving() (Drive, bool)
}

// Drive is a possessed pet: Body is its definition.
type Drive struct {
	Entity   uint32
	Feet     Vec
	Body     uint64
	Crouched bool
	Script   *driver.BodyScript
	Mover    *mover.Mover
}

// Bodied is a player whose own body has a mover, which takes its knockbacks (a driven pet's is Drive.Mover).
type Bodied interface {
	BodyMover() *mover.Mover
}

// The numbers of the fight.
const (
	// Eye is the standing eye height a body has when the data does not know it (STUFirstPersonComponent m_playerCameraStandHeight's
	// default), in metres. The bodies' own heights are in the mover data (mover.MoverData.Eye, EyeCrouched).
	Eye = 1.55
	// History is the ticks of body positions kept for the shots' view time (about 1 s; unverified: retail's limit).
	History = 64
	// Range is the metres a training bot's aim point looks along (unverified); a player's hitscan shot reaches its volley's own
	// range alone (shoot).
	Range = 200.0
	// Tick is the length of a tick in seconds.
	Tick = world.TickSeconds
)

// petMaster is a player that masters the pets its projectiles leave (the match's Player): the team word a made pet of
// theirs carries (component 26) and their player entity (component 72).
type petMaster interface {
	PetTeamWord() uint64
	PlayerEntity() uint32
}

// Combatant is a player as combat sees them. The match implements it with its Player type; every method is read-only
// unless its comment says it changes the match.
type Combatant interface {
	projectiles.Player
	observers.Body
	// Team is the player's team number, 0 or 1.
	Team() int
	// Gone reports whether the player left the match.
	Gone() bool
	// Crouched reports whether the mover has the body crouched.
	Crouched() bool
	// BodyGUID is the 003 entity of the hero the player is played as.
	BodyGUID() uint64
	// Quanta is the command frame length in microseconds.
	Quanta() int
	// Stats is the player's numbers on the Tab board; combat adds to them.
	Stats() *stats.Record
	// Fire is the player's On Fire score (nil: none).
	Fire() *onfire.Tracker
	// PlayerEntity is the player's own entity (not the body).
	PlayerEntity() uint32
	// Pools are the pools of a new body (health, armour, shields): its form's, else the hero's.
	Pools() [3]float64
	// QueueReliable puts a reliable message in the client's next datagrams.
	QueueReliable(id uint32, value jamcodec.Message)
	// QueueModeFrame sends the game mode entity's statescript frame (the match keeps that stream).
	QueueModeFrame(frame *bits.Writer)
	ModeCMFD() int // an increasing command clock on the game-mode entity
}

// Arena is the match as combat sees it.
type Arena interface {
	// Combatants are the players, in slot order.
	Combatants() []Combatant
	// Bots are the training bots now standing.
	Bots() []*bots.Bot
	// ReplaceBot puts a fresh bot where a dead one stood in the match's list; false when the old one is not there.
	ReplaceBot(old, fresh *bots.Bot) bool
	// Ghosts are the bodies the observers see beside the players', each an entity of its own: bots, pads, made entities.
	Ghosts() []observers.Body
	// FreeForAll reports whether the mode has one team of everyone against everyone.
	FreeForAll() bool
	// Tick is the server's frame number.
	Tick() int
	// Label names the match for the log.
	Label() string
	// Collision is the map's collision; nil while it loads (a nil interface, not a nil pointer).
	Collision() Collision
	// RespawnSeconds is how long a player waits dead when its controller's graph does not bring it back: the wait the mode's
	// graph tells the bodies (match.respawnSecondsOf).
	RespawnSeconds() float64
	// Assembling reports whether the PvP "assemble your team" countdown runs.
	Assembling() bool
	// RoundPhase reports the match's round phase.
	RoundPhase() RoundPhase
	// BotsShown is the tick the training bots' creates went to the player's queue; false before.
	BotsShown(slot int) (tick int, ok bool)
	// BotCreate is the create record of a bot's body for this viewer, as a player's body on another client.
	BotCreate(viewer Combatant, b *bots.Bot) func(origin int) (*world.Record, error)
	// BotRecordDelay is how many ticks after its create a bot's records start.
	BotRecordDelay() int
	// BotControllerUpdate is the update that names a respawned bot's new body to its AI controller (component 44); nil for none.
	BotControllerUpdate(b *bots.Bot) *world.EntityUpdate
	// BotShown is told a bot's create is queued for the viewer: the bot's statescript is watched for that client (create is
	// the update it rides in).
	BotShown(viewer Combatant, b *bots.Bot, create *world.EntityUpdate)
	// BotScript is the statescript a training bot runs; status: the one a status put on it runs in, nil while the
	// settings keep the statuses off the bots. nil for none.
	BotScript(b *bots.Bot, status bool) *driver.BodyScript
	// SwitchHero gives the player a new body of their hero at the spawn point and destroys the old one (a respawn).
	// It changes the match.
	SwitchHero(c Combatant)
}

// Config is what a Combat is made of.
type Config struct {
	Arena   Arena
	Movers  *mover.Movers
	Graphs  *graph.Store
	Encoder *statescript.Encoder
	Log     logx.Logger
	// Mode is the game mode's GUID: its graph carries the scoreboard's permission (ModeFrame).
	Mode uint64
	// Fire is the On Fire rule table; nil: nothing earns fire.
	Fire *onfire.Rules
	// NoDamage, when it answers true, makes hits count (the hit marker, the damage dealt, the shooter's stats) without
	// taking any health: a test tool (OW174_NO_DAMAGE), so a target survives a long test. Nil: never.
	NoDamage func() bool
	// Spared, when it answers true for a player, keeps every strike off the pools of that player's bodies (the hit counts as
	// under NoDamage), the world's outright kill and scripted damage too: a test tool (OW174_GOD_MODE), so one player can play a
	// mission alone. A pet's pools are its own. Nil: no player is spared.
	Spared func(Combatant) bool
	// ShotLog, when it answers true, logs how each projectile of a volley flew (OW174_SHOT_LOG): the angle it left the
	// aim at, how it ended and how near it came to each enemy: a test tool for the fan of a volley. Nil: never.
	ShotLog func() bool
	// RewindCap is the most, in seconds, a hit test draws the others back for the shooter's view delay
	// (bodyscript.EnvRewindCap); nil or 0: the whole view delay.
	RewindCap func() float64
	// StateTrace logs the networked states (of the bodies, the mode, the controller and the map objects), the kill feed frames
	// and each knock's push (OW174_STATE_TRACE=on).
	StateTrace bool
	// SilentViewers: see observers.Observers.Silent.
	SilentViewers bool
	// Sheltered says a body of the team standing at feet is in a spawn room that serves its team now (sheltered); nil: none is.
	Sheltered func(team int, feet Vec) bool
	// ShownLag is how many ticks the records the other clients get of an entity trail the places the hit test keeps of it
	// (match.Player.shownAt: a player's body is shown as its command of a frame that many before the tick left it); nil or 0:
	// none. The hit test reads a viewer's drawn body by the record's tick less it (seenBy). viewer is the shooter: 0 for one with no
	// client (a bot aims at the body where it is now) or none (review of #406).
	ShownLag func(viewer Combatant, entity uint32) int
	// Projectiles are the test switches of the projectiles.
	// Landing makes the entity a volley leaves where its projectile ends, but the Biotic Field (guidname.EntityField, which
	// the projectiles open as their own): the shooter's body, the landing (the definition and the graph its spec runs on
	// it), where the projectile ended, the way it flew and the normal of the wall it ended on (zero: none). Nil: none is made.
	// on is the map object the projectile ended on (Rocket.On, 0: none), which the entity then rides.
	Landing func(maker uint32, landing projectiles.Landing, at, direction, normal Vec, on uint32)
	// Projectile runs a flown projectile's own entity on the server (nil: none is run): the graphs of its definition, on the
	// place the projectile has, that the clients are told nothing of (they make the entity from the shot).
	Projectile ProjectileEntities
	// ProjectileTravel reports a flight segment ending at the first blocking contact, if any.
	ProjectileTravel func(r *Rocket, from, to Vec, impact bool)
	// Names are the version tables' names the projectiles read (expr.Names.Volley).
	Names *expr.Names
	// WholeShare is the share of a blend of two movement states within which the client takes either state whole (CODE
	// 0xC64F50: the client-constants table's match.record_whole_share), by which a shot's start is placed at its click
	// (shotEye).
	WholeShare float64
	// NoMods leaves the combat modifiers out: every strike and heal at its own amount. NoAuras leaves out the auras that
	// strikes carry.
	NoMods, NoAuras bool
	// Damaged is told of every hit that takes health from another (nil: none): a mode's own stats count from it. loadout is
	// the hit's package's m_loadout (0: none): the Workshop's Event Ability.
	Damaged func(shooter Combatant, target Target, dealt float64, loadout uint64)
	// Healed is told of every heal that gave health (nil: none): a custom game's Workshop rules (Player Dealt Healing).
	Healed func(healer Combatant, target Target, given float64)
	// Knocked is told of every push a package, a direct impact or a blast gave a body (nil: none): Workshop Player Dealt /
	// Received Knockback.
	Knocked func(knocker Combatant, target Target)
	// Scale is a mode's own rule on a hit's amount after the mods (nil: none): a mission challenge's (match.missionScale).
	Scale func(shooter Combatant, target Target, amount float64, critical bool) float64
	// BlastSight is the category of the map a blast's line of sight to a body meets (ExplodeTagged): its filter asset's, the
	// client's default for an explosion that names none (expr.Names.BlastFilter); 0: the shots' category.
	BlastSight int
	// BlastFilter is the cast filter asset a blast's line of sight counts made entities by (blastBlockers): the client's
	// default for an explosion that names none (expr.Names.BlastFilter); 0: no made entity stops a blast.
	BlastFilter uint64
	// KillCamReel makes the kill cam's reel of the last seconds as the killer saw them, and its replay id (the id the death
	// script's PlayReplay reads in var 0x55E). Nil, or an empty reel: no kill cam is sent. Nil until the reel writer ("prp"
	// frames from reel.Recorder windows, docs/REPLAY.md) exists: the client would otherwise get bytes it cannot play.
	KillCamReel func(killer, victim Combatant, seconds float64) (reel []byte, replayID int32)
}

// Combat is the match's health, hits, deaths and respawns.
type Combat struct {
	reactedUntil map[uint32]float64       // a body's next hit reaction short of a death waits till then (reactToHit)
	partsWorn    map[partGroupKey]float64 // what the part damage groups of the bodies have taken (partHurt)
	partsBroken  map[partGroupKey]bool    // the groups that have fired their reaction
	teamPain     map[uint32]*teamPain     // what a body has done to made bodies (TeamPainFrom)
	painSettings *TeamPainSettings        // the team pain settings of the graph data, once read (teamPainSettings)
	targetCount  int                      // targets' last count, the next list's room
	crits        map[uint64]CritTable     // by body definition, its crit table (critsOf)
	// updateTargets is the room of Update's own lists of targets.
	updateTargets []Target
	// viewerRoom and bodyRoom are roster's lists, which the observers read within their Update.
	viewerRoom []observers.Viewer
	bodyRoom   []observers.Body
	// stepping is the room of StepShots' list of rockets; shown the room of firstHit's rewound bodies; current and order the room of
	// Update's sweep of the bodies that left.
	stepping []*Rocket
	shown    []Target
	madeRoom []Target   // the room of meetableMade's list of made entities
	metRoom  []meetBody // the room of firstHit's bodies
	current  map[uint32]bool
	order    []uint32
	// dealing is the pellet shot whose direct hit is being dealt (rocketDamage); heldDealt the "damage dealt" its pellets told
	// since the last step, summed by shot and victim (tellDealt, sendHeldDealt).
	dealing   *pelletShot
	heldDealt []heldDealt
	// hitScale is the modifier scale of the hit being dealt (damage, scaleHits): guidname.MessageDamageDealt's paramHitScale.
	hitScale float64
	cfg      Config
	// Agreement counts the shots of the players with a client (Match.TakeAgreement empties it).
	Agreement stats.Agreement
	// reelIDs are the match's replay transfer ids (never reused).
	reelIDs reel.IDs

	volleys      map[uint32]lastVolley  // player entity -> how the volley it fired last flies (LastVolley)
	nearMissAt   map[uint32]int         // player entity -> the tick of its last near-miss line (noteNearMiss)
	refusedAt    map[refusedHit]int     // the tick of the last line of a hit that took no health (noteRefused)
	brushedAt    map[uint32]int         // player entity -> the tick of its last projectile near-miss line (logBrush)
	rayStops     []rayStop              // what took each ray of the last shooter's own hitscan shot (pelletHits, for noteNearMiss)
	weaponSounds map[uint32]weaponSound // body -> its last actual weapon report
	vitals       map[uint32]*Vitals     // body or bot entity -> its health
	vitalOrder   []uint32               // the order they were made in, the order updates go out in
	invincible   holds                  // entity -> the StateInvincible states that hold it (holds.go)
	unkillable   holds                  // entity -> the StateUnkillable states that hold it (holds.go)
	pushes       map[uint32]pushed      // victim -> the last push the graphs credited (credits.go)
	links        []Link                 // the effect links of the graphs (credits.go)
	byWorld      bool                   // a world's kill is being dealt (killOutright): its death is environmental (died)
	history      map[uint32][]historyEntry
	// the aim statistics (aimprobe.go)
	aim        map[int]*aimPlayer // slot -> its collector
	aimTick    int                // the tick aimTargets was made at
	aimTargets []Target
	aimFrame   aimstat.Frame
	followed   map[uint32]knockFollow // pushed bodies the matrix log follows (knock.go)
	rockets    []*Rocket
	respawns   []respawn
	botShown   map[[2]uint32]int // (viewer slot, bot entity) -> tick of its create
	nextBot    uint32
	now        float64
	tick       int

	// madeThrough are the entities the flight of the shot that made a projectile entity passed through (madethrough.go)
	madeThrough map[uint32][]uint32
	projectiles *projectiles.Projectiles
	observers   *observers.Observers
}

type historyEntry struct {
	tick    int
	feet    Vec
	height  float64
	eye     float64
	yaw     float64    // the facing (radians), Target.Yaw
	turn    [4]float64 // Target.Turn
	volumes []Volume   // the hit volumes under that tick's pose
}

// kept is a body's kept ticks h with e added, of which the hit tests read the newest History (seen): h is a ring in the room of
// twice as many, its newest moved back to the front when it is full, so a body's ticks are not a new list every tick.
func kept(h []historyEntry, e historyEntry) []historyEntry {
	switch {
	case h == nil:
		h = make([]historyEntry, 0, 2*History)
	case len(h) == cap(h) && len(h) >= History:
		h = h[:copy(h, h[len(h)-History+1:])]
	}
	return append(h, e)
}

// New returns the combat of a match.
func New(cfg Config) *Combat {
	c := &Combat{
		cfg: cfg, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}, botShown: map[[2]uint32]int{},
		nextBot: bots.Entity + uint32(len(cfg.Arena.Bots())),
	}
	c.observers = observers.New(roster{c}, cfg.Graphs, cfg.Encoder, cfg.Log, cfg.StateTrace)
	c.observers.Silent = cfg.SilentViewers
	c.projectiles = projectiles.New(projectiles.Config{
		Arena: projectileArena{c}, Observers: c.observers, Graphs: cfg.Graphs, Encoder: cfg.Encoder, Log: cfg.Log,
		Names: cfg.Names,
		Heal: func(healer projectiles.Player, centre Vec, radius, amount float64) {
			if h, ok := healer.(Combatant); ok {
				c.HealArea(h, centre, radius, amount)
			}
		},
		PetMaster: func(shooter projectiles.Player) (uint64, uint32, bool) {
			if m, ok := shooter.(petMaster); ok {
				return m.PetTeamWord(), m.PlayerEntity(), true
			}
			return 0, 0, false
		},
	})
	return c
}

// Projectiles are the predicted projectiles (leases for the owner's body create).
func (c *Combat) Projectiles() *projectiles.Projectiles { return c.projectiles }

// Observers are the other players' bodies' statescript for each client (the remote body creates hook in here).
func (c *Combat) Observers() *observers.Observers { return c.observers }

// roster and projectileArena are the match's players seen as the observers' and the projectiles' arenas.
type roster struct{ c *Combat }

func (r roster) Viewers() []observers.Viewer {
	players := r.c.cfg.Arena.Combatants()
	out := r.c.viewerRoom[:0]
	for _, p := range players {
		out = append(out, p)
	}
	clear(out[len(out):cap(out)]) // holds no player that left
	r.c.viewerRoom = out
	return out
}

func (r roster) Bodies() []observers.Body {
	players := r.c.cfg.Arena.Combatants()
	out := r.c.bodyRoom[:0]
	for _, p := range players {
		out = append(out, p)
	}
	out = append(out, r.c.cfg.Arena.Ghosts()...)
	clear(out[len(out):cap(out)]) // holds no body that went
	r.c.bodyRoom = out
	return out
}
func (r roster) Tick() int     { return r.c.cfg.Arena.Tick() }
func (r roster) Label() string { return r.c.cfg.Arena.Label() }

type projectileArena struct{ c *Combat }

func (a projectileArena) Players() []projectiles.Player {
	players := a.c.cfg.Arena.Combatants()
	out := make([]projectiles.Player, len(players))
	for i, p := range players {
		out[i] = p
	}
	return out
}
func (a projectileArena) Tick() int     { return a.c.cfg.Arena.Tick() }
func (a projectileArena) Label() string { return a.c.cfg.Arena.Label() }

// IsDead reports whether the player's body is dead.
func (c *Combat) IsDead(p Combatant) bool {
	if !p.HasBody() {
		return false
	}
	v := c.vitals[p.Body()]
	return v != nil && v.Dead()
}

// TakeOverRespawn puts a dead player on combat's own respawn timer, for when the graphs that were to respawn them
// (RespawnFromGraph) failed. It does nothing for a player who lives or waits on the timer already.
func (c *Combat) TakeOverRespawn(p Combatant) {
	if !c.IsDead(p) || slices.ContainsFunc(c.respawns, func(r respawn) bool { return r.player == p }) {
		return
	}
	c.respawns = append(c.respawns, respawn{when: c.now + c.cfg.Arena.RespawnSeconds(), player: p})
}

// CancelRespawn drops the player's waiting respawn: its death was undone (a resurrection), and a later death waits its own time.
func (c *Combat) CancelRespawn(p Combatant) {
	c.respawns = slices.DeleteFunc(c.respawns, func(r respawn) bool { return r.player == p })
}

// Spawned tells combat the player's client has the world: the game mode entity gets its UI graph (ModeFrame). While
// the heroes are assembled it goes with the countdown's frames instead. A player the running mode graph serves (ModeFromGraph:
// its full frame arrived) gets none here.
func (c *Combat) Spawned(p Combatant) {
	if m, ok := p.(interface{ ModeFromGraph() bool }); ok && m.ModeFromGraph() {
		return
	}
	if p.Connected() && !c.cfg.Arena.Assembling() {
		phaseState := PhaseState(c.cfg.Mode, c.cfg.Arena.RoundPhase())
		frame, err := ModeFrame(c.cfg.Encoder, c.cfg.Graphs, c.cfg.Mode, nil, p.ModeCMFD(), phaseState)
		if err != nil {
			c.cfg.Log.Warnf("[game] %s: the mode frame failed: %v", c.cfg.Arena.Label(), err)
			return
		}
		p.QueueModeFrame(frame)
	}
}

// forgetSpent drops what has run out by now, which reads as none from now on (now only grows): a body's hit reaction hold
// (reactToHit tests now < until) and the team pain with no damage or kill left (forgetPain). Bodies come and go, these stayed.
func (c *Combat) forgetSpent() {
	maps.DeleteFunc(c.reactedUntil, func(_ uint32, until float64) bool { return until <= c.now })
	c.forgetPain()
}

// ForgetParts drops the part damage (partHurt) of the bodies gone says are gone for good; the match tells its made entities'.
func (c *Combat) ForgetParts(gone func(entity uint32) bool) {
	maps.DeleteFunc(c.partsWorn, func(k partGroupKey, _ float64) bool { return gone(k.entity) })
	maps.DeleteFunc(c.partsBroken, func(k partGroupKey, _ bool) bool { return gone(k.entity) })
}

// ForgetVitals drops the health record of a body that is gone (the match calls it when it replaces a body).
func (c *Combat) ForgetVitals(entity uint32) {
	c.ForgetParts(func(e uint32) bool { return e == entity })
	delete(c.vitals, entity)
	c.vitalOrder = slices.DeleteFunc(c.vitalOrder, func(e uint32) bool { return e == entity })
}

// lastVolley is how a player's last volley flies.
type lastVolley struct {
	speed, gravity float64
	tick           int // the tick it was fired on (LastVolleyTick)
}

type weaponSound struct {
	at   Vec
	tick int
}

// LastWeaponSound identifies the body and position that produced a volley.
// Pet and player shots can share score credit, but have distinct sound origins.
func (c *Combat) LastWeaponSound(body uint32) (at Vec, tick int, ok bool) {
	s, ok := c.weaponSounds[body]
	return s.at, s.tick, ok
}

func (c *Combat) noteVolley(player uint32, f Flight) {
	if c.volleys == nil {
		c.volleys = map[uint32]lastVolley{}
	}
	c.volleys[player] = lastVolley{f.Speed, f.G(0), c.tick}
}

// LastVolley is how the volley the player fired last flies, as a filler's aim leads with it (match.ledPoint): its speed in m/s (0 for
// a hitscan, and before its first volley) and its gravity in m/s^2.
func (c *Combat) LastVolley(player uint32) (speed, gravity float64) {
	v := c.volleys[player]
	return v.speed, v.gravity
}

// LastVolleyTick is the tick the player fired its last volley on; false before its first. A filler hears gunfire by it (match.watchEvents).
func (c *Combat) LastVolleyTick(player uint32) (int, bool) {
	v, ok := c.volleys[player]
	return v.tick, ok
}

// Vitals is the health record of a body, nil when it has none yet.
func (c *Combat) Vitals(entity uint32) *Vitals { return c.vitals[entity] }

// KilledBy is what the client's STUConfigVarGetKiller (0xCF4680 -> 0xBCBF00) reads of an entity's health component: known false
// without one (no vitals), dead when its pools have a maximum and nothing left (|amount| <= 1.1920929e-07), and the player
// entity credited with the death (component 51 field 50, Vitals.KilledBy).
func (c *Combat) KilledBy(entity uint32) (killer uint32, dead, known bool) {
	v := c.vitals[entity]
	if v == nil {
		return 0, false, false
	}
	most, now := 0.0, 0.0
	for k := range v.Most {
		most += v.Most[k]
		now += v.Now[k]
	}
	return v.KilledBy, most != 0 && math.Abs(float64(float32(now))) <= 1.1920929e-07, true
}

// Update runs each tick: keep where the bodies are, fly the rockets, respawn, send health that changed. The other
// players' body frames go only on the ticks that send (frames).
func (c *Combat) Update(now float64, tick int, frames bool) {
	dt, first := now-c.now, c.now == 0
	c.now, c.tick = now, tick
	const soundLifetime = 2 / world.TickSeconds
	if tick%soundLifetime == 0 {
		maps.DeleteFunc(c.weaponSounds, func(_ uint32, s weaponSound) bool { return s.tick < tick-soundLifetime })
		c.forgetSpent()
	}
	if !first {
		c.fireUpdate(dt)
	}
	keep := func(t Target) {
		c.history[t.Entity] = kept(c.history[t.Entity], historyEntry{tick, t.Feet, t.Height, t.Eye, t.Yaw, t.Turn, t.Volumes})
	}
	list := c.appendTargets(c.updateTargets[:0]) // the two lists of the tick's own loops below, in room combat keeps
	for _, t := range list {
		keep(t)
	}
	made, keepsMade := c.cfg.Arena.(MadePlacer)
	var places []Target
	if keepsMade {
		places = made.MadePlaces()
		for _, t := range places {
			// A driven pet is a target too, and its entry carries the volumes a place has not.
			if h := c.history[t.Entity]; len(h) == 0 || h[len(h)-1].tick != tick {
				keep(t)
			}
		}
	}
	c.logFollowed()
	for _, r := range slices.Clone(c.rockets) {
		if r.framed {
			if !r.ranSince {
				r.target++ // a tick no command of its shooter's came in: the world's time flies it, in the shooter's frame domain
				c.flyTo(r)
			}
			r.ranSince = false // a command's frames it has flown already (StepShots)
			continue
		}
		c.fly(r)
	}
	c.sendHeldDealt(0)
	c.endStood()
	c.projectiles.Update(tick)
	if frames {
		c.observers.Update()
	}
	for _, r := range slices.Clone(c.respawns) {
		if now >= r.when {
			c.respawns = slices.DeleteFunc(c.respawns, func(x respawn) bool { return x == r })
			c.respawn(r)
		}
	}
	c.sendHealth()
	if c.current == nil {
		c.current = map[uint32]bool{}
	}
	current := c.current
	clear(current)
	list = c.appendTargets(list[:0])
	for _, t := range list {
		current[t.Entity] = true
	}
	clear(list) // holds no body past the tick
	c.updateTargets = list[:0]
	for _, pet := range c.pets() {
		current[pet.Entity()] = true // a pet keeps its health record while it stands
	}
	for _, t := range places {
		current[t.Entity] = true
	}
	for entity := range c.history {
		if !current[entity] {
			delete(c.history, entity)
		}
	}
	c.order = append(c.order[:0], c.vitalOrder...) // ForgetVitals takes from vitalOrder
	for _, entity := range c.order {
		if !current[entity] {
			c.ForgetVitals(entity)
		}
	}
	for key := range c.botShown {
		if !current[key[1]] {
			delete(c.botShown, key)
		}
	}
	c.forgetMadeThrough()
}

// VitalEntities lists the bodies that have a health record, in the order the records were made.
func (c *Combat) VitalEntities() []uint32 { return slices.Clone(c.vitalOrder) }

// PendingRespawns is the number of players and bots waiting to be made again.
func (c *Combat) PendingRespawns() int { return len(c.respawns) }
