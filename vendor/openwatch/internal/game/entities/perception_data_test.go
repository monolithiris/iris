// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// The controller and pawn of the staged units, and the entities staged around them.
const (
	stageController uint32 = 0x500
	stagePawn       uint32 = 0x501
	nearFoe         uint32 = 0x601 // 3 m ahead
	farFoe          uint32 = 0x602 // 25 m ahead
	stageAlly       uint32 = 0x603 // 2 m ahead, of the unit's team
)

// stagedUnit runs a unit's controller graphs of the data on a controller whose pawn stands at the origin facing +Z, alive, for
// a second, with an AI engine of its own: the engine then holds the states its graphs have on.
func stagedUnit(t *testing.T, vars map[int]expr.Value, graphs ...int) (*driver.AIEngine, *driver.BodyScript) {
	t.Helper()
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	hooks := driver.AIHooks{Request: engine.Request, Engine: engine, Controller: stageController,
		Pools: func(entity uint32) (driver.Pools, bool) {
			if entity != stagePawn {
				return driver.Pools{}, false
			}
			return driver.WholePools([3]float64{200}, [3]float64{200}), true
		},
	}
	script, err := driver.New(driver.Config{
		Entity: stageController, Quanta: world.TickMicroseconds, Initial: graphs, Graphs: gamedatatest.Graphs(t), Names: scripttest.Names(),
		NoOwner: true, CatchUp: driver.ServerCatchUp,
		Wire: func(s *driver.BodyScript) {
			s.World.AI = hooks
			s.World.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
				if entity == stageController {
					return driver.EntityFacts{Player: true, Pawn: stagePawn, Controlled: stagePawn, Controller: stageController, Bot: true}, true
				}
				return driver.EntityFacts{}, false
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for id, v := range vars {
		script.Comp.Set(id, v)
	}
	for frame := 1; float64(frame)*world.TickSeconds <= 1; frame++ {
		script.Run(driver.Command{Frame: frame})
		engine.Choose()
	}
	return engine, script
}

// stagedPick tells the engine what its pawn perceives and returns the target its slot 0 selection picks.
func stagedPick(engine *driver.AIEngine, now float64, seen ...driver.Perceived) uint32 {
	engine.Perceive(now, expr.Vec3{}, seen)
	records, _ := engine.Records()
	selection := entities.TargetSelectors(engine, 0)
	allow, listed := selection.AllowList()
	return selection.Pick(stagePawn, entities.Candidates(records, allow, listed, expr.Vec3{}, expr.Vec3{Z: 1}, func(uint32) (expr.Vec3, bool) {
		return expr.Vec3{}, false
	}), nil)
}

func ahead(entity uint32, metres float64, visible, ally bool) driver.Perceived {
	return driver.Perceived{Entity: entity, Position: expr.Vec3{Z: metres}, Visible: visible, Ally: ally, Character: true, Participant: true}
}

// Catches: a unit's target chosen by hand rules rather than by its graph's selectors and filters (unit AI specification, C4, U3):
// a foe it does not see was no candidate at all, an ally was never one, the target filters (AlliesTargetFilter,
// CanSeeTargetFilter) were filed and read by nothing. For a unit type of each mission, on its controller graphs of the data:
// - the Enforcer (Retribution, Storm Rising: 0x142A, 0x13E9): 0x142A n7 DoNotPerceiveAllies is on (#7556 is 0), so it does
// not perceive allies; an ally it is told of anyway is rejected by 0x13E9 n12 (m_rejectAllies 1); a foe 25 m off that it
// sees beats one 3 m off behind a wall (n11 TargetSelectorCanSee 12 against n10's Range ramp 10 at 0.5 m to 0.01 at #7198),
// and of two it sees the nearer wins; the one behind the wall is still its target when it sees no other (its table keeps it);
// - the OR14 (Uprising: 0x0D80, 0x0DEE): the same by 0x0D80 n7, 0x0DEE n7 (rejectAllies) and n9 (CanSee);
// - Bastion in the street (Uprising: 0x0D80, 0x0EA2): 0x0EA2 n16 CanSeeTargetFilter (m_rejectCantSee 1) is on only while n15's
// condition on its entity's #5512 and #6739 holds (the Stacks of the hero's 0x083E n6 and n20 write them); then it rejects a
// foe it does not see, so with only foes behind walls it has no target; without them it holds the nearer it remembers;
// - the Trooper (Retribution, Storm Rising: 0x142A, 0x11E3, whose selectors name no allies filter): its 0x142A n7 keeps allies
// out of its perception, so an ally beside it is never perceived.
func TestAUnitChoosesItsTargetByItsGraphsSelectorsAndFilters(t *testing.T) {
	for _, tc := range []struct {
		name     string
		graphs   []int
		vars     map[int]expr.Value
		allyFilt bool // its selection rejects a perceived ally
		canSeeF  bool // its selection rejects a foe it does not see
	}{
		{"Enforcer", []int{0x142A, 0x13E9}, nil, true, false},
		{"OR14", []int{0x0D80, 0x0DEE}, nil, true, false},
		{"Bastion (street)", []int{0x0D80, 0x0EA2}, nil, true, false},
		{"Bastion (street), configured", []int{0x0D80, 0x0EA2}, map[int]expr.Value{5512: true, 6739: true}, true, true},
		{"Trooper", []int{0x142A, 0x11E3}, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine, _ := stagedUnit(t, tc.vars, tc.graphs...)
			if len(engine.StatesOf(map[string]bool{"STUStatescriptStateTargetSelectorCanSee": true})) == 0 {
				t.Fatal("no TargetSelectorCanSee state is on after a second")
			}
			if engine.PerceivesAllies() {
				t.Error("DoNotPerceiveAllies is not on: the unit perceives its allies")
			}
			if got := stagedPick(engine, 1, ahead(stageAlly, 2, true, true)); tc.allyFilt && got != 0 {
				t.Errorf("an ally it is told of is its target (%08X), want it rejected", got)
			} else if !tc.allyFilt {
				t.Logf("with only an ally told of, its selection takes %08X (no allies filter: its perception keeps allies out)", got)
			}
			engine, _ = stagedUnit(t, tc.vars, tc.graphs...)
			got := stagedPick(engine, 1, ahead(nearFoe, 3, false, false), ahead(farFoe, 25, true, false))
			if got != farFoe {
				t.Errorf("a foe it sees 25 m off against one behind a wall 3 m off: %08X, want the one it sees %08X", got, farFoe)
			}
			if got := stagedPick(engine, 2, ahead(nearFoe, 3, true, false), ahead(farFoe, 25, true, false)); got != nearFoe {
				t.Errorf("of two foes it sees, 3 m and 25 m off: %08X, want the nearer %08X", got, nearFoe)
			}
			got = stagedPick(engine, 3, ahead(nearFoe, 3, false, false), ahead(farFoe, 25, false, false))
			switch {
			case tc.canSeeF && got != 0:
				t.Errorf("with both foes behind walls its CanSeeTargetFilter leaves it %08X, want none", got)
			case !tc.canSeeF && got != nearFoe:
				t.Errorf("with both foes out of sight it holds %08X, want the nearer it remembers %08X", got, nearFoe)
			}
			if got := stagedPick(engine, 4, ahead(farFoe, 25, false, false)); !tc.canSeeF && got != farFoe {
				t.Errorf("once the near foe is no longer listed (dead, phased, gone) it holds %08X, want %08X", got, farFoe)
			}
		})
	}
}

// stagedPickOf tells the engine what its pawn perceives and returns the target its selection of a slot picks.
func stagedPickOf(engine *driver.AIEngine, slot int, now float64, seen ...driver.Perceived) uint32 {
	engine.Perceive(now, expr.Vec3{}, seen)
	records, _ := engine.Records()
	selection := entities.TargetSelectors(engine, slot)
	allow, listed := selection.AllowList()
	return selection.Pick(stagePawn, entities.Candidates(records, allow, listed, expr.Vec3{}, expr.Vec3{Z: 1}, func(uint32) (expr.Vec3, bool) {
		return expr.Vec3{}, false
	}), nil)
}

// Catches: STUStatescriptStateRangeEnvelopeTargetFilter read by nothing, so a controller took a target its graph bounds out.
// 0x0DE7 (the AI of 0x195C) rates its slot 1 by n30's filter m_rejectBeyondRange 25 (with n31 CanSeeTargetFilter, n32's
// Range ramp 1 to 20 m, n34 rejectAllies): a foe it sees 30 m off is no target of the slot, one 20 m off is.
func TestARangeEnvelopeFilterRejectsAFoeBeyondItsRange(t *testing.T) {
	engine, _ := stagedUnit(t, nil, 0x0DE7)
	if len(engine.StatesOf(map[string]bool{"STUStatescriptStateRangeEnvelopeTargetFilter": true})) == 0 {
		t.Fatal("no RangeEnvelopeTargetFilter is on after a second")
	}
	if got := stagedPickOf(engine, 1, 1, ahead(farFoe, 30, true, false)); got != 0 {
		t.Errorf("a foe 30 m off is slot 1's target %08X, want none beyond 25 m", got)
	}
	if got := stagedPickOf(engine, 1, 2, ahead(nearFoe, 20, true, false)); got != nearFoe {
		t.Errorf("a foe 20 m off: %08X, want %08X", got, nearFoe)
	}
}
