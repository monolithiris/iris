// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"runtime/trace"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/logx"
)

const (
	// slowTraceOver is what a tick, or the wait for one, takes for its trace to be kept: two ticks, which the players feel.
	slowTraceOver = 32 * time.Millisecond
	// slowTraceEvery is the least time between two traces: a machine that runs slow would write one for every tick.
	slowTraceEvery = time.Minute
	// slowTraceFiles is how many are kept, the newest over the oldest. 20, not 5: a hosted day (2026-11-27) wrote 14, and the
	// later ones had overwritten the 93 ms and 120 ms stalls before they were read; a trace is 0.3 to 0.8 MB.
	slowTraceFiles = 20
	// slowProfileFor is how long the CPU profile a slow tick starts runs: the seconds after it, where a stall that lasts (an
	// ultimate's) goes on, and the next trace has the profile's CPU samples in it.
	slowProfileFor = 3 * time.Second
	// slowProfileEvery is the least time between two CPU profiles: a long overload would otherwise profile a large part of the
	// time, and the profile itself costs CPU (live, 2026-11-28). The traces keep their own pace.
	slowProfileEvery = 10 * time.Minute
	// slowSkips ticks skipped within slowSkipsIn are an overload whose trace is kept (runner.noteSkips): in CC39's (2026-11-30) no tick
	// reached slowTraceOver, while 78 were skipped in 50 s. The recorder holds the last 5 s.
	slowSkips   = 5
	slowSkipsIn = 5 * time.Second
)

// slowTrace holds the last seconds of the process's execution trace in memory (the runtime's flight recorder) and writes them to a file
// when a tick ran long, because what made it slow can't be found afterwards: a window's figures show that it was, not who held it up. Read
// one with `go tool trace FILE`; the region "tick" marks each tick. The trace has where goroutines waited, not where a tick spent its
// time, so the same slow tick also starts a CPU profile of the slowProfileFor after it, slow-tick-N.pprof beside slow-tick-N.trace
// (`go tool pprof FILE`): nothing runs for it until a tick is slow, and its files are as many as the traces'. The runtime has one
// CPU profile: when another runs (a test's -cpuprofile), none is written and the log says so.
type slowTrace struct {
	dir      string
	log      logx.Logger
	recorder *trace.FlightRecorder
	next     atomic.Int64 // no trace before this time (Unix nanoseconds)
	written  atomic.Uint64
	// worst is the longest step a trace was kept for, in slow-tick-worst: only a step twice as long replaces it, even inside
	// slowTraceEvery. The rotation lost a 1.7 s stall to the slow ticks of the minutes after it (test server, 2026-11-24).
	worst atomic.Int64
	// profileNext is the time before which no CPU profile starts (Unix nanoseconds).
	profileNext atomic.Int64
	// writeMu holds one WriteTo at a time (the recorder refuses a second): a worst trace can come while a rotation's is written.
	writeMu sync.Mutex
	// mu guards stopping and the Add of writing: a runner still stuck past stopGrace may note after stop began to Wait.
	mu       sync.Mutex
	stopping bool
	writing  sync.WaitGroup
	// profileFor is slowProfileFor (a test's shorter); profileStop ends a running profile early (stop).
	profileFor  time.Duration
	profileStop chan struct{}
}

// startSlowTrace starts the recorder for traces in dir. A process has one recorder, so a second server and a failure run without: nil,
// which note takes as it is.
func startSlowTrace(dir string, log logx.Logger) *slowTrace {
	if dir == "" {
		return nil
	}
	recorder := trace.NewFlightRecorder(trace.FlightRecorderConfig{MinAge: 5 * time.Second, MaxBytes: 64 << 20})
	if err := recorder.Start(); err != nil {
		log.Warnf("[game] no traces of slow ticks: %v", err)
		return nil
	}
	return &slowTrace{dir: dir, log: log, recorder: recorder, profileFor: slowProfileFor, profileStop: make(chan struct{})}
}

// note is told how long a step of a tick took, and starts writing the trace if that is too long. It costs the tick nothing more.
func (t *slowTrace) note(took time.Duration, at time.Time, what string) {
	if t == nil || took < slowTraceOver {
		return
	}
	t.keep(took, at, what)
}

// overload starts writing the trace of an overload no one step of which was slowTraceOver (runner.noteSkips), at the traces' pace.
func (t *slowTrace) overload(at time.Time, what string) {
	if t != nil {
		t.keep(0, at, what)
	}
}

// keep writes the trace of what, which took took (0: an overload, never the worst), and starts a CPU profile, each at its pace.
func (t *slowTrace) keep(took time.Duration, at time.Time, what string) {
	longer := took > 0 && int64(took) > 2*t.worst.Load()
	next := t.next.Load()
	if !longer && (at.UnixNano() < next || !t.next.CompareAndSwap(next, at.Add(slowTraceEvery).UnixNano())) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopping {
		return
	}
	var name string
	if longer {
		if int64(took) <= 2*t.worst.Load() {
			return // another runner's longer step took the slot first
		}
		t.worst.Store(int64(took))
		t.next.Store(at.Add(slowTraceEvery).UnixNano())
		name = "worst"
	} else {
		name = fmt.Sprint(t.written.Add(1) % slowTraceFiles)
	}
	profiling := false
	if pn := t.profileNext.Load(); at.UnixNano() >= pn && t.profileNext.CompareAndSwap(pn, at.Add(slowProfileEvery).UnixNano()) {
		profiling = true
	}
	t.writing.Add(1)
	go func() {
		defer t.writing.Done()
		path, err := t.write(name)
		if err != nil {
			t.log.Warnf("[game] %s took %.1f ms, and its trace could not be written: %v", what, ms(took), err)
			return
		}
		if took == 0 {
			t.log.Infof("[game] %s: the seconds before are in %s", what, path)
			return
		}
		t.log.Infof("[game] %s took %.1f ms: the seconds before it are in %s", what, ms(took), path)
	}()
	if !profiling {
		return
	}
	t.writing.Add(1)
	go func() {
		defer t.writing.Done()
		path, err := t.profile(name)
		if err != nil {
			t.log.Warnf("[game] after the slow %s no CPU profile was written: %v", what, err)
			return
		}
		t.log.Infof("[game] the CPU profile of the %.0f s after the slow %s is in %s", t.profileFor.Seconds(), what, path)
	}()
}

// profile writes the CPU profile of the profileFor after a slow tick to slow-tick-NAME.pprof (stop ends it early).
func (t *slowTrace) profile(name string) (string, error) {
	if err := os.MkdirAll(t.dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(t.dir, "slow-tick-"+name+".pprof")
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	if err := pprof.StartCPUProfile(file); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	select {
	case <-time.After(t.profileFor):
	case <-t.profileStop:
	}
	pprof.StopCPUProfile()
	return path, file.Close()
}

func (t *slowTrace) write(name string) (string, error) {
	if err := os.MkdirAll(t.dir, 0o755); err != nil {
		return "", err
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	path := filepath.Join(t.dir, "slow-tick-"+name+".trace")
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	_, err = t.recorder.WriteTo(file)
	if closed := file.Close(); err == nil {
		err = closed
	}
	return path, err
}

// stop ends the recorder, once what it is writing is written.
func (t *slowTrace) stop() {
	if t != nil {
		t.mu.Lock()
		t.stopping = true
		t.mu.Unlock()
		close(t.profileStop)
		t.writing.Wait()
		t.recorder.Stop()
	}
}
