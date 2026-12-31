// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// benchMatch is the least match state the reevaluated HUD texts read.
type benchMatch struct{ MatchState }

func (benchMatch) OnTeam(uint32, uint64) bool { return true }
func (benchMatch) Spawned(uint32) bool        { return true }
func (benchMatch) Alive(uint32) bool          { return true }

// The frame cost of reevaluating many HUD texts whose header is a Custom String: "client map" is reevaluate as it runs
// (each header built as the clients' value map, checked for a wire form, compared by sameArg), "server text" the loop with each
// parameter evaluated as the server's text (the form before the value map), the same comparison of an unchanged frame.
func BenchmarkReevaluateHUDTextsWithACustomString(b *testing.B) {
	const texts = 100
	var src strings.Builder
	src.WriteString("rule(\"x\")\n{\n\tevent\n\t{\n\t\tOngoing - Global;\n\t}\n\n\tactions\n\t{\n")
	for i := range texts {
		fmt.Fprintf(&src, "\t\tCreate HUD Text(All Players(All Teams), Custom String(\"{0} {1} {2}\", Hero(Ana), All Teams, Custom String(\"{0}! %d\", Button(Crouch))), Null, Null, Left, %d, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);\n", i, i)
	}
	src.WriteString("\t}\n}\n")
	s, err := ParseText(src.String())
	if err != nil {
		b.Fatal(err)
	}
	store := scripttest.Graphs(b)
	cat, err := LoadCatalogue(store)
	if err != nil {
		b.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(b))
	if err != nil {
		b.Fatal(err)
	}
	x, cov, err := Compile(cat, store, names, scripttest.Names(), s)
	if err != nil || len(cov.NotBound) != 0 {
		b.Fatalf("compile: %v; %v", err, cov.NotBound)
	}
	globals := NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x.Match, x.Vars = benchMatch{}, globals
	newComp := func(e uint32) *runtime.Component {
		return runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: e, Registry: nodes.New(), Graphs: store, World: globals})
	}
	comp, settings := newComp(0x101), newComp(0x7F00)
	players := []Player{{Entity: 0x101, Comp: comp, Actions: settings}}
	for f := 0; f < 10 && x.Lasting() < texts; f++ {
		comp.RunFrame(f, nil)
		settings.RunFrame(f, nil)
		x.Tick(f, players)
	}
	if x.Lasting() != texts {
		b.Fatalf("lasting %d, want %d", x.Lasting(), texts)
	}
	x.reevaluate()
	b.Run("client map", func(b *testing.B) {
		for b.Loop() {
			x.reevaluate()
		}
	})
	b.Run("server text", func(b *testing.B) {
		last := make([][]expr.Value, len(x.lasting))
		for k, l := range x.lasting {
			for _, v := range l.args {
				last[k] = append(last[k], v.Eval(l.ev))
			}
		}
		var room []expr.Value
		for b.Loop() {
			for k := range x.lasting {
				l := &x.lasting[k]
				ev := l.ev
				ev.Players = x.present
				values := slices.Grow(room[:0], len(l.args))[:len(l.args)]
				for i, v := range l.args {
					values[i] = v.Eval(ev)
				}
				if !slices.EqualFunc(values, last[k], reflect.DeepEqual) {
					b.Fatal("an unchanged frame changed")
				}
				room = values
			}
		}
	})
}
