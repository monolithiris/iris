// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"

	"openwatch/internal/game/script/graph"
)

// Writer names what last changed a variable, for the agreement traces' "w" field: "0x<graph index> n<node pos> <class>" of the
// innermost node running (an action, a state's begin, end or tick) when the value changed, or "engine" when no node ran (the
// server's own code, Set). The client half writes the same string (ow-script agree.rs).
type Writer string

// RecordWriters turns on writer recording (off by default: the game never pays for it).
func (c *Component) RecordWriters() { c.writers = map[*Var]Writer{} }

// WriterOf is the last writer of a variable ("" when none was recorded).
func (c *Component) WriterOf(v *Var) Writer { return c.writers[v] }

// pushWriter makes the node the current writer until the returned func runs; a no-op while recording is off.
func (c *Component) pushWriter(inst *Instance, node *graph.Node) func() {
	if node != nil { // LastNode: kept after a panic, which ends no deferred restore of it
		if c.lastInst != inst {
			c.lastInst = inst // written only when new: several writes in a row are of one instance (put, in observers.go, on what a pointer costs)
		}
		c.lastNode = node
	}
	if c.writers == nil || inst == nil || node == nil {
		return func() {}
	}
	c.wstack = append(c.wstack, Writer(fmt.Sprintf("0x%X n%d %s", inst.Graph.Index, node.Pos, node.Class)))
	return func() { c.wstack = c.wstack[:len(c.wstack)-1] }
}

// noteWriter records the current writer of a variable whose value changed.
func (c *Component) noteWriter(v *Var) {
	if c.writers == nil {
		return
	}
	w := Writer("engine")
	if n := len(c.wstack); n > 0 {
		w = c.wstack[n-1]
	}
	c.writers[v] = w
}

// LastNode is the instance and node the component's runtime last entered (a state's begin, end, tick or event, an action's
// or a condition's run). After a panic in the component it names the node that faulted, or the last one the faulting node
// ran: the crash record's node (match crashes.go). Nil before anything ran.
func (c *Component) LastNode() (*Instance, *graph.Node) { return c.lastInst, c.lastNode }
