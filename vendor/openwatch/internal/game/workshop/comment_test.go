// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import "testing"

// Catches: a statement comment with escaped quotes cut at the first \" (FCMNT's README rule, live 2026-11-08), leaving the
// rest of the comment as the action's name, which failed the whole script.
func TestACommentWithEscapedQuotesIsDropped(t *testing.T) {
	s, err := ParseText(`rule("README.txt")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		"Read my Editors \"README.txt\" Rule.\nStep 1."
		disabled Continue;
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := ActionName(s.Rules[0].Actions[0]); got != "Continue" || !s.Rules[0].Actions[0].Disabled {
		t.Fatalf("the action is %q (disabled %v), want a disabled Continue", got, s.Rules[0].Actions[0].Disabled)
	}
}
