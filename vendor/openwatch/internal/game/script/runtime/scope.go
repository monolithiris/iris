// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import "fmt"

// CreateScope makes the variable scope of one element of a for-each state (STUStatescriptStateForEachValue, nodes/foreach.go): a child of the
// state's instance, of the same graph, whose own variables hold the element and whose reads one level up (ProxyVar 1) reach
// the instance, as the client's scope does (ow-formats vm.rs spawn_scope: an instance with a parent and no entries; it starts
// with no variables, not even the owner or the graph's public defaults). It runs no entries (Init is never called) and takes a
// game message only in its listening states (the client's message delivery skips a scope's non-state listeners); it is never
// carried to a client (each client makes its own scopes for the for-each it runs) and goes when its parent goes.
func (c *Component) CreateScope(parent *Instance, parentState int) (*Instance, error) {
	if parent == nil {
		return nil, fmt.Errorf("runtime: a scope needs its instance")
	}
	if c.full(fmt.Sprintf("a for-each scope of graph %04X", parent.Graph.Index)) {
		return nil, fmt.Errorf("runtime: entity %08X holds %d instances", c.Entity, MaxMade)
	}
	c.gen++
	id, ok := c.allocateID()
	if !ok {
		return nil, fmt.Errorf("runtime: every instance id up to %d is taken", LastID)
	}
	inst := newInstance(c, id, parent.Graph, parent, parentState)
	inst.Made, inst.Scope = MadeByUs, true
	inst.Owner, inst.Instigator = parent.Owner, parent.Instigator
	inst.Initialized, inst.Start = true, c.Now
	c.instances.set(id, inst)
	c.instanceSetID = 0
	c.ofClass = c.ofClass[:0]
	c.Structure++
	c.nextID = max(c.nextID, id+1)
	return inst, nil
}
