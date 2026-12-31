// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	"slices"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// An aura (a status record, 053) pairs something that reaches an entity, an ApplyAura state or a hit, with a graph the
// server starts on that entity. The client has no code for it (it gives ApplyAura the base state class), so this is the
// sources' model: Gamayun's (the graph made a new instance of the entity's statescript, game message 0x0F to it with
// the applier's parameters), on the two points where Gibraltar and agree against it: the record's graph is
// whichever of its two fields is set (graph.Store), and 0x0F goes to the new instance only. The applier is the
// instance's owner (0x1B), as writes it.

// A second application of an aura on an entity that runs it already gives the running instance 0x0F again (
// rule). HYPOTHESIS: the client has no aura code to read it from, and the record's m_applicationLifetime (0, 1 or 2) is unmapped.
// Except: a held application (an ApplyAura state's) of a record whose graph is its m_applicationScript
// (graph.Aura.PerApplication) runs an instance of its own, up to the record's m_applicationMaxCountTotal at once (0: no
// limit; further ones are refused). The data says so: The Car Wash's 0x0BD9 (aura 0x026E, one per Sentry Turret beam)
// counts the applications per sender in a global of the target (an ArrayKeyCounter state, #7738) that only reaches its 3
// with three instances; the auras that read the applications of one instance (ApplicationsVar) name an m_auraScript.
// HYPOTHESIS for the limit: Symmetra's slow 0x054 says 4; the per-instigator limit is unread (0 on the five records read).

// ApplicationsVar is the aura instance variable that holds the number of applications in force (begun). No graph writes
// it, and only three graphs read it, each at its 0x0F entry: Cold Snap (0xBCC n2, 4 or more), Power Outage (0xD3C n0, 6)
// and Rapid Discord (0xBE1 n0, 4). Mei's freeze holds 026C on Mei once per frozen enemy (0x224E n93), the hack holds 0286
// on Sombra once per hacked enemy (0xB1F n51/n116), and each sped ally's 0x178 n6 puts 0270 on Lucio with an 8 s life. So
// the meaning is INFERRED from the data, the client has no aura code: refuted by a retail Blizzard that freezes four
// enemies and does not earn Cold Snap.
const ApplicationsVar = 223

// NoLife is the life of a status record (its m_applicationCountdown, seconds) from which, like 0, it has none.
const NoLife = 9999.0

// Aura is an application of an aura on the component's entity: the record, what its 0x0F entries take (the parameters,
// the sender and the instigator), what holds it on (an ApplyAura state; nil for a hit's, which ends with its record's
// life, or when its graph stops itself). Subject is the entity a hosted application
// is about (an ApplyAura whose m_overrideApplicationEntity names the entity the aura runs on: one application per target, nodes.applyAura),
// 0 for one on its target itself: an entity runs an aura once per subject, so the rule meets only the application of the
// same subject.
type Aura struct {
	Record             uint64
	Params             *Params
	Sender, Instigator uint32
	Holder             any
	Subject            uint32
	Vars               []VarValue // instance variables a new instance begins with
}

// ApplyAura puts an aura on the component's entity: its graph as a root instance (owned by the sender, its entries at now)
// that then gets 0x0F, or the running one that gets 0x0F again, as the rule says. An application nothing holds ends its
// record's life from now (Expires). It returns the instance that got the application; nil when the data has no such aura
// or no graph for it (noted once): the aura is refused.
func (c *Component) ApplyAura(a Aura) *Instance {
	var g *graph.Graph
	var record graph.Aura
	if c.graphs != nil {
		var ok bool
		if record, ok = c.graphs.Aura(a.Record); ok {
			g = c.graphs.Graph(record.Graph)
		}
	}
	if g == nil {
		c.warn.Once(fmt.Sprintf("aura%X", a.Record), "aura %016X: the data has no graph for it, refused", a.Record)
		return nil
	}
	var inst *Instance
	perApplication := a.Holder != nil && record.PerApplication()
	if perApplication {
		inst = c.heldAura(a.Record, a.Subject, a.Holder)
	} else {
		inst = c.runningAura(a.Record, a.Subject)
	}
	fresh := inst == nil
	if fresh {
		if c.full(fmt.Sprintf("aura %016X", a.Record)) {
			return nil
		}
		if limit := data.Int(record.Fields["m_applicationMaxCountTotal"]); perApplication && limit > 0 && c.auraCount(a.Record, a.Subject) >= limit {
			return nil
		}
		var values []VarValue
		if a.Sender != 0 {
			values = []VarValue{{Scope: expr.InstanceScope, ID: OwnerVar, Value: expr.Entity{ID: a.Sender}}}
		}
		values = append(values, a.Vars...)
		made, err := c.CreateMade(g, NoID, nil, -1, values, true, MadeByUs)
		if err != nil {
			c.warn.Once("aura"+err.Error(), "aura: %v", err)
			return nil
		}
		inst = made
		inst.Aura, inst.AuraSubject, inst.Instigator = a.Record, a.Subject, a.Instigator
		// The matrix check counts this graph as started by the server on the entity (Reinhardt's hammer aura 0x04A..3D, graph 0xF8)
		eventlog.ScriptOnOther(g.Index, a.Sender, c.Entity)
	}
	if a.Holder != nil {
		if at := holderIndex(inst.holders, a.Holder); at >= 0 {
			inst.holders[at] = a
		} else {
			inst.holders = append(inst.holders, a)
		}
		inst.held = true
	}
	inst.inForce = a.Holder
	timed := a.Holder == nil && record.Lifetime > 0 && record.Lifetime < NoLife
	if timed {
		inst.Expires, inst.Until = true, c.Now+int(record.Lifetime*1000+0.5)
		inst.lives = append(inst.lives, inst.Until)
	}
	c.begun(inst, a, a.Holder == nil && !timed)
	// A new aura instance begins as a launched one does (StartLaunched, before the entity's next step at that frame's
	// start): the client creates and starts every instance new in the sync the same way,
	// , however the server made it. So what it begins (Seismic Slam's 0xB4F caps, n3 STUStatescriptActionMovementModOp_Set_Float) is on the
	// target's mover for the frame the damage's push lands on.
	if fresh {
		inst.beginNext = true
	}
	return inst
}

// expire destroys the auras whose life is over and that nothing holds.
func (c *Component) expire() {
	for _, inst := range c.instances.list() {
		if inst.Aura != 0 && inst.Expires && len(inst.holders) == 0 && c.Now >= inst.Until {
			c.Destroy(inst)
		}
	}
}

// runningAura is the instance of an aura about a subject (0: none) on the component that has not stopped, nil for none.
func (c *Component) runningAura(record uint64, subject uint32) *Instance {
	for _, inst := range c.instances.list() {
		if inst.Aura == record && inst.AuraSubject == subject && !inst.Stopped {
			return inst
		}
	}
	return nil
}

// heldAura is the instance of an aura about a subject that a holder holds and that has not stopped, nil for none.
func (c *Component) heldAura(record uint64, subject uint32, holder any) *Instance {
	for _, inst := range c.instances.list() {
		if inst.Aura == record && inst.AuraSubject == subject && !inst.Stopped && holderIndex(inst.holders, holder) >= 0 {
			return inst
		}
	}
	return nil
}

// auraCount is the number of instances of an aura about a subject that have not stopped.
func (c *Component) auraCount(record uint64, subject uint32) int {
	n := 0
	for _, inst := range c.instances.list() {
		if inst.Aura == record && inst.AuraSubject == subject && !inst.Stopped {
			n++
		}
	}
	return n
}

// ReleaseAura lets go of an aura a holder holds on the entity: an instance that holders held and that none holds any
// more goes, unless the life of an application nothing held runs still (Expires).
func (c *Component) ReleaseAura(record uint64, holder any) { c.release(record, holder, 0, false) }

// ReleaseAuraOf is ReleaseAura for the one subject of a hosted application (Aura.Subject).
func (c *Component) ReleaseAuraOf(record uint64, holder any, subject uint32) {
	c.release(record, holder, subject, true)
}

func (c *Component) release(record uint64, holder any, subject uint32, bySubject bool) {
	for _, inst := range c.instances.list() {
		at := holderIndex(inst.holders, holder)
		if inst.Aura != record || at < 0 || (bySubject && inst.AuraSubject != subject) {
			continue
		}
		inst.holders = slices.Delete(inst.holders, at, at+1)
		if inst.held && len(inst.holders) == 0 && !(inst.Expires && c.Now < inst.Until) {
			c.Destroy(inst)
			continue
		}
		// The application in force went while another holder holds the aura on (two of Symmetra's Sentry Turrets slowing
		// one enemy, s118: graph 0x1E7 aims its effect n1 at #40, its 0x0F entry's sender): the newest application left is
		// the one in force now, given as a second application is (0x0F again), so the graph no longer names a holder that
		// went. HYPOTHESIS: the sources' model (no client code for auras, see above).
		if len(inst.holders) > 0 && inst.inForce == holder {
			next := inst.holders[len(inst.holders)-1]
			inst.inForce = next.Holder
			c.begun(inst, next, false)
		}
	}
}

// begun gives an aura's instance an application: game message 0x0F with its parameters, sender and instigator. Before it,
// instance variable 223 (ApplicationsVar) is the number of applications in force. once is an application with no holder
// and no life, which is in force for this 0x0F only.
func (c *Component) begun(inst *Instance, a Aura, once bool) {
	inst.lives = slices.DeleteFunc(inst.lives, func(until int) bool { return c.Now >= until })
	n := len(inst.holders) + len(inst.lives)
	if once {
		n++
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: ApplicationsVar}, true, n)
	c.SendMessageTo(inst, Delivery{
		Message: c.names.AuraBegun(), Params: a.Params, Sender: a.Sender, Instigator: a.Instigator, HasInstigator: true,
	})
}

// holderIndex is the index of a holder's application in an aura's holders, -1 for none.
func holderIndex(holders []Aura, holder any) int {
	return slices.IndexFunc(holders, func(a Aura) bool { return a.Holder == holder })
}

// Auras are the instances of auras on the component, in creation order.
func (c *Component) Auras() []*Instance {
	var out []*Instance
	for _, inst := range c.instances.list() {
		if inst.Aura != 0 {
			out = append(out, inst)
		}
	}
	return out
}
