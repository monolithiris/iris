// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gameroute

import (
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

// The pick and the bridge on the system's own sockets, the kind a launcher under Wine or Proton gets: the same tests,
// every socket of the routes' a sysConn.
// Catches: a Wine player whose launcher cannot time a route or carry the game, as Go's own sockets cannot be made there.
func TestThePickAndTheBridgeOnSystemSockets(t *testing.T) {
	forceSys = true
	t.Cleanup(func() { forceSys = false })
	c, err := dialOne(netip.MustParseAddrPort("127.0.0.1:9"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.(*sysConn); !ok {
		t.Fatalf("dialOne made a %T, want a *sysConn", c)
	}
	c.Close()
	for name, run := range map[string]func(*testing.T){
		"fastest":       TestChooseKeepsTheSocketWithTheFastestAnswers,
		"lossy":         TestChooseLeavesALossyRoute,
		"both ways":     TestBridgeCarriesBothWaysAndKeepsProbesFromTheGame,
		"dead route":    TestBridgeMovesAMatchOffADeadRoute,
		"copies":        TestBridgeCopiesTheGameOnASpareWhileItsRouteLoses,
		"between games": TestBridgeMovesToABetterRouteBetweenMatches,
	} {
		t.Run(name, run)
	}
}

// A system socket's read ends at its deadline as a timeout, and at Close as net.ErrClosed, each within a poll; its port
// is the one it is bound to.
// Catches: a bridge or a pick that never ends under Wine, its readers blocked for good on a socket nothing sends to.
func TestASystemSocketsReadEndsAtItsDeadlineAndAtClose(t *testing.T) {
	c, err := sysListen(netip.MustParseAddrPort("127.0.0.1:0"))
	if err != nil {
		t.Fatal(err)
	}
	if LocalPort(c) == 0 {
		t.Fatal("no local port")
	}
	buf := make([]byte, 64)
	_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	began := time.Now()
	if _, err := c.Read(buf); !isTimeout(err) {
		t.Fatalf("read past its deadline: %v, want a timeout", err)
	}
	if took := time.Since(began); took > 100*time.Millisecond+2*sysPoll {
		t.Fatalf("the deadline's read took %v", took)
	}
	_ = c.SetReadDeadline(time.Time{})
	done := make(chan error, 1)
	go func() { _, _, err := c.ReadFromUDPAddrPort(buf); done <- err }()
	time.Sleep(20 * time.Millisecond)
	began = time.Now()
	c.Close()
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("read at Close: %v, want net.ErrClosed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not end the read")
	}
	if took := time.Since(began); took > 2*sysPoll+50*time.Millisecond {
		t.Fatalf("Close ended the read after %v", took)
	}
}
