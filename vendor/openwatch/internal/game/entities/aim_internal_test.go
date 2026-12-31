// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"math"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// aimHost places the entities where the test puts them, the pawn's eye hard point, and how far the pawn's aim is off; it
// keeps where the last sight ray began.
type aimHost struct {
	Host
	places map[uint32]expr.Vec3
	eye    uint64
	eyeAt  expr.Vec3
	off    float64
	from   expr.Vec3
}

func (h *aimHost) Place(entity uint32) (expr.Vec3, float64, bool) {
	at, ok := h.places[entity]
	return at, 0, ok
}

func (h *aimHost) HardPoint(_ uint32, node uint64) (expr.Vec3, bool) { return h.eyeAt, node == h.eye }

func (h *aimHost) SeesPastBarriers(_ uint32, from expr.Vec3, _ uint32) bool {
	h.from = from
	return true
}

func (h *aimHost) AimAgreement(uint32) (float64, bool) { return math.Cos(h.off), true }

// aimStage is a made controller 7 playing pawn 3 at the origin, a foe 9 at 5 m, and a host that answers for them.
func aimStage(t *testing.T) (*Set, *Entity, *Entity, *aimHost, expr.AINames) {
	t.Helper()
	names := scripttest.Names()
	ai := names.AI()
	c := &Entity{ID: 7, Pawn: 3, ai: driver.NewAIEngine(ai)}
	pawn := &Entity{ID: 3}
	host := &aimHost{places: map[uint32]expr.Vec3{3: {}, 9: {Z: 5}}}
	s := &Set{cfg: Config{Names: names, Host: host}, list: []*Entity{c, pawn}, byID: map[uint32]*Entity{3: pawn, 7: c}}
	return s, c, pawn, host, ai
}

func pressed(edges []runtime.Edge, button int) bool {
	for _, e := range edges {
		if e.Button == button && e.Pressed {
			return true
		}
	}
	return false
}

// Catches: a unit's face-aim fire request pressed whether or not it knew its target (m_onlyIfTargetKnown, set on all 24 of the
// data's face-aim states, read by nothing), so units kept firing at a target they lost. The client's request test
// holds only while the aim channel's target has a record seen now.
func TestAFaceAimFiresOnlyWhileItsChannelsTargetIsSeen(t *testing.T) {
	s, c, pawn, _, ai := aimStage(t)
	c.ai.Request(nodes.AIState{Kind: ai.Trigger, Entity: 7, Key: [3]int{1, 1, 1}, Fields: map[string]expr.Value{}}, true)
	c.ai.Request(nodes.AIState{Kind: ai.Fire, Entity: 7, Key: [3]int{1, 2, 1}, Fields: map[string]expr.Value{
		ai.FireField: expr.Asset{GUID: ai.FireInput}, "onlyIfTargetKnown": true, "aimChannelToFace": 0.0,
	}}, true)
	if got := s.pawnEdges(pawn); pressed(got, fireButton) {
		t.Fatalf("with no target in the aim channel the fire was pressed: %v", got)
	}
	c.ai.Request(nodes.AIState{Kind: ai.Engage, Entity: 7, Key: [3]int{1, 3, 1}, Fields: map[string]expr.Value{
		ai.EngageInput: expr.Asset{GUID: 0x0D80000000000250}, ai.EngageRange: 1.0, ai.EngageSlot: 0.0,
	}}, true)
	c.target, c.targets[0] = 9, 9
	c.ai.Perceive(1, expr.Vec3{}, []driver.Perceived{{Entity: 9, Position: expr.Vec3{Z: 5}, Visible: true}})
	if got := s.pawnEdges(pawn); !pressed(got, fireButton) {
		t.Fatalf("with the channel's target seen the fire was not pressed: %v", got)
	}
	c.ai.Perceive(2, expr.Vec3{}, []driver.Perceived{{Entity: 9, Position: expr.Vec3{Z: 5}}})
	if pawn.buttons[fireButton] {
		s.pawnEdges(pawn)
	}
	if pawn.buttons[fireButton] {
		t.Fatal("with the channel's target out of sight the fire stays pressed")
	}
}

// Catches: STUStatescriptStateAimBase.m_targetAngleEpsilonRadians read by nothing, so a unit fired before its aim reached its
// target (0x08F2 n19: 0.034 rad). With the pawn's aim 0.1 rad off it does not press; 0.01 rad off, it does.
func TestAnEngageStatePressesOnlyOnceTheAimIsWithinItsAngle(t *testing.T) {
	s, c, pawn, host, ai := aimStage(t)
	read := func(field string, _ int, _ expr.Value) expr.Value {
		if field == "m_targetAngleEpsilonRadians" {
			return 0.034
		}
		return nil
	}
	c.ai.Request(nodes.AIState{Kind: ai.Engage, Entity: 7, Key: [3]int{1, 3, 1}, Read: read, Fields: map[string]expr.Value{
		ai.EngageInput: expr.Asset{GUID: ai.FireInput}, ai.EngageRange: 40.0,
	}}, true)
	c.target, c.targets[0] = 9, 9
	c.ai.Perceive(1, expr.Vec3{}, []driver.Perceived{{Entity: 9, Position: expr.Vec3{Z: 5}, Visible: true}})
	host.off = 0.1
	if got := s.pawnEdges(pawn); pressed(got, fireButton) {
		t.Fatalf("0.1 rad off its target the pawn fired: %v", got)
	}
	host.off = 0.01
	if got := s.pawnEdges(pawn); !pressed(got, fireButton) {
		t.Fatalf("0.01 rad off its target the pawn did not fire: %v", got)
	}
}

// Catches: an engage state that leaves m_targetAngleEpsilonRadians unset (every Archives unit's: 0x11E3 n29, 0x1251 n26 and n29,
// 0xD9F n31) pressing at any angle. The factory's tolerance is cos 10 degrees for it, and for an epsilon whose cosine is not
// positive: 0.2 rad (11.5 degrees) off it does not press, 0.15 rad (8.6 degrees) off it does.
func TestAnEngageStateWithNoAngleWaitsForTenDegrees(t *testing.T) {
	for _, epsilon := range []expr.Value{nil, 2.0} {
		s, c, pawn, host, ai := aimStage(t)
		read := func(field string, _ int, _ expr.Value) expr.Value {
			if field == "m_targetAngleEpsilonRadians" {
				return epsilon
			}
			return nil
		}
		c.ai.Request(nodes.AIState{Kind: ai.Engage, Entity: 7, Key: [3]int{1, 3, 1}, Read: read, Fields: map[string]expr.Value{
			ai.EngageInput: expr.Asset{GUID: ai.FireInput}, ai.EngageRange: 40.0,
		}}, true)
		c.target, c.targets[0] = 9, 9
		c.ai.Perceive(1, expr.Vec3{}, []driver.Perceived{{Entity: 9, Position: expr.Vec3{Z: 5}, Visible: true}})
		host.off = 0.2
		if got := s.pawnEdges(pawn); pressed(got, fireButton) {
			t.Fatalf("epsilon %v: 0.2 rad off the pawn fired: %v", epsilon, got)
		}
		host.off = 0.15
		if got := s.pawnEdges(pawn); !pressed(got, fireButton) {
			t.Fatalf("epsilon %v: 0.15 rad off the pawn did not fire: %v", epsilon, got)
		}
	}
}

// Catches: the made engage loop pressed its input inside the state's m_minRange and while its m_extraFireCondition was false,
// which the filler's route (driver.AIEngine.EngageFire) refuses: the Heavy Assault's aim states 0x1251 n26 / n29 name global
// #9134 as that condition; 0xC7C n17 holds m_minRange 8.
func TestAMadeEngageStateKeepsItsMinimumRangeAndExtraFireCondition(t *testing.T) {
	cases := []struct {
		name      string
		minRange  expr.Value
		condition expr.Value
		fires     bool
	}{
		{"foe at 5 m inside a minimum range of 8", 8.0, nil, false},
		{"extra fire condition false", nil, false, false},
		{"minimum range 1 and the condition true", 1.0, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, c, pawn, _, ai := aimStage(t)
			read := func(field string, _ int, _ expr.Value) expr.Value {
				switch field {
				case "m_minRange":
					return tc.minRange
				case "m_extraFireCondition":
					return tc.condition
				}
				return nil
			}
			c.ai.Request(nodes.AIState{Kind: ai.Engage, Entity: 7, Key: [3]int{1, 3, 1}, Read: read, Fields: map[string]expr.Value{
				ai.EngageInput: expr.Asset{GUID: ai.FireInput}, ai.EngageRange: 40.0,
			}}, true)
			c.target, c.targets[0] = 9, 9
			c.ai.Perceive(1, expr.Vec3{}, []driver.Perceived{{Entity: 9, Position: expr.Vec3{Z: 5}, Visible: true}})
			if got := pressed(s.pawnEdges(pawn), fireButton); got != tc.fires {
				t.Fatalf("fire pressed %v, want %v", got, tc.fires)
			}
		})
	}
}

// Catches: a unit's sight ray begun at its pawn's middle, not at the eye its controller names (STUAITargetingComponent
// m_eyeHardPoint 0x0DC0000000000012 on the Trooper's 0x1D41).
func TestAUnitSeesFromTheEyeItsControllerNames(t *testing.T) {
	s, c, pawn, host, _ := aimStage(t)
	host.eye, host.eyeAt = 0x0DC0000000000012, expr.Vec3{Y: 1.62}
	c.Record = graph.Entity{ComponentFields: map[string]data.Object{fireControlClass: {eyeField: "0x0DC0000000000012"}}}
	s.seesTarget(pawn, 9)
	if host.from != host.eyeAt {
		t.Errorf("the sight ray began at %v, want the eye hard point at %v", host.from, host.eyeAt)
	}
	c.Record = graph.Entity{}
	s.seesTarget(pawn, 9)
	if host.from != sightFrom(pawn) {
		t.Errorf("with no eye named the ray began at %v, want the pawn's middle %v", host.from, sightFrom(pawn))
	}
}
