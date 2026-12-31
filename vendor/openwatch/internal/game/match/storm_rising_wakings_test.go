// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The three wakings of Storm Rising's sleeping units at their distances, by the ambush graph 0x162B their controllers run
// (0x1B31 n1 m_extraControllerScripts):
// - sight: n27, a BooleanSwitch on the controller's target (GetAITarget, id 0) that it sees (AICanSeeTarget), nearer than
// 22 m to the pawn and within 60 degrees of its forward (dot > 0.5): float literals 22 and 0.5;
// - gunfire: n21 AISoundListener, m_radiusWeaponFire #20970 (25 by the graph's schema);
// - an ally's alert: n14 TrackTargets of allies within m_radius 15 round the pawn; n13 sends the alert to each one's
// controller, whose n12 entry ends its ambush after the waits n5 and n9.
//
// Each is asked just inside and just outside its distance. ASSISTED: the garage pair is moved onto a flat lane of its own
// collision (no wall between), the player is moved and is invincible.
func TestInstalledStormRisingAmbushWakesAtItsDistances(t *testing.T) {
	const front, behind = 1.0, -1.0
	for _, c := range []struct {
		name  string
		wake  string // sight, gunfire, alert
		at    float64
		woken bool
	}{
		{"sight at 21 m", "sight", 21, true},
		{"sight at 23 m", "sight", 23, false},
		{"gunfire at 24 m", "gunfire", 24, true},
		{"gunfire at 26 m", "gunfire", 26, false},
		{"ally's alert at 14 m", "alert", 14, true},
		{"ally's alert at 16 m", "alert", 16, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, p, unit, ally, ambush, relay := stormAmbushPair(t)
			// unit A at (480, 0, 480) facing +z; the ally parked out of every reach
			a.m.putSpawned(ally, [3]float64{530, 0, 530}, 0)
			switch c.wake {
			case "sight":
				p.mover.Relocate([3]float64{480, 0, 480 + front*c.at})
				a.run(2)
				// beyond 22 m the unit must see and hold the player all the same: only n27's distance keeps it asleep
				if engine, _, _ := a.m.made.AIOf(unit.ID); !c.woken && (engine == nil || !engine.Sees(p.body) || a.unitTarget(unit) != p.body) {
					t.Fatalf("at %.0f m the unit does not see and hold the player (target %08X)", c.at, a.unitTarget(unit))
				}
			case "gunfire":
				p.mover.Relocate([3]float64{480, 0, 480 + behind*c.at})
				a.run(0.5)
				for range 90 { // fire away from the unit: no shot passes it
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe, Buttons: commands.Fire, Yaw: -32768}})
					a.step()
				}
				if _, fired := a.m.combat.LastVolleyTick(p.entity); !fired {
					t.Fatal("the player's weapon never fired")
				}
				a.run(1)
			case "alert":
				// the player out of everyone's reach, the ally behind A facing away; then A sees the player 18 m in front (34 m
				// and more from the ally, behind its back)
				p.mover.Relocate([3]float64{575, 0, 405})
				a.m.putSpawned(ally, [3]float64{480, 0, 480 + behind*c.at}, 180)
				a.run(1.5)
				if ambush.Stopped || relay.Stopped {
					t.Fatal("the pair woke before A saw anyone")
				}
				p.mover.Relocate([3]float64{480, 0, 480 + front*18})
				a.run(3)
				if !ambush.Stopped {
					t.Fatal("A did not wake on the player 18 m in front")
				}
				if relay.Stopped != c.woken {
					t.Fatalf("the ally %.0f m behind A: woken %v, want %v (target %08X)", c.at, relay.Stopped, c.woken, a.unitTarget(ally))
				}
				return
			}
			if ambush.Stopped != c.woken {
				t.Fatalf("%s: woken %v, want %v (target %08X, %s)", c.name, ambush.Stopped, c.woken, a.unitTarget(unit), ambushVars(ambush))
			}
		})
	}
}

// stormAmbushPair is Storm Rising with the garage opened and its pair of sleeping units on a flat lane of its own: A at
// (480, 0, 480) facing +z, the player 15 m behind it (silent, unseen), both units' ambush 0x162B running.
func stormAmbushPair(t *testing.T) (a *bench, p *Player, unit, ally *entities.Entity, ambush, relay *runtime.Instance) {
	t.Helper()
	a, p = stormRisingStory(t)
	a.m.combat.SetInvincible(p.body, nil, true)
	a.run(2)
	openStormGarage(t, a, p)
	a.run(1)
	units := a.stormUnits()
	if len(units) < 2 {
		t.Fatal("the garage did not make its pair")
	}
	unit, ally = units[0], units[1]
	ambush, relay = stormAmbush(t, a, unit), stormAmbush(t, a, ally)
	a.m.base = collision.NewWorld(blockTriangles(block{400, 580, -1, 0, 400, 580}), nil, nil, "wakings lane", nil)
	a.m.putSpawned(unit, [3]float64{480, 0, 480}, 0)
	p.mover.Relocate([3]float64{480, 0, 465})
	a.run(0.5)
	if ambush.Stopped || relay.Stopped {
		t.Fatal("the pair woke before the test placed anyone")
	}
	return a, p, unit, ally, ambush, relay
}

// ambushVars is the ambush's hearing radius and sight targets, for a failure's message.
func ambushVars(inst *runtime.Instance) string {
	s := ""
	for _, id := range []int{20970, 8959} {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			s += fmt.Sprintf("#%d %v ", id, v.Value())
		}
	}
	return s
}
