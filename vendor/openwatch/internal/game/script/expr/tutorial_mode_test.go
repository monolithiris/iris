// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// tutorialModeCtx is a context that asks its classes and knows the game's mode.
type tutorialModeCtx struct {
	*classCtx
	mode uint64
}

func (tutorialModeCtx) Asks() bool                                          { return true }
func (tutorialModeCtx) Setting(int) expr.Value                              { return nil }
func (c tutorialModeCtx) GameMode() uint64                                  { return c.mode }
func (tutorialModeCtx) Fact(string, uint32, expr.Config) (expr.Value, bool) { return nil, false }

// From main (asked_test.go): STUConfigVarIsInTutorialMode is whether the game's mode is the tutorial (ids mode.tutorial, 0x0230000000000019);
// with no mode known it has no value.
func TestTheTutorialTestIsWhetherTheGamesModeIsTheTutorial(t *testing.T) {
	t.Parallel()
	tutorial := expr.Config{"$": stuname.STUConfigVarIsInTutorialMode}
	for _, c := range []struct {
		name string
		mode uint64
		want expr.Value
	}{{"the Practice Range", guidname.ModePracticeRange, false}, {"the tutorial", guidname.ModeTutorial, true}, {"no mode known", 0, nil}} {
		if v := expr.Evaluate(tutorial, tutorialModeCtx{newClassCtx(), c.mode}); v != c.want {
			t.Errorf("%s: %v, want %v", c.name, v, c.want)
		}
	}
}
