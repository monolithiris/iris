// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"openwatch/internal/launcher"
	"openwatch/internal/logx"
)

func TestJoinedReplayAllowsOnlyItsAddressAndPort(t *testing.T) {
	treatAsPublic(t, "192.0.2.0/24")
	replaceInterfaces(t, "10.0.0.5")
	replaceLookup(t, func(_ context.Context, host string) ([]netip.Addr, error) {
		if host != "replays.example.org" {
			t.Fatalf("unexpected lookup of %q", host)
		}
		return []netip.Addr{netip.MustParseAddr("192.0.2.44"), netip.MustParseAddr("10.0.0.5"), netip.MustParseAddr("10.0.0.8")}, nil
	})
	log := logx.New(io.Discard)
	joined := netip.MustParseAddr("10.0.0.7")
	for _, tc := range []struct {
		name, url, ip, dns string
		reached            netip.Addr
		port, tunnelPort   int
	}{
		{name: "absent", reached: joined},
		{name: "direct", url: "http://10.0.0.7:24123/", ip: "10.0.0.7", reached: joined, port: 24123},
		{name: "proxy", url: "https://replays.example.org/archive/", ip: "192.0.2.44", dns: "replays.example.org", reached: joined, port: 443},
		{name: "different private host", url: "http://10.0.0.8:24123/", reached: joined},
		{name: "untrusted loopback", url: "http://127.0.0.1:13728/", reached: joined},
		{name: "forwarded loopback", url: "http://127.0.0.1:13728/", ip: "127.0.0.1", reached: netip.MustParseAddr("127.0.0.1"), port: 13728, tunnelPort: 13728},
		{name: "unforwarded loopback", url: "http://127.0.0.1:13729/", reached: netip.MustParseAddr("127.0.0.1"), tunnelPort: 13728},
		{name: "credentials", url: "https://p@replays.example.org/", reached: joined},
		{name: "bad port", url: "https://replays.example.org:0/", reached: joined},
		{name: "bad host", url: "https://replays..example.org/", reached: joined},
		{name: "query", url: "https://replays.example.org/?ignore=1", reached: joined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := launcher.Request{Allow: []launcher.Allow{{Addr: joined, Port: 13724}}}
			want := launcher.Request{Allow: []launcher.Allow{{Addr: joined, Port: 13724}}}
			if tc.ip != "" {
				want.Allow = append(want.Allow, launcher.Allow{Addr: netip.MustParseAddr(tc.ip), Port: tc.port})
			}
			if tc.dns != "" {
				want.Names = []string{tc.dns}
			}
			if got := withReplay(base, tc.url, tc.reached, tc.tunnelPort, log); !reflect.DeepEqual(got, want) {
				t.Fatalf("request = %+v; want %+v", got, want)
			}
		})
	}
}

func TestReplayProxyCountsOnlyUniqueEligibleAddresses(t *testing.T) {
	treatAsPublic(t, "192.0.2.0/24")
	replaceInterfaces(t)
	const host = "replays.example.org"
	var candidates []netip.Addr
	for range 8 {
		candidates = append(candidates, netip.MustParseAddr("2001:db8::1"))
	}
	candidates = append(candidates, netip.MustParseAddr("10.0.0.8"))
	var want []launcher.Allow
	for i := 1; i <= 9; i++ {
		addr := netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i))
		candidates = append(candidates, addr, addr)
		if i <= 8 {
			want = append(want, launcher.Allow{Addr: addr, Port: 443})
		}
	}
	replaceLookup(t, func(context.Context, string) ([]netip.Addr, error) { return candidates, nil })
	got := withReplay(launcher.Request{}, "https://"+host+"/", netip.MustParseAddr("10.0.0.7"), 0, logx.New(io.Discard))
	if !slices.Equal(got.Allow, want) || !slices.Equal(got.Names, []string{host}) {
		t.Fatalf("replay request has destinations %v and names %v; want %v and %q", got.Allow, got.Names, want, host)
	}
}
