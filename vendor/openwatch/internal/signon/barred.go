// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"slices"
	"sync"
	"time"

	"openwatch/internal/fileutil"
)

// The addresses of an account banned with them (account.ban-ip, #756) are barred: from one, no account is made and no other account signs in or plays. The
// banned account itself still gets as far as the game's own screen for a ban. An address is the source of a sign-in
// (sourceKey). One that many players share is never barred: this PC, a private network, a tunnel (the SSH fallback's), a relay.

// maxBarred is how many addresses one account can bar, so that a banned player who signs in through one public proxy after
// another cannot bar them all for others.
const maxBarred = 16

// usedFor is how long an account's address is remembered once its sign-in ended, so that a ban after a kick still bars it. Past
// that it may be another household's.
const usedFor = 7 * 24 * time.Hour

// bars are the barred addresses with the banned accounts that used them. Every change writes the file.
type bars struct {
	mu   sync.Mutex
	path string // "" keeps them in memory only
	by   map[string][]string
	// all are the accounts banned with their addresses: one they sign in from later is barred too.
	all []string
}

type barredFile struct {
	Addresses map[string][]string `json:"addresses"`
	Accounts  []string            `json:"accounts,omitempty"`
}

func openBars(path string) (*bars, error) {
	b := &bars{path: path, by: map[string][]string{}}
	if path == "" {
		return b, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, fmt.Errorf("signon: the barred addresses: %w", err)
	}
	var kept barredFile
	if err := json.Unmarshal(data, &kept); err != nil {
		return nil, fmt.Errorf("signon: the barred addresses in %s: %w", path, err)
	}
	if kept.Addresses != nil {
		b.by = kept.Addresses
	}
	b.all = kept.Accounts
	return b, nil
}

func (b *bars) has(source string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.by[source]) > 0
}

// follow has every address the account signs in from from now on barred.
func (b *bars) follow(account string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Contains(b.all, account) {
		return nil
	}
	b.all = append(b.all, account)
	return b.save()
}

func (b *bars) follows(account string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.all, account)
}

// add bars sources for a banned account and returns how many it had not barred before.
func (b *bars) add(account string, sources ...string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	mine := 0
	for _, accounts := range b.by {
		if slices.Contains(accounts, account) {
			mine++
		}
	}
	n := 0
	for _, source := range sources {
		if mine+n < maxBarred && !slices.Contains(b.by[source], account) {
			b.by[source] = append(b.by[source], account)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, b.save()
}

// remove takes an account's hold off every address and returns how many it held. One another banned account used stays barred.
func (b *bars) remove(account string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at, n := slices.Index(b.all, account), 0
	if at >= 0 {
		b.all = slices.Delete(b.all, at, at+1)
	}
	for source, accounts := range b.by {
		i := slices.Index(accounts, account)
		if i < 0 {
			continue
		}
		n++
		if b.by[source] = slices.Delete(accounts, i, i+1); len(b.by[source]) == 0 {
			delete(b.by, source)
		}
	}
	if n == 0 && at < 0 {
		return 0, nil
	}
	return n, b.save()
}

// save writes the file; b.mu is held.
func (b *bars) save() error {
	if b.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(barredFile{Addresses: b.by, Accounts: b.all}, "", "  ")
	if err != nil {
		return err
	}
	if err := fileutil.WriteAtomic(b.path, data, 0o600); err != nil {
		return fmt.Errorf("signon: writing the barred addresses: %w", err)
	}
	return nil
}

// remember keeps that account signed in from source now, and forgets what is past usedFor; s.mu is held.
func (s *Server) remember(account, source string) {
	now := s.cfg.Now()
	for name, sources := range s.used {
		maps.DeleteFunc(sources, func(_ string, at time.Time) bool { return now.Sub(at) >= usedFor })
		if len(sources) == 0 {
			delete(s.used, name)
		}
	}
	mine := s.used[account]
	if mine == nil {
		mine = map[string]time.Time{}
		s.used[account] = mine
	}
	mine[source] = now
	if len(mine) > maxBarred {
		delete(mine, newestFirst(mine)[maxBarred])
	}
}

func newestFirst(sources map[string]time.Time) []string {
	return slices.SortedFunc(maps.Keys(sources), func(a, b string) int { return sources[b].Compare(sources[a]) })
}

// Bar bars the addresses a banned account signed in from within usedFor, and those it signs in from later. It returns how many
// are new.
func (s *Server) Bar(account string) (int, error) {
	if err := s.bars.follow(account); err != nil {
		return 0, err
	}
	s.mu.Lock()
	now := s.cfg.Now()
	sources := slices.DeleteFunc(newestFirst(s.used[account]), func(source string) bool {
		return s.shared(source) || now.Sub(s.used[account][source]) >= usedFor
	})
	s.mu.Unlock()
	return s.bars.add(account, sources...)
}

// BarAddress bars an address the server's host names for a banned account.
func (s *Server) BarAddress(account, address string) error {
	at, err := netip.ParseAddr(address)
	if err != nil {
		return fmt.Errorf("%q is not an IP address", address)
	}
	source := sourceKey(netip.AddrPortFrom(at, 0).String())
	if s.shared(source) {
		return fmt.Errorf("%s is this PC's, a private network's, a tunnel's or a relay's: many players may share it", address)
	}
	n, err := s.bars.add(account, source)
	if err == nil && n == 0 {
		return fmt.Errorf("%s is barred for the account already, or it bars %d addresses, as many as it can", address, maxBarred)
	}
	return err
}

// Unbar lifts the bars an account's ban made.
func (s *Server) Unbar(account string) (int, error) { return s.bars.remove(account) }

// barred reports whether source is an address of a banned account that account may not use: it is not banned itself.
func (s *Server) barred(source, account string) bool {
	return s.bars.has(source) && !s.shared(source) && !s.banned(account)
}

func (s *Server) banned(account string) bool { return s.cfg.Banned != nil && s.cfg.Banned(account) }

// carrierShared is RFC 6598's range: a provider's customers or a Tailscale network behind one address.
var carrierShared = netip.MustParsePrefix("100.64.0.0/10")

// shared reports whether a source stands for more players than one, or is no address at all.
func (s *Server) shared(source string) bool {
	at, err := netip.ParseAddr(source)
	if err != nil {
		network, err := netip.ParsePrefix(source) // an IPv6 source is its /64
		if err != nil {
			return true
		}
		at = network.Addr()
	}
	return !at.IsGlobalUnicast() || at.IsPrivate() || carrierShared.Contains(at) || s.relay(source)
}
