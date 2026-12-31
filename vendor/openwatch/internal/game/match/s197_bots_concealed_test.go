// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: bots that shoot at Sombra while she is in Stealth (user 2026-11-09). The bots' sight (botSight: visibleFoe, seesFoe,
// skilledTarget, an ally's heal look) and a made entity's (madeHost.Sees) cast the sight ray and never asked the hidden-from rule
// (hiddenBody: the filter word's bits 8/9 and the Set Invisible states' radius, off and exempt list), so an enemy filler held her
// and fired while she was hidden from it. While she is hidden from an enemy bot it neither holds nor picks her; an ally bot still
// sees her (bit 8 hides her from no ally); a foe her state lists as detecting her (m_detectingEntities, m_detectingEntities: her graph
// lists a foe that comes within about 2.5 m) or within a state's radius (m_detectionRadius, m_detectionRadius: Sombra's states have
// none) sees her by the rule and may take her; once she fires and her Stealth ends, an enemy bot takes her and she is hurt.
// Also the non-skilled engage tests (seesFoe, visibleFoe: a hero bot's) and a made entity's sight (madeHost.SeesPastBarriers).
func TestS197BotsNeverTargetABodyHiddenFromThem(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var sombra uint64
	for _, h := range deps.Spawnable.All() {
		if h.Name == "Sombra" {
			sombra = h.GUID
		}
	}
	if sombra == 0 {
		t.Skip("no Sombra in the catalogue")
	}
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 3}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, serverOnly(nil))
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, sombra)
	untilControl(t, a, p)
	s := &scene{t: t, a: a, frames: map[*Player]uint32{}, acked: map[*Player]int{}}
	foes, allies := botsOf(a.m, 1), botsOf(a.m, 0)
	if len(foes) == 0 || len(allies) == 0 {
		t.Fatalf("fillers: %d foes, %d allies", len(foes), len(allies))
	}
	var foe *Player
	for _, b := range foes {
		if b.hasBody && b.bot.brain != nil {
			foe = b
			break
		}
	}
	if foe == nil {
		t.Fatal("no enemy filler with a body and a brain")
	}
	// Stage the enemies on the test floor away from the fight. Shots at
	// allies can hit Sombra and end her Stealth during the sight check.
	stage := foe.feet()
	stage[0] -= 300
	stageFoes := func() {
		for i, b := range foes {
			if b.hasBody && b.mover != nil {
				at := b.feet()
				at[0], at[2] = stage[0]+float64(i)*3, stage[2]
				b.mover.Relocate(at)
			}
		}
	}
	place := func(d float64, ticks int, buttons int) {
		for i := 0; i < ticks; i++ {
			stageFoes()
			at := foe.feet()
			p.mover.Relocate([3]float64{at[0], at[1], at[2] + d})
			in := input{}
			if i == 0 {
				in.buttons = buttons
			}
			s.drive(0.016, actor{p, steady(in)})
		}
	}
	// held counts the enemy fillers that hold her while she is hidden from them (the rule per viewer: a foe in her state's detecting
	// list m_detectingEntities sees her)
	held := func() int {
		n := 0
		for _, b := range foes {
			if b.bot.brain != nil && b.bot.brain.target == p.body && a.m.hiddenBody(p, b.body) {
				n++
			}
		}
		return n
	}
	// Finish the cast in spawn before bringing Sombra into enemy range.
	s.drive(0.016, actor{p, steady(input{buttons: btnShift})})
	for i := 0; i < 62*3 && !a.m.hiddenBody(p, 0); i++ {
		s.drive(0.016, actor{p, steady(input{})})
	}
	if !a.m.hiddenBody(p, 0) {
		t.Fatalf("Sombra was not hidden 3 s after the Stealth press (concealers %d)", len(p.concealers))
	}
	radius := 0.0
	for _, st := range p.bodyScript.Comp.StatesOf(setInvisibleClass) {
		if f := st.Field(invisibleRadius); st.Active && !st.Node.ClientOnly && f != nil {
			radius = math.Max(radius, expr.ToFloat(st.Evaluate(f, false), 0))
		}
	}
	t.Logf("Stealth on: radius %.2f m", radius)
	// hidden: 6 m (past the radius) in front of the foe for 3 s
	d := 6.0
	if radius >= d {
		d = radius + 2
	}
	most, hiddenTicks := 0, 0
	detecting := map[*Player]bool{}
	lastHP := a.m.combat.Vitals(p.body).Total()
	t.Logf("hidden window starts at health %.0f", lastHP)
	for i := 0; i < 62*3; i++ {
		place(d, 1, 0)
		if !a.m.hiddenBody(p, foe.body) {
			// the Stealth ends when she is hurt (a shot at an ally near her, splash): what follows is the reveal
			t.Logf("tick %d: the Stealth ended (concealers %d, health %.0f of %.0f)", i, len(p.concealers),
				a.m.combat.Vitals(p.body).Total(), a.m.combat.Vitals(p.body).MostTotal())
			break
		}
		hiddenTicks++
		if hp := a.m.combat.Vitals(p.body).Total(); hp < lastHP {
			t.Logf("tick %d: hidden Sombra hurt %.0f -> %.0f", i, lastHP, hp)
			for _, b := range foes {
				if b.bot.brain != nil {
					t.Logf("  %s at %.1f m holds %X (Sombra %X), hidden from it %v, visible %v took %d seen %d now %d", b.name, math.Sqrt(s197Dist2(b.mover.Position, p.mover.Position)), b.bot.brain.target, p.body, a.m.hiddenBody(p, b.body), a.m.mindOf(b).visible, a.m.mindOf(b).took, a.m.mindOf(b).seen, a.m.tick)
				}
			}
			lastHP = hp
		}
		// a filler keeps a target it lost sight of for its grace (at most 1 s), aiming where it last saw it, and fires only at a
		// target it sees (mindOf.visible); past the grace none holds her
		for _, b := range foes {
			if b.bot.brain != nil && b.bot.brain.target == p.body && a.m.mindOf(b).visible && a.m.hiddenBody(p, b.body) {
				t.Fatalf("tick %d: %s holds the hidden Sombra as visible (it may fire): hidden from it %v, skill %v, sees %v, took %d seen %d now %d", i, b.name, a.m.hiddenBody(p, b.body), b.bot.skill() != nil, a.m.seesFoe(b, p.body, math.Inf(1)), a.m.mindOf(b).took, a.m.mindOf(b).seen, a.m.tick)
			}
		}
		for _, b := range foes {
			if b.hasBody && !a.m.hiddenBody(p, b.body) && !detecting[b] {
				detecting[b] = true
				t.Logf("tick %d: %s (%.1f m from her) detects her (her Set Invisible state's list): it may take her", i, b.name,
					math.Sqrt(s197Dist2(b.mover.Position, p.mover.Position)))
				if !a.m.seesFoe(b, p.body, math.Inf(1)) {
					t.Errorf("tick %d: %s detects Sombra by the rule but its sight does not see her", i, b.name)
				}
			}
		}
		if hiddenTicks > 75 {
			most = max(most, held())
		}
		if (madeHost{a.m}).SeesPastBarriers(foe.body, expr.Vec3{X: foe.mover.Position[0], Y: foe.mover.Position[1] + 1.5, Z: foe.mover.Position[2]}, p.body) {
			t.Fatalf("tick %d: a made entity's sight (madeHost.SeesPastBarriers) from the foe sees the hidden Sombra", i)
		}
		if a.m.seesFoe(foe, p.body, math.Inf(1)) || a.m.visibleFoe(foe, math.Inf(1)) == p.body {
			t.Fatalf("tick %d: the foe sees Sombra while she is hidden from it", i)
		}
	}
	if hiddenTicks < 62 {
		t.Fatalf("Sombra was hidden only %d ticks in front of the foe", hiddenTicks)
	}
	if most != 0 {
		t.Errorf("%d enemy fillers held Sombra past their grace while she was hidden from them", most)
	}
	for _, b := range allies {
		if b.hasBody && b.mover != nil && (a.m.hiddenBody(p, b.body) || !a.m.sees(b, p)) {
			t.Errorf("an ally filler (%s) does not see the stealthed Sombra", b.name)
			break
		}
	}
	// the radius edge: within it the rule says she is seen
	if radius > 0.5 {
		near := radius * 0.5
		place(near, 1, 0)
		if a.m.hiddenBody(p, foe.body) {
			t.Errorf("Sombra %.2f m from the foe (radius %.2f) is hidden from it", near, radius)
		} else if !a.m.seesFoe(foe, p.body, math.Inf(1)) {
			t.Errorf("Sombra within the Stealth radius (%.2f of %.2f m) is not seen by the foe", near, radius)
		}
	}
	// revealed: she fires, the Stealth ends, a foe takes her and she loses health
	v := a.m.combat.Vitals(p.body)
	before := v.Total()
	place(d, 1, 0x01)
	revealed := 0
	for i := 0; i < 62*4 && revealed == 0; i++ {
		place(d, 1, 0)
		if !a.m.hiddenBody(p, foe.body) {
			revealed = i + 1
		}
	}
	if revealed == 0 {
		t.Fatalf("Sombra's fire did not end the Stealth in 4 s")
	}
	most = 0
	for i := 0; i < 62*4 && v.Total() > 0; i++ {
		place(d, 1, 0)
		n := 0
		for _, b := range foes {
			if b.bot.brain != nil && b.bot.brain.target == p.body {
				n++
			}
		}
		most = max(most, n)
	}
	t.Logf("revealed after %d ticks; %d foes held her; health %.0f -> %.0f", revealed, most, before, v.Total())
	if most == 0 {
		t.Errorf("no enemy filler took Sombra in 4 s after her Stealth ended")
	}
	if v.Total() >= before {
		t.Errorf("Sombra took no damage in 4 s after her Stealth ended (%.0f -> %.0f)", before, v.Total())
	}
}

func s197Dist2(a, b [3]float64) float64 {
	return (a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2])
}
