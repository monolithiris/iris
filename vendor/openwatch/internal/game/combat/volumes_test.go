// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
)

// A training bot's hit volumes as its model gives them (props.ModelHitVolumes of the model 0x312E under the first frame of
// its armed and its unarmed clip, rounded): a head sphere with the critical region, the arms (a capsule and a shoulder sphere
// each), a body sphere and a lower sphere. The armed bot holds its arms forward, the unarmed one hung.
var (
	armedModel = []props.HitVolume{
		{A: props.Vec{0, 1.9794, -0.0076}, B: props.Vec{0, 1.9794, -0.0076}, Radius: 0.44, Region: guidname.HitPartHead},
		{A: props.Vec{0.5516, 1.3998, -0.0083}, B: props.Vec{0.5516, 1.3998, 0.8647}, Radius: 0.093},
		{A: props.Vec{0.4516, 1.3998, 0.0171}, B: props.Vec{0.4516, 1.3998, 0.0171}, Radius: 0.35},
		{A: props.Vec{-0.5616, 1.3898, -0.0183}, B: props.Vec{-0.5616, 1.3898, 0.8547}, Radius: 0.093},
		{A: props.Vec{-0.4516, 1.3998, -0.0083}, B: props.Vec{-0.4516, 1.3998, -0.0083}, Radius: 0.35},
		{A: props.Vec{0, 1.3732, 0}, B: props.Vec{0, 1.3732, 0}, Radius: 0.48},
		{A: props.Vec{0, 0.8028, 0}, B: props.Vec{0, 0.8028, 0}, Radius: 0.5},
	}
	unarmedModel = []props.HitVolume{
		armedModel[0],
		{A: props.Vec{0.5516, 1.4619, -0.0083}, B: props.Vec{0.5517, 0.5889, -0.0082}, Radius: 0.093},
		{A: props.Vec{0.4516, 1.3745, -0.0083}, B: props.Vec{0.4516, 1.3745, -0.0083}, Radius: 0.35},
		{A: props.Vec{-0.5616, 1.4719, -0.0183}, B: props.Vec{-0.5617, 0.5989, -0.0182}, Radius: 0.093},
		armedModel[4], armedModel[5], armedModel[6],
	}
)

// botHeight and botEye are the training bot's mover values (its capsule's height and its eye).
const botHeight, botEye = 2.0, 2.0

// A training bot's hit volumes: the head sphere counts as the head down to its underside; the forward arms are hit where
// the mover's capsule is missed; the volumes turn with the bot.
func TestABotIsHitInItsVolumes(t *testing.T) {
	t.Parallel()
	bot := &bots.Bot{Entity: 7, Team: 1, Position: [3]float64{10, 0, 10}, Yaw: 0}
	target := Target{Entity: 7, Feet: Vec{10, 0, 10}, Height: botHeight, Radius: 0.5, Eye: botEye, Volumes: VolumesOf(armedModel, CritTable{guidname.HitPartHead: 2}), Yaw: botYaw(bot)}
	from := Vec{10, 1.9, 15} // 5 m in front (the facing is +z at yaw 0)
	// the lower head: y 1.9 is inside the head sphere (1.54 to 2.42), over the body sphere (to 1.85)
	d, head, ok := target.Trace(from, Vec{0, 0, -1}, 100)
	if !ok || !head || math.Abs(d-(5-0.0076-0.44)) > 0.3 {
		t.Fatalf("lower head: d %.3f head %v ok %v", d, head, ok)
	}
	// the right arm, held forward: 0.55 m beside the axis, past the capsule's 0.5 m
	d, head, ok = target.Trace(Vec{10.55, 1.4, 15}, Vec{0, 0, -1}, 100)
	if !ok || head || d > 5-0.8647 {
		t.Fatalf("forward arm: d %.3f head %v ok %v", d, head, ok)
	}
	if _, ok := RayCapsule(Vec{10.55, 1.4, 15}, Vec{0, 0, -1}, Vec{10, 0.5, 10}, Vec{10, botHeight - 0.5, 10}, 0.5); ok {
		t.Fatal("the mover's capsule would have been hit at the arm")
	}
	// the same shot at an unarmed bot, whose arms hang: its shoulder, about 0.6 m further back than the forward arm
	ally := Target{Entity: 8, Feet: Vec{10, 0, 10}, Volumes: VolumesOf(unarmedModel, CritTable{guidname.HitPartHead: 2})}
	if hung, _, ok := ally.Trace(Vec{10.55, 1.4, 15}, Vec{0, 0, -1}, 100); !ok || hung-d < 0.5 {
		t.Fatalf("hung arm: d %.3f ok %v (forward %.3f)", hung, ok, d)
	}
	// turned a quarter turn, the bot faces +x: the right arm reaches out along +x at z 9.45 and the left one at z
	// 10.56, so the same shot now meets the left arm's side at 4.35 m (z 10.65) instead of the right arm's tip at 4.05 m
	bot.Yaw = 16384
	target.Yaw = botYaw(bot)
	if d, _, ok := target.Trace(Vec{10.55, 1.4, 15}, Vec{0, 0, -1}, 100); !ok || math.Abs(d-(5-0.5616-0.093)) > 0.01 {
		t.Fatalf("the turned bot: d %.3f ok %v", d, ok)
	}
	if _, _, ok := target.Trace(Vec{15, 1.4, 10 - 0.5516}, Vec{-1, 0, 0}, 100); !ok {
		t.Fatal("the turned bot's arm is missed")
	}
	// the gap to a point 1 m above the head is the sphere's
	if gap := target.Gap(target.toWorld(Vec{0, 1.9794 + 1.44, -0.0076})); math.Abs(gap-1) > 1e-6 {
		t.Fatalf("gap over the head %.3f", gap)
	}
}

// A projectile has a radius of its own (a thrown star's 0.1 m): it hits what it passes within that far of, where a
// ray over the head's top (2.419 m) passes by.
func TestAProjectileHitsWithinItsRadiusOfAVolume(t *testing.T) {
	t.Parallel()
	bot := &bots.Bot{Entity: 7, Team: 1, Position: [3]float64{10, 0, 10}}
	target := Target{Entity: 7, Feet: Vec{10, 0, 10}, Height: botHeight, Radius: 0.5, Eye: botEye, Volumes: VolumesOf(armedModel, CritTable{guidname.HitPartHead: 2}), Yaw: botYaw(bot)}
	over := Vec{10, 2.5, 15} // 8 cm over the head's top
	if _, _, ok := target.Trace(over, Vec{0, 0, -1}, 100); ok {
		t.Fatal("a ray 8 cm over the head hit")
	}
	d, head, ok := target.TraceGrown(over, Vec{0, 0, -1}, 100, 0.1)
	if !ok || !head || d < 4 || d > 5.2 {
		t.Fatalf("a shuriken 8 cm over the head: d %.3f head %v ok %v", d, head, ok)
	}
	if _, _, ok := target.TraceGrown(Vec{10, 2.6, 15}, Vec{0, 0, -1}, 100, 0.1); ok {
		t.Fatal("a shuriken 18 cm over the head hit")
	}
	if grown, _, _ := target.TraceGrown(Vec{10, 1.4, 15}, Vec{0, 0, -1}, 100, 0.1); grown >= func() float64 { d, _, _ := target.Trace(Vec{10, 1.4, 15}, Vec{0, 0, -1}, 100); return d }() {
		t.Fatalf("the grown volume is not met sooner: %.3f", grown)
	}
}

// The heads are the volumes whose region the crit table names, each with its region's multiplier: another region, or none, is
// the body; a table that names another region moves the head with it, and a table of two regions makes two heads.
func TestTheHeadsAreTheVolumesOfTheCritTablesRegions(t *testing.T) {
	t.Parallel()
	model := []props.HitVolume{{Radius: 0.4, Region: guidname.HitPartHead}, {Radius: 0.3, Region: guidname.HitPartHead + 1}, {Radius: 0.2}}
	got := VolumesOf(model, CritTable{guidname.HitPartHead: 2})
	if !got[0].Head || got[0].Crit != 2 || got[1].Head || got[2].Head {
		t.Fatalf("heads %v %v %v (crit %v)", got[0].Head, got[1].Head, got[2].Head, got[0].Crit)
	}
	if moved := VolumesOf(model, CritTable{guidname.HitPartHead + 1: 2}); moved[0].Head || !moved[1].Head {
		t.Fatalf("with the other region critical: %v %v", moved[0].Head, moved[1].Head)
	}
	if two := VolumesOf(model, CritTable{guidname.HitPartHead: 2, guidname.HitPartHead + 1: 4}); two[0].Crit != 2 || two[1].Crit != 4 || two[2].Head {
		t.Fatalf("two regions: crit %v %v, third head %v", two[0].Crit, two[1].Crit, two[2].Head)
	}
	if none := VolumesOf(model, nil); none[0].Head || none[2].Head {
		t.Fatal("a volume is a head with no crit table")
	}
}

// A body without volumes is its capsule, its head from its HeadBelow under the eye: a deeper head line takes a lower hit.
func TestACapsulesHeadStartsItsHeadBelowUnderTheEye(t *testing.T) {
	t.Parallel()
	body := Target{Entity: 5, Feet: Vec{0, 0, 5}, Height: 1.8, Radius: 0.4, Eye: 1.6, HeadBelow: 0.2}
	if _, head, ok := body.Trace(Vec{0, 1.3, 0}, Vec{0, 0, 1}, 100); !ok || head {
		t.Fatalf("1.3 m up: head %v ok %v", head, ok)
	}
	body.HeadBelow = 0.4
	if _, head, ok := body.Trace(Vec{0, 1.3, 0}, Vec{0, 0, 1}, 100); !ok || !head {
		t.Fatalf("1.3 m up with the head 0.4 m under the eye: head %v ok %v", head, ok)
	}
}

// Catches: a projectile met by its radius alone bursting at the grown contact. LIVE 2026-11-14 (Zarya alt fire, run
// 20261114-131232): the client burst at the thin hit 0.25 m past its grown contact, the server at the contact, so the self push
// differed. A step ending 5 cm short of the body: grown contact at x 10.15, burst on the surface at 9.95; a thin hit stays put.
func TestAProjectileMetByItsRadiusBurstsOnTheBody(t *testing.T) {
	t.Parallel()
	body := Target{Entity: 7, Feet: Vec{9.45, 0, 0}, Height: 1.8, Radius: 0.5, Eye: 1.6, Volumes: []Volume{{A: Vec{0, 0.5, 0}, B: Vec{0, 1.3, 0}, Radius: 0.5}}}
	m := move{from: Vec{11, 1, 0}, direction: Vec{-1, 0, 0}, length: 1, fraction: 1}
	if _, _, ok := body.TraceGrown(m.from, m.direction, m.length, 0); ok {
		t.Fatal("the thin ray reaches the body")
	}
	d, _, ok := body.TraceGrown(m.from, m.direction, m.length, 0.2)
	if !ok {
		t.Fatal("the grown cast misses")
	}
	c, r := &Combat{}, &Rocket{}
	at := r.hitAt(m, d)
	got := c.blastPoint(r, m, rocketHit{t: d, enemy: body, body: true, found: true, grown: true}, at)
	if math.Abs(at[0]-10.15) > 0.01 || math.Abs(got[0]-9.95) > 1e-3 || got[1] != at[1] {
		t.Fatalf("grown contact %v, burst %v; want x 10.15 and 9.95", at, got)
	}
	if thin := c.blastPoint(r, m, rocketHit{t: d, enemy: body, body: true, found: true}, at); thin != at {
		t.Fatalf("a thin hit moved to %v", thin)
	}
}
