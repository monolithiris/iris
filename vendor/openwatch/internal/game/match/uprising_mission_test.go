// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/expr"
)

// uprisingWalker is a player of the whole-mission test as its hand plays him: the way to his goal, where he last made progress.
type uprisingWalker struct {
	p          *Player
	way        [][3]float64
	wayTo      [3]float64
	progressAt float64
	progressOn [3]float64
	dead       bool
	// detourUntil is when the detour of a stuck walker ends, detourYaw the way he turned, detours how many he made.
	detourUntil float64
	detourYaw   int
	detours     int
}

// The whole-mission test's rules (INFERRED, the hand of a player, not the game's).
const (
	walkReach     = 1.5   // metres from a way point before the next
	goalSpread    = 2.5   // metres between the players at their goal
	goalNear      = 3.0   // metres from the goal at which a player stands
	walkStuck     = 10.0  // seconds of walking without a metre of progress before a player takes a detour (counted, open)
	detourFor     = 0.75  // seconds a stuck player turns aside and jumps (as e2e/mechanisms_test.go's unstick)
	fireReach     = 35.0  // metres a player shoots a unit at
	unitLongest   = 120.0 // seconds a unit may live before the test takes it (counted, open)
	uprisingLimit = 2400.0
	payloadLeast  = 0.25 // the least share of its health the payload may fall to
)

// Guards (the brief: a whole-mission test driven by ordinary player commands): four players of the story, on King's Row's own
// collision, from the hero select to the end screen. Each tick each sends a command: he turns to the nearest unit he can see
// within fireReach and fires, and walks (forward at full stick, turned along his way over the map's navigation) to the place the
// mission's director asks for (the terminal, the deployment's zone, the payload, the yard's OR14s). The players' health is kept
// up (as Retribution's whole-mission test does). The mission must end in the players' win. What the hand cannot do is counted
// and logged as open: a player stuck for walkStuck seconds (he takes a detour by commands: a turn aside and a jump, no teleport),
// a unit taken after unitLongest seconds.
func TestAnUprisingWholeMissionPlays(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision and plays the whole mission")
	}
	inlineOffTick, inlineOffTickRun = true, func(work func()) { work() }
	defer func() { inlineOffTick, inlineOffTickRun = false, func(work func()) { work() } }()
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 4, true)
	a.uprisingToPlay(players)
	walkers := make([]*uprisingWalker, len(players))
	for i, p := range players {
		walkers[i] = &uprisingWalker{p: p, progressAt: a.now, progressOn: p.feet()}
	}
	gone := map[uint32]bool{} // the units that died, by the players' fire or taken by the test
	stuck, taken, killedByFire := 0, 0, 0
	steps := map[int]float64{}
	grid := a.m.navigation()
	if grid == nil {
		t.Log("open: no navigation for the map: the hands walk straight lines")
	}
	lowest, sawPayload := 1.0, false // the payload's least share of its health
	for start := a.now; !a.m.over() && a.m.mode != nil; {
		if payload := a.uprisingPayload(); payload != nil {
			if pools, known := a.m.scriptPools(payload.Entity()); known && pools.Most[0] > 0 {
				lowest, sawPayload = min(lowest, pools.Now[0]/pools.Most[0]), true
			}
		}
		if a.now-start > uprisingLimit {
			t.Fatalf("the mission did not end in %.0f s: director at %d", uprisingLimit, a.uprisingStep())
		}
		step := a.uprisingStep()
		if step == uprisingFinal && int(a.now*1000)%15000 < 16 {
			a.logYard(t, players)
		}
		if _, seen := steps[step]; !seen {
			steps[step] = a.now - start
			t.Logf("%.0f s: director at %d, %d units made", a.now-start, step, len(a.unitsSeen))
		}
		goal, hasGoal := a.uprisingGoal()
		for i, w := range walkers {
			if dead := a.m.combat.IsDead(w.p); dead != w.dead {
				w.dead = dead
				t.Logf("%.1f s: %s dead %v at %.1f", a.now-start, w.p.name, dead, w.p.feet())
			}
			if !a.m.combat.IsDead(w.p) {
				a.combatHeal(w.p)
			}
			c := commands.Command{Frame: commandsOf(w.p) + 1, Subframe: commands.NoSubframe, Yaw: w.p.mover.Yaw, Pitch: w.p.mover.Pitch}
			detouring := a.now < w.detourUntil
			if detouring {
				c.Yaw, c.Forward, c.Buttons = w.detourYaw, 127, commands.Jump
			} else if down := a.downedTeammate(w.p); down != nil {
				// a teammate is down: the hand goes to him, and the downed graph 0x125E revives him while it stands by (0x125B)
				a.walkTo(w, grid, down.feet(), &c)
			} else if hasGoal {
				angle := float64(i) * 2 * math.Pi / float64(len(walkers))
				mine := [3]float64{goal[0] + goalSpread*math.Sin(angle), goal[1], goal[2] + goalSpread*math.Cos(angle)}
				a.walkTo(w, grid, mine, &c)
			}
			if target := a.nearestUnitSeen(w.p); target != nil && !detouring {
				target := *target
				yaw, pitch := aimAt(eyeOf(w.p), target)
				c.Yaw, c.Pitch, c.Buttons = wrapYaw(int(yaw)), int(pitch), c.Buttons|commands.Fire
			}
			w.p.TakeCommands([]commands.Command{c})
			if moved := unitDist(w.p.feet(), w.progressOn); moved >= 1 || c.Forward == 0 || a.m.combat.IsDead(w.p) {
				// progress, or no walk asked of him (he stands at his place, or is down): the time to be stuck starts again
				w.progressAt, w.progressOn = a.now, w.p.feet()
			} else if a.now-w.progressAt > walkStuck {
				// stuck: the hand does what a player can, a quarter turn aside (each side in turn) and a jump for detourFor
				// seconds, then plans his way again from where he stands
				w.detourUntil, w.detourYaw = a.now+detourFor, wrapYaw(w.p.mover.Yaw+16384*(1-2*(w.detours%2)))
				w.detours++
				t.Logf("%.1f s: %s stuck at %.1f on his way to %.1f: a detour", a.now-start, w.p.name, w.p.feet(), w.wayTo)
				w.way, w.progressAt, w.progressOn = nil, a.now, w.p.feet()
				stuck++
			}
		}
		living := map[uint32]bool{}
		for _, u := range a.uprisingUnits() {
			living[u.ID] = true
		}
		a.run(0.016)
		for id := range living {
			if e := a.m.made.Get(id); e == nil || e.Died() {
				if !gone[id] {
					killedByFire++
					gone[id] = true
				}
			}
		}
		for _, u := range a.uprisingUnits() {
			if !gone[u.ID] && a.now-a.unitsSeen[u.ID] > unitLongest {
				a.takeUnit(u)
				gone[u.ID] = true
				taken++
			}
		}
	}
	t.Logf("the payload's health was never under %.0f %%", lowest*100)
	if !sawPayload {
		t.Error("no payload was ever seen")
	}
	if lowest < payloadLeast {
		t.Errorf("the units took the payload to %.0f %% of its health though the players shoot, want %.0f %% or more", lowest*100, payloadLeast*100.0)
	}
	t.Logf("director's stages reached at %v", fmt.Sprint(steps))
	t.Logf("units %d: killed by the players' fire %d, taken by the test %d; players stuck %d times", len(a.unitsSeen), killedByFire, taken, stuck)
	if taken > 0 || stuck > 0 {
		t.Logf("open: %d units outlived %.0f s and %d times a player was stuck", taken, unitLongest, stuck)
	}
	if team, named := a.m.wonBy(); !named || team != 0 || a.m.stage() != 3 {
		t.Fatalf("the mission ended with team %d (%v) at stage %d", team, named, a.m.stage())
	}
	if killedByFire == 0 {
		t.Error("the players' fire killed no unit")
	}
}

// walkTo turns the player along his way to the place and walks him there, until he stands within goalNear of it.
func (a *bench) walkTo(w *uprisingWalker, grid *nav.Grid, to [3]float64, c *commands.Command) {
	feet := w.p.feet()
	if flat(feet, to) <= goalNear {
		w.way = nil
		return
	}
	if w.way == nil || flat(w.wayTo, to) > goalNear {
		w.way, w.wayTo = nil, to
		if grid != nil {
			if way, ok := grid.Path([3]float32{float32(feet[0]), float32(feet[1]), float32(feet[2])}, [3]float32{float32(to[0]), float32(to[1]), float32(to[2])}, 0.5); ok {
				for _, p := range way {
					w.way = append(w.way, [3]float64{float64(p[0]), float64(p[1]), float64(p[2])})
				}
			}
		}
		if w.way == nil {
			w.way = [][3]float64{to}
		}
	}
	for len(w.way) > 1 && flat(feet, w.way[0]) <= walkReach {
		w.way = w.way[1:]
	}
	yaw, _ := aimAt(feet, w.way[0])
	c.Yaw, c.Forward = wrapYaw(int(yaw)), 127
}

// downedTeammate is the nearest teammate of the player who is down, while the player stands; nil for none.
func (a *bench) downedTeammate(p *Player) *Player {
	if a.m.combat.IsDead(p) {
		return nil
	}
	var best *Player
	far := math.Inf(1)
	for _, o := range a.m.players {
		if o != p && o.bot == nil && !o.gone && o.team == p.team && o.hasBody && a.m.combat.IsDead(o) {
			if d := flat(o.feet(), p.feet()); d < far {
				best, far = o, d
			}
		}
	}
	return best
}

// nearestUnitSeen is the chest of the nearest living unit within fireReach whose chest the player's eye has a clear line to;
// nil for none.
func (a *bench) nearestUnitSeen(p *Player) *[3]float64 {
	var best *[3]float64
	far := fireReach
	eye := eyeOf(p)
	for _, u := range a.uprisingUnits() {
		chest := [3]float64{u.Position.X, u.Position.Y + a.m.bodyMiddle(u.ID), u.Position.Z}
		if d := unitDist(eye, chest); d < far && a.m.lineClear(eye, chest, collision.Shots) {
			best, far = &chest, d
		}
	}
	return best
}

// logYard logs the final yard: its counts and timer, its OR14s' health and where the players stand.
func (a *bench) logYard(t *testing.T, players []*Player) {
	inst := a.m.mode.Comp.Running(0xE05)
	if inst == nil {
		return
	}
	vals := map[int]any{}
	for _, id := range []int{9961, 9987, 1303} {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			vals[id] = v.Value()
		}
	}
	var or14s []string
	orisa, _ := a.m.spawnable().Get(guidname.HeroOrisa)
	units := a.uprisingUnits()
	for _, u := range units {
		if u.Definition == orisa.Body {
			pools := u.PoolsNow()
			or14s = append(or14s, fmt.Sprintf("%.0f at %.0f m", pools[0], flat([3]float64{u.Position.X, u.Position.Y, u.Position.Z}, players[0].feet())))
		}
	}
	t.Logf("yard: %v, OR14s %v, units alive %d", vals, or14s, len(units))
}
