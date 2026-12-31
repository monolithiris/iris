// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// heldCtx is a class context whose world holds every entity and whose host answers names and component 78.
type heldCtx struct {
	*classCtx
	facts map[string]expr.Value
}

func (c heldCtx) EntityValid(uint32) bool { return true }
func (c heldCtx) Asks() bool              { return true }
func (c heldCtx) Setting(int) expr.Value  { return nil }
func (c heldCtx) GameMode() uint64        { return 0 }
func (c heldCtx) Fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	v, ok := c.facts[class]
	return v, ok
}

func vecCfg(x, y, z float64) map[string]any {
	return map[string]any{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": x, "y": y, "z": z}}
}

// Catches: STUConfigVarGetVec2AnglesBetweenVec3s swapping yaw/pitch or their order, losing the degree scale, the [-pi, pi] wrap, the
// normalisation, or answering for a zero direction.
func TestClass9B5656C5IsTheAngleBetweenDirections(t *testing.T) {
	harvest(t, expr.AngleDeltaClass, 3) // the hero graphs carry it (Roadhog, Sigma, Soldier: 76, D.Va...)
	cfg := func(a, b map[string]any) expr.Config {
		return expr.Config{"$": expr.AngleDeltaClass, "m_vecFrom": a, "m_vecTo": b}
	}
	near := func(got expr.Value, x, y float64) bool {
		v, ok := got.(expr.Vec3)
		return ok && math.Abs(v.X-x) < 1e-3 && math.Abs(v.Y-y) < 1e-3 && v.Z == 0
	}
	ctx := newClassCtx()
	// +z to +x: yaw atan2(x, z) goes 0 -> 90
	if got := expr.Evaluate(cfg(vecCfg(0, 0, 1), vecCfg(5, 0, 0)), ctx); !near(got, 90, 0) {
		t.Fatalf("z to x: %v", got)
	}
	// level to down: pitch asin(-y) goes 0 -> 90
	if got := expr.Evaluate(cfg(vecCfg(0, 0, 2), vecCfg(0, -1, 1)), ctx); !near(got, 0, 45) {
		t.Fatalf("level to 45 down: %v", got)
	}
	// yaw 170 to -170 wraps to +20
	a, b := 170*math.Pi/180, -170*math.Pi/180
	if got := expr.Evaluate(cfg(vecCfg(math.Sin(a), 0, math.Cos(a)), vecCfg(math.Sin(b), 0, math.Cos(b))), ctx); !near(got, 20, 0) {
		t.Fatalf("wrap: %v", got)
	}
	if got := expr.Evaluate(cfg(vecCfg(0, 0, 0), vecCfg(1, 0, 0)), ctx); got != nil {
		t.Fatalf("zero direction: %v, want no value", got)
	}
}

// Catches: STUConfigVarGetEntityGender, STUConfigVarGetEntityHeroName and STUConfigVarGetEntityName answering anything but the stock
// failure values for the null id or an unheld entity, or ignoring the host's fact for a held one.
func TestClassesFA6A7E25A91790D5CD7F3617AskTheEntity(t *testing.T) {
	for _, c := range []string{expr.EntityVoiceClass, expr.EntityPlayerNameClass, expr.EntityNameClass} {
		harvest(t, c, 3)
	}
	unset := func(class string) expr.Config { return expr.Config{"$": class} }
	ctx := newClassCtx() // its world holds no entity
	if got := expr.Evaluate(unset(expr.EntityVoiceClass), ctx); got != nil {
		t.Fatalf("FA6A7E25 null: %v", got)
	}
	if got := expr.Evaluate(unset(expr.EntityPlayerNameClass), ctx); got != "" {
		t.Fatalf("A91790D5 null: %#v, want the empty string", got)
	}
	if got := expr.Evaluate(unset(expr.EntityNameClass), ctx); got != nil {
		t.Fatalf("CD7F3617 null: %v", got)
	}
	self := map[string]any{"$": "STUConfigVarGetOwner"} // the owner entity (77)
	held := heldCtx{classCtx: newClassCtx(), facts: map[string]expr.Value{expr.EntityPlayerNameClass: "Player", expr.EntityNameClass: "Tracer"}}
	held.classCtx.owner = expr.Entity{ID: 77}
	if got := expr.Evaluate(expr.Config{"$": expr.EntityPlayerNameClass, "m_entity": self}, held); got != "Player" {
		t.Fatalf("A91790D5 held: %#v", got)
	}
	if got := expr.Evaluate(expr.Config{"$": expr.EntityNameClass, "m_entity": self}, held); got != "Tracer" {
		t.Fatalf("CD7F3617 held: %#v", got)
	}
	if got := expr.Evaluate(expr.Config{"$": expr.EntityVoiceClass, "m_entity": self}, held); got != nil {
		t.Fatalf("FA6A7E25 held without component 78: %v", got)
	}
	held.facts[expr.EntityVoiceClass] = int32(3)
	if got := expr.Evaluate(expr.Config{"$": expr.EntityVoiceClass, "m_entity": self}, held); got != int32(3) {
		t.Fatalf("FA6A7E25 held with the host's fact: %v", got)
	}
}

// Catches: STUConfigVarGetEntityName leaving an id the world does not hold to Native (: lookup null al 0, no
// value), and STUConfigVarTuxViewModelArray answering a value (gp3).
func TestClassCD7F3617UnheldAndCCECB92DNoValue(t *testing.T) {
	var asked []string
	ctx := nativeCountCtx{classCtx: newClassCtx(), asked: &asked} // its world holds no entity
	ctx.owner = expr.Entity{ID: 77}
	cfg := expr.Config{"$": expr.EntityNameClass, "m_entity": map[string]any{"$": "STUConfigVarGetOwner"}}
	if v := expr.Evaluate(cfg, ctx); v != nil {
		t.Fatalf("CD7F3617 unheld: %v, want no value", v)
	}
	// CCECB92D sits inside view models (graph 0x2CF n17, a UX presenter), not where harvest looks
	list := expr.Config{"$": expr.ConfigVarListClass, "m_configVars": []any{map[string]any{"$": "STUConfigVarInt", "m_value": 3}}}
	if v := expr.Evaluate(list, ctx); v != nil {
		t.Fatalf("CCECB92D: %v, want no value", v)
	}
	if len(asked) != 0 {
		t.Fatalf("asked the world for %v; both answer without it", asked)
	}
}
