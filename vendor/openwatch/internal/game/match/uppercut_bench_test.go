// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"sort"
	"testing"

	"openwatch/internal/game/guidname"
)

// uppercutRun is one Rising Uppercut (graph 0xDD8) from gap metres before a standing enemy Practice Range bot: what the
// owner's graph ran (node positions that were active), the bot's stun graph 0xE7D (ticks it lived, the nodes it ran), the
// health the bot lost, the owner's pools after the hit and how far owner and bot rose.
type uppercutRun struct {
	ownerNodes, stunNodes map[int]bool
	stunFrom, stunTo      int
	lost                  float64
	ownerPoolsBefore      [3]float64
	ownerPools            [3]float64
	ownerUp, botUp        float64
	log                   []string
}

func uppercutOnce(t *testing.T, gap float64, ticks int) uppercutRun {
	t.Helper()
	const doomfist = guidname.HeroDoomfist
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = testDeps(t).Bots, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "Doom", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	drive := ackedDrive(s, p)
	s.a.pick(p, doomfist)
	drive(1, nil)
	bot := standingEnemyBot(t, s)
	subject, ok := s.a.m.combat.Resolve(bot.Entity)
	if !ok {
		t.Fatalf("combat knows no bot %08X", bot.Entity)
	}
	yaw := faceBotFrom(s, p, bot, gap, 1, 0)
	drive(0.3, &input{yaw: yaw})
	r := uppercutRun{ownerNodes: map[int]bool{}, stunNodes: map[int]bool{}, stunFrom: -1, stunTo: -1}
	pools := func() [3]float64 {
		v, _ := s.a.m.bodyPools(p.Entity())
		return [3]float64{v.Now[0], v.Now[1], v.Now[2]}
	}
	r.ownerPoolsBefore = pools()
	health := subject.Vitals.Total()
	y0, b0 := p.mover.Position[1], bot.Position[1]
	for i := 0; i < ticks; i++ {
		in := &input{yaw: yaw}
		if i >= 1 && i < 4 {
			in.buttons = btnShift
		}
		drive(0.016, in)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0xDD8 {
				for _, st := range inst.States() {
					if st.Active {
						r.ownerNodes[st.Node.Pos] = true
					}
				}
			}
		}
		if c := s.a.m.componentOf(bot.Entity); c != nil {
			for _, inst := range c.Instances() {
				if inst.Graph.Index != 0xE7D || inst.Stopped {
					continue
				}
				if r.stunFrom < 0 {
					r.stunFrom = i
				}
				r.stunTo = i
				for _, st := range inst.States() {
					if st.Active {
						r.stunNodes[st.Node.Pos] = true
					}
				}
			}
		}
		r.ownerUp = max(r.ownerUp, p.mover.Position[1]-y0)
		r.botUp = max(r.botUp, bot.Position[1]-b0)
		r.log = append(r.log, fmt.Sprintf("t%d owner %+.2f,%+.2f,%+.2f pools %v bot %+.2f,%+.2f,%+.2f lost %.1f", i, p.mover.Position[0], p.mover.Position[1]-y0, p.mover.Position[2], pools(), bot.Position[0], bot.Position[1]-b0, bot.Position[2], health-subject.Vitals.Total()))
	}
	r.lost = health - subject.Vitals.Total()
	r.ownerPools = pools()
	return r
}

func intKeys(m map[int]bool) []int {
	var out []int
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// TestRisingUppercutInteractions pins the Uppercut table (df4) on the bench, every number from graph 0xDD8/0xE7D data: the
// hit on the press tick takes 50 (n17 ModifyHealth); the target flies the push [0,14,7] (14 m/s up, 7 away: apex ~5.6 m);
// its stun graph 0xE7D (n22 PlayScript to the new items of #375, n55) runs the clamp n3 (slots 17/18/19, priority 99) and
// stops itself after its 0.6 s wait n12 (StopScript n4, own instance); the owner gets the passive's 30 shields, runs the
// contact n40, the track n16 and the physics explosion n52, and rises (n8: 40 up for the 0.2 s op) above 5 m.
func TestRisingUppercutInteractions(t *testing.T) {
	t.Parallel()
	r := uppercutOnce(t, 2, 60)
	if r.lost != 50 {
		t.Errorf("the bot lost %.1f; want 50 (0xDD8 n17)", r.lost)
	}
	if n := r.stunTo - r.stunFrom + 1; r.stunFrom < 0 || r.stunFrom > 3 || n < 36 || n > 39 {
		t.Errorf("stun graph 0xE7D lived ticks %d..%d; want from the hit for 0.6 s (n12) = 37-38 ticks", r.stunFrom, r.stunTo)
	}
	for _, n := range []int{3, 9, 12} {
		if !r.stunNodes[n] {
			t.Errorf("stun graph 0xE7D never ran n%d (ran %v)", n, intKeys(r.stunNodes))
		}
	}
	if got := r.ownerPools[2] - r.ownerPoolsBefore[2]; got < 29.5 || got > 30.5 {
		t.Errorf("owner shields %.1f -> %.1f; want +30 from the ability hit", r.ownerPoolsBefore[2], r.ownerPools[2])
	}
	for _, n := range []int{16, 17, 40, 52} {
		if !r.ownerNodes[n] {
			t.Errorf("0xDD8 never ran n%d (ran %v)", n, intKeys(r.ownerNodes))
		}
	}
	if r.botUp < 5 || r.ownerUp < 5 {
		t.Errorf("rose owner %.2f m, bot %.2f m; want both above 5 m", r.ownerUp, r.botUp)
	}
}
