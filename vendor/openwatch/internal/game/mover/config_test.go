// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"fmt"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/roles"
)

// The mover's rules are the client-constants table's: a changed number changes the mover that runs by it.
func TestTheMoverRunsByTheTablesNumbers(t *testing.T) {
	t.Parallel()
	shipped := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	if g := shipped.Gravity(); g != 10 {
		t.Fatalf("the shipped table's gravity is %v, want 10", g)
	}
	if k := shipped.rules.knockTicks; k != 20 {
		t.Fatalf("the knockback's 0.32 s is %d ticks, want 20", k)
	}
	table, err := clientconst.Default().With("mover.world_gravity", "20")
	if err != nil {
		t.Fatal(err)
	}
	ms := NewMovers(nil, Config{Constants: table, Roles: roles.Default()})
	if g := ms.Gravity(); g != 20 {
		t.Fatalf("gravity %v after the table says 20", g)
	}
	m := ms.New([3]float64{}, 0, nil, DefaultData(), 0)
	if m.r.gravity != 20 {
		t.Fatalf("the mover's gravity %v, want the table's 20", m.r.gravity)
	}
}

// A body that moves and has no first-person component (the bots') has the client's default eye, 1.55 standing and crouched,
// and its eye height is that plus the statescript's offset, with no spring.
func TestABodyWithNoFirstPersonComponentHasTheCallersEye(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	ms := NewMovers(store, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	const trainingBot = guidname.EntityTrainingBot16E // a Training Bot's body: a mover and no STUFirstPersonComponent
	d, err := ms.Data(trainingBot)
	if err != nil {
		t.Fatal(err)
	}
	if !d.NoFirstPerson || d.Eye != f32(1.55) || d.EyeCrouched != f32(1.55) {
		t.Fatalf("the bot's eye %v, crouched %v, no first person %v; want the default 1.55 for both", d.Eye, d.EyeCrouched, d.NoFirstPerson)
	}
	if d.StandHeight == 0 || d.RunForward == 0 {
		t.Fatalf("the bot's mover fields are not read by their roles: %+v", d)
	}
	m := ms.New([3]float64{}, 0, nil, d, 0)
	m.flags |= crouchedFlag
	m.spring = -0.25
	m.SetEyeOffset(-0.5)
	if want := f32(f32(1.55) - 0.5); m.EyeHeight() != want {
		t.Fatalf("the crouched, springing bot's eye %v, want %v (the default plus the offset)", m.EyeHeight(), want)
	}
}

// The mover loads its body's block as the client's does: a stance's height is at least mover.fit_radii radii over its
// pogo, so the common body's crouch height 1.25 (radius 0.5, pogo 0.25) is 1.3 in the mover, and the spring's rest steps count
// from the loaded heights.
func TestTheMoverLoadsAStanceHeightToFitItsCapsule(t *testing.T) {
	t.Parallel()
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	d := DefaultData()
	m := ms.New([3]float64{}, 0, nil, d, 0)
	want := f32(f32(0.5*f32(2.0999999)) + 0.25)
	if got := m.Data().CrouchHeight; got != want {
		t.Fatalf("the crouch height %v, want %v (max(1.25, 0.5 x 2.1 + 0.25))", got, want)
	}
	if got := m.Data().StandHeight; got != 2.0 {
		t.Fatalf("the stand height %v, want the data's 2.0 (over 0.5 x 2.1 + 0.5)", got)
	}
	short := d
	short.StandHeight = 1.5 // under 0.5 x 2.1 + 0.5: the range's bottom is -(1.55 + 0.5), not -(1.5 + 0.5)
	loaded := short
	loaded.StandHeight = f32(f32(0.5*f32(2.0999999)) + 0.5)
	if got, raw := ms.RestSteps(short), ms.RestSteps(loaded); got != raw {
		t.Fatalf("the rest steps %d of a 1.5 m stand height, want %d (the loaded 1.55)", got, raw)
	}
}

// The body of an entity with no mover takes a mover field from the data where every body with a mover gives it one value, the
// eye from the first-person component's schema initializer, and the hand body's value only where the bodies differ: on the
// install's data the ground circle's 8 rays are the bodies' (the schema's initializer is 4), and on two bodies that agree on a
// jump speed of 7 and differ in height, the default jumps at 7 and keeps the hand height.
func TestTheDefaultBodyTakesTheFieldsTheDataSettles(t *testing.T) {
	t.Parallel()
	cfg := Config{Constants: clientconst.Default(), Roles: roles.Default()}
	d := NewMovers(gamedatatest.Graphs(t), cfg).Default()
	if d.GroundCircleRays != 8 || d.GroundCircleRadius != 0.45 || d.JumpSpeed != 6 || d.GravityScale != 1.75 {
		t.Fatalf("the default body's agreed fields %+v, want the bodies' 8 rays, 0.45 m, jump 6, gravity scale 1.75", d)
	}
	if d.Eye != 1.55 || d.EyeCrouched != 1.15 {
		t.Fatalf("the default eye %v, crouched %v; want the schema's 1.55 and 1.15", d.Eye, d.EyeCrouched)
	}
	jump, height := cfg.Roles.Field("mover_component", "jump_speed"), cfg.Roles.Field("mover_component", "stand_height")
	body := func(h float64) string {
		return fmt.Sprintf(`{"graphs": [], "mover": {%q: 7, %q: %v}}`, jump, height, h)
	}
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {"0x0400000000000001": ` + body(1.5) +
		`, "0x0400000000000002": ` + body(2.5) + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	two := NewMovers(store, cfg).Default()
	if two.JumpSpeed != 7 || two.StandHeight != DefaultData().StandHeight || two.Eye != 1.55 {
		t.Fatalf("two bodies' default: jump %v, height %v, eye %v; want their 7, the hand 2.0, the schema's 1.55",
			two.JumpSpeed, two.StandHeight, two.Eye)
	}
}
