// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/binary"
	"fmt"
	"hash"
	"hash/fnv"
	"math"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/nodes"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/testutil"
)

// The headless match simulator: Play vs AI matches on the maps' real collision and navigation, with no client, reporting how the fillers
// played. Opt-in, as each match takes minutes:
//
//	OW_SIM=hollywood,kings OW_SIM_LEVEL=3 OW_SIM_STRIDE=2 OW_SIM_SECONDS=240 go test -run TestSimVsAI -v ./internal/game/match
//
// OW_SIM_STRIDE is the ticks the match's clock moves per update: 2 is a server that takes about 30 ms a tick and skips every other one, as
// a live game under load does (server.runner.followingTick), which a bench's one tick at a time never showed.

// simMaps are the Vs AI maps by a short name.
var simMaps = map[string][2]uint64{
	"anubis":      {guidname.MapTempleOfAnubis, guidname.ModeAssault},
	"kings":       {guidname.MapKingsRow, guidname.ModeHybrid},
	"hanamura":    {guidname.MapHanamura, guidname.ModeAssault},
	"gibraltar":   {guidname.MapWatchpointGibraltar, guidname.ModeEscort},
	"numbani":     {guidname.MapNumbani, guidname.ModeHybrid},
	"volskaya":    {guidname.MapVolskayaIndustries, guidname.ModeAssault},
	"hollywood":   {guidname.MapHollywood, guidname.ModeHybrid},
	"dorado":      {guidname.MapDorado, guidname.ModeEscort},
	"nepal":       {guidname.MapNepal, guidname.ModeControl},
	"route66":     {guidname.MapRoute66, guidname.ModeEscort},
	"lijiang":     {guidname.MapLijiangTower, guidname.ModeControl},
	"ilios":       {guidname.MapIlios, guidname.ModeControl},
	"eichenwalde": {guidname.MapEichenwalde, guidname.ModeHybrid},
	"oasis":       {guidname.MapOasis, guidname.ModeControl},
	"junkertown":  {guidname.MapJunkertown, guidname.ModeEscort},
	"blizzard":    {guidname.MapBlizzardWorld, guidname.ModeHybrid},
	"busan":       {guidname.MapBusan, guidname.ModeControl},
	"rialto":      {guidname.MapRialto, guidname.ModeEscort},
	"havana":      {guidname.MapHavana, guidname.ModeEscort},
}

// simResult is how the fillers of one simulated match played, over the ticks the players had control.
type simResult struct {
	Name                     string
	BotTicks, Engaged, Blind int // alive; holding a target; seeing a foe (sampled) with none held
	Sampled                  int
	Idle, Stuck              int // no target, no metre in 2 s: far from the goal (Stuck), or anywhere (Idle)
	Fired, Hurt, Deaths      int
	Fell                     int
	MeanMS, P99MS            float64
	OverBudget, Updates      int
	WorstIdle                string
	TeamDeaths               [2]int
	Tactics                  map[string]int
	UltsSpent, Healed        int
	Piled                    int
	Progress                 float64
	// the positions: of the ticks a bot held no target and stood still, how many on the objective, at a corner, or seeing what it watches
	Held, DefHeld, HeldOnGoal int
	HeldCorner, HeldSees      int
	Walked, WalkedAllies      int // the bots walking with no target, and the team mates within 15 m of them
	Waves, WaveGathered       int
	GaveUp, NoWay             int
	Hops, HopsUp              int // jumps at a ledge a way goes up, and those that got the bot up
	// botsight.go, botevents.go, botpost.go: sight looks asked, rays cast, looks over the budget; events recorded, ultimates answered, turns to a
	// sound; grounds looked at and reused
	Asked, Rays, Spent           int
	Shots, Ults, Answered, Heard int
	GroundsMade, GroundsReused   int
}

func (r simResult) String() string {
	share := func(a, b int) float64 { return 100 * float64(a) / math.Max(1, float64(b)) }
	positions := fmt.Sprintf(" defOnGoal %3.0f%% corner %3.0f%% sees %3.0f%% allies %.1f waves %d/%d gaveUp %d noWay %d hops %d/%d", share(r.HeldOnGoal, r.DefHeld), share(r.HeldCorner, r.Held), share(r.HeldSees, r.Held), float64(r.WalkedAllies)/math.Max(1, float64(r.Walked)), r.WaveGathered, r.Waves, r.GaveUp, r.NoWay, r.HopsUp, r.Hops)
	return fmt.Sprintf("SIM %-34s%s engaged %3.0f%% blind %3.0f%% idle %3.0f%% stuck %3.0f%% fired %3.0f%% piled %3.0f%% progress %4.0f hurt %5d healed %4d ults %2d deaths %3d %v fell %d | update %.1f ms p99 %.1f over %d/%d | worst %s | tactics %v",
		r.Name, positions, share(r.Engaged, r.BotTicks), share(r.Blind, r.Sampled), share(r.Idle, r.BotTicks), share(r.Stuck, r.BotTicks), share(r.Fired, r.BotTicks), share(r.Piled, r.Sampled), r.Progress, r.Hurt, r.Healed, r.UltsSpent, r.Deaths, r.TeamDeaths, r.Fell, r.MeanMS, r.P99MS, r.OverBudget, r.Updates, r.WorstIdle, r.Tactics) +
		fmt.Sprintf(" | sight %d rays of %d looks, %d spent | events shots %d ults %d answered %d heard %d | grounds %d made %d reused", r.Rays, r.Asked, r.Spent, r.Shots, r.Ults, r.Answered, r.Heard, r.GroundsMade, r.GroundsReused)
}

// simLibrary is the collision library the simulator reads: the repository's built maps, built from the install when missing.
func simLibrary(t *testing.T, deps *Deps) *collision.Library {
	t.Helper()
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	path := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, path, deps.Graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	return library
}

// simMatch plays a match to control and then for the seconds of match time, updating every stride ticks.
func simMatch(t *testing.T, library *collision.Library, mapGUID, modeGUID uint64, level, stride, seconds int) simResult {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(mapGUID, modeGUID, "", false, []int{6, 6})
	if !ok {
		t.Fatalf("no map %X in mode %X", mapGUID, modeGUID)
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: level}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	mode := game.ModeGUID
	for i := 0; library.WorldWhenReady(mapGUID, game.Name, &mode) == nil; i++ {
		if i > 3000 {
			t.Fatalf("no collision for %s", game.Name)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if library.NavigationNow(mapGUID) == nil {
		t.Fatalf("no navigation for %s", game.Name)
	}
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library })
	p := a.join(1, "blue", 0)
	viewOf(t, a, p)
	seen := map[*Player]int{}
	pre := map[*Player][3]float64{}
	doorWas := map[int]string{}
	preLog := func(i int) {
		if os.Getenv("OW_SIM_PRE") != "" {
			for _, k := range a.m.doors {
				sd := &a.m.solids[k]
				alias, el, on := sd.runner.CollisionClip()
				pa, pe, pm, pon := nodes.PlayingClock(sd.runner.Comp)
				var states []string
				for _, inst := range sd.runner.Comp.Instances() {
					for _, st := range inst.States() {
						if st.Active {
							states = append(states, fmt.Sprintf("%X/n%d", inst.Graph.Index, st.Node.Pos))
						}
					}
					for _, v := range inst.Vars() {
						if slices.Contains([]int{699, 2104, 8868, 8869, 8870, 15857, 15858, 7039}, v.ID) {
							states = append(states, fmt.Sprintf("#%d=%v", v.ID, v.Value()))
						}
					}
				}
				st := fmt.Sprintf("shut %v coll %X on %v anim %X %v over %d ms [%s]", sd.shut(), alias, on, pa, pon, pm, strings.Join(states, " "))
				_ = pe
				if doorWas[k] != st {
					doorWas[k] = st
					t.Logf("DOOR50 %.2fs stage %d door %X %s (%.2f s) low %.1f high %.1f", float64(a.tick)*0.016, modeStage(a), sd.object.Entity(), st, el, sd.low, sd.high)
				}
			}
		}
		if os.Getenv("OW_SIM_PRE") != "" && i%62 == 0 { // PRE50: before control, each bot that left its first place by more than 2 m
			for team := range 2 {
				for _, b := range botsOf(a.m, team) {
					if !b.hasBody || b.mover == nil {
						continue
					}
					at, ok := pre[b]
					if !ok {
						pre[b] = b.mover.Position
						continue
					}
					if d := flat(b.mover.Position, at); d > 2 {
						t.Logf("PRE50 %.0fs stage %d %s t%d moved %.1f m from %.1f %.1f %.1f to %.1f %.1f %.1f", float64(a.tick)*0.016, modeStage(a), b.name, team, d, at[0], at[1], at[2], b.mover.Position[0], b.mover.Position[1], b.mover.Position[2])
					}
				}
			}
		}
	}
	for i := range 62 * simNumber("OW_SIM_LOAD", 2) { // OW_SIM_LOAD: seconds before the player's client has the map (live: about 7)
		a.step()
		preLog(i)
	}
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 62*200 && !a.m.controlReleased(); i++ {
		a.step()
		ackMode(a, seen, p)
		preLog(i)
	}
	if !a.m.controlReleased() {
		t.Fatalf("%s: no control in 200 s", game.Name)
	}
	res := simResult{Name: fmt.Sprintf("%s L%d stride %d", game.Name, level, stride)}
	if other := simNumber("OW_SIM_LEVEL0", 0); other > 0 { // head to head: the players' team at another level
		for _, b := range botsOf(a.m, 0) {
			b.bot.level = other
		}
		res.Name += fmt.Sprintf(" vs L%d", other)
	}
	for range simNumber("OW_SIM_PHASE", 0) { // where the skips fall against the tick numbers
		a.now += 0.016
		a.tick++
	}
	type track struct {
		at [3]float64
		//lint:ignore U1000 kept for work in progress on this branch; not called yet
		moved, last int
		hp          float64
		dead        bool
		idleFor     int
		ready       bool
		stuckFor    int
		// spawnAt and spawnTick are where and when the bot last came into the world (its first tick or its respawn); spawnChecked:
		// the 3 s check (SPAWNSTILL) ran
		spawnAt      [3]float64
		spawnTick    int
		spawnChecked bool
	}
	// walled counts the short level rays round a body that meet the map within 0.35 m (8 directions at 0.5 m and 1.2 m over the
	// feet): a body standing free meets few, one put inside a wall or a prop meets most (SPAWNWALL, at 5 or more of 16)
	walled := func(at [3]float64) int {
		w := a.m.collisionWorld()
		if w == nil {
			return -1
		}
		n := 0
		for _, h := range []float64{0.5, 1.2} {
			for k := range 8 {
				angle := float64(k) * math.Pi / 4
				if _, _, hit := w.RayHit([3]float64{at[0], at[1] + h, at[2]}, [3]float64{math.Sin(angle), 0, math.Cos(angle)}, 0.35, collision.Mover, nil); hit {
					n++
				}
			}
		}
		return n
	}
	spawned := func(b *Player, k *track) {
		k.spawnAt, k.spawnTick, k.spawnChecked = b.mover.Position, a.tick, false
		if n := walled(b.mover.Position); n >= 5 {
			t.Logf("SPAWNWALL %s t%d at %.2f %.2f %.2f: %d of 16 rays meet the map within 0.35 m", b.name, b.team, b.mover.Position[0], b.mover.Position[1], b.mover.Position[2], n)
		}
	}
	tracks := map[*Player]*track{}
	var times []float64
	worst := 0
	updates := seconds * 62 / stride
	fingerprint := newSimPrint(t)
	if fingerprint != nil {
		defer fingerprint.done(t)
	}
	for i := range updates {
		for range stride - 1 {
			a.now += 0.016
			a.tick++
		}
		began := time.Now()
		a.step()
		times = append(times, float64(time.Since(began).Microseconds())/1000)
		if fingerprint != nil {
			fingerprint.tick(a.m)
		}
		ackMode(a, seen, p)
		if !a.m.controlReleased() {
			continue
		}
		if i == 62*30/stride && os.Getenv("OW_SIM_DROP") != "" { // a filler put under the map, where a D.Va of Route 66 once walked all match
			for _, b := range botsOf(a.m, 0) {
				if b.hasBody && b.mover != nil && !a.m.combat.IsDead(b) {
					was, mi := b.mover.Position, a.m.mindOf(b)
					goal, _, _ := a.m.driveGoal(b)
					b.mover.Position = [3]float64{61.6, -151.7, 14.8}
					first := a.m.stranded(b, mi, goal)
					mi.strandedAt = a.m.tick - 400
					later := a.m.stranded(b, mi, goal)
					b.mover.Position = was
					back := a.m.stranded(b, mi, goal)
					t.Logf("DROP %s stranded at once %v, after %.0f s %v, back on the floor %v", b.name, first, strandMost, later, back)
					break
				}
			}
		}
		if every := simNumber("OW_SIM_WHERE", 0); every > 0 && i%(62*every/stride) == 0 { // OW_SIM_WHERE=<seconds between>
			for team := range 2 {
				for _, b := range botsOf(a.m, team) {
					if b.hasBody && b.mover != nil && b.bot.mind != nil {
						mi, d := b.bot.mind, b.bot.drive
						way, next := 0, 0
						if d != nil {
							way, next = len(d.way), d.next
						}
						goal, _, _ := a.m.driveGoal(b)
						target := uint32(0)
						if b.bot.brain != nil {
							target = b.bot.brain.target
						}
						t.Logf("WHERE %3.0fs t%d %-10s c%d plan %d at %6.1f %5.1f %6.1f post %6.1f %6.1f objective %6.1f %6.1f way %d#%d target %X dead %v hp %.2f", float64(i*stride)*0.016, team, b.name, classOf(b.hero.Name, b.hero.Role), mi.plan, b.mover.Position[0], b.mover.Position[1], b.mover.Position[2], mi.post[0], mi.post[2], goal[0], goal[2], way, next, target, a.m.combat.IsDead(b), a.m.healthOf(b))
					}
				}
			}
		}
		for team := range 2 {
			for _, b := range botsOf(a.m, team) {
				if !b.hasBody || b.mover == nil {
					continue
				}
				k := tracks[b]
				if k == nil {
					k = &track{at: b.mover.Position, moved: a.tick}
					tracks[b] = k
					spawned(b, k)
				}
				v := a.m.combat.Vitals(b.body)
				dead := v != nil && v.Dead()
				if dead != k.dead {
					k.dead = dead
					if dead {
						res.Deaths++
						res.TeamDeaths[team]++
						if b.worldKilledNow() { // a pit's bottom is a height of its own on each map
							res.Fell++
							t.Logf("FELL %s t%d plan %d at %.1f %.1f %.1f", b.name, b.team, b.bot.mind.plan, b.mover.Position[0], b.mover.Position[1], b.mover.Position[2])
						}
					} else {
						spawned(b, k)
					}
				}
				if !dead && !k.spawnChecked && a.tick-k.spawnTick >= 62*3 {
					k.spawnChecked = true
					if flat(b.mover.Position, k.spawnAt) < 1 {
						goal, _, _ := a.m.driveGoal(b)
						plan := -1
						if b.bot.mind != nil {
							plan = int(b.bot.mind.plan)
						}
						t.Logf("SPAWNSTILL %s t%d 3 s after spawning at %.2f %.2f %.2f still within 1 m (now %.2f %.2f %.2f), walled %d/16, plan %d goal %.1f %.1f %.1f cmd %d/%d", b.name, b.team,
							k.spawnAt[0], k.spawnAt[1], k.spawnAt[2], b.mover.Position[0], b.mover.Position[1], b.mover.Position[2], walled(b.mover.Position), plan, goal[0], goal[1], goal[2], b.lastCommand.Forward, b.lastCommand.Right)
					}
				}
				if dead {
					k.at, k.moved, k.hp = b.mover.Position, a.tick, 0
					continue
				}
				res.BotTicks++
				if script := b.bodyScript; script != nil && script.UltCost() > 0 {
					ready := ultCharge(script) >= script.UltCost()
					if k.ready && !ready {
						res.UltsSpent++
					}
					k.ready = ready
				}
				if v != nil {
					if hp := v.Total(); hp < k.hp {
						res.Hurt++
					} else if hp > k.hp && k.hp > 0 {
						res.Healed++
					}
					k.hp = v.Total()
				}
				if flat(b.mover.Position, k.at) > 1 {
					k.at, k.moved = b.mover.Position, a.tick
					k.idleFor = 0
					k.stuckFor = 0
				}
				target := uint32(0)
				if b.bot.brain != nil {
					target = b.bot.brain.target
				}
				if target != 0 {
					res.Engaged++
				}
				if b.lastCommand != nil && b.lastCommand.Buttons != 0 {
					res.Fired++
				}
				if i%8 == 0 {
					for _, e := range botsOf(a.m, team) {
						if e != b && e.hasBody && e.mover != nil && !a.m.combat.IsDead(e) && flat(b.mover.Position, e.mover.Position) < 1.5 {
							res.Piled++
							break
						}
					}
					res.Sampled++
					if target == 0 && b.bot.mind != nil {
						goal, _, _ := a.m.driveGoal(b)
						side := a.m.sideOf(team)
						if float64(a.tick-k.moved)*0.016 > 1 {
							res.Held++
							if side == sideDefend {
								res.DefHeld++
								if flat(b.mover.Position, goal) <= threatRing {
									res.HeldOnGoal++
								}
							}
							if b.bot.mind.hasSpot && b.bot.mind.spotCorner {
								res.HeldCorner++
							}
							eye := b.mover.Position
							eye[1] += spotEye
							watch := goal
							if s := a.m.senseOf(b.team); s.plan != nil && s.side == sideDefend {
								watch = s.plan.watch
							}
							if (floor{w: library.WorldWhenReady(mapGUID, game.Name, &mode)}).sightClear(eye, [3]float64{watch[0], watch[1] + spotEye, watch[2]}, a.m.deps.castCategory(a.m.deps.Names.SightFilter())) {
								res.HeldSees++
							}
						} else if side != sideDefend {
							res.Walked++
							for _, e := range botsOf(a.m, team) {
								if e != b && e.hasBody && e.mover != nil && !a.m.combat.IsDead(e) && flat(b.mover.Position, e.mover.Position) < 15 {
									res.WalkedAllies++
								}
							}
						}
					}
					if target == 0 && a.m.visibleFoe(b, 40) != 0 {
						res.Blind++
					}
				}
				if target == 0 && float64(a.tick-k.moved)*0.016 > 2 {
					res.Idle++
					k.idleFor += stride
					if k.idleFor > worst {
						worst = k.idleFor
						res.WorstIdle = fmt.Sprintf("%s t%d %.0fs at %.0f %.0f %.0f", b.name, b.team, float64(k.idleFor)*0.016, b.mover.Position[0], b.mover.Position[1], b.mover.Position[2])
						if k.idleFor%(62*10) < stride && os.Getenv("OW_SIM_TRACE") != "" {
							goal, arrive, ok := a.m.driveGoal(b)
							if mi := b.bot.mind; mi != nil && mi.hasPost {
								goal, arrive = mi.post, mi.postArrive
							}
							d, br := b.bot.drive, b.bot.brain
							plan := "no mind"
							if b.bot.mind != nil {
								plan = fmt.Sprint(b.bot.mind.plan)
							}
							intent := "no brain"
							if br != nil {
								intent = fmt.Sprintf("aiMove %v aiTarget %v %.1f %.1f held %v", br.intent.Move, br.intent.HasTarget, br.intent.Target.X, br.intent.Target.Z, br.intent.Held)
							}
							t.Logf("IDLE %s ent %X %.0fs at %.1f %.1f %.1f goal %.1f %.1f %.1f arr %.0f %v plan %s cmd %d/%d %s way %+v", b.name, b.entity, float64(k.idleFor)*0.016, b.mover.Position[0], b.mover.Position[1], b.mover.Position[2], goal[0], goal[1], goal[2], arrive, ok, plan, b.lastCommand.Forward, b.lastCommand.Right, intent, d)
						}
					}
					goal, arrive, ok := a.m.driveGoal(b)
					if mi := b.bot.mind; mi != nil && mi.walkingOK {
						goal, arrive = mi.walkingTo, mi.walkingArrive // where it means to stand
					}
					if ok && flat(b.mover.Position, goal) > arrive+2 && (b.bot.mind == nil || a.tick-b.bot.mind.keptBack > 16) && // waiting for its tank is no stuck walk
						!(b.bot.graphWalk.ownsMove && b.bot.graphWalk.drive == nil) { // nor is the place its AI graph sent it to
						res.Stuck++
						k.stuckFor += stride
						if k.stuckFor%(62*4) < stride && os.Getenv("OW_SIM_STUCK") != "" {
							d, mi := b.bot.drive, b.bot.mind
							way, next, wait, search, paused, end := 0, 0, false, false, false, [3]float64{}
							if d != nil {
								way, next, wait, search, paused = len(d.way), d.next, d.waiting, d.searching, d.paused
								if way > 0 {
									end = d.way[way-1]
								}
							}
							var to [3]float64
							if d != nil && d.next < len(d.way) {
								to = d.way[d.next]
							}
							t.Logf("STUCK %s t%d side %d %.0fs plan %d at %.1f %.1f %.1f post %.1f %.1f %.1f (%.1f m) way %d#%d next %.1f %.1f %.1f end %.1f %.1f %.1f wait %v search %v paused %v cmd %d/%d btn %#x joining %v pushing %v spot %v", b.name, team, a.m.sideOf(team), float64(k.stuckFor)*0.016, mi.plan, b.mover.Position[0], b.mover.Position[1], b.mover.Position[2], goal[0], goal[1], goal[2], flat(b.mover.Position, goal), way, next, to[0], to[1], to[2], end[0], end[1], end[2], wait, search, paused, b.lastCommand.Forward, b.lastCommand.Right, b.lastCommand.Buttons, mi.joining, a.m.senses[team].pushing, mi.hasSpot)
						}
					}
				}
			}
		}
	}
	if os.Getenv("OW_SIM_ULTS") != "" {
		for team := range 2 {
			for _, b := range botsOf(a.m, team) {
				if b.bodyScript != nil {
					t.Logf("ULT t%d %-12s charge %.0f of %.0f", team, b.name, ultCharge(b.bodyScript), b.bodyScript.UltCost())
				}
			}
		}
	}
	res.Tactics = map[string]int{}
	for team := range 2 {
		res.Waves += a.m.senses[team].waves
		res.WaveGathered += a.m.senses[team].waveGathered
		for _, b := range botsOf(a.m, team) {
			if b.bot.mind != nil {
				res.GaveUp += b.bot.mind.gaveUp
				if d := b.bot.drive; d != nil {
					res.Hops += d.hops
					res.HopsUp += d.hopsUp
				}
				if b.bot.drive != nil && b.bot.drive.warned {
					res.NoWay++
				}
				for name, n := range b.bot.mind.pressed {
					res.Tactics[name] += n
				}
			}
		}
	}
	res.Asked, res.Rays, res.Spent = a.m.sight.Asked, a.m.sight.Rays, a.m.sight.Spent
	res.Shots, res.Ults, res.Answered, res.Heard = a.m.events.Pushed[eventShot], a.m.events.Pushed[eventUlt], a.m.events.Answered, a.m.events.HeardTurn
	res.GroundsMade, res.GroundsReused = a.m.grounds.Made, a.m.grounds.Reused
	if r := a.m.modePlay.mode; r != nil {
		if v, ok := modeVar(r, modeProgress).(expr.Array); ok {
			for _, x := range v {
				res.Progress = max(res.Progress, expr.Float(x))
			}
		}
	}
	for _, o := range a.m.objects.Runners {
		if o.Routed() {
			res.Progress = max(res.Progress, float64(o.Distance()))
		}
	}
	sort.Float64s(times)
	sum := 0.0
	for _, x := range times {
		sum += x
		if x > 16 {
			res.OverBudget++
		}
	}
	res.Updates = len(times)
	res.MeanMS = sum / math.Max(1, float64(len(times)))
	res.P99MS = times[len(times)*99/100]
	return res
}

func simNumber(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return def
}

func TestSimVsAI(t *testing.T) {
	list := os.Getenv("OW_SIM")
	if list == "" {
		t.Skip("the headless match simulator: set OW_SIM=hollywood,kings,... or OW_SIM=all")
	}
	botTactics = os.Getenv("OW_SIM_NOTACTICS") == ""
	off := "," + os.Getenv("OW_SIM_OFF") + "," // OW_SIM_OFF=sight,events,combos,posts: play without them, to compare
	botSightCache, botEvents, botCombos, botOnePost = !strings.Contains(off, ",sight,"), !strings.Contains(off, ",events,"), !strings.Contains(off, ",combos,"), !strings.Contains(off, ",posts,")
	if h := os.Getenv("OW_SIM_HEROES"); h != "" { // OW_SIM_HEROES=Roadhog,Cassidy,...: the fills take these first
		fillPrefer = strings.Split(h, ",")
	}
	inlineOffTick = os.Getenv("OW_SIM_INLINE") != "" // the same match every run: searches answer on the tick that asked
	freshVolumes = os.Getenv("OW_SIM_FRESH_VOLUMES") != ""
	combat.VitalsByList = os.Getenv("OW_SIM_VITALS_BY_LIST") != ""
	deps := testDeps(t)
	names := strings.Split(list, ",")
	if list == "all" {
		names = names[:0]
		for name := range simMaps {
			names = append(names, name)
		}
		sort.Strings(names)
	}
	for _, name := range names {
		pair, ok := simMaps[name]
		if !ok {
			t.Fatalf("no map %q", name)
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res := simMatch(t, simLibrary(t, deps), pair[0], pair[1], simNumber("OW_SIM_LEVEL", 3), simNumber("OW_SIM_STRIDE", 1), simNumber("OW_SIM_SECONDS", 180))
			t.Log(res)
		})
	}
}

// simPrint is a fingerprint of a simulated match (OW_SIM_PRINT=1, with OW_SIM_INLINE=1 so that the match plays the same each run): every tick, each
// player's place, health and death, hashed. A change that should play the very same match must leave it as it was; OW_SIM_PRINT=<file> writes each
// tick's hash too, to find the first tick that differs.
type simPrint struct {
	all   hash.Hash64
	ticks *os.File
	n     int
}

func newSimPrint(t *testing.T) *simPrint {
	to := os.Getenv("OW_SIM_PRINT")
	if to == "" {
		return nil
	}
	s := &simPrint{all: fnv.New64a()}
	if to != "1" {
		f, err := os.Create(to)
		if err != nil {
			t.Fatal(err)
		}
		s.ticks = f
	}
	return s
}

func (s *simPrint) tick(m *Match) {
	one := fnv.New64a()
	var b [8]byte
	put := func(v uint64) { binary.LittleEndian.PutUint64(b[:], v); one.Write(b[:]) }
	for _, p := range m.players {
		if p.gone || !p.hasBody || p.mover == nil {
			continue
		}
		put(uint64(p.entity))
		for _, c := range p.mover.Position {
			put(math.Float64bits(c))
		}
		if v := m.combat.Vitals(p.body); v != nil {
			put(math.Float64bits(v.Total()))
			if v.Dead() {
				put(1)
			}
		}
		if s.ticks != nil && os.Getenv("OW_SIM_PRINT_DETAIL") != "" {
			health := -1.0
			if v := m.combat.Vitals(p.body); v != nil {
				health = v.Total()
			}
			fmt.Fprintf(s.ticks, "%d %s %.6f %.6f %.6f hp %.4f\n", s.n, p.Describe(), p.mover.Position[0], p.mover.Position[1], p.mover.Position[2], health)
		}
	}
	sum := one.Sum64()
	put(sum)
	binary.LittleEndian.PutUint64(b[:], sum)
	s.all.Write(b[:])
	if s.ticks != nil {
		fmt.Fprintf(s.ticks, "%d %016x\n", s.n, sum)
	}
	s.n++
}

func (s *simPrint) done(t *testing.T) {
	t.Logf("PRINT %016x over %d ticks", s.all.Sum64(), s.n)
	if s.ticks != nil {
		s.ticks.Close()
	}
}
