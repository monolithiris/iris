// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package srp

import (
	"crypto/subtle"
	"fmt"
	"io"
	"math/big"
	"sync/atomic"
)

// Option adjusts a Client.
type Option func(*options)

type options struct {
	minIterations uint32
}

// WithMinIterations sets the fewest iterations the client accepts from a server (default 100000); NewClient refuses
// a floor outside AbsoluteMinIterations to MaxIterations.
func WithMinIterations(n uint32) Option {
	return func(o *options) { o.minIterations = n }
}

// Client is the player's side of one exchange.
type Client struct {
	state    atomic.Int32
	identity string
	floor    uint32
	a, A     *big.Int
	wantM2   []byte
	session  Session
}

// String says where the client stands, never what it holds.
func (c *Client) String() string {
	return "srp.Client{" + stateName(c.state.Load()) + "}"
}

// Format prints String whatever the verb, so printing a Client shows no key or exponent.
func (c *Client) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(c.String()))
}

// NewClient starts an exchange for identity and returns the client with A, which goes to the server.
func NewClient(rand io.Reader, identity string, opts ...Option) (*Client, []byte, error) {
	if err := checkIdentity(identity); err != nil {
		return nil, nil, err
	}
	return startClient(rand, identity, opts)
}

// startClient is NewClient without the identity rule.
func startClient(rand io.Reader, identity string, opts []Option) (*Client, []byte, error) {
	cfg := options{minIterations: defaultMinIterations}
	for _, o := range opts {
		if o != nil {
			o(&cfg)
		}
	}
	if !iterationsInRange(cfg.minIterations, AbsoluteMinIterations) {
		return nil, nil, ErrWeakParameters
	}
	a, err := randomExponent(rand)
	if err != nil {
		return nil, nil, err
	}
	A := new(big.Int).Exp(groupG, a, groupN)
	return &Client{identity: identity, floor: cfg.minIterations, a: a, A: A}, pad(A), nil
}

// Finish takes the salt, iteration count and B the server sent and returns M1. A second call returns ErrState, and a
// failure ends the exchange.
func (c *Client) Finish(password, salt []byte, iterations uint32, B []byte) ([]byte, error) {
	return c.finish(password, salt, iterations, B, checkPassword)
}

// finish is Finish with the password rule given.
func (c *Client) finish(password, salt []byte, iterations uint32, B []byte, rule func([]byte) error) ([]byte, error) {
	if !c.state.CompareAndSwap(stateNew, stateUsed) {
		return nil, ErrState
	}
	pubB, err := parsePublic(B)
	if err != nil {
		return nil, err
	}
	if !iterationsInRange(iterations, c.floor) || !saltInRange(salt) {
		return nil, ErrWeakParameters
	}
	if err := rule(password); err != nil {
		return nil, err
	}
	u := computeU(c.A, pubB)
	if u.Sign() == 0 {
		return nil, ErrBadPublicValue
	}
	x, err := deriveX(c.identity, password, salt, iterations)
	if err != nil {
		return nil, err
	}
	s, err := clientSecret(pubB, x, c.a, u)
	if err != nil {
		return nil, err
	}
	key := sessionKey(s)
	m1 := clientProof(c.identity, salt, c.A, pubB, key)
	c.wantM2 = serverProof(c.A, m1, key)
	c.session = newSession(key, transcript(c.identity, salt, c.A, pubB))
	c.state.Store(stateProved)
	return m1, nil
}

// Verify checks the server's M2 and returns the session. It is allowed once, after a successful Finish.
func (c *Client) Verify(m2 []byte) (Session, error) {
	if !c.state.CompareAndSwap(stateProved, stateDone) {
		return Session{}, ErrState
	}
	if subtle.ConstantTimeCompare(m2, c.wantM2) != 1 {
		c.session = Session{}
		return Session{}, ErrBadProof
	}
	session := c.session
	c.session = Session{}
	return session, nil
}
