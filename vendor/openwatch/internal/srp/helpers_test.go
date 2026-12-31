// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package srp

import (
	"encoding/binary"
	"io"
	mrand "math/rand/v2"
	"testing"
)

// stream is a reproducible random source.
func stream(seed uint32) io.Reader {
	var key [32]byte
	binary.BigEndian.PutUint32(key[:], seed)
	return mrand.NewChaCha8(key)
}

// account is an identity, its password and the record the server stores for it.
type account struct {
	identity string
	password []byte
	record   Verifier
}

func newAccount(t testing.TB, identity, password string, iterations uint32) account {
	t.Helper()
	record, err := NewVerifier(stream(0xA0), identity, []byte(password), iterations)
	if err != nil {
		t.Fatal(err)
	}
	return account{identity: identity, password: []byte(password), record: record}
}

// tamper changes a message in flight. name is one of "s", "iterations", "A", "B", "M1" and "M2".
type tamper func(name string, msg []byte) []byte

// outcome is what a whole exchange did.
type outcome struct {
	calls  []string // the calls that succeeded, in order
	failed string   // the call that failed, or ""
	err    error
	client *Session // the client's session, when Verify succeeded
	server *Session // the server's session, when its Finish succeeded
}

// exchange runs both sides over messages that pass through tm. The client uses password; the server uses the
// record of acct.
func exchange(rc, rs io.Reader, acct account, password []byte, tm tamper, opts ...Option) outcome {
	var out outcome
	fail := func(call string, err error) outcome {
		out.failed, out.err = call, err
		return out
	}
	if tm == nil {
		tm = func(_ string, msg []byte) []byte { return msg }
	}
	client, A, err := NewClient(rc, acct.identity, opts...)
	if err != nil {
		return fail("NewClient", err)
	}
	out.calls = append(out.calls, "NewClient")
	server, B, err := NewServer(rs, acct.identity, acct.record)
	if err != nil {
		return fail("NewServer", err)
	}
	out.calls = append(out.calls, "NewServer")
	iterations := binary.BigEndian.Uint32(tm("iterations", binary.BigEndian.AppendUint32(nil, acct.record.Iterations)))
	m1, err := client.Finish(password, tm("s", acct.record.Salt), iterations, tm("B", B))
	if err != nil {
		return fail("client.Finish", err)
	}
	out.calls = append(out.calls, "client.Finish")
	m2, serverSession, err := server.Finish(tm("A", A), tm("M1", m1))
	if err != nil {
		return fail("server.Finish", err)
	}
	out.calls = append(out.calls, "server.Finish")
	out.server = &serverSession
	clientSession, err := client.Verify(tm("M2", m2))
	if err != nil {
		return fail("client.Verify", err)
	}
	out.calls = append(out.calls, "client.Verify")
	out.client = &clientSession
	return out
}
