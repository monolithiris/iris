// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The payload's speed, contest and roll-back as its graph 0x1225 has them:
// TrackTargets fills 0x1A9F (attackers) and 0x1AA0 (defenders) from a 7 m sphere; n4 moves the cart at min(2, 1.5 + 0.25 * (n - 1))
// route units a second for n pushers; one defender near sets the contest lock 0xBD9 (n57 -> n59), which the Wait n60 (0xBD8 = 1 s)
// lifts a second after the last defender left; with no attacker the Wait n10 (0x908 = 10 s) holds the cart, then n8 rolls it back
// at 0.3 units a second. Gibraltar Escort, players put on the cart every tick (the test stands them there: no walk).

const (
	cartAttackers = 0x1A9F
	cartDefenders = 0x1AA0
)

// cartList is the length of a list variable of the cart's graphs (the first instance that holds it), -1 when none holds it.
func cartList(r *mapobjs.Runner, id int) int {
	for _, inst := range r.Roots {
		for _, v := range inst.Vars() {
			if v.ID == id && v.Instance != 0 {
				if a, ok := v.Value().(expr.Array); ok {
					return len(a)
				}
				return 0
			}
		}
	}
	return -1
}

// cartRun is a Gibraltar Escort bench in its attack (stage 3) with the cart moved by one pusher: set(att, def) stands that many
// of each team on the cart for the next ticks, tick(n) steps n frames.
type cartRun struct {
	a           *bench
	players     [2][]*Player
	cart        *mapobjs.Runner
	attack, def int
	set         func(att, def int)
	tick        func(n int)
}

// nearCheckpoint stands the cart 3 m short of its next phase end, its route state writing it as a walk that got there; the phase
// end's own arrival, the clock it adds and the round's end still run through the graph. The walks are played in real time once per mode
// (TestTheEscortsCheckpointsAddTheirPhaseTimeAndTheAttackersWinAtTheLast, TestTheCartMoves...).
func (c *cartRun) nearCheckpoint() {
	c.a.t.Helper()
	at := c.cart.Distance()
	rw, ok := c.cart.Comp.World.(runtime.RouteWorld)
	if !ok {
		c.a.t.Fatal("the cart has no route")
	}
	for _, end := range rw.PhaseEnds() {
		if end > at+3 {
			c.cart.JumpRoute(end - 3)
			c.tick(2)
			return
		}
	}
}

func newCartRun(t *testing.T, tune func(*Deps)) *cartRun {
	return newCartRunCard(t, 7, tune)
}

// newCartRunCard is newCartRun for a match made for a queue card.
func newCartRunCard(t *testing.T, card uint64, tune func(*Deps)) *cartRun {
	return newCartRunHeroes(t, card, tune, []uint64{chargeHero, strikeHero, guidname.HeroTracer}) // one of each per team: a team plays a hero once
}

// newCartRunHeroes is newCartRunCard with the three heroes each team plays (k-th player of a team plays heroes[k]).
func newCartRunHeroes(t *testing.T, card uint64, tune func(*Deps), heroes []uint64) *cartRun {
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
	if !ok {
		t.Skip("no Gibraltar Escort in the map list")
	}
	a := newBenchCard(t, game, card, serverOnly(tune)) // the cart tests read the mode and the cart, not the frames
	var players [2][]*Player
	for i := 0; i < 6; i++ {
		p := a.join(uint64(i+1), string(rune('a'+i)), i%2)
		players[i%2] = append(players[i%2], p)
	}
	for _, team := range players {
		for _, p := range team {
			a.spawn(p)
		}
	}
	for _, team := range players {
		for k, p := range team {
			a.pick(p, heroes[k])
		}
	}
	var cart *mapobjs.Runner
	for i := 0; i < 60*62 && cart == nil; i++ {
		a.step()
		if a.m.objects != nil {
			for _, r := range a.m.objects.Runners {
				for _, g := range r.Graphs {
					if g.Index == 0x1225 && r.Routed() && !r.Gone { // the payload's graph
						cart = r
					}
				}
			}
		}
	}
	if cart == nil {
		t.Fatal("no routed object (the cart) after a minute")
	}
	all := func() bool {
		for _, ps := range players {
			for _, p := range ps {
				if !p.hasBody {
					return false
				}
			}
		}
		return true
	}
	for i := 0; i < 120*62 && !all(); i++ {
		a.step()
	}
	if !all() {
		t.Fatal("not every player has a body after two minutes")
	}
	// on[team] is how many of the team's players stand on the cart; the rest are held 30 m above it (out of its 7 m sphere)
	var on [2]int
	place := func() {
		pos, _, _ := cart.Pose()
		for team, ps := range players {
			for k, p := range ps {
				if !p.hasBody {
					continue
				}
				at := [3]float64{pos[0] + 0.6*float64(k-1), pos[1] + 1, pos[2]}
				if k >= on[team] {
					at[1] += 30
				}
				a.m.teleportOther(p.body, expr.Vec3{X: at[0], Y: at[1], Z: at[2]})
			}
		}
	}
	tick := func(n int) {
		for i := 0; i < n; i++ {
			place()
			a.step()
		}
	}
	// the attacking team: the one whose player the cart lists in 0x1A9F with one of each team on it
	on = [2]int{1, 1}
	attack := -1
	for i := 0; i < 160 && attack < 0; i++ {
		tick(31)
		if cartList(cart, cartAttackers) == 1 && cartList(cart, cartDefenders) == 1 {
			// which one: put team 0's alone and look again
			on = [2]int{1, 0}
			tick(10)
			if cartList(cart, cartAttackers) == 1 {
				attack = 0
			} else {
				attack = 1
			}
		}
		if attack < 0 && i%4 == 3 {
			_, _ = a.m.SetRemainingTime(players[0][0], 1)
		}
	}
	if attack < 0 {
		pos, _, _ := cart.Pose()
		t.Logf("cart %08X at %v, distance %.2f", cart.Entity(), pos, cart.Distance())
		for _, ps := range players {
			for _, p := range ps {
				t.Logf("%s team %d body %v %08X at %v", p.name, p.team, p.hasBody, p.body, p.mover.Position)
			}
		}
		for _, inst := range cart.Roots {
			for _, v := range inst.Vars() {
				if arr, ok := v.Value().(expr.Array); ok {
					t.Logf("var %d/%X = %v", v.Instance, v.ID, arr)
				}
			}
		}
		t.Fatalf("the cart never listed one attacker and one defender (attackers %d, defenders %d)", cartList(cart, cartAttackers), cartList(cart, cartDefenders))
	}
	def := 1 - attack
	set := func(att, d int) { on = [2]int{}; on[attack], on[def] = att, d }
	// the attack: shorten the setup until one pusher moves the cart
	set(1, 0)
	for i := 0; i < 60*250 && cart.Distance() == 0; i++ {
		a.skipIdle(players[0][0], 1, 2)
		tick(1)
	}
	if cart.Distance() == 0 {
		t.Fatalf("one pusher never moved the cart")
	}
	return &cartRun{a: a, players: players, cart: cart, attack: attack, def: def, set: set, tick: tick}
}

func TestTheCartMovesAsItsGraphSaysForItsPushersContestAndRollBack(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, nil)
	a, players, cart, set, tick := c.a, c.players, c.cart, c.set, c.tick
	speed := func(seconds float64) float64 {
		from := cart.Distance()
		n := int(seconds * 62.5)
		tick(n)
		return float64(cart.Distance()-from) / (float64(n) * 0.016)
	}
	// n4's speed is 0x1E63 * min(2, 1.5 + 0.25 * (n - 1)) * ((1 - 0x237B) + 2 * 0x237B * STUConfigVarGetAutoBalanceScalar) * 0x25C7. 0x1E63's schema
	// default is 1, but Gibraltar's map data gives the cart's 1225 the variable 1.1 (the placeable's variables over its
	// definition: mapobjs table); 0x237B = 0.1 (n114's SetVar), the slope reading 0.5 makes that factor 1, and the ruleset's
	// 0x25C7 is 1 (0x2530 * 0x2872, both default 1). The roll-back n8 is -0.3 * 0x25C7 with no 0x1E63: exactly -0.3.
	scale := 0.0
	for _, g := range cart.Object.Graphs {
		if g.Index == 0x1225 {
			scale, _ = g.Vars[0x1E63].(float64)
		}
	}
	if math.Abs(scale-1.1) > 1e-6 {
		t.Fatalf("Gibraltar's cart 1225 runs with 0x1E63 = %v, its map data says 1.1", scale)
	}
	for _, inst := range cart.Roots {
		for _, v := range inst.Vars() {
			if v.ID == 0x25C7 && v.Instance != 0 && math.Abs(expr.Float(v.Value())-1) > 1e-6 {
				t.Errorf("the ruleset's payload scale 0x25C7 is %v, want 1 (0x2530 * 0x2872, defaults 1)", v.Value())
			}
		}
	}
	for n, want := range []float64{1.5, 1.75, 2.0} {
		set(n+1, 0)
		tick(31)
		got := speed(2)
		t.Logf("%d pushers: %.3f units/s (attackers listed %d)", n+1, got, cartList(cart, cartAttackers))
		if math.Abs(got-want*scale) > 0.05 {
			t.Errorf("%d pushers: the cart moves %.3f units/s, the graph's n4 says %.2f", n+1, got, want*scale)
		}
	}
	set(3, 1)
	tick(31)
	if got := speed(2); math.Abs(got) > 0.01 {
		t.Errorf("contested: the cart moves %.3f units/s, want 0 (the contest lock 0xBD9)", got)
	}
	set(1, 0)
	if got := speed(0.7); math.Abs(got) > 0.01 {
		t.Errorf("0.7 s after the defender left: the cart moves %.3f units/s, want 0 (Wait n60, 0xBD8 = 1 s)", got)
	}
	tick(31)
	if got := speed(1); math.Abs(got-1.5*scale) > 0.05 {
		t.Errorf("after the contest's second: the cart moves %.3f units/s, want 1.5", got)
	}
	set(0, 0)
	if got := speed(9.5); math.Abs(got) > 0.01 {
		t.Errorf("9.5 s with no attacker: the cart moves %.3f units/s, want 0 (Wait n10, 0x908 = 10 s)", got)
	}
	tick(62)
	if got := speed(3); math.Abs(got+0.3) > 0.02 {
		t.Errorf("after the hold: the cart moves %.3f units/s, want -0.3 (n8)", got)
	}
	// the first checkpoint: the cart reaching the first phase end advances the mode's phase (0xF4A n121 advances 0x2934) and the
	// clock gains the next phase end's time (n151/n152 read 0x2937, the Stack n119 of 0x3058[0x2934]; payload.md 19.4)
	first := float32(math.MaxFloat32)
	rw, _ := cart.Comp.World.(runtime.RouteWorld)
	if rw == nil {
		t.Fatalf("the cart's world is no route world")
	}
	for _, end := range rw.PhaseEnds() {
		if end > 0 && end < first {
			first = end
		}
	}
	if first == math.MaxFloat32 {
		t.Fatalf("the cart has no phase end")
	}
	if _, err := a.m.SetRemainingTime(players[0][0], 200); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	set(3, 0)
	last, _ := a.m.modePlay.mode.Seconds()
	added := 0.0
	for i := 0; i < 62*120 && added == 0; i++ {
		tick(1)
		now, ok := a.m.modePlay.mode.Seconds()
		if ok && now > last+1 {
			added = now - last
			t.Logf("checkpoint at %.2f (first phase end %.2f): the clock %.1f -> %.1f (+%.1f)", cart.Distance(), first, last, now, added)
		}
		last = now
	}
	if added == 0 {
		t.Errorf("the cart reached %.2f (first phase end %.2f) and the clock gained no time", cart.Distance(), first)
	} else if cart.Distance() < first-0.5 {
		t.Errorf("the clock gained %.1f s at %.2f, before the first phase end %.2f", added, cart.Distance(), first)
	}
}

// recLog is a bench log that keeps every line (the parent-rule check stays on).
type recLog struct {
	parentRuleLog
	mu    *sync.Mutex
	lines *[]string
}

func (l recLog) Infof(format string, args ...any) {
	l.mu.Lock()
	*l.lines = append(*l.lines, fmt.Sprintf(format, args...))
	l.mu.Unlock()
}

func (l recLog) Warnf(format string, args ...any) {
	l.Infof(format, args...)
	l.parentRuleLog.Warnf(format, args...)
}

// King's Row (Hybrid): after the point the cart moves only with attackers in its 7 m sphere (graph 0x1225 n4), holds with none
// (Wait n10). The mode graph runs no "too many events" loop: graph 0x11A6's Wait n3 waits its snapshot interval (runtime.SnapshotIntervalClass).
func TestKingsRowCartAfterThePointMovesOnlyWithPushers(t *testing.T) {
	t.Parallel()
	var (
		mu    sync.Mutex
		lines []string
	)
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "Hybrid", false, []int{3, 3})
	if !ok {
		t.Skip("no King's Row Hybrid in the map list")
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Log = recLog{parentRuleLog{t}, &mu, &lines} })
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
		t.Fatalf("King's Row never reached its attack (stage %d)", modeStage(a))
	}
	attacking := expr.Int(modeVar(r, modeAttacking))
	_, _ = a.m.SetRemainingTime(players[0], 600)
	stand := func(at [3]float64, attackers int) {
		n := 0
		for k, p := range players {
			if !p.hasBody {
				continue
			}
			pos := expr.Vec3{X: at[0] + 0.6*float64(k/2-1), Y: at[1] + 1, Z: at[2]}
			if p.team != attacking || n >= attackers {
				pos.Y += 30
			}
			if p.team == attacking {
				n++
			}
			a.m.teleportOther(p.body, pos)
		}
	}
	last, _ := r.Seconds()
	taken := false
	for i := 0; i < 62*240 && !taken; i++ {
		point, _ := modeVar(r, modePhaseEnd).(expr.Entity)
		var at [3]float64
		for _, o := range a.m.objects.Runners {
			if o.Entity() == point.ID {
				at, _, _ = o.Pose()
			}
		}
		stand(at, 3)
		a.step()
		now, _ := r.Seconds()
		taken = now > last+1
		last = now
	}
	if !taken {
		t.Fatal("the attackers never took King's Row's point")
	}
	var cart *mapobjs.Runner
	for _, o := range a.m.objects.Runners {
		for _, g := range o.Graphs {
			if g.Index == 0x1225 && o.Routed() && !o.Gone {
				cart = o
			}
		}
	}
	if cart == nil {
		t.Fatal("no routed cart after the point")
	}
	// nobody near for 8 s: the cart holds (Wait n10 is 10 s before the roll-back)
	from := cart.Distance()
	for i := 0; i < 8*62; i++ {
		pos, _, _ := cart.Pose()
		stand(pos, 0)
		a.step()
	}
	t.Logf("no pushers 8 s: cart %.2f -> %.2f, attackers listed %d, defenders %d", from, cart.Distance(), cartList(cart, cartAttackers), cartList(cart, cartDefenders))
	if d := cart.Distance() - from; d > 0.05 {
		t.Errorf("with no attacker in its sphere the cart moved %.2f units in 8 s (want 0: n4 needs a listed attacker)", d)
	}
	// one pusher for 4 s: it moves
	from = cart.Distance()
	for i := 0; i < 4*62; i++ {
		pos, _, _ := cart.Pose()
		stand(pos, 1)
		a.step()
	}
	t.Logf("one pusher 4 s: cart %.2f -> %.2f, attackers listed %d", from, cart.Distance(), cartList(cart, cartAttackers))
	if cart.Distance()-from < 1 {
		t.Errorf("one attacker on the cart for 4 s moved it %.2f units, want ~6 (1.5 units/s)", cart.Distance()-from)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, l := range lines {
		// graph 0x11A6's Wait n3 times out after 0x300E ? 0 : STUConfigVarGetGameInfoSnapshotInterval; read as 0, the loop n3 -> n13 ->
		// Switch n5 -> record n1/n7/n10/n11 -> n6 -> n3 ran in one tick until the drain stopped the instance (runtime.SnapshotIntervalClass).
		if strings.Contains(l, "too many events") {
			t.Errorf("event loop: %s", l)
		}
	}
	records := 0
	for _, l := range lines {
		if strings.Contains(l, "match's record") {
			records++
		}
	}
	t.Logf("match records logged: %d", records)
}
