// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

func message(guid string) data.Object {
	return data.Object{"$": "STUConfigVarGameMessage", "m_gameMessage": guid}
}

func dynamic(id int) data.Object { return data.Object{"$": "STUConfigVarDynamic", "m_identifier": id} }

// Catches: a message a "Set a value" holds in a map for a send by variable (0x5AD n240's option -> message map, sent by n183
// as #29859[option]) read as one nobody sends, and a listener counted as the sender of its own wait.
func TestSentMessagesTakesTheMessagesAValueHoldsButNotAListenersWait(t *testing.T) {
	t.Parallel()
	set := &graph.Node{Class: "STUStatescriptActionSetVar", Fields: data.Object{
		"m_value": data.Object{"$": "STU_18A2AF6A", "m_configVars": []any{
			data.Object{"$": stuname.STUConfigVarTargetTag, "m_value": message("0x02400000000012F5")},
			data.Object{"$": stuname.STUConfigVarTargetTag, "m_value": message("0x02400000000012F4")},
		}},
	}}
	if got, want := sentMessages(set), []uint64{guidname.MessageOnMyWay, guidname.MessageNeedHelp}; !slices.Equal(got, want) {
		t.Fatalf("sent %x, want %x", got, want)
	}
	entry := &graph.Node{Class: "STUStatescriptEntryGameMessage", Fields: data.Object{"m_gameMessage": message("0x0240000000001300")}}
	if got := sentMessages(entry); len(got) != 0 {
		t.Fatalf("the listener sends its own wait: %x", got)
	}
}

// Catches: the server's message GUIDs in its Go code (combat's DamageAmplified 0x0240000000000D9A, Struck 0x02400000000000C8)
// taken by their low 32 bits as variable ids, so every listener of a message the server sends read as NOT FILLED.
func TestGoLiteralsTakesAMessageGUIDWholeAndAVariableByItsLowBits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := "package x\n\nconst DamageAmplified uint64 = 0x0240000000000D9A\nconst offscreen = 0x2F8C\n"
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x_test.go"), []byte("package x\n\nconst y = 0x0240000000000C04\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inv := &inventory{server: map[uint64]bool{}}
	if err := inv.goLiterals(dir); err != nil {
		t.Fatal(err)
	}
	if !inv.server[guidname.MessageDamageAmplified] || !inv.server[0x2F8C] {
		t.Fatalf("server identifiers %v: want the message whole and the variable", inv.server)
	}
	if inv.server[0x0D9A] || inv.server[guidname.MessageSelfKill] {
		t.Fatalf("server identifiers %v: a message by its low bits, or a test file's literal", inv.server)
	}
}

// Catches: a listener whose variable only the client fills (a graph the server never loads, 0x180A n10's 0x72A6 HasActiveScreen
// from the screen stack 0x0B7A; a presenter's output, 0x1196 n13's off-screen flags) judged NOT FILLED; and a ruleset key or a
// synced variable nobody writes judged without saying so.
func TestJudgeTellsClientWrittenRulesetAndSyncedVariables(t *testing.T) {
	t.Parallel()
	inv := &inventory{
		names: map[uint64]string{}, server: map[uint64]bool{}, search: map[int]bool{},
		ruleset: map[int]bool{0x254C: true}, synced: map[int]bool{0x5C89: true},
		writers: map[int][]producer{
			0x72A6: {{graph: 0xB7A, pos: 3, client: true, unheld: true}},
			0x2F8C: {{graph: 0x1196, pos: 9, client: true, ui: true}},
			0x0100: {{graph: 0x33, pos: 1}},
		},
	}
	judge := func(id int) row {
		r := row{Kind: "polled switch"}
		inv.judge(&r, &graph.Node{Class: stuname.STUStatescriptStateSwitch, Fields: data.Object{"m_value": dynamic(id)}})
		return r
	}
	for _, c := range []struct {
		id             int
		static, inProd string
	}{
		{0x72A6, "CLIENT-ONLY", "B7A:UH"},
		{0x2F8C, "CLIENT-ONLY", "1196:UI"},
		{0x254C, "FILLED", "ruleset"},
		{0x0100, "FILLED", "33"},
		{0x5C89, "NOT FILLED", ""},
	} {
		r := judge(c.id)
		if !strings.HasPrefix(r.Static, c.static) || !strings.Contains(r.Producers, c.inProd) {
			t.Errorf("var %#x: static %q producers %q, want %q with %q", c.id, r.Static, r.Producers, c.static, c.inProd)
		}
	}
	if r := judge(0x5C89); !strings.Contains(r.Missing, "(synced)") {
		t.Errorf("a synced variable nobody writes: missing %q does not say it is synced", r.Missing)
	}
}
