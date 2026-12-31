// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package srp

import (
	"bytes"
	"crypto/subtle"
	"fmt"
	"io"
	"math/big"
	"sync/atomic"
)

// Server is the server's side of one exchange.
type Server struct {
	state    atomic.Int32
	identity string
	salt     []byte
	v, b, B  *big.Int
}

// String says where the server stands, never what it holds.
func (s *Server) String() string {
	return "srp.Server{" + stateName(s.state.Load()) + "}"
}

// Format prints String whatever the verb, so printing a Server shows no exponent or verifier.
func (s *Server) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(s.String()))
}

// NewServer starts an exchange for identity with the account's record, or the one FakeVerifier
// makes in its place, and returns B.
func NewServer(rand io.Reader, identity string, v Verifier) (*Server, []byte, error) {
	if err := checkIdentity(identity); err != nil {
		return nil, nil, err
	}
	return startServer(rand, identity, v)
}

// startServer is NewServer without the identity rule.
func startServer(rand io.Reader, identity string, ver Verifier) (*Server, []byte, error) {
	v, err := checkVerifier(ver)
	if err != nil {
		return nil, nil, err
	}
	kv := new(big.Int).Mul(multK, v)
	for range maxServerTries {
		b, err := randomExponent(rand)
		if err != nil {
			return nil, nil, err
		}
		B := new(big.Int).Exp(groupG, b, groupN)
		B.Add(B, kv)
		B.Mod(B, groupN)
		if B.Sign() == 0 {
			continue
		}
		s := &Server{identity: identity, salt: bytes.Clone(ver.Salt), v: v, b: b, B: B}
		return s, pad(B), nil
	}
	return nil, nil, ErrRandom
}

// Finish checks A and M1 and returns M2 and the session. Any failure returns one error and nothing else, a bad M1
// always ErrBadProof. A second call returns ErrState.
func (s *Server) Finish(A, m1 []byte) (m2 []byte, sess Session, err error) {
	if !s.state.CompareAndSwap(stateNew, stateUsed) {
		return nil, Session{}, ErrState
	}
	pubA, err := parsePublic(A)
	if err != nil {
		return nil, Session{}, err
	}
	u := computeU(pubA, s.B)
	if u.Sign() == 0 {
		return nil, Session{}, ErrBadPublicValue
	}
	secret, err := serverSecret(pubA, s.v, u, s.b)
	if err != nil {
		return nil, Session{}, err
	}
	key := sessionKey(secret)
	want := clientProof(s.identity, s.salt, pubA, s.B, key)
	if subtle.ConstantTimeCompare(m1, want) != 1 {
		return nil, Session{}, ErrBadProof
	}
	sess = newSession(key, transcript(s.identity, s.salt, pubA, s.B))
	return serverProof(pubA, want, key), sess, nil
}
