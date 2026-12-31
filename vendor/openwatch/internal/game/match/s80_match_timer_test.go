// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/expr"
)

// s80 (community list, public server 4384e936): "timer hitting 0.0 without ending the match or triggering overtime", "timer jumping
// to 0.0 when there is 10 seconds left", "duplicating game state messages (scoreboard, timer/game state)". The match clock is the
// mode entity's owner variable 0x517 (modescript.TimerVar), run down by a ChaseVar toward the constant 0 at the default rate (F4A
// n15/n50/n141, EC2 n16/n52/n114: no rate, no duration), and the HUD's copy is the Stack 0x2F50 of it (EC2 n289/n290).

// timerWatch follows the clock on the server and on one client tick by tick: the client's 0x517 must follow the server's (no jump
// to 0 while time is left), and once the server's reaches 0 the stage must leave the round or overtime must hold.
type timerWatch struct {
	t      *testing.T
	a      *bench
	view   *clientview.Client
	seen   map[*Player]int
	ps     []*Player
	last   float64 // the client's last clock
	settle int     // frames not judged after a clock set (the client takes the set a frame later)
	ticks  int
	jumps  int
	lagMax float64
}

func newTimerWatch(t *testing.T, a *bench, p *Player, ps []*Player) *timerWatch {
	return &timerWatch{t: t, a: a, view: viewOf(t, a, p), seen: map[*Player]int{}, ps: ps, last: -1}
}

// check reads one frame: the server's clock against the client's, after the step.
func (w *timerWatch) check() {
	ackMode(w.a, w.seen, w.ps...)
	server, ok := w.a.m.modePlay.mode.Seconds()
	got := w.view.Var(GameModeEntity, 0, modescript.TimerVar)
	if !ok || got == nil {
		return
	}
	client := expr.ToFloat(got, -1)
	if w.settle > 0 {
		w.settle--
		w.last = client
		return
	}
	w.ticks++
	if d := math.Abs(client - server); d > w.lagMax {
		w.lagMax = d
	}
	if client <= 0.05 && server > 1 && w.jumps < 5 {
		w.jumps++
		w.t.Errorf("the client's clock reads %.2f with %.2f s left on the server (stage %d)", client, server, modeStage(w.a))
	}
	if w.last >= 0 && w.last-client > 0.5 && server > 0.5 && w.jumps < 5 {
		w.jumps++
		w.t.Errorf("the client's clock jumped %.2f -> %.2f (server %.2f)", w.last, client, server)
	}
	w.last = client
}

func (w *timerWatch) done(name string) {
	w.t.Logf("%s: %d frames compared, the client's clock at most %.3f s off the server's", name, w.ticks, w.lagMax)
	if w.ticks == 0 {
		w.t.Errorf("%s: the client never had the clock 0x517", name)
	}
	if w.lagMax > 0.25 {
		w.t.Errorf("%s: the client's clock was %.3f s off the server's", name, w.lagMax)
	}
}

// The escort's clock to 0:00 with the client watching: (a) nobody on the cart ends the round (n214 after the fuse), (b) an attacker
// on the cart and (c) the cart contested hold overtime 0xD40 (n407 -> n419 / n406) and the round goes on; the client's 0x517 and
// overtime follow the server's.
func TestS80EscortClockToZeroOnTheClient(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		att, def int
		overtime bool
	}{
		{"uncontested", 0, 0, false},
		{"attacker on the cart", 1, 0, true},
		{"contested", 1, 1, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			run := newCartRun(t, func(d *Deps) { d.Settings.NoViewerFrames = false })
			a, r := run.a, run.a.m.modePlay.mode
			all := append(append([]*Player{}, run.players[0]...), run.players[1]...)
			w := newTimerWatch(t, a, run.players[0][0], all)
			run.set(c.att, c.def)
			run.tick(62)
			if _, err := a.m.SetRemainingTime(run.players[0][0], 15); err != nil {
				t.Fatalf("set the clock: %v", err)
			}
			w.settle = 3
			zeroAt, endAt, overtimeAt := -1, -1, -1
			for i := 0; i < 62*30 && modeStage(a) == 3; i++ {
				run.tick(1)
				w.check()
				if s, _ := r.Seconds(); s <= 0 && zeroAt < 0 {
					zeroAt = i
				}
				if overtimeAt < 0 && expr.Truthy(modeVar(r, modeOvertime)) {
					overtimeAt = i
					if got := w.view.Var(GameModeEntity, 0, modeOvertime); !expr.Truthy(got) {
						run.tick(2)
						if got = w.view.Var(GameModeEntity, 0, modeOvertime); !expr.Truthy(got) {
							t.Errorf("overtime holds on the server, the client's 0xD40 is %v", got)
						}
					}
				}
				if c.overtime && overtimeAt >= 0 && i-overtimeAt > 62*8 {
					break
				}
			}
			if modeStage(a) != 3 {
				endAt = 1
			}
			t.Logf("%s: 0:00 at frame %d, overtime at %d, stage %d, winner %v", c.name, zeroAt, overtimeAt, modeStage(a), modeVar(r, modeWinner))
			w.done(c.name)
			switch {
			case zeroAt < 0:
				t.Fatalf("the clock never reached 0 (%v)", modeVar(r, modescript.TimerVar))
			case c.overtime && overtimeAt < 0:
				t.Errorf("0:00 with the cart in play and no overtime")
			case c.overtime && endAt > 0:
				t.Errorf("the round ended in overtime with the cart in play")
			case !c.overtime && endAt < 0:
				t.Errorf("0:00 with nobody on the cart and the round goes on (overtime %v)", modeVar(r, modeOvertime))
			}
		})
	}
}

// Deathmatch's clock (0x517 = 0x2C23 x 60, DM n42) at 0 ends the match (n73: 0x3B = 4, unless 0x48A8), and the client's clock
// follows the server's to 0.
func TestS80DeathmatchClockToZeroOnTheClient(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapTempleOfAnubis, deathmatchMode, "", true, []int{3})
	if !ok {
		t.Skip("no data for the map")
	}
	a := newBenchWith(t, game, nil)
	var ps []*Player
	for i := 0; i < 3; i++ {
		ps = append(ps, a.join(uint64(i+1), string(rune('A'+i)), 0))
	}
	w := newTimerWatch(t, a, ps[0], ps)
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	for i := 0; i < 90*62 && modeStage(a) < stageRound; i++ {
		a.step()
		ackMode(a, w.seen, ps...)
		if i%62 == 0 && modeStage(a) < stageRound {
			_, _ = a.m.SetRemainingTime(ps[0], 1)
		}
	}
	a.run(1)
	if modeStage(a) != stageRound {
		t.Fatalf("stage %d, want the match", modeStage(a))
	}
	if _, err := a.m.SetRemainingTime(ps[0], 15); err != nil {
		t.Fatalf("set the clock: %v", err)
	}
	w.last, w.settle = -1, 3
	n := 0
	for ; n < 62*25 && modeStage(a) == stageRound; n++ {
		a.step()
		w.check()
	}
	t.Logf("deathmatch: the match left stage 3 %.2f s after the clock was set to 15 s (stage %d)", float64(n)/62, modeStage(a))
	w.done("deathmatch")
	if modeStage(a) == stageRound {
		t.Errorf("25 s after 0:15 the deathmatch is still in its match stage (clock %v)", modeVar(a.m.modePlay.mode, modescript.TimerVar))
	}
}

// serverGraphCounts and clientGraphCounts count whole graph instances that the server sends.
func serverGraphCounts(a *bench) map[int]int {
	out := map[int]int{}
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		if inst.Unsent() || inst.IndexProxy != nil {
			continue
		}
		out[inst.Graph.Index]++
	}
	return out
}

func clientGraphCounts(v *clientview.Client, entity uint32) map[int]int {
	out := map[int]int{}
	if e := v.Entity(entity); e != nil && e.Body != nil {
		for id, g := range e.Body.Instances {
			if e.Body.Records[id].IndexProxy == nil {
				out[g]++
			}
		}
	}
	return out
}

// A player joining a running Deathmatch: the mode's player list 0x2C2A (0x104B's 0x873, deathmatch.md 3) holds every player once,
// the scores stay (the earlier kill is the killer's 1, the joiner starts at 0), the mode entity's graphs run once each on the
// server once each, plus one instance a player of the per-player graphs (0x104B, 0xF75): a join adds one, never two, and every
// client (the joiner's and the others') holds the server's instances, no more.
func TestS80ADeathmatchJoinerDuplicatesNothing(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	old := viewOf(t, a, ps[0])
	a.m.combat.Kill(ps[1], ps[0])
	a.run(2)
	before := serverGraphCounts(a)
	j := a.join(9, "J", 0)
	jv := viewOf(t, a, j)
	a.spawn(j)
	a.pick(j, strikeHero)
	a.run(4)
	all := append(ps, j)
	seen := map[*Player]int{}
	ackMode(a, seen, all...)
	a.run(1)
	if s := modeStage(a); s != stageRound {
		t.Fatalf("stage %d after the join, want the match (%d)", s, stageRound)
	}
	list, _ := modeVar(a.m.modePlay.mode, 0x2C2A).(expr.Array)
	ids := map[uint32]int{}
	for _, v := range list {
		ids[expr.ToEntity(v)]++
	}
	t.Logf("player list 0x2C2A: %v", list)
	for id, n := range ids {
		if n > 1 {
			t.Errorf("the player list 0x2C2A holds %08X %d times", id, n)
		}
	}
	if len(ids) != 3 {
		t.Errorf("the player list 0x2C2A holds %d players, want 3", len(ids))
	}
	if got := []int{dmScore(ps[0]), dmScore(ps[1]), dmScore(j)}; got[0] != 1 || got[1] != 0 || got[2] != 0 {
		t.Errorf("scores after the join %v, want [1 0 0]", got)
	}
	// the per-player graphs (0xF74's 0x104B, 0xF75) gain one instance a join; nothing gains two
	after := serverGraphCounts(a)
	t.Logf("the server's mode entity: graphs %v (before the join %v)", after, before)
	for g, n := range after {
		if n > before[g]+1 {
			t.Errorf("the mode entity runs graph %X %d times after the join (%d before)", g, n, before[g])
		}
	}
	for name, v := range map[string]*clientview.Client{"an earlier player": old, "the joiner": jv} {
		got := clientGraphCounts(v, GameModeEntity)
		t.Logf("%s's mode entity: graphs %v", name, got)
		if len(got) == 0 {
			t.Errorf("%s's client has no mode entity graphs", name)
		}
		for g, n := range got {
			if n != after[g] {
				t.Errorf("%s's client holds graph %X %d times on the mode entity, the server %d", name, g, n, after[g])
			}
		}
	}
}
