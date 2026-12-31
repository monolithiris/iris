// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

// kingsRowAfterThePoint is a King's Row Hybrid bench whose attackers have taken the point: the cart (graph 0x1225) is routed.
// stand(at, n) puts n attackers at a place and every other player 30 m above it.
func kingsRowAfterThePoint(t *testing.T) (*bench, *mapobjs.Runner, func(at [3]float64, attackers int)) {
	t.Helper()
	return kingsRowWith(t, chargeHero, nil)
}

// kingsRowWith is kingsRowAfterThePoint with the first pair of players on a hero, and the bench tuned.
func kingsRowWith(t *testing.T, hero uint64, tune func(*Deps)) (*bench, *mapobjs.Runner, func(at [3]float64, attackers int)) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "Hybrid", false, []int{3, 3})
	if !ok {
		t.Skip("no King's Row Hybrid in the map list")
	}
	a := newBenchWith(t, game, serverOnly(tune))
	var players []*Player
	for i := 0; i < 6; i++ {
		players = append(players, a.join(uint64(i+1), string(rune('a'+i)), i%2))
	}
	for _, p := range players {
		a.spawn(p)
	}
	heroes := []uint64{hero, strikeHero, guidname.HeroTracer}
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
	_, _ = a.m.SetRemainingTime(players[0], 3000)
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
	for _, o := range a.m.objects.Runners {
		for _, g := range o.Graphs {
			if g.Index == 0x1225 && o.Routed() && !o.Gone {
				return a, o, stand
			}
		}
	}
	t.Fatal("no routed cart after the point")
	return nil, nil, nil
}

// The roll-back's floor (user-approved retail behaviour 2026-11-12, runtime.RouteEventFloor): left alone past King's Row's
// checkpoint (the phase 1 end and event waypoint at 114.70, which holds the cart 6 s: its 0x3BB), the cart rolls back
// (Wait n10, then n8 at -0.3 a second) and stops at the checkpoint. Before, the only floor was the round's start (0), and it
// rolled on to 107 and below in the 30 s.
func TestKingsRowCartNeverRollsBackPastItsCheckpoint(t *testing.T) {
	t.Parallel()
	a, cart, stand := kingsRowAfterThePoint(t)
	const checkpoint = 114.69
	push := func(to float32) {
		for i := 0; i < 62*60 && cart.Distance() < to; i++ {
			pos, _, _ := cart.Pose()
			stand(pos, 3)
			a.step()
		}
	}
	push(9) // past the first event waypoint (8.1) as a walk, so the graph's count of passed waypoints (0x3B9) is the live one
	cart.JumpRoute(111)
	pushTo := float32(118)
	push(pushTo)
	if cart.Distance() < pushTo {
		t.Fatalf("three pushers never got the cart from 111 to %.0f (at %.2f)", pushTo, cart.Distance())
	}
	low := cart.Distance()
	for i := 0; i < 62*40; i++ { // 10 s hold, then 30 s of roll-back at 0.3 a second: 9 units
		pos, _, _ := cart.Pose()
		stand(pos, 0)
		a.step()
		low = min(low, cart.Distance())
	}
	t.Logf("pushed to %.2f, left alone 40 s: at %.2f, lowest %.2f", pushTo, cart.Distance(), low)
	if low < checkpoint {
		t.Errorf("the cart rolled back to %.2f, past its checkpoint at 114.70", low)
	}
	if cart.Distance() > pushTo-1 {
		t.Errorf("the cart did not roll back at all (at %.2f)", cart.Distance())
	}
}

// Issue #436: Baptiste's Amplification Matrix (graph 0x1902) aimed onto the payload spent the charge and stood 40 m off, its point turned
// by the cart twice (nodes placementAim.handOver).
func TestAMatrixAimedOntoThePayloadStandsOnIt(t *testing.T) {
	t.Parallel()
	library := gameModels(t)
	mode := uint64(guidname.ModeHybrid)
	library.WorldWhenReady(guidname.MapKingsRow, "King's Row", &mode)
	library.Wait()
	a, cart, stand := kingsRowWith(t, heroNamed(t, "Baptiste"), func(d *Deps) { d.Collision = library })
	var p *Player
	for _, q := range a.m.players {
		if q.hero.Name == "Baptiste" {
			p = q
			break
		}
	}
	for i := 0; i < 62*60 && cart.Distance() < 10; i++ { // out of the gate it waits behind
		at, _, _ := cart.Pose()
		stand(at, 3)
		a.step()
	}
	pos, _, _ := cart.Pose()
	stand(pos, 0)
	a.m.teleportOther(p.body, expr.Vec3{X: pos[0] - 5, Y: pos[1] + 2.5, Z: pos[2]})
	a.run(0.4)
	if _, err := a.m.FillUltimate(p, 1); err != nil {
		t.Fatal(err)
	}
	drive := func(seconds float64, buttons int) {
		for range int(seconds * 62.5) {
			at, _, _ := cart.Pose()
			eye := p.mover.Position
			dx, dy, dz := at[0]-eye[0], at[1]+1.4-eye[1]-eyeHeightOf(p.mover), at[2]-eye[2]
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Yaw: int(math.Atan2(dx, dz) * 65536 / (2 * math.Pi)),
				Pitch: int(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)), Buttons: buttons, Subframe: commands.NoSubframe}})
			a.step()
		}
	}
	drive(0.2, 0)
	drive(0.1, btnUltimate)
	drive(0.5, 0)
	drive(0.06, btnPrimary)
	drive(0.3, 0)
	at, _, _ := cart.Pose()
	for _, e := range a.m.made.Entities() {
		if e.Definition&0xFFFF != 0x2B50 {
			continue
		}
		off := math.Sqrt(sq(e.Position.X-at[0]) + sq(e.Position.Y-at[1]) + sq(e.Position.Z-at[2]))
		t.Logf("the matrix at %.1f, the cart at %.1f: %.1f m", e.Position, at, off)
		if off > 5 || e.Position.Y < at[1]+0.5 {
			t.Errorf("the matrix stands at %.1f, not on the cart at %.1f", e.Position, at)
		}
		return
	}
	t.Error("the confirm made no matrix")
}

// Issue #655: Winston's dome that lands on the payload rides it. It stayed where it landed while the payload drove on.
func TestWinstonsBubbleOnThePayloadRidesIt(t *testing.T) {
	t.Parallel()
	library := gameModels(t)
	mode := uint64(guidname.ModeHybrid)
	library.WorldWhenReady(guidname.MapKingsRow, "King's Row", &mode)
	library.Wait()
	a, cart, stand := kingsRowWith(t, guidname.HeroWinston, func(d *Deps) { d.Collision = library })
	for i := 0; i < 62*60 && cart.Distance() < 10; i++ { // out of the gate it waits behind
		at, _, _ := cart.Pose()
		stand(at, 3)
		a.step()
	}
	var w *Player
	for _, p := range a.m.players {
		if p.hero.Name == "Winston" && p.mover.Position[1] < 10 { // the one of the attackers on the cart
			w = p
		}
	}
	at, _, _ := cart.Pose()
	a.m.teleportOther(w.body, expr.Vec3{X: at[0], Y: at[1] + 3, Z: at[2]})
	press := func(buttons int) {
		w.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Subframe: commands.NoSubframe}})
		a.step()
	}
	press(zBtnE)
	press(zBtnE)
	for range 62 * 2 {
		press(0)
	}
	var dome *entities.Entity
	for _, e := range a.m.made.Entities() {
		if e.Definition == guidname.EntityBarrierProjector {
			dome = e
		}
	}
	if dome == nil {
		t.Fatal("Winston made no dome")
	}
	place := func() (off [3]float64, driven float64) {
		at, _, _ := cart.Pose()
		return [3]float64{dome.Position.X - at[0], dome.Position.Y - at[1], dome.Position.Z - at[2]}, float64(cart.Distance())
	}
	first, from := place()
	if first[1] < 0.5 {
		t.Fatalf("the dome landed %.2f from the cart, want on top of it", first)
	}
	for range 62 * 4 {
		press(0)
	}
	last, to := place()
	t.Logf("the cart drove %.1f m; the dome was %.2f from it, then %.2f", to-from, first, last)
	if to-from < 2 {
		t.Fatalf("the cart drove %.1f m, too little to show anything", to-from)
	}
	if moved := math.Sqrt(sq(last[0]-first[0]) + sq(last[1]-first[1]) + sq(last[2]-first[2])); moved > 1 {
		t.Errorf("the dome moved %.1f m against the cart, want it to ride", moved)
	}
}
