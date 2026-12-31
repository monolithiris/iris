// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/world"
)

// LatencyFloor is a match whose games' round trip is held to a minimum: a custom game's Minimum Latency
// (CGOptions.minimumLatencyNS). The client's LATENCY figure is the round trip from its probe to our ack (Client.received),
// so the server holds every datagram of an open link back by the floor less the link's own round trip; a link whose
// round trip is over the floor sends at once. The datagrams go when the server goroutine next runs (a datagram in, a
// tick), so the floor is kept to within a tick.
type LatencyFloor interface {
	MinimumLatency() time.Duration
}

// heldDatagram is a sealed datagram that waits for its time (Client.held).
type heldDatagram struct {
	at   time.Time
	seq  uint32
	data []byte
}

// leftAt is when a datagram of ours left, by its sequence number.
type leftAt struct {
	seq uint32
	at  time.Time
}

// sentKept is how many of our last datagrams a link remembers the leaving of, and tripsKept how many samples of its
// round trip it keeps; the round trip is the lowest of them, which leaves out a sample whose ack waited for the
// game's next datagram.
const (
	sentKept  = 256
	tripsKept = 16
)

// holdBack keeps a sealed datagram back while the link's round trip is under the match's floor, or while earlier ones
// wait (the datagrams go in order). It reports whether it kept it.
func (c *Client) holdBack(seq uint32, datagram []byte, now time.Time) bool {
	delay := c.latencyDelay()
	if delay <= 0 && len(c.held) == 0 {
		return false
	}
	c.held = append(c.held, heldDatagram{now.Add(max(delay, 0)), seq, slices.Clone(datagram)}) // the next one is sealed over it (Client.sealed)
	return true
}

// latencyDelay is how long the floor holds a datagram back: the match's, or the server's own (Config.Latency) when that is
// higher; nothing before the link is open (the handshake goes at once).
func (c *Client) latencyDelay() time.Duration {
	if !c.open {
		return 0
	}
	floor := c.server.cfg.Latency
	if f, ok := c.match.(LatencyFloor); ok {
		floor = max(floor, f.MinimumLatency())
	}
	if floor <= 0 {
		return 0
	}
	return floor - c.roundTrip()
}

// EnvLatency is the environment variable that holds every game's round trip to at least that many milliseconds
// (Config.Latency, LatencyFromEnv): a test server's way to play as a far client does (tools/autotest.py --latency), since the
// ping-only faults (a two-datagram owner delta, a confirmation retried inside a round trip) show nowhere near.
const EnvLatency = "OW174_LATENCY_MS"

// LatencyFromEnv is the floor EnvLatency asks for (0: none, or a value that is no whole number of milliseconds from 0 to 2000).
func LatencyFromEnv(getenv func(string) string) time.Duration {
	ms, err := strconv.Atoi(strings.TrimSpace(getenv(EnvLatency)))
	if err != nil || ms <= 0 || ms > 2000 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// roundTrip is the lowest sample of the link's round trip; 0 before the first.
func (c *Client) roundTrip() time.Duration {
	var low time.Duration
	for _, r := range c.roundTrips {
		if r > 0 && (low == 0 || r < low) {
			low = r
		}
	}
	return low
}

// ViewDelayMargin is how much more than the link's round trip (or the match's latency floor, when higher) a command may
// claim it drew its targets back by (commands.Command.ViewDelay): the client's interpolation behind its newest frame, which
// it holds to 200 ms less half its round trip. A policy of this server, not a game value: the shots' history
// (combat.History, about 1 s) would otherwise be open to every claim.
const ViewDelayMargin = 200 * time.Millisecond

// peakSeconds is how many whole seconds of round trips the view delay's limit looks back over: the client's claim is its lead
// behind the newest frame it got, smoothed by a critically damped spring of rate 2.5 a second (the float 2.5 at
// ), an average whose weight older than 2 s is (1+5)e^-5, 4%; so the claim a jitter or a stall raised falls back over
// seconds, not over the last tripsKept samples (a quarter second).
const peakSeconds = 3

// peakAboveMost is the most a peak round trip may raise the limit above the usual one (roundTrip): one ack a client holds back
// on purpose would otherwise buy it the whole shots' history of rewind for peakSeconds. MEASURED (live 2026-12-04): of the 117
// held claims within 3 s after a jump, 71 followed a jump of at most 400 ms above the usual round trip, the same 71 at 500 ms;
// the rest followed stalls of 0.5 to 3 s.
const peakAboveMost = 400 * time.Millisecond

// tripPeak is the highest round trip sampled in one whole second.
type tripPeak struct {
	second int64
	trip   time.Duration
}

// notePeak keeps a round trip sample in its second's peak.
func (c *Client) notePeak(trip time.Duration, now time.Time) {
	s := now.Unix()
	p := &c.tripPeaks[s%peakSeconds]
	if p.second != s {
		*p = tripPeak{second: s}
	}
	p.trip = max(p.trip, trip)
}

// peakTrip is the highest round trip of the last peakSeconds whole seconds before now.
func (c *Client) peakTrip(now time.Time) time.Duration {
	var peak time.Duration
	for _, p := range c.tripPeaks {
		if age := now.Unix() - p.second; age >= 0 && age < peakSeconds {
			peak = max(peak, p.trip)
		}
	}
	return peak
}

// viewDelayLimit is the most view delay, in ms, a command of this link may claim; none before the first round trip. Its round
// trip is the highest of the last seconds (peakSeconds), as the client's claim keeps the lead a late frame gave it that long.
// Catches: live 2026-12-04, 216 lines of claims held to the lowest of the last 16 samples plus 200 ms, 117 of them within 3 s
// after that player's round trip jumped (Aether 46 to 325 ms, then held to 249 ms 1.2 to 1.5 s later).
func (c *Client) viewDelayLimit() (int, bool) {
	trip := c.roundTrip()
	if trip <= 0 {
		return 0, false
	}
	trip = max(trip, min(c.peakTrip(c.heard), trip+peakAboveMost))
	floor := c.server.cfg.Latency
	if f, ok := c.match.(LatencyFloor); ok {
		floor = max(floor, f.MinimumLatency())
	}
	return int((max(trip, floor) + ViewDelayMargin) / time.Millisecond), true
}

// checkViewDelaySpoof watches newly arrived command frames (deduplicated against the overlapping command window)
// for sustained extreme view-delay claims (> viewDelaySpoofExcess ms past viewDelayLimit) and emits a SecurityEvent
// once viewDelaySpoofTicks occur within securityWindow, rate-limited by securityCooldown.
func (c *Client) checkViewDelaySpoof(input []commands.Command, quanta, limit int, now time.Time) {
	spoofed := 0
	peakMs := 0
	cutoff := limit + viewDelaySpoofExcess
	for i := range input {
		cmd := &input[i]
		if c.hasSpoofFrame && cmd.Frame <= c.lastSpoofFrame {
			continue
		}
		c.lastSpoofFrame = cmd.Frame
		c.hasSpoofFrame = true
		claimedMs := int(math.Round(cmd.ViewDelay(quanta) * 1000))
		if claimedMs > cutoff {
			spoofed++
			if claimedMs > peakMs {
				peakMs = claimedMs
			}
		}
	}
	if spoofed == 0 {
		return
	}
	if total, fire := c.viewDelayAlert.add(now, spoofed, viewDelaySpoofTicks, securityWindow, securityCooldown); fire {
		c.emitSecurity("view_delay_spoof", fmt.Sprintf("%d ticks in %s exceeded viewDelayLimit %dms by >%dms (peak %dms)",
			total, securityWindow, limit, viewDelaySpoofExcess, peakMs))
	}
}

// quantaOf is the player's frame quantum in microseconds (match.Player.Quanta), or the retail tick for a player that does
// not say.
func quantaOf(p Player) int {
	if q, ok := p.(interface{ Quanta() int }); ok && q.Quanta() > 0 {
		return q.Quanta()
	}
	return world.TickMicroseconds
}

// flushHeld sends the held datagrams whose time has come, in order; a closed link drops them.
func (c *Client) flushHeld(now time.Time) {
	if c.closed {
		c.held = nil
		return
	}
	for len(c.held) > 0 && !c.held[0].at.After(now) {
		h := c.held[0]
		c.held = c.held[1:]
		c.write(h.seq, h.data, now)
	}
}

// write sends a sealed datagram, through the send goroutine unless EnvSendQueue is off (sendqueue.go), and notes when it left:
// when it was handed over, as a send the system held up counted in the round trip before.
func (c *Client) write(seq uint32, datagram []byte, now time.Time) {
	c.sent[seq%sentKept] = leftAt{seq, now}
	c.runner.timing.sentBytes += int64(len(datagram))
	c.ping.sent++
	c.writeTo(datagram, c.addr)
	if to := c.copyTo(now); to != nil { // the launcher sends copies on a second route: so do we
		c.writeTo(datagram, to)
	}
}

func (c *Client) writeTo(datagram []byte, to *net.UDPAddr) {
	if q := c.server.sendq; q.takes() {
		q.hand(datagram, to, c.player.Name())
		return
	}
	if _, err := c.server.conn.WriteTo(datagram, to); err != nil {
		c.warnf("[!] send failed: %v", err)
	}
}

// sampleRoundTrip notes the round trip of the newest datagram of ours a datagram of the game acks (its ack is the
// sequence number it expects next): from when that datagram left to now.
func (c *Client) sampleRoundTrip(ack uint32, now time.Time) {
	if ack == 0 || int32(ack-c.lastAck) <= 0 {
		return
	}
	c.lastAck = ack
	if left := c.sent[(ack-1)%sentKept]; left.seq == ack-1 && !left.at.IsZero() {
		trip, usual := now.Sub(left.at), c.roundTrip()
		c.roundTrips[c.nextTrip%tripsKept] = trip
		c.nextTrip++
		c.notePeak(trip, now)
		if c.ping.add(trip, usual) {
			c.tellJump(trip, usual)
		}
	}
}
