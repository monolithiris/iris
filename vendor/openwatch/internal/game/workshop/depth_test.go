// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"io/fs"
	"runtime/debug"
	"strings"
	"testing"
)

func nestedScript(depth int) string {
	return "rule(\"deep\")\n{\n\tevent\n\t{\n\t\tOngoing - Global;\n\t}\n\n\tactions\n\t{\n\t\tWait(" +
		strings.Repeat("(", depth) + "1" + strings.Repeat(")", depth) + ", Ignore Condition);\n\t}\n}\n"
}

// Catches: a value nested without end (a crafted code's "((((...1...))))", "!!!!...", "A.A.A...") recursed once per level
// with no limit, so one imported code overflowed the lobby's goroutine stack, a fatal error no recover catches; a value built
// a million deep without recursing ("1 + 1 + ...") did the same later, in every walk over its tree.
func TestDeepNestingIsAParseError(t *testing.T) {
	if _, err := ParseText(nestedScript(50)); err != nil {
		t.Fatalf("a 50-deep value: %v, want it read", err)
	}
	defer debug.SetMaxStack(debug.SetMaxStack(32 << 20))
	for name, src := range map[string]string{
		"parens":    nestedScript(1_000_000),
		"nots":      strings.Replace(nestedScript(0), "Wait(1", "Wait("+strings.Repeat("!", 2_000_000)+"1", 1),
		"index":     strings.Replace(nestedScript(0), "Wait(1", "Wait(A"+strings.Repeat("[A", 1_000_000)+strings.Repeat("]", 1_000_000), 1),
		"just over": nestedScript(300),
		"sum":       strings.Replace(nestedScript(0), "Wait(1", "Wait(1"+strings.Repeat(" + 1", 1_000_000), 1),
		"members":   strings.Replace(nestedScript(0), "Wait(1", "Wait(A"+strings.Repeat(".A", 1_000_000), 1),
		"fields":    strings.Replace(nestedScript(0), "Wait(1", "Wait((A)"+strings.Repeat(" . A", 1_000_000), 1),
	} {
		if _, err := ParseText(src); err == nil || !strings.Contains(err.Error(), "nested") {
			t.Errorf("%s: err %v, want a nesting error", name, err)
		}
	}
}

// brokenSource is an install whose localized reads panic.
type brokenSource struct{}

func (*brokenSource) Open(uint64) ([]byte, error) { return nil, fs.ErrNotExist }

func (*brokenSource) OpenLocalized(uint64, string) ([]byte, error) { panic("a broken install") }

// Catches: a panic in the warm-up leaving no grammar and no error behind (each is read once): the next import ended on a nil grammar, or
// took a language for read whose names are not there.
func TestAPanicInTheWarmUpLeavesEnglishAndAnError(t *testing.T) {
	names, err := (&Catalogue{}).LoadNames(&brokenSource{})
	if err != nil {
		t.Fatal(err)
	}
	for _, warm := range []func(){names.WarmTextGrammar, func() { names.WarmLocales(&Catalogue{}, nil) }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("the source did not panic")
				}
			}()
			warm()
		}()
	}
	if _, err := names.ParseSettings("settings { main { } }"); err != nil {
		t.Errorf("English settings after the panic: %v", err)
	}
	if _, err := names.ParseText(`regla ("a") { }`); err == nil || !strings.Contains(err.Error(), "understands English text only") {
		t.Errorf("a Spanish rule after the panic: %v, want the reason", err)
	}
	if _, err := names.aliases(&Catalogue{}, nil, textLocales[1]); err == nil {
		t.Error("the language whose read panicked counts as read")
	}
}
