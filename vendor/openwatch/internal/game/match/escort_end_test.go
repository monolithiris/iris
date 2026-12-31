// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
)

// The end of an attack round as the attack modes' script 0xF4A has it (game-mode-and-controller.md "Rounds, overtime
// and the end of the match" 2 and 3, escort.md 9 and 11): every checkpoint adds the new phase end's time (n150 / n151 add
// 0x2937.0x2A33 without Competitive Rules, 0x2937 being the Stack n119 0x3058[0x2934]); after the last phase end n123's false plug
// sets the winner 0x1D65 to the attackers (n124) and stage 4 (n136); at 0:00 with the objective in play overtime 0xD40 holds the
// round (n407 -> n402 -> n419 / n406), the fuse 0x1B3B (0x1B40 = 5) burns out of play (n414) and n214 then ends the round (n137)
// with the defenders' win n147 set at the round's start; without Competitive Rules (0x2548) n126 -> n127 goes to stage 5 at once:
// one round, no side swap.

const (
	modeAttacking = 0x2A2B // the attacking team
	modeWinner    = 0x1D65
	modeOvertime  = 0xD40
	modePhaseEnd  = 0x2937 // current_phase_end
	modeTimerFuse = 0x1B3B
	phaseTimeVar  = 0x2A33 // the time a phase end gives without Competitive Rules (0x2938 / 0x2939 with them)
)

// modeVar is a variable of the mode graph: its entity's, else the first of its instances that holds it; nil when none does.
func modeVar(r *modescript.Runner, id int) expr.Value {
	if v := r.Comp.EntityVar(id, false); v != nil && v.Value() != nil {
		return v.Value()
	}
	for _, inst := range r.Comp.Instances() {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil && v.Value() != nil {
			return v.Value()
		}
	}
	return nil
}

// placedVar is a variable the map data gives an object's graphs (the placeable's variables over its definition); false when none.
func placedVar(a *bench, entity uint32, id int) (float64, bool) {
	if a.m.objects == nil {
		return 0, false
	}
	for _, r := range a.m.objects.Runners {
		if r.Entity() != entity {
			continue
		}
		for _, g := range r.Object.Graphs {
			if v, ok := g.Vars[id]; ok {
				return expr.Float(v), true
			}
		}
	}
	return 0, false
}

func TestTheEscortsCheckpointsAddTheirPhaseTimeAndTheAttackersWinAtTheLast(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, nil)
	a, r := c.a, c.a.m.modePlay.mode
	attacking := expr.Int(modeVar(r, modeAttacking))
	c.set(3, 0)
	last, _ := r.Seconds()
	checkpoints := 0
	for i := 0; i < 62*400 && modeStage(a) == 3; i++ {
		if i%(62*30) == 0 {
			if _, err := a.m.SetRemainingTime(c.players[0][0], 600); err != nil {
				t.Fatalf("set the clock: %v", err)
			}
			last, _ = r.Seconds()
		}
		c.tick(1)
		now, _ := r.Seconds()
		if now > last+1 && modeStage(a) == 3 {
			checkpoints++
			end, _ := modeVar(r, modePhaseEnd).(expr.Entity)
			want, ok := placedVar(a, end.ID, phaseTimeVar)
			t.Logf("checkpoint %d at %.2f: the clock +%.2f, the new phase end %08X gives 0x2A33 = %v (%v)", checkpoints, c.cart.Distance(), now-last, end.ID, want, ok)
			if !ok || math.Abs(now-last-want) > 0.05 {
				t.Errorf("checkpoint %d: the clock gained %.2f s, the new phase end's map data 0x2A33 is %v (found %v)", checkpoints, now-last, want, ok)
			}
		}
		last = now
	}
	t.Logf("the round's end at %.2f after %d checkpoints: stage %d, winner %v, attacking %d", c.cart.Distance(), checkpoints, modeStage(a), modeVar(r, modeWinner), attacking)
	if checkpoints == 0 {
		t.Errorf("no checkpoint added time")
	}
	if modeStage(a) < 4 {
		t.Fatalf("the cart pushed by three never ended the round (distance %.2f)", c.cart.Distance())
	}
	if w := expr.Int(modeVar(r, modeWinner)); w != attacking {
		t.Errorf("the attackers took the last phase end: winner %d, want the attacking team %d (n124)", w, attacking)
	}
	c.tick(62)
	if s := modeStage(a); s != 5 {
		t.Errorf("a second after the round's end the stage is %d, want 5 (no Competitive Rules: n126 -> n127)", s)
	}
	if got := expr.Int(modeVar(r, modeAttacking)); got != attacking {
		t.Errorf("the attacking team became %d after the round, want %d (one round, no swap)", got, attacking)
	}
}

func TestTheEscortsOvertimeHoldsTheRoundAndTheDefendersWinWhenItBurnsOut(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, nil)
	a, r := c.a, c.a.m.modePlay.mode
	attacking := expr.Int(modeVar(r, modeAttacking))
	c.set(1, 0)
	c.tick(62)
	if _, err := a.m.SetRemainingTime(c.players[0][0], 0.5); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	c.tick(62 * 2)
	if s := modeStage(a); s != 3 {
		t.Fatalf("at 0:00 with an attacker on the cart the stage is %d, want 3 (overtime)", s)
	}
	if expr.Float(modeVar(r, modeOvertime)) == 0 {
		t.Fatalf("at 0:00 with an attacker on the cart there is no overtime 0xD40 (n419 / n406)")
	}
	c.tick(62 * 20)
	if s := modeStage(a); s != 3 {
		t.Fatalf("20 s of overtime on the cart ended the round (stage %d); the fuse is refilled in play (n416 / n418)", s)
	}
	// past 15 s of overtime (0x1E20) the fuse is refilled only to max(1.5, 5 - (t - 15) * 0.233) (n418, rate 0xD41 = 5 * 0.7 / 15)
	fuse := expr.Float(modeVar(r, modeTimerFuse))
	t.Logf("in overtime on the cart for 20 s: fuse 0x1B3B = %.3f", fuse)
	if fuse < 1.5 || fuse > 4.5 {
		t.Errorf("after 20 s of overtime on the cart the fuse is %.3f, want below 5 and at least 1.5 (n418)", fuse)
	}
	c.set(0, 0)
	n := 0
	for ; n < 62*30 && modeStage(a) == 3; n++ {
		c.tick(1)
	}
	secs := float64(n) * 0.016
	t.Logf("the cart left in overtime: the round ended %.2f s later, stage %d, winner %v, attacking %d", secs, modeStage(a), modeVar(r, modeWinner), attacking)
	if modeStage(a) == 3 {
		t.Fatalf("30 s off the cart in overtime and the round goes on")
	}
	if math.Abs(secs-fuse) > 0.2 {
		t.Errorf("the round ended %.2f s after the cart was left, want the fuse's %.2f s burnt at 1 a second (n414)", secs, fuse)
	}
	if w := expr.Int(modeVar(r, modeWinner)); w != 1-attacking {
		t.Errorf("the clock and overtime ran out: winner %d, want the defending team %d (n147)", w, 1-attacking)
	}
}

// With Competitive Rules (0x2548, true in every "- Competitive" ruleset: a competitive card's premade ruleset gives it, playedRules)
// the round's end does not end the match: n126's other plug runs the round over sequence (n85; the results screen 0xC35 for 11.6 s,
// n86), n99 counts the round (0x1EDD), n153 swaps the sides (0x2A2B = 1 - 0x2A2B) and n101 goes back to stage 1 (assemble).
func TestACompetitiveEscortSwapsTheSidesForTheSecondRound(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, func(d *Deps) { d.Settings.Rules = map[int]expr.Value{0x2548: true} })
	a, r := c.a, c.a.m.modePlay.mode
	attacking := expr.Int(modeVar(r, modeAttacking))
	rounds := expr.Int(modeVar(r, 0x1EDD))
	c.set(0, 0)
	if _, err := a.m.SetRemainingTime(c.players[0][0], 0.5); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	n := 0
	for ; n < 62*20 && modeStage(a) == 3; n++ {
		c.tick(1)
	}
	t.Logf("competitive: the first round's attack ended %.2f s after 0:00 (overtime %v)", float64(n)*0.016, modeVar(r, modeOvertime))
	if s := modeStage(a); s != 4 {
		t.Fatalf("the first round's clock ran out off the cart: stage %d, want 4", s)
	}
	n = 0
	for ; n < 62*30 && modeStage(a) == 4; n++ {
		c.tick(1)
	}
	t.Logf("competitive: stage 4 for %.2f s, then stage %d; attacking %d -> %v; rounds 0x1EDD %d -> %v; clock %v", float64(n)*0.016, modeStage(a), attacking, modeVar(r, modeAttacking), rounds, modeVar(r, 0x1EDD), modeVar(r, modescript.TimerVar))
	if s := modeStage(a); s != 1 {
		t.Errorf("after the first competitive round the stage is %d, want 1 (n101: the second round's assemble)", s)
	}
	if got := expr.Int(modeVar(r, modeAttacking)); got != 1-attacking {
		t.Errorf("the second round's attacking team is %d, want %d (n153 swaps the sides)", got, 1-attacking)
	}
	if got := expr.Int(modeVar(r, 0x1EDD)); got != rounds+1 {
		t.Errorf("the round counter 0x1EDD is %d after the first round, want %d (n99)", got, rounds+1)
	}
}

// Assault on Temple of Anubis, the same script 0xF4A: the current objective 0x2937 is a point (n129 case 0, 0x79E to it); the
// attackers standing on it capture it (its 0x7A1 / 0x7A2, n120 -> 0x3061, n212), the clock gains the next point's 0x2A33 (n150 /
// n151), and taking the last point sets the attackers' win (n124) and, without Competitive Rules, stage 5 (n127).
func TestTheAssaultsPointsAddTheirTimeAndTheAttackersWinAtTheLast(t *testing.T) {
	t.Parallel()
	points := runPoints(t, guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", true)
	if points != 1 {
		t.Errorf("%d points added time before the last, want 1 (Anubis A)", points)
	}
}

// Hybrid on King's Row: its first objective is a point (hybrid.md 8: a captured point advances the phase once through the same
// n259-free path n120 -> n212), and taking it adds the payload phase end's 0x2A33 to the clock.
func TestTheHybridsPointAddsThePayloadsTime(t *testing.T) {
	t.Parallel()
	if points := runPoints(t, guidname.MapKingsRow, guidname.ModeHybrid, "Hybrid", false); points != 1 {
		t.Errorf("King's Row's point added time %d times, want once", points)
	}
}

// runPoints stands the attackers of a 3v3 bench of the map's mode on its current objective (0x2937, a point) and checks every
// time the clock gains against the next objective's map data 0x2A33; toEnd goes on to the round's end and checks the attackers'
// win and stage 5, else it stops after the first gain. It returns the gains counted.
func runPoints(t *testing.T, mapGUID, modeGUID uint64, name string, toEnd bool) int {
	game, ok := testDeps(t).Maps.Find(mapGUID, modeGUID, name, false, []int{3, 3})
	if !ok {
		t.Skipf("no %s map %X in the map list", name, mapGUID)
	}
	a := newBenchWith(t, game, nil)
	var players []*Player
	for i := 0; i < 6; i++ {
		players = append(players, a.join(uint64(i+1), string(rune('a'+i)), i%2))
	}
	for _, p := range players {
		a.spawn(p)
	}
	heroes := []uint64{chargeHero, strikeHero, guidname.HeroTracer}
	for i, p := range players {
		a.pick(p, heroes[i/2])
	}
	for i := 0; i < 240*62 && (a.m.modePlay.mode == nil || modeStage(a) != 3); i++ {
		a.step()
		if i%125 == 0 && a.m.modePlay.mode != nil && modeStage(a) < 3 {
			_, _ = a.m.SetRemainingTime(players[0], 1)
		}
	}
	r := a.m.modePlay.mode
	if r == nil || modeStage(a) != 3 {
		t.Fatalf("%s never reached its attack (stage %d)", name, modeStage(a))
	}
	attacking := expr.Int(modeVar(r, modeAttacking))
	if _, err := a.m.SetRemainingTime(players[0], 600); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	last, _ := r.Seconds()
	points := 0
	for i := 0; i < 62*240 && modeStage(a) == 3 && (toEnd || points == 0); i++ {
		point, _ := modeVar(r, modePhaseEnd).(expr.Entity)
		var at [3]float64
		for _, o := range a.m.objects.Runners {
			if o.Entity() == point.ID {
				at, _, _ = o.Pose()
			}
		}
		for k, p := range players {
			if !p.hasBody {
				continue
			}
			pos := expr.Vec3{X: at[0] + 0.6*float64(k/2-1), Y: at[1] + 1, Z: at[2]}
			if p.team != attacking {
				pos.Y += 30
			}
			a.m.teleportOther(p.body, pos)
		}
		a.step()
		now, _ := r.Seconds()
		if now > last+1 && modeStage(a) == 3 {
			points++
			next, _ := modeVar(r, modePhaseEnd).(expr.Entity)
			want, ok := placedVar(a, next.ID, phaseTimeVar)
			t.Logf("point %d (%08X) taken after %.2f s: the clock +%.2f, the next objective %08X gives 0x2A33 = %v (%v)", points, point.ID, float64(i)*0.016, now-last, next.ID, want, ok)
			if !ok || math.Abs(now-last-want) > 0.05 {
				t.Errorf("point %d: the clock gained %.2f s, the next objective's map data 0x2A33 is %v (found %v)", points, now-last, want, ok)
			}
		}
		last = now
	}
	if !toEnd {
		return points
	}
	t.Logf("%s's end after %d points: stage %d, winner %v, attacking %d", name, points, modeStage(a), modeVar(r, modeWinner), attacking)
	if modeStage(a) < 4 {
		t.Fatalf("the attackers on the points never ended the round")
	}
	if w := expr.Int(modeVar(r, modeWinner)); w != attacking {
		t.Errorf("the attackers took the last point: winner %d, want %d (n124)", w, attacking)
	}
	a.step()
	if s := modeStage(a); s != 5 {
		t.Errorf("after the last point the stage is %d, want 5 (n126 -> n127)", s)
	}
	return points
}

// Catches: the announcer never said "Sixty/Thirty/Ten seconds remaining" as an escort clock ran down (live 2026-12-03: 3 of
// them in 41 rounds, each where a write set the clock, none as it counted). 0xF4A n244 keeps #7974 = ceil(#1303), and n240's
// 60, 30 and 10 cases broadcast the lines' messages to the announcer 0x3F2; the held message n19 read the chase #1303 (n141)
// before its Tick each update, so its Changed saw no change and n244 never heard the clock move.
func TestTheAnnouncerSaysTheTimeLeftAsTheEscortsClockRunsDown(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, nil)
	a := c.a
	p := c.players[0][0]
	c.set(1, 0)
	c.tick(62)
	if _, err := a.m.SetRemainingTime(p, 65); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	c.set(0, 0) // off the cart: a checkpoint would add time (n150 / n151)
	box := a.boxes[p]
	box.sent = nil
	c.tick(62 * 60)
	said := map[uint64]int{}
	for _, m := range box.sent {
		if m.id == messages.VoiceLineID {
			said[jamcodec.UintAt(m.value, "+0x90")]++
		}
	}
	for _, line := range []uint64{guidname.VoiceLineSixtySecondsRemaining, guidname.VoiceLineThirtySecondsRemaining, guidname.VoiceLineTenSecondsRemaining} {
		if said[line] != 1 {
			t.Errorf("line %#x said %d times as the clock ran from 65 s to 5 s, want once (lines said: %v)", line, said[line], said)
		}
	}
}
