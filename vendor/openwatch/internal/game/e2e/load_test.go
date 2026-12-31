// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/link"
	"openwatch/internal/game/match"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// The load run: LOAD_MATCHES matches of twelve players over a real socket in real time, each player a game that acknowledges and
// sends commands as a client does. After a warm-up they all stand together and fight: fire, abilities, ultimates, hero swaps. The
// server's own window lines say what its ticks cost; the games say how evenly their frames arrived. It only measures, and runs only
// when asked (the figures depend on the machine).
//
//	LOAD_MATCHES=4 LOAD_SECONDS=60 LOAD_PING_MS=40 LOAD_JITTER_MS=5 LOAD_LOSS=0.01 go test ./internal/game/e2e -run '^TestLoadMatches$' -v -timeout 30m
var loadHeroes = []string{"Soldier: 76", "Tracer", "Genji", "Widowmaker", "Reinhardt", "Mercy", "Pharah", "Reaper", "Winston", "Lúcio", "Hanzo", "Mei"}

// loadSwaps are heroes the players swap to during the fight: the first time a hero is used is a cost of its own.
var loadSwaps = []string{"Symmetra", "Torbjörn", "Bastion", "Junkrat", "Moira", "Zarya", "Ana", "D.Va"}

const loadWarmup = 45 * time.Second

// playersPer is how many players each match has: LOAD_PLAYERS, or a full match.
var playersPer = func() int {
	if n, err := strconv.Atoi(os.Getenv("LOAD_PLAYERS")); err == nil && n >= 2 {
		return n
	}
	return 12
}()

type loadOptions struct {
	matches int
	seconds float64
	ping    time.Duration
	jitter  time.Duration
	loss    float64
	// spike is the chance per datagram that the link stalls for spikeFor, as a Wi-Fi link does: what is sent meanwhile arrives after it.
	spike    float64
	spikeFor time.Duration
}

func loadOptionsOf(t *testing.T) loadOptions {
	matches, _ := strconv.Atoi(os.Getenv("LOAD_MATCHES"))
	if matches <= 0 {
		t.Skip("LOAD_MATCHES unset")
	}
	number := func(name string, or float64) float64 {
		if v, err := strconv.ParseFloat(os.Getenv(name), 64); err == nil {
			return v
		}
		return or
	}
	return loadOptions{
		matches: matches, seconds: number("LOAD_SECONDS", 60),
		ping:   time.Duration(number("LOAD_PING_MS", 0) * float64(time.Millisecond)),
		jitter: time.Duration(number("LOAD_JITTER_MS", 0) * float64(time.Millisecond)),
		loss:   number("LOAD_LOSS", 0),
	}
}

// loadLog prints the server's lines about its ticks, and warnings, as they come, and keeps the tick lines.
type loadLog struct {
	mu    sync.Mutex
	ticks []string
	warns atomic.Int64
}

func (l *loadLog) Infof(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if strings.Contains(line, "goroutines waited for a thread") { // the process's window: what the capacity guard reads (admit)
		fmt.Printf("%.1f %s\n", loadStamp(), line)
	}
	if strings.Contains(line, " ticks in ") {
		fmt.Printf("%.1f %s\n", loadStamp(), line)
		l.mu.Lock()
		l.ticks = append(l.ticks, line)
		l.mu.Unlock()
	}
}

func (l *loadLog) Warnf(format string, args ...any) {
	if l.warns.Add(1) <= 12 {
		fmt.Println("WARN " + fmt.Sprintf(format, args...)) // whole: a panic's line ends in its stack
	}
}

// loadGame is one player's game on its own socket.
type loadGame struct {
	*game
	conn    *net.UDPConn
	rng     *rand.Rand
	lead    uint32 // how many frames its commands lead, as a client's do with its round trip
	opts    loadOptions
	bytes   int   // of the frames it was sent
	repeats int   // answers that have repeated its reliable messages
	takeErr error // the first frame it could not read
	parse   bool  // this game reads whole frames (where its body is, deaths); the others only their number
	mu      sync.Mutex
	gaps    []time.Duration
	last    time.Time
	stalled time.Time // the link's stall ends then
	frames  int
	deaths  int
	place   [3]float64
	placed  bool
}

// forget drops what the game keeps of the past that a load run never reads: each entity's statescript chunks, shots and projectile
// states (the e2e rules read them, servertest.View keeps them for those), and the commands sent but the last commandWindow, which
// are all answer sends again. Kept, a 40-minute load run of 4 matches held 2.3 GB of them, and the run's GC thrash looked like the
// server's.
func (g *loadGame) forget() {
	for _, s := range g.World {
		s.Chunks, s.Shots, s.States = nil, nil, nil
	}
	if n := len(g.sent); n > commandWindow {
		g.sent = slices.Clone(g.sent[n-commandWindow:])
	}
	g.ran = nil
}

func (g *loadGame) write(data []byte) {
	if g.opts.loss > 0 && g.rng.Float64() < g.opts.loss {
		return
	}
	delay := g.opts.ping
	if g.opts.jitter > 0 {
		delay += time.Duration(g.rng.Int63n(int64(g.opts.jitter)))
	}
	if g.opts.spike > 0 {
		now := time.Now()
		if now.After(g.stalled) && g.rng.Float64() < g.opts.spike {
			g.stalled = now.Add(g.opts.spikeFor)
		}
		if g.stalled.After(now) {
			delay += g.stalled.Sub(now)
		}
	}
	if delay <= 0 {
		g.conn.Write(data)
		return
	}
	time.AfterFunc(delay, func() { g.conn.Write(data) })
}

// handshake is SYN, the server's SYN|ACK, ACK.
func (g *loadGame) handshake() error {
	buf := make([]byte, 64<<10)
	for try := 0; try < 50; try++ {
		syn, err := g.datagram(link.SYN, link.KindControl, nil)
		if err != nil {
			return err
		}
		g.conn.Write(syn)
		g.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, err := g.conn.Read(buf)
		if err != nil {
			continue
		}
		if p, ok := g.cipher.Open(buf[:n]); ok && p.Flags&(link.SYN|link.ACK) == link.SYN|link.ACK {
			g.window.Accept(p.Seq)
			ack, err := g.datagram(link.ACK, link.KindControl, nil)
			if err != nil {
				return err
			}
			g.conn.Write(ack)
			return nil
		}
	}
	return fmt.Errorf("%s: no SYN|ACK", g.name)
}

// play takes frames until stop, answering each as a client does. script runs before each answer, in this goroutine, as all of the
// game's own state is this goroutine's.
func (g *loadGame) play(stop <-chan struct{}, script func(g *loadGame, tick uint32)) {
	buf := make([]byte, 64<<10)
	for {
		select {
		case <-stop:
			return
		default:
		}
		g.conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, err := g.conn.Read(buf)
		if err != nil {
			continue
		}
		if g.opts.loss > 0 && g.rng.Float64() < g.opts.loss {
			continue
		}
		p, ok := g.cipher.Open(buf[:n])
		if !ok {
			continue
		}
		g.window.Accept(p.Seq)
		if p.Kind != link.KindFrame || len(p.Payload) == 0 {
			continue
		}
		now := time.Now()
		g.mu.Lock()
		if !g.last.IsZero() {
			g.gaps = append(g.gaps, now.Sub(g.last))
		}
		g.last = now
		g.frames++
		if g.frames%1024 == 0 {
			g.forget()
		}
		g.bytes += len(p.Payload)
		if g.parse {
			taken := len(g.Told)
			f, err := g.Take(p.Payload)
			if err != nil && g.takeErr == nil {
				g.takeErr = err
			}
			if err == nil {
				_ = f
				for _, m := range g.Told[taken:] {
					if m.ID == messages.DeathNoticeID {
						g.deaths++
					}
				}
				if own, ok := g.ownBody(); ok && own.Last != nil {
					g.place, g.placed = own.Last.Position, true
				}
			}
		} else {
			g.Tick = uint32(bits.NewReader(p.Payload).VarA())
		}
		g.mu.Unlock()
		script(g, g.Tick)
		data, err := g.answerLeading()
		if err == nil {
			g.write(data)
		}
	}
}

// answerLeading is answer with the frames its round trip makes the client's commands lead by.
func (g *loadGame) answerLeading() ([]byte, error) {
	tick := g.Tick
	g.Tick = tick + g.lead
	defer func() { g.Tick = tick }()
	// A client sends its reliable messages again until they are acknowledged; the server takes each once. Sent once, a game's map
	// loaded and hero pick could be lost for good: after the wait for the other matches' setup a game answers its buffered frames
	// within milliseconds, the jitter reorders those answers, and the link drops what comes behind a newer datagram.
	if g.repeats < loadRepeats {
		g.repeats++
		waiting := g.waiting
		defer func() { g.waiting = waiting }()
	}
	return g.answer()
}

// loadRepeats is how many answers repeat a game's first messages, which is all the reliable messages it sends.
const loadRepeats = 64

func TestLoadMatches(t *testing.T) {
	opts := loadOptionsOf(t)
	s := load(t)
	var h *hosted
	want := os.Getenv("LOAD_RUN")
	if want == "" {
		want = "Hybrid on King's Row"
	}
	for _, x := range hostedRuns(t, s) {
		if x.name == want {
			h = &x
			break
		}
	}
	if h == nil {
		t.Fatalf("no run named %q", want)
	}
	mode := h.spec.ModeGUID
	s.deps.Collision.WorldFor(h.spec.MapGUID, h.name, true, &mode)
	log := &loadLog{}
	deps := *s.deps
	deps.Log = quiet{}
	staller := &loadStaller{make: match.NewFactory(&deps).NewMatch}
	srv := server.New(server.Config{Messages: s.codec, Log: log, NewMatch: staller.newMatch, ClockSteering: true, WarmUp: func() {
		deps.Graphs.DecodeAll()
		statescript.PrepareSites(deps.Graphs)
		driver.PrepareGraphs(deps.Graphs, deps.Encoder)
	},
		GCBetweenTicks: func() bool { return os.Getenv(server.EnvGCBetweenTicks) != "off" }, // as the host sets it (internal/app/game.go)
		GCClock:        func() bool { return os.Getenv(server.EnvGCClock) != "off" },
		MatchCaches:    func() bool { return os.Getenv(server.EnvMatchCaches) != "off" },
		HostPlays:      func() bool { return os.Getenv(server.EnvHostPlays) == "on" },
		Capacity:       server.Capacity{Cores: 1 << 20}}) // it measures what the limit comes from, past it too
	if err := server.FineClock(); err != nil {
		t.Log("the clock stays coarse:", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	go func() {
		for range srv.Events() {
		}
	}()
	ctx := context.Background()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var matches [][]*loadGame
	var makes []time.Duration
	var ids []gamehost.MatchID
	lead := uint32((opts.ping+opts.jitter/2)/(16*time.Millisecond)) + 1
	for m := 0; m < opts.matches; m++ {
		specs := make([]gamehost.PlayerSpec, playersPer)
		for i := range specs {
			specs[i] = gamehost.PlayerSpec{Account: uint64((m+1)*100 + i), Name: fmt.Sprintf("M%dP%d", m, i), Team: i % 2}
		}
		began := time.Now()
		handoffs, err := srv.CreateMatch(ctx, h.spec, specs, 0)
		if err != nil {
			t.Fatalf("match %d: %v", m, err)
		}
		makes = append(makes, time.Since(began))
		ids = append(ids, handoffs[0].Match)
		var games []*loadGame
		for i, handoff := range handoffs {
			inner, err := newGame(specs[i].Name, specs[i].Account, 0, s.codec, handoff)
			if err != nil {
				t.Fatal(err)
			}
			conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, byte(1+m), 1)}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: srv.Port()}) // one source IP a match: the per-IP packet budget (server/budget.go) holds one match, not a run
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			g := &loadGame{game: inner, conn: conn, rng: rand.New(rand.NewSource(int64(specs[i].Account))), lead: lead, opts: opts, parse: i == 0}
			if err := g.handshake(); err != nil {
				t.Fatal(err)
			}
			if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
				t.Fatal(err)
			}
			games = append(games, g)
		}
		matches = append(matches, games)
	}
	t.Logf("%d matches made, each took %v", opts.matches, makes)
	fight := atomic.Bool{}
	began := time.Now()
	for _, games := range matches {
		for i, g := range games {
			hero, ok := s.deps.Heroes.Find(loadHeroes[i%len(loadHeroes)])
			if !ok {
				t.Fatalf("no hero %s", loadHeroes[i%len(loadHeroes)])
			}
			g.sending = true
			if err := g.queue(messages.GameMessageID, g.pickMessage(heroselect.PickBag(hero.GUID))); err != nil {
				t.Fatal(err)
			}
			wg.Add(1)
			go func(g *loadGame, i int) {
				defer wg.Done()
				g.play(stop, func(g *loadGame, tick uint32) { g.fightScript(i, tick, fight.Load()) })
			}(g, i)
		}
	}
	// the phases are hurried along so that the warm-up ends in the round
	calls := loadCalls{}
	setPhases := func(name string, seconds float64) {
		for _, games := range matches {
			calls.timed(name, func() error {
				_, err := srv.SetRemainingTime(ctx, games[0].account, seconds)
				return err
			})
		}
	}
	// The setup is cut short once, and from then on the round is kept long: cut short again and again, the phases run to the match's end.
	time.Sleep(10 * time.Second)
	setPhases("end the setup", 1)
	for time.Since(began) < loadWarmup {
		time.Sleep(5 * time.Second)
		setPhases("keep the round", 3600)
	}
	// Each game's hero pick spawns no body in this run (2026-11-25, on main too: a body came only with the swap below, one player
	// each 5 s, and the first game's never), so every player is given its hero as an admin swap does: a fight of twelve bodies.
	for _, games := range matches {
		for i, g := range games {
			hero, _ := s.deps.Heroes.Find(loadHeroes[i%len(loadHeroes)])
			calls.timed("spawn", func() error {
				_, err := srv.SwitchHero(ctx, g.account, hero.GUID)
				return err
			})
		}
	}
	fight.Store(true)
	loadMark("fight")
	t.Log("the fight begins")
	loadWatchMemory(stop, &wg)
	loadDisturb(t, srv, staller, h.spec, ids, stop, &wg)
	end := time.Now().Add(time.Duration(opts.seconds * float64(time.Second)))
	for _, games := range matches {
		for _, g := range games {
			g.mu.Lock()
			g.gaps = g.gaps[:0]
			g.mu.Unlock()
		}
	}
	round := 0
	calm := os.Getenv("LOAD_CALM") != "" // walk and fire where they are: no gathering, no ultimates, no swaps
	// LOAD_EVENTS_EVERY is how many 5 s rounds a player's ultimate fill and a match's hero swap come apart (1, the default: every
	// round, every player). The players' fills take turns, so 12 is a fight's pace: an ultimate a minute each, one every 5 s a match.
	eventsEvery, _ := strconv.Atoi(os.Getenv("LOAD_EVENTS_EVERY"))
	eventsEvery = max(1, eventsEvery)
	loadCalm.Store(calm)
	for time.Now().Before(end) {
		if calm {
			time.Sleep(time.Second)
			continue
		}
		// Where each live body is, as the server has it: the first game's own client predicts its body and gets no movement record of
		// it, so its game never knew the place (every load run until 2026-11-25 gathered nobody).
		bodies := map[uint64][3]float64{}
		if snaps, err := srv.Snapshot(ctx); err == nil {
			for _, snap := range snaps {
				for _, b := range snap.Bodies {
					if b.Kind == gamehost.BodyPlayer && b.Alive && b.Account != 0 {
						bodies[b.Account] = b.Position
					}
				}
			}
		}
		for number, games := range matches {
			place, placed := bodies[games[0].account]
			for i, g := range games {
				if placed {
					offset := [3]float64{float64(i%4) * 1.5, 0.2, float64(i/4) * 1.5}
					calls.timed(fmt.Sprintf("teleport in match %d", number), func() error {
						return srv.Teleport(ctx, g.account, [3]float64{place[0] + offset[0], place[1] + offset[1], place[2] + offset[2]})
					})
				} else {
					calls.timed(fmt.Sprintf("teleport in match %d", number), func() error { return fmt.Errorf("the first game's body is dead or not placed") })
				}
				if (round+i)%eventsEvery != 0 {
					continue
				}
				calls.timed(fmt.Sprintf("fill in match %d", number), func() error {
					_, err := srv.FillUltimate(ctx, g.account, 1)
					return err
				})
			}
			if round%eventsEvery != 0 {
				continue
			}
			hero, ok := s.deps.Heroes.Find(loadSwaps[round%len(loadSwaps)])
			if !ok {
				t.Errorf("no hero %s", loadSwaps[round%len(loadSwaps)])
				continue
			}
			swapper := games[1+round%(playersPer-1)]
			calls.timed("swap "+loadSwaps[round%len(loadSwaps)], func() error {
				_, err := srv.SwitchHero(ctx, swapper.account, hero.GUID)
				return err
			})
		}
		round++
		time.Sleep(5 * time.Second)
	}
	close(stop)
	wg.Wait()
	for _, name := range slices.Sorted(maps.Keys(calls)) {
		c := calls[name]
		t.Logf("call %s: %d, slowest %v, errors %d (%s)", name, c.count, c.slowest, c.failed, c.last)
	}
	// only one game per match reads its frames; the host's answer tells of the others' deaths
	sawDead := false
	for _, c := range calls {
		sawDead = sawDead || c.dead > 0
	}
	loadReport(t, matches, log, sawDead)
}

// loadCalls are the host calls the run made: each runs on the server goroutine, so a slow one delays the ticks.
type loadCalls map[string]*loadCall

type loadCall struct {
	count, failed, dead int
	slowest             time.Duration
	last                string
}

func (c loadCalls) timed(name string, f func() error) {
	found := c[name]
	if found == nil {
		found = &loadCall{}
		c[name] = found
	}
	began := time.Now()
	err := f()
	found.slowest = max(found.slowest, time.Since(began))
	found.count++
	if err != nil {
		found.failed++
		found.last = err.Error()
		if errors.Is(err, gamehost.ErrDead) {
			found.dead++
		}
	}
}

var loadCalm atomic.Bool

// loadNoUlt leaves the ultimate out of fightScript (PERF_FIGHT_ULTS=off).
var loadNoUlt atomic.Bool

// fightScript turns and fires, and in the fight goes through the abilities and the ultimate, each player at a time of its own.
func (g *loadGame) fightScript(i int, tick uint32, fighting bool) {
	if !fighting {
		return
	}
	g.command.Yaw += 400
	if len(g.press) > 0 {
		return
	}
	if loadCalm.Load() {
		g.command.Forward = 127
		g.press = []int{fire}
		return
	}
	at := (int(tick) + i*37) % 500
	switch {
	case at%2 == 0:
		g.press = []int{fire}
	case at == 101:
		g.press = []int{secondary, secondary}
	case at == 201:
		g.press = []int{shift, shift}
	case at == 301:
		g.press = []int{ability2, ability2}
	case at == 401 && !loadNoUlt.Load():
		g.press = []int{ultimate, ultimate}
	case at == 451:
		g.press = []int{jump}
	}
}

func loadReport(t *testing.T, matches [][]*loadGame, log *loadLog, sawDead bool) {
	var gaps []time.Duration
	deaths, frames := 0, 0
	for m, games := range matches {
		mine, sent := 0, 0
		for _, g := range games {
			g.mu.Lock()
			mine, sent = mine+g.frames, sent+g.bytes
			g.mu.Unlock()
		}
		first := games[0]
		first.mu.Lock()
		t.Logf("match %d: %d frames of %d KB; its first game's body at %v (known %v), %d told, first unread frame: %v", m, mine, sent/1024, first.place, first.placed, len(first.Told), first.takeErr)
		first.mu.Unlock()
		for _, g := range games {
			g.mu.Lock()
			gaps = append(gaps, g.gaps...)
			deaths += g.deaths
			frames += g.frames
			g.mu.Unlock()
		}
	}
	slices.Sort(gaps)
	if len(gaps) == 0 {
		t.Fatal("no frames arrived in the fight: this measures nothing")
	}
	at := func(share float64) time.Duration { return gaps[min(int(float64(len(gaps))*share), len(gaps)-1)] }
	t.Logf("games: %d frames; between frames p50 %v, p99 %v, p99.9 %v, most %v; %d deaths seen by the games that read them; %d warnings in the server's log",
		frames, at(0.5), at(0.99), at(0.999), gaps[len(gaps)-1], deaths, log.warns.Load())
	if deaths == 0 && !sawDead && !loadCalm.Load() {
		t.Errorf("no player died: the fight did not happen, so its figures say little")
	}
}
