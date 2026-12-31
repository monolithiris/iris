// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

func TestAnEqualCountGraphSwapUpdatesClientReads(t *testing.T) {
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), World: &runtime.BaseWorld{}})
	body := &BodyScript{Comp: c, heroBody: true}

	plain := &graph.Graph{Index: 1}
	hud := &graph.Graph{Index: 2, Nodes: []*graph.Node{{
		ClientOnly: true,
		Fields: data.Object{"m_condition": data.Object{
			"$":              "STUConfigVarDynamic",
			stuname.M_global: expr.EntityScope,
			"m_identifier":   ownerHealth,
		}},
	}}}
	create := func(g *graph.Graph) *runtime.Instance {
		t.Helper()
		inst, err := c.Create(g, 1, nil, -1, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return inst
	}

	first := create(plain)
	if !body.NotSent(ownerHealth) {
		t.Fatal("sent health before any client-only reader existed")
	}

	c.Destroy(first)
	second := create(hud)
	if body.NotSent(ownerHealth) {
		t.Fatal("withheld health after the new graph began reading it")
	}

	c.Destroy(second)
	create(plain)
	if !body.NotSent(ownerHealth) {
		t.Fatal("continued sending health after the reader left")
	}
}
