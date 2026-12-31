// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// unansweredSink is a census that keeps the classes a world left unanswered.
type unansweredSink struct{ unanswered []string }

func (s *unansweredSink) Asked(_ *runtime.Instance, _ *graph.Node, class string, answered bool) {
	if !answered {
		s.unanswered = append(s.unanswered, class)
	}
}
func (s *unansweredSink) Ran(*runtime.Instance, *graph.Node, bool) {}

// Catches: a body's graphs reading STUConfigVarGetEntityScale of their own body through Native's table default (the census's most unanswered
// class: 01C7 n168, 427,571 of 427,571 in Uprising), and 1 for an entity the world does not hold.: the held
// entity's scale (1 on the server), no value for an id the world does not find.
func TestABodysWorldAnswersTheScaleOfTheEntitiesItHolds(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 455, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body, made, stranger uint32 = 0x80000300, 0x80000400, 0x80000500
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) { return driver.EntityFacts{}, entity == made }
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(455), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	sink := &unansweredSink{}
	runtime.Census = sink
	defer func() { runtime.Census = nil }()
	ctx := inst.Context(nil)
	scaleOf := func(entity uint32) expr.Value {
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 1}, true, expr.Entity{ID: entity})
		return expr.Evaluate(expr.Config{"$": expr.EntityScaleClass, "m_entity": expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 1, "m_global": 0}}, ctx)
	}
	for _, c := range []struct {
		name   string
		entity uint32
		want   expr.Value
	}{{"its own body", body, 1.0}, {"an entity the match has facts of", made, 1.0}, {"an entity it does not hold", stranger, nil}} {
		if got := scaleOf(c.entity); got != c.want {
			t.Errorf("the scale of %s: %v, want %v", c.name, got, c.want)
		}
	}
	if len(sink.unanswered) > 0 {
		t.Errorf("the census heard unanswered: %v", sink.unanswered)
	}
}
