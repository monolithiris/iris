// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/paths"
	"openwatch/internal/testutil"
)

type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

// parentRuleLog is a bench's quiet log that fails the test on a full frame the stock client cannot apply (a child whose
// parent instance or parent state it cannot resolve: statescript.ParentRule).
type parentRuleLog struct{ t testing.TB }

// benchLogTo is where a bench's log goes when OW_BENCH_LOG names a file: with OW174_NATIVECENSUS=on, the unanswered facts of a test's graphs.
var benchLogTo = sync.OnceValue(func() *os.File {
	if name := os.Getenv("OW_BENCH_LOG"); name != "" {
		f, err := os.Create(name)
		if err == nil {
			return f
		}
	}
	return nil
})

func benchLog(format string, args ...any) {
	if f := benchLogTo(); f != nil {
		fmt.Fprintf(f, format+"\n", args...) // one write per line
	}
}

func (parentRuleLog) Infof(format string, args ...any) { benchLog(format, args...) }
func (l parentRuleLog) Warnf(format string, args ...any) {
	benchLog(format, args...)
	if msg := fmt.Sprintf(format, args...); strings.Contains(msg, statescript.ParentRule) || strings.Contains(msg, stockcheck.ScopeRule) {
		l.t.Errorf("stock client cannot apply a full frame: %s", msg)
	}
}

var (
	depsOnce sync.Once
	shared   *Deps
	depsErr  error
)

// testDeps loads the real game data once. The tuning switches are all at their defaults: no environment, no files.
func testDeps(t testing.TB) *Deps {
	t.Helper()
	// Without an install this skips the test, which has to happen before the Once is entered.
	graphs := gamedatatest.Graphs(t)
	depsOnce.Do(func() {
		p := paths.New(filepath.Dir(testutil.DataDir(t)))
		p.ReplaysIncoming = "" // a bench match records itself only when its test asks (replayedMatch): never into the install's local/
		p.Logs = t.TempDir()   // no switch files
		// No collision either: the library builds a map's collision in the background, so what a test saw depended on
		// how soon it ran (the mech of a call began at another height once the world had loaded). With no cache and no
		// game install to build it from, every map keeps the flat floor.
		library, err := collision.NewLibrary(p.Data, t.TempDir(), "", nil, quiet{})
		if err != nil {
			depsErr = err
			return
		}
		shared, depsErr = LoadDeps(p, graphs, library, nil, quiet{})
		if depsErr == nil {
			shared.Settings.VoiceSeed = 1 // the same lines in every run, as the transcripts need
			shared.Settings.NoAFK = true
			without(&shared.Settings)
		}
	})
	if depsErr != nil {
		t.Fatal(depsErr)
	}
	return shared
}

// withoutEnv lists parts the tests' matches run without, comma-separated (playscript, search, auras, mods, comms,
// asked, steering, rewinddash): with one off, the goldens it changed come
// back as they were. The goldens hold the match with every part.
const withoutEnv = "OPENWATCH_MATCH_WITHOUT"

func without(s *Settings) {
	for _, part := range strings.Split(os.Getenv(withoutEnv), ",") {
		switch strings.TrimSpace(part) {
		case "playscript":
			s.NoPlayScript = true
		case "search":
			s.NoTargetSearch = true
		case "auras":
			s.NoAuras = true
		case "mods":
			s.NoCombatMods = true
		case "comms":
			s.NoComms = true
		case "asked":
			s.NoAskedClasses = true
		case "steering":
			s.NoSteering = true
		case "rewinddash":
			s.NoRewindDash = true
		}
	}
}

// outbox is a game as the match sees it: it keeps what it was sent.
type testBox struct {
	reliable []uint32
	sent     []sentMessage // the same messages with their fields
	entities []*world.EntityUpdate
	acked    int // how many of entities liveAcked acknowledged
	// For a client view (viewOf): the bench's clock, the tick each entity update was queued in, and, once a view keeps them,
	// each create's and update's record as it was built when it was queued (at origin 0).
	clock   *int
	ticks   []int
	keep    bool
	records map[*world.EntityUpdate][]byte
	// stock checks every create against the stock client's create-reader refusals (package stockcheck); a refusal fails
	// the test (the stock client would leave the game).
	stock *stockcheck.Checker
	// components, when set, also checks every create's and update's components against the stock reader 's
	// refusal 0x40134 (stockcheck.Components with the install's definitions; tu6: the Tutorial's tests).
	components *stockcheck.Components
	mapGUID    uint64 // the match's map, for the placeable check
	t          testing.TB
	// holdModeCreate keeps the mode entity's create unacknowledged (a remote client's round trip): QueueEntities acknowledges it
	// at once otherwise.
	holdModeCreate bool
}

type sentMessage struct {
	id    uint32
	value jamcodec.Message
}

func (o *testBox) QueueReliable(id uint32, value jamcodec.Message) {
	o.reliable = append(o.reliable, id)
	o.sent = append(o.sent, sentMessage{id, value})
}
func (o *testBox) QueueEntities(u []*world.EntityUpdate) {
	o.entities = append(o.entities, u...)
	for _, item := range u {
		// The bench's client takes the mode entity's create at once, as a client near the server does: the controller waits
		// for that acknowledgement (modeFrameQueued) and would otherwise start modeFrameWait late in every bench. The mode's
		// chunks are acknowledged only where a test does it.
		if created, ok := item.Stream.(modeCreated); ok && !o.holdModeCreate {
			created.Arrived(item.ChunkLast)
		}
		tick := 0
		if o.clock != nil {
			tick = *o.clock
		}
		o.ticks = append(o.ticks, tick)
		if o.stock != nil && item.Op == world.OpCreate && item.Build != nil {
			if record, err := item.Build(0); err == nil {
				raw, _ := record.Bytes()
				if err := o.stock.CheckCreateOn(o.mapGUID, raw); err != nil {
					o.t.Errorf("stock client refuses the create of entity %08X at tick %d: %v", item.Entity, tick, err)
				}
			}
		}
		if o.components != nil && item.Op == world.OpDestroy {
			o.components.Destroy(item.Entity)
		}
		if o.components != nil && o.stock != nil && (item.Op == world.OpCreate || item.Op == world.OpUpdate) && item.Build != nil {
			if record, err := item.Build(0); err == nil {
				var refused error
				if item.Op == world.OpCreate {
					raw, _ := record.Bytes()
					if c, err := stockcheck.ReadCreate(raw); err == nil {
						refused = o.components.CreateComponents(item.Entity, uint64(c.Index), c.Flags, record.Declared)
					}
				} else {
					refused = o.components.Update(item.Entity, record.Declared)
				}
				if refused != nil {
					o.t.Errorf("stock client refuses entity %08X at tick %d: %v", item.Entity, tick, refused)
				}
			}
		}
		if o.keep && (item.Op == world.OpCreate || item.Op == world.OpUpdate) && item.Build != nil {
			if record, err := item.Build(0); err == nil {
				raw, _ := record.Bytes()
				o.records[item] = slices.Clone(raw)
			}
		}
	}
}

// bench is a match under test with its clock.
type bench struct {
	t     testing.TB
	m     *Match
	now   float64
	tick  int
	left  []*Player
	boxes map[*Player]*testBox
	// acked counts, for each player, the entries of its box that were acknowledged; a scene can be given this map.
	acked map[*Player]int
	// onTick, when set, runs after every match tick (the golden tests record there).
	onTick func()
	// nowAt are the times a recording's ticks were given (its tick lines): step gives a tick its own, else 16 ms after the last.
	nowAt map[int]float64
	// recorded are the players whose commands come only from a recording's datagrams (TestReplayInputsProbe's exact mode): step
	// makes up no command for them, as the server runs only the commands a client sent (server.Client, TakeCommands).
	recorded map[*Player]bool
	// filler is the last command step made up for a Practice Range player, and driven the Range players whose test has sent
	// commands of its own since (rangeFiller).
	filler map[*Player]*commands.Command
	driven map[*Player]bool
	// unitsSeen are the made units of team 1 a mission's scenario saw and when it first did (bench.uprisingUnits).
	unitsSeen map[uint32]float64
	// every is the ticks between the datagrams step gives the match (Update; 0: 1), a recording's "every" lines' in a replay.
	every int
}

var (
	stockOnce   sync.Once
	stockShared *stockcheck.Checker
)

// stockChecker is the shared stock create-reader checker of the match's graphs (OPENWATCH_STOCKCHECK=off, or no install
// to read: none).
func stockChecker(t testing.TB, graphs *graph.Store) *stockcheck.Checker {
	if os.Getenv("OPENWATCH_STOCKCHECK") == "off" || graphs == nil {
		return nil
	}
	if gamedatatest.GameIfAny(t) == "" {
		return nil // Source would skip the one test that is inside the Once, in every process of a split run
	}
	stockOnce.Do(func() {
		src := gamedatatest.Source(t)
		stockShared = stockcheck.New(graphs, src.OfType(0x400))
		stockShared.Placeables = stockcheck.NewPlaceables(src)
	})
	return stockShared
}

// newBenchWith is newBench with the shared deps copied and tuned first (nil: as they are).
func newBenchWith(t testing.TB, game catalog.GameMap, tune func(*Deps)) *bench {
	t.Helper()
	return newBenchCard(t, game, 7, tune)
}

// serverOnly wraps a tune function so the match makes no delta or reel frames for its viewers once they hold their full frame
// (Settings.NoViewerFrames): for a test that reads the server's state (mode variables, health, positions), not what the
// clients are sent. The rules the server holds on a viewer having its first frame still run.
func serverOnly(tune func(*Deps)) func(*Deps) {
	return func(d *Deps) {
		d.Settings.NoViewerFrames = true
		if tune != nil {
			tune(d)
		}
	}
}

// newBenchCard is newBenchWith for a match made for a queue card (the lobby's CreateMatch card: its premade ruleset plays).
func newBenchCard(t testing.TB, game catalog.GameMap, card uint64, tune func(*Deps)) *bench {
	t.Helper()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}, acked: map[*Player]int{}}
	deps := *testDeps(t)
	deps.Settings.NoAFK = true
	deps.Log = parentRuleLog{t}
	if tune != nil {
		tune(&deps)
	}
	a.m = New(&deps, game, card, func(p server.Player) {
		a.left = append(a.left, p.(*Player))
	})
	return a
}

// add hands a seat of the match to a player whose game has not connected.
func (a *bench) add(spec gamehost.PlayerSpec) *Player {
	a.t.Helper()
	p, err := a.m.AddPlayer(spec)
	if err != nil {
		a.t.Fatal(err)
	}
	return p.(*Player)
}

// join adds a player whose game is connected.
func (a *bench) join(account uint64, name string, team int) *Player {
	a.t.Helper()
	p := a.add(gamehost.PlayerSpec{Account: account, Name: name, Team: team})
	box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
	p.Attach(box)
	a.boxes[p] = box
	return p
}

// run advances the match by seconds of 16 ms ticks.
func (a *bench) run(seconds float64) {
	for end := a.now + seconds; a.now < end; {
		a.step()
	}
}

// skipIdle fast-forwards an idle countdown: while the mode graph is in one of stages (an assemble, a setup or a round's end the
// test does not judge) and its phase timer has more than a second left, the timer becomes one second through SetRemainingTime,
// the admin act phase-time's stock path (modescript.Runner.SetSeconds: the stage's own chases go on from the new value, so the
// stage still ends through its graph and every node it runs). p is a connected player of the match. Call it once a tick.
func (a *bench) skipIdle(p *Player, stages ...int) {
	r := a.m.modePlay.mode
	if r == nil {
		return
	}
	st := modeStage(a)
	for _, s := range stages {
		if s != st {
			continue
		}
		if left, ok := r.Seconds(); ok && left > 1 {
			if _, err := a.m.SetRemainingTime(p, 1); err != nil {
				a.t.Fatalf("skip stage %d's countdown: %v", st, err)
			}
		}
		return
	}
}

// step runs exactly one tick. Every player with a running controller gives one command in it, as a real client does from
// the start: the controller's graph, which makes the body, and the body's graphs move with commands alone. The mode's 0x5D1
// to a living body, for one, starts graph 0x1CB, and that goes on at the next command.
func (a *bench) step() {
	a.now += 0.016
	a.tick++
	if now, ok := a.nowAt[a.tick]; ok {
		a.now = now
	}
	for _, p := range a.m.players {
		// a hero bot has no client: its commands are its own (stepHeroBots), one per tick at the same frame, so an empty one
		// here took its frame first and the bot's own was dropped as a repeat (s199b: brain bots stood and never fired)
		if p.controller != nil && p.bot == nil && !a.recorded[p] && (p.lastCommand == nil || p.lastCommand.Frame < uint32(a.tick)) { // unless the test sent this frame's own
			if a.m.controller.IsPractice() {
				a.rangeFiller(p)
				continue
			}
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick), Subframe: commands.NoSubframe}})
		}
	}
	a.m.Update(a.now, a.tick, a.every)
	if a.onTick != nil {
		a.onTick()
	}
}

// rangeFiller is step's command for a Practice Range player. The Range's controller runs from its graph 0x13C1 (s177c) and makes
// the body only on commands, so the bench sends one a tick, but only until the test sends the player commands of its own, and
// without starting the player's command intake (its queue and pace): the Range's tests were written when its controller took
// no commands, and drive their players from frames of their own choosing (s73New's scene, 500000 in soldier_tap_test), which
// a queue and pace already running at the tick's frames would refuse.
func (a *bench) rangeFiller(p *Player) {
	if a.filler == nil {
		a.filler, a.driven = map[*Player]*commands.Command{}, map[*Player]bool{}
	}
	if p.lastCommand != nil && p.lastCommand != a.filler[p] {
		a.driven[p] = true
	}
	if a.driven[p] {
		return
	}
	c := commands.Command{Frame: uint32(a.tick), Subframe: commands.NoSubframe}
	if p.mover != nil { // an idle client holds its view: a command of yaw 0 would turn the body (SpawnBot places ahead of it)
		c.Yaw, c.Pitch = p.mover.Yaw, p.mover.Pitch
	}
	queue, pace := p.queue, p.pace
	p.TakeCommands([]commands.Command{c})
	p.queue, p.pace = queue, pace
	a.filler[p] = p.lastCommand
}

// spawn makes a player load the map and run its spawn steps.
func (a *bench) spawn(p *Player) {
	a.t.Helper()
	a.m.MapLoaded(p, a.now)
	a.run(1)
	if p.stepsDone < 4 || !p.spawned {
		a.t.Fatalf("%s has done %d spawn steps", p.name, p.stepsDone)
	}
}

// pick sends the hero select's pick of a hero.
func (a *bench) pick(p *Player, hero uint64) {
	params := []byte{0, 0, 0, 0, 1, 0xC1, 0x5D, 4}
	for i := 0; i < 8; i++ {
		params = append(params, byte(hero>>(8*i)))
	}
	params = append(params, make([]byte, 8)...)
	if p.controller != nil { // such a client picks on the screen its controller's graph opened
		pickOnScreen(a, p, hero)
		return
	}
	a.m.GameMessage(p, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": uint32(p.entity)}, "+0x80": params, "+0xA8": uint64(guidname.MessagePickHero), "+0xB0": 3}, a.now)
}

func practice(sizes [2]int) catalog.GameMap {
	g := catalog.PracticeRange
	g.TeamSizes = sizes
	return g
}
