// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import "openwatch/internal/game/world"

// checkRanFrames: the server answers for the frames the client ran and for no other. The client's clock jumps when a packet frame
// passes it, and the frames in between are never run (game.hitch plays that). Catches: a server that makes up the missing commands
// and sends the state after one of them.
func (rep *report) checkRanFrames() *rule {
	r := &rule{name: "owner_record_ran_frame", client: "a movement record of the client's own body is of a command frame the client ran: its clock jumps (0xe18d10; the command buffer 0xc2d090, its writer 0xc2ddc0) and leaves frames out, for which it has no prediction. The reconcile (0x7ff660, the check 0x7ffa0d) then finds nothing to compare the record with, takes the server's state and runs the later commands again for nothing"}
	const near = 3 // frames on each side of the record's that a failure lists
	for _, g := range rep.games {
		if len(g.sent) == 0 {
			r.cannot(g.name, "%s sent no command", g.name)
			continue
		}
		first, last := g.sent[0].Frame, g.sent[len(g.sent)-1].Frame
		if int(last-first)+1 == len(g.sent) {
			r.cannot(g.name, "%s ran every frame from its first command to its last: there is no gap to judge by", g.name)
			continue
		}
		bodies := map[uint32]bool{}
		for _, b := range g.ownBodies() {
			bodies[b.entity] = true
		}
		for _, f := range g.frames {
			for _, e := range f.frame.Entities {
				if e.Movement == nil || !bodies[e.Entity] || e.Op == world.OpCreate { // a create's record is its own state, of no command
					continue
				}
				frame := e.Movement.FrameOf(f.frame.Tick)
				if frame < first || frame > last {
					continue
				}
				r.checked++
				if g.ran[frame] {
					continue
				}
				var ran []uint32
				for n := max(frame, near) - near; n <= frame+near; n++ {
					if g.ran[n] {
						ran = append(ran, n)
					}
				}
				r.fail("%s, tick %d: the record of its body %08X in packet frame %d is of frame %d, which it never ran (near it ran %v)", g.name, f.tick, e.Entity, f.frame.Tick, frame, ran)
			}
		}
	}
	return r
}
