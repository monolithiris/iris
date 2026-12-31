// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/game/match"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// What a capacity or soak run (tools/capacity.py) adds to the load run: the process's memory and collector over time, and with
// LOAD_DISTURB a repeating round of the things that must not reach the other matches. "LOADMARK" lines say when each happened.

var loadBegan = time.Now()

// loadStamp is the seconds since the run began, the same clock for all the run's lines.
func loadStamp() float64 { return time.Since(loadBegan).Seconds() }

func loadMark(format string, args ...any) {
	fmt.Printf("LOADMARK %.1f %s\n", loadStamp(), fmt.Sprintf(format, args...))
}

// stallingMatch is a match whose update can be made to take long, with every other method and optional interface its match's.
type stallingMatch struct {
	*match.Match
	stall *atomic.Int64 // nanoseconds the next update sleeps
}

func (m stallingMatch) Update(now float64, tick, every int) {
	if d := m.stall.Swap(0); d > 0 {
		time.Sleep(time.Duration(d))
	}
	m.Match.Update(now, tick, every)
}

// loadStaller makes matches through its factory, the first one stallable.
type loadStaller struct {
	make  func(gamehost.MapSpec, uint64, func(server.Player)) (server.Match, error)
	made  atomic.Int32
	stall atomic.Int64
}

func (l *loadStaller) newMatch(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
	m, err := l.make(spec, card, onLeave)
	if err != nil {
		return nil, err
	}
	if l.made.Add(1) == 1 {
		loadMark("victim %s", m.Label())
		return stallingMatch{m.(*match.Match), &l.stall}, nil
	}
	return m, nil
}

// loadWatchMemory says every window what the process holds and what its collector cost, until stop.
func loadWatchMemory(stop <-chan struct{}, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		samples := []metrics.Sample{{Name: "/cpu/classes/gc/total:cpu-seconds"}, {Name: "/cpu/classes/user:cpu-seconds"}, {Name: "/gc/heap/live:bytes"}}
		var last runtime.MemStats
		runtime.ReadMemStats(&last)
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Second):
			}
			var now runtime.MemStats
			runtime.ReadMemStats(&now) // stops the world briefly, once per 10 s
			var worst uint64
			for n := max(last.NumGC, now.NumGC-min(now.NumGC, 256)); n < now.NumGC; n++ {
				if p := now.PauseNs[n%256]; p > worst {
					worst = p
				}
			}
			metrics.Read(samples)
			fmt.Printf("LOADMEM %.1f heap %d inuse %d sys %d gcs %d pausedms %.1f worstpausems %.2f gccpu %.1f usercpu %.1f goroutines %d live %d\n",
				loadStamp(), now.HeapAlloc>>20, now.HeapInuse>>20, now.Sys>>20, now.NumGC-last.NumGC, float64(now.PauseTotalNs-last.PauseTotalNs)/1e6, float64(worst)/1e6,
				samples[0].Value.Float64(), samples[1].Value.Float64(), runtime.NumGoroutine(), samples[2].Value.Uint64()>>20)
			last = now
		}
	}()
}

// loadDisturb goes round: quiet, one match stalls, quiet, the lobby floods, quiet, a new match is made and ended. Each lasts LOAD_DISTURB
// seconds, longer than a window of the tick figures (10 s), so that a window lies wholly in it.
func loadDisturb(t *testing.T, srv *server.Server, staller *loadStaller, spec gamehost.MapSpec, ids []gamehost.MatchID, stop <-chan struct{}, wg *sync.WaitGroup) {
	seconds, _ := strconv.ParseFloat(os.Getenv("LOAD_DISTURB"), 64)
	if seconds <= 0 {
		return
	}
	hold := time.Duration(seconds * float64(time.Second))
	wait := func(d time.Duration) bool {
		select {
		case <-stop:
			return false
		case <-time.After(d):
			return true
		}
	}
	ctx := context.Background()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for round := 0; ; round++ {
			if !wait(hold) {
				return
			}
			// a match stalls: half a second once, then 100 ms every second
			loadMark("stall begin")
			staller.stall.Store(int64(500 * time.Millisecond))
			for end := time.Now().Add(hold); time.Now().Before(end); {
				if !wait(time.Second) {
					return
				}
				staller.stall.Store(int64(100 * time.Millisecond))
			}
			loadMark("stall end")
			if !wait(hold) {
				return
			}
			// the lobby floods: what its screens ask, from several goroutines without a pause
			loadMark("flood begin")
			var calls atomic.Int64
			var flood sync.WaitGroup
			done := make(chan struct{})
			for g := 0; g < 8; g++ {
				flood.Add(1)
				go func() {
					defer flood.Done()
					for {
						select {
						case <-done:
							return
						default:
						}
						srv.OpenMatches(ctx, 1)
						srv.Snapshot(ctx)
						for _, id := range ids {
							srv.Lineup(ctx, id)
						}
						calls.Add(int64(2 + len(ids)))
					}
				}()
			}
			wait(hold)
			close(done)
			flood.Wait()
			loadMark("flood end %d calls", calls.Load())
			if !wait(hold) {
				return
			}
			// a new match is made, runs with a player that never comes, and ends
			loadMark("new begin")
			began := time.Now()
			specs := []gamehost.PlayerSpec{{Account: uint64(9000000 + round), Name: fmt.Sprintf("N%d", round)}}
			handoffs, err := srv.CreateMatch(ctx, spec, specs, 0)
			if err != nil {
				t.Logf("the new match was not made: %v", err)
			} else {
				loadMark("new made in %v", time.Since(began))
				wait(hold)
				srv.ReleaseHandoff(ctx, handoffs[0].Conn)
				srv.EndMatch(ctx, handoffs[0].Match)
			}
			loadMark("new end")
		}
	}()
}
