// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"openwatch/internal/srp"
)

// fallbackServer serves the account Tester (password hunter2) with fallback as its Config.Fallback.
func fallbackServer(t *testing.T, fallback Fallback) string {
	t.Helper()
	u := &testSignUps{made: map[string]srp.Verifier{}}
	v, err := srp.NewVerifier(rand.Reader, "Tester", []byte("hunter2"), srp.AbsoluteMinIterations)
	if err != nil {
		t.Fatal(err)
	}
	u.made["Tester"] = v
	s, err := NewServer(Config{
		Records: u, Welcome: func(string, string) Welcome {
			return Welcome{Lobby: "192.0.2.1:13724", Game: "192.0.2.1:13730"}
		},
		Channel: func(_ string, ch *Channel) { _, _ = io.Copy(ch, ch) }, Fallback: fallback, FailuresToLock: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, l) }()
	t.Cleanup(func() { cancel(); <-served })
	return l.Addr().String()
}

// A server with an SSH fallback names it in the welcome, and its probe brings the fallback login's key, sealed, and
// then all of ProbeBytes on a connection that does not freeze, up to ProbesPerSession times; one with none offers none.
func TestAProbeBringsTheFallbacksKeyAndAllItsBytes(t *testing.T) {
	addr := fallbackServer(t, Fallback{Address: "ssh://ow@vm/10.0.0.1", Key: []byte("-----BEGIN OPENSSH PRIVATE KEY-----")})
	sess := signInTester(t, addr)
	if sess.Welcome.Fallback != "ssh://ow@vm/10.0.0.1" {
		t.Fatalf("welcome %+v names no fallback", sess.Welcome)
	}
	ctx := context.Background()
	for i := range DefaultProbesPerSession {
		key, got, err := sess.Probe(ctx)
		if err != nil || got != ProbeBytes || string(key) != "-----BEGIN OPENSSH PRIVATE KEY-----" {
			t.Fatalf("probe %d: key %q, %d bytes, %v", i, key, got, err)
		}
	}
	if _, _, err := sess.Probe(ctx); !errors.Is(err, ErrNoFallback) {
		t.Fatalf("a probe over the limit: %v, want ErrNoFallback", err)
	}
	none := signInTester(t, fallbackServer(t, Fallback{}))
	if none.Welcome.Fallback != "" {
		t.Fatalf("a server with no fallback names %q", none.Welcome.Fallback)
	}
	if _, _, err := none.Probe(ctx); !errors.Is(err, ErrNoFallback) {
		t.Fatalf("a probe of a server with none: %v, want ErrNoFallback", err)
	}
}

// freezer passes each connection to addr through, and stops passing what the server sends after its first 16 KB,
// without closing it, as the freeze of connections abroad does.
func freezer(t *testing.T, addr string) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				s, err := net.Dial("tcp4", addr)
				if err != nil {
					return
				}
				defer s.Close()
				done := make(chan struct{})
				go func() { _, _ = io.Copy(s, c); close(done) }()
				_, _ = io.CopyN(c, s, 16<<10)
				go func() { _, _ = io.Copy(io.Discard, s) }() // the rest, and the server's close, never arrive
				<-done
			}()
		}
	}()
	return l.Addr().String()
}

// Through a connection that freezes after 16 KB the sign-in, which is small, gets through, and the probe brings the key
// and stops: ErrFrozen, with the key.
func TestAProbeThroughAFreezeIsFrozenAndStillBringsTheKey(t *testing.T) {
	addr := freezer(t, fallbackServer(t, Fallback{Address: "ssh://ow@vm/10.0.0.1", Key: []byte("KEY")}))
	sess := signInTester(t, addr)
	start := time.Now()
	key, got, err := sess.Probe(context.Background())
	if !errors.Is(err, ErrFrozen) || !bytes.Equal(key, []byte("KEY")) || got >= ProbeBytes {
		t.Fatalf("key %q, %d bytes, %v; want the key and ErrFrozen", key, got, err)
	}
	if took := time.Since(start); took < ProbeStall || took > ProbeStall+5*time.Second {
		t.Fatalf("the probe took %v to say frozen; want about %v", took, ProbeStall)
	}
}

// Empty or whitespace-only fallback keys are refused both by the server and by Session.Probe, so a launcher never
// drops -i and offers personal SSH keys or an SSH agent.
func TestProbeRejectsEmptyOrWhitespaceFallbackKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  []byte
	}{
		{"nil", nil},
		{"empty", []byte{}},
		{"whitespace", []byte("  \r\n\t ")},
	} {
		t.Run("server refuses "+tc.name, func(t *testing.T) {
			addr := fallbackServer(t, Fallback{Address: "ssh://ow@vm/10.0.0.1", Key: tc.key})
			sess := signInTester(t, addr)
			key, _, err := sess.Probe(context.Background())
			if !errors.Is(err, ErrNoFallback) || len(key) != 0 {
				t.Fatalf("Probe(%s): key=%q err=%v; want ErrNoFallback", tc.name, key, err)
			}
		})
	}

	// Simulate a malicious server that seals a 0-byte or whitespace-only key directly in the probe response.
	for _, tc := range []struct {
		name string
		key  []byte
	}{
		{"zero-byte", []byte{}},
		{"whitespace-only", []byte(" \n ")},
	} {
		t.Run("client rejects sealed "+tc.name, func(t *testing.T) {
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { l.Close() })
			sessKey := bytes.Repeat([]byte{0x42}, 32)
			transcript := bytes.Repeat([]byte{0x24}, 32)
			var id [idLen]byte
			copy(id[:], bytes.Repeat([]byte{0x11}, idLen))
			go func() {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				_, _ = readFull(conn, len(magic)+1+idLen)
				aead, err := fallbackAEAD(sessKey, transcript)
				if err != nil {
					return
				}
				nonce := bytes.Repeat([]byte{0x07}, aead.NonceSize())
				sealed := aead.Seal(nonce, nonce, tc.key, id[:])
				reply := append(appendU16([]byte{statusGo}, uint16(len(sealed))), sealed...)
				reply = append(reply, make([]byte, ProbeBytes)...)
				_, _ = conn.Write(reply)
			}()
			sess := &Session{
				Welcome:    Welcome{Fallback: "ssh://ow@203.0.113.10/10.0.0.1"},
				addr:       l.Addr().String(),
				reached:    netip.MustParseAddr("198.51.100.5"),
				id:         id,
				key:        sessKey,
				transcript: transcript,
			}
			key, _, err := sess.Probe(context.Background())
			if err == nil || errors.Is(err, ErrFrozen) || len(key) != 0 {
				t.Fatalf("Probe(sealed %s): key=%q err=%v; want non-frozen protocol error", tc.name, key, err)
			}
		})
	}
}

func TestProbeBlocksRemoteFallbackToNonPublicHosts(t *testing.T) {
	oldLookup := fallbackLookupHost
	oldIfaces := fallbackInterfaceAddrs
	t.Cleanup(func() {
		fallbackLookupHost = oldLookup
		fallbackInterfaceAddrs = oldIfaces
	})
	fallbackInterfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("192.168.1.50"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("203.0.113.99"), Mask: net.CIDRMask(24, 32)},
		}, nil
	}
	fallbackLookupHost = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "good.example":
			return []netip.Addr{netip.MustParseAddr("203.0.113.10")}, nil
		case "evil-loopback.example":
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		case "evil-private.example":
			return []netip.Addr{netip.MustParseAddr("203.0.113.10"), netip.MustParseAddr("10.0.0.1")}, nil
		case "evil-linklocal.example":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "evil-thispc.example":
			return []netip.Addr{netip.MustParseAddr("203.0.113.99")}, nil
		default:
			return nil, errors.New("no such host")
		}
	}

	remote := netip.MustParseAddr("198.51.100.5")
	lan := netip.MustParseAddr("10.0.0.7")
	loop := netip.MustParseAddr("127.0.0.1")

	for _, tc := range []struct {
		name     string
		fallback string
		reached  netip.Addr
		wantOK   bool
	}{
		{"remote public IP allowed", "ssh://ow@203.0.113.10/10.0.0.1", remote, true},
		{"remote public DNS allowed", "ssh://ow@good.example/10.0.0.1", remote, true},
		{"remote loopback blocked", "ssh://ow@127.0.0.1/10.0.0.1", remote, false},
		{"remote localhost blocked", "ssh://ow@localhost/10.0.0.1", remote, false},
		{"remote sub-localhost blocked", "ssh://ow@a.localhost/10.0.0.1", remote, false},
		{"remote private 10/8 blocked", "ssh://ow@10.0.0.5/10.0.0.1", remote, false},
		{"remote private 192.168 blocked", "ssh://ow@192.168.1.1/10.0.0.1", remote, false},
		{"remote private 172.16 blocked", "ssh://ow@172.16.0.5/10.0.0.1", remote, false},
		{"remote CGNAT blocked", "ssh://ow@100.64.0.1/10.0.0.1", remote, false},
		{"remote link-local blocked", "ssh://ow@169.254.169.254/10.0.0.1", remote, false},
		{"remote unspecified blocked", "ssh://ow@0.0.0.0/10.0.0.1", remote, false},
		{"remote multicast blocked", "ssh://ow@224.0.0.1/10.0.0.1", remote, false},
		{"remote thisPC public IP blocked", "ssh://ow@203.0.113.99/10.0.0.1", remote, false},
		{"remote DNS to loopback blocked", "ssh://ow@evil-loopback.example/10.0.0.1", remote, false},
		{"remote DNS with private IP blocked", "ssh://ow@evil-private.example/10.0.0.1", remote, false},
		{"remote DNS to link-local blocked", "ssh://ow@evil-linklocal.example/10.0.0.1", remote, false},
		{"remote DNS to thisPC blocked", "ssh://ow@evil-thispc.example/10.0.0.1", remote, false},
		{"remote unresolvable DNS blocked", "ssh://ow@unknown.example/10.0.0.1", remote, false},
		{"lan private allowed", "ssh://ow@10.0.0.8/10.0.0.1", lan, true},
		{"lan loopback blocked", "ssh://ow@127.0.0.1/10.0.0.1", lan, false},
		{"lan thisPC blocked", "ssh://ow@192.168.1.50/10.0.0.1", lan, false},
		{"lan link-local blocked", "ssh://ow@169.254.169.254/10.0.0.1", lan, false},
		{"loopback allows loopback", "ssh://ow@127.0.0.1/10.0.0.1", loop, true},
		{"loopback allows private", "ssh://ow@10.0.0.8/10.0.0.1", loop, true},
		{"loopback blocks unspecified", "ssh://ow@0.0.0.0/10.0.0.1", loop, false},
		{"loopback blocks link-local", "ssh://ow@169.254.169.254/10.0.0.1", loop, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pinned, err := validateFallbackAddress(context.Background(), tc.fallback, tc.reached)
			if tc.wantOK && err != nil {
				t.Fatalf("validateFallbackAddress(%q, %v) = %v; want nil", tc.fallback, tc.reached, err)
			}
			if tc.wantOK && !pinned.IsValid() {
				t.Fatalf("validateFallbackAddress(%q, %v) returned invalid pinned IP", tc.fallback, tc.reached)
			}
			if !tc.wantOK && err == nil {
				t.Fatalf("validateFallbackAddress(%q, %v) = nil; want error", tc.fallback, tc.reached)
			}
		})
	}
}
