// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package services

import (
	"strings"
	"testing"
	"unicode/utf8"

	"openwatch/internal/accounts"
)

// The client copies at most 128 bytes of a name before its '#', and one more for the end mark: the marked name of
// every valid account name stays under that, with its tags whole, and a name of a BattleTag's length is never cut.
func TestAGMNameFitsTheClient(t *testing.T) {
	const open, end = "<fgff0000FF><tx c00000000005f6f>", "</fg>"
	for name, kept := range map[string]string{
		"Jeff":                        "Jeff",
		strings.Repeat("é", 12):       strings.Repeat("é", 12),
		strings.Repeat("W", 64):       strings.Repeat("W", 64),
		strings.Repeat("ж", 64):       strings.Repeat("ж", 45),
		strings.Repeat("龍", 64):       strings.Repeat("龍", 30),
		"a" + strings.Repeat("𠀀", 63): "a" + strings.Repeat("𠀀", 22),
	} {
		if err := accounts.ValidName(name); err != nil {
			t.Fatal(err)
		}
		tag := accounts.BattleTag(name, accounts.ID(name))
		number := tag[strings.Index(tag, "#"):]
		got := GMTag(tag)
		if got != open+kept+end+number {
			t.Errorf("%s: %q", name, got)
		}
		if shown, _, _ := strings.Cut(got, "#"); len(shown) > 127 || !utf8.ValidString(shown) {
			t.Errorf("%s: the client copies %d bytes: %q", name, len(shown), shown)
		}
	}
}
