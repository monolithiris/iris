// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"fmt"
	"maps"
	"reflect"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// logCtx is an asking world that logs what it is asked: every Fact (answered with its class and entity) and every Native.
type logCtx struct {
	*classCtx
	log *[]string
}

func (logCtx) Asks() bool             { return true }
func (logCtx) Setting(int) expr.Value { return nil }
func (logCtx) GameMode() uint64       { return 0 }
func (c logCtx) Fact(class string, entity uint32, cfg expr.Config) (expr.Value, bool) {
	*c.log = append(*c.log, fmt.Sprintf("fact %s %d", class, entity))
	return class, true
}
func (c logCtx) Native(cfg expr.Config) expr.Value {
	*c.log = append(*c.log, fmt.Sprintf("native %v", cfg["$"]))
	return "native"
}

// A config var of the graph data (DecodeShared) reads its owner, its entity field and its resource fields once (compile): it
// answers and asks the world as the same config var made in code (Decode), which reads them by name at every evaluation.
func TestACompiledConfigVarAnswersAsOneMadeInCode(t *testing.T) {
	owner := `{"$": "STUConfigVarGetOwner"}`
	for _, raw := range []string{
		owner,
		`{"$": "STUConfigVarGetEntityYaw", "m_entity": ` + owner + `}`,
		`{"$": "STUConfigVarGetEntityYaw"}`, // no entity field: no entity
		`{"$": "STUConfigVarGetPetMaster", "m_petEntity": ` + owner + `}`,
		`{"$": "` + expr.VelocityClass + `", "m_entity": ` + owner + `}`, // the role table's entity_velocity, read by its name
		`{"$": "` + expr.PawnClass + `", "m_entity": ` + owner + `}`,
		`{"$": "STUConfigVarGetMasterEntity", "m_entity": ` + owner + `}`, // no fact: Native
		`{"$": "STUConfigVarZZResource", "m_resourceKey": "0x0", "m_b": "0x0000000000000002", "m_a": "0x0000000000000001"}`,
		`{"$": "STUConfigVarZZResource", "m_resourceKey": "0x0"}`,                                             // keyed, no reference: Native
		`{"$": "STUConfigVarZZResource", "m_resourceKey": "0x0000000000000005", "m_a": "0x0000000000000001"}`, // a gate no install holds
	} {
		shared, err := data.DecodeShared([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		var plain any
		if err := data.Decode([]byte(raw), &plain); err != nil {
			t.Fatal(err)
		}
		if expr.ReadingOf(plain).Has() || !expr.ReadingOf(shared).Has() {
			t.Fatalf("%s: the shared one is not compiled or the plain one is", raw)
		}
		read := func(cfg any) []any {
			var log []string
			ctx := logCtx{newClassCtx(), &log}
			v, ref := expr.Evaluate(cfg, ctx), expr.EvaluateRef(cfg, ctx)
			return []any{v, ref, log}
		}
		if got, want := read(shared), read(plain); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n compiled %v\n made in code %v", raw, got, want)
		}
		// a copy holds the compiled reading too: one whose fields change reads the new ones (configvar_classes_test's copies)
		copied, changed := maps.Clone(shared.(map[string]any)), maps.Clone(plain.(map[string]any))
		for _, field := range []string{"m_entity", "m_petEntity", "m_a"} {
			if _, ok := changed[field]; ok {
				copied[field], changed[field] = nil, nil
			}
		}
		if got, want := read(copied), read(changed); !reflect.DeepEqual(got, want) {
			t.Errorf("%s changed:\n compiled %v\n made in code %v", raw, got, want)
		}
	}
}
