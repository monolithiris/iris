// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package signin keeps what a login-service sign-in issues and the lobby later looks up: the four referral keys and
// the connection id the client hands to the lobby's handshake, and the logon's session key it repeats in its
// lobby login.
//
// Every value is random and fresh for each sign-in. The game signs in twice (a second logon after its lobby
// login), so every unexpired session key of an account is accepted. Entries expire. An account holds at most
// PerAccount live sign-ins, its oldest dropped for a new one, so that no account can fill the store; when the
// store holds its maximum it refuses new sign-ins rather than drop other accounts' live ones.
package signin

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamhandshake"
)

// SessionKeySize is the length of a logon's session key.
const SessionKeySize = 64

// Defaults of a Config's zero fields.
const (
	DefaultTTL        = 24 * time.Hour
	DefaultMax        = 16384 // 2048 accounts at DefaultPerAccount: 1024 filled in three hours of a busy evening and shut everyone else out (2026-12-29)
	DefaultPerAccount = 8
)

// freshFor is how long after its issue Clear leaves a sign-in alone: its game may still be on its way to the lobby.
const freshFor = 10 * time.Minute

// Errors the store returns.
var (
	ErrFull    = errors.New("signin: the store holds its maximum of live sign-ins")
	ErrUnknown = errors.New("signin: no live sign-in has this connection id")
	ErrAccount = errors.New("signin: no account name")
	ErrRandom  = errors.New("signin: the random source gives no new connection id")
)

// Issued is what one sign-in hands to the client: the referral's connection id and keys, and the session key.
type Issued struct {
	CID          uint64
	Keys         jamhandshake.Keys
	SessionKey   [SessionKeySize]byte
	ReferralHost string
}

// Config is how a Store runs; zero fields take the defaults.
type Config struct {
	TTL        time.Duration    // how long a sign-in stays valid (DefaultTTL)
	Max        int              // the most live sign-ins held at once (DefaultMax)
	PerAccount int              // the most live sign-ins of one account (DefaultPerAccount)
	Now        func() time.Time // the clock (time.Now)
	Rand       io.Reader        // the random source (crypto/rand)
}

// IntegrityConsent holds the verified integrity disclosure digest and optional client DLL SHA-256 bound to a sign-in.
type IntegrityConsent struct {
	Digest       string
	OwnDLLSHA256 string
}

type entry struct {
	account string
	patched bool
	consent IntegrityConsent
	issued  Issued
	expires time.Time
	order   uint64 // the issue's place among all issues, to find an account's oldest
}

// Store holds the live sign-ins. It is safe for concurrent use.
type Store struct {
	ttl        time.Duration
	max        int
	perAccount int
	now        func() time.Time
	rand       io.Reader
	issues     uint64

	mu      sync.Mutex
	entries map[uint64]*entry // by connection id
}

// New returns an empty store.
func New(cfg Config) *Store {
	s := &Store{ttl: cfg.TTL, max: cfg.Max, perAccount: cfg.PerAccount, now: cfg.Now, rand: cfg.Rand,
		entries: map[uint64]*entry{}}
	if s.ttl <= 0 {
		s.ttl = DefaultTTL
	}
	if s.max <= 0 {
		s.max = DefaultMax
	}
	if s.perAccount <= 0 {
		s.perAccount = DefaultPerAccount
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.rand == nil {
		s.rand = rand.Reader
	}
	return s
}

// Issue draws a new sign-in for account: a connection id, four keys and a session key, all random.
func (s *Store) Issue(account string) (Issued, error) {
	return s.IssueForHost(account, "", false)
}

// IssuePatched is Issue that also records whether the account's game has the change of the install add-on. The record belongs
// to this connection id and ends with it.
func (s *Store) IssuePatched(account string, patched bool) (Issued, error) {
	return s.IssueForHost(account, "", patched)
}

// IssueForHost records the host of the lobby referral with the sign-in.
func (s *Store) IssueForHost(account, host string, patched bool) (Issued, error) {
	if account == "" {
		return Issued{}, ErrAccount
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.purge(now)
	s.dropOldest(account)
	if len(s.entries) >= s.max {
		return Issued{}, ErrFull
	}
	var raw [8 + 4*64 + SessionKeySize]byte
	issued := Issued{ReferralHost: host}
	for attempt := 0; ; attempt++ {
		if attempt == 8 {
			return Issued{}, ErrRandom
		}
		if _, err := io.ReadFull(s.rand, raw[:]); err != nil {
			return Issued{}, err
		}
		issued.CID = binary.LittleEndian.Uint64(raw[:8])
		if _, taken := s.entries[issued.CID]; issued.CID != 0 && !taken {
			break
		}
	}
	for i := range issued.Keys {
		copy(issued.Keys[i][:], raw[8+64*i:])
	}
	copy(issued.SessionKey[:], raw[8+4*64:])
	clear(raw[:])
	s.issues++
	s.entries[issued.CID] = &entry{account: account, patched: patched, issued: issued, expires: now.Add(s.ttl), order: s.issues}
	return issued, nil
}

// dropOldest makes room for one more sign-in of account by forgetting its oldest when it holds PerAccount.
func (s *Store) dropOldest(account string) {
	var oldest uint64
	var oldestCID uint64
	held := 0
	for cid, e := range s.entries {
		if e.account != account {
			continue
		}
		held++
		if oldest == 0 || e.order < oldest {
			oldest, oldestCID = e.order, cid
		}
	}
	if held >= s.perAccount {
		delete(s.entries, oldestCID)
	}
}

// Keys returns the referral keys of a connection id; it has the type of jamhandshake.KeySource.
func (s *Store) Keys(cid uint64) (jamhandshake.Keys, error) {
	e, ok := s.lookup(cid)
	if !ok {
		return jamhandshake.Keys{}, ErrUnknown
	}
	return e.issued.Keys, nil
}

// Account returns the account a connection id was issued to.
func (s *Store) Account(cid uint64) (string, bool) {
	e, ok := s.lookup(cid)
	if !ok {
		return "", false
	}
	return e.account, true
}

// Patched is what IssuePatched recorded for a live sign-in; false for a connection id that is unknown, expired or revoked.
func (s *Store) Patched(cid uint64) bool {
	e, ok := s.lookup(cid)
	return ok && e.patched
}

// ReferralHost returns the host of a live sign-in's lobby referral.
func (s *Store) ReferralHost(cid uint64) string {
	e, _ := s.lookup(cid)
	return e.issued.ReferralHost
}

// SetIntegrityConsent attaches verified integrity consent metadata to a live sign-in.
func (s *Store) SetIntegrityConsent(cid uint64, consent IntegrityConsent) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[cid]
	if !ok {
		return false
	}
	if !s.now().Before(e.expires) {
		delete(s.entries, cid)
		return false
	}
	e.consent = consent
	return true
}

// IntegrityConsent returns the verified integrity consent bound to a live sign-in, if any.
func (s *Store) IntegrityConsent(cid uint64) (IntegrityConsent, bool) {
	e, ok := s.lookup(cid)
	if !ok || e.consent.Digest == "" {
		return IntegrityConsent{}, false
	}
	return e.consent, true
}

func (s *Store) lookup(cid uint64) (entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[cid]
	if !ok {
		return entry{}, false
	}
	if !s.now().Before(e.expires) {
		delete(s.entries, cid)
		return entry{}, false
	}
	return *e, true
}

// CheckSessionKey returns the account of a live sign-in whose session key is key. Every live key is compared,
// each in constant time, whether or not one matched before it.
func (s *Store) CheckSessionKey(key []byte) (account string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var found *entry
	for _, e := range s.entries {
		if subtle.ConstantTimeCompare(e.issued.SessionKey[:], key) == 1 && now.Before(e.expires) {
			found = e
		}
	}
	if found == nil {
		return "", false
	}
	return found.account, true
}

// Revoke forgets every sign-in of the account, under whatever spelling of its name it was signed in, and returns how
// many there were.
func (s *Store) Revoke(account string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for cid, e := range s.entries {
		if accounts.SameName(e.account, account) {
			delete(s.entries, cid)
			n++
		}
	}
	return n
}

// Clear forgets the sign-ins that are neither in use nor new (freshFor) and returns how many there were and how many are left.
func (s *Store) Clear(inUse func(cid uint64, account string) bool) (cleared, left int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for cid, e := range s.entries {
		if now.Sub(e.expires.Add(-s.ttl)) >= freshFor && !inUse(cid, e.account) {
			delete(s.entries, cid)
			cleared++
		}
	}
	return cleared, len(s.entries)
}

// Len returns the number of live sign-ins.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purge(s.now())
	return len(s.entries)
}

func (s *Store) purge(now time.Time) {
	for cid, e := range s.entries {
		if !now.Before(e.expires) {
			delete(s.entries, cid)
		}
	}
}
