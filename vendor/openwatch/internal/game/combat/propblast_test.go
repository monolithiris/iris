// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

type blastBreaker struct {
	reach, damage float64
	level, calls  int
}

func (b *blastBreaker) BreakAlong(Vec, Vec, float64, func(float64) float64) {}
func (b *blastBreaker) BreakAround(Vec, float64, func(float64) float64)     {}
func (b *blastBreaker) BreakAlongAt(_ Vec, _ Vec, reach float64, level int, damageAt func(float64) float64) {
	b.calls++
	b.reach, b.level, b.damage = reach, level, damageAt(reach)
}
func (b *blastBreaker) BreakAroundAt(_ Vec, reach float64, level int, damageAt func(float64) float64) {
	b.calls++
	b.reach, b.level, b.damage = reach, level, damageAt(reach)
}

func fields(m map[string]float64) func(string) *float64 {
	return func(name string) *float64 {
		if v, ok := m[name]; ok {
			return &v
		}
		return nil
	}
}

// Catches: an explosion breaking props with its damage times its splash at any zone level (combat.blast before q11), where
// the client's physics blast takes PropHealth flat within the last ring off the zones of
// level m_damageClass (default 3) or below, and the strength when the prop damage is below 0 (default -1).
func TestAnExplosionBreaksPropsWithItsPropBlast(t *testing.T) {
	t.Parallel()
	if p := propBlastOf(fields(nil)); p.Level != 3 || p.PropDamage != -1 || p.Strength != 0 || p.PropHealth() != 0 {
		t.Fatalf("an empty block reads %+v (health %v), want level 3, prop damage -1, nothing taken", p, p.PropHealth())
	}
	h := &HitDef{Amount: 120, Rings: []Ring{{Radius: 1}, {Radius: 3}},
		Props: propBlastOf(fields(map[string]float64{stuname.M_physicsExplosion: 250.7, stuname.M_damageClass: 1}))}
	b := &blastBreaker{}
	breakBlastProps(b, Vec{}, h)
	if b.calls != 1 || b.level != 1 || b.reach != 3 || b.damage != 250 {
		t.Fatalf("the blast broke %+v, want level 1, reach 3, 250 flat at the edge", b)
	}
	h.Props = propBlastOf(fields(map[string]float64{stuname.M_physicsExplosion: 250, stuname.M_physicsDamageOverride: 40}))
	breakBlastProps(b, Vec{}, h)
	if b.level != 3 || b.damage != 40 {
		t.Fatalf("a named prop damage broke %+v, want level 3 and 40", b)
	}
	h.Props = PropBlast{PropDamage: 0, Level: 3}
	b.calls = 0
	if breakBlastProps(b, Vec{}, h); b.calls != 0 {
		t.Fatal("a prop damage of 0 still broke props")
	}
}

// Catches: a weapon's hit breaking props with its health damage (times its falloff) on a zone of any level (shots/rockets before
// cv2), where the client's impact push takes the impact's strength
// m_physicsImpulse off the zones of level m_damageClass (int, default 3) or below, and nothing when the impact names no strength. Values
// from the install's impacts (graph cache, tools/fieldcov.py): m_physicsImpulse 10/30/20/5/15/25 on 42 heroes' volleys,
// m_damageClass 2 on hitscan volleys, m_physicsLift 1/10 and m_physicsVelocityScale 1 on Sigma's and Torbjorn's (01B:16C5).
func TestAWeaponHitBreaksPropsWithItsImpactStrengthAndLevel(t *testing.T) {
	t.Parallel()
	if p := impulseOf(fields(nil)); p.Strength != 0 || p.Offset != 0.75 || p.Keep != 1 || p.Level != 3 || p.PropHealth() != 0 {
		t.Fatalf("an empty impact reads %+v, want strength 0, offset 0.75, keep 1, level 3", p)
	}
	h := &HitDef{Amount: 70, Impulse: impulseOf(fields(map[string]float64{stuname.M_physicsImpulse: 20, stuname.M_damageClass: 2}))}
	b := &blastBreaker{}
	breakImpactProps(b, Vec{}, Vec{0, 0, 1}, 12, h, true)
	if b.calls != 1 || b.level != 2 || b.damage != 20 || b.reach != 12 {
		t.Fatalf("the hit broke %+v, want level 2 and the strength 20 (not the 70 health)", b)
	}
	h = &HitDef{Amount: 70, Impulse: impulseOf(fields(map[string]float64{stuname.M_physicsImpulse: 15.9, stuname.M_physicsLift: 10, stuname.M_physicsVelocityScale: 1}))}
	breakImpactProps(b, Vec{}, Vec{0, 0, 1}, 5, h, true)
	if b.level != 3 || b.damage != 15 || h.Impulse.Offset != 10 {
		t.Fatalf("an impact without a level broke %+v (impulse %+v), want level 3 and 15", b, h.Impulse)
	}
	b.calls = 0
	if breakImpactProps(b, Vec{}, Vec{0, 0, 1}, 5, &HitDef{Amount: 70, Impulse: impulseOf(fields(nil))}, true); b.calls != 0 {
		t.Fatal("an impact without a strength still broke props")
	}
}

type scriptedBreaker struct {
	blastBreaker
	reach, atEdge, atCentre float64
	calls                   int
}

func (b *scriptedBreaker) BreakScriptedAround(_ Vec, reach float64, damageAt func(float64) float64) {
	b.calls++
	b.reach, b.atEdge, b.atCentre = reach, damageAt(reach), damageAt(0)
}

// Catches: the Tutorial's target blocks standing through every rocket (a graph's prop takes the blast's damage, from main; the prop
// damage of Helix is 0, so the physics blast leaves them whole and 0xB58 n27 stood on 0x5A3 for good). A blast with no damage breaks nothing.
func TestAnExplosionBreaksThePropsThatRunAGraphWithItsDamage(t *testing.T) {
	t.Parallel()
	b := &scriptedBreaker{}
	h := &HitDef{Amount: 120, Rings: []Ring{{Radius: 3, Scalar: 1}}}
	breakScriptedProps(b, Vec{}, h)
	if b.calls != 1 || b.reach != 3 || b.atCentre != 120 {
		t.Fatalf("the blast broke %+v, want one call of reach 3 and 120 at its centre", b)
	}
	breakScriptedProps(b, Vec{}, &HitDef{Rings: []Ring{{Radius: 3}}})
	if b.calls != 1 {
		t.Fatal("a blast with no damage broke a prop")
	}
}
