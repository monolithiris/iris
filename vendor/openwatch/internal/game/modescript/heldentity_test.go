// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// placedFacts is twoTeams with the match's places and definitions of its players' bodies and of one made unit.
type placedFacts struct {
	*facts
	at          map[uint32]expr.Vec3
	definitions map[uint32]uint64
}

func (f placedFacts) Position(entity uint32) (expr.Vec3, bool) { at, ok := f.at[entity]; return at, ok }
func (f placedFacts) DefinitionOf(entity uint32) (uint64, bool) {
	d, ok := f.definitions[entity]
	return d, ok
}

// heroRoster is a roster of one hero record whose m_gameplayEntity is body.
type heroRoster struct{ hero, body uint64 }

func (r heroRoster) HeroBody(hero uint64) (uint64, bool) { return r.body, hero == r.hero }
func (r heroRoster) RosterHeroes() (expr.Array, bool)    { return nil, false }

// Catches: the mode world leaving STUConfigVarIsMatchingAIGameplayType to Native (0x0D1C n44, Uprising's wave maker, read null 167,091 times
// in the census: its count of a unit type's living units was always 0), STUConfigVarFindOutlierEntity (Retribution's 0x105C n153, null
// 20,281 times) and STUConfigVarGetEntityScale. The mode world holds what the match has facts of (a made unit), places the players' bodies
// where the match does (Facts.Position) and knows their definitions (DefinitionFacts):.
func TestTheModeWorldAnswersTheHeldEntityQuestions(t *testing.T) {
	t.Parallel()
	const unit, stranger = 0x2001, 0xBEEF
	const hero, body = 0x0750000000000101, 0x030000000000184A
	match := placedFacts{facts: twoTeams(),
		at:          map[uint32]expr.Vec3{0xA101: {X: 0}, 0xA102: {X: 2}, 0xA103: {X: 100}, unit: {X: 4}},
		definitions: map[uint32]uint64{unit: body, 0xA101: 0x0300000000000002}}
	entityFacts := func(entity uint32) (driver.EntityFacts, bool) { return driver.EntityFacts{}, entity == unit }
	heroType := fmt.Sprintf(`{"$": "STUConfigVarIdentifier", "m_identifier": "0x%016X"}`, uint64(hero))
	gameplay := func(entity int) string {
		return `{"$": "STUConfigVarIsMatchingAIGameplayType", "m_bodyEntity": ` + dynamic(entity) + `, "m_heroType": ` + heroType + `}`
	}
	scale := func(entity int) string {
		return `{"$": "STUConfigVarGetEntityScale", "m_entity": ` + dynamic(entity) + `}`
	}
	outlier := `{"$": "STUConfigVarFindOutlierEntity", "m_entities": ` + dynamic(9) + `, "m_threshold": {"$": "STUConfigVarFloat", "m_value": 50}}`
	store := madeGraphs(t, nil,
		setVarThen(1, 20, gameplay(10), 2), setVarThen(2, 21, gameplay(11), 3), setVarThen(3, 22, gameplay(12), 4),
		setVarThen(4, 23, scale(10), 5), setVarThen(5, 24, scale(12), 6), setVar(6, 25, outlier))
	r, err := Start(Config{Graphs: store, Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity, Facts: match,
		EntityFacts: entityFacts, Roster: heroRoster{hero, body}})
	if err != nil {
		t.Fatal(err)
	}
	write := func(id int, v expr.Value) { r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: id}, true, v) }
	write(10, expr.Entity{ID: unit})
	write(11, expr.Entity{ID: 0xA101})
	write(12, expr.Entity{ID: stranger})
	write(9, expr.Array{expr.Entity{ID: 0xA101}, expr.Entity{ID: 0xA102}, expr.Entity{ID: stranger}, expr.Entity{ID: 0xA103}})
	runFor(r, 0, 2)
	for _, c := range []struct {
		name string
		id   int
		want expr.Value
	}{
		{"the unit made from the hero's gameplay entity", 20, true},
		{"a player's body of another definition", 21, false},
		{"an entity the match does not know", 22, nil},
		{"the scale of the unit", 23, 1.0},
		{"the scale of an entity the match does not know", 24, nil},
		{"the body far from the others (centroid 34, 66 away)", 25, expr.Entity{ID: 0xA103}},
	} {
		if got := varOf(r, c.id); got != c.want {
			t.Errorf("%s: %#v, want %#v", c.name, got, c.want)
		}
	}
}

// setVarThen is setVar followed by the action at next.
func setVarThen(pos, id int, value string, next int) string {
	return madeNode(pos, -1, "STUStatescriptActionSetVar", `, "m_out_Var": `+dynamic(id)+`, "m_value": `+value+`, "m_outPlug": `+toAction(next))
}

// turnedFacts is twoTeams with the rotation of one hosted object (RotationFacts).
type turnedFacts struct {
	*facts
	turns map[uint32][4]float64
}

func (f turnedFacts) Rotation(entity uint32) ([4]float64, bool) {
	t, ok := f.turns[entity]
	return t, ok
}

// Catches: the mode world leaving STUConfigVarGetEntityLeftVector to Native (Uprising's hack director 0x0D48 n145 asks it of a hack
// terminal, null 4 of 4 in the census).: row 0 of a held entity's transform, no value for one the
// lookup does not find; the forward axis is row 2 of the same matrix. A terminal turned a quarter about +Y faces +X
// and has its left axis on -Z.
func TestTheModeWorldAnswersTheLeftAxisOfAnEntityItPlaces(t *testing.T) {
	t.Parallel()
	const terminal, stranger = 0x80000196, 0xBEEF
	half := math.Sqrt(0.5)
	match := turnedFacts{facts: twoTeams(), turns: map[uint32][4]float64{terminal: {0, half, 0, half}}}
	axis := func(class string, entity int) string {
		return `{"$": "` + class + `", "m_entity": ` + dynamic(entity) + `}`
	}
	store := madeGraphs(t, nil, setVarThen(1, 20, axis("STUConfigVarGetEntityLeftVector", 10), 2),
		setVarThen(2, 21, axis("STUConfigVarGetEntityForwardVector", 10), 3), setVar(3, 22, axis("STUConfigVarGetEntityLeftVector", 11)))
	r, err := Start(Config{Graphs: store, Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity, Facts: match})
	if err != nil {
		t.Fatal(err)
	}
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 10}, true, expr.Entity{ID: terminal})
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 11}, true, expr.Entity{ID: stranger})
	runFor(r, 0, 2)
	near := func(v expr.Value, want expr.Vec3) bool {
		got, ok := v.(expr.Vec3)
		return ok && math.Abs(got.X-want.X) < 1e-6 && math.Abs(got.Y-want.Y) < 1e-6 && math.Abs(got.Z-want.Z) < 1e-6
	}
	if got := varOf(r, 20); !near(got, expr.Vec3{Z: -1}) {
		t.Errorf("the terminal's left axis %#v, want (0, 0, -1)", got)
	}
	if got := varOf(r, 21); !near(got, expr.Vec3{X: 1}) {
		t.Errorf("the terminal's forward axis %#v, want (1, 0, 0)", got)
	}
	if got := varOf(r, 22); got != nil {
		t.Errorf("the left axis of an entity the match does not know %#v, want no value", got)
	}
}

// Catches: the mode world answering only GetEntityHealth, GetEntityMaxHealth and, in a mission alone, GetEntityCombinedHealth of
// an entity's pools (nil for a list outside the three, and the combined maxima and the flagged sums left to Native: the
// static mode-world gaps). Every health class is now the client's evaluator over the pools the match keeps of the entity
// : the null id 0, an entity the match
// keeps no pools of no value.
func TestTheModeWorldReadsEveryHealthClassFromTheMatchsPools(t *testing.T) {
	t.Parallel()
	const unit, stranger = 0x2001, 0xBEEF
	pools := driver.Pools{Now: [3]float64{150, 50, 0}, Most: [3]float64{200, 50, 0}, FlaggedNow: [3]float64{100, 50, 0}, FlaggedMost: [3]float64{150, 50, 0}}
	keeps := func(entity uint32) (driver.Pools, bool) { return pools, entity == unit }
	health := func(class string, entity int, kind int) string {
		list := ""
		if kind >= 0 {
			list = fmt.Sprintf(`, "m_healthType": {"$": "STUConfigVarHealthType", "m_healthType": %d}`, kind)
		}
		return `{"$": "` + class + `", "m_entity": ` + dynamic(entity) + list + `}`
	}
	store := madeGraphs(t, nil,
		setVarThen(1, 20, health("STUConfigVarGetEntityCombinedHealth", 10, -1), 2),
		setVarThen(2, 21, health("STUConfigVarGetEntityCombinedMaxHealth", 10, -1), 3),
		setVarThen(3, 22, health("STUConfigVarGetEntityCombinedRestorableHealth", 10, -1), 4),
		setVarThen(4, 23, health("STUConfigVarGetEntityCombinedMaxRestorableHealth", 10, -1), 5),
		setVarThen(5, 24, health("STUConfigVarGetEntityHealth", 10, 1), 6),
		setVarThen(6, 25, health("STUConfigVarGetEntityMaxHealth", 10, 0), 7),
		setVarThen(7, 26, health("STUConfigVarGetEntityHealth", 10, 5), 8),
		setVarThen(8, 27, health("STUConfigVarGetEntityCombinedHealth", 11, -1), 9),
		setVar(9, 28, health("STUConfigVarGetEntityCombinedMaxHealth", 12, -1)))
	r, err := Start(Config{Graphs: store, Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity, Facts: twoTeams(), Pools: keeps})
	if err != nil {
		t.Fatal(err)
	}
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 10}, true, expr.Entity{ID: unit})
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 11}, true, expr.Entity{ID: stranger})
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 12}, true, expr.Entity{ID: expr.InvalidEntity})
	runFor(r, 0, 2)
	for _, c := range []struct {
		name string
		id   int
		want expr.Value
	}{
		{"the combined health", 20, 200.0},
		{"the combined maxima", 21, 250.0},
		{"the flagged health", 22, 150.0},
		{"the flagged maxima", 23, 200.0},
		{"the armour now", 24, 50.0},
		{"the health's most", 25, 200.0},
		{"a list outside the three", 26, 0.0},
		{"an entity the match keeps no pools of", 27, nil},
		{"the null id", 28, 0.0},
	} {
		if got := varOf(r, c.id); got != c.want {
			t.Errorf("%s: %#v, want %#v", c.name, got, c.want)
		}
	}
}

// The mode world answers STUConfigVarGetMasterEntity and STUConfigVarGetEntityFacingVector as the client's evaluators do: the master
// is the first entity with the mode component; the facing of a placed object (
// , no view component) its transform's forward axis; an entity the match does not place has no value. Both had no
// unanswered ask in the census (batch 3).
func TestTheModeWorldAnswersTheMasterAndTheFacingAsTheClient(t *testing.T) {
	t.Parallel()
	const terminal, stranger = 0x80000196, 0xBEEF
	half := math.Sqrt(0.5)
	match := turnedFacts{facts: twoTeams(), turns: map[uint32][4]float64{terminal: {0, half, 0, half}}}
	facing := func(entity int) string {
		return `{"$": "STUConfigVarGetEntityFacingVector", "m_entity": ` + dynamic(entity) + `}`
	}
	store := madeGraphs(t, nil, setVarThen(1, 20, `{"$": "STUConfigVarGetMasterEntity"}`, 2), setVarThen(2, 21, facing(10), 3),
		setVar(3, 22, facing(11)))
	r, err := Start(Config{Graphs: store, Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity, Facts: match})
	if err != nil {
		t.Fatal(err)
	}
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 10}, true, expr.Entity{ID: terminal})
	r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 11}, true, expr.Entity{ID: stranger})
	runFor(r, 0, 2)
	if got := varOf(r, 20); got != (expr.Entity{ID: modeEntity}) {
		t.Errorf("the master %#v, want the mode entity", got)
	}
	if got, ok := varOf(r, 21).(expr.Vec3); !ok || math.Abs(got.X-1) > 1e-6 || math.Abs(got.Y) > 1e-6 || math.Abs(got.Z) > 1e-6 {
		t.Errorf("the terminal's facing %#v, want (1, 0, 0)", varOf(r, 21))
	}
	if got := varOf(r, 22); got != nil {
		t.Errorf("the facing of an entity the match does not place %#v, want no value", got)
	}
}
