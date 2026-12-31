// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// The hero interaction matrix (hk1): attackers of every shot kind fire at a defender 6 m ahead for 0.8 s, once with the
// defender's ability on and once without; the cell is the defender's loss with the ability against the expectation.
//
// Expectations, by the defender's mechanism:
// - barrier (Reinhardt, Winston, Orisa): a made entity whose ray-cast receiver answers 7 to a foe's shot filter 0x...2A and
// the default sight filter 0x...2D (MEASURED, graph cache d32: madeHit in casts.go) -> stops hitscan, projectiles, beams
// and explosions; it answers 0 to the sight filters 0x...2B/0x...2C, so a search whose sight rays cast with those
// passes (Tesla Cannon: query/search.go sight rays with the state's m_lineOfSightFilter).
// - Zarya's Particle Barrier: a bubble with its own pools takes every hit off her (zarya_test.go).
// - D.Va's Defense Matrix: deflect boxes whose filter takes projectile definitions by target tags (nodes.DeflectFilter);
// a hitscan ray is offered to the deflectors too (shots.go deflectionOn, the client sweep asks the deflector
// registry), but the matrix filter takes no hitscan tags; beams and searches are not shots and are not offered.
// - Genji's Deflect: the same boxes; its filter takes the projectile definitions and the hitscan rays. Its
// CombatModFilter 0x3A3 n107 (damage taken 0x318, factor m_modification 0, strikes tagged 0x3EF, 0x302 or 0x20EC, source
// filter m_receivedDamageFilter: dot(source - owner, owner's forward) > 0) takes a strike from the front to 0 while it is on: the
// quick melee's ModifyHealth (0x43 n10) carries 0x302 and 0x20EC, so a swing from ahead does nothing (hk6).
// - Wraith Form, Recall: IsPhased (#530) held by graph 0x20 n11 and 0x1A n20; a phased target refuses another's strikes
// (combat/status.go phasedFrom).
// - Cryo-Freeze: the state makes Mei invincible (StateInvincible in her graph) -> no loss.
type hk1Attacker struct {
	name, hero, kind string
	buttons          int
	// ult fills the attacker's ultimate before the volley (Death Blossom).
	ult bool
	// at is the attacker's distance (0: 6 m); a swing reaches less than 6 m.
	at float64
}

type hk1Defender struct {
	name, hero string
	buttons    int
	held       bool
	// blocks says which attacker kinds the ability stops (loss 0); the others hurt as open.
	blocks map[string]bool
	// absorb is what the ability takes before it breaks (Particle Barrier's 200 pools, zarya_test.go): a stopped volley
	// that does more than that reaches the defender by the rest.
	absorb float64
	// volley is how long the attacker fires (0: 0.8 s), for an ability shorter than that: Recall's rewind lasts #215 = 0.9 s
	// from the press (0x1A n17 sets 0.9, the rewinder n1 STUStatescriptStateHistoryRewinder's length m_transitionDuration reads it; IsPhased n20 is in the
	// box n3 of n1's subgraph), so a volley 0.3 s after the press must end by 0.9 s: 0.55 s (hk4).
	volley float64
}

var hk1Attackers = []hk1Attacker{
	{"Soldier", "Soldier: 76", "hitscan", btnPrimary, false, 0},
	{"Pharah", "Pharah", "projectile", btnPrimary, false, 0},
	{"Genji", "Genji", "projectile", btnPrimary, false, 0},
	{"Zarya", "Zarya", "beam", btnPrimary, false, 0},
	// Moira's damage beam is her secondary (Biotic Grasp); the primary is the healing spray, 0 to an enemy (hk4 probe: 0
	// at 6 m with the primary, 40 in 0.8 s = 50/s with the secondary).
	{"Moira", "Moira", "beam", btnSecondary, false, 0},
	{"Winston", "Winston", "search", btnPrimary, false, 0},
	{"Junkrat", "Junkrat", "explosion", btnPrimary, false, 0},
	// melee: the quick melee (logical button 31, command bit 0x800), a swing's cone search and its ModifyHealth.
	{"Melee", "Soldier: 76", "melee", hk4Melee, false, 2},
	// Death Blossom (0x44): its aura's volley of shots (0x45 n0, 34 x 5/s; fx16_death_blossom_test.go).
	{"Blossom", "Reaper", "blossom", btnUltimate, true, 0},
}

const hk4Melee = 0x800

var (
	hk1All     = map[string]bool{"hitscan": true, "projectile": true, "beam": true, "search": true, "explosion": true, "melee": true, "blossom": true}
	hk1Barrier = map[string]bool{"hitscan": true, "projectile": true, "beam": true, "explosion": true, "blossom": true}
)

var hk1Defenders = []hk1Defender{
	{"Reinhardt", "Reinhardt", btnSecondary, true, hk1Barrier, 0, 0},
	{"WinstonBubble", "Winston", btnAbility2, false, hk1Barrier, 0, 0},
	{"Orisa", "Orisa", btnAbility2, false, hk1Barrier, 0, 0},
	{"ZaryaBubble", "Zarya", btnShift, false, hk1All, 200, 0},
	{"DVa", "D.Va", btnSecondary, true, map[string]bool{"hitscan": true, "projectile": true, "explosion": true}, 0, 0},
	{"GenjiDeflect", "Genji", btnAbility2, false, map[string]bool{"projectile": true, "hitscan": true, "explosion": true, "melee": true}, 0, 0},
	{"Wraith", "Reaper", btnShift, false, hk1All, 0, 0},
	{"Recall", "Tracer", btnAbility2, false, hk1All, 0, 0.55},
	{"Cryo", "Mei", btnShift, false, hk1All, 0, 0},
}

// hk1Aim is the pitch a defender aims at while it casts (both runs, s16 turn units): Orisa's Protective Barrier is a thrown
// projectile (0x...1846, graph 0xBD7) that flies through players and makes the barrier pet 0x...14A1 where it lands (hk5
// probe: level aim lands it 15 m out, behind the foe at 6 m; 6000 down lands it 2.6 m ahead, where a rocket on it still
// splashes her (40/110; whether stock splash passes a barrier is OPEN); 4500 lands it between, out of the splash).
var hk1Aim = map[string]int{"Orisa": 4500}

// hk1Lead is the seconds a defender stands before the press: Recall rewinds the last 3 s of history, the others only settle.
func hk1Lead(d hk1Defender) float64 {
	if d.name == "Recall" {
		return 3.2
	}
	return 0.5
}

// hk1Loss is the defender's loss over the attacker's 0.8 s volley, with the ability on or not.
func hk1Loss(t *testing.T, d hk1Defender, a hk1Attacker, ability bool) float64 {
	deps := testDeps(t)
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, serverOnly(func(dd *Deps) { dd.Collision = modelFloorLibrary(t, practice(sizes)) }),
		sceneHero{"Alpha", heroGUID(t, deps, d.hero), 0}, sceneHero{"Bravo", heroGUID(t, deps, a.hero), 1})
	me, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	for i := 0; i < 20 && me.handingOver(); i++ {
		s.drive(0.1, actor{me, steady(input{})}, actor{foe, steady(input{})})
	}
	s.placeFrom(me, me, [3]float64{0, 0, 30})
	at := 6.0
	if a.at > 0 {
		at = a.at
	}
	s.placeFrom(foe, me, [3]float64{0, 0, at})
	// standing: Recall's 3 s of history are all here (3.2 s); the others only need to settle on the floor
	s.drive(hk1Lead(d), actor{me, steady(input{})}, actor{foe, steady(input{yaw: 32768})})
	h0 := healthOf(s, me)
	mine := input{held: d.held, pitch: hk1Aim[d.name]}
	if ability {
		mine.buttons = d.buttons
	}
	s.drive(0.3, actor{me, steady(mine)}, actor{foe, steady(input{yaw: 32768})})
	if !d.held {
		mine = input{}
	}
	if a.ult {
		if _, err := s.a.m.FillUltimate(foe, 1); err != nil {
			t.Fatalf("fill %s's ultimate: %v", a.hero, err)
		}
	}
	volley := 0.8
	if d.volley > 0 {
		volley = d.volley
	}
	s.drive(volley, actor{me, steady(mine)}, actor{foe, steady(input{buttons: a.buttons, held: true, yaw: 32768})})
	return h0 - healthOf(s, me)
}

// TestHk1InteractionMatrix runs one subtest per defender (a row: every attacker, open and with the ability) and logs the
// row as a table line; a cell whose outcome is not the expectation fails unless it is listed in hk1Open (a known fault,
// logged as FAULT).
func TestHk1InteractionMatrix(t *testing.T) {
	t.Parallel()
	for _, d := range hk1Defenders {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			var row []string
			for _, a := range hk1Attackers {
				open := hk1Loss(t, d, a, false)
				on := hk1Loss(t, d, a, true)
				want := d.blocks[a.kind]
				limit := 0.5
				if d.absorb > 0 {
					limit = math.Max(limit, open-d.absorb+0.5)
				}
				var verdict string
				switch {
				case open <= 0:
					verdict = "noref"
				case want && on <= limit, !want && on > 0:
					verdict = "ok"
				default:
					verdict = "FAULT"
				}
				row = append(row, fmt.Sprintf("%s=%s(%.0f/%.0f)", a.name, verdict, on, open))
				if verdict == "FAULT" && !hk1Open[d.name+"/"+a.name] {
					t.Errorf("%s vs %s (%s): loss %.0f with the ability, %.0f open; want blocked=%v", d.name, a.name, a.kind, on, open, want)
				}
			}
			t.Logf("MATRIX %s | %s", d.name, strings.Join(row, " "))
		})
	}
}

// hk1Open are the cells known to fail, each logged as FAULT; none since hk11:
// - hk11: a rocket's or grenade's splash stops at an enemy's barrier (combat inSight/blastBlockers: the blast's line of sight
// is a cast with its filter 0x...19, which the barrier's receiver 0x...2A answers 7 for a foe), so Reinhardt's row is
// 0 for Pharah and Junkrat (70 and 67 before); a barrier stops Death Blossom's volley as it does any shot (its cast
// filter meets the barrier, madeHit).
// - hk11: Death Blossom's volley (0x45 n0) writes sync mode 3 (m_synchronization, no projectile entity), so D.Va's Defense
// Matrix and Genji's Deflect, whose filter tests the projectile's entity, take none of it
// (combat unsynced): the defender is hurt as when open.
var hk1Open = map[string]bool{}
