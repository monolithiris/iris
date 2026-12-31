// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package eventlog is the compact event log the feature matrix (tools/matrix.py, tools/matrix_batch.py) checks a run's server log with:
// one "matrix: ..." line per ability begin and end, cooldown start, damage and heal. It is off unless OW_MATRIX_LOG=1 when
// the server starts (the lines come every frame a beam deals damage); a match points Sink at its log.
package eventlog

import (
	"fmt"
	"math"
	"os"
	"sync"
	"time"
)

// On is whether the lines are written (OW_MATRIX_LOG=1).
var On = os.Getenv("OW_MATRIX_LOG") == "1"

// Rays is whether a hitscan shot's lines carry everything (OW_MATRIX_RAYS=1 with OW_MATRIX_LOG=1): each enemy's rewound track
// and hit volumes and the hits at each view shift. Without it a shot writes its ray line alone, with the nearest gaps at a
// coarser step: the full lines took the server over 100 ms a tick for D.Va's volleys in a live game (2026-11-05).
var Rays = On && os.Getenv("OW_MATRIX_RAYS") == "1"

var (
	mu   sync.Mutex
	sink func(line string)
)

// SetSink sends the lines to f (nil: nowhere).
func SetSink(f func(line string)) {
	mu.Lock()
	sink = f
	mu.Unlock()
}

// Logf writes one "matrix: " line when the log is on and has a sink.
func Logf(format string, args ...any) {
	if !On {
		return
	}
	mu.Lock()
	f := sink
	mu.Unlock()
	if f != nil {
		f("matrix: " + fmt.Sprintf(format, args...))
	}
}

// AbilityBegan is an ability state's begin of its run: the logical button that starts it, its graph and node, and what
// in its data can end the run (ends: run = a running subgraph, stop = a stop button, hold = a hold button, plug = the
// stop plug is linked; none of them = "bare": a press starts it and nothing in its node stops it) and cool: what counts
// its uses (cooldown = m_out_CooldownVar, charges = m_forCode_ChargeVar, none). The matrix checker asks an end and a cooldown only
// of the abilities whose data has them. entity is the one whose graph runs it: a run on a made entity that goes (D.Va's
// Self-Destruct 0xB2F n0 on the mech) ends with it, with no end line (entities.Set.remove stops no state).
func AbilityBegan(button, graph, node int, ends, cool string, entity uint32) {
	Logf("ability begin button=%d graph=%X node=%d ends=%s cool=%s entity=%d", button, graph, node, ends, cool, entity)
}

// AbilityMoved is how far the body's feet went over the ground (horizontal metres) and up during an ability's run, written just
// before its end: a dash that stops short of its data's distance (Swift Strike 15 m) shows here (gd1).
func AbilityMoved(button int, meters, rise float64) {
	Logf("ability moved button=%d meters=%.3f rise=%.3f", button, meters, rise)
}

// AbilityPlace is where the body's feet were at an ability's run's begin and end (with AbilityMoved), so a row can put a
// bot on the landing spot of a dash or a slam.
func AbilityPlace(button int, from, to [3]float64) {
	Logf("ability place button=%d from=%.2f,%.2f,%.2f to=%.2f,%.2f,%.2f", button, from[0], from[1], from[2], to[0], to[1], to[2])
}

// View is the owner's view of a command frame when it changed since the last line: the command's yaw and pitch in the
// wire's units (65536 = a full turn, as commands.Command carries them) and in degrees, and the body's feet then. A row's
// mouse step (autotest my=/mx=) shows as a run of these lines: the sign and size of a step per frame can be read off them.
func View(frame, yaw, pitch int, at [3]float64) {
	Logf("view frame=%d yaw=%d pitch=%d yawdeg=%.2f pitchdeg=%.2f at=%.2f,%.2f,%.2f", frame, yaw, pitch,
		float64(yaw)*360/65536, float64(pitch)*360/65536, at[0], at[1], at[2])
}

// Probe is the capsule probe's verdict (Translocator 0xC19 n17, STUStatescriptStateTrackLastValidatedPosition): the probe point P (the beacon's place), the
// step that decided (free, upray, downray, overlap; +sphere = push-out forbidden; +pushout-refused, +pushed, +retest-blocked;
// none = no collision asked), found (#1598) and the place (#2478). when = tick (the verdict changed) or end (the state ended).
func Probe(when, step string, found bool, at, place [3]float64) {
	Logf("probe %s step=%s found=%v at=%.3f,%.3f,%.3f place=%.3f,%.3f,%.3f", when, step, found, at[0], at[1], at[2], place[0], place[1], place[2])
}

// UltimateSpent is a body's ultimate charge (#342e) falling from its cost or more to under it in one frame: the ultimate was
// cast. An ultimate whose graph has no Ability state (Death Blossom 0x44: a LogicalButton n1 and a Stack n2) logs no ability
// begin, so this line is what shows its cast.
func UltimateSpent(entity uint32, charge, cost float64) {
	Logf("ultimate spent entity=%d charge=%.1f cost=%.1f", entity, charge, cost)
}

// Moved is a movement of the owner's body the server's mover made that no Ability state logs (a movement passive: a jump in
// the air, a glide, a wall ride, a slam): kind take-off (feet left the ground, up speed vy), air-jump (the up speed rose by
// more than a jump's worth in the air), air-hold (frames in the air under less than half of free fall's pull, not on a wall: a glide, a hover),
// wall (the climb block took a wall), fast-drop (falling faster than a fall from a jump reaches), fast (over the ground faster
// than a run or a roll goes). frame is the command frame; value the speed that showed it (frames for slow-fall).
func Moved(kind string, frame int, value float64) {
	Logf("move %s frame=%d value=%.2f", kind, frame, value)
}

// OwnKnock is a push (a knockback, mover.Knock) that began in the owner's body's step of command frame frame. Its owner's
// client computes no push (mover/knock.go's KnockedUntil), so it predicts that frame and the next without the push and
// takes the server's record: one move_mismatch row (D.Va's eject, 0x26A n18, live 2026-11-17 at 37255 and 43893). The desync
// judge (tools/desync.py) leaves the rows of those two frames out.
func OwnKnock(frame int) { Logf("own knock frame=%d", frame) }

// TestTeleport is a test command's teleport of the owner's body (Match.Teleport) after command frame frame, the last the
// server had: the client cannot predict the put, so its frames just after it differ from the server's records (the desync
// judge, tools/desync.py, leaves them out: no game puts a body so).
func TestTeleport(frame int) { Logf("test teleport frame=%d", frame) }

// RewindLanding is the command frame from which a rewind's hold pins the body on its landing (mover.held: the hold's second
// half). The owner's client takes that correction on its mover while its rewinder draws the body along the ring (live
// 2026-11-18, Tracer's Recall), so the desync judge (tools/desync_visible.py) leaves it out.
func RewindLanding(frame int) { Logf("rewind landing frame=%d", frame) }

// OwnBody is component 44 telling the owner's client, after command frame frame (the last the server had), which entity its
// controls drive: a hero pick or respawn's new body, a pet the controls go to, the body they come back to. The client has no
// prediction of a body it did not drive, so the frame its controls change is a move_noprediction row (live 2026-11-17: 340
// rows, one at each matrix row's hero pick); the desync judge (tools/desync.py) leaves out those of a change of entity.
func OwnBody(frame int, entity uint32) { Logf("own body frame=%d entity=%08X", frame, entity) }

// AbilityEnded is the end of an ability's run.
func AbilityEnded(button int) { Logf("ability end button=%d", button) }

// CooldownStarted is a write of an ability's cooldown variable that starts a cooldown of seconds.
func CooldownStarted(button int, seconds float64) {
	Logf("cooldown start button=%d seconds=%.3f", button, seconds)
}

// Damaged is a hit the pools of a body lost amount to (amount > 0 only), with who dealt it and who took it: from and to are
// "client" (a player with a game client: the tester), "bot" (a hero bot or a training bot), "pet" (a body pet) or "object" (a
// made entity: a turret, a barrier), by and on the entities.
func Damaged(amount float64, from string, by uint32, to string, on uint32) {
	if amount > 0 {
		Logf("damage amount=%.2f from=%s by=%d to=%s on=%d", amount, from, by, to, on)
	}
}

// Launched is a player's projectile volley as it leaves: its definition, speed (m/s) and gravity (m/s^2), to hold against the
// client's flight of the confirmed entity (matrix.py).
func Launched(definition uint64, speed, gravity float64) {
	Logf("projectile launch definition=%X speed=%.3f gravity=%.3f", definition&0xFFFF, speed, gravity)
}

// VolleyBegan is a weapon volley state's begin (WeaponVolley.OnEnter): a primary or secondary weapon fired, which is no
// Ability state and so logs no ability begin.
func VolleyBegan(volleys int) { Logf("volley begin count=%d", volleys) }

// Held is a change of the owner's server_position state (the pin marker STUStatescriptStateSuppressMovementPrediction, the rewinder STUStatescriptStateHistoryRewinder: the client
// holds the body and keeps no predicted mover record, ds7) between owner chunks: an end of from and a begin of to ("" = none)
// at command frame frame, the client's frame numbering, so a desync log's rows can be matched to it (move_noprediction
// inside a held window is expected).
func Held(from, to string, frame int) {
	if from != "" {
		Logf("held end class=%s frame=%d", from, frame)
	}
	if to != "" {
		Logf("held begin class=%s frame=%d", to, frame)
	}
}

// HeldEndUnpredicted marks the held end of class at frame (Held) as one the owner's client does not run itself: a server-only
// node caused it (Rocket Punch's hit, 0xD06 n166 aborting n10). The client's state end (STUStatescriptStateSuppressMovementPrediction slot 24,
// ) takes the pin off only when it applies the chunk that carries the end, so its frames before that have no record
// (move_noprediction) like the window's own.
func HeldEndUnpredicted(class string, frame int) {
	Logf("held end unpredicted class=%s frame=%d", class, frame)
}

// ServerOnlyMoved is a command frame whose tick ran a server-only mod or velocity operation of the owner's body (Rocket
// Punch's drive, 0xD06 n76/n80), one the client never has. Its owner's client predicts such a frame only by its replay after
// a record it takes with its pin off, so the desync judge
// (tools/desync.py replayed_unpinned) takes a move_mismatch of such a frame inside a held window as that replay.
func ServerOnlyMoved(frame int) { Logf("server-only move frame=%d", frame) }

// Withheld is a networked state the server runs but does not send from frame on: a polled switch whose condition read a
// native the server cannot answer as the client does (driver.TrustedNative), so the owner's client keeps its own answer. The
// desync judge (tools/desync_visible.py) takes its on/off rows, whose server side reads off, as no desync.
func Withheld(frame, graph, state int, native string) {
	Logf("withheld state frame=%d graph=%04X state=%d native=%s", frame, graph, state, native)
}

// ServerPlug is a plug the server takes that the owner's client never follows itself (a placement's verdict: PlacementAim
// STUStatescriptStateFindGround's found/not-found, ValidatePlacement STUStatescriptStateValidatePlacement's valid/invalid). The states it begins or ends change on
// the client only when the chunk of the frame comes, so the desync judge (tools/desync_visible.py) takes their on/off rows
// of that frame as the server's.
func ServerPlug(frame, graph, node int) {
	Logf("server plug frame=%d graph=%04X node=%d", frame, graph, node)
}

// ServerEnd is a state the owner's client runs that a server-only node aborted (runtime.Component.TakeServerCause: Doomfist's
// 0xD06 n10, aborted by the filter check n161). The client never runs the node, so the state ends on it only when the chunk
// of the frame comes; the desync judge (tools/desync_visible.py) takes that state's on/off rows of the frame as the server's.
func ServerEnd(frame, graph, node int) {
	Logf("server end frame=%d graph=%04X node=%d", frame, graph, node)
}

// Unfilled is an instance variable the client's shadow table lacks since its entity turned local (driver BodyScript.Own, the
// first owner frame), which every correction carries (unfilledVars); Filled is its leaving the list. The carry alone does not
// fill the table, so the client's first predicted write of it undoes to no value until a write of the server's gives it: the
// desync judge (tools/desync_visible.py) takes a row where the client holds none of it and the server a value, between the
// two lines, as the table's (live 2026-11-20 DVa_primary 3444, 0x50A #350 after the mech's take).
func Unfilled(frame, inst, id int) { Logf("unfilled var frame=%d inst=%d var=%d", frame, inst, id) }

// Filled is a variable leaving the unfilled list (Unfilled): a correction gave it for a write, or it has no value or instance.
func Filled(frame, inst, id int) { Logf("filled var frame=%d inst=%d var=%d", frame, inst, id) }

// OwnRecord is a record of the owner's own body sent with its command frame (correction.Corrector.OwnRecord): one a tick, of the
// newest frame not after it, so a frame whose command ran in a tick with a later one has none. The desync judge
// (tools/desync.py suppressed_windows) runs a held window across such frames: the client compares only the record it keeps, so
// they give no row though its pin is on.
func OwnRecord(frame int) { Logf("own record frame=%d", frame) }

// Healed is a heal that gave amount (amount > 0 only).
func Healed(amount float64) {
	if amount > 0 {
		Logf("heal amount=%.2f", amount)
	}
}

// MadePool is a made entity's pools growing to most (a HealthPool began on it: a barrier, a turret), so the checker can
// tell an entity that took at least its pools in damage ("damage ... to=object on=entity") and never died.
func MadePool(entity uint32, definition uint64, most float64) {
	Logf("made pool entity=%d def=%X most=%.2f", entity, definition, most)
}

// MadeDied is a made entity whose pools are empty dying: its graphs read its dead var (0x1DE) from now on, which breaks
// a barrier (Brigitte's 0x0EE4 n45, Reinhardt's 0x0096 n0).
func MadeDied(entity uint32, definition uint64) {
	Logf("made died entity=%d def=%X", entity, definition)
}

// Place is a made entity's place once a second as one client has it (MadePlace): the server's place, the place of the last
// movement record the client was sent (Drawn; Sent false when none went), and its master's place (Master 0: none).
type Place struct {
	Entity     uint32
	Definition uint64
	Viewer     int
	At, Drawn  [3]float64
	Sent       bool
	HeldBy     uint32 // the last record is held by this entity: Drawn is local to it, not a world place (0: world space)
	Master     uint32
	MasterAt   [3]float64
}

// MadePlace is a made entity's place line: "lag" is how far the client's last record is from the server's place (a barrier
// drawn where it was raised while its holder walks on shows a growing lag), "held" its distance from its master.
func MadePlace(p Place) {
	lag, held := -1.0, -1.0
	if p.Sent && p.HeldBy == 0 {
		lag = dist3(p.At, p.Drawn)
	}
	if p.Master != 0 {
		held = dist3(p.At, p.MasterAt)
	}
	Logf("made place entity=%d def=%X viewer=%d at=%.2f,%.2f,%.2f lag=%.2f held_by=%d master=%d held=%.2f",
		p.Entity, p.Definition, p.Viewer, p.At[0], p.At[1], p.At[2], lag, p.HeldBy, p.Master, held)
}

func dist3(a, b [3]float64) float64 {
	x, y, z := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return math.Sqrt(x*x + y*y + z*z)
}

// MadeGone is a made entity leaving the world, and why.
func MadeGone(entity uint32, definition uint64, why string) {
	Logf("made gone entity=%d def=%X why=%q", entity, definition, why)
}

// PetCreate is the create of an entity whose definition holds a pet component: its definition, the team word (component 26)
// and the pet master (component 72) the create carries. A create without them leaves the entity teamless on the client (its
// effects take no ally/enemy colour), which the line shows as "team=none" / "master=none".
func PetCreate(definition uint64, components []PetComponent) {
	team, master := "none", "none"
	for _, c := range components {
		switch c.Index {
		case 26:
			team = fmt.Sprintf("%#x", c.Value)
		case 72:
			master = fmt.Sprintf("%08X", c.Value)
		}
	}
	Logf("pet create definition=%016X team=%s master=%s", definition, team, master)
}

// PetComponent is one component of a pet's create as PetCreate reads it: its index and its first value.
type PetComponent struct {
	Index int
	Value any
}

// ScriptOnOther is a PlayScript (STUStatescriptActionPlayScript) whose launch made an instance of graph on another entity
// than the launching one (df5: Rising Uppercut 0xDD8 n22 starts the stun 0xE7D on the hit foe), or a new aura instance
// (runtime.Component.ApplyAura; by is the sender). The checker compares these
// "script on other entity" lines with the instances the client's DLL log shows it made on entities other than the player's,
// so an effect on an enemy that never reaches the client is flagged. A launch on the launching entity itself writes a "script
// on own entity" line instead: the checker takes the graphs an entity's own graphs launch there as server-started (EMP's
// 0xB32 n6 starts 0xB1F on the hacked bot).
func ScriptOnOther(graph int, by, on uint32) {
	if by != on {
		Logf("script on other entity graph=%X by=%d on=%d", graph, by, on)
	} else {
		Logf("script on own entity graph=%X on=%d", graph, on)
	}
}

// Knocked is a graph package's push on a body as the server reads its record (combat.Knockback, the fields of the client's
// ): the push away (m_knockbackLateralImpulse), the lift (m_knockbackVerticalScalar), the vertical speed floor (m_knockbackMinVerticalImpulse, -FLT_MAX unset) and the
// centre. Rising Uppercut's 0xDD8 n17 names 7 and 14 x #10958, so #10958 reads off push/7 = minup/14 (df6).
func Knocked(on uint32, push, lift, minUp float64, centre [3]float64) {
	Logf("knock on=%d push=%.3f lift=%.3f minup=%.3f centre=%.2f,%.2f,%.2f", on, push, lift, minUp, centre[0], centre[1], centre[2])
}

// KnockVelocity is the velocity a push gives the body when its mover takes it (mover.KnockFrom), from the feet then.
func KnockVelocity(on uint32, feet, v [3]float64) {
	Logf("knock velocity on=%d feet=%.2f,%.2f,%.2f v=%.3f,%.3f,%.3f", on, feet[0], feet[1], feet[2], v[0], v[1], v[2])
}

// Followed is a pushed body's feet and velocity on a server tick for a second after the push (df6: the bot's flight after an
// Uppercut against its data).
func Followed(on uint32, tick int, feet, v [3]float64) {
	Logf("knock follow on=%d tick=%d feet=%.3f,%.3f,%.3f v=%.3f,%.3f,%.3f", on, tick, feet[0], feet[1], feet[2], v[0], v[1], v[2])
}

// bonePointLast is when each (entity, node) last wrote a BonePoint line.
var bonePointLast sync.Map

// BonePoint is the server's point of a bone (or hard point) of an entity's model, at most every 250 ms per (entity, node):
// the clip it posed, the point in the model's frame and in the world. The DLL's "bonepos:" line (dll/probes/bonepos.h) is the
// client's point of the same bone.
func BonePoint(entity uint32, node, clip uint64, model, world [3]float64) {
	if !On {
		return
	}
	key := uint64(entity)<<32 ^ node
	now := time.Now()
	if last, ok := bonePointLast.Load(key); ok && now.Sub(last.(time.Time)) < 250*time.Millisecond {
		return
	}
	bonePointLast.Store(key, now)
	Logf("bone point entity=%d node=%X clip=%X model=%.3f,%.3f,%.3f world=%.3f,%.3f,%.3f",
		entity, node, clip, model[0], model[1], model[2], world[0], world[1], world[2])
}
