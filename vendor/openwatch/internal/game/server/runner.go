// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"regexp"
	"runtime"
	"runtime/trace"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/link"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// inboxSize is how many datagrams may wait for a match: twelve games send about twelve datagrams per tick. A match that falls
// further behind loses its own datagrams (dropInboxFull), and no other match waits for it.
const inboxSize = 256

// brokenAfter is how many ticks in a row a match's update may panic before the match is given up: 5 s, far past a defect that passes.
// Its players go home, as they do from a match that is over, and the other matches never knew.
const brokenAfter = 5 * 62

// stuckAfter is how long one tick or call may take before the log says so, with the stacks, and before calls of the lobby stop waiting
// for the runner (do): a goroutine cannot be stopped from outside, so
// that match's games go on waiting and the others do not.
const stuckAfter = 5 * time.Second

// tickFirstWait is how long the oldest datagram waiting may have waited and still wait for a tick that is due (takeWaiting). Each
// command a datagram carries is stepped when it is handled, so draining twelve games' queue before a due tick began the ticks
// late and sent their frames at a phase that wandered past the client's interpolation. Past this wait the datagrams go first and
// the due slot is given up for them (passSlot), as a late tick skips it, so the queue cannot grow while the ticks run long.
// 20 ms, from a model of the runner fitted to the logs of 2026-11-28 (moderate load, p99s): the ticks begin 1 ms late, not 20;
// the frames' phase spreads 14 ms, not 24; a command waits 30 ms, not 21; 10% of the slots are skipped, not 6%. 16 ms skipped
// 12%, 24 ms let commands wait 32 ms.
const tickFirstWait = 20 * time.Millisecond

// maxPassed is how many due slots in a row takeWaiting gives up for the datagrams: a queue whose commands alone take more than
// the ticks' interval still leaves a tick every fourth slot (64 ms), where giving up every slot ran none. In the model it never
// held a tick back at the loads of the logs.
const maxPassed = 3

// abandonAfter is how long one tick or call may take before the match is given up (abandon): far past a stall a healthy match or a
// slow disk has, and short enough that its players are not left waiting for a match that will not come back.
const abandonAfter = 30 * time.Second

// A runner is one match's goroutine. It alone owns the match and all that is the match's: its games' links, the handoffs, its
// tick, the datagrams of its links and its recording. So the match's code takes no locks of its own, and neither a slow match
// nor a call of the lobby makes another match late. The match is made in place by RestartMatch, so a game's link stays on its
// runner for as long as it lives.
//
// Others reach a runner by do, which runs a function between its ticks. An offline server has no goroutines: its caller steps
// each runner in turn (offline.go), through the same code.
type runner struct {
	server *Server
	id     gamehost.MatchID // of the match: it never changes
	card   uint64
	calls  chan func()
	inbox  chan datagram
	done   chan struct{} // closed when the goroutine ended
	first  time.Time     // when its first tick is due

	accounts map[uint64]bool // who ever had a seat here: guarded by server.mu
	// dropping is the player whose game drop is taking it out of the match (drop), for its Left's Dropped.
	dropping    Player
	rankedDrops atomic.Bool // a drop was reported or queued and its rejoin period stayed open

	reserved float64       // the cores it has room for (capacity.go): guarded by server.mu
	cost     atomic.Uint64 // the share of a core its last window took, as float64 bits (publishCost)
	skipped  atomic.Uint64 // the share of its ticks its last window skipped, as float64 bits (publishSkipped)
	// datagramWait, lastLate and lastTook are how long the datagram now handled waited, and how late the last tick began and what it took;
	// pingsDue is when the round trips are next told (tellPings). Its own goroutine's.
	datagramWait, lastLate, lastTook time.Duration
	pace                             sendPace // the ticks between its datagrams (EnvSendEvery)
	pingsDue                         time.Time
	ended                            atomic.Bool // its match has ended: what is left of it takes no room

	// handledSince is what handling the datagrams took since the last tick ended: a slow tick's trace counts them with it (slowTrace),
	// as a twelve-player match's overload was half of each (CC39, 2026-11-30: tick 8 to 10 ms, its datagrams 6 to 7). Its own goroutine's.
	handledSince time.Duration
	// skips are the ticks skipped since skipsFrom, within slowSkipsIn: as many as slowSkips leave a trace (slowTrace.overload).
	skips     int
	skipsFrom time.Time

	workBegan atomic.Int64 // when the tick or call that runs now began, in Unix nanoseconds; 0 between them
	nextDue   atomic.Int64 // when the runner's next tick is due, in Unix nanoseconds; 0 while it has not said (gcBetween)
	saidStuck atomic.Bool  // the log has said this tick or call is stuck
	cache     atomic.Int32 // the last-level cache its match keeps to, from 1 (placeMatches); 0: none given
	abandoned atomic.Bool  // given up while stuck (abandon): should the tick ever end, the goroutine ends with it

	// Everything below belongs to the runner's goroutine.

	confined  int32 // Server.confined as keepToCache last saw it
	keptTo    int32 // the cache its thread was last put on (keepToCache); locked: it has a thread of its own
	locked    bool
	goesFirst bool // its thread goes before the process's others (goFirst)

	commandScratch [commands.MaxCommands]commands.Command

	match      Match // nil before it is listed and once it has ended
	handoffs   map[uint64]*handoff
	clients    map[uint64]*Client
	sentHome   map[Player]bool
	idleBooted map[Player]bool   // the players bootPlayer sent home for inactivity: their Left is Dropped, for a rejoin
	admins     map[uint64]bool   // the admins who ever had a seat here
	seats      map[Player]uint64 // the connection of each player's hand-off (gamehost.Left)
	left       []gamehost.Event  // the leaves and team changes not reported yet, in order (reportLeaves)
	tick       int
	timing     tickTiming
	recordings map[Match]*recording // the matches recorded (record.go): the one made, and those it replaced
	panics     int                  // the ticks in a row whose update panicked
	broken     bool                 // the match was given up: it runs no more
	noShow     Player               // the player whose Leave runs because its game never connected
	cancelled  int                  // 1: a player left the ranked match early (leftEarly, cancelEarly); 2: cancelled (cancel)
	// finishedMatch is the custom game's match whose finish the lobby was told of (matchFinished), at finishedAt.
	finishedMatch Match
	finishedAt    time.Time
	// held is the oldest datagram waiting, taken off the inbox to see how long it waited (takeWaiting) while holding; passed is
	// how many due slots in a row were given up for the datagrams (passSlot).
	held    datagram
	holding bool
	passed  int
}

// newRunner is a runner that does not run yet: the caller gives it its match first, and then starts it.
func (s *Server) newRunner() *runner {
	r := &runner{
		server: s, calls: make(chan func()), inbox: make(chan datagram, inboxSize), done: make(chan struct{}),
		accounts: map[uint64]bool{}, handoffs: map[uint64]*handoff{}, clients: map[uint64]*Client{}, sentHome: map[Player]bool{}, idleBooted: map[Player]bool{}, admins: map[uint64]bool{}, seats: map[Player]uint64{},
		tick: s.tick,
	}
	if !s.detached {
		r.tick, r.first = s.firstTick()
	}
	return r
}

// firstTick is the tick a new runner's next one follows and when that one is due. A tick's number comes from the time since the
// server began, so that every match runs by the same numbering without sharing a counter. Each match's ticks are due at a phase of
// their own, so that the matches' work and sends do not all land together.
func (s *Server) firstTick() (int, time.Time) {
	s.mu.Lock()
	phase := time.Duration(s.madeRunners%8) * s.cfg.TickInterval / 8
	s.madeRunners++
	s.mu.Unlock()
	n := int(time.Since(s.began)/s.cfg.TickInterval) + 1
	return FirstTick + n - 1, s.began.Add(time.Duration(n)*s.cfg.TickInterval + phase)
}

// start lists the runner and starts its goroutine.
func (r *runner) start() {
	s := r.server
	s.mu.Lock()
	s.runners = append(s.runners, r)
	s.placeMatches()
	if s.stopped {
		s.mu.Unlock()
		s.forget(r)
		close(r.done)
		return
	}
	if !s.detached {
		s.runs.Add(1)
	}
	s.mu.Unlock()
	if !s.detached {
		go r.run()
	}
}

// forget takes the runner off the server's lists.
func (s *Server) forget(r *runner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runnerGone = time.Now()
	if _, yields := s.yields[r.id]; yields {
		s.yields[r.id] = s.runnerGone
	}
	if i := slices.Index(s.runners, r); i >= 0 {
		s.runners = slices.Delete(s.runners, i, i+1)
		s.placeMatches()
	}
	for conn, route := range s.routes {
		if route.runner == r {
			delete(s.routes, conn)
		}
	}
	s.countGames()
}

// do runs f on the runner's goroutine, between its ticks, and reports false when the runner has ended or is stuck (f did not run). A
// panic in f goes on in the caller, as if f had run there. It waits for the tick that runs now, so it is called with no lock held and
// never on a runner's goroutine. A stuck runner answers at once, so the lobby, which holds its state lock during most calls, waits on
// it once and not on every call, and no goroutine stays blocked here behind a call given up on.
func (r *runner) do(f func()) bool {
	if r.server.detached {
		f()
		return true
	}
	reply := make(chan error, 1)
	run := func() {
		if p := contained(f); p != nil {
			reply <- p
			return
		}
		reply <- nil
	}
	if r.stuck(time.Now()) {
		return false
	}
	look := time.NewTicker(time.Second)
	defer look.Stop()
	for queued := false; !queued; {
		select {
		case r.calls <- run:
			queued = true
		case <-r.done:
			return false
		case now := <-look.C:
			if r.stuck(now) {
				return false
			}
		}
	}
	if err := <-reply; err != nil { // once taken, it runs: the goroutine does nothing else first
		panic(err)
	}
	return true
}

// run is the runner's goroutine.
func (r *runner) run() {
	s := r.server
	defer s.runs.Done()
	defer close(r.done)
	defer s.forget(r)
	defer s.endAbandoned(r)
	defer r.safely("recording", func() { r.endRecordings("the server stopped") })
	defer func() {
		if m := r.match; m != nil {
			r.endReplay(m, replayStopWait)
		}
	}()
	next := r.first
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		inbox, wait := r.inbox, time.Until(next)
		if r.holding { // the datagram held goes on at once, before those that came after it
			inbox, wait = nil, 0
		}
		r.nextDue.Store(next.UnixNano())
		r.keepToCache()
		r.goFirst()
		if wait > 0 {
			s.gcBetween() // nothing to run until the tick or a datagram
			timer.Reset(wait)
		} else {
			timer.Reset(0)
		}
		select {
		case <-s.stop:
			return
		case d := <-inbox:
			r.held, r.holding = d, true
		case f := <-r.calls:
			began := time.Now()
			r.workBegan.Store(began.UnixNano())
			f()
			r.endWork()
			took := time.Since(began)
			r.timing.calls.add(took)
			s.traces.note(took, began, "a call on the match")
		case <-timer.C:
		}
		if r.abandoned.Load() {
			return
		}
		next = r.takeWaiting(next)
		next = r.runDue(next, time.Now())
		if r.abandoned.Load() || r.over() {
			return
		}
	}
}

// over reports whether nothing is left for the runner: its match has ended, and no link is left of it.
func (r *runner) over() bool {
	return r.match == nil && len(r.clients) == 0 && len(r.handoffs) == 0 && len(r.left) == 0
}

// takeDatagram handles a datagram of the queue.
func (r *runner) takeDatagram(d datagram) {
	began := time.Now()
	r.datagramWait = began.Sub(d.read)
	r.timing.waited.add(r.datagramWait)
	var owner Match // the game's commands run here: they are its match's work as its tick is
	if conn, ok := link.PeekConnection(d.data); ok {
		if c := r.clients[uint64(conn)]; c != nil {
			owner = c.match
		}
	}
	r.safely("datagram", func() { r.handleDatagram(d.data, d.from) })
	took := time.Since(began)
	r.timing.handling += took
	r.handledSince += took
	if owner != nil {
		r.timing.spent(owner, took)
	}
}

// takeWaiting handles the datagrams that wait now, oldest first, and returns when the next tick is due. A due tick goes before them
// (tickFirstWait): the oldest is taken off the inbox to see how long it waited, and is held for right after the tick unless that is
// past tickFirstWait; then the due slot is given up for them (passSlot), at most maxPassed in a row. A server that runs every tick
// (EnvTickCatchUp) gives none up: the datagrams go first, and the tick after them. While ticks run over their interval one is due at
// every turn of the loop, so taking one datagram per turn fell behind twelve games' twelve datagrams per tick for as long as that
// lasted, and the commands the ticks ran were ever older (TestDatagramsDoNotPileUpWhileTicksRunLong). Those that come meanwhile wait
// for the next turn, so that the calls get theirs.
func (r *runner) takeWaiting(next time.Time) time.Time {
	n := len(r.inbox)
	if r.holding {
		n++
	}
	for ; n > 0; n-- {
		if !r.holding {
			select {
			case r.held = <-r.inbox:
				r.holding = true
			default:
				return next
			}
		}
		if now := time.Now(); !now.Before(next) {
			if now.Sub(r.held.read) <= tickFirstWait {
				return next // the tick goes first, the datagram right after it
			}
			if c := r.server.cfg.CatchUp; c == nil || !c() {
				if r.passed >= maxPassed {
					return next
				}
				next = r.passSlot(next, now)
			}
		}
		d := r.held
		r.held, r.holding = datagram{}, false
		r.tellGrid(d.read, next)
		r.takeDatagram(d)
	}
	return next
}

// passSlot gives the tick due at due up for the datagrams that waited past tickFirstWait: its number is skipped, with those of the
// slots since, as a late tick skips them (nextTickAfter). It returns when the next tick is due.
func (r *runner) passSlot(due, now time.Time) (next time.Time) {
	next = now.Add(tickInterval)
	r.safely("tick schedule", func() {
		var missed int
		next, missed = nextTickAfter(due, now, r.tickInterval())
		r.tick += missed + 1
		r.timing.missed += missed + 1
	})
	r.passed++
	return next
}

// GridTicker is a match told, before each datagram it is handed, the tick the server's grid had reached when the datagram came: a
// stall holds the match's own tick back while its clients' frames go on with real time, and their commands' pace is judged against
// the grid's (match.GridTick).
type GridTicker interface {
	GridTick(tick int)
}

// tellGrid tells the match the tick the grid had reached when a datagram read at read came, the next tick due at next: the latest
// tick's number while the next is not due, else the next's and the slots since (nextTickAfter). The datagrams are handled in the
// order they came, so the number does not go back.
func (r *runner) tellGrid(read, next time.Time) {
	g, ok := r.match.(GridTicker)
	if !ok {
		return
	}
	tick := r.tick
	if !read.Before(next) {
		r.safely("tick schedule", func() {
			_, missed := nextTickAfter(next, read, r.tickInterval())
			tick += 1 + missed
		})
	}
	g.GridTick(tick)
}

// runDue runs what the runner owes after an event: the tick, when its time has come, and the report of the players who left. It
// returns when the next tick is due.
func (r *runner) runDue(next, now time.Time) time.Time {
	if !now.Before(next) {
		r.passed = 0
		next = r.followingTick(next, now)
		r.safely("tick", func() { r.runTick(r.server.clock.at(r.now())) })
	}
	if r.abandoned.Load() { // the lobby has been told its players left (abandon)
		return next
	}
	r.safely("leaves", r.reportLeaves)
	r.safely("held datagrams", func() {
		for _, c := range r.clients {
			c.flushHeld(now)
		}
	})
	return next
}

// TickRater is a match whose ticks may run slower than the server's (a slow motion): TickRate is the rate of the tick after the
// latest one, 1 for the server's.
type TickRater interface {
	TickRate() float64
}

// minTickRate is the slowest the runner lets a match's ticks run: a guard (the slowest the game data asks for is 0.05, a boss's arrival 0x0CE0 n3), so that a
// rate of 0 cannot hold the match's runner for good.
const minTickRate = 0.01

// tickInterval is the time from the latest tick to the next: the server's interval over the match's rate (TickRater). The
// clients run their command frames at the game speed (their world clock's step scales the frame's time before the
// command frame accumulator takes it), so the match's ticks, which are their command frames, run at it too.
func (r *runner) tickInterval() time.Duration {
	interval := r.server.cfg.TickInterval
	if tr, ok := r.match.(TickRater); ok {
		if rate := tr.TickRate(); rate < 1 {
			interval = time.Duration(float64(interval) / max(rate, minTickRate))
		}
	}
	return interval
}

// followingTick is when the tick after the one due at due is due. If working that out panics, it is one tick from now.
func (r *runner) followingTick(due, now time.Time) (next time.Time) {
	next = now.Add(tickInterval)
	r.safely("tick schedule", func() {
		var missed int
		interval := r.tickInterval()
		if c := r.server.cfg.CatchUp; c != nil && c() {
			next, missed = catchUpTick(due, now, interval)
		} else {
			next, missed = nextTickAfter(due, now, interval)
		}
		r.tick += missed
		r.timing.missed += missed
		r.lastLate = now.Sub(due)
		r.timing.late.add(r.lastLate)
		r.server.traces.note(now.Sub(due), now, "the wait for a tick")
		r.noteSkips(missed, now)
	})
	return next
}

func (r *runner) safely(step string, f func()) { r.server.safely(step, f) }

// emitSecurity delivers a high-confidence security signal to Config.OnSecurityEvent without letting a callback panic stop the runner.
func (r *runner) emitSecurity(ev SecurityEvent) {
	if r == nil || r.server == nil || r.server.cfg.OnSecurityEvent == nil {
		return
	}
	r.safely("security event", func() { r.server.cfg.OnSecurityEvent(ev) })
}

// noteSkips counts the ticks skipped at now, and leaves a trace when slowSkips were skipped within slowSkipsIn: an overload of
// ticks a little over their interval skips them one by one, and no one step of it is slowTraceOver.
func (r *runner) noteSkips(missed int, now time.Time) {
	if missed <= 0 {
		return
	}
	if r.skips == 0 || now.Sub(r.skipsFrom) > slowSkipsIn {
		r.skips, r.skipsFrom = 0, now
	}
	r.skips += missed
	if r.skips >= slowSkips {
		r.server.traces.overload(now, fmt.Sprintf("%d ticks skipped in %.1f s", r.skips, now.Sub(r.skipsFrom).Seconds()))
		r.skips = 0
	}
}

func (r *runner) now() time.Time { return r.server.now() }

func (r *runner) runTick(now float64) {
	s := r.server
	r.tick++
	at := r.now()
	began := time.Now() // what the tick costs is real time, whatever the server's clock
	r.timing.clients += len(r.clients)
	r.workBegan.Store(began.UnixNano())
	region := trace.StartRegion(context.Background(), "tick")
	defer func() {
		r.endWork()
		took := time.Since(began)
		r.lastTook = took
		r.tellPings(at)
		region.End()
		r.pace.note(took, at)
		r.timing.note(took, at, s.cfg.Log)
		busy := took + r.handledSince
		if busy >= slowTraceOver { // the text only for a trace
			s.traces.note(busy, began, fmt.Sprintf("a tick (%.1f ms) and the datagrams handled since the last (%.1f ms)", ms(took), ms(r.handledSince)))
		}
		r.handledSince = 0
		r.publishCost(r.timing.lastBusy)
		r.publishSkipped(r.timing.lastSkipped)
	}()
	defer r.safely("recording", r.flushRecordings)
	every := r.sendEvery(at)
	r.safely("recording", func() { r.recordTicks(at, now, every) })
	conns := make([]uint64, 0, len(r.handoffs))
	for conn := range r.handoffs {
		conns = append(conns, conn)
	}
	slices.Sort(conns)
	// A match, a game or a handoff that panics ends its own step of the tick and no other.
	for _, conn := range conns {
		h := r.handoffs[conn]
		if !at.Before(h.deadline) {
			r.letGo(conn)
			if !h.deadline.IsZero() { // zero: the lobby gave the seat back
				r.noShow = h.player
			}
			r.safely("tick", func() { h.match.Leave(h.player, "did not connect") })
			r.noShow = nil
		}
	}
	for _, c := range r.sortedClients() {
		r.safely("datagram", func() { c.takeEarly(r.tick, false) })
	}
	if m := r.match; m != nil && !r.broken {
		updating := time.Now()
		if p := contained(func() { m.Update(now, r.tick, every) }); p != nil {
			s.failed("tick", p)
			r.panics++
		} else {
			r.panics = 0
		}
		r.timing.spent(m, time.Since(updating))
		if r.panics >= brokenAfter {
			r.giveUp(m)
		}
		r.safely("tick", func() { r.reportResults(m) })
		r.safely("tick", func() {
			if r.rankedDrops.Load() && gameOver(m) {
				r.closeRejoins()
			}
			r.cancelEarly(m)
			if finished(m) {
				r.matchFinished(m, at)
			}
		})
	}
	for _, c := range r.sortedClients() {
		r.safely("tick", func() {
			if c.restart != nil {
				c.finishRestart(at, now)
			}
			switch {
			case c.overfull:
				r.drop(c) // it was said why when the records piled up
			case at.Sub(c.heard) > s.cfg.Silence:
				c.logf("[!] no datagrams for %d s, dropping the game", int(s.cfg.Silence.Seconds()))
				r.drop(c)
			case c.leavingSince != nil && at.Sub(*c.leavingSince) >= s.cfg.LeaveGrace:
				c.logf("[!] still here after 20304, dropping the game")
				r.drop(c)
			case c.open && r.tick%every == 0:
				c.watchLink(at)
				sending := time.Now()
				c.sendFrame(r.tick)
				r.timing.spent(c.match, time.Since(sending))
			}
		})
	}
	if m := r.match; m != nil {
		ended := false // a match that cannot say whether it has ended stays
		r.safely("tick", func() { ended = m.Ended() })
		if ended || (r.broken && len(r.clients) == 0 && len(r.handoffs) == 0) {
			// the results its last leaves noted (a leaver's, match.leaverResult) go before it does: a drop in this tick's
			// client loop ends a match after the tick's reportResults
			r.safely("tick", func() { r.reportResults(m) })
			r.closeRejoins()
			r.endReplay(m, 0)
			r.match = nil
			r.ended.Store(true)
			r.safely("tick", func() { r.forgetSentHome(m) })
		}
	}
}

// sendEvery is the ticks between the datagrams from this tick on (sendPace), which the match builds its frames for: a change is
// said in the log and counted in the tick figures.
func (r *runner) sendEvery(at time.Time) int {
	value := ""
	if f := r.server.cfg.Pace; f != nil {
		value = f()
	}
	every, changed := r.pace.next(value, r.server.cfg.SendEvery, r.tick, at)
	if every > 1 {
		r.timing.slower++
	}
	if changed {
		r.timing.paced++
		if m := r.match; m != nil {
			r.server.cfg.Log.Infof("[game] %s: frames every %d ticks now (cost %.2f ms)", labelOf(m), every, ms(r.pace.mean))
		}
	}
	return every
}

// giveUp ends a match whose every tick panics: it runs no more and its players go home.
func (r *runner) giveUp(m Match) {
	r.broken = true
	r.closeRejoins()
	r.server.cfg.Log.Warnf("[game] %s is given up: %d ticks in a row failed; its games go home", labelOf(m), r.panics)
	r.endReplay(m, 0)
	r.safely("tick", func() { r.sendFinishedHome(m) })
	if retired, ok := m.(Retirer); ok { // its files closed now, not when the GC finds them; it reads as ended
		r.safely("tick", retired.Retire)
	}
}

// stuck reports whether one tick or call has run for stuckAfter by now.
func (r *runner) stuck(now time.Time) bool { return r.working(now) >= stuckAfter }

// working is how long the tick or call that runs now has run; 0 between them.
func (r *runner) working(now time.Time) time.Duration {
	began := r.workBegan.Load()
	if began == 0 {
		return 0
	}
	return now.Sub(time.Unix(0, began))
}

// endWork says the tick or call that ran has ended.
func (r *runner) endWork() {
	r.workBegan.Store(0)
	r.saidStuck.Store(false)
}

// checkStuck logs the runners that have been in one tick or call for long, once per tick or call, and gives up those in it for
// abandonAfter.
func (s *Server) checkStuck(now time.Time) {
	for _, r := range s.listedRunners() {
		if r.stuck(now) && !r.saidStuck.Swap(true) {
			s.cfg.Log.Warnf("[game] a match has been in one tick or call for over %.0f s; the goroutines:\n%s", stuckAfter.Seconds(), stacks())
		}
		if r.working(now) >= abandonAfter {
			s.abandon(r)
		}
	}
}

// abandon gives up a stuck match: a goroutine cannot be stopped from outside, and nothing of the match may be touched from here, so
// its games get nothing more. The lobby hears at once that each player who had a seat left, so a lookup finds them in no match and they
// can play again, and the match is off the lists, so no new player is sent to it. What the goroutine holds stays counted against the
// machine's room (admit). GameLeft is safe for a player who left earlier: all it does for one is by this match's id. No Card: the
// server failed them, so it counts for no leave history.
// shortcut: no Ranked either, so a ranked match's VERSUS roster stays on the client until its next ranked match; upgrade if abandons are not rare.
func (s *Server) abandon(r *runner) {
	s.cfg.Log.Warnf("[game] a match has been in one tick or call for over %.0f s: it is given up, its players are free to play again", abandonAfter.Seconds())
	s.mu.Lock()
	accounts := slices.Sorted(maps.Keys(r.accounts))
	s.abandoned = append(s.abandoned, r)
	delete(s.yields, r.id) // its goroutine and its memory are still there
	s.mu.Unlock()
	r.abandoned.Store(true)
	s.forget(r)
	for _, account := range accounts {
		s.emit(gamehost.Left{Account: account, Match: r.id})
	}
	if r.rankedDrops.Swap(false) {
		s.emit(gamehost.Finished{Match: r.id, RejoinsClosed: true})
	}
}

// endAbandoned says the goroutine of a runner given up has ended: what it held no longer counts.
func (s *Server) endAbandoned(r *runner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.Index(s.abandoned, r); i >= 0 {
		s.abandoned = slices.Delete(s.abandoned, i, i+1)
	}
}

// stacks is every goroutine's stack without the argument values a full trace prints (they can hold keys).
func stacks() string {
	buf := make([]byte, 4<<20)
	return stackArguments.ReplaceAllString(string(buf[:runtime.Stack(buf, true)]), "(...)\n")
}

var stackArguments = regexp.MustCompile(`\(0x[^\n]*\)\n|\(\.\.\.\)\n|\({[^\n]*\)\n`)

// A game moves to another address when roamRun new datagrams in a row came from it with none from its own between (a
// router that gave it a new port: about 33 ms), or when its own has been silent roamQuiet. A launcher that sends each
// datagram on two routes (internal/gameroute) has both arrive, so the game stays on its address, and while the copies
// come (copyFresh) the server's datagrams go to both: each side keeps the first copy.
const (
	roamRun   = 3
	roamQuiet = 200 * time.Millisecond
	copyFresh = time.Second
)

// copyAge is how many datagrams back a copy may be: one older is a replay, which never makes copies go to its address.
const copyAge = 64

// heardFrom notes a datagram of the game's that opened from addr; isNew is whether its seq was new, back how far behind
// the newest it is when not. It reports whether the game moved there (the datagram counts either way). Copies go only
// to the IP the game is on (a launcher's routes share its IP), and only for recent datagrams: one who replays a datagram
// of the game's from another IP, or an old one, never has the match's datagrams sent to it.
func (c *Client) heardFrom(from *net.UDPAddr, isNew bool, back uint32, at time.Time) (moved bool) {
	if sameAddr(from, c.addr) {
		c.addrHeard, c.otherRun = at, 0
		return false
	}
	if !isNew && (back >= copyAge || c.addr == nil || !from.IP.Equal(c.addr.IP)) {
		return false
	}
	if !sameAddr(from, c.other) {
		c.other, c.otherRun = from, 0
	}
	c.otherHeard = at
	if !isNew {
		return false
	}
	c.otherRun++
	if c.addr != nil && c.otherRun < roamRun && at.Sub(c.addrHeard) < roamQuiet {
		return false
	}
	c.addr, c.addrHeard, c.other, c.otherRun = from, at, nil, 0
	return true
}

// copyTo is the other address the game's copies come from while they are fresh, nil when none come or it is on another
// IP than the game's.
func (c *Client) copyTo(now time.Time) *net.UDPAddr {
	if c.other == nil || now.Sub(c.otherHeard) >= copyFresh || !c.other.IP.Equal(c.addr.IP) {
		return nil
	}
	return c.other
}

// sameAddr reports whether two datagram sources are one address and port, an IPv4 address as four bytes or as sixteen alike.
func sameAddr(a, b *net.UDPAddr) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Port == b.Port && a.Zone == b.Zone && a.IP.Equal(b.IP)
}

func (r *runner) sortedClients() []*Client {
	out := make([]*Client, 0, len(r.clients))
	for _, c := range r.clients {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b *Client) int { return cmp.Compare(a.conn, b.conn) })
	return out
}

// letGo gives up a handoff: its connection is free again.
func (r *runner) letGo(conn uint64) {
	delete(r.handoffs, conn)
	r.server.closeRoute(conn)
}

// drop closes a client's link and takes its player out of the match.
func (r *runner) drop(c *Client) {
	if c.closed {
		return
	}
	c.closed = true
	if r.clients[c.conn] == c {
		delete(r.clients, c.conn)
		r.server.closeRoute(c.conn)
	}
	if c.open && c.leavingSince == nil && !r.sentHome[c.player] && c.restart == nil {
		if d, ok := c.match.(Disconnecter); ok {
			d.Disconnected(c.player)
		}
		r.dropping = c.player
		defer func() { r.dropping = nil }()
	}
	c.match.Leave(c.player, "left")
}

// playerLeft is the match's onLeave. The event is made now, while the match is still listed: a match that lost its last player ends
// before the lobby is told.
func (r *runner) playerLeft(p Player) { r.playerLeftOf(nil, p) }

// playerLeftOf is playerLeft of the match of (nil: the runner's). A match a restart replaced (restart) keeps the id, and a player
// it sent home before the restart, or a hand-off the restart gave no seat, leaves it after the runner moved on: its Left is still
// the lobby's to hear (the room's teams, ranked leaves and lobbies keep the seat until then), unless the account plays on in the
// new match, whose seat that Left would end.
func (r *runner) playerLeftOf(of Match, p Player) {
	m := r.match
	idle := r.idleBooted[p]
	delete(r.idleBooted, p)
	if of != nil && of != m {
		if m != nil && seatedIn(m, p.Account()) {
			return
		}
		m = of
	}
	if m == nil || !slices.Contains(m.Players(), p) {
		return
	}
	// A drop of a match still on is Dropped: the lobby offers its player Rejoin Match (handlers' rejoin.go), back on its team
	// and in its role. Left by the leave menu (20304 first), sent home or restarting is no drop; booted for inactivity from a
	// competitive match is one, as retail let a player its inactivity kicked out of a competitive match rejoin it. Elsewhere
	// an idle boot stays a plain leave: the lobby reads Dropped to keep a custom game's seat (handlers' custom.go) and to
	// skip joinRunningMatch (leaving.go).
	ranked, card := m.Ranked(), m.Card()
	dropped := (r.dropping == p || idle && ranked && card != 0) && !m.Ended() && !gameOver(m) && !r.broken
	if dropped && ranked && card != 0 {
		r.rankedDrops.Store(true)
	}
	cancelled := r.cancelled == 2 && r.sentHome[p]
	if seat, ok := p.(interface{ Spared() bool }); ok && seat.Spared() {
		cancelled = true
	}
	r.left = append(r.left, gamehost.Left{Account: p.Account(), Name: p.Name(), Match: m.ID(), Ranked: ranked, Card: card,
		Team: p.Team(), Role: p.Role(), Dropped: dropped, Cancelled: cancelled, NoShow: r.noShow == p, Conn: r.seats[p]})
	if ranked && card != 0 && r.cancelled == 0 && !r.sentHome[p] && !m.Ended() && !gameOver(m) && !r.broken &&
		leftEarly(m) {
		r.cancelled = 1
		r.server.cfg.Log.Infof("[game] %s: %s left before its first %.0f s of play were over: the match is cancelled", labelOf(m), p.Name(), earlyLeave)
	}
}

// earlyLeave is how many seconds of play a ranked match has to have had for a leave not to cancel it for everyone
// (cancelEarly, #752). INFERRED from what players and a Blizzard designer wrote of retail: docs/KNOWN-GAPS.md
// gap-competitive-leaves.
const earlyLeave = 60.0

// Canceller is a match the game server can cancel (cancel): it files no result for the players sent home. With cheat (a cheater's
// match, or one that makes room for an admin's) it files none for the players whose games dropped either, and keeps no replay.
type Canceller interface {
	Cancel(cheat bool)
	// HasResult is false for the Practice Range and the Tutorial: CancelMatch leaves them alone.
	HasResult() bool
	// PlayedFor is the seconds since its doors first opened, 0 before.
	PlayedFor() float64
}

// leftEarly reports whether a leave now cancels the ranked match.
func leftEarly(m Match) bool {
	c, ok := m.(Canceller)
	return ok && c.PlayedFor() < earlyLeave
}

// cancelEarly ends a ranked match a player left before its first earlyLeave of play was over: its rejoins close and every
// other player goes home as from a finished match (sendFinishedHome), with no result: the match files none (Canceller), and their Left says
// Cancelled, so the lobby counts them no leave (handlers' leftEarly) and no rating (competitiveLeft). The one who left takes its
// leave, at once or when its rejoin closes.
func (r *runner) cancelEarly(m Match) {
	if r.cancelled != 1 {
		return
	}
	r.cancel(m, false, nil)
}

// cancelFor cancels the match for a cheater (CancelMatch) and tells the lobby before the players leave. A match that is no Canceller
// has no result to cancel.
func (r *runner) cancelFor(cheater uint64) error {
	m := r.match
	if c, ok := m.(Canceller); !ok || !c.HasResult() {
		return gamehost.ErrNoGameEnd
	}
	if r.cancelled == 2 || r.broken || gameOver(m) {
		return gamehost.ErrMatchEnded
	}
	r.server.cfg.Log.Infof("[game] %s is cancelled: a cheater played in it", labelOf(m))
	r.cancelTold(m, cheater, nil)
	return nil
}

// cancelTold cancels the match and tells the lobby before the players leave; cheater and going are as in Cancelled and cancel.
func (r *runner) cancelTold(m Match, cheater uint64, going []gamehost.PlayerSpec) {
	r.safely("recording", func() { r.recordCall(m, RecordedCall{Name: "cancel_match", Account: cheater}) })
	ev := gamehost.Cancelled{Match: m.ID(), Cheater: cheater}
	for _, p := range m.Players() {
		if !p.Gone() {
			ev.Accounts = append(ev.Accounts, p.Account())
		}
	}
	r.left = append(r.left, ev)
	r.cancel(m, true, going)
}

// cancel ends the match with no result and sends its players home (cancelEarly, cancelTold), but those in going: they go to an
// admin's match, and the lobby takes them out of this one.
func (r *runner) cancel(m Match, cheat bool, going []gamehost.PlayerSpec) {
	r.cancelled = 2
	if c, ok := m.(Canceller); ok {
		c.Cancel(cheat)
	}
	r.closeRejoins()
	r.sendFinishedHome(m, going...)
}

// seatedIn reports whether a player of the account is in the match and not gone.
func seatedIn(m Match, account uint64) bool {
	for _, q := range m.Players() {
		if q.Account() == account && !q.Gone() {
			return true
		}
	}
	return false
}

// teamSet queues the player's team as its match set it (TeamReporter): a change not reported yet that is the account's
// last event in the queue is replaced, so the lobby gets the latest team and the queue holds at most one change a player
// between two leaves. On the match's goroutine; reportLeaves sends it after the tick or call, off the match.
func (r *runner) teamSet(match gamehost.MatchID, p Player) {
	e := gamehost.TeamChanged{Account: p.Account(), Match: match, Team: p.Team()}
	for i := len(r.left) - 1; i >= 0; i-- {
		switch q := r.left[i].(type) {
		case gamehost.TeamChanged:
			if q.Account == e.Account && q.Match == e.Match {
				r.left[i] = e
				return
			}
			if q.Account != e.Account {
				continue
			}
		case gamehost.Left:
			if q.Account != e.Account {
				continue
			}
		}
		break
	}
	r.left = append(r.left, e)
}

// reportLeaves tells the lobby who left and whose team changed, in order. An event comes off the list before it is sent,
// so a panic loses that event only.
func (r *runner) reportLeaves() {
	for len(r.left) > 0 {
		e := r.left[0]
		r.left = r.left[1:]
		r.server.emit(e)
	}
}

// handleDatagram takes a datagram of a connection of this runner.
func (r *runner) handleDatagram(data []byte, from *net.UDPAddr) {
	s := r.server
	at := r.now()
	conn32, ok := link.PeekConnection(data)
	if !ok {
		s.drops.add(dropNotLink)
		return
	}
	conn := uint64(conn32)
	if c := r.clients[conn]; c != nil {
		r.recordIn(c.match, conn, data, from, at)
		packet, ok := c.cipher.Open(data)
		if !ok {
			s.drops.add(dropNotOpened)
			return
		}
		elsewhere, isNew := !sameAddr(from, c.addr), c.window.IsNew(packet.Seq)
		if c.heardFrom(from, isNew, c.window.Expected-1-packet.Seq, at) {
			c.logf("[+] the game moved to %s", from)
			s.routeAt(conn, from, c.match.Label())
		}
		if elsewhere && !isNew {
			s.drops.add(dropOldElsewhere)
			return
		}
		c.received(packet, at)
		return
	}
	h := r.handoffs[conn]
	if h == nil {
		s.drops.add(dropUnknown)
		return
	}
	r.recordIn(h.match, conn, data, from, at)
	cipher, err := link.NewCipher(h.h.KeyIn[:], h.h.KeyOut[:])
	if err != nil {
		s.drops.add(dropNotSYN)
		return
	}
	packet, ok := cipher.Open(data)
	if !ok || packet.Flags&link.SYN == 0 {
		s.drops.add(dropNotSYN)
		return
	}
	delete(r.handoffs, conn)
	c := &Client{
		server: s, runner: r, addr: from, conn: conn, cipher: cipher, player: h.player, match: h.match, heard: at, addrHeard: at,
		inFlight: map[uint32]*inFlight{}, parkedIn: map[uint32][]byte{}, pongs: map[uint32]jamcodec.Message{},
		frameBits: logsFrameBits(h.match),
	}
	if !h.player.Gone() { // one taken out before it connected only gets its 20304
		h.player.Attach(c)
	}
	r.clients[conn] = c
	s.routeAt(conn, from, h.match.Label())
	c.logf("[+] SYN for %s, connection %d%s", h.match.Label(), conn, s.othersAt(from, conn))
	c.received(packet, at)
}

// bootPlayer sends an AFK/script-booted player back to the menu (20304 LeaveGameID) once, or removes an offline seat.
func (r *runner) bootPlayer(p Player, reason string) {
	if p.Gone() || r.sentHome[p] {
		return
	}
	r.sentHome[p], r.idleBooted[p] = true, true // every boot is the match's inactivity boot (match.bootPlayer)
	if c := r.clientOf(p); c != nil && !c.closed {
		c.logf("[!] booting %s: %s (20304)", p.Name(), reason)
		c.goHome(r.now())
		return
	}
	r.match.Leave(p, reason)
}

// goingHome reports whether the server took the player out of its match (TakeOut, SendHome).
func (r *runner) goingHome(p Player) bool { return r.sentHome[p] }

// route is where a connection's datagrams go.
type route struct {
	runner *runner
	addr   string     // the game's address, once it connected
	ip     netip.Addr // its IP, which the packet budget counts the games of
	label  string     // its match, for the log
}

// countGames counts the connected games by IP for the packet budget (ipPerGame); s.mu is held. It runs when a game
// connects, moves or leaves, and the read goroutine reads the count without a lock.
func (s *Server) countGames() {
	games := map[netip.Addr]int{}
	for _, route := range s.routes {
		if route.ip.IsValid() {
			games[route.ip]++
		}
	}
	s.gamesByIP.Store(&games)
}

// gamesAt is how many games are connected from ip.
func (s *Server) gamesAt(ip netip.Addr) int {
	if games := s.gamesByIP.Load(); games != nil {
		return (*games)[ip]
	}
	return 0
}

// routeOf is the runner of a connection, nil when there is none.
func (s *Server) routeOf(conn uint64) *runner {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if route := s.routes[conn]; route != nil {
		return route.runner
	}
	return nil
}

// closeRoute frees a connection.
func (s *Server) closeRoute(conn uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.routes, conn)
	s.countGames()
}

// routeAt notes where a connection's game is.
func (s *Server) routeAt(conn uint64, addr *net.UDPAddr, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if route := s.routes[conn]; route != nil {
		route.addr, route.label = addr.String(), label
		route.ip = addr.AddrPort().Addr().Unmap()
		s.countGames()
	}
}

// othersAt names the other connections on this address, for the log: a game's links all share one socket.
func (s *Server) othersAt(addr *net.UDPAddr, except uint64) string {
	at := addr.String()
	s.mu.RLock()
	defer s.mu.RUnlock()
	var conns []uint64
	for conn, route := range s.routes {
		if conn != except && route.addr == at {
			conns = append(conns, conn)
		}
	}
	slices.Sort(conns)
	names := make([]string, 0, len(conns))
	for _, conn := range conns {
		names = append(names, strconv.FormatUint(conn, 10)+" ("+s.routes[conn].label+")")
	}
	if len(names) == 0 {
		return ""
	}
	return "; this address also has connection " + strings.Join(names, ", ")
}

// listedRunners is the runners, oldest first.
func (s *Server) listedRunners() []*runner {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.runners)
}

// runnersOf is the runners where the account ever had a seat, oldest first.
func (s *Server) runnersOf(account uint64) []*runner {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*runner
	for _, r := range s.runners {
		if r.accounts[account] {
			out = append(out, r)
		}
	}
	return out
}

// onPlayer runs f between the ticks of the first match with a player of the account for whom want holds, and reports whether there
// was one. Only the runners the account has a seat on are asked, so a lobby call waits for no other match. With no such match found and
// one of them stuck, the call fails (unanswered): the lobby must not take a stuck match's player for one in no match.
func (s *Server) onPlayer(account uint64, skip *gamehost.MatchID, want func(Player) bool, f func(r *runner, m Match, p Player)) bool {
	var unanswered bool
	for _, r := range s.runnersOf(account) {
		if skip != nil && r.id == *skip {
			continue
		}
		found := false
		ran := r.do(func() {
			if r.match == nil {
				return
			}
			for _, p := range r.match.Players() {
				if p.Account() == account && want(p) {
					found = true
					f(r, r.match, p)
					return
				}
			}
		})
		if found {
			return true
		}
		unanswered = unanswered || !ran && r.stuck(time.Now())
	}
	if unanswered {
		panic(gamehost.ErrUnavailable)
	}
	return false
}

// onMatch runs f between the ticks of the live match with the id, and reports whether there is one. A stuck match fails the call
// (onPlayer): it is not one that has ended.
func (s *Server) onMatch(id gamehost.MatchID, f func(r *runner, m Match)) bool {
	for _, r := range s.listedRunners() {
		if r.id != id {
			continue
		}
		found := false
		ran := r.do(func() {
			if r.match != nil {
				found = true
				f(r, r.match)
			}
		})
		if found {
			return true
		}
		if !ran && r.stuck(time.Now()) {
			panic(gamehost.ErrUnavailable)
		}
	}
	return false
}
