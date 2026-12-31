// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/signin"
)

// webViewRequest is GenerateWebCredentials {program "Pro"} with token 77.
var webViewRequest = protocol.NotificationFrame(1, protocol.AuthenticationServer, protocol.GenerateWebCredentials, 77,
	[]byte{0x0D, 'o', 'r', 'P', 0})

// webViewAnswer dispatches the recorded logon (when signedIn) and then a GenerateWebCredentials request, and returns the
// body of the request's answer.
func webViewAnswer(t *testing.T, signedIn bool) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/bnet.json")
	if err != nil {
		t.Fatal(err)
	}
	var v baseVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var frames [][]byte
	if signedIn {
		for _, c := range v.Cases {
			if c.Name != "logon without connect" {
				continue
			}
			for _, f := range c.Frames {
				frame, err := hex.DecodeString(f)
				if err != nil {
					t.Fatal(err)
				}
				frames = append(frames, frame)
			}
		}
		if frames == nil {
			t.Fatal("no recorded logon")
		}
	}
	s, err := New(Config{
		LobbyPort: 12357,
		JoinHost:  func(Peer) string { return "192.168.1.20" },
		Store:     signin.New(signin.Config{}),
		Identify:  func(Peer) (string, error) { return "player", nil },
		Profile:   func(string) (Profile, error) { return testProfile, nil },
		Log:       &recordLog{},
	})
	if err != nil {
		t.Fatal(err)
	}
	var sent [][]byte
	c := s.newConn(Peer{}, func(b []byte) error { sent = append(sent, b); return nil })
	for _, f := range append(frames, webViewRequest) {
		s.dispatch(c, f)
	}
	if len(sent) == 0 {
		t.Fatal("nothing sent")
	}
	header, body, err := protocol.DecodeFrame(sent[len(sent)-1])
	if err != nil || header.ServiceID != protocol.ResponseServiceID || header.Token != 77 {
		t.Fatalf("the last frame is not the answer to token 77: %+v (%v)", header, err)
	}
	return body
}

// Catches: GenerateWebCredentials returning a non-empty payload.
// Oracle: GenerateWebCredentials always answers with an empty body.
func TestWebCredentialsAlwaysReturnEmpty(t *testing.T) {
	for _, c := range []struct {
		name     string
		signedIn bool
	}{
		{"signed in", true},
		{"not signed in", false},
	} {
		if body := webViewAnswer(t, c.signedIn); len(body) != 0 {
			t.Errorf("%s: answer % x, want empty", c.name, body)
		}
	}
}
