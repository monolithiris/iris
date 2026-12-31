// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

// NoteServerMoves runs the owner-chunk note (noteServerMoves) for chunk last, as Frames does after building one.
func (b *BodyScript) NoteServerMoves(last int) { b.noteServerMoves(last) }

// NoteServerAbort records a server-only node's end of what the clients run in command frame frame, as Run does from
// runtime.Component.TakeServerCause.
func (b *BodyScript) NoteServerAbort(frame int) { b.serverAbortFrame, b.hasServerAbort = frame, true }

// ReadsAsNone is readsAsNone.
func ReadsAsNone(v SnapVar) bool { return readsAsNone(v) }

// Capture is capture; FreshCapture is one that keeps nothing of the captures before (segments, variable memos).
func (b *BodyScript) Capture() *Snapshot { return b.capture() }
func (b *BodyScript) FreshCapture() *Snapshot {
	b.entitySegment, b.entityMemo = nil, varMemo{}
	for _, inst := range b.Comp.Instances() {
		inst.CaptureCache = nil
	}
	return b.capture()
}

// Unacked is how many chunks the stream keeps unacknowledged and how many acknowledgements wait for an earlier chunk (early).
func (s *Stream) Unacked() (pending, early int) { return s.pending.len(), len(s.early) }
