// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"strconv"
	"time"
)

// EnvSendEvery is the switch of the ticks between the datagrams to each client (openwatch admin switch OW174_SEND_EVERY 2),
// read every tick: 1 or not set, every tick (Config.SendEvery); 2 or 3, every second or third; auto, every second tick only
// while the match's ticks cost more than their budget (sendPace). The client needs no word of it: its interpolation delay
// follows the gaps between the datagrams it measures, and the
// statescript frames are built on the ticks that send only (match.Update).
const EnvSendEvery = "OW174_SEND_EVERY"

// The auto rule: a second's mean tick cost (the match and its datagrams) over paceOver sends every second tick, one under
// paceUnder every tick again, and a rate is kept at least paceHold, so that a match near the line does not flap.
const (
	paceWindow = time.Second
	paceOver   = 15 * time.Millisecond
	paceUnder  = 12 * time.Millisecond
	paceHold   = 3 * time.Second
)

// sendPace is a runner's ticks between datagrams: the switch's, or the auto rule's from what its ticks cost. A new rate begins
// on a tick that sends at that rate (tick%every == 0), so no gap is longer than the longer of the two rates.
type sendPace struct {
	every   int       // the ticks between datagrams now (0: no tick yet)
	since   time.Time // when every began
	began   time.Time // when the cost window began
	cost    time.Duration
	ticks   int
	mean    time.Duration // the mean tick cost of the last whole window since every began
	measure bool          // mean is of a window since every began
}

// next is the rate of the tick numbered tick, at at, the switch saying value and base the rate when it says none; changed
// says it is not the last tick's.
func (p *sendPace) next(value string, base, tick int, at time.Time) (every int, changed bool) {
	if p.every == 0 {
		p.every, p.since, p.began = 1, at, at
	}
	want := p.want(value, base, at)
	if want == p.every || tick%want != 0 {
		return p.every, false
	}
	p.every, p.since, p.measure = want, at, false
	p.began, p.cost, p.ticks = at, 0, 0
	return p.every, true
}

// want is the rate the switch asks for now.
func (p *sendPace) want(value string, base int, at time.Time) int {
	if value != "auto" {
		if n, err := strconv.Atoi(value); err == nil && n >= 1 && n <= 3 {
			return n
		}
		return max(base, 1)
	}
	if !p.measure || at.Sub(p.since) < paceHold {
		return p.every
	}
	switch {
	case p.every == 1 && p.mean > paceOver:
		return 2
	case p.every > 1 && p.mean < paceUnder:
		return 1
	}
	return p.every
}

// note adds what the tick took that ended at at.
func (p *sendPace) note(took time.Duration, at time.Time) {
	p.cost += took
	p.ticks++
	if at.Sub(p.began) >= paceWindow {
		p.mean, p.measure = p.cost/time.Duration(p.ticks), true
		p.began, p.cost, p.ticks = at, 0, 0
	}
}
