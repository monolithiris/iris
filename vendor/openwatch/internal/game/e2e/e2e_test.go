// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package e2e is the end-to-end check: every hosted mode and the Practice Range, played offline as whole matches with the data of
// the game's install. The server runs its normal code between the datagrams it gets and the ones it sends; the games are
// simulated; and everything that was sent is judged by the client's own rules (rules_test.go).
//
// It exists because the live test of 2026-10-15 showed two faults no unit test had: the full frame of King's Row Hybrid's mode
// entity was too long for a datagram and was dropped for good, and the client died (0x80000003) on the create of Junkrat's
// RIP-Tire.
//
//	python tools/go.py test ./internal/game/e2e/ -run TestEndToEnd -count=1 -timeout 30m
//
// runs it alone. It skips without the install. The reports go to the folder OPENWATCH_E2E_REPORT names (default local/e2e of the
// repository): a file per run and summary.txt. With OPENWATCH_RECORDINGS=<folder> what the client builds an entity with is also
// known from its own world in the recorded matches, which the component rule is judged by; without it that rule says "unknown"
// for every definition. With OPENWATCH_E2E_RECORD=<folder> each run is a session recording too, in a folder of its own: the
// input an offline replayer plays again. With OPENWATCH_E2E_PACK=<folder> the server under check reads a data pack alone,
// with no game path (PackEnv).
package e2e

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/catalog"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/datapack"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/link"
	"openwatch/internal/game/match"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/paths"
	"openwatch/internal/testutil"
)

// The bits of a command's buttons, for the client's logical buttons 20, 29, 35, 36, 37 and 11 (script/driver/input.go).
const (
	fire      = 0x01
	secondary = 0x02
	shift     = 0x08 // ability 1
	ability2  = 0x10
	ultimate  = 0x20
	jump      = 0x40
)

// lineLog is a run's server log, kept as lines; a warning's begins with "! ".
type lineLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *lineLog) Infof(format string, args ...any) { l.add(fmt.Sprintf(format, args...)) }
func (l *lineLog) Warnf(format string, args ...any) { l.add("! " + fmt.Sprintf(format, args...)) }

func (l *lineLog) add(s string) {
	l.mu.Lock()
	l.lines = append(l.lines, s)
	l.mu.Unlock()
	teeServerLog(s)
}

// serverLogTee appends every server log line of every run to the file OPENWATCH_SERVER_LOG names (unset: none), so a sweep's or
// a golden's warnings can be harvested afterwards (tools/gapcensus.py). Test-only. Its own goroutine writes the file, so that a match
// does not wait for the disk, as it does not on a server (logx's queue). shortcut: the lines of the process's last moment can be lost,
// which matters only to a run that ends in a crash; flush at exit if a harvest ever misses them.
var serverLogTee struct {
	once  sync.Once
	lines chan string
}

func teeServerLog(s string) {
	serverLogTee.once.Do(func() {
		path := os.Getenv("OPENWATCH_SERVER_LOG")
		if path == "" {
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		serverLogTee.lines = make(chan string, 1<<16)
		go func() {
			for line := range serverLogTee.lines {
				_, _ = f.WriteString(line + "\n")
			}
		}()
	})
	if serverLogTee.lines != nil {
		serverLogTee.lines <- s
	}
}

// quiet is a log nobody reads: what loading the data says.
type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

// matchLog is the match deps' log: quiet, except that with OPENWATCH_SERVER_LOG set the match's own lines (logf, warnf: "plays",
// "kill volume", the controller's orders) go to that file too, which the run's lineLog does not see. Test-only.
type matchLog struct{}

func (matchLog) Infof(format string, args ...any) {
	teeServerLog("[match] " + fmt.Sprintf(format, args...))
}
func (matchLog) Warnf(format string, args ...any) {
	teeServerLog("[match] ! " + fmt.Sprintf(format, args...))
}

// setup is what every run of a test shares: the server's loaded data and the message codec.
type setup struct {
	deps  *match.Deps
	codec *messages.Codec
}

// PackEnv names a data pack (openwatch data build) the server under check reads the game's data from alone: its graph data,
// its maps' collision and its map objects' models' physics, with no game path, as a server on a PC without the install
// does. The rules still read the install, which is their oracle, and the check is still skipped without it.
const PackEnv = "OPENWATCH_E2E_PACK"

// seedEnv seeds the matches' draws (match.Settings.VoiceSeed) with a number other than e2eSeed.
const seedEnv = "OPENWATCH_E2E_SEED"

// e2eSeed is the seed of the matches' draws by default: every run of the check plays the same dice.
const e2eSeed = 1

// e2eEpoch is the Unix time (s) every run's clock begins at (2026-10-28 00:00 UTC).
const e2eEpoch = 1792886400.0

// load loads the data as the game server does. Without the install the test is skipped.
func load(t *testing.T) setup {
	t.Helper()
	game := gamedatatest.Game(t) // skips without the install
	data := testutil.DataDir(t)
	var graphs *graph.Store
	var library *collision.Library
	if dir := os.Getenv(PackEnv); dir != "" {
		pack := datapack.At(dir)
		g, made, err := gamedata.Open("", pack.Dir, data)
		if err != nil {
			t.Fatal(err)
		}
		rigs, err := pack.Rigs(made.Build)
		if err != nil || rigs == nil {
			t.Fatalf("the pack %s holds no models' physics for build %d: %v", dir, made.Build, err)
		}
		if library, err = collision.NewLibrary(data, pack.Collision, "", g, quiet{}); err != nil {
			t.Fatal(err)
		}
		library.UseRigs(rigs)
		graphs = g
		t.Logf("the server reads the data pack %s alone (build %d, %d models' physics)", dir, made.Build, len(rigs))
	} else {
		graphs = gamedatatest.Graphs(t)
		gamePath := filepath.Join(t.TempDir(), "game_path.txt")
		if err := os.WriteFile(gamePath, []byte(game+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// the maps' collision is kept beside the graph cache: made once, not in every run of the check
		var err error
		library, err = collision.NewLibrary(data, filepath.Join(filepath.Dir(gamedatatest.Cache(t)), "collision"), gamePath, graphs, quiet{})
		if err != nil {
			t.Fatal(err)
		}
		// the models' physics as the server keeps them beside its graph data (app.newGame, pf2): made once, else a placed
		// entity's model opens the install, which stays in the heap (~230 MB per process)
		cachePack := datapack.At(gamedatatest.Cache(t))
		root, err := casc.GameRoot(game)
		if err != nil {
			t.Fatal(err)
		}
		build, err := casc.BuildNumber(root)
		if err != nil {
			t.Fatal(err)
		}
		rigs, err := cachePack.Rigs(int(build))
		if err == nil && rigs == nil {
			rigs, err = datapack.MakeRigs(game, cachePack, int(build), graphs, data, quiet{})
		}
		if err != nil {
			t.Fatal(err)
		}
		library.UseRigs(rigs)
	}
	p := paths.New(filepath.Dir(data))
	p.Logs = t.TempDir() // the switches' file is looked for here: none is read, so a run has the defaults
	p.Replays = t.TempDir()
	p.ReplaysIncoming = t.TempDir() // a match records itself: never into the install's local/replays
	deps, err := match.LoadDeps(p, graphs, library, nil, matchLog{})
	if err != nil {
		t.Fatal(err)
	}
	// The mode graph's draws (where a Deathmatch player spawns, the place a Control round is played on), the voice lines and
	// the bots' heroes are seeded from the match's id, a new random one in every match, unless VoiceSeed is set: a run the
	// dice put elsewhere plays another script (a spawn beside the D.Va's self-destruct, a push target against a wall). One
	// seed makes every run the same; OPENWATCH_E2E_SEED picks another to look at what other dice give.
	deps.Settings.VoiceSeed = e2eSeed
	if v := os.Getenv(seedEnv); v != "" {
		if deps.Settings.VoiceSeed, err = strconv.ParseUint(v, 0, 64); err != nil || deps.Settings.VoiceSeed == 0 {
			t.Fatalf("%s=%q: a seed is a number other than 0", seedEnv, v)
		}
	}
	codec, err := messages.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	return setup{deps: deps, codec: codec}
}

// hosted is a match the server can host, and which script its run plays (none of the flags: play).
type hosted struct {
	spec gamehost.MapSpec
	name string // "<mode> on <map>"
	// sides: one player who chooses the side to play (playSides)
	sides bool
	// fall: a player walks off the map, for what a death shows (playFall)
	fall bool
	// payload: the players push the payload (playPayload)
	payload bool
	// mechanisms: the players use abilities on each other (playMechanisms)
	mechanisms bool
	// mission: a cooperative mode, one team of several seats (a PvE mission), which opens on its own story before its players
	// have bodies (playMission)
	mission bool
}

// hostedRuns are the Practice Range, each mode of the queue cards on the first of its cards' maps the server can host, and the
// Tutorial.
func hostedRuns(t *testing.T, s setup) []hosted {
	t.Helper()
	rules, err := matchmaker.LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	cards := make([]uint64, 0, len(rules))
	for card := range rules {
		cards = append(cards, card)
	}
	slices.Sort(cards)
	found := map[uint64]catalog.GameMap{}
	for _, card := range cards {
		for _, ruleset := range rules[card].Rulesets {
			if _, done := found[ruleset.Mode]; done {
				continue
			}
			for _, item := range rules[card].Maps {
				if len(item.Modes) > 0 && !slices.Contains(item.Modes, ruleset.Mode) {
					continue
				}
				if g, ok := s.deps.Maps.Find(item.Map, ruleset.Mode, ruleset.ModeName, ruleset.FreeForAll, ruleset.TeamSizes); ok {
					found[ruleset.Mode] = g
					break
				}
			}
		}
	}
	practice := catalog.PracticeRange
	out := []hosted{{name: practice.Name, spec: gamehost.MapSpec{MapGUID: practice.MapGUID, ModeGUID: practice.ModeGUID,
		ModeName: practice.ModeName, TeamSizes: practice.TeamSizes, Practice: true}}}
	modes := make([]uint64, 0, len(found))
	for mode := range found {
		modes = append(modes, mode)
	}
	slices.Sort(modes)
	for _, mode := range modes {
		g := found[mode]
		out = append(out, hosted{name: g.ModeName + " on " + g.Name, spec: gamehost.MapSpec{MapGUID: g.MapGUID, ModeGUID: g.ModeGUID,
			ModeName: g.ModeName, FreeForAll: g.FreeForAll, TeamSizes: g.TeamSizes}})
	}
	// the Tutorial, as the training menu starts it (Matchmaker.Tutorial): its map in its mode, the one player on the second
	// team. tu8: its guide 003:350B got component 72 and crashed the stock client live (99352165, 0x40134), past every bench.
	if g, ok := s.deps.Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{0, 1}); ok {
		out = append(out, hosted{spec: gamehost.MapSpec{MapGUID: g.MapGUID, ModeGUID: g.ModeGUID, ModeName: g.ModeName,
			TeamSizes: g.TeamSizes}, name: "Tutorial on " + g.Name})
	} else {
		t.Errorf("the Tutorial is not hostable: no map %X in mode %X", uint64(guidname.MapTutorial), uint64(guidname.ModeTutorial))
	}
	return out
}

// run is one match, played: the detached server, the games in it, and what the script did, which the rules read.
type run struct {
	hosted
	s   setup
	srv *server.Server
	// replay is the match's own replay recording, for its end (nil: the match keeps none).
	replay server.Replayer
	net    *wireNet
	log    *lineLog
	games  []*game
	tick   int     // the ticks since the match was made
	now    float64 // the server's clock, Unix seconds
	// wear is what every player of the run wears (gamehost.PlayerSpec.Cosmetics), as the lobby hands its players' loadouts.
	wear map[uint64]gamehost.Cosmetics

	done     []string      // what the script did, for the report
	choices  []choice      // of a side
	commands []heroCommand // the chat command's hero changes
	pickedAt map[*game]int // the tick of a game's last pick through the screen
	picks    []heroPick    // every hero change, by the screen or the command
	presses  []buttonPress
	fell     int       // the fall run: the tick of the death, 0 for none
	dead     uint32    // the fall run: the body that died
	finished *finished // how the last game that left was answered

	teams   int
	first   int // the team of the first seats: 1 when the first team has none (the Tutorial)
	strolls []stroll

	trails    map[*game]*trail
	walks     bool  // the script walks the bodies out of their spawn rooms
	stealthy  *game // the game that plays Sombra, nil for none
	stealthAt [2]int
	hack      *hackRun
	pushes    []push
	reentry   *reentry
	unmet     []string // why a push of the mechanisms run was not tried
}

// heroCommand is one use of the chat command that changes the hero.
type heroCommand struct {
	tick     int
	pickedAt int // the tick of the game's last pick through the screen before it
	game     *game
	hero     string
	switched bool
	err      error
}

// choice is one choice of a side and the server's answer.
type choice struct {
	tick   int
	side   gamehost.Side
	result gamehost.SideChoice
	err    error
}

// call makes a call of the lobby's to the detached server. The server answers its calls between ticks, on the run's own
// goroutine, so the call waits on another.
func call[T any](r *run, f func(ctx context.Context) (T, error)) (T, error) {
	var value T
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		value, err = f(context.Background())
	}()
	r.srv.ServeCall()
	<-done
	return value, err
}

// note keeps a line of what the script did.
func (r *run) note(format string, args ...any) {
	r.done = append(r.done, fmt.Sprintf("%7.2f s (tick %d): %s", r.seconds(), r.tick, fmt.Sprintf(format, args...)))
	if os.Getenv("OPENWATCH_E2E_NOTES") != "" { // a long run's notes as they come (the report writes them only at its end)
		fmt.Fprintln(os.Stderr, r.done[len(r.done)-1])
	}
}

// seconds is the match's age.
func (r *run) seconds() float64 { return float64(r.tick) * server.TickSeconds }

// begin starts the server, makes the match and connects its players.
func (r *run) begin(players int) error {
	r.net, r.log = newWireNet(), &lineLog{}
	// The match stands its bodies on a flat floor until the map's collision has loaded, for a time a recording does not keep. It
	// is asked for before the match is made, so that no body ever stands on that floor.
	mode := r.spec.ModeGUID
	r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	// The server's clock is the run's: a datagram's arrival (the clock steering's and the link's times) is the run's time, not
	// the machine's, which runs ahead by however long the machine took for the ticks (four matches at once, another test
	// beside): with the machine's clock the steering moved the games' frames by a tick from run to run.
	r.now = e2eEpoch
	// The match logs to the run's log too (its deps' Log is the shared load's quiet one): the rules that read the server log (the
	// mode's end, stockcheck warnings such as ScopeRule, ParentRule) see the match's own lines.
	deps := *r.s.deps
	deps.Log = r.log
	if r.mission {
		// Keep the wire clients alive until both have cleared the spawn area.
		settings := deps.Settings.Body
		deps.Settings.Body = bodyscript.NewSettings(func(name string) string {
			if name == bodyscript.EnvGodMode && !r.out() {
				return "on"
			}
			return settings.Text(name)
		})
	}
	newMatch := match.NewFactory(&deps).NewMatch
	gcBetween := os.Getenv("PERF_FIGHT_GC") == "between" // the collections between the ticks, as the game server starts them (app.game)
	cfg := server.Config{Messages: r.s.codec, Log: r.log, ClockSteering: true, GCBetweenTicks: func() bool { return gcBetween },
		Now: func() time.Time { return time.Unix(0, int64(math.Round(r.now*1e9))) },
		NewMatch: func(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
			m, err := newMatch(spec, card, onLeave)
			r.replay, _ = m.(server.Replayer)
			return m, err
		},
	}
	if root := os.Getenv(recordEnv); root != "" {
		dir := filepath.Join(root, strings.NewReplacer(" ", "-", "'", "", ":", "").Replace(r.name))
		cfg.Record = func() string { return dir }
	}
	r.srv = server.NewDetached(cfg, r.net)
	teams := 2
	if r.spec.Practice || r.spec.FreeForAll || r.spec.TeamSizes[1] == 0 {
		teams = 1
	}
	first := 0 // a mode whose first team has no seats (the Tutorial: 0 and 1) seats its players on the second
	if !r.spec.Practice && r.spec.TeamSizes[0] == 0 && r.spec.TeamSizes[1] > 0 {
		teams, first = 1, 1
	}
	r.teams, r.first = teams, first
	specs := make([]gamehost.PlayerSpec, players)
	for i := range specs {
		specs[i] = gamehost.PlayerSpec{Account: uint64(i + 1), Name: string(rune('A' + i)), Team: first + i%teams, Cosmetics: r.wear}
		if r.sides {
			specs[i].Side = gamehost.SideAttack
		}
	}
	handoffs, err := call(r, func(ctx context.Context) ([]gamehost.Handoff, error) { return r.srv.CreateMatch(ctx, r.spec, specs, 7) })
	if err != nil {
		return fmt.Errorf("the match is not made: %w", err)
	}
	for i, h := range handoffs {
		g, err := newGame(specs[i].Name, specs[i].Account, 40000+i, r.s.codec, h)
		if err != nil {
			return err
		}
		r.games = append(r.games, g)
	}
	for _, g := range r.games {
		if err := r.connect(g); err != nil {
			return err
		}
	}
	return nil
}

// connect does the link's handshake: SYN, SYN|ACK, ACK.
func (r *run) connect(g *game) error {
	syn, err := g.datagram(link.SYN, link.KindControl, nil)
	if err != nil {
		return err
	}
	r.srv.HandleDatagram(syn, g.addr)
	if !r.answered(g, link.SYN|link.ACK) {
		return fmt.Errorf("%s: the server does not answer the SYN", g.name)
	}
	ack, err := g.datagram(link.ACK, link.KindControl, nil)
	if err != nil {
		return err
	}
	r.srv.HandleDatagram(ack, g.addr)
	return nil
}

// answered empties the game's inbox and reports whether a packet with all the flags was in it.
func (r *run) answered(g *game, flags uint8) bool {
	found := false
	for _, data := range r.net.take(g.addr.String()) {
		if p, ok := g.cipher.Open(data); ok && p.Flags&flags == flags {
			g.window.Accept(p.Seq) // no other packet: the game did not read it, so it must not acknowledge it
			found = true
		}
	}
	return found
}

// step runs one tick: the server's, then every game takes what it was sent and answers.
func (r *run) step() error {
	r.tick++
	r.now += server.TickSeconds
	r.net.mu.Lock()
	r.net.tick = r.tick
	r.net.mu.Unlock()
	r.srv.TickAt(r.now)
	r.track()
	for i, g := range r.games {
		if g.left {
			continue
		}
		known := len(g.Told)
		g.take(r.net, r.tick)
		for _, m := range g.Told[known:] {
			if m.ID == messages.DeathNoticeID {
				r.note("%s died, killed by %08X, %s", g.name, entityOf(m.Value["+0x7C"]), r.whereIs(i))
			}
		}
		data, err := g.answer()
		if err != nil {
			return err
		}
		r.srv.HandleDatagram(data, g.addr)
	}
	return nil
}

// whereIs says where the i-th game's body is, or was when it was last looked at.
func (r *run) whereIs(i int) string {
	if p, ok := r.placeOf(i); ok {
		return fmt.Sprintf("at (%.1f, %.1f, %.1f)", p[0], p[1], p[2])
	}
	if t := r.trails[r.games[i]]; t != nil {
		return fmt.Sprintf("last seen at (%.1f, %.1f, %.1f)", t.last[0], t.last[1], t.last[2])
	}
	return "never seen"
}

// until steps to a second of the match.
func (r *run) until(s float64) error {
	for r.seconds() < s {
		if err := r.step(); err != nil {
			return err
		}
	}
	return nil
}

// hero is a hero's GUID by his name. A name the table lacks is a mistake in the script.
func (r *run) hero(name string) uint64 {
	h, ok := r.s.deps.Heroes.Find(name)
	if !ok {
		panic(fmt.Sprintf("no hero is called %q", name))
	}
	return h.GUID
}

// pick picks a hero through the hero select screen.
func (r *run) pick(g *game, name string) {
	bag := heroselect.PickBag(r.hero(name))
	err := g.queue(messages.GameMessageID, g.pickMessage(bag))
	if err != nil {
		panic(err) // the codec does not know the message: no run is possible
	}
	if r.pickedAt == nil {
		r.pickedAt = map[*game]int{}
	}
	r.pickedAt[g] = r.tick
	r.picks = append(r.picks, heroPick{g, name, r.tick})
	r.note("%s picks %s", g.name, name)
}

// heroCommand changes the hero with the chat command (the lobby's SwitchHero call).
func (r *run) heroCommand(g *game, name string) {
	hero := r.hero(name)
	switched, err := call(r, func(ctx context.Context) (bool, error) { return r.srv.SwitchHero(ctx, g.account, hero) })
	r.commands = append(r.commands, heroCommand{tick: r.tick, pickedAt: r.pickedAt[g], game: g, hero: name, switched: switched, err: err})
	if switched {
		r.picks = append(r.picks, heroPick{g, name, r.tick})
	}
	r.note("%s asks for %s with the chat command: switched %v, error %v", g.name, name, switched, err)
}

// commandHero is the hero the script's .hero command asks for: Reaper, unless the game or another game of its team plays him,
// then the first of Moira and Genji none of them plays. A mission's story team plays each hero once (match.storyTaken): the
// pick of a teammate's hero is refused and makes no body, and Retribution's hero timer gives the second game Reaper. Not
// Cassidy: join_waits takes a Cassidy body for the one the script played Deadeye with.
func (r *run) commandHero(g *game) string {
	team := r.teamNumber(slices.Index(r.games, g))
	held := map[uint64]bool{}
	for i, o := range r.games {
		if b, ok := o.ownBody(); ok && r.teamNumber(i) == team {
			hero, _ := b.Components.Uint(heroComponent, 0)
			held[hero] = true
		}
	}
	for _, name := range []string{"Reaper", "Moira", "Genji"} {
		if !held[r.hero(name)] {
			return name
		}
	}
	return "Reaper"
}

// ping sends the game's ping: its index, and the times it was made and sent.
func (r *run) ping(g *game) {
	p := pingSent{index: uint64(len(g.pings) + 1), tick: r.tick}
	made := uint64(r.tick) * 16_000_000 // ns
	p.stamps = [2]uint64{made, made + 1000}
	if err := g.queue(messages.PingID, jamcodec.Message{"+0x78": p.index, "+0x80": []any{p.stamps[0], p.stamps[1]}}); err != nil {
		panic(err)
	}
	g.pings = append(g.pings, p)
	r.note("%s pings (%d)", g.name, p.index)
}

// leave closes the game's link, as the client does when its player goes back to the menu, and counts what it is still sent.
func (r *run) leave(g *game) error {
	fin, err := g.datagram(link.FIN|link.ACK, link.KindControl, nil)
	if err != nil {
		return err
	}
	end := &finished{game: g, tick: r.tick}
	r.srv.HandleDatagram(fin, g.addr)
	end.answered = r.answered(g, link.FIN|link.ACK)
	g.left = true
	r.note("%s leaves", g.name)
	if err := r.until(r.seconds() + 20*server.TickSeconds); err != nil {
		return err
	}
	address := g.addr.String()
	r.net.mu.Lock()
	for _, d := range r.net.log {
		if d.to == address && d.tick > end.tick {
			end.after++
		}
	}
	r.net.mu.Unlock()
	r.finished = end
	return nil
}

// press holds buttons for some ticks, from the game's next command on.
func (r *run) press(g *game, buttons, ticks int, what string) {
	for range ticks {
		g.press = append(g.press, buttons)
	}
	r.presses = append(r.presses, buttonPress{g, buttons, r.tick, ticks})
	r.note("%s presses %s for %d ticks", g.name, what, ticks)
}

// hitch makes the game's clock jump (game.hitch).
func (r *run) hitch(g *game, frames uint32) {
	g.hitch(frames)
	r.note("%s's clock jumps %d frames", g.name, frames)
}

// fillUltimate charges the ultimate with the server's own test command.
func (r *run) fillUltimate(g *game) (gamehost.Ultimate, error) {
	u, err := call(r, func(ctx context.Context) (gamehost.Ultimate, error) { return r.srv.FillUltimate(ctx, g.account, 1) })
	r.note("%s's ultimate is filled: %s %.0f of %.0f, error %v", g.name, u.Hero, u.Charge, u.Cost, err)
	return u, err
}

// enter tells the server that every game has loaded the map and, a second in, lets them send commands and pick a hero: the i-th
// name, as far as his team may play him.
func (r *run) enter(names ...string) error {
	for _, g := range r.games {
		if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
			return err
		}
	}
	if err := r.until(1); err != nil {
		return err
	}
	for i, g := range r.games {
		g.sending = true
		r.pick(g, r.heroFor(g, names[i%len(names)]))
	}
	return nil
}

const (
	playStart      = 40.0 // seconds: a hosted mode takes up to 30 s to assemble and only then lets the heroes out
	practiceStart  = 4.0
	playScriptEnds = 49.0 // seconds from the script's zero
)

// play is the script of a plain run: the games walk about and use the abilities, ultimates and hero changes whose creates and
// scripts have gone wrong before, then one leaves. Even games begin as Junkrat, odd ones as D.Va.
func (r *run) play() error {
	if err := r.enter("Junkrat", "D.Va"); err != nil {
		return err
	}
	start := playStart
	if r.spec.Practice {
		start = practiceStart
	}
	if err := r.until(start); err != nil {
		return err
	}
	mode := r.spec.ModeGUID
	world := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	r.walks = len(r.games) > 1
	if err := r.leaveSpawn(world); err != nil {
		return err
	}

	all := r.games
	var even, odd []*game
	for i, g := range r.games {
		if i%2 == 0 {
			even = append(even, g)
		} else {
			odd = append(odd, g)
		}
	}
	each := func(games []*game, do func(g *game)) func() {
		return func() {
			for _, g := range games {
				do(g)
			}
		}
	}
	pressing := func(games []*game, buttons, ticks int, what string) func() {
		return each(games, func(g *game) { r.press(g, buttons, ticks, what) })
	}
	jumping := func(frames uint32) func() { return each(all, func(g *game) { r.hitch(g, frames) }) }
	filling := func(games []*game) func() {
		return each(games, func(g *game) { _, _ = r.fillUltimate(g) }) // its note has the error
	}
	picking := func(games []*game, name string) func() {
		return each(games, func(g *game) { r.pick(g, r.heroFor(g, name)) })
	}
	acts := []struct {
		at float64 // seconds from the script's zero
		do func()
	}{
		{0, each(all, func(g *game) { g.command.Forward = 127 })},
		{0.5, pressing(all, fire, 60, "fire")},
		{1, each(all, r.ping)},
		{1.5, jumping(4)},
		{2, pressing(all, secondary, 30, "secondary fire")},
		{3, pressing(all, shift, 2, "ability 1")},
		{5, pressing(all, ability2, 2, "ability 2")},
		{7, pressing(all, jump, 2, "jump")},
		{9, filling(all)},
		{9.5, pressing(all, ultimate, 2, "the ultimate")}, // the tire; the self-destruct, which ejects the pilot
		{11, jumping(3)},
		{13, pressing(even, fire, 2, "fire (the tire goes off)")},
		{15, picking(even, deadeyeHero)},
		{17, filling(even)},
		{17.5, pressing(even, ultimate, 2, "the ultimate (Deadeye)")},
		{18, filling(odd)},
		{19.5, pressing(even, secondary, 30, "secondary fire, which cancels Deadeye")},
		{18.5, pressing(odd, ultimate, 2, "the ultimate (the mech)")},
		{22, jumping(5)},
		{24, picking(all, "Genji")},
		{27, pressing(all, shift, 2, "ability 1")},
		{29, pressing(all, ability2, 30, "ability 2")},
		{31, filling(all)},
		{31.5, pressing(all, ultimate, 2, "the ultimate")},
		{32, pressing(all, fire, 60, "fire")},
		{36, func() {
			for _, g := range even {
				r.heroCommand(g, r.commandHero(g))
			}
		}},
		{36.5, func() {
			for _, g := range odd {
				if name := r.heroFor(g, "Sombra"); name == "Sombra" {
					// The earlier screen picks already exercise hero select. This scenario needs Sombra outside spawn.
					r.heroCommand(g, name)
					r.stealthy = g
				} else {
					r.pick(g, name)
				}
			}
		}},
		{38, each(all, r.ping)},
		{40.5, func() { r.pressStealth(0) }},
		{45, func() { r.pressStealth(1) }},
	}
	zero := r.seconds()
	walkUntil := func(at float64) error {
		for r.seconds() < zero+at {
			r.stroll(world)
			if err := r.step(); err != nil {
				return err
			}
		}
		return nil
	}
	for _, act := range acts { // strictly in the list's order
		if err := walkUntil(act.at); err != nil {
			return err
		}
		act.do()
	}
	if err := walkUntil(playScriptEnds); err != nil {
		return err
	}
	if err := r.playHack(world); err != nil {
		return err
	}
	return r.leave(r.games[0])
}

// pressStealth turns the stealth on (0) or off (1) and keeps the tick.
func (r *run) pressStealth(which int) {
	if r.stealthy != nil {
		r.press(r.stealthy, shift, 2, "ability 1 (stealth)")
		r.stealthAt[which] = r.tick
	}
}

// sidesMap is where the player chooses sides: in the live session of 2026-10-16 a lone player always defended there. The
// falling player falls there too: its streets have a drop out of the world near the spawn rooms.
const sidesMap = "King's Row"

// playSides is a lone player whose saved side is attack and who then chooses to defend and to attack again.
func (r *run) playSides() error {
	g := r.games[0]
	if err := r.enter("Junkrat"); err != nil {
		return err
	}
	r.ping(g)
	if err := r.until(42); err != nil {
		return err
	}
	g.command.Forward = 127
	for _, c := range []struct {
		at   float64
		side gamehost.Side
	}{{48, gamehost.SideDefend}, {60, gamehost.SideAttack}} {
		if err := r.until(c.at); err != nil {
			return err
		}
		result, err := call(r, func(ctx context.Context) (gamehost.SideChoice, error) {
			return r.srv.ChooseSide(ctx, g.account, c.side)
		})
		r.choices = append(r.choices, choice{r.tick, c.side, result, err})
		r.note("%s chooses to %s: %+v, error %v", g.name, c.side, result, err)
	}
	if err := r.until(72); err != nil {
		return err
	}
	return r.leave(g)
}

const fallAfter = 14.0 // seconds the fall run goes on after the death: past the respawn at 10 s

// ownEntity is the game's own player entity as its client has it: the entity of the last 20302 it was told; 0 while none came.
func (g *game) ownEntity() uint32 {
	var own uint32
	for _, m := range g.Told {
		if m.ID == messages.OwnEntityID {
			own = entityOf(m.Value["+0x78"])
		}
	}
	return own
}

// pickMessage is the hero select's pick (21616: game message 1361) with its bag, addressed as the stock client addresses it:
// the client's only sender, STUStatescriptActionSendGameMessageToServer (0x904C20), names the entity of the instance that runs the node, and the hero select
// graph (0x288B) runs on the player's own entity (match/clientmsg.go). The server drops a pick addressed to any other entity.
func (g *game) pickMessage(bag []byte) jamcodec.Message {
	return jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": g.ownEntity()}, "+0x80": bag, "+0xA8": uint64(guidname.MessagePickHero), "+0xB0": 0,
	}
}

// ownBody is the body of the game's player as its client has it: the entity numbered beside its player entity (the low byte tells
// them apart) that moves.
func (g *game) ownBody() (*servertest.Seen, bool) {
	own := g.ownEntity()
	if own == 0 {
		return nil, false
	}
	var body *servertest.Seen
	for id, seen := range g.World {
		if id == own || id&^0xFF != own&^0xFF || !seen.Alive || seen.Last == nil {
			continue
		}
		// a hero change can leave the old body for some ticks: the one heard of last
		if body == nil || seen.LastTick > body.LastTick || seen.LastTick == body.LastTick && id > body.ID {
			body = seen
		}
	}
	return body, body != nil
}

// The path search's cells and what a mover may do between two of them, in metres.
const (
	pathCell     = 1.0
	pathStepUp   = 0.6
	pathStepDown = 2.0
	pathLookDown = 40.0
	pathCells    = 200_000
	pathKeepOff  = 1.6 // from a blocked place
	fallOnPath   = 1.0 // from a waypoint, at which it is reached
)

// pathSteps are the ways to the next cell. The four straight ones come first: of two ways of as many cells the search then takes the
// straighter.
var pathSteps = [...][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}}

// pathHeights are the heights over the feet at which nothing may stand between two cells.
var pathHeights = [2]float64{0.5, 1.6}

// pathToDrop is the cells' centres from the feet to the first column that leaves the world before it meets ground, and a point
// beyond it: a capsule still stands on an edge its centre has passed.
func pathToDrop(w *collision.World, feet [3]float64) ([][3]float64, bool) {
	return pathSearch(w, feet, func(x, y, z float64) bool { return dropsOut(w, x, y, z) }, 4)
}

// pathToPoint is the cells' centres from the feet to the first cell within near metres (on the ground plane) of a point, keeping
// 1.6 m off the blocked places.
func pathToPoint(w *collision.World, feet, to [3]float64, near float64, blocked ...[3]float64) ([][3]float64, bool) {
	return pathSearch(w, feet, func(x, _, z float64) bool { return math.Hypot(x-to[0], z-to[2]) <= near }, 0, blocked...)
}

// dropsOut reports whether a body that walks off at a height falls into an out-of-world solid of the map.
func dropsOut(w *collision.World, x, y, z float64) bool {
	bottom := y - pathLookDown
	if ground, ok := w.Ground(x, z, y+pathStepUp, bottom, collision.Mover); ok {
		bottom = ground.Y
	}
	for h := y - 0.5; h >= bottom; h -= 0.5 { // from under the feet: a floor inside such a solid is no drop
		if _, out := w.OutOfWorld([3]float64{x, h, z}); out {
			return true
		}
	}
	return false
}

// pathSearch looks breadth first, over the cells a mover can walk to from the feet, for the first one found takes, and is the
// cells' centres up to it. found gets the height the walker comes from, and comes before the test for ground: a goal may have no
// floor. beyond (0: none) adds a point that many of the last steps on. The path keeps off the blocked places.
func pathSearch(w *collision.World, feet [3]float64, found func(x, y, z float64) bool, beyond float64, blocked ...[3]float64) ([][3]float64, bool) {
	type cell struct{ x, z, y int } // y in tenths of a metre
	center := func(c cell) [3]float64 {
		return [3]float64{(float64(c.x) + 0.5) * pathCell, float64(c.y) / 10, (float64(c.z) + 0.5) * pathCell}
	}
	tenths := func(y float64) int { return int(math.Round(y * 10)) }
	ground, ok := w.Ground(feet[0], feet[2], feet[1]+pathStepUp, feet[1]-pathLookDown, collision.Mover)
	if !ok {
		return nil, false
	}
	start := cell{int(math.Floor(feet[0] / pathCell)), int(math.Floor(feet[2] / pathCell)), tenths(ground.Y)}
	from := map[cell]cell{start: start}
	trace := func(c cell) [][3]float64 {
		path := [][3]float64{center(c)}
		for c != start {
			c = from[c]
			path = append(path, center(c))
		}
		slices.Reverse(path)
		return path
	}
	open := []cell{start}
	for head := 0; head < len(open) && len(from) < pathCells; head++ {
		here := open[head]
		at := center(here)
		for _, step := range pathSteps {
			next := cell{here.x + step[0], here.z + step[1], here.y}
			to := center(next)
			if slices.ContainsFunc(blocked, func(b [3]float64) bool { return math.Hypot(b[0]-to[0], b[2]-to[2]) < pathKeepOff }) {
				continue
			}
			length := math.Hypot(to[0]-at[0], to[2]-at[2])
			along := [3]float64{(to[0] - at[0]) / length, 0, (to[2] - at[2]) / length}
			if slices.ContainsFunc(pathHeights[:], func(h float64) bool {
				_, _, hit := w.RayHit([3]float64{at[0], at[1] + h, at[2]}, along, length, collision.Mover, nil)
				return hit
			}) {
				continue
			}
			if found(to[0], at[1], to[2]) {
				path := append(trace(here), to)
				if beyond > 0 {
					path = append(path, [3]float64{to[0] + (to[0]-at[0])*beyond, to[1], to[2] + (to[2]-at[2])*beyond})
				}
				return path, true
			}
			floor, ok := w.Ground(to[0], to[2], at[1]+pathStepUp, at[1]-pathStepDown, collision.Mover)
			if !ok {
				continue
			}
			next.y = tenths(floor.Y)
			if _, known := from[next]; known {
				continue
			}
			from[next] = here
			open = append(open, next)
		}
	}
	return nil, false
}

// playFall is a player who walks off the map while another watches. He is steered by where the other's client has his body, since
// his own predicts it.
func (r *run) playFall() error {
	falling, watching := r.games[0], r.games[1]
	if err := r.enter("Junkrat"); err != nil {
		return err
	}
	for _, g := range r.games {
		r.ping(g)
	}
	if err := r.until(42); err != nil {
		return err
	}
	mode := r.spec.ModeGUID
	world := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	var path [][3]float64
	next := 0
	told := len(falling.Told)
	for end := r.seconds() + 90; r.fell == 0; {
		if r.seconds() >= end {
			return fmt.Errorf("%s walked for 90 s and did not die", falling.name)
		}
		if place, ok := r.placeOf(0); ok {
			if path == nil {
				if path, ok = pathToDrop(world, place); !ok {
					return fmt.Errorf("no way out of the map from (%.1f, %.1f, %.1f)", place[0], place[1], place[2])
				}
				r.note("%s walks %d m to a drop at (%.1f, %.1f, %.1f)", falling.name, len(path), path[len(path)-2][0], path[len(path)-2][1], path[len(path)-2][2])
			}
			falling.command.Yaw, falling.command.Forward = followPath(path, &next, place), 127
		}
		if body, ok := falling.ownBody(); ok {
			r.dead = body.ID
		}
		if err := r.step(); err != nil {
			return err
		}
		for _, m := range falling.Told[told:] {
			if m.ID == messages.DeathNoticeID {
				r.fell = r.tick
			}
		}
		told = len(falling.Told)
	}
	falling.command = servertest.Command{Yaw: falling.command.Yaw}
	if err := r.until(r.seconds() + fallAfter); err != nil {
		return err
	}
	return r.leave(watching)
}

// installFile is what tells that a file of the install was written.
type installFile struct {
	size     int64
	modified time.Time
}

// installFiles are the files under the install's root, by their slash path from it. The check must leave them as they are.
func installFiles(t *testing.T) map[string]installFile {
	t.Helper()
	root, err := casc.GameRoot(gamedatatest.Game(t))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]installFile{}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() == "shmem" { // CASC's shared-memory file: every start of the game rewrites it, so a game run alongside is no change of ours
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(name)] = installFile{info.Size(), info.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// checkInstallUnchanged compares the install with what it was before the runs and adds the result to the summary in dir.
func checkInstallUnchanged(t *testing.T, before map[string]installFile, dir string) {
	t.Helper()
	after := installFiles(t)
	var gone, changed, added []string
	for name, was := range before {
		is, ok := after[name]
		switch {
		case !ok:
			gone = append(gone, "gone: "+name)
		case is.size != was.size || !is.modified.Equal(was.modified):
			changed = append(changed, fmt.Sprintf("changed: %s (%d bytes of %v, was %d of %v)", name, is.size, is.modified, was.size, was.modified))
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			added = append(added, "new: "+name)
		}
	}
	var all []string
	for _, names := range [][]string{gone, changed, added} {
		sort.Strings(names)
		all = append(all, names...)
	}
	line := fmt.Sprintf("install_unchanged: %d gone, %d changed, %d new of %d files", len(gone), len(changed), len(added), len(before))
	if len(all) > 0 {
		line += ": " + strings.Join(all[:min(len(all), 20)], "; ")
	}
	t.Log(line)
	f, err := os.OpenFile(filepath.Join(dir, "summary.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Error(err)
	}
	if len(all) > 0 {
		t.Errorf("the install was written during the runs. The check only reads it, so something else did: a game client, the launcher or a storage patch.\n%s",
			strings.Join(all, "\n"))
	}
}

// payloadMode begins the names of the runs whose payload is pushed.
const payloadMode = "Escort on "

// payloadPush is how long the payload is pushed: past its first checkpoint, 86 m along the route.
const payloadPush = 90.0

// playPayload has both players walk with the payload.
func (r *run) playPayload() error {
	if err := r.enter("Junkrat"); err != nil {
		return err
	}
	if err := r.until(42); err != nil {
		return err
	}
	bars := r.payloads()
	if len(bars) == 0 {
		return fmt.Errorf("%s has no payload", r.name)
	}
	cart := bars[0].object
	left, err := call(r, func(ctx context.Context) (gamehost.PhaseTime, error) {
		return r.srv.SetRemainingTime(ctx, r.games[0].account, 1)
	})
	r.note("the setup's timer is set to 1 s: %+v, error %v", left, err)
	if err != nil {
		return err
	}
	if err := r.until(r.seconds() + 3); err != nil {
		return err
	}
	mode := r.spec.ModeGUID
	world := r.s.deps.Collision.WorldFor(r.spec.MapGUID, r.name, true, &mode)
	type walk struct {
		path [][3]float64
		next int
	}
	walks := make([]walk, len(r.games))
	began := r.tick
	for end := r.seconds() + payloadPush; r.seconds() < end; {
		for i, g := range r.games {
			place, ok := r.placeOf(i)
			if !ok {
				continue
			}
			to := cart.Position
			if seen := g.World[cart.Entity()]; seen != nil && seen.Last != nil {
				to = seen.Last.Position
			}
			if groundDistance(place, to) < 3 {
				g.command = servertest.Command{Yaw: g.command.Yaw}
				continue
			}
			w := &walks[i]
			if w.path == nil || (r.tick-began)%250 == 0 {
				found, ok := pathToPoint(world, place, to, 1.5)
				if !ok {
					continue // on along the path it has
				}
				w.path, w.next = found, 0
			}
			g.command.Yaw, g.command.Forward = followPath(w.path, &w.next, place), 127
		}
		if err := r.step(); err != nil {
			return err
		}
	}
	return nil
}

// recordEnv names the folder each run is recorded into as a session (server.Config.Record), in a folder of its own.
const recordEnv = "OPENWATCH_E2E_RECORD"

// TestEndToEnd plays every hosted mode and the runs with a script of their own, and judges all that was sent.
func TestEndToEnd(t *testing.T) {
	s := load(t)
	runs := hostedRuns(t, s)
	plain := slices.Clone(runs)
	onKingsRow := func(name string) bool { return strings.HasSuffix(name, " on "+sidesMap) }
	for _, extra := range []struct {
		suffix string
		base   func(name string) bool
		mark   func(h *hosted)
	}{
		{", one player choosing sides", onKingsRow, func(h *hosted) { h.sides = true }},
		{", a player falling", onKingsRow, func(h *hosted) { h.fall = true }},
		{", pushing the payload", func(name string) bool { return strings.HasPrefix(name, payloadMode) }, func(h *hosted) { h.payload = true }},
		{", pushing each other", func(name string) bool { return strings.HasPrefix(name, mechanismsMode+" on ") }, func(h *hosted) { h.mechanisms = true }},
	} {
		i := slices.IndexFunc(plain, func(h hosted) bool { return extra.base(h.name) })
		if i < 0 {
			t.Errorf("no hosted mode to play the run %q in", extra.suffix)
			continue
		}
		h := plain[i]
		h.name += extra.suffix
		extra.mark(&h)
		runs = append(runs, h)
	}
	for i := range runs {
		runs[i].mission = cooperative(runs[i].spec)
	}
	if only := os.Getenv("OPENWATCH_E2E_ONLY"); only != "" { // one run by itself: a part of its name
		names := make([]string, len(runs))
		for i, h := range runs {
			names[i] = h.name
		}
		runs = slices.DeleteFunc(runs, func(h hosted) bool { return !strings.Contains(h.name, only) })
		if len(runs) == 0 { // a filter that runs nothing must not pass as a run
			t.Fatalf("OPENWATCH_E2E_ONLY=%q names no run; the runs: %s", only, strings.Join(names, "; "))
		}
	}
	dir := reportDir(t)
	before := installFiles(t)
	defs := newDefinitions(t, s)
	reports := make([]*report, len(runs))
	slots := make(chan struct{}, 4) // each match holds some hundred MB
	var playing sync.WaitGroup
	for i, h := range runs {
		playing.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			players := 2
			if h.spec.Practice || h.sides || (!h.spec.FreeForAll && h.spec.TeamSizes[0]+h.spec.TeamSizes[1] == 1) {
				players = 1
			}
			r := &run{hosted: h, s: s}
			var err error
			func() {
				defer func() {
					if p := recover(); p != nil {
						err = fmt.Errorf("the run panicked: %v", p)
					}
				}()
				err = r.begin(players)
				switch {
				case err == nil && h.sides:
					err = r.playSides()
				case err == nil && h.fall:
					err = r.playFall()
				case err == nil && h.payload:
					err = r.playPayload()
				case err == nil && h.mechanisms:
					err = r.playMechanisms()
				case err == nil && h.mission:
					err = r.playMission()
				case err == nil:
					err = r.play()
				}
			}()
			if r.srv != nil {
				r.srv.EndRecordings()
			}
			// Wait for the replay even if the detached server has dropped the match.
			if r.replay != nil {
				r.replay.EndReplay(3 * time.Second)
			}
			if out := os.Getenv("OPENWATCH_E2E_LOG"); out != "" && r.log != nil {
				r.log.mu.Lock()
				_ = os.WriteFile(out, []byte(strings.Join(r.log.lines, "\n")), 0o644)
				r.log.mu.Unlock()
			}
			reports[i] = &report{run: r, err: err}
		})
	}
	playing.Wait()
	sort.Slice(reports, func(i, j int) bool { return reports[i].name < reports[j].name })
	for _, rep := range reports {
		rep.check(defs)
	}
	summary := writeReports(t, dir, reports)
	for _, rep := range reports {
		if !rep.passed() {
			t.Errorf("%s: %s", rep.name, rep.firstFailure())
		}
	}
	t.Logf("reports in %s\n%s", dir, summary)
	checkInstallUnchanged(t, before, dir)
}
