// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import "openwatch/internal/game/script/graph"

// Maker says who made an instance. The client keeps it as bit 10 of the instance's word at +0x318, which the child
// constructor 0xd135d0 sets while a packet is applied and the follow rule 0x99af30 reads (Role.Admits).
type Maker uint8

const (
	// MadeByPacket: for the client the instance came in a server packet. Component.Create makes these: the root graphs
	// that start with the body.
	MadeByPacket Maker = iota
	// MadeByUs: a node of a running graph made it (an aura, a SubScript state, a launch). A client that runs that node
	// makes the instance itself: the "N" lines of a key.
	MadeByUs
)

// Role is as whom a component runs its graphs. The server sets none, and nil follows every node of every instance. Only
// the client is different: it follows networked nodes on predicted instances that no packet made, a packet's own nodes
// while that packet is applied, and it keeps no timers on instances it does not predict.
type Role interface {
	// Admits reports whether the instance may follow the node (0x99af30). applying is bit 21 of +0x318, on during the
	// begin a packet brings: a node that is no action is then followed anyway.
	Admits(inst *Instance, node *graph.Node, applying bool) bool
	// AdmitsEvent reports whether the instance keeps a timer or a request it posts: 0x99b750 drops those of a networked
	// node on an unpredicted instance.
	AdmitsEvent(inst *Instance, event *Event) bool
	// Predicts reports whether the instance is predicted (0x99cb00). The client caches the answer in bit 19 of +0x318
	// (0x99b950) and renews it when local mode turns on (0x97a410).
	Predicts(inst *Instance) bool
}

// Role is as whom the component runs, nil for the server's way.
func (c *Component) Role() Role { return c.role }
