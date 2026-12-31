// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/workshop"
)

const waitScript = `
rule("wait then gravity")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Is Between Rounds == True;
	}

	actions
	{
		Set Move Speed(Event Player, 100);
		Wait(0.500, %s);
		Set Gravity(Event Player, 100);
	}
}
`

// runWait runs waitScript with the wait behaviour for one player, between rounds from frame 0 until frame `until`, and gives
// how many times Set Move Speed's and Set Gravity's graphs started by frames 10 and 60.
func runWait(t *testing.T, behaviour string, until int) (speed10, gravity10, speed60, gravity60 int) {
	t.Helper()
	s, err := workshop.ParseText(fmt.Sprintf(waitScript, behaviour))
	if err != nil {
		t.Fatal(err)
	}
	cat, store := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, store, names, scripttest.Names(), s)
	if err != nil || len(cov.Bound) != 1 {
		t.Fatalf("compile: %v, %s %v", err, cov, cov.NotBound)
	}
	m := &match{betweenRounds: true}
	x.Match = m
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals)}}
	speed, gravity := names.Actions["Set Move Speed"], names.Actions["Set Gravity"]
	for frame := 0; frame <= 60; frame++ {
		m.betweenRounds = frame < until
		x.Tick(frame, players)
		if frame == 10 {
			speed10, gravity10 = x.Ran[speed], x.Ran[gravity]
		}
	}
	return speed10, gravity10, x.Ran[speed], x.Ran[gravity]
}

// Catches: actions after a Wait run in the same frame (the Wait graph 0x1370 destroyed after one frame), a Wait that never
// ends, and "Abort When False" ignored: Wait(0.5) holds Set Gravity back 31 frames; with Ignore Condition it runs although the
// conditions went false during the wait, with Abort When False it does not.
func TestAWaitHoldsTheRestOfTheActions(t *testing.T) {
	t.Parallel()
	if s10, g10, s60, g60 := runWait(t, "Ignore Condition", 5); s10 != 1 || g10 != 0 || s60 != 1 || g60 != 1 {
		t.Errorf("Ignore Condition: speed/gravity by frame 10 %d/%d, by 60 %d/%d; want 1/0, 1/1", s10, g10, s60, g60)
	}
	if s10, g10, s60, g60 := runWait(t, "Abort When False", 5); s10 != 1 || g10 != 0 || s60 != 1 || g60 != 0 {
		t.Errorf("Abort When False: speed/gravity by frame 10 %d/%d, by 60 %d/%d; want 1/0, 1/0", s10, g10, s60, g60)
	}
}
