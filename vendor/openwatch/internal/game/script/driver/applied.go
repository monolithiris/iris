// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "openwatch/internal/game/script/nodes"

// The owner's client's acknowledgements of the body's chunks as the body's script takes them, after
// commits f57464cb and ba77661b (driver/applied.go).

var (
	_ nodes.ChunkClock         = (*BodyWorld)(nil)
	_ nodes.UndecidedCorrector = (*BodyWorld)(nil)
)

// appliedChunk is an acknowledgement of the owner's client as the body's script took it: the client had applied the chunk
// built after command frame cmfd before the commands of the datagram that acknowledged it, the last of which is frame at.
type appliedChunk struct{ cmfd, at int }

// maxApplied bounds the acknowledgements a body world keeps (a state asks only of the frames since its begin).
const maxApplied = 64

// noteApplied keeps an acknowledgement taken before the commands of its datagram ran, the last of which is frame at
// (BodyScript.Run).
func (w *BodyWorld) noteApplied(cmfd, at int) {
	w.applied = append(w.applied, appliedChunk{cmfd: cmfd, at: at})
	if extra := len(w.applied) - maxApplied; extra > 0 {
		w.applied = w.applied[extra:]
	}
}

// AppliedAt is when the owner's client applied the first chunk that carries the state of command frame frame (one built after
// it: a delta goes from the last acknowledged chunk, so a later chunk carries what a lost one did), as the datagrams'
// acknowledgements say (the transport takes a datagram's acknowledgement before its commands); false while none has arrived
// (nodes.ChunkClock). The frame is the last command of the datagram that acknowledged the chunk: the client applies a chunk
// before the command steps of a render frame, sends those steps in one datagram with the acknowledgement, and resolves the
// variables the chunk made dirty once, after the frame's update, at the clock of its last step (CODE, vm's reading: the world
// update takes the frame's time as a float, tests it against 0.001, and calls the entity pass
// once at its end, which runs the dirty-variable pass; its caller, a slot,
// passes its own time argument on. HYPOTHESIS: that time is the render frame's, not one command step's; vm's session below
// agrees, and a client hitch whose V rows show the head resolved at the batch's first step would refute it). MEASURED (vm's
// 2026-10-16 18:05 session, match 17BF): the begin chunk of the hook at 14150 was acknowledged by the datagram of 14152 and
// 14153, and the client's head variable #431 (V row labelled 14154) had moved 57 ms of flight, the clock at the end of 14153,
// not 41 ms (14152).
//
// The frame is undecided (Applied.Undecided) when the datagram's last command is the chunk's own frame plus one, after
// commit 9dc94f71 (CODE there: the scheduler runs its systems' update (+0x70) in list
// order; the net system polls and receives before it sends, and the
// movement system that steps the commands comes after it; the sync update applies the
// received chunks before it stores the command. So a chunk received in poll p is applied before the
// first command stepped at or after p and is acknowledged by the first datagram D sent at or after p: when D went in poll p
// itself (it carries the steps of the frame before), the client applied the chunk after D's commands and resolved it at the
// end of last(D)+1; when D went in a later poll, before them, resolved at the end of last(D). Nothing the client sends tells
// the two apart. MEASURED there, S75 (2026-10-18 23:38, match E992): an acknowledgement two or more frames after the chunk's
// frame was applied at last(D) in 2066 of 2093 chunks; one a frame after it at last(D) in 866 chunks and at last(D)+1 in
// 1010). An undecided frame keeps last(D) as the server's estimate, and an evaluation of the owner's body that reads it has the
// owner corrected (nodes.UndecidedCorrector, the owner's decision D44).
func (w *BodyWorld) AppliedAt(frame int) (nodes.Applied, bool) {
	for _, a := range w.applied {
		if a.cmfd >= frame {
			return nodes.Applied{Frame: a.at, Undecided: a.at <= a.cmfd+1}, true
		}
	}
	return nodes.Applied{}, false
}

// CorrectUndecided implements nodes.UndecidedCorrector: an evaluation of the body in this frame read an undecided apply frame
// (AppliedAt), so the owner gets the body's state until it has a chunk built after it (BodyScript.ServerMoves); cause names
// the evaluation for the log.
func (w *BodyWorld) CorrectUndecided(cause nodes.UndecidedCause) {
	w.Undecided = append(w.Undecided, cause)
}
