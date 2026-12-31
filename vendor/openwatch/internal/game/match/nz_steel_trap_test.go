// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// nzTrapScene is Junkrat gap metres from a standing red bot on a flat floor at the bot's feet, aiming at it, with a second blue player
// watching: its Steel Trap (E, speed 10, gravity 20) lands about 3.95 m ahead. It presses E once and runs ticks; each is told to both clients.
func nzTrapScene(t *testing.T, gap float64) (a *bench, p *Player, b *bots.Bot, views map[string]*clientview.Client, press func(ticks int, each func(i int))) {
	t.Helper()
	a = newBenchWith(t, practice([2]int{2, 0}), knockTune(t, knockCase{ability: "Concussion Mine"}))
	p = a.join(1, "Alpha", 0)
	other := a.join(2, "Bravo", 0)
	views = map[string]*clientview.Client{"owner": viewOf(t, a, p), "other": viewOf(t, a, other)}
	a.spawn(p)
	a.spawn(other)
	a.pick(p, heroNamed(t, "Junkrat"))
	a.pick(other, heroNamed(t, "Reinhardt"))
	// s172: the live frame loop (as scene.liveLoop): each client gets the frame's movement records (RemoteMovements, which mark
	// the other player's body seen) and acknowledges what it was sent. Without it Bravo never had Alpha's body (Seen false,
	// Observers.Has false), so showOthers sent him no copy and no shot record of the trap; a live client gets both.
	acked := map[*Player]int{}
	a.onTick = func() {
		for _, who := range []*Player{p, other} {
			a.m.RemoteMovements(who)
			n := acked[who]
			ack(a.boxes[who], &n)
			acked[who] = n
		}
	}
	a.run(1)
	for _, c := range a.m.bots {
		if c.Team != 0 && !c.Dead && c.Health > 0 && !c.Shooter() && !c.Walking() {
			b = c
			break
		}
	}
	if b == nil {
		t.Skip("the Practice Range has no standing red bot")
	}
	p.mover.Relocate([3]float64{b.Position[0], b.Position[1], b.Position[2] - gap})
	other.mover.Relocate([3]float64{b.Position[0] + 6, b.Position[1], b.Position[2]})
	a.run(0.5)
	frame := uint32(a.tick)
	press = func(ticks int, each func(i int)) {
		for i := range ticks {
			frame++
			s := knockStep{0, 1}
			if i == 0 {
				s = knockStep{btnAbility2, 1}
			}
			p.TakeCommands([]commands.Command{knockCommand(frame, s)})
			a.run(0.016)
			if each != nil {
				each(i)
			}
		}
	}
	return a, p, b, views, press
}

func nzTrap(a *bench) uint32 {
	for _, e := range a.m.made.Entities() {
		if e.Definition&0xFFFF == 0x103A && !e.Gone() {
			return e.ID
		}
	}
	return 0
}

// Catches (user 2026-11-02: "Junkrat's trap when thrown into an enemy gets destroyed immediately"): the trap's stick state 09BB n84, on a body its
// sphere (0.29 at 0.3 up) touched, went n94 (no tag 0x2BD) -> n87 -> n86 9999 on itself. The bot stood at the place it landed: gone 0.5 s
// later, bot untouched. It must stand, arm in 0.5 s (n3) and catch: 80 (n4).
func TestSteelTrapLandedOnAnEnemyStandsAndCatches(t *testing.T) {
	t.Parallel()
	for _, gap := range []float64{3.6, 4, 4.2} {
		a, _, b, _, press := nzTrapScene(t, gap)
		press(100, nil) // 1.6 s: flight 0.4 s, arming 0.5 s
		if nzTrap(a) == 0 {
			t.Errorf("gap %v: no trap 1.2 s after it landed", gap)
		}
		pools, _ := a.m.bodyPools(b.Entity)
		if pools.Now[0] != 120 {
			t.Errorf("gap %v: the bot under the trap has %v, want 200 - 80", gap, pools.Now)
		}
	}
}

// Catches (user: "its origin for the chain when triggered seems to be at 0,0,0"): the trap's jaws (CosmeticEntity n13) and chain (STUStatescriptStateBeamEffect
// n31, from the jaws' hard point to the trap) follow #431, which n22 / n25 / n30 hold at STUConfigVarGetEntityVisualHardPointPosition(#375[0], hard point) + (0, -0.5, 0) and sync to
// every client (0x1AF). The made entity's world did not answer that class: null + vector told 0, and every client drew them at the origin.
func TestSteelTrapTellsEveryViewerTheCaughtBodysPlace(t *testing.T) {
	t.Parallel()
	a, _, b, views, press := nzTrapScene(t, 3)
	var trap uint32
	press(150, func(i int) {
		if id := nzTrap(a); id != 0 {
			trap = id
		}
	})
	pools, _ := a.m.bodyPools(b.Entity)
	if trap == 0 || pools.Now[0] != 120 {
		t.Fatalf("no catch: trap %X, bot %v", trap, pools.Now)
	}
	for name, view := range views {
		at, ok := view.Var(trap, 0x9BB, 431).(expr.Vec3)
		if !ok {
			t.Errorf("%s: #431 = %v on the client, want the caught body's place", name, view.Var(trap, 0x9BB, 431))
			continue
		}
		if dx, dz := at.X-b.Position[0], at.Z-b.Position[2]; dx*dx+dz*dz > 1 || at.Y < b.Position[1] || at.Y > b.Position[1]+2 {
			t.Errorf("%s: #431 = %v, the bot is at %v", name, at, b.Position)
		}
	}
}

// Catches the null the confirming run logged (09BB n26): #501, told to every client, is STUConfigVarGetEntityVisualHardPointZAxisYaw(#375[0], hard point) + 60 / -10 / 0 (n26, n29,
// n23), the caught body's hard point's yaw the jaws turn by. The made entity's world did not answer the class.
func TestSteelTrapTellsEveryViewerTheCaughtBodysTurn(t *testing.T) {
	t.Parallel()
	a, _, b, views, press := nzTrapScene(t, 3)
	var trap uint32
	press(150, func(i int) {
		if id := nzTrap(a); id != 0 {
			trap = id
		}
	})
	if trap == 0 {
		t.Fatal("no trap")
	}
	for name, view := range views {
		turn, ok := view.Var(trap, 0x9BB, 501).(float64)
		if !ok {
			t.Errorf("%s: #501 = %v on the client, want degrees", name, view.Var(trap, 0x9BB, 501))
			continue
		}
		t.Logf("%s: #501 = %v, bot %x", name, turn, b.Entity)
		if turn == 60 || turn == -10 || turn == 0 { // null + the constant, as an unanswered class gives
			t.Errorf("%s: #501 = %v: the hard point's yaw is missing", name, turn)
		}
	}
}
