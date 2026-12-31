// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// bodyContact is what the server does when a volley's projectile meets an enemy hero body (no pierce used yet), in the order
// of the client's entity hit handler: the stick, the impact (vcall +0x60, which
// runs on every entity hit, stuck or not), the entity explosion and the finish.
func bodyContact(f Flight, d *HitDef) string {
	r := &Rocket{Flight: f, Direct: d}
	hit := rocketHit{body: true, found: true}
	amount := 0.0
	if d != nil {
		amount = d.Amount
	}
	if r.passesCharacter(Target{}) {
		return "passes, no damage"
	}
	if r.passesThrough(hit) {
		return fmt.Sprintf("pierces, direct %g", amount)
	}
	explodes := f.explodesOn(hit)
	switch {
	case f.Stick != nil && f.sticksOn(hit, 0):
		stays := "let go"
		if f.Stick.Characters {
			stays = "stays"
		}
		boom := ""
		if explodes {
			boom = ", explodes"
		}
		return fmt.Sprintf("sticks (%s), direct %g%s", stays, amount, boom)
	case explodes:
		return fmt.Sprintf("explodes, direct %g", amount)
	case f.bouncesOn(hit):
		return fmt.Sprintf("rests, direct %g", amount)
	}
	return fmt.Sprintf("ends, direct %g", amount)
}

// TestProjectileBodyContactCensus logs every volley's body-contact data and the server's outcome on an enemy hero (pj5
// census, OPEN.md "From pj5"): direct amount (m_projectileImpact's m_modifyHealth), pierce, stick block (entity m_stickToTarget, characters
// m_detachFromDeadEntities, world categories, fuse), explosion block (entity, world, expiry). It fails if a stick volley whose impact
// names no amount deals damage when it sticks, or if one without m_detachFromDeadEntities and with nothing to do on a body stops there.
func TestProjectileBodyContactCensus(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	n := 0
	for i := range 0x4000 {
		g := graphs.Graph(i)
		if g == nil {
			continue
		}
		var inst *runtime.Instance
		for _, node := range g.Nodes {
			if node == nil || node.Field("m_projectileEntity") == nil {
				continue
			}
			if inst == nil {
				var err error
				if inst, err = c.Create(g, runtime.NoID, nil, -1, nil, false); err != nil {
					t.Logf("graph %04X: %v", i, err)
					break
				}
			}
			state := inst.NodeState(node)
			f, d := ReadFlight(state), NewHitDef(state, node.Field(stuname.M_projectileImpact))
			amount, pierce := 0.0, 0
			if d != nil {
				amount, pierce = d.Amount, d.Pierce
			}
			stick, boom := "-", "-"
			if s := f.Stick; s != nil {
				stick = fmt.Sprintf("E%d C%d ch%d W%v fuse %g", b2i(s.Entity), b2i(s.Characters), s.Character, s.World, s.Fuse)
			}
			if e := f.Explosion; e != nil {
				boom = fmt.Sprintf("E%d W%v exp%d", b2i(e.Entity), e.World, b2i(e.Expiry))
			}
			out := bodyContact(f, d)
			n++
			if f.Stick != nil || f.Explosion != nil || amount == 0 {
				t.Logf("census %04X n%d proj %X | direct %g pierce %d | stick %s | explosion %s | %s", i, node.Pos,
					data.GUID(node.Field("m_projectileEntity"))&0xFFFFFFFF, amount, pierce, stick, boom, out)
			}
			if f.Stick != nil && !f.Stick.Characters && f.Stick.Entity && amount == 0 && (f.Explosion == nil || !f.Explosion.Entity) && out != "passes, no damage" {
				t.Errorf("graph %04X n%d: a stick volley without "+stuname.M_detachFromDeadEntities+" and nothing to do on a body: %s, want passes", i, node.Pos, out)
			}
		}
	}
	t.Logf("volleys: %d", n)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TestBodyContactFollowsTheStickBlocksEntityByte reads real volleys and checks the server's outcome on an enemy hero against
// the client's entity hit: Symmetra's Sentry Turret (0x157E n30: entity byte set, m_detachFromDeadEntities clear, no direct amount,
// no explosion) is let go at once and flies on (user fact); a stick block with the entity byte clear (Genji 0x0304 n6, with
// no direct amount) never attaches, so the finish rule ends it at the body; Echo's Sticky Bombs (0x1C36 n1) and
// Tracer's Pulse Bomb (0x0034 n1) set m_detachFromDeadEntities and stay stuck, dealing only their impact's amount (0 and 5) at the stick.
// Fails without pj5's entity-byte gate in passesCharacter (0x0304 n6 passed through bodies).
func TestBodyContactFollowsTheStickBlocksEntityByte(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	for _, tc := range []struct {
		graph, pos int
		want       string
	}{
		{0x157E, 30, "passes, no damage"},
		{0x0304, 6, "ends, direct 0"},
		{0x1C36, 1, "sticks (stays), direct 0"},
		{0x0034, 1, "sticks (stays), direct 5"},
	} {
		g := graphs.Graph(tc.graph)
		if g == nil {
			t.Fatalf("no graph %04X", tc.graph)
		}
		inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		node := g.Node(tc.pos)
		state := inst.NodeState(node)
		if got := bodyContact(ReadFlight(state), NewHitDef(state, node.Field(stuname.M_projectileImpact))); got != tc.want {
			t.Errorf("graph %04X n%d on an enemy: %s, want %s", tc.graph, tc.pos, got, tc.want)
		}
	}
}
