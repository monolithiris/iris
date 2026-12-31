// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package correction builds the corrections of the owner's own body: the server's state of the body, sent to the
// player who moves it.
//
// The owner's client moves its own body itself and keeps the state it predicted for each command frame (64 of them,
// mover +0x1580). A movement record on ch3 for the body it possesses goes to two places: first among that body's newest server states
// (component 0x1C's ring A) when its frame is above the newest one's there (0x7CA7CF..0x7CA7E7, unsigned;
// the create puts the first state there, so the create's tick has to be the present one: match.ownBodyCreate), then
// to its player's component 59 (0x7CA8AC): when comp59+0x3E0 <= the record's frame, the state is copied to
// comp59+0x70 and +0x3E0 = frame + 1. On its next tick (0x7FF660) the client takes its
// predicted state of that same frame (history vt+0x60 and vt+0x58, the frame checked at 0x7FFA0D) and compares
// the two with 0xC63E00 in mode 2: every field exactly (flags, frames, throttles, gravity, spring steps and
// speed, pitch, angles, position, velocity, +832), all but +384, and a turn state's rate +208 when flag 0x40 is set,
// so a steered body's records carry it. Equal: nothing happens but the bookkeeping
// (0xBBE870 drops mods that ended before it) and +0x3E0 = 0. Different, or no prediction of that frame:
// comp59+0x60 = 1 and the client puts its body in the server's state and runs its later commands again.
//
// So a record must carry the state after the tick of command frame F with frame = F, and F must not be after the
// packet frame (the record's frame is the packet frame minus an unsigned count, 0xC66DFE). The client numbers
// its command frames like our packet frames: whenever a packet frame passes its own frame it jumps to that frame plus
// a lead of at most 16 (0x7CAF7A..0x7CB296). The server runs the commands as they come, often before
// their frame is the server's tick, so it sends the newest state whose frame is not after the packet frame and that
// it did not send yet, one per frame. Retail sent the local body a ch3 record in every frame (OW2 traffic).
//
// What the client does with a different state (0x800390, 0x7FFD80, 0xC6DF20): when its body's +12
// (a discontinuity counter, 0 in our records and in the body's create) equals the server's, it puts the body in the
// server's state and runs the commands after F again, from the window it keeps for sending them (comp59+0xAF0, at
// most 32 frames); else it takes the server's state with no replay. It keeps only the commands from ack - 1 on
// (0x7CAF4F -> 0xC2D6E0), and a frame it no longer has runs with its oldest command (0xC2D586). So
// while it corrects, the ack stays at most two past the newest record (CommandAck). The spring offsets themselves
// (+44, +48) are not sent: the decoded state has them at 0 (0xC65EC0) and the body takes them so
// (0xC3AC10), so after a correction the client's spring starts again from 0 while ours goes on (a few more
// corrections on stairs and slopes, unverified).
//
// Only for a body whose statescript the server runs: the mods it has on change the mover (Sprint), and a body whose
// abilities move it in ways the server does not know would be pulled back by every record. So the owner is corrected only
// while a movement only the server runs moves the body (driver.BodyScript.ServerMoves): the client's own prediction cannot
// include it. Otherwise the client keeps its own prediction of its body, whatever its hero: no hero is corrected for its kit
// (the owner's decision, docs/DECISIONS.md D44). ServerMoves holds too while an evaluation of the body read a choice of the
// client that nothing it sends tells the server (an undecided apply frame: driver.BodyWorld.AppliedAt, the decision's one other
// case, after LeSqueed's vm-casc-parser commit 9dc94f71), until the client has a chunk built after it.
//
// That is the default mode (ModeServer): on a local server any difference between the server's mover and the client's
// prediction stays in sight. A server played over a network runs ModeAlways: the owner gets its body's state in every frame,
// as retail did, so a command lost or late puts the client back on the server's body; a record equal to the client's
// prediction does nothing. The client addresses above are RVAs of the 1.74 dump (base client routine), each read again
// there (the record gate 0x7CA7CF..0x7CA7E7 over 0x7947E0 and its jump to 0x7CA8AC, the frame check 0x7FFA0D before the
// mode-2 compare 0xC63E00).
package correction

import (
	"sync/atomic"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/world"
)

// AckLead: the client keeps the commands from ack - 1 on; a replay needs them from the record's frame + 1.
const AckLead = 2

// Mode is when the owner gets its own body's state: the value of bodyscript.EnvCorrection.
type Mode string

// The modes.
const (
	// ModeServer: only while a movement the client cannot predict moves the body (the default).
	ModeServer Mode = "server"
	// ModeAlways: in every frame (a server played over a network).
	ModeAlways Mode = "always"
	// ModeOff: never.
	ModeOff Mode = "off"
)

// Modes are the modes, the default first.
var Modes = []Mode{ModeServer, ModeAlways, ModeOff}

// ParseMode is the mode a word names ("" is the default); ok is false for a word that names none.
func ParseMode(word string) (Mode, bool) {
	if word == "" {
		return ModeServer, true
	}
	for _, m := range Modes {
		if Mode(word) == m {
			return m, true
		}
	}
	return ModeServer, false
}

// Corrector decides which bodies are corrected and builds the records.
type Corrector struct {
	// Enabled is false when the owner never gets its own body's state (each client then keeps its own).
	Enabled  bool
	Settings *bodyscript.Settings
	// Warnf reports a value of bodyscript.EnvCorrection that names no mode (nil: not reported).
	Warnf func(format string, args ...any)

	refused atomic.Pointer[string] // the last refused value reported
}

// New returns a Corrector that is on.
func New(settings *bodyscript.Settings) *Corrector {
	return &Corrector{Enabled: true, Settings: settings}
}

// Mode is the mode the switch sets now. A value that names no mode is the default, and is reported once.
func (c *Corrector) Mode() Mode {
	if c.Settings == nil {
		return ModeServer
	}
	word := c.Settings.Get(bodyscript.EnvCorrection, "")
	m, ok := ParseMode(word)
	if !ok {
		if last := c.refused.Swap(&word); (last == nil || *last != word) && c.Warnf != nil {
			c.Warnf("correction: %s=%q names no mode (server, always or off); the default %s runs", bodyscript.EnvCorrection, word, ModeServer)
		}
	}
	return m
}

// SnapshotFor is the newest state of a command frame not after packet frame tick that was not sent yet.
func SnapshotFor(m *mover.Mover, tick int) (mover.Snapshot, bool) {
	history := m.History()
	for i := len(history) - 1; i >= 0; i-- {
		s := history[i]
		if s.Frame <= tick {
			if !m.HasCorrected || s.Frame > m.Corrected {
				return s, true
			}
			return mover.Snapshot{}, false
		}
	}
	return mover.Snapshot{}, false
}

// InputFrame is a state's input frame as its record carries it: nil for the state's own frame (+34 and +35 are then +32 and +33).
func InputFrame(s *mover.Snapshot) *int {
	switch {
	case !s.HasInput:
		return world.FramePtr(world.NoInput)
	case s.InputFrame == s.Frame:
		return nil
	}
	return world.FramePtr(s.InputFrame)
}

// Movement is the record's state: the mover's snapshot at its own frame.
func Movement(s mover.Snapshot) *world.Movement {
	var crouch *int
	if s.HasCrouchEnd {
		crouch = world.FramePtr(s.CrouchEnd)
	}
	// The state is in the world frame (WorldFrameFlag), so the velocity and the yaw are the world's whether or not the body has a parent; only the place
	// is kept in the parent's frame.
	position := s.Position
	var parent *world.Parent
	if s.Parent != 0 {
		position = s.Local
		parent = &world.Parent{Entity: s.Parent, Key: s.ParentSub}
	}
	return &world.Movement{
		Parent:   parent,
		Position: position, Yaw: s.Yaw, Pitch: s.Pitch, Velocity: s.Velocity, Flags: uint32(s.Flags) | WorldFrameFlag,
		Throttles: s.Throttles, InputFrame: InputFrame(&s), InputThrottles: s.InputThrottles, AirTicks: s.AirTicks,
		Gravity: s.Gravity, Frame: world.FramePtr(s.Frame), CrouchFrame: crouch, Spring: s.Spring,
		SpringSpeed: s.SpringSpeed, Fall: s.Fall, Climb: s.Climb, Ledge: s.Ledge, Pull: s.Pull, Rolling: s.Rolling, Rope: s.Rope, SteerRate: s.SteerRate, Break: s.Break,
	}
}

// WorldFrameFlag is the client's mover flag 0x1000000 (state +0 bit 24, projectiles.KeepRotation). With it the client keeps the orientation and the
// velocity of the state in the world: its world-orientation getter (0xC62760) returns the stored quaternion without the parent's, and its velocity
// getter and setter (0xC63D60, 0xC66A70) pass the velocity through without the parent's matrix and velocity. The place stays in the parent's
// frame. Without the flag the client keeps both in the parent's frame but does not convert the orientation when the parent changes (the beta did),
// so for the tick after a change the view is the aim turned by the carrier's rotation: the camera flash on boarding or leaving a lift or the cart.
// The client copies the flags of a state it is given and its own steps do not clear this one, so every state of the owner's body carries it and the
// client's prediction agrees with the records (docs/MAP-OBJECTS.md, "The world-frame flag": read and measured by the source, not seen in a run here).
const WorldFrameFlag = 0x01000000

// Player is what the corrections read of a player; the match's player implements it.
type Player interface {
	// HasBody says whether the player has a body (not before the first pick).
	HasBody() bool
	// CreateArrived says whether the server runs the body's statescript and the client acknowledged the body's
	// create.
	CreateArrived() bool
	// Mover is the mover of the body the player's client predicts: their own, or the pet's their controls drive.
	Mover() *mover.Mover
	// Body is that body's entity id.
	Body() uint32
	// LastCommandFrame is the newest command frame the server has from the client, 0 before the first.
	LastCommandFrame() int
	// ServerMoves says that a movement only the server runs moves the body the client predicts (driver.BodyScript.ServerMoves):
	// the client's own prediction cannot include it, so the owner gets the body's state while it lasts, whatever its hero.
	ServerMoves() bool
	// ServerMovedUntil is the command frame after the last one a server-only movement moved the body in (0: none): the frame
	// in which the changes of its end act (driver.BodyScript.ServerMovedUntil).
	ServerMovedUntil() int
}

// Correcting reports whether the player's own body gets its records: the server runs its statescript, the client has the
// body, and a server-only movement moves it now, or the owner has not yet had the record of the frame after the last frame it
// moved the body in (Player.ServerMovedUntil), or the newest record sent to the owner still carries a turn or pull.
//
// The records go on past a server-moved state's end until one without the turn state's flag (mover.Steering, 0x40) went: a
// client whose newest record of its own body is a steered state keeps its view's yaw on the body's after the turn state ended
// in its own prediction (the mouse turns nothing, the pitch is free), until another record of its body comes. MEASURED, the
// 2026-10-14 20:08 session (body 0x24, a charge, graph 0x7D): the pin marker (0x7D state 2) ended at server frame 4828 and the
// owner's records stopped with the frame of 4828, whose state still had the flag (the charge's second turn state, 0x7D state
// 7 n21, ran to 4841); at the pin's end (4829) the client's command took the body's yaw and pitch (-792, 0); its own states
// lost the flag at 4845, yet its commands kept the yaw -792 for 2637 frames while the pitch changed 395 times. In the 18:55
// session the charge's pin ended with no record of the owner (the ring held the create's state, no flag) and the yaw turned
// at once. HYPOTHESIS: the client's view reads the flag of the newest server state of its body (comp59's copy, +0x70); not
// read in the code yet (gap-correction-per-state). Refuted if a charge whose last record has no flag still freezes the yaw.
//
// ModeAlways corrects in every frame and ModeOff never; the rule above is ModeServer's. After LeSqueed's vm-casc-parser
// commit c6a7e5c6.
func (c *Corrector) Correcting(p Player) bool {
	if !c.Enabled || !p.HasBody() || !p.CreateArrived() {
		return false
	}
	switch c.Mode() {
	case ModeOff:
		return false
	case ModeAlways:
		return true
	}
	if p.ServerMoves() {
		return true
	}
	m := p.Mover()
	if m == nil || !m.HasCorrected {
		return false
	}
	// the records go on until the one of the frame after the server's movement went: the changes its end makes act there,
	// and the commands run ahead of the tick, so the end's acknowledgement alone stops them before that frame is due
	return m.Corrected < p.ServerMovedUntil() || m.CorrectedSteering || m.CorrectedPull
}

// OwnRecord is this frame's record of the player's own body, if it gets one. It marks the state as sent. A flight
// of the body's script (a MoveTo: a dash) is corrected like any other movement: the server's flight
// follows the client's rules (nodes.moveTo), and holding the records back during it looked worse in the game.
func (c *Corrector) OwnRecord(p Player, tick int) *world.EntityUpdate {
	if !c.Correcting(p) {
		return nil
	}
	s, ok := SnapshotFor(p.Mover(), tick)
	if !ok {
		return nil
	}
	return c.record(p, s)
}

// record marks the state as sent and is its record, nil when it is not sent.
func (c *Corrector) record(p Player, s mover.Snapshot) *world.EntityUpdate {
	m := p.Mover()
	m.Corrected, m.HasCorrected = s.Frame, true
	if s.Unsure {
		// The client may have stepped it either way: a record would put back the half that took the other (mover.Snapshot).
		// Marked sent all the same, as below: the next record compares a frame the two agree on.
		return nil
	}
	// A pull release must reach the owner even when the victim lands beside another character: CorrectedPull marks a pull the
	// server moved (Halt!'s victim), which the owner's client cannot end itself. A pull the client predicts, its own ability's
	// flight (Seismic Slam's dive), ends there too, and its landing beside a character keeps the client's own prediction.
	pulled := s.Flags&world.PulledFlag != 0
	releasesPull := m.CorrectedPull && !pulled
	if s.NearBody && !releasesPull && !p.ServerMoves() && c.Mode() == ModeAlways {
		// Next to another character the client keeps its own prediction: it posed that body a few millimetres from where the
		// server poses it, so the two contacts differ by a millimetre and each record replayed its commands (LIVE 2026-11-07,
		// Moira against moving Retribution units at 150 ms: 112 corrections of 1-2 mm and 0.003 m/s, 2083 script rollbacks).
		// Marked sent all the same, so the ack goes on; the first record after the contact puts the client back on the server.
		return nil
	}
	m.CorrectedSteering = s.Flags&mover.Steering != 0
	m.CorrectedPull = pulled && (p.ServerMoves() || s.Frame <= p.ServerMovedUntil())
	update := world.NewEntityUpdate(p.Body())
	update.Movement = Movement(s)
	return update
}

// CommandAck is the command ack of a frame: the newest command frame the server has (the client stops sending the
// ones before it), but while the owner gets records at most AckLead past the newest one sent, so that the client
// still has the commands a correction runs again.
func (c *Corrector) CommandAck(p Player, tick int) int {
	newest := p.LastCommandFrame()
	if newest == 0 {
		newest = tick
	}
	m := p.Mover()
	if !m.HasCorrected || !c.Correcting(p) {
		return newest
	}
	return min(newest, m.Corrected+AckLead)
}
