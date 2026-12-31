// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestSourceBudgetDropsAFloodButNotAClient(t *testing.T) {
	b := newSourceBudget()
	t0 := time.Unix(1000, 0)
	client := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 5000}
	// A client at 200 datagrams a second (resends included) is never refused over a minute.
	now := t0
	for i := 0; i < 200*60; i++ {
		now = now.Add(5 * time.Millisecond)
		if !b.allow(client, now) {
			t.Fatalf("client refused at datagram %d", i)
		}
	}
	// A flood of 100000 in one millisecond gets only the burst.
	flooder := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 6000}
	got := 0
	for i := 0; i < 100000; i++ {
		if b.allow(flooder, now) {
			got++
		}
	}
	if got > int(sourceBurst) {
		t.Fatalf("flood passed %d, burst is %v", got, sourceBurst)
	}
	// The flooder does not disturb the client.
	if !b.allow(client, now.Add(time.Millisecond)) {
		t.Fatal("client refused after another address flooded")
	}
	// After a pause the flooder has tokens again.
	if !b.allow(flooder, now.Add(time.Second)) {
		t.Fatal("flooder not refilled")
	}
}

func TestSourceBudgetTableIsBounded(t *testing.T) {
	b := newSourceBudget()
	b.max = 100
	now := time.Unix(1000, 0)
	for i := 0; i < 10000; i++ {
		b.allow(&net.UDPAddr{IP: net.IPv4(10, 1, byte(i>>8), byte(i)), Port: 1}, now)
		if len(b.buckets) > b.max {
			t.Fatalf("table grew to %d", len(b.buckets))
		}
	}
	// Idle addresses are swept to make room.
	later := now.Add(5 * time.Second)
	b.allow(&net.UDPAddr{IP: net.IPv4(9, 9, 9, 9), Port: 1}, later)
	if len(b.buckets) > 1 {
		t.Fatalf("idle buckets not swept: %d", len(b.buckets))
	}
}

// Many source ports of one IP share one budget; a NAT with a full match of players stays under it.
// Catches: one IP multiplying its packet budget by opening source ports.
func TestIPBudgetIsSharedByAllPortsOfAnIP(t *testing.T) {
	b := newSourceBudget()
	var named []string
	b.onIPOver = func(ip string) { named = append(named, ip) }
	now := time.Unix(1000, 0)
	// 12 players behind one NAT, each at 120 a second on its own port, for a minute: never refused.
	for i := 0; i < 120*60; i++ {
		now = now.Add(time.Second / 120)
		for p := 0; p < 12; p++ {
			if !b.allow(&net.UDPAddr{IP: net.IPv4(192, 168, 1, 9), Port: 40000 + p}, now) {
				t.Fatalf("NAT player %d refused at step %d", p, i)
			}
		}
	}
	if len(named) != 0 {
		t.Fatalf("NAT named as a flooder: %v", named)
	}
	// A flooder on 200 ports, each far under the per-source burst, still gets only the IP's burst.
	flood := net.IPv4(203, 0, 113, 5)
	got := 0
	for i := 0; i < 200*500; i++ {
		if b.allow(&net.UDPAddr{IP: flood, Port: 1000 + i%200}, now) {
			got++
		}
	}
	if got > int(ipBurst) {
		t.Fatalf("one IP over 200 ports passed %d, burst is %v", got, ipBurst)
	}
	// It is named once, not once per packet, and again after a minute.
	if len(named) != 1 || named[0] != "203.0.113.5" {
		t.Fatalf("named %v", named)
	}
	later := now.Add(ipLogGap + time.Second)
	for i := 0; i < 200*500; i++ {
		b.allow(&net.UDPAddr{IP: flood, Port: 1000 + i%200}, later)
	}
	if len(named) != 2 {
		t.Fatalf("named %d times after a minute", len(named))
	}
	// Another IP is unaffected.
	if !b.allow(&net.UDPAddr{IP: net.IPv4(198, 51, 100, 1), Port: 1}, later) {
		t.Fatal("an unrelated IP was refused")
	}
}

// An IPv4 address as four bytes or as sixteen (IPv4-mapped IPv6) is one source and one IP; a datagram within the budget allocates
// nothing.
// Catches: a netip key that counts one address twice, and a per-datagram String.
func TestBudgetKeysAnAddressOnceAndAllocatesNothing(t *testing.T) {
	b := newSourceBudget()
	now := time.Unix(1000, 0)
	four := &net.UDPAddr{IP: net.IP{192, 0, 2, 7}, Port: 4000}
	mapped := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 7), Port: 4000}
	for i := 0; i < int(sourceBurst); i++ {
		a := four
		if i%2 == 1 {
			a = mapped
		}
		if !b.allow(a, now) {
			t.Fatalf("refused inside the burst at %d", i)
		}
	}
	if b.allow(four, now) || b.allow(mapped, now) {
		t.Fatal("the two spellings of one address have a budget each")
	}
	if len(b.buckets) != 1 || len(b.ips.buckets) != 1 {
		t.Fatalf("%d sources, %d IPs", len(b.buckets), len(b.ips.buckets))
	}
	later := now.Add(time.Hour)
	b.allow(mapped, later)
	if n := testing.AllocsPerRun(100, func() { b.allow(mapped, later.Add(time.Second)) }); n != 0 {
		t.Fatalf("%v allocations a datagram", n)
	}
}

// A tunnel's IP has every game behind it: each connected game adds ipPerGame to its rate, so 20 players sending copies
// and probes (150 a second each) pass, and the same flood from an IP with no game is cut at ipRate.
// Catches: a budget that drops a whole frp host's datagrams once its players send copies, or one that a flood from a new
// IP can raise.
func TestTheIPBudgetGrowsWithTheGamesBehindIt(t *testing.T) {
	for _, c := range []struct {
		games int
		want  bool
	}{{20, true}, {0, false}} {
		b := newSourceBudget()
		b.games = func(netip.Addr) int { return c.games }
		at := time.Unix(1000, 0)
		passed, sent := 0, 0
		for tick := range 10 * 1000 { // 10 s in ms; 20 sources of 150 a second each, 3000 a second in all
			now := at.Add(time.Duration(tick) * time.Millisecond)
			for src := range 20 {
				if tick*150/1000 != (tick+1)*150/1000 {
					sent++
					if b.allow(&net.UDPAddr{IP: net.IPv4(10, 14, 102, 19), Port: 50000 + src}, now) {
						passed++
					}
				}
			}
		}
		if all := passed == sent; all != c.want {
			t.Errorf("%d games behind the IP: %d of %d passed, want all %v", c.games, passed, sent, c.want)
		}
	}
}
