// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package gameroute picks the route a joining game's datagrams take to the game server. The networks between a player and
// a server spread connections over parallel paths by their addresses and ports, and a connection keeps its path: the same
// player measured 54 ms on one connection and 130 ms on the next (2026-12-09). A launcher opens several sockets, times
// each with probes the game server answers (IsProbe), keeps the best (Choose) and carries the game's datagrams through
// it (Bridge), the game sending to loopback. The bridge keeps spares warm: in a match it moves the game to one when its
// route fails, and sends each datagram on one too while its route loses; between matches it times new sockets against
// its own and moves to a clearly better one.
package gameroute

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"openwatch/internal/logx"
)

// ProbeLen is the length of a probe: shorter than any datagram of the game's link (link.HeaderSize), so never one.
const ProbeLen = 16

// magic begins every probe, then its kind (probeAsk or probeAnswer); a measure id (4 bytes) and the probe's index in it (4
// bytes) follow.
var magic = [7]byte{'O', 'W', 'R', 'O', 'U', 'T', 'E'}

// A launcher sends asks and takes only answers; a game server answers only asks. So a probe spoofed from one server's port to
// another's is answered once and goes no further, where two servers echoing alike would send it back and forth for good.
const (
	probeAsk    = '1'
	probeAnswer = '2'
)

// IsProbe says whether a datagram is a launcher's probe, which the game server sends back as Answer makes it.
func IsProbe(b []byte) bool { return isRoute(b) && b[7] == probeAsk }

// Answer makes a probe (IsProbe) the game server's answer to it, in place.
func Answer(b []byte) { b[7] = probeAnswer }

// isRoute says whether a datagram is a probe or an answer: never one of the game's.
func isRoute(b []byte) bool { return len(b) == ProbeLen && [7]byte(b[:7]) == magic }

func isAnswer(b []byte) bool { return isRoute(b) && b[7] == probeAnswer }

func probe(measure, index uint32) []byte {
	b := make([]byte, ProbeLen)
	copy(b, magic[:])
	b[7] = probeAsk
	binary.BigEndian.PutUint32(b[8:], measure)
	binary.BigEndian.PutUint32(b[12:], index)
	return b
}

var measures atomic.Uint32 // the ids of the measures, so a late answer of one is never taken for another's

// The pick: every socket sends Rounds probes Spacing apart, all at once so they meet the same moment of the network;
// the Finalists best then send FinalRounds more, and the best of them by all their answers is kept. A probe not back
// after Wait is lost; a socket that lost more than MaxLoss of its probes is kept only when every socket did.
var (
	Rounds      = 16
	FinalRounds = 40
	Finalists   = 3
	Spacing     = 20 * time.Millisecond
	Wait        = 500 * time.Millisecond
	MaxLoss     = 0.1
	// LossCost is what losing every probe adds to a score (5 ms a percent): a game feels a lost datagram more than a
	// few ms of ping. The first lost probe is free, so one unlucky drop does not sink a good route.
	LossCost = 500 * time.Millisecond
)

// ErrNoAnswer is a server that answered no socket's probes: one that does not know them, or a network that drops them.
var ErrNoAnswer = errors.New("gameroute: the game server answered no probe")

// Times is what one socket's probes measured.
type Times struct {
	Sent    int
	Answers []time.Duration // sorted
}

// Loss is the share of the probes sent that did not come back.
func (t Times) Loss() float64 {
	if t.Sent == 0 {
		return 1
	}
	return 1 - float64(len(t.Answers))/float64(t.Sent)
}

func (t Times) at(q float64) time.Duration {
	return t.Answers[min(len(t.Answers)-1, int(q*float64(len(t.Answers))))]
}

// Median is the middle round trip, 0 with no answer.
func (t Times) Median() time.Duration {
	if len(t.Answers) == 0 {
		return 0
	}
	return t.at(0.5)
}

// P90 is the 90th percentile of the answers, 0 with no answer.
func (t Times) P90() time.Duration {
	if len(t.Answers) == 0 {
		return 0
	}
	return t.at(0.9)
}

// Score is what the pick ranks by, lower better: the median round trip, half its spread to the 90th percentile (a route
// that jitters loses to a steady one of the same median) and LossCost for its share lost past the first probe. No answer
// scores the most.
func (t Times) Score() time.Duration {
	if len(t.Answers) == 0 {
		return time.Duration(1<<63 - 1)
	}
	lost := max(0, t.Sent-len(t.Answers)-1)
	return t.Median() + (t.at(0.9)-t.Median())/2 + time.Duration(float64(LossCost)*float64(lost)/float64(t.Sent))
}

func (t Times) add(o Times) Times {
	all := slices.Concat(t.Answers, o.Answers)
	slices.Sort(all)
	return Times{Sent: t.Sent + o.Sent, Answers: all}
}

func lossBit(t Times) int {
	if t.Loss() > MaxLoss {
		return 1
	}
	return 0
}

// prober is a socket being timed: send writes a probe, answers has the probes that came back.
type prober struct {
	send    func([]byte) error
	answers chan []byte
}

// own is a prober over a socket nothing else reads; stop ends its reader and leaves the socket open.
func own(c Conn) (p prober, stop func()) {
	p = prober{send: func(b []byte) error { _, err := c.Write(b); return err }, answers: make(chan []byte, 256)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64)
		for {
			n, err := c.Read(buf)
			if err != nil {
				if errors.Is(err, net.ErrClosed) || isTimeout(err) {
					return
				}
				continue // a reset from an earlier send (Windows)
			}
			if isAnswer(buf[:n]) {
				select {
				case p.answers <- append([]byte(nil), buf[:n]...):
				default:
				}
			}
		}
	}()
	return p, func() { _ = c.SetReadDeadline(time.Now()); <-done; _ = c.SetReadDeadline(time.Time{}) }
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// measure times the probers at once, rounds probes each, Spacing apart, and waits Wait for the last.
func measure(ctx context.Context, probers []prober, rounds int) []Times {
	id := measures.Add(1)
	start := time.Now()
	var mu sync.Mutex
	sent := make([][]time.Duration, len(probers)) // when each probe went, since start; -1 not sent, -2 answered
	for i := range sent {
		sent[i] = slices.Repeat([]time.Duration{-1}, rounds)
	}
	times := make([]Times, len(probers))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i, p := range probers {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				case a := <-p.answers:
					at := time.Since(start)
					r := int(binary.BigEndian.Uint32(a[12:]))
					if binary.BigEndian.Uint32(a[8:]) != id || r >= rounds {
						continue
					}
					mu.Lock()
					if sent[i][r] >= 0 {
						times[i].Answers = append(times[i].Answers, at-sent[i][r])
						sent[i][r] = -2 // a copy of the answer counts once
					}
					mu.Unlock()
				}
			}
		})
	}
	for r := range rounds {
		if ctx.Err() != nil {
			break
		}
		for i, p := range probers {
			mu.Lock()
			sent[i][r] = time.Since(start)
			times[i].Sent++
			mu.Unlock()
			if p.send(probe(id, uint32(r))) != nil {
				mu.Lock()
				sent[i][r] = -1
				times[i].Sent--
				mu.Unlock()
			}
		}
		time.Sleep(Spacing)
	}
	select {
	case <-ctx.Done():
	case <-time.After(Wait):
	}
	close(stop)
	wg.Wait()
	for i := range times {
		slices.Sort(times[i].Answers)
	}
	return times
}

func dial(server netip.AddrPort, n int) []Conn {
	conns := make([]Conn, 0, n)
	for range n {
		c, err := dialOne(server)
		if err != nil {
			break
		}
		conns = append(conns, c)
	}
	return conns
}

// rank orders the indexes of the answered times best first: those within MaxLoss by score, then the lossy ones by score.
func rank(times []Times, of []int) []int {
	var order []int
	for _, i := range of {
		if len(times[i].Answers) > 0 {
			order = append(order, i)
		}
	}
	// lossy ones that answer fast would otherwise take every place
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(lossBit(times[a]), lossBit(times[b])), cmp.Compare(times[a].Score(), times[b].Score()))
	})
	return order
}

// Choose opens n sockets to server, times them (Rounds probes each, then FinalRounds more for the Finalists best) and
// returns up to keep of them, best first, the others closed, with what each socket measured: the kept ones' first, in
// the same order.
func Choose(ctx context.Context, server netip.AddrPort, n, keep int) ([]Conn, []Times, error) {
	conns := dial(server, n)
	if len(conns) == 0 {
		return nil, nil, ErrNoAnswer
	}
	probers := make([]prober, len(conns))
	stops := make([]func(), len(conns))
	all := make([]int, len(conns))
	for i, c := range conns {
		probers[i], stops[i] = own(c)
		all[i] = i
	}
	times := measure(ctx, probers, Rounds)
	finalists := rank(times, all)
	finalists = finalists[:min(max(Finalists, keep), len(finalists))]
	if len(finalists) > 1 {
		ps := make([]prober, len(finalists))
		for k, i := range finalists {
			ps[k] = probers[i]
		}
		for k, more := range measure(ctx, ps, FinalRounds) {
			times[finalists[k]] = times[finalists[k]].add(more)
		}
	}
	kept := rank(times, finalists)
	kept = kept[:min(keep, len(kept))]
	out := make([]Conn, len(kept))
	for k, i := range kept {
		out[k] = conns[i]
	}
	ranked := make([]Times, 0, len(times))
	for _, i := range kept {
		ranked = append(ranked, times[i])
	}
	for i, c := range conns {
		stops[i]()
		if !slices.Contains(kept, i) {
			c.Close()
			ranked = append(ranked, times[i])
		}
	}
	if len(out) == 0 {
		return nil, ranked, ErrNoAnswer
	}
	return out, ranked, nil
}

// The bridge watches its routes, the one the game is on and the spares, with a probe on each every MonitorEvery while
// the game sends (MonitorIdleEvery between matches, which also keeps the sockets' mappings: a new mapping is another
// path). Over the last MonitorWindow probes, the game moves at once to a healthy spare when its route lost FailoverLost
// of them or is FailoverMargin slower, at most every FailoverHold: the server follows a game to its new address. When
// the game's route lost CopyLost of its last CopyWindow probes, each datagram of the game's also goes on a spare, and the
// server sends its own on both, until the route has lost nothing for CopyClean. Both ends keep only a datagram newer than
// the last they took, so a copy makes up for a lost one only when it comes before the next on the other route (one every
// 16 ms): the spare's median must be within CopySkew of the route's.
//
// Between matches (the game silent RepickIdle) the bridge times fresh sockets against its own, at most every
// RepickEvery, and keeps the best: the game's route changes only for one RepickMargin better.
var (
	MonitorEvery     = 200 * time.Millisecond
	MonitorIdleEvery = time.Second
	MonitorWindow    = 15
	FailoverLost     = 3
	FailoverMargin   = 25 * time.Millisecond
	FailoverHold     = 10 * time.Second
	CopyLost         = 2
	CopyWindow       = 50
	CopyClean        = time.Minute
	CopySkew         = 10 * time.Millisecond
	RepickIdle       = 20 * time.Second
	RepickEvery      = 5 * time.Minute
	RepickMargin     = 2 * time.Millisecond
)

// monitorID is the measure id of the monitor's probes; the measures count up from 1 and never reach it.
const monitorID = 1<<32 - 1

// route is one socket of the bridge's, and what its monitor probes found.
type route struct {
	c       Conn
	answers chan []byte // answers to the measures' probes

	mu      sync.Mutex
	next    uint32
	sent    map[uint32]time.Time
	samples []sample // the newest last, at most CopyWindow
	lostAt  time.Time
}

type sample struct {
	rtt  time.Duration
	lost bool
}

func newRoute(c Conn) *route {
	return &route{c: c, answers: make(chan []byte, 256), sent: map[uint32]time.Time{}}
}

func (r *route) push(s sample, now time.Time) {
	if s.lost {
		r.lostAt = now
	}
	r.samples = append(r.samples, s)
	if over := len(r.samples) - max(CopyWindow, MonitorWindow); over > 0 {
		r.samples = r.samples[over:]
	}
}

// monitor sends the route's next monitor probe, and counts the ones Wait has passed unanswered as lost.
func (r *route) monitor(now time.Time) {
	r.mu.Lock()
	for i, at := range r.sent {
		if now.Sub(at) >= Wait {
			delete(r.sent, i)
			r.push(sample{lost: true}, now)
		}
	}
	i := r.next
	r.next++
	r.sent[i] = now
	r.mu.Unlock()
	_, _ = r.c.Write(probe(monitorID, i))
}

func (r *route) answered(i uint32, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if at, ok := r.sent[i]; ok {
		delete(r.sent, i)
		r.push(sample{rtt: now.Sub(at)}, now)
	}
}

// stats is over the route's last n monitor probes: how many there are, how many were lost, the median of the others.
func (r *route) stats(n int) (count, lost int, median time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	last := r.samples[max(0, len(r.samples)-n):]
	var rtts []time.Duration
	for _, s := range last {
		if s.lost {
			lost++
		} else {
			rtts = append(rtts, s.rtt)
		}
	}
	if len(rtts) > 0 {
		slices.Sort(rtts)
		median = rtts[len(rtts)/2]
	}
	return len(last), lost, median
}

func (r *route) cleanSince(now time.Time) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return now.Sub(r.lostAt)
}

// Bridge carries datagrams between the game, which sends to local, and server through routes (Choose's sockets, the
// best first), until ctx ends; it then closes its sockets. n is how many fresh sockets a re-pick times. Probe answers
// are never passed to the game.
func Bridge(ctx context.Context, local Conn, routes []Conn, server netip.AddrPort, n int, log logx.Logger) {
	b := &bridge{local: local, server: server, n: n, log: log, lastMove: time.Now()}
	b.heard.Store(time.Now().UnixNano())
	for _, c := range routes {
		r := newRoute(c)
		b.routes = append(b.routes, r)
		b.read(r)
	}
	stop := context.AfterFunc(ctx, func() { local.Close() })
	defer stop()
	b.wg.Go(b.fromGame)
	b.wg.Go(func() { b.watch(ctx) })
	<-ctx.Done()
	b.mu.Lock() // a re-pick checks ctx under it, so after this none stores another route
	for _, r := range b.routes {
		r.c.Close()
	}
	b.mu.Unlock()
	b.wg.Wait()
	log.Infof("[route] The game's bridge closed.")
}

type bridge struct {
	local  Conn
	server netip.AddrPort
	n      int
	log    logx.Logger
	wg     sync.WaitGroup
	game   atomic.Pointer[netip.AddrPort]
	heard  atomic.Int64 // unix nanoseconds of the game's last datagram

	mu       sync.Mutex // held while a datagram of the game's goes out, and for a change of the routes
	routes   []*route   // the game's first
	copying  bool       // the game's route loses: its datagrams go on copyTo too
	copyTo   *route     // the spare that gets a copy of each datagram, or nil
	lastMove time.Time
}

func (b *bridge) fromGame() {
	buf := make([]byte, 65535)
	for {
		n, from, err := b.local.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // a reset from an earlier send (Windows)
		}
		b.game.Store(&from)
		b.mu.Lock()
		b.heard.Store(time.Now().UnixNano())
		_, _ = b.routes[0].c.Write(buf[:n])
		if b.copyTo != nil {
			_, _ = b.copyTo.c.Write(buf[:n])
		}
		b.mu.Unlock()
	}
}

// read carries what comes on r's socket to the game, the monitor's answers to r and the measures' to r.answers, until
// the socket closes. Every route's socket is read: the server answers the game on the route it last moved to.
func (b *bridge) read(r *route) {
	b.wg.Go(func() {
		buf := make([]byte, 65535)
		for {
			n, err := r.c.Read(buf)
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			if isRoute(buf[:n]) { // the game never gets one
				if !isAnswer(buf[:n]) {
					continue
				}
				if binary.BigEndian.Uint32(buf[8:]) == monitorID {
					r.answered(binary.BigEndian.Uint32(buf[12:]), time.Now())
					continue
				}
				select {
				case r.answers <- append([]byte(nil), buf[:n]...):
				default:
				}
				continue
			}
			if to := b.game.Load(); to != nil {
				_, _ = b.local.WriteToUDPAddrPort(buf[:n], *to)
			}
		}
	})
}

// watch runs the monitor, the moves, the copies and the re-picks.
func (b *bridge) watch(ctx context.Context) {
	tick := time.NewTicker(MonitorEvery)
	defer tick.Stop()
	lastPick, lastIdleProbe := time.Now(), time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		silent := now.Sub(time.Unix(0, b.heard.Load()))
		if silent >= RepickIdle && now.Sub(lastPick) >= RepickEvery {
			b.repick(ctx)
			lastPick = time.Now()
			continue
		}
		if silent >= 2*time.Second { // between matches: the slow monitor, which keeps the mappings
			if now.Sub(lastIdleProbe) < MonitorIdleEvery {
				continue
			}
			lastIdleProbe = now
		}
		b.mu.Lock()
		routes := slices.Clone(b.routes)
		b.mu.Unlock()
		for _, r := range routes {
			r.monitor(now)
		}
		b.decide(now)
	}
}

// healthiest is the spare with the lowest median of those with a full window and at most one lost probe in it, or nil.
func (b *bridge) healthiest() (*route, time.Duration) {
	var pick *route
	var best time.Duration
	for _, r := range b.routes[1:] {
		count, lost, median := r.stats(MonitorWindow)
		if count < MonitorWindow || lost > 1 {
			continue
		}
		if pick == nil || median < best {
			pick, best = r, median
		}
	}
	return pick, best
}

// decide moves the game off a failing route and turns the copies on and off; b.mu is not held.
func (b *bridge) decide(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.routes) < 2 {
		return
	}
	cur := b.routes[0]
	spare, spareMedian := b.healthiest()
	count, lost, median := cur.stats(MonitorWindow)
	if spare != nil && count >= MonitorWindow && now.Sub(b.lastMove) >= FailoverHold &&
		(lost >= FailoverLost || median > spareMedian+FailoverMargin) {
		k := slices.Index(b.routes, spare)
		b.routes[0], b.routes[k] = spare, cur
		b.lastMove = now
		b.log.Infof("[route] The game's route lost %d of %d probes at %v; it moved to a spare at %v.", lost, count, median, spareMedian)
		cur = spare
	}
	_, lostLong, curMedian := cur.stats(CopyWindow)
	switch {
	case !b.copying && lostLong >= CopyLost:
		b.copying = true
	case b.copying && cur.cleanSince(now) >= CopyClean:
		b.copying = false
		b.log.Infof("[route] The game's route lost nothing for %v; the copies stopped.", CopyClean)
	}
	was := b.copyTo
	b.copyTo = nil
	if b.copying {
		b.copyTo = b.closest(curMedian, was)
	}
	if was == nil && b.copyTo != nil {
		b.log.Infof("[route] The game's route lost %d of its last %d probes; each datagram also goes on a spare.", lostLong, CopyWindow)
	}
}

// closest is the healthy spare whose median is nearest median, within CopySkew; nil when none is. The spare the copies
// go on now (was) keeps them while it qualifies: spares of one level trade places as their medians jitter, and each
// change of address costs the server a new one to follow.
func (b *bridge) closest(median time.Duration, was *route) *route {
	var pick *route
	var gap time.Duration
	for _, r := range b.routes[1:] {
		count, lost, m := r.stats(MonitorWindow)
		d := max(m-median, median-m)
		if count < MonitorWindow || lost > 1 || d > CopySkew {
			continue
		}
		if r == was {
			return r
		}
		if pick == nil || d < gap {
			pick, gap = r, d
		}
	}
	return pick
}

// repick times n fresh sockets and the bridge's own at once, and keeps the best as its routes: the game's route changes
// only for one RepickMargin better, and nothing changes when the game sent while it measured.
func (b *bridge) repick(ctx context.Context) {
	heard := b.heard.Load()
	b.mu.Lock()
	mine := slices.Clone(b.routes)
	b.mu.Unlock()
	fresh := dial(b.server, b.n)
	probers := make([]prober, 0, len(mine)+len(fresh))
	for _, r := range mine {
		probers = append(probers, prober{send: func(p []byte) error { _, err := r.c.Write(p); return err }, answers: r.answers})
	}
	stops := make([]func(), len(fresh))
	for i, c := range fresh {
		var p prober
		p, stops[i] = own(c)
		probers = append(probers, p)
	}
	times := measure(ctx, probers, Rounds+FinalRounds)
	for _, s := range stops {
		s()
	}
	all := make([]int, len(probers))
	for i := range all {
		all[i] = i
	}
	order := rank(times, all)
	if len(order) > 0 && order[0] != 0 && times[order[0]].Score()+RepickMargin >= times[0].Score() {
		order = append([]int{0}, slices.DeleteFunc(order, func(i int) bool { return i == 0 })...) // the game's stays
	}
	order = order[:min(len(mine), len(order))]
	b.mu.Lock()
	changed := len(order) > 0 && b.heard.Load() == heard && ctx.Err() == nil // never change a match under way
	var next []*route
	if changed {
		for _, i := range order {
			if i < len(mine) {
				next = append(next, mine[i])
			} else {
				r := newRoute(fresh[i-len(mine)])
				b.read(r)
				next = append(next, r)
			}
		}
		moved := next[0] != mine[0]
		b.routes, b.copyTo, b.copying = next, nil, false
		if moved {
			b.lastMove = time.Now()
			b.log.Infof("[route] Between matches the game moved to a better route: %v, was %v.", times[order[0]].Median(), times[0].Median())
		}
	}
	b.mu.Unlock()
	for i := range probers {
		kept := changed && slices.Contains(order, i)
		switch {
		case i < len(mine) && changed && !kept:
			mine[i].c.Close() // a route the re-pick dropped
		case i >= len(mine) && !kept:
			fresh[i-len(mine)].Close()
		}
	}
}
