// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// SectionField is the field of an entry node, and of a per-target state's child plug, that numbers the section of the graph
// the node belongs to: the client's delivery to an instance takes an entry only when its number is the instance's (the
// instance's +8, 0 for a whole graph), and a per-target state makes its child instances with the number of its plug.
const SectionField = stuname.M_proxyUniqueID

// SectionOfPlug is the section number of a plug object (a per-target state's m_doByProxyPlug), 0 for none.
func SectionOfPlug(plug any) int {
	if o, ok := plug.(data.Object); ok {
		return data.Int(o[SectionField])
	}
	return 0
}

// takesEntry reports whether the instance takes an entry node (a start, message or start-with-inputs entry): only when the
// entry's number is the instance's. A whole graph (section 0) takes the unnumbered entries only; the entries numbered by a
// section (in the data: EntryGameMessage nodes numbered like a per-target plug, 69 of them) run in that section's child, on
// the target's component, never in the owner's whole instance. The client takes them the same way (its Machine::takes_entry
// compares the entry's m_proxyUniqueID with the instance's +8); in the stock client every compare of a node number with the
// instance's +8 is in the per-target state: the state follows its plug
// only in an instance numbered like it, so a numbered section runs only in the child the state made. The Practice Range
// computer's re-pick runs so (0x265F): the client's 0x1213 goes to the section-126 child on the player's entity (n28), whose
// relay 0x1214 to STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner} (n29) names the player's body (component 44), whose section-12 child takes it (n30)
// and remakes the partner (Destroy / Create Dummy Bot n8/n5, the match's dummy bots from any world: driver.BodyWorld.DummyBots).
func (i *Instance) takesEntry(node *graph.Node) bool {
	return node.Section() == i.Section // SectionField, read once at the node's build
}

// CreateSection makes the instance of one section of a graph on this component: the child a per-target state makes for the
// entity this component is of. It runs only the entries numbered section and what the state's plug leads to, belongs to
// the entity as a launch does (a StopScript in it stops it), and has no parent: it is not stopped or destroyed with the instance
// whose state made it (the state drops it), but it reads that instance's variables one level up (Instance.Above): the
// Workshop action graphs' per-target sections read parent1.#465 (button) and parent1.#61 (value) of the action's instance
// (0x2735/29B4/29B5 n7), so stock's child is made below the state's instance.
func (c *Component) CreateSection(g *graph.Graph, number int, instigator uint32, above *Instance) (*Instance, error) {
	if c.full(fmt.Sprintf("a section of graph %04X", g.Index)) {
		return nil, fmt.Errorf("runtime: entity %08X holds %d instances", c.Entity, MaxMade)
	}
	inst, err := c.Create(g, NoID, nil, -1, nil, false)
	if err != nil {
		return nil, err
	}
	inst.Section, inst.Launched, inst.Instigator, inst.Above = number, true, instigator, above
	inst.ServerRun = above != nil && above.ServerRun // the client makes no child of a state its copy never began
	if above != nil {
		kept := above.Below[:0]
		for _, b := range above.Below {
			if b.Held() {
				kept = append(kept, b)
			}
		}
		above.Below = append(kept, inst)
	}
	inst.Init()
	return inst, nil
}

// Held reports whether the instance is still one of its component's.
func (i *Instance) Held() bool { return i.Comp.Instance(i.ID) == i }

// SweepIdleSections destroys the orphaned sections (Instance.Orphaned) that have no state on and no event queued: a kept
// child of a Workshop action's per-target state whose work ended (Set Status's wait ran out) would otherwise hold its id for good.
func (c *Component) SweepIdleSections() {
	var idle []*Instance
	c.orphans = 0
	for _, inst := range c.instances.list() {
		if !inst.Orphaned {
			continue
		}
		if !inst.Busy() {
			idle = append(idle, inst)
		} else {
			c.orphans++
		}
	}
	for _, inst := range idle {
		if inst.Held() {
			c.Destroy(inst)
		}
	}
}
