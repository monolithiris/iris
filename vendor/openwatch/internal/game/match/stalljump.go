// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
)

// The stall hop's numbers come from a clip the user gave as the look to match (2026-11-24, zWPjmVCRyhSI9jLkLfgoDQ.mp4: Doomfist
// with 525 health, so Overwatch 2, wedged in the hollow top of a pillar on Paris), measured at 60 frames a second. The body is
// still from 7.05 s and hops at 9.49 s (2.4 s). It is in the air 1.06 s and rises about 2.4 m: the pillar top looks 2.5 times
// smaller from the apex than from the eye's 1.6 m, and 1.06 s at gravity 17.5 gives 9.24 m/s and 2.44 m. It lands back where
// it was, to the pixel: the hop goes straight up. Before the clip, the user's description of OW1's (2026-11-23): only once the
// body has stopped moving completely; every hop the same. Overwatch 2 forum bug reports name an "automatic hero eject feature"
// that fires "at regular intervals" (New Junk City 2024-11-14; Water College 2025-12-18, out "after five auto-eject attempts").
const (
	stallSteps = 2_400_000 / int(retailQuanta) // commands (2.4 s) a body stays still before it hops
	stallStill = 0.01                          // m/s: a speed under it after a step is no motion (a wedged body's is 0)
	stallHop   = 1.54                          // the hop's speed up, in the body's jump speeds: 9.24 m/s for a 6 m/s jump
)

// stallJump hops a body out of a stall spot: a place where it stays in the air with only gravity and its own keys to move it,
// and does not move at all (wedged between steep slopes, where it can neither fall nor jump: the move leaves it no velocity, and
// its place only jitters by the float rounding). After stallSteps such commands it gets a push straight up of stallHop jump
// speeds, which its client takes from the body's movement record (mover/knock.go). It falls back into the spot unless its
// keys steer it out in the air, and hops again after stallSteps more. OW1 does this (user, 2026-11-23) on its server: the
// 1.74 client has none of it (mover_jump 's one caller is the jump key in; the probe's face keeps one
// normal, so a steep crease is no ground) and no hero graph has one (the one capsule interference state,
// STUStatescriptStateCharacterMoverInterference, is in 0x157D and 0x158E, played by entity 0x26F0 alone).
// shortcut: in the air only (a body on the ground can jump itself, and walking into a wall is no stall); extend it to the ground
// when a grounded stall spot is found.
func (m *Match) stallJump(p *Player, mv *mover.Mover, script *driver.BodyScript, frame int) {
	v := mv.Velocity
	if !mayStall(mv, script, frame) || v[0]*v[0]+v[1]*v[1]+v[2]*v[2] >= stallStill*stallStill {
		p.stallSteps = 0
		return
	}
	if p.stallSteps++; p.stallSteps < stallSteps {
		return
	}
	p.stallSteps = 0
	push := [3]float64{0, stallHop * mv.Values().JumpSpeed, 0}
	mv.Knock(push)
	mv.KeepNotGround() // Pharah refuels in the air off a surface that is not ground (graph 0x25 n41): the hop must not refuel her
	m.logf("%s: stalled in the air at %.2f,%.2f,%.2f for %d commands: a hop of %.2f,%.2f,%.2f m/s", p.name,
		mv.Position[0], mv.Position[1], mv.Position[2], stallSteps, push[0], push[1], push[2])
}

// mayStall says only gravity and the keys move the body: it is in the air (no pull, ledge, wall or timed move), with no rope,
// ability, push, knock, parent, rewind or server-held state, its gravity on and a jump it may make.
func mayStall(mv *mover.Mover, script *driver.BodyScript, frame int) bool {
	_, rope := mv.Rope()
	return mv.Falling() && !rope && len(mv.Abilities()) == 0 && len(mv.Pushes()) == 0 && mv.Parent() == 0 && !mv.Rewinding() &&
		!mv.KnockPending() && mv.KnockedUntil() < frame && mv.GravityScale() > 0 && mv.Values().JumpSpeed > 0 &&
		(script == nil || !script.ServerMovesNow())
}
