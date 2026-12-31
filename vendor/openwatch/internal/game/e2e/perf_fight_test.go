// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/server"
	"openwatch/internal/game/statescript"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// TestPerfFight plays the load run's teamfight (load_test.go) offline: one full match on one goroutine, the run's clock, a seeded
// round trip of 2 to 5 ticks by player and seeded 1% loss. It costs the same on every run bar the machine, so two builds compare by their tick time, and
// it answers a checksum of every byte each game was sent, per PERF_FIGHT_STEP seconds: a change that should not change behaviour must
// leave it as it was. PERF_FIGHT is the seconds of fight; unset, the test skips. PERF_FIGHT_PACE=on paces the ticks as the server
// does, and PERF_FIGHT_GC=between starts the collections between them (server.Config.GCBetweenTicks).
func TestPerfFight(t *testing.T) {
	seconds, _ := strconv.ParseFloat(os.Getenv("PERF_FIGHT"), 64)
	if seconds <= 0 {
		t.Skip("PERF_FIGHT unset")
	}
	const (
		warmup = 45.0
		loss   = 0.01
		step   = 5.0
	)
	s := load(t)
	s.deps.Settings.VoiceSeed = 0x60D
	if os.Getenv("PERF_FIGHT_REPLAYS") == "off" { // the same fight without the whole match's recording (match/replay.go)
		s.deps.ReplaysDir = ""
	}
	if os.Getenv("PERF_FIGHT_INPUTS") == "on" { // with the input recording a live server writes (match/inputrec.go)
		s.deps.InputsDir = t.TempDir()
	}
	if sw := os.Getenv("PERF_FIGHT_SWITCHES"); sw != "" { // NAME=VALUE,...: the fight under the server's switches, an A/B the sums judge
		set, settings := map[string]string{}, s.deps.Settings.Body
		for _, kv := range strings.Split(sw, ",") {
			name, value, _ := strings.Cut(kv, "=")
			set[name] = value
		}
		s.deps.Settings.Body = bodyscript.NewSettings(func(name string) string {
			if v, ok := set[name]; ok {
				return v
			}
			return settings.Text(name)
		})
	}
	if os.Getenv("PERF_FIGHT_ULTS") == "off" { // the same fight with no ultimate pressed: what the ultimates cost (a game of its own: other sums)
		loadNoUlt.Store(true)
		defer loadNoUlt.Store(false)
	}
	// every graph decoded first, as the game server's Start does (server.Config.WarmUp) before its port opens: the detached server
	// starts none, and the first hero a swap brings decoded its graphs inside a tick
	s.deps.Graphs.DecodeAll()
	statescript.PrepareSites(s.deps.Graphs)
	driver.PrepareGraphs(s.deps.Graphs, s.deps.Encoder)
	var h *hosted
	for _, x := range hostedRuns(t, s) {
		if x.name == "Hybrid on King's Row" {
			h = &x
			break
		}
	}
	if h == nil {
		t.Fatal("no King's Row run")
	}
	r := &run{hosted: *h, s: s}
	if err := r.begin(playersPer); err != nil {
		t.Fatal(err)
	}
	if r.replay != nil {
		t.Cleanup(func() { r.replay.EndReplay(3 * time.Second) })
	}
	games := make([]*loadGame, len(r.games))
	for i, g := range r.games {
		games[i] = &loadGame{game: g, rng: rand.New(rand.NewSource(int64(g.account))), lead: uint32(2+i%4) + 1, parse: i == 0}
		if err := g.queue(messages.MapLoadedID, jamcodec.Message{}); err != nil {
			t.Fatal(err)
		}
	}
	type answer struct {
		at   int
		data []byte
	}
	flying := make([][]answer, len(games))
	// PERF_FREEZE=N,AT,SECONDS: the first N games' datagrams to the server are held from AT seconds into the fight for SECONDS, then
	// come at once, as after a network that stalled and let go (the test server's 2026-11-24 bursts of 67 to 256 datagrams)
	var freeze struct{ games, from, to int }
	if f := strings.Split(os.Getenv("PERF_FREEZE"), ","); len(f) == 3 {
		n, _ := strconv.Atoi(f[0])
		at, _ := strconv.ParseFloat(f[1], 64)
		dur, _ := strconv.ParseFloat(f[2], 64)
		freeze.games, freeze.from = n, int(at/server.TickSeconds)
		freeze.to = freeze.from + int(dur/server.TickSeconds)
	}
	sum := fnv.New64a()
	var sums []uint64
	var work, swaps, all []time.Duration
	sent := 0
	fighting := false
	pace := os.Getenv("PERF_FIGHT_PACE") == "on" // each tick on the interval as the game server's, the rest of it idle: not back to back
	// PERF_FIGHT_PROFILE=DIR:TICK,...: a CPU profile at 1000 Hz of each named tick of the fight alone (its TickAt), DIR/tickN.prof: a
	// slow tick against its neighbours. The fight is the same on every run, so the profiles of several runs add up (pprof -add).
	profiled := map[int]string{}
	if spec := os.Getenv("PERF_FIGHT_PROFILE"); strings.LastIndex(spec, ":") > 0 {
		at := strings.LastIndex(spec, ":") // the last: a Windows path has one of its own
		dir, ticks := spec[:at], spec[at+1:]
		for _, f := range strings.Split(ticks, ",") {
			if n, err := strconv.Atoi(f); err == nil {
				profiled[n] = filepath.Join(dir, fmt.Sprintf("tick%d.prof", n))
			}
		}
	}
	tick := func() {
		if pace {
			due := time.Now().Add(time.Duration(server.TickSeconds * float64(time.Second)))
			defer func() {
				// a collection starts only with the next tick 9 ms or more away, as the game server's runners do (server.gcRoom): a
				// tick that ran long leaves none, and a collection started then marked through the whole next tick (2026-12-19: the
				// Play of the Game's cut of 17 ms, then a mark of 21 ms under a tick of 26 ms)
				if time.Until(due) >= 9*time.Millisecond {
					r.srv.Idle()
				}
				time.Sleep(time.Until(due))
			}()
		}
		r.tick++
		r.now += server.TickSeconds
		spent := time.Duration(0)
		var profile *os.File
		if path, ok := profiled[len(work)]; ok && fighting {
			var err error
			if profile, err = os.Create(path); err != nil {
				t.Fatal(err)
			}
			runtime.SetCPUProfileRate(1000) // before StartCPUProfile, which then keeps it (and says it cannot set its own)
			if err := pprof.StartCPUProfile(profile); err != nil {
				t.Fatal(err)
			}
		}
		began := preciseNow()
		r.srv.TickAt(r.now)
		spent += began.since()
		if profile != nil {
			pprof.StopCPUProfile()
			profile.Close()
		}
		for i, g := range games {
			for _, data := range r.net.take(g.addr.String()) {
				p, ok := g.cipher.Open(data)
				if !ok {
					t.Fatalf("%s: a datagram does not open", g.name)
				}
				if g.rng.Float64() < loss { // lost on the way: the game cannot acknowledge what it never had
					continue
				}
				g.window.Accept(p.Seq)
				if p.Kind != link.KindFrame || len(p.Payload) == 0 {
					continue
				}
				sum.Write(p.Payload)
				sent += len(p.Payload)
				if g.parse {
					if _, err := g.Take(p.Payload); err != nil {
						t.Fatal(err)
					}
					if own, ok := g.ownBody(); ok && own.Last != nil {
						g.place, g.placed = own.Last.Position, true
					}
				} else {
					g.Tick = uint32(bits.NewReader(p.Payload).VarA())
				}
				g.fightScript(i, g.Tick, fighting)
				data, err := g.answerLeading()
				if err != nil {
					t.Fatal(err)
				}
				if g.rng.Float64() >= loss {
					at := r.tick + 2 + i%4
					if fight := len(work); fighting && i < freeze.games && fight >= freeze.from && fight < freeze.to {
						at = r.tick + freeze.to - fight
					}
					flying[i] = append(flying[i], answer{at, data})
				}
			}
		}
		for i, g := range games {
			for len(flying[i]) > 0 && flying[i][0].at <= r.tick {
				began := preciseNow()
				r.srv.HandleDatagram(flying[i][0].data, g.addr)
				spent += began.since()
				flying[i] = flying[i][1:]
			}
		}
		if fighting {
			work = append(work, spent)
		}
		all = append(all, spent)
	}
	until := func(at float64) {
		for r.seconds() < at {
			tick()
		}
	}
	setPhase := func(seconds float64) {
		if _, err := call(r, func(ctx context.Context) (gamehost.PhaseTime, error) {
			return r.srv.SetRemainingTime(ctx, games[0].account, seconds)
		}); err != nil {
			t.Fatal(err)
		}
	}
	until(1)
	for i, g := range games {
		g.sending = true
		r.pick(g.game, loadHeroes[i%len(loadHeroes)])
	}
	until(10)
	// A game that reads no frames never learns its own entity (20302), so its pick names entity 0 and the match ignores it:
	// before this, 11 of the 12 heroes ran no statescript until the fight's swaps reached them, one every step, and the
	// tick figures climbed as they did. Those games take their hero as the swaps do.
	for i, g := range games {
		if g.parse {
			continue
		}
		hero := r.hero(loadHeroes[i%len(loadHeroes)])
		switched, err := call(r, func(ctx context.Context) (bool, error) { return r.srv.SwitchHero(ctx, g.account, hero) })
		if err != nil || !switched {
			t.Fatalf("%s: no hero (%v %v)", g.name, switched, err)
		}
	}
	setPhase(1)
	for at := 15.0; at <= warmup; at += 5 {
		until(at)
		setPhase(3600)
	}
	fighting = true
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	t.Logf("perf heap: %d MB", before.HeapAlloc>>20)
	wall := time.Now()
	start := r.seconds()
	for round := 0; float64(round)*step < seconds; round++ {
		place, placed := games[0].place, games[0].placed
		for i, g := range games {
			if placed {
				at := [3]float64{place[0] + float64(i%4)*1.5, place[1] + 0.2, place[2] + float64(i/4)*1.5}
				call(r, func(ctx context.Context) (bool, error) { return true, r.srv.Teleport(ctx, g.account, at) })
			}
			call(r, func(ctx context.Context) (bool, error) {
				_, err := r.srv.FillUltimate(ctx, g.account, 1)
				return true, err
			})
		}
		hero := r.hero(loadSwaps[round%len(loadSwaps)])
		swapper := games[1+round%(len(games)-1)]
		swapAt := time.Now()
		call(r, func(ctx context.Context) (bool, error) { return r.srv.SwitchHero(ctx, swapper.account, hero) })
		swaps = append(swaps, time.Since(swapAt))
		until(start + float64(round+1)*step)
		sums = append(sums, sum.Sum64())
		heapLook(t, round)
	}
	elapsed := time.Since(wall)
	runtime.ReadMemStats(&after)
	t.Logf("perf sent: %d KB per client per second", sent/1024/len(games)/int(r.seconds()))
	total := time.Duration(0)
	for _, d := range work {
		total += d
	}
	sorted := slices.Sorted(slices.Values(work))
	at := func(q float64) float64 { return float64(sorted[int(q*float64(len(sorted)-1))]) / 1e6 }
	n := float64(len(work))
	t.Logf("perf: ticks %d | ms per tick: mean %.2f p50 %.2f p90 %.2f p99 %.2f worst %.2f | alloc per tick: %.0f KB %.0f objects | GCs %d pause %.0f ms | wall %.1f s",
		len(work), float64(total)/1e6/n, at(.5), at(.9), at(.99), at(1), float64(after.TotalAlloc-before.TotalAlloc)/1024/n, float64(after.Mallocs-before.Mallocs)/n,
		after.NumGC-before.NumGC, float64(after.PauseTotalNs-before.PauseTotalNs)/1e6, elapsed.Seconds())
	worst := make([]int, len(work))
	for i := range worst {
		worst[i] = i
	}
	slices.SortFunc(worst, func(a, b int) int { return cmp.Compare(work[b], work[a]) })
	for _, i := range worst[:min(8, len(worst))] {
		t.Logf("perf slow tick %d of the fight (%.2f s in): %.1f ms", i, float64(i)*server.TickSeconds, float64(work[i])/1e6)
	}
	if freeze.games > 0 && freeze.to+5 < len(work) {
		ms := func(d time.Duration) float64 { return float64(d) / 1e6 }
		t.Logf("perf freeze of %d games for %d ticks: the ticks before %.1f %.1f, the release %.1f, after it %.1f %.1f %.1f %.1f", freeze.games,
			freeze.to-freeze.from, ms(work[freeze.from-2]), ms(work[freeze.from-1]), ms(work[freeze.to]), ms(work[freeze.to+1]), ms(work[freeze.to+2]),
			ms(work[freeze.to+3]), ms(work[freeze.to+4]))
	}
	t.Logf("perf swaps: %v", swaps)
	if parts, _ := filepath.Glob(filepath.Join(s.deps.ReplaysDir, "*.part")); s.deps.ReplaysDir != "" && len(parts) == 1 {
		if info, err := os.Stat(parts[0]); err == nil {
			t.Logf("perf replay: %d KB written in %.0f s of match, %.0f KB a minute", info.Size()>>10, r.seconds(), float64(info.Size())/1024/r.seconds()*60)
		}
	}
	second := 62
	for i := 0; i+second <= len(all); i += second {
		sum, most := time.Duration(0), time.Duration(0)
		for _, d := range all[i : i+second] {
			sum += d
			most = max(most, d)
		}
		t.Logf("perf second %d: mean %.1f most %.1f ms", i/second, float64(sum)/1e6/float64(second), float64(most)/1e6)
	}
	t.Logf("perf sums: %016x", sums)
	if r.replay != nil { // the whole recording's bytes: a change that should not change behaviour leaves them as they were
		r.replay.EndReplay(30 * time.Second)
		files, _ := filepath.Glob(filepath.Join(s.deps.ReplaysDir, "*.prp"))
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			h := fnv.New64a()
			h.Write(data)
			t.Logf("perf replay file: %d bytes, fnv64a %016x", len(data), h.Sum64())
		}
	}
}

// heapLook is for PERF_HEAP, a directory: what the heap holds after a collection every sixth step, as a heap profile. Run with
// -test.memprofilerate for detail. It costs the figures: only for looking at growth.
func heapLook(t *testing.T, round int) {
	dir := os.Getenv("PERF_HEAP")
	if dir == "" || round%6 != 5 {
		return
	}
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("perf heap at step %d: %d MB in %d objects", round, m.HeapAlloc>>20, m.HeapObjects)
	f, err := os.Create(filepath.Join(dir, fmt.Sprintf("heap%04d.prof", round)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := pprof.WriteHeapProfile(f); err != nil {
		t.Fatal(err)
	}
}
