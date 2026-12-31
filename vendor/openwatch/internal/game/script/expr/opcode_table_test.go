// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Catches: an opcode the evaluator starts (or stops) handling without its row in Opcodes, so the client's implementation list
// would report it wrongly.
func TestOpcodeTableMatchesEvaluator(t *testing.T) {
	t.Parallel()
	skip := map[string]bool{"opcodes.go": true, "decompile.go": true, "source.go": true, "tables.go": true, "opcode_table.go": true}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	ident := regexp.MustCompile(`\bOp[A-Z][A-Za-z0-9]*\b`)
	used := map[string]bool{}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || skip[n] {
			continue
		}
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ident.FindAllString(string(b), -1) {
			used[m] = true
		}
	}
	rows := map[string]bool{}
	for _, o := range Opcodes {
		if rows[o.Name] {
			t.Errorf("%s twice in Opcodes", o.Name)
		}
		rows[o.Name] = true
	}
	var missing, extra []string
	for n := range used {
		if !rows[n] && n != "OpEnd" {
			missing = append(missing, n)
		}
	}
	for n := range rows {
		if !used[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Errorf("Opcodes and the evaluator differ: used without a row %v, rows the evaluator does not use %v", missing, extra)
	}
}
