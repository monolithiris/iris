// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/metrics"
	"strings"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// Catches: a slow tick leaving no trace, a quick one writing one, or a machine that runs slow writing one per tick. Not parallel: a process
// has one flight recorder.
func TestASlowTickWritesOneTraceAMinute(t *testing.T) {
	dir := t.TempDir()
	tr := startSlowTrace(dir, logx.New(io.Discard))
	if tr == nil {
		t.Fatal("no recorder")
	}
	defer tr.stop()
	tr.profileFor = 100 * time.Millisecond
	now := time.Now()
	files := func() []string {
		tr.writing.Wait()
		found, _ := filepath.Glob(filepath.Join(dir, "*.trace"))
		return found
	}
	tr.note(slowTraceOver-time.Millisecond, now, "a tick")
	if got := files(); len(got) != 0 {
		t.Fatalf("a quick tick wrote %v", got)
	}
	tr.note(slowTraceOver, now, "a tick")
	tr.note(slowTraceOver, now.Add(time.Second), "a tick")
	got := files()
	if len(got) != 1 {
		t.Fatalf("two slow ticks a second apart wrote %v", got)
	}
	if info, err := os.Stat(got[0]); err != nil || info.Size() == 0 {
		t.Fatalf("the trace: %v, %v", info, err)
	}
	tr.note(slowTraceOver, now.Add(slowTraceEvery), "a tick")
	if got := files(); len(got) != 2 {
		t.Fatalf("a slow tick a minute later: %v", got)
	}
	// the first trace was the worst so far: a step twice as long replaces it inside the minute, a shorter one waits for the minute
	long := 2*slowTraceOver + time.Millisecond
	tr.note(long, now.Add(slowTraceEvery+time.Second), "the wait for a tick")
	tr.note(long, now.Add(slowTraceEvery+2*time.Second), "the wait for a tick")
	got = files()
	if len(got) != 2 || time.Duration(tr.worst.Load()) != long {
		t.Fatalf("a stall twice as long inside the minute: %v, worst %v", got, time.Duration(tr.worst.Load()))
	}
	if info, err := os.Stat(filepath.Join(dir, "slow-tick-worst.trace")); err != nil || info.Size() == 0 {
		t.Fatalf("the worst trace: %v, %v", info, err)
	}
}

// Catches: a stall that leaves only the trace, which shows where goroutines waited and not where the tick spent its time: the slow tick
// also leaves a CPU profile, with the trace's number, that pprof reads (gzip around the profile's protocol buffer). Not parallel: a
// process has one CPU profile.
func TestASlowTickLeavesAReadableCPUProfile(t *testing.T) {
	dir := t.TempDir()
	tr := startSlowTrace(dir, logx.New(io.Discard))
	if tr == nil {
		t.Fatal("no recorder")
	}
	defer tr.stop()
	tr.profileFor = 200 * time.Millisecond
	tr.note(slowTraceOver, time.Now(), "a tick")
	for end := time.Now().Add(100 * time.Millisecond); time.Now().Before(end); {
		_ = fmt.Sprint(time.Now()) // the profile's samples
	}
	tr.writing.Wait()
	traces, _ := filepath.Glob(filepath.Join(dir, "*.trace"))
	profiles, _ := filepath.Glob(filepath.Join(dir, "*.pprof"))
	if len(traces) != 1 || len(profiles) != 1 || strings.TrimSuffix(traces[0], ".trace") != strings.TrimSuffix(profiles[0], ".pprof") {
		t.Fatalf("traces %v, profiles %v: want one of each, the same number", traces, profiles)
	}
	file, err := os.Open(profiles[0])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("the profile is no gzip stream: %v", err)
	}
	body, err := io.ReadAll(unzipped)
	if err != nil || len(body) == 0 {
		t.Fatalf("the profile reads %d bytes: %v", len(body), err)
	}
}

// Catches: a long overload that profiles the CPU again and again: a second slow tick, past the traces' pace but inside the
// profiles', writes a trace and no profile. Not parallel: a process has one CPU profile.
func TestCPUProfilesComeLessOftenThanTraces(t *testing.T) {
	dir := t.TempDir()
	tr := startSlowTrace(dir, logx.New(io.Discard))
	if tr == nil {
		t.Fatal("no recorder")
	}
	defer tr.stop()
	tr.profileFor = 10 * time.Millisecond
	now := time.Now()
	tr.note(slowTraceOver, now, "a tick")
	tr.writing.Wait()
	tr.note(slowTraceOver, now.Add(slowTraceEvery), "a tick")
	tr.writing.Wait()
	traces, _ := filepath.Glob(filepath.Join(dir, "*.trace"))
	profiles, _ := filepath.Glob(filepath.Join(dir, "*.pprof"))
	if len(traces) != 2 || len(profiles) != 1 {
		t.Fatalf("traces %v, profiles %v: want two traces and one profile", traces, profiles)
	}
	tr.note(slowTraceOver, now.Add(slowProfileEvery+time.Second), "a tick")
	tr.writing.Wait()
	if profiles, _ = filepath.Glob(filepath.Join(dir, "*.pprof")); len(profiles) != 2 {
		t.Fatalf("profiles %v: want a second one after %v", profiles, slowProfileEvery)
	}
}

// Catches: a runtime that renamed a metric, which reads as a zero in the log and not as an error.
func TestTheProcessFiguresAreOnesTheRuntimeHas(t *testing.T) {
	t.Parallel()
	known := map[string]bool{}
	for _, d := range metrics.All() {
		known[d.Name] = true
	}
	for _, name := range processMetricNames {
		if !known[name] {
			t.Errorf("the runtime has no %s", name)
		}
	}
}

// Catches: a window's percentile counted over the process's whole life, which hides a bad window behind hours of good ones.
func TestAWindowsWaitIsWhatItCountedItself(t *testing.T) {
	t.Parallel()
	buckets := []float64{0, 1, 2, 3}
	before := []uint64{1000, 0, 0}
	now := []uint64{1000, 0, 10}
	if at, most := countsSpread(now, before, buckets, 0.99); at != 3 || most != 3 {
		t.Fatalf("p99 %v, most %v, want 3 and 3", at, most)
	}
	if at, most := countsSpread(now, now, buckets, 0.99); at != 0 || most != 0 {
		t.Fatalf("a window with nothing: p99 %v, most %v", at, most)
	}
}

// Catches: an overload that skips ticks one by one leaving no trace, as no one step of it reaches slowTraceOver (CC39, 2026-11-30:
// 78 skipped in 50 s, no trace): slowSkips skipped within slowSkipsIn write one, fewer or farther apart write none. Not parallel: a
// process has one flight recorder.
func TestAnOverloadOfSkippedTicksWritesATrace(t *testing.T) {
	dir := t.TempDir()
	tr := startSlowTrace(dir, logx.New(io.Discard))
	if tr == nil {
		t.Fatal("no recorder")
	}
	defer tr.stop()
	tr.profileFor = 10 * time.Millisecond
	s := New(Config{Log: logx.New(io.Discard)})
	s.traces = tr
	r := s.newRunner()
	files := func() []string {
		tr.writing.Wait()
		found, _ := filepath.Glob(filepath.Join(dir, "*.trace"))
		return found
	}
	now := time.Now()
	r.noteSkips(3, now)
	r.noteSkips(1, now.Add(slowSkipsIn+time.Second)) // the first three are too long ago
	r.noteSkips(3, now.Add(slowSkipsIn+2*time.Second))
	if got := files(); len(got) != 0 {
		t.Fatalf("four skips within %v wrote %v", slowSkipsIn, got)
	}
	r.noteSkips(1, now.Add(slowSkipsIn+3*time.Second))
	if got := files(); len(got) != 1 || strings.Contains(got[0], "worst") {
		t.Fatalf("five skips within %v wrote %v, want one rotated trace", slowSkipsIn, got)
	}
}
