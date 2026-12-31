// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package srp

import (
	"bytes"
	"testing"
)

func TestWrongPasswordFailsAtM1(t *testing.T) {
	acct := newAccount(t, "alice", "right password", 1000)
	wrong := []string{"wrong password", "right passworD", "right passwor", "right password ", "\x01", "RIGHT PASSWORD"}
	for _, w := range wrong {
		out := exchange(stream(1), stream(2), acct, []byte(w), nil, WithMinIterations(1000))
		if out.failed != "server.Finish" || out.err != ErrBadProof {
			t.Errorf("password %q: failed at %q with %v", w, out.failed, out.err)
		}
		if out.client != nil || out.server != nil {
			t.Errorf("password %q: a session came out of a failed run", w)
		}
	}

	forged := [][]byte{nil, {}, make([]byte, 32), bytes.Repeat([]byte{0xFF}, 32), make([]byte, 31), make([]byte, 33)}
	for i, m2 := range forged {
		client, A, err := NewClient(stream(1), "alice", WithMinIterations(1000))
		if err != nil {
			t.Fatal(err)
		}
		server, B, err := NewServer(stream(2), "alice", acct.record)
		if err != nil {
			t.Fatal(err)
		}
		m1, err := client.Finish([]byte("wrong password"), acct.record.Salt, acct.record.Iterations, B)
		if err != nil {
			t.Fatal(err)
		}
		reply, session, err := server.Finish(A, m1)
		if err != ErrBadProof || reply != nil || session != (Session{}) {
			t.Fatalf("server answered a wrong password with %v, %d bytes, %v", err, len(reply), session)
		}
		if got, err := client.Verify(m2); err != ErrBadProof || got != (Session{}) {
			t.Errorf("forged M2 %d: the client took it: %v", i, err)
		}
	}
	client, _, err := NewClient(stream(1), "alice", WithMinIterations(1000))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := client.Verify(make([]byte, 32)); err != ErrState || got != (Session{}) {
		t.Errorf("Verify before Finish: %v", err)
	}
}
