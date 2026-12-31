// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import "strings"

// HasTextRules reports whether an export declares a top-level rule.
func HasTextRules(text string) bool { return countTextRules(text, true) != 0 }

// CountTextRules counts rule headers without reading the export's language.
func CountTextRules(text string) int { return countTextRules(text, false) }

func countTextRules(text string, firstOnly bool) int {
	sc := scanner{s: strings.TrimPrefix(text, "\ufeff")}
	count := 0
	for sc.word() != "" {
		sc.skip()
		// A heading can be prefixed by the editor's localized "disabled" word.
		for sc.pos < len(sc.s) && sc.s[sc.pos] != '(' && sc.s[sc.pos] != '{' {
			if sc.word() == "" {
				return count
			}
			sc.skip()
		}
		if sc.pos < len(sc.s) && sc.s[sc.pos] == '(' {
			count++
			if firstOnly || !sc.balanced('(', ')') {
				return count
			}
		}
		if _, err := sc.block(); err != nil {
			break
		}
	}
	return count
}
