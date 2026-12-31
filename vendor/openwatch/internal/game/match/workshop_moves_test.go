// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/workshop"
)

// crouchRule is a rule that runs actions for a player while the player holds Crouch.
func crouchRule(actions string) string {
	return `rule("crouch runs the actions")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Is Button Held(Event Player, Button(Crouch)) == True;
	}

	actions
	{
		` + actions + `
	}
}`
}

// genjiWorkshopBench is an Elimination bench on Ecopoint that runs script, with player A as Genji: it returns once A's body is
// made and the round intro's ability hold has lifted.
func genjiWorkshopBench(t *testing.T, script string) (*bench, *Player, *workshop.Executor, *workshop.Names) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapEcopointAntarctica, guidname.ModeElimination, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Elimination data")
	}
	s, err := workshop.ParseText(script)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil || len(cov.NotBound) != 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for sec := 0; sec < 90 && !p.hasBody; sec++ {
		a.run(1)
	}
	for waited := 0; waited < 30 && abilityHeldOff(p, 35); waited++ {
		a.run(1)
	}
	if !p.hasBody || abilityHeldOff(p, 35) {
		t.Fatal("no body, or the ability stack is still held after the round intro")
	}
	return a, p, x, names
}

// holdCrouch sends commands with Crouch held for ticks ticks, calling each after every tick.
func holdCrouch(a *bench, p *Player, ticks int, each func(int)) {
	for i := 0; i < ticks; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: commands.Crouch, Subframe: commands.NoSubframe}})
		a.step()
		if each != nil {
			each(i)
		}
	}
}

// Catches: a Workshop Start Holding Button that does nothing. Graph 0x1D4F runs, in a per-target section on each player's
// body (n6 -> n1 -> n0, the do-by-proxy plug n16), STUStatescriptStateAIPressButton n17 with no single press, which stays on
// until Stop Holding Button's message (0x1D50 n0 -> 0x1D4F n2 -> n4 StopScript). With Ability 1 held so, Genji's Swift
// Strike must run though no command of A pressed it.
func TestWorkshopStartHoldingButtonHoldsOnThePlayersBody(t *testing.T) {
	t.Parallel()
	a, p, x, names := genjiWorkshopBench(t, crouchRule(`Start Holding Button(Event Player, Button(Ability 1));`))
	st := workshopState{a.m}
	if st.UsingAbility(p.entity, 1) {
		t.Fatal("A uses Ability 1 before the rule held it")
	}
	holdCrouch(a, p, 2, nil)
	used := 0
	for i := 0; i < 60; i++ {
		a.step()
		if st.UsingAbility(p.entity, 1) {
			used++
		}
	}
	if got := x.Ran[names.Actions["Start Holding Button"]]; got != 1 {
		t.Errorf("Start Holding Button graph started %d times, want 1", got)
	}
	if used == 0 {
		t.Errorf("Swift Strike never ran in 60 ticks after the rule held Ability 1")
	}
}

// Catches: a Workshop Apply Impulse that does not move the player. Graph 0x137A plays 0x137B on each target's body
// (STUConfigVarGetCGLogicNonPlayerEntity), whose STUStatescriptActionMovementMod adds the direction times the speed to the body's
// velocity. Apply Impulse(Up, 10) must give A an upward speed of several m/s.
func TestWorkshopApplyImpulseMovesThePlayer(t *testing.T) {
	t.Parallel()
	a, p, x, names := genjiWorkshopBench(t, crouchRule(`Apply Impulse(Event Player, Up, 10, To World, Cancel Contrary Motion);`))
	start := p.mover.Position[1]
	top, rise := 0.0, 0.0
	holdCrouch(a, p, 30, func(int) {
		top = max(top, p.mover.Velocity[1])
		rise = max(rise, p.mover.Position[1]-start)
	})
	if got := x.Ran[names.Actions["Apply Impulse"]]; got < 1 {
		t.Errorf("Apply Impulse graph started %d times, want at least 1", got)
	}
	if top < 5 || rise < 0.5 {
		t.Errorf("after Apply Impulse(Up, 10): top upward speed %.2f m/s, rise %.2f m; want at least 5 m/s and 0.5 m", top, rise)
	}
}

// Catches: a Workshop action that moves the player on the server but not on his own screen (testers, 2026-11-25). The owner's
// client runs none of these moves itself: 0x137B's movement action and 0x1DAA's thrust are of instances it runs no
// EntryPlayScript of (runtime.Instance.ServerRun), and the client has no runtime for the press-button state of 0x1381. So the
// owner takes the move only from his body's movement records, which correction mode Server (the tests' default) sent only
// for server moves: none went (game run ws1_workshop_moves: no rise on his screen). The owner must get a record of his body
// rising, and the records must stop again once the move is over.
func TestWorkshopMovesReachTheOwner(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, actions string
		records       int // most records of the body: the move's frames and a few more
	}{
		{"Apply Impulse", `Apply Impulse(Event Player, Up, 10, To World, Cancel Contrary Motion);`, 8},
		{"Press Button", `Press Button(Event Player, Button(Jump));`, 8},
		{"Start Accelerating", `Start Accelerating(Event Player, Up, 40, 10, To World, Direction Rate and Max Speed); Wait(0.5, Ignore Condition);
		Stop Accelerating(Event Player);`, 45},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, p, _, _ := genjiWorkshopBench(t, crouchRule(c.actions))
			a.ackDelay(p, 4, nil)
			a.run(1)
			rising, records := 0, 0
			holdCrouch(a, p, 60, func(int) {
				for _, u := range a.m.RemoteMovements(p) { // the transport's call
					if u.Entity == p.body && u.Movement != nil {
						records++
						if u.Movement.Velocity[1] > 3 {
							rising++
						}
					}
				}
			})
			if rising == 0 {
				t.Fatalf("the owner got no record of his body rising after %s (%d records of it)", c.name, records)
			}
			if records > c.records {
				t.Errorf("the owner got %d records of his body, want at most %d: the move's window must close", records, c.records)
			}
			if (correctionPlayer{p}).ServerMoves() {
				t.Errorf("the records of %s did not stop", c.name)
			}
		})
	}
}

// Catches: a Workshop Start Accelerating that does not move the player. Graph 0x1DAA runs, in a per-target section on each
// player's body, STUStatescriptStateAccelerate n3 (the mover's thrust). Start Accelerating(Up, 40, 10) must lift A.
func TestWorkshopStartAcceleratingMovesThePlayer(t *testing.T) {
	t.Parallel()
	a, p, x, names := genjiWorkshopBench(t, crouchRule(`Start Accelerating(Event Player, Up, 40, 10, To World, Direction Rate and Max Speed);`))
	start := p.mover.Position[1]
	holdCrouch(a, p, 2, nil)
	rise := 0.0
	for i := 0; i < 60; i++ {
		a.step()
		rise = max(rise, p.mover.Position[1]-start)
	}
	if got := x.Ran[names.Actions["Start Accelerating"]]; got != 1 {
		t.Errorf("Start Accelerating graph started %d times, want 1", got)
	}
	if rise < 1 {
		t.Errorf("after Start Accelerating(Up, 40, 10): rise %.2f m in 1 s, want at least 1 m", rise)
	}
}
