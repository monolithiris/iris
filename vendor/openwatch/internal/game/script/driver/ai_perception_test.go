// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// The controller and pawn of the staged unit, and the entities staged around it.
const (
	tableController uint32 = 0x500
	tablePawn       uint32 = 0x501
	nearFoe         uint32 = 0x601
	farFoe          uint32 = 0x602
	stageAlly       uint32 = 0x603
)

// tableUnit runs the Enforcer's controller graphs of the data (0x142A, 0x13E9) on a controller whose pawn is alive, for a
// second, with an AI engine of its own.
func tableUnit(t *testing.T) (*driver.AIEngine, *driver.BodyScript) {
	t.Helper()
	engine := driver.NewAIEngine(scripttest.Names().AI())
	script, err := driver.New(driver.Config{
		Entity: tableController, Quanta: world.TickMicroseconds, Initial: []int{0x142A, 0x13E9}, Graphs: gamedatatest.Graphs(t),
		Names: scripttest.Names(), NoOwner: true, CatchUp: driver.ServerCatchUp,
		Wire: func(s *driver.BodyScript) {
			s.World.AI = driver.AIHooks{Request: engine.Request, Engine: engine, Controller: tableController,
				Pools: func(entity uint32) (driver.Pools, bool) {
					return driver.WholePools([3]float64{200}, [3]float64{200}), entity == tablePawn
				},
			}
			s.World.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
				if entity == tableController {
					return driver.EntityFacts{Player: true, Pawn: tablePawn, Controlled: tablePawn, Controller: tableController, Bot: true}, true
				}
				return driver.EntityFacts{}, false
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for frame := 1; float64(frame)*world.TickSeconds <= 1; frame++ {
		script.Run(driver.Command{Frame: frame})
		engine.Choose()
	}
	return engine, script
}

func ahead(entity uint32, metres float64, visible, ally bool) driver.Perceived {
	return driver.Perceived{Entity: entity, Position: expr.Vec3{Z: metres}, Visible: visible, Ally: ally, Character: true, Participant: true}
}

// Catches: the perception config vars of a controller answered from nothing (unit AI specification, B2): AITargetNotVisibleTime
// read the record's float through Native (2,848 nulls in Uprising's census), GetClosestAITarget and GetNumVisibleAITargets
// likewise, AICanSeeTarget by a ray of its own. They are now the controller's table (driver.AIEngine.Perceive): on the
// Enforcer's graphs of the data, a foe seen at 1 s and behind a wall from 2 s on reads not visible for 2.5 s at 3.5 s, one it sees 0 s; its visible time is 1 s at 2 s; AICanSeeTarget follows the record; the closest is the nearest record, seen or not, and
// an ally's only when asked; the visible count within 30 m of characters counts the foes it sees there; an entity it never saw
// reads FLT_MAX (the class's no-record answer).
func TestAControllersTableAnswersItsPerceptionConfigVars(t *testing.T) {
	engine, script := tableUnit(t)
	inst := script.Comp.Running(0x13E9)
	if inst == nil {
		t.Fatal("0x13E9 does not run")
	}
	owner := expr.Config{"$": "STUConfigVarGetOwner"}
	ask := func(cfg expr.Config) expr.Value { return inst.Evaluate(cfg, nil) }
	notVisible := func(target uint32) expr.Value {
		return ask(expr.Config{"$": expr.AIRecordFloatClass, "m_perceiver": owner, "m_target": entityRef(inst, target)})
	}
	engine.Perceive(1, expr.Vec3{}, []driver.Perceived{ahead(nearFoe, 5, true, false), ahead(farFoe, 40, true, false)})
	engine.Perceive(2, expr.Vec3{}, []driver.Perceived{ahead(nearFoe, 6, false, false), ahead(farFoe, 40, true, false)})
	if got := expr.Float(ask(expr.Config{"$": expr.AIRecordFloat2Class, "m_perceiver": owner, "m_target": entityRef(inst, farFoe)})); got != 1 {
		t.Errorf("visible time of the foe seen since 1 s, at 2 s: %v, want 1", got)
	}
	if got := expr.Float(notVisible(farFoe)); got != 0 {
		t.Errorf("not-visible time of a foe it sees: %v, want 0", got)
	}
	engine.Perceive(3.5, expr.Vec3{}, []driver.Perceived{ahead(nearFoe, 6, false, false), ahead(farFoe, 40, true, false), ahead(stageAlly, 2, true, true)})
	if got := expr.Float(notVisible(nearFoe)); math.Abs(got-2.5) > 1e-9 {
		t.Errorf("not-visible time of the foe last seen at 1 s, at 3.5 s: %v, want 2.5", got)
	}
	if got := expr.Float(notVisible(0x7FF)); got != float64(math.MaxFloat32) {
		t.Errorf("not-visible time of an entity never seen: %v, want FLT_MAX", got)
	}
	see := func(target uint32) expr.Value {
		return ask(expr.Config{"$": expr.AIRecordEngagedClass, "m_perceiver": owner, "m_target": entityRef(inst, target)})
	}
	if see(nearFoe) != false || see(farFoe) != true {
		t.Errorf("AICanSeeTarget: the foe behind the wall %v, the one in sight %v; want false, true", see(nearFoe), see(farFoe))
	}
	closest := func(allies bool) uint32 {
		return expr.ToEntity(ask(expr.Config{"$": expr.AIRecordNearestClass, "m_targeter": owner, "m_includeAllies": expr.Config{"$": "STUConfigVarBool", "m_value": boolNumber(allies)}}))
	}
	if got := closest(false); got != nearFoe {
		t.Errorf("closest AI target: %08X, want the foe last seen 5 m off %08X", got, nearFoe)
	}
	if got := closest(true); got != stageAlly {
		t.Errorf("closest AI target with allies: %08X, want the ally 2 m off %08X", got, stageAlly)
	}
	count := expr.Int(ask(expr.Config{"$": expr.AIRecordCountClass, "m_targeter": owner, "m_optWithinRange": expr.Config{"$": "STUConfigVarInt", "m_value": 50},
		"m_includeAllies": expr.Config{"$": "STUConfigVarBool", "m_value": 0}, "m_onlyCharacters": expr.Config{"$": "STUConfigVarBool", "m_value": 1}}))
	if count != 1 {
		t.Errorf("visible targets within 50 m, no allies: %d, want 1 (the foe in sight; the other is behind a wall, the ally left out)", count)
	}
}

// entityRef is a config var that reads an entity: an instance variable the test writes it into.
func entityRef(inst *runtime.Instance, id uint32) expr.Config {
	const slot = 0x7F01
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: slot}, true, expr.Entity{ID: id})
	return expr.Config{"$": "STUConfigVarDynamic", "m_identifier": slot, "m_global": 0}
}

func boolNumber(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// Catches: a candidate the pawn has not seen yet left out of the table, so a unit with no line of sight to the player held no
// record of him and its pick had nothing to take (the server's own rule, INFERRED). The console's calls the record
// writer for every candidate with no sight test before it; a new record is not visible until a sight test passes,
// and its not-visible clock runs from its making.
func TestATableHoldsACandidateItHasNotSeen(t *testing.T) {
	engine := driver.NewAIEngine(scripttest.Names().AI())
	engine.Perceive(1, expr.Vec3{}, []driver.Perceived{ahead(farFoe, 60, false, false)})
	engine.Perceive(2.5, expr.Vec3{}, []driver.Perceived{ahead(farFoe, 60, false, false)})
	records, _ := engine.Records()
	if len(records) != 1 || records[0].Entity != farFoe || records[0].Visible || records[0].NotVisibleFor != 1.5 ||
		records[0].Position != (expr.Vec3{Z: 60}) {
		t.Fatalf("the table after a foe listed unseen at 1 s and 2.5 s: %+v; want its record, not visible for 1.5 s, at its place", records)
	}
}
