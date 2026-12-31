// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
)

func TestTheEsMXWorkshopExportRunsInItsMatch(t *testing.T) {
	const text = `configuración
{
 workshop
 {
  Rondas: 7
 }
}
variables
{
 global:
 0: Verdadero
 jugador:
 0: Jugador
}
regla("Prueba de configuración")
{
 evento { En curso - Global; }
 condiciones { Comparar(2, ==, 2); }
 acciones
 {
  Esperar(0.016, Ignorar condición);
  Establecer variable global(Verdadero, 17);
  deshabilitado Establecer variable global(Verdadero, 99);
 }
}
`
	base := testDeps(t)
	game, ok := base.Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Fatal("no Temple of Anubis Assault data")
	}
	a := newCustomBench(t, game, Custom{On: true})
	src := gamedatatest.Source(t)
	a.m.deps.Workshop = &WorkshopSource{Open: func() (workshop.Opener, error) { return src, nil }}
	payload, err := a.m.deps.PrepareWorkshop(nil, text)
	if err != nil {
		t.Fatal(err)
	}
	a.m.deps.Workshop = nil
	prepared, err := compileNativeWorkshop(a.m.deps, payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.tree.Rules) != 1 || len(prepared.coverage.Bound) != 1 {
		t.Fatalf("expected one rule, coverage %v", prepared.coverage)
	}
	a.m.startWorkshop(prepared)
	p := a.join(1, "host", 0)
	for i := 0; i < 10; i++ {
		a.step()
	}
	globals := a.m.WorkshopGlobals()
	if got := globals.EntityVar(globals.Entity, int(expr.EntityVarKey(0))); got != expr.F32(17) {
		t.Fatalf("global variable = %v, want 17", got)
	}
	gameSetup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(a.m.InstanceMessage(p), "+0x80"), "+0x0"), "+0x0")
	tree, err := workshop.SetupTree(gameSetup)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Rules) != 1 || tree.Rules[0].Name != "Prueba de configuración" || len(tree.Rules[0].Actions) != 3 {
		t.Fatalf("20300 Workshop rules = %+v", tree.Rules)
	}
}

func TestWorkshopDebugFileSkipsUnsupportedRules(t *testing.T) {
	const text = `rule("Valid") {
 event { Ongoing - Global; }
 actions { Global.A = 2; }
}
rule("Unsupported") {
 event { Ongoing - Global; }
 actions { OpenWatch Unknown Action(); }
}
`
	base := testDeps(t)
	game, ok := base.Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Fatal("no Temple of Anubis Assault data")
	}
	path := filepath.Join(t.TempDir(), "workshop.txt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newCustomBench(t, game, Custom{On: true})
	a.m.deps.Settings.WorkshopFile = path
	src := gamedatatest.Source(t)
	a.m.deps.Workshop = &WorkshopSource{Open: func() (workshop.Opener, error) { return src, nil }}
	a.m.loadWorkshop(nil)
	w := a.m.workshop
	if w == nil || len(w.x.Rules) != 1 || w.x.Rules[0].Name != "Valid" {
		t.Fatal("the debug file did not start its valid rule")
	}
}
