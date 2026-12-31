// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"math"
	"runtime/metrics"
	"time"
)

// The names of what processStats reads of the runtime, in the order of the samples.
const (
	metricLatencies = iota
	metricPauses
	metricGCCPU
	metricAssistCPU
	metricLiveHeap
	metricMemory
	metricGoroutines
)

var processMetricNames = []string{
	metricLatencies:  "/sched/latencies:seconds",
	metricPauses:     "/sched/pauses/total/gc:seconds",
	metricGCCPU:      "/cpu/classes/gc/total:cpu-seconds",
	metricAssistCPU:  "/cpu/classes/gc/mark/assist:cpu-seconds",
	metricLiveHeap:   "/gc/heap/live:bytes",
	metricMemory:     "/memory/classes/total:bytes",
	metricGoroutines: "/sched/goroutines:goroutines",
}

// processStats is what every match shares and no runner's window can tell apart: how long goroutines waited for a thread, what the
// collector took, how much memory the process holds. A tick that is slow with a high wait here lost its thread, not its time in the
// match's code.
type processStats struct {
	samples   []metrics.Sample
	at        time.Time
	latencies []uint64 // the histograms' counts at the last look
	pauses    []uint64
	gc        float64
	assist    float64
	waitP99   float64 // how long goroutines waited for a thread, p99 between the last two looks, in seconds; 0 after the first
}

func newProcessStats() *processStats {
	p := &processStats{samples: make([]metrics.Sample, len(processMetricNames))}
	for i, name := range processMetricNames {
		p.samples[i].Name = name
	}
	return p
}

// look takes the figures since the last look. The first says nothing, as there is nothing to compare with: "".
func (p *processStats) look(now time.Time, matches int) string {
	metrics.Read(p.samples)
	latencies, latencyAt := histogram(p.samples[metricLatencies])
	pauses, pauseAt := histogram(p.samples[metricPauses])
	gc, assist := floatOf(p.samples[metricGCCPU]), floatOf(p.samples[metricAssistCPU])
	window := now.Sub(p.at).Seconds()
	first := p.at.IsZero()
	line := ""
	p.waitP99 = 0
	if !first && window > 0 {
		waitP99, waitMost := countsSpread(latencies, p.latencies, latencyAt, 0.99)
		p.waitP99 = waitP99
		_, pauseMost := countsSpread(pauses, p.pauses, pauseAt, 0.99)
		line = fmt.Sprintf("[game] the process with %d matches in %.0f s: goroutines waited for a thread p99 %.2f, most %.1f ms; the longest stop %.2f ms; the collector took %.2f cores, %.2f of them from the matches' own goroutines; live heap %d MB, memory %d MB, %d goroutines",
			matches, window, waitP99*1000, waitMost*1000, pauseMost*1000, (gc-p.gc)/window, (assist-p.assist)/window,
			uintOf(p.samples[metricLiveHeap])>>20, uintOf(p.samples[metricMemory])>>20, uintOf(p.samples[metricGoroutines]))
	}
	p.latencies, p.pauses = append(p.latencies[:0], latencies...), append(p.pauses[:0], pauses...)
	p.gc, p.assist, p.at = gc, assist, now
	return line
}

func histogram(s metrics.Sample) ([]uint64, []float64) {
	if s.Value.Kind() != metrics.KindFloat64Histogram {
		return nil, nil
	}
	h := s.Value.Float64Histogram()
	return h.Counts, h.Buckets
}

func floatOf(s metrics.Sample) float64 {
	if s.Value.Kind() != metrics.KindFloat64 {
		return 0
	}
	return s.Value.Float64()
}

func uintOf(s metrics.Sample) uint64 {
	if s.Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s.Value.Uint64()
}

// countsSpread is the share's value and the largest of what a histogram counted since before: each the upper edge of its bucket, or the
// lower one of a last bucket that has none.
func countsSpread(now, before []uint64, buckets []float64, share float64) (at, most float64) {
	total := uint64(0)
	for i, n := range now {
		total += n - countAt(before, i)
	}
	if total == 0 {
		return 0, 0
	}
	want, seen := uint64(math.Ceil(float64(total)*share)), uint64(0)
	found := false
	for i, n := range now {
		count := n - countAt(before, i)
		if count == 0 {
			continue
		}
		edge := buckets[i+1]
		if math.IsInf(edge, 1) {
			edge = buckets[i]
		}
		most = edge
		seen += count
		if !found && seen >= want {
			at, found = edge, true
		}
	}
	return at, most
}

func countAt(counts []uint64, i int) uint64 {
	if i < len(counts) {
		return counts[i]
	}
	return 0
}
