// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/script/expr"
)

// The displacement matrix (hk21): an attacker uses one push at a defender player, once with the defender's state on and
// once without; the cell is how far the attack moved the defender along the attacker's axis (the defender's own motion
// taken off: the same run with no attack), against the expectation from the data.
//
// Expectations, by the defender's state (graph scan of every MovementMod STUStatescriptStateMovementMod whose mod index m_float is 0x1A,
// the knockback scale the mover multiplies a push by, mover/knock.go; hk21 scan, 20 nodes):
// - none (Soldier: 76 standing): every push moves him.
// - Mei's Cryo-Freeze: a MovementMod set (STUStatescriptStateMovementModOp_Set_Float) 0x1A to 0 while the state is on (graph 0x5FE n9) -> no push
// (the defender's mover knock scale is logged at the hit: 0 in the cell).
// - Reinhardt's Charge (graph 0x7D, charge_test.go): no 0x1A mod in 0x7D (not among the 20 scanned nodes); Reinhardt's
// own scale is 0.7 (graph 0xA4 n28, multiply 0.7, on in every Reinhardt cell) -> he is pushed while charging.
// - Wraith Form, Fade: IsPhased (#530) -> a phased target refuses another's strikes (combat/status.go phasedFrom) and the
// push rides on the strike's package -> no push.
// - Reinhardt's Barrier Field held: the barrier answers a foe's shot filter (hk1), so a projectile push (Concussive
// Blast) bursts on it -> no push, and so does a search that asks for sight (Soundwave, hk23); Rocket Punch's body sweep
// and Graviton's aura still reach him.
// - Whole Hog: its pellets push (the ultimate's ModifyHealth knock rings); Earthshatter is a stun (no push, only the
// knock-down status).
type hk21Attacker struct {
	name, hero string
	steps      []hk21Step
	ult        bool
	at         float64
	// projectile: its push rides a shot or a sight ray a barrier stops
	projectile bool
	// pushes: whether the attack moves an open target at all
	pushes bool
	// pitch: the aim down (s16 units) while the attack's buttons run; 0 flat at the defender
	pitch int
}

type hk21Step struct {
	buttons int
	secs    float64
}

type hk21Defender struct {
	name, hero string
	buttons    int
	held       bool
	yaw        int // the defender's facing while its state runs (0: toward the attacker)
	// immune: no push of any kind lands while the state is on (knock scale 0 or phased)
	immune  bool
	barrier bool
	// carried: the state moves the defender itself (Charge), across the attacker's axis
	carried bool
}

var hk21Attackers = []hk21Attacker{
	// hk23: Soundwave's search (0x776 n29 TrackTargets) asks for sight (m_lineOfSightRequired 1) and names no filter (m_lineOfSightFilter nil), so
	// it casts the client's default sight filter, which a foe's
	// barrier answers: its push needs a line the barrier stops, as a shot's does.
	{"Soundwave", "Lúcio", []hk21Step{{btnSecondary, 0.05}}, false, 3, true, true, 0},
	{"Concussive", "Pharah", []hk21Step{{btnAbility2, 0.05}}, false, 4, true, true, 0},
	{"RocketPunch", "Doomfist", []hk21Step{{btnSecondary, 0.6}}, false, 4, false, true, 0},
	// hk25: the surge's projectile falls by its motion (0x25F st0, #7389) and the surge (0x03E2) pulls the enemies within its
	// 6 m toward a point 1.5 m over it (0x261, zarya_test.go): aimed flat it moved the target 0.27 m (where it came down was not
	// read); aimed 6000 down from the eye it comes down short of the target, between the two, and pulls the target in.
	// The pull is the status's MovementMod (0x261 n0), put on each body within 6 m of the surge (an aura, no shot and no sight
	// ray), so a barrier's holder is pulled too (the header's "Graviton's aura still reach him"): not a projectile push.
	// Marked one before, the barrier cell froze at the status's first damage (0x261 n2, 5 a second), which came the frame the
	// pull began while that ModifyHealth paid each frame: 0.00 there was the freeze, not the barrier; paid every 0.2 s
	// (m_updateRate = 3) the first damage came after the window and the whole pull (0.60) showed.
	{"Graviton", "Zarya", []hk21Step{{btnUltimate, 0.05}}, true, 5, false, true, 6000},
	{"WholeHog", "Roadhog", []hk21Step{{btnUltimate, 0.05}, {0, 0.6}, {btnPrimary, 1.2}}, true, 4, true, true, 0},
	{"Earthshatter", "Reinhardt", []hk21Step{{btnUltimate, 0.05}}, true, 5, false, false, 0},
}

var hk21Defenders = []hk21Defender{
	{"Plain", "Soldier: 76", 0, false, 0, false, false, false},
	{"Charge", "Reinhardt", btnShift, false, 16384, false, false, true},
	{"Barrier", "Reinhardt", btnSecondary, true, 0, false, true, false},
	{"Wraith", "Reaper", btnShift, false, 0, true, false, false},
	{"Fade", "Moira", btnShift, false, 0, true, false, false},
	{"Cryo", "Mei", btnShift, false, 0, true, false, false},
}

// hk21Push runs one cell: the defender's axial and total shift (metres) over 1.5 s from the attack, the defender's knock
// scale at the attack, and the defender's graphs then.
func hk21Push(t *testing.T, d hk21Defender, a hk21Attacker, ability, attack bool, end *int) (axial, planar, scale float64, graphs []int) {
	deps := testDeps(t)
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(dd *Deps) { dd.Collision = modelFloorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, deps, d.hero), 0}, sceneHero{"Bravo", heroGUID(t, deps, a.hero), 1})
	me, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	for i := 0; i < 20 && me.handingOver(); i++ {
		s.drive(0.1, actor{me, steady(input{})}, actor{foe, steady(input{})})
	}
	s.placeFrom(me, me, [3]float64{0, 0, 30})
	s.placeFrom(foe, me, [3]float64{0, 0, a.at})
	s.drive(1, actor{me, steady(input{})}, actor{foe, steady(input{yaw: 32768})})
	if a.ult && attack {
		if _, err := s.a.m.FillUltimate(foe, 1); err != nil {
			t.Fatalf("fill %s's ultimate: %v", a.hero, err)
		}
	}
	from := me.mover.Position
	axis := [2]float64{foe.mover.Position[0] - from[0], foe.mover.Position[2] - from[2]}
	n := math.Hypot(axis[0], axis[1])
	axis = [2]float64{axis[0] / n, axis[1] / n}
	foeYaw := wrapYaw(hk20Yaw(foe, me))
	mine := input{held: d.held, yaw: d.yaw}
	if ability {
		mine.buttons = d.buttons
	}
	s.drive(0.15, actor{me, steady(mine)}, actor{foe, steady(input{yaw: foeYaw})})
	if !d.held {
		mine = input{yaw: d.yaw}
	}
	scale = me.mover.KnockScale()
	graphs = hk20Graphs(me)
	// hk24: a state that is not held ends by its own clock (Wraith Form 3 s) while a long attack still runs (Whole Hog fires
	// on after its button), and a held barrier breaks under it (Whole Hog takes the 1600 of 0x...2A down in 1.9 s, traced:
	// its pellets meet the barrier, ticks 1317..1426, then the body), and a push that lands after the state is off is a right
	// one: the shift of an immune defender is read at the tick the state ends by its own clock (phased or knock scale 0,
	// hk24Immune, in the run without the attack: an attack that ends the state early is the cell's own fault, end), that of
	// a barrier's holder at the first tick a shot's attack hurts its body (the barrier no longer stands between).
	var frozen *[3]float64
	guard := d.immune && ability && hk24Immune(deps, me)
	shielded := d.barrier && ability && a.projectile
	health := healthOf(s, me)
	watch := func(in input) func(int) input {
		return func(int) input {
			ended := guard && !attack && *end == 0 && !hk24Immune(deps, me)
			if ended {
				*end = s.a.tick
			}
			if frozen == nil && (ended || (guard && attack && *end > 0 && s.a.tick >= *end) || (shielded && healthOf(s, me) < health)) {
				p := me.mover.Position
				frozen = &p
				t.Logf("FREEZE %s/%s attack=%v tick %d", d.name, a.name, attack, s.a.tick)
			}
			return in
		}
	}
	for _, st := range a.steps {
		in := input{yaw: wrapYaw(hk20Yaw(foe, me))} // hk22: aimed at the defender each step (a carried one moves)
		if attack {
			in.buttons, in.held = st.buttons, st.buttons != 0
			in.pitch = a.pitch
		}
		s.drive(st.secs, actor{me, watch(mine)}, actor{foe, steady(in)})
	}
	s.drive(1.5, actor{me, watch(mine)}, actor{foe, steady(input{yaw: foeYaw})})
	at := me.mover.Position
	if frozen != nil {
		at = *frozen
	}
	dx, dy, dz := at[0]-from[0], at[1]-from[1], at[2]-from[2]
	// toward the attacker is +: a push away is negative, Graviton's pull positive. The total shift is 3D (hk22): a
	// pull toward a centre over the target lifts it rather than moving it on the floor.
	return dx*axis[0] + dz*axis[1], math.Sqrt(dx*dx + dy*dy + dz*dz), scale, graphs
}

// hk24Immune says no push can land on the player now: its IsPhased (#530, combat.phased) is on or its mover's knock scale is 0.
func hk24Immune(deps *Deps, p *Player) bool {
	if p.mover.KnockScale() == 0 {
		return true
	}
	if p.bodyScript == nil {
		return false
	}
	v := p.bodyScript.Comp.EntityVar(deps.Names.PhasedVar(), false)
	return v != nil && expr.Truthy(v.Value())
}

// hk21Moved is the attack's own share of the defender's shift: the run with the attack against the same run without.
func hk21Moved(t *testing.T, d hk21Defender, a hk21Attacker, ability bool) (float64, float64, []int) {
	end := 0 // hk24: the run without the attack first: the tick the defender's state ends by its own clock
	ax0, pl0, _, _ := hk21Push(t, d, a, ability, false, &end)
	ax1, pl1, scale, graphs := hk21Push(t, d, a, ability, true, &end)
	if d.carried {
		// hk22: the carry runs across the attacker's axis (yaw 16384), so an attack that ends it (a stun ends Charge 0x7D)
		// changes the total shift by the carry, not by a push: only the axial share is the attack's.
		return math.Abs(ax1 - ax0), scale, graphs
	}
	return math.Max(math.Abs(ax1-ax0), math.Abs(pl1-pl0)), scale, graphs
}

// hk21Open are the cells known off the expectation (logged as FAULT), with the reason in OPEN.md "From hk21".
var hk21Open = map[string]bool{
	// Rocket Punch's push is no package: D07 n58 (movement action, gated only by STUConfigVarGetEntityKnockbackScalar() > 0, n59/n66) runs CO on #40,
	// the body TrackTargets n67 found (filter kinds 0x3FFFFFFF, no none-of mask, no condition), in that body's own script;
	// phasedFrom is never asked. What keeps a phased body out of the client's sweep is not cited (the server's filter word,
	// entities.go FilterWord, has no phased bit): OPEN.
	// hk23: n67's m_filter needs all of tag 0x0D60000000000385 (mask 0x3FFFFFFF) and its sight filter m_lineOfSightFilter (entry
	// STURayCastGameplayFilterDef A=0x80 scene flag, B=0, held 1, else 2) is not cast by the server; whether a phased body sets scene flag 0x80
	// (component 1 +0x270) is not read: OPEN.
	// hk25: Wraith/RocketPunch and Fade/RocketPunch closed: a phased body is out of an enemy's search (query.phasedFrom);
	// fail-without 7.38.
	// hk25: Plain/Graviton closed by the aim (pitch 6000: 0.60 m, flat 0.27). Charge carries Reinhardt across the axis out of
	// where the surge comes down (0.00): OPEN (harness).
	"Charge/Graviton": true,
	// Charge carries Reinhardt out of the punch's reach during its 0.6 s wind-up even re-aimed each step (harness, OPEN).
	"Charge/RocketPunch": true,
}

// TestHk21DisplacementMatrix runs one subtest per defender; each attacker is a cell: moved (> 0.3 m) or not, against the
// expectation (the open run is the reference: an attack that never moves the plain target makes no cell).
func TestHk21DisplacementMatrix(t *testing.T) {
	t.Parallel()
	for _, d := range hk21Defenders {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			var row []string
			for _, a := range hk21Attackers {
				moved, scale, graphs := hk21Moved(t, d, a, d.buttons != 0)
				want := a.pushes && !d.immune && !(d.barrier && a.projectile)
				got := moved > 0.3
				verdict := "ok"
				if got != want {
					verdict = "FAULT"
					if !hk21Open[d.name+"/"+a.name] {
						t.Errorf("%s vs %s: moved %.2f m, want moved=%v (knock scale %.2f, graphs %X)", a.name, d.name, moved, want, scale, graphs)
					}
				}
				row = append(row, fmt.Sprintf("%s %s %.2f", a.name, verdict, moved))
				t.Logf("MATRIX %s/%s | %s moved %.2f want %v | knock scale %.2f | graphs %X", d.name, a.name, verdict, moved, want, scale, graphs)
			}
			t.Logf("ROW %s | %s", d.name, strings.Join(row, " | "))
		})
	}
}

// TestHk21Stuns: a stun ends a channelled ultimate (Reaper's Death Blossom, the volley graph 0x45) as sleep does
// (TestHk20Interrupts): Cassidy's Flashbang, Brigitte's Shield Bash and Reinhardt's Earthshatter on Reaper mid-blossom.
// Each case runs with and without the stun; the cell is whether 0x45 runs after it, and the stun graphs Reaper started.
func TestHk21Stuns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, caster string
		steps        []hk21Step
		ult          bool
	}{
		{"Flashbang", "Cassidy", []hk21Step{{btnAbility2, 0.05}}, false},
		{"ShieldBash", "Brigitte", []hk21Step{{btnSecondary, 0.3}, {btnSecondary | btnPrimary, 0.05}}, false},
		{"Earthshatter", "Reinhardt", []hk21Step{{btnUltimate, 0.05}, {0, 0.8}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runs := [2]bool{}
			for i, stun := range []bool{false, true} {
				s, me, foe := hk20Pair(t, c.caster, "Reaper")
				yaw := hk20Yaw(me, foe)
				if _, err := s.a.m.FillUltimate(foe, 1); err != nil {
					t.Fatal(err)
				}
				if c.ult {
					if _, err := s.a.m.FillUltimate(me, 1); err != nil {
						t.Fatal(err)
					}
				}
				s.drive(0.05, actor{me, steady(input{yaw: yaw})}, actor{foe, steady(input{buttons: btnUltimate, held: true, yaw: 32768})})
				s.drive(0.3, actor{me, steady(input{yaw: yaw})}, actor{foe, steady(input{yaw: 32768})})
				before := hk20Graphs(foe)
				for _, st := range c.steps {
					in := input{yaw: yaw}
					if stun {
						in.buttons, in.held = st.buttons, true
					}
					s.drive(st.secs, actor{me, steady(in)}, actor{foe, steady(input{yaw: 32768})})
				}
				s.drive(0.5, actor{me, steady(input{yaw: yaw})}, actor{foe, steady(input{yaw: 32768})})
				runs[i] = runsGraph(foe, 0x45)
				t.Logf("MATRIX %s stun=%v | Reaper started %v | runs 45: %v", c.name, stun, hk20New(before, hk20Graphs(foe)), runs[i])
			}
			if !runs[0] {
				t.Errorf("%s: Death Blossom never ran without the stun (no reference)", c.name)
			} else if runs[1] && !hk21Open["Stun/"+c.name] {
				t.Errorf("%s: Death Blossom still runs after the stun", c.name)
			}
		})
	}
}

// TestHk21AmpItUp: Lúcio's heal song on a hurt teammate 6 m off, with and without Amp It Up, over hk20Watch's 2 s. The
// song's aura graph 0x267 sets #10393 = 16 (n37) and #10394 = 36 (n38); the heal Stack n20 is #10393 / #4733 (16 a second
// with one Lúcio's song on the target), the amped Stack n18 #10394 / #6590 + #10393 / #4733 (52 a second); ModifyHealth
// n17 / n35 heal that amount a second. Amp It Up holds owner 0x94D for 3 s (0x277),
// longer than the watch, so the amped watch heals at 52 a second from shortly after the press: at least 1.5 s of it.
func TestHk21AmpItUp(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		row      hk20Row
		min, max float64
	}{
		{hk20Rows[5], 16*2 - 4, 16*2 + 4},
		{hk20Rows[6], 16*0.5 + 52*1.5, 52*2 + 4},
	} {
		t.Run(c.row.name, func(t *testing.T) {
			t.Parallel()
			s, p, b, before, _ := hk20Cast(t, c.row)
			f, _, started, h0, h1 := hk20Watch(s, p, b, c.row, before)
			t.Logf("MATRIX %s | healed %.0f in 2 s (want %.0f..%.0f) | heal-taken factor %.2f | started %v", c.row.name, h1-h0, c.min, c.max, f[3], started)
			if h1-h0 < c.min || h1-h0 > c.max {
				t.Errorf("%s: healed %.0f, want %.0f..%.0f", c.row.name, h1-h0, c.min, c.max)
			}
		})
	}
}
