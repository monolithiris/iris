// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"openwatch/internal/fileutil"
)

// A stopped server keeps its live sessions in a file, so games that joined sign in again after a restart (D45), and the addresses
// its accounts used lately (Server.used).

const keptVersion = 2

type keptFile struct {
	Version  int                             `json:"version"`
	Sessions []keptSession                   `json:"sessions"`
	Used     map[string]map[string]time.Time `json:"used,omitempty"`
}

type keptSession struct {
	ID              []byte    `json:"id"`
	Account         string    `json:"account"`
	JoinHost        string    `json:"join_host,omitempty"`
	GameHost        string    `json:"game_host,omitempty"`
	Key             []byte    `json:"key"`
	Transcript      []byte    `json:"transcript"`
	Created         time.Time `json:"created"`
	Indexes         []uint32  `json:"indexes"` // used ones stay used: a recorded channel opening cannot open again
	Policies        int       `json:"policies"`
	ConsentedDigest string    `json:"consented_digest,omitempty"`
	OwnDLLSHA256    string    `json:"own_dll_sha256,omitempty"`
}

// Keep writes the live sessions to path (mode 0600) after Serve returns; with none, it removes path.
func (s *Server) Keep(path string) (int, error) {
	s.mu.Lock()
	now := s.cfg.Now()
	var kept keptFile
	kept.Version = keptVersion
	for _, sess := range s.sessions {
		if sess.ended || now.Sub(sess.created) >= s.cfg.SessionLife {
			continue
		}
		k := keptSession{ID: append([]byte(nil), sess.id[:]...), Account: sess.account, JoinHost: sess.joinHost, GameHost: sess.gameHost,
			Key: append([]byte(nil), sess.key...), Transcript: append([]byte(nil), sess.transcript...),
			Created: sess.created, Policies: sess.policies, ConsentedDigest: sess.consentedDigest, OwnDLLSHA256: sess.ownDLLSHA256}
		for index := range sess.indexes {
			k.Indexes = append(k.Indexes, index)
		}
		kept.Sessions = append(kept.Sessions, k)
	}
	kept.Used = s.used // Serve has returned: nothing changes it any more
	s.mu.Unlock()
	if len(kept.Sessions) == 0 && len(kept.Used) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
		return 0, nil
	}
	data, err := json.Marshal(kept)
	if err != nil {
		return 0, err
	}
	defer clear(data)
	if err := fileutil.WriteAtomic(path, data, 0o600); err != nil {
		return 0, err
	}
	return len(kept.Sessions), nil
}

// Restore takes the live sessions kept at path before Serve, then removes the file.
func (s *Server) Restore(path string) (int, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer clear(data)
	if err := os.Remove(path); err != nil {
		return 0, err
	}
	var kept keptFile
	if err := json.Unmarshal(data, &kept); err != nil {
		return 0, fmt.Errorf("signon: the kept sessions: %w", err)
	}
	if kept.Version != 1 && kept.Version != keptVersion {
		return 0, fmt.Errorf("signon: the kept sessions are of version %d, not 1 or %d", kept.Version, keptVersion)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.cfg.Now()
	for account, sources := range kept.Used {
		if sources != nil && s.used[account] == nil {
			s.used[account] = sources
		}
	}
	perAccount := map[string]int{}
	for _, sess := range s.sessions {
		perAccount[sess.account]++
	}
	n := 0
	for _, k := range kept.Sessions {
		if len(k.ID) != idLen || k.Account == "" || len(k.Key) == 0 || now.Sub(k.Created) >= s.cfg.SessionLife ||
			k.Created.After(now) || len(k.Indexes) > s.cfg.IndexesPerSession {
			continue
		}
		if len(s.sessions) >= s.cfg.MaxSessions || perAccount[k.Account] >= s.cfg.SessionsPerAccount {
			continue
		}
		var id [idLen]byte
		copy(id[:], k.ID)
		if _, taken := s.sessions[id]; taken {
			continue
		}
		sess := &session{id: id, account: k.Account, joinHost: k.JoinHost, gameHost: k.GameHost, key: k.Key, transcript: k.Transcript, created: k.Created,
			indexes: make(map[uint32]bool, len(k.Indexes)), channels: map[*Channel]struct{}{}, policies: k.Policies,
			consentedDigest: k.ConsentedDigest, ownDLLSHA256: k.OwnDLLSHA256}
		for _, index := range k.Indexes {
			sess.indexes[index] = true
		}
		s.sessions[id] = sess
		perAccount[k.Account]++
		n++
	}
	return n, nil
}
