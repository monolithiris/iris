// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owgcclock

package server

import (
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync/atomic"
	"testing"
	"time"
)

// Catches: a Go version whose clock no longer starts a collection at gcPeriod, or whose collections by the clock take the idle threads.
// Run with go test -tags owgcclock -ldflags=-checklinkname=0.
func TestTheRuntimesClockCollectsWithoutTheIdleThreads(t *testing.T) {
	if runtime.GOMAXPROCS(0) < 4 {
		t.Skip("under 4 threads a collection has no quarter of its own")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(1000))
	type link struct{ next [8]*link }
	live := make([]link, 4<<20) // 256 MB to mark
	for i := range live {
		live[i].next[0] = &live[(i*7919)%len(live)]
	}
	runtime.GC()
	idle := func() float64 {
		s := []metrics.Sample{{Name: "/cpu/classes/gc/mark/idle:cpu-seconds"}}
		metrics.Read(s)
		return s[0].Value.Float64()
	}
	p := newGCPacer()
	_, _, _, p.cycles = p.readHeap()
	marked := idle()
	p.asked = true
	atomic.StoreInt64(gcPeriod, int64(50*time.Millisecond))
	for deadline := time.Now().Add(20 * time.Second); p.asked; time.Sleep(time.Millisecond) {
		if p.byClock(time.Now(), func() bool { return false }); time.Now().After(deadline) {
			t.Fatal("the runtime's clock started no collection")
		}
	}
	if period := atomic.LoadInt64(gcPeriod); period != p.rest || period < int64(time.Minute) {
		t.Errorf("the clock's period is %d after the collection, want the runtime's own (%d)", period, p.rest)
	}
	if took := idle() - marked; took > 0.01 {
		t.Errorf("idle threads marked for %.3f s", took)
	}
	runtime.KeepAlive(live)
}
