// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"net"
	"net/netip"
	"time"
)

// The per-source packet budget: a token bucket per sender address that is spent before a datagram is copied, routed or decrypted.
// A real client sends its commands every tick (at most about 120 a second with its acknowledgements and resends); the rate and the
// burst are several times that, so only a flood from one address reaches the edge.
const (
	sourceRate    = 600.0 // datagrams per second one address may send for good
	sourceBurst   = 1200.0
	sourceMax     = 4096 // addresses that have a bucket; a bucket is full again after sourceBurst/sourceRate, so a full table is swept
	sourceIdleFor = 2 * time.Second

	// The per-IP budget is shared by every port of one IP, so that opening many source ports does not multiply the per-source
	// one. A match has at most 12 players, each about 120 datagrams a second at the most, so 12 players behind one NAT send
	// about 1440 a second: the rate is four sources' worth (20 players at the full rate) and the burst twice it.
	ipRate   = 2400.0
	ipBurst  = 4800.0
	ipLogGap = time.Minute // an IP past its budget is named in the log at most this often

	// ipPerGame is the per-IP rate each game connected from the IP adds past ipRate (the burst twice it): a host behind a
	// tunnel (frp) has every player on its one IP, and a launcher that sends each datagram on two routes, as well as its
	// probes, sends about 150 a second (66 a game's, as many copies, 15 probes). Only games that connected count, so a
	// flood from a new IP still meets ipRate.
	ipPerGame = 300.0
)

type bucket struct {
	tokens   float64
	at       time.Time
	loggedAt time.Time // the last time the key was named as over its budget
}

// bucketTable is a bounded table of token buckets by key.
type bucketTable[K comparable] struct {
	rate, burst float64
	max         int
	buckets     map[K]*bucket
	sweptAt     time.Time
}

func newBucketTable[K comparable](rate, burst float64, max int) *bucketTable[K] {
	return &bucketTable[K]{rate: rate, burst: burst, max: max, buckets: map[K]*bucket{}}
}

// take spends one token of the key and reports whether it had one; the bucket is nil for a key let through unmetered. A key past
// the table's bound while the table holds nothing idle is let through unmetered rather than evicting a metered flooder: the
// table is bounded, not the senders.
func (t *bucketTable[K]) take(key K, now time.Time) (bool, *bucket) {
	return t.takeAt(key, now, t.rate, t.burst, t.buckets[key])
}

// takeAt is take at a rate and burst of the caller's, for the bucket bk of key (nil for none yet); take's body.
func (t *bucketTable[K]) takeAt(key K, now time.Time, rate, burst float64, bk *bucket) (bool, *bucket) {
	if bk == nil {
		if len(t.buckets) >= t.max {
			t.sweep(now)
			if len(t.buckets) >= t.max {
				return true, nil
			}
		}
		bk = &bucket{tokens: burst - 1, at: now}
		t.buckets[key] = bk
		return true, bk
	}
	if dt := now.Sub(bk.at).Seconds(); dt > 0 {
		bk.tokens += dt * rate
		if bk.tokens > burst {
			bk.tokens = burst
		}
		bk.at = now
	}
	if bk.tokens < 1 {
		return false, bk
	}
	bk.tokens--
	return true, bk
}

// sweep forgets the keys that have been quiet long enough to be full again. It runs at most once a second.
func (t *bucketTable[K]) sweep(now time.Time) {
	if now.Sub(t.sweptAt) < time.Second {
		return
	}
	t.sweptAt = now
	for k, bk := range t.buckets {
		if now.Sub(bk.at) >= sourceIdleFor {
			delete(t.buckets, k)
		}
	}
}

// sourceBudget is read by the one goroutine that receives, so it takes no lock. A datagram spends a token of its source (address
// and port) and then one of its IP.
type sourceBudget struct {
	*bucketTable[netip.AddrPort] // the per-source buckets
	ips                          *bucketTable[netip.Addr]
	// onIPOver is called with an IP that is past its budget, at most once an ipLogGap for each (nil: not told).
	onIPOver func(ip string)
	// games is how many games are connected from an IP, each adding ipPerGame to its rate (nil: none counted).
	games func(ip netip.Addr) int
}

func newSourceBudget() *sourceBudget {
	return &sourceBudget{bucketTable: newBucketTable[netip.AddrPort](sourceRate, sourceBurst, sourceMax), ips: newBucketTable[netip.Addr](ipRate, ipBurst, sourceMax)}
}

// allow reports whether the datagram from the address is within the budget of its source and of its IP.
func (b *sourceBudget) allow(from *net.UDPAddr, now time.Time) bool {
	if from == nil {
		return true
	}
	// An address is one key whether it comes as IPv4 or as IPv4-mapped IPv6; an invalid one is the zero Addr.
	ip, _ := netip.AddrFromSlice(from.IP)
	ip = ip.Unmap()
	if ok, _ := b.take(netip.AddrPortFrom(ip.WithZone(from.Zone), uint16(from.Port)), now); !ok {
		return false
	}
	rate := ipRate
	if b.games != nil {
		rate = max(ipRate, float64(b.games(ip))*ipPerGame)
	}
	ok, bk := b.ips.takeAt(ip, now, rate, 2*rate, b.ips.buckets[ip])
	if !ok && b.onIPOver != nil && now.Sub(bk.loggedAt) >= ipLogGap {
		bk.loggedAt = now
		if ip.IsValid() {
			b.onIPOver(ip.String())
		} else {
			b.onIPOver(from.IP.String())
		}
	}
	return ok
}
