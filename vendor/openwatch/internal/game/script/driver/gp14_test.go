// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches: STUConfigVarGetEntityGameModeParticipantPossessable not giving a player's controlled body (component 44 slot 0) first, its
// pawn (slot 2) without a control, or the null id for a known entity that is no player.
func TestBodyWorldControlledBody(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{body: 0x10, Filter: 0x40001, FilterFacts: func(e uint32) (EntityFacts, bool) {
		switch e {
		case 0x20:
			return EntityFacts{Player: true, Pawn: 0x30, Controlled: 0x40}, true
		case 0x21:
			return EntityFacts{Player: true, Pawn: 0x31}, true
		case 0x50:
			return EntityFacts{}, true
		}
		return EntityFacts{}, false
	}}
	for _, c := range []struct {
		entity uint32
		want   expr.Value
	}{{0x20, expr.Entity{ID: 0x40}}, {0x21, expr.Entity{ID: 0x31}}, {0x50, expr.Entity{}}} {
		if v, ok := w.Fact(expr.ControlledBodyClass, c.entity, nil, nil); !ok || v != c.want {
			t.Errorf("entity %X: %#v %v, want %#v", c.entity, v, ok, c.want)
		}
	}
}

// Catches: STUConfigVarGetEntityIsSpectator not reading bit 28 of the entity's player's filter word, another
// entity's word not taken from the match, or an unknown word settled.
func TestBodyWorldPlayerNeutral(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		word uint64
		want bool
	}{{0x40001 | 0x800000, false}, {runtime.SpectatorBit, true}, {runtime.SpectatorBit | 0x800000, true}} {
		w := &BodyWorld{body: 0x10, Filter: c.word}
		if v, ok := w.Fact(expr.PlayerNeutralClass, 0x10, nil, nil); !ok || v != c.want {
			t.Errorf("word %X: %v %v, want %v", c.word, v, ok, c.want)
		}
	}
	other := &BodyWorld{body: 0x10, Filter: 0x40001, FilterFacts: func(e uint32) (EntityFacts, bool) {
		return EntityFacts{Word: runtime.SpectatorBit}, e == 0x20
	}}
	if v, ok := other.Fact(expr.PlayerNeutralClass, 0x20, nil, nil); !ok || v != true {
		t.Errorf("other entity's word: %v %v, want true", v, ok)
	}
	if v, ok := other.Fact(expr.PlayerNeutralClass, 0x30, nil, nil); ok {
		t.Errorf("unknown word settled: %v", v)
	}
}

// Catches: STUConfigVarGetEntityCollisionRadius not giving the radius the match
// knows of another entity, or answering for one the match moves none of (the native default answers that one).
func TestBodyWorldEntityRadius(t *testing.T) {
	t.Parallel()
	r := 0.375
	w := &BodyWorld{body: 0x10, FilterFacts: func(e uint32) (EntityFacts, bool) {
		switch e {
		case 0x20:
			return EntityFacts{Radius: &r}, true
		case 0x21:
			return EntityFacts{}, true
		}
		return EntityFacts{}, false
	}}
	if v, ok := w.Fact("STUConfigVarGetEntityCollisionRadius", 0x20, nil, nil); !ok || v != expr.F32(r) {
		t.Errorf("a moved entity: %#v %v, want %v", v, ok, expr.F32(r))
	}
	if v, ok := w.Fact("STUConfigVarGetEntityCollisionRadius", 0x21, nil, nil); ok {
		t.Errorf("an entity with no mover the match knows: %#v, want no answer here", v)
	}
}

// Catches: STUConfigVarGetAIFacingVector not giving the head direction the match has for an entity with the aim
// parameter updater, or giving no value for any other: writes its default, the zero vector, and succeeds.
func TestBodyWorldHeadAim(t *testing.T) {
	t.Parallel()
	head := expr.Vec3{X: 0.6, Y: 0.0, Z: 0.8}
	w := &BodyWorld{body: 0x10, FilterFacts: func(e uint32) (EntityFacts, bool) {
		if e == 0x20 {
			return EntityFacts{HeadAim: &head}, true
		}
		return EntityFacts{}, e == 0x21
	}}
	if v, ok := w.Fact(expr.HeadAimClass, 0x20, nil, nil); !ok || v != head {
		t.Errorf("a turret: %#v %v, want %v", v, ok, head)
	}
	for _, e := range []uint32{0x21, 0x22, 0} {
		if v, ok := w.Fact(expr.HeadAimClass, e, nil, nil); !ok || v != (expr.Vec3{}) {
			t.Errorf("entity %#x without the updater: %#v %v, want the zero vector", e, v, ok)
		}
	}
}

// Catches: STUConfigVarGetEntitySlot not giving the slot byte of a player entity's component 74, or giving anything but
// -1 for a known entity without that component.
func TestBodyWorldParticipantSlot(t *testing.T) {
	t.Parallel()
	slot := 3
	w := &BodyWorld{body: 0x10, FilterFacts: func(e uint32) (EntityFacts, bool) {
		if e == 0x20 {
			return EntityFacts{Player: true, Slot: &slot}, true
		}
		return EntityFacts{}, e == 0x21
	}}
	if v, ok := w.Fact(expr.ParticipantSlotClass, 0x20, nil, nil); !ok || v != slot {
		t.Errorf("a player entity: %#v %v, want %d", v, ok, slot)
	}
	if v, ok := w.Fact(expr.ParticipantSlotClass, 0x21, nil, nil); !ok || v != -1 {
		t.Errorf("an entity without component 74: %#v %v, want -1", v, ok)
	}
}

func TestBodyWorldGravity(t *testing.T) {
	t.Parallel()
	scale := 1.75
	w := &BodyWorld{body: 0x10, FilterFacts: func(e uint32) (EntityFacts, bool) {
		if e == 0x20 {
			return EntityFacts{GravityScale: &scale}, true
		}
		return EntityFacts{}, e == 0x21
	}}
	if v, ok := w.Fact(expr.GravityClass, 0x20, nil, nil); !ok || v != (expr.Vec3{Y: -17.5}) {
		t.Errorf("a body with a mover: %#v %v, want (0, -17.5, 0)", v, ok)
	}
	if v, ok := w.Fact(expr.GravityClass, 0x21, nil, nil); !ok || v != (expr.Vec3{Y: -10}) {
		t.Errorf("an entity without a mover: %#v %v, want (0, -10, 0)", v, ok)
	}
	if v, ok := w.Fact(expr.GravityClass, 0, nil, nil); !ok || v != (expr.Vec3{Y: -10}) {
		t.Errorf("no entity: %#v %v, want (0, -10, 0)", v, ok)
	}
}
