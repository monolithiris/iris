// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/fakeclient"
	"openwatch/internal/signin"
)

// A logon refused without a code, and a connection that End ends, get ForceDisconnect with the close's code and reason,
// then the close.
func TestForceDisconnectGoesBeforeTheClose(t *testing.T) {
	refused := start(t, func(c *Config) { c.Identify = func(Peer) (string, error) { return "", errors.New("no game") } })
	c := refused.dialRaw()
	c.handshake(upgradeRequest())
	c.send(0x82, protocol.RequestFrame(protocol.AuthenticationServer, protocol.Logon, 1, nil))
	h := start(t, nil)
	ended := h.logOn("player")
	ended.signedIn()
	if n := h.server.End("Player"); n != 1 {
		t.Fatalf("End: %d connections, want 1", n)
	}
	for _, x := range []struct {
		c      *client
		reason string
	}{{c, "the sign-in is refused"}, {ended, "ended by the server"}} {
		body := x.c.notification(protocol.ConnectionService, protocol.ForceDisconnect)
		if want := protocol.DisconnectNotification(closePolicy, x.reason); !bytes.Equal(body, want) {
			t.Errorf("ForceDisconnect %x, want %x", body, want)
		}
		if opcode, payload, err := x.c.read(); err != nil || opcode != opClose || binary16(payload) != closePolicy {
			t.Errorf("got opcode %d %x %v, want the close", opcode, payload, err)
		}
	}
}

// The test client reads a refusal's ForceDisconnect and close as the refusal it is.
func TestTheTestClientReadsARefusal(t *testing.T) {
	h := start(t, func(c *Config) { c.Identify = func(Peer) (string, error) { return "", errors.New("no game") } })
	b, err := fakeclient.DialBattleNet(h.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.Connect(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Logon(); !errors.Is(err, fakeclient.ErrRefused) {
		t.Fatalf("Logon: %v, want ErrRefused", err)
	}
}

// A logon that Identify refuses with a Refusal is answered with the refusal's code alone, which the client shows on its
// login screen; no sign-in is issued, so a referral asked for after it is refused.
func TestARefusedLogonCarriesOnlyItsCode(t *testing.T) {
	logon := recordedLogon(t)
	for _, code := range []uint32{protocol.ErrorAccountBanned, protocol.ErrorAccountSuspended, protocol.ErrorAccountLocked} {
		store := signin.New(signin.Config{})
		s, err := New(Config{
			LobbyPort: 12357,
			JoinHost:  func(Peer) string { return "192.168.1.20" },
			Store:     store,
			Identify:  func(Peer) (string, error) { return "", &Refusal{Code: code, Reason: "refused"} },
			Profile:   func(string) (Profile, error) { return testProfile, nil },
			Log:       &recordLog{},
		})
		if err != nil {
			t.Fatal(err)
		}
		var sent [][]byte
		c := s.newConn(Peer{}, func(b []byte) error { sent = append(sent, b); return nil })
		for _, f := range logon {
			frame, err := hex.DecodeString(f)
			if err != nil {
				t.Fatal(err)
			}
			s.dispatch(c, frame)
		}
		if len(sent) != 2 {
			t.Fatalf("0x%X: %d frames sent, want the response and OnLogonComplete", code, len(sent))
		}
		header, body, err := protocol.DecodeFrame(sent[1])
		if err != nil || header.MethodID != protocol.OnLogonComplete {
			t.Fatalf("0x%X: the second frame is not OnLogonComplete (%v)", code, err)
		}
		got, result, err := protocol.ReadLogonResult(body)
		if err != nil || got != code || result.BattleTag != "" || len(result.SessionKey) != 0 || len(body) != 2 {
			t.Errorf("0x%X: OnLogonComplete reads as code 0x%X %+v (%d bytes, %v), want the code alone", code, got, result, len(body), err)
		}
		if c.issued != nil || c.identified {
			t.Errorf("0x%X: the refused connection is signed in", code)
		}
	}
}

// A logon the server itself cannot complete (no readable profile, or a store at its most live sign-ins) is answered
// with a code of its own, which the client shows as a BN number, not with a bare close it shows as "Disconnected".
func TestAServerRefusalCarriesItsOwnCode(t *testing.T) {
	logon := recordedLogon(t)
	for _, tc := range []struct {
		name    string
		store   *signin.Store
		profile func(string) (Profile, error)
		code    uint32
	}{
		{"no profile", signin.New(signin.Config{}), func(string) (Profile, error) { return Profile{}, errors.New("unreadable") }, protocol.ErrorNoProfile},
		{"store full", fullStore(t), func(string) (Profile, error) { return testProfile, nil }, protocol.ErrorSignInFull},
	} {
		s, err := New(Config{
			LobbyPort: 12357,
			JoinHost:  func(Peer) string { return "192.168.1.20" },
			Store:     tc.store,
			Identify:  func(Peer) (string, error) { return "Ana", nil },
			Profile:   tc.profile,
			Log:       &recordLog{},
		})
		if err != nil {
			t.Fatal(err)
		}
		var sent [][]byte
		c := s.newConn(Peer{}, func(b []byte) error { sent = append(sent, b); return nil })
		for _, f := range logon {
			frame, err := hex.DecodeString(f)
			if err != nil {
				t.Fatal(err)
			}
			s.dispatch(c, frame)
		}
		if len(sent) != 2 {
			t.Fatalf("%s: %d frames sent, want the response and OnLogonComplete", tc.name, len(sent))
		}
		header, body, err := protocol.DecodeFrame(sent[1])
		if err != nil || header.MethodID != protocol.OnLogonComplete {
			t.Fatalf("%s: the second frame is not OnLogonComplete (%v)", tc.name, err)
		}
		if got, _, err := protocol.ReadLogonResult(body); err != nil || got != tc.code || len(body) != 2 {
			t.Errorf("%s: OnLogonComplete reads as code 0x%X (%d bytes, %v), want 0x%X alone", tc.name, got, len(body), err, tc.code)
		}
		if c.issued != nil {
			t.Errorf("%s: the refused connection holds a sign-in", tc.name)
		}
	}
}

// fullStore is a store that holds its maximum of live sign-ins, all of another account.
func fullStore(t *testing.T) *signin.Store {
	t.Helper()
	s := signin.New(signin.Config{Max: 1})
	if _, err := s.IssuePatched("Bea", false); err != nil {
		t.Fatal(err)
	}
	return s
}

// recordedLogon is the recorded logon of a client that did not connect first.
func recordedLogon(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("testdata/bnet.json")
	if err != nil {
		t.Fatal(err)
	}
	var v baseVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Cases {
		if c.Name == "logon without connect" {
			return c.Frames
		}
	}
	t.Fatal("no recorded logon")
	return nil
}
