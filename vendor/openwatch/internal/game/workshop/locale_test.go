// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"fmt"
	"io/fs"
	"reflect"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
)

func TestLocalizedWorkshopExportsUseTheSameCatalogue(t *testing.T) {
	store := gamedatatest.Graphs(t)
	source := gamedatatest.Source(t)
	cat, err := workshop.LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(source)
	if err != nil {
		t.Fatal(err)
	}

	const format = `%s("Règle: no traducir")
{
 %s { %s; %s; %s; }
 %s { %s(A, 17); }
}
`
	var want *workshop.Script
	for _, test := range []struct {
		locale, rule, event, ongoing, team, player, actions, setGlobal string
	}{
		{"enUS", "rule", "event", "Ongoing - Each Player", "All", "Soldier: 76", "actions", "Set Global Variable"},
		{"esMX", "regla", "evento", "En curso - Cada jugador", "Todos", "Soldado: 76", "acciones", "Establecer variable global"},
		{"esES", "rule", "event", "Ongoing - Each Player", "Todos", "Soldado: 76", "actions", "Set Global Variable"},
		{"frFR", "règle", "évènement", "Toute la partie - Chaque joueur", "Les deux", "Soldat\u00a0: 76", "actions", "Définir une variable globale"},
		{"jaJP", "ルール", "イベント", "進行中 - 各プレイヤー", "すべて", "ソルジャー76", "アクション", "グローバル変数を設定"},
	} {
		t.Run(test.locale, func(t *testing.T) {
			text := fmt.Sprintf(format, test.rule, test.event, test.ongoing, test.team, test.player, test.actions, test.setGlobal)
			if !workshop.HasTextRules(text) {
				t.Fatal("lobby rule check lost the script")
			}
			script, err := names.ParseText(text)
			if err != nil {
				t.Fatal(err)
			}
			if err := names.ResolveTextNames(cat, store, script); err != nil {
				t.Fatal(err)
			}
			if want == nil {
				want = script
			} else if !reflect.DeepEqual(script, want) {
				t.Fatalf("locale rule = %+v, want %+v", script.Rules, want.Rules)
			}
			tree, err := workshop.TreeFromScript(names, script)
			if err != nil {
				t.Fatal(err)
			}
			got, err := workshop.SetupTree(tree.Setup())
			if err != nil || len(got.Rules) != 1 || got.Rules[0].Name != "Règle: no traducir" {
				t.Fatalf("compact rule round trip = %+v, %v", got, err)
			}
		})
	}
}

func TestWorkshopRawImportPreparesEveryClientLocale(t *testing.T) {
	store := gamedatatest.Graphs(t)
	source := gamedatatest.Source(t)
	cat, err := workshop.LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, locale := range []string{"enUS", "deDE", "esES", "esMX", "frFR", "itIT", "jaJP", "koKR", "plPL", "ptBR", "ruRU", "zhCN", "zhTW"} {
		t.Run(locale, func(t *testing.T) {
			text := func(id uint64) string {
				t.Helper()
				raw, err := source.OpenLocalized(id, locale)
				if err != nil {
					t.Skipf("no %s text assets: %v", locale, err)
				}
				return workshop.ReadString(raw)
			}
			input := fmt.Sprintf("%s(\"作者のルール\") { %s { %s; } %s { %s(A, 17); } }",
				text(0x0DE000000000C7B4), text(0x0DE000000000C7B5), text(cat.Events[0].Name),
				text(0x0DE000000000C7B7), text(cat.Actions[0].Name))
			plan, err := workshop.PrepareText(cat, store, names, scripttest.Names(), input)
			if err != nil {
				t.Fatal(err)
			}
			executor, _, _, err := workshop.CompileNative(store, scripttest.Names(), plan)
			if err != nil {
				t.Fatal(err)
			}
			if len(executor.Rules) != 1 || executor.Rules[0].Name != "作者のルール" || len(executor.Rules[0].Actions) != 1 {
				t.Fatalf("unexpected translated rules: %+v", executor.Rules)
			}
			call := executor.Rules[0].Actions[0]
			if call.Action != 0 || call.Flow.Value == nil || call.Flow.Value.Eval(workshop.Event{}) != expr.F32(17) {
				t.Fatalf("unexpected prepared action: %+v", call)
			}
		})
	}
}

func TestWorkshopRawImportResolvesLocalizedValuesUnderSharedHeadings(t *testing.T) {
	store := gamedatatest.Graphs(t)
	source := gamedatatest.Source(t)
	if _, err := source.OpenLocalized(0x0DE000000000C7B4, "esES"); err != nil {
		t.Skipf("no esES text assets: %v", err)
	}
	cat, err := workshop.LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(source)
	if err != nil {
		t.Fatal(err)
	}
	const text = `rule("Selector") { event { Ongoing - Global; } actions { Set Global Variable(A, Hero(Soldado: 76)); } }`
	plan, err := workshop.PrepareText(cat, store, names, scripttest.Names(), text)
	if err != nil {
		t.Fatal(err)
	}
	run, _, _, err := workshop.CompileNative(store, scripttest.Names(), plan)
	if err != nil {
		t.Fatal(err)
	}
	got := run.Rules[0].Actions[0].Flow.Value.Eval(workshop.Event{})
	if want := (expr.Asset{GUID: guidname.HeroSoldier76}); got != want {
		t.Fatalf("hero selector = %v, want %v", got, want)
	}
}

type grammarTestSource struct {
	locale    string
	ruleReads int
}

func (*grammarTestSource) Open(uint64) ([]byte, error) { return nil, fs.ErrNotExist }

func (s *grammarTestSource) OpenLocalized(guid uint64, locale string) ([]byte, error) {
	if locale != s.locale {
		return nil, fs.ErrNotExist
	}
	if guid == 0x0DE000000000C7B4 {
		s.ruleReads++
	}
	text := map[uint64]string{
		0x0DE000000000C7B4: "custom-rule",
		0x0DE000000000C7B5: "custom-event",
		0x0DE000000000C7B7: "custom-actions",
		0x0DE000000000C7B8: "custom-disabled",
		0x0DE0000000010030: "custom-settings",
		0x0DE00000000113B7: "script options",
	}[guid]
	if text == "" {
		return nil, fs.ErrNotExist
	}
	return []byte("\x00\x00" + text + "\x00"), nil
}

func TestWorkshopGrammarUsesTheInstall(t *testing.T) {
	source := &grammarTestSource{locale: "plPL"}
	names, err := (&workshop.Catalogue{}).LoadNames(source)
	if err != nil {
		t.Fatal(err)
	}
	const input = `custom-settings {
 script options {
  Threshold: 5
 }
}
custom-disabled custom-rule("Example") {
 custom-event { Ongoing - Global; }
 custom-actions { custom-disabled Wait(1); }
}
`
	if !workshop.HasTextRules(input) || !workshop.HasTextRules("custom-rule(") {
		t.Fatal("structural rule check needs no localized assets")
	}
	if got := workshop.CountTextRules(input + input); got != 2 {
		t.Fatalf("found %d rule headers, want two", got)
	}
	settings, err := names.ParseSettings(input)
	if err != nil {
		t.Fatal(err)
	}
	if block := settings.Block("workshop"); block == nil || !reflect.DeepEqual(block.Lines, []string{"Threshold: 5"}) {
		t.Fatalf("unexpected settings block: %+v", block)
	}
	for i := 0; i < 2; i++ {
		script, err := names.ParseText(input)
		if err != nil {
			t.Fatal(err)
		}
		if len(script.Rules) != 1 || !script.Rules[0].Disabled ||
			len(script.Rules[0].Actions) != 1 || !script.Rules[0].Actions[0].Disabled ||
			script.Workshop["Threshold"] != "5" {
			t.Fatalf("unexpected parsed script: %+v", script)
		}
	}
	if source.ruleReads != 1 {
		t.Fatalf("rule asset read %d times, want one", source.ruleReads)
	}
}

func TestWorkshopEnglishGrammarWorksWithoutOptionalAssets(t *testing.T) {
	names, err := (&workshop.Catalogue{}).LoadNames(&grammarTestSource{})
	if err != nil {
		t.Fatal(err)
	}
	const input = `settings {
 workshop {
  Lives: 3
 }
}
rule("English") { event { Ongoing - Global; } }`
	script, err := names.ParseText(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(script.Rules) != 1 || script.Rules[0].Name != "English" || script.Workshop["Lives"] != "3" {
		t.Fatalf("unexpected English script without locale assets: %+v", script)
	}
}
