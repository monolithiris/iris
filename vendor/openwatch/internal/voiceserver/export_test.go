// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package voiceserver

import (
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// What the tests of package voiceserver_test (e2e_test.go), which sign with internal/voice, reach of this package's
// own test client.

// TestClient is the test XMPP client (server_test.go).
type TestClient struct{ tc *tclient }

// DialTest connects a test client to the XMPP port at addr.
func DialTest(t *testing.T, addr string) TestClient { return TestClient{dial(t, addr)} }

// Login opens the stream, logs in as user with the token, binds and turns stream management on.
func (c TestClient) Login(user, token string) { c.tc.login(user, token) }

// JID is the client's bound address.
func (c TestClient) JID() string { return c.tc.jid }

// Join joins the room as nick with the join token and returns the type of the answer ("" for a join).
func (c TestClient) Join(room, nick, token string) string {
	return c.tc.join(room, nick, token).attr("type")
}

// Left reads stanzas until the one that tells the client it left the room as nick (the server's Leave).
func (c TestClient) Left(room, nick string) {
	c.tc.until(func(e *elem) bool {
		return e.Local == "presence" && e.attr("from") == room+"/"+nick && e.attr("type") == "unavailable"
	})
}

// Invite asks for media in the room and returns the port of the answer.
func (c TestClient) Invite(t *testing.T, room, callid string) int {
	return answerPort(t, c.tc.invite(room, callid))
}

// Close closes the connection.
func (c TestClient) Close() { c.tc.c.Close() }

// GameFrame is a packet as the 1.74 game sends it (frames_test.go).
func GameFrame(sender, channel uint32, voice bool, flags uint32, seq uint16) []byte {
	return gameFrame(sender, channel, voice, flags, seq)
}

// VoiceFrom waits for a forwarded voice frame of sender at u and returns its sender id and flags.
func VoiceFrom(t *testing.T, u *net.UDPConn, sender uint32, wait time.Duration) (id, flags uint32, ok bool) {
	p := voiceFrom(t, u, sender, wait)
	if p == nil {
		return 0, 0, false
	}
	return binary.BigEndian.Uint32(p[rtpHead+4:]), binary.BigEndian.Uint32(p[rtpHead+16:]), true
}

// FlagSpeaking is the flag a listener's frame carries while its sender talks.
const FlagSpeaking = flagSpeaking
