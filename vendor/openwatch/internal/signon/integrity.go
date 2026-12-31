// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// A signed-in launcher whose welcome carries an active IntegrityDisclosure submits explicit consent on a connection of
// its own (kind 9) before opening any Battle.net channel:
//
//	integrity consent, launcher: session id (16), payload length (2 BE), JSON IntegrityConsent, MAC (32)
//	integrity consent, server: status (1 byte: 0 accepted, 1 refused)
//
// The MAC is HMAC-SHA256 under an HKDF-SHA256 key derived from the SRP session key and transcript with the domain
// "openwatch signon v3 integrity consent", binding the session id, payload length and exact JSON payload.
const (
	kindIntegrityConsent byte = 9
	// IntegrityDisclosureVersion is the current schema version for IntegrityDisclosure.
	IntegrityDisclosureVersion = 1
	// MaxIntegrityConsent is the maximum JSON size accepted for an IntegrityConsent payload.
	MaxIntegrityConsent = 4096
	// DefaultConsentsPerSession bounds how many consent submissions one session may send.
	DefaultConsentsPerSession = 8
	integrityConsentDomain    = "openwatch signon v3 integrity consent"
)

// ErrIntegrityConsentRequired is returned when a channel is refused because the session has not consented to the
// server's active integrity policy.
var ErrIntegrityConsentRequired = errors.New("integrity consent required for current server policy")

// ErrIntegrityConsentRefused is returned when the server refuses a consent submission.
var ErrIntegrityConsentRefused = errors.New("signon: integrity consent refused")

// IntegrityConsent is the launcher's signed consent message submitted over kindIntegrityConsent.
type IntegrityConsent struct {
	Digest          string `json:"digest"`
	CleanPolicyHash string `json:"clean_policy_hash,omitempty"`
	CleanInstallOK  bool   `json:"clean_install_ok,omitempty"`
	LauncherCommit  string `json:"launcher_commit,omitempty"`
	OwnDLLSHA256    string `json:"own_dll_sha256,omitempty"`
}

func integrityConsentMAC(key, transcript []byte, id [idLen]byte, payload []byte) ([]byte, error) {
	k, err := hkdf.Key(sha256.New, key, transcript, integrityConsentDomain, 32)
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, k)
	m.Write(id[:])
	m.Write(appendU16(nil, uint16(len(payload))))
	m.Write(payload)
	return m.Sum(nil), nil
}

func normalizeDisclosure(d *IntegrityDisclosure) *IntegrityDisclosure {
	if d == nil || d.Mode == "" || d.Mode == "off" {
		return nil
	}
	cp := *d
	if cp.Version == 0 {
		cp.Version = IntegrityDisclosureVersion
	}
	if cp.Digest == "" {
		cp.Digest = cp.ComputeDigest()
	}
	return &cp
}

func validHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// SetIntegrity sets or clears the active IntegrityDisclosure advertised in welcomes and enforced on channel opens.
func (s *Server) SetIntegrity(d *IntegrityDisclosure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.integrity = normalizeDisclosure(d)
}

// SetIntegrityPolicyHash updates PolicyHash on the active disclosure without altering Digest.
func (s *Server) SetIntegrityPolicyHash(hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.integrity != nil {
		s.integrity.PolicyHash = hash
	}
}

// Integrity returns a copy of the active IntegrityDisclosure, or nil when integrity checks are off.
func (s *Server) Integrity() *IntegrityDisclosure {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.integrity == nil {
		return nil
	}
	cp := *s.integrity
	return &cp
}

func (s *Server) requiresIntegrityConsentLocked() bool {
	return s.integrity != nil && s.integrity.Mode != "" && s.integrity.Mode != "off"
}

// IntegrityConsent returns the verified consent digest and optional own-DLL SHA-256 of account's newest live consented session.
func (s *Server) IntegrityConsent(account string) (digest, ownDLLSHA256 string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.requiresIntegrityConsentLocked() {
		return "", "", false
	}
	wantDigest := s.integrity.Digest
	now := s.cfg.Now()
	var best *session
	for _, sess := range s.sessions {
		if sess.ended || sess.account != account || now.Sub(sess.created) >= s.cfg.SessionLife || sess.consentedDigest == "" || sess.consentedDigest != wantDigest {
			continue
		}
		if best == nil || sess.created.After(best.created) {
			best = sess
		}
	}
	if best == nil {
		return "", "", false
	}
	return best.consentedDigest, best.ownDLLSHA256, true
}

// HasSession reports whether account currently holds any live sign-in session.
func (s *Server) HasSession(account string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.cfg.Now()
	for _, sess := range s.sessions {
		if !sess.ended && sess.account == account && now.Sub(sess.created) < s.cfg.SessionLife {
			return true
		}
	}
	return false
}

func (s *Server) serveIntegrityConsent(conn net.Conn) {
	source := sourceOf(conn)
	head, err := readFull(conn, idLen+2)
	if err != nil {
		return
	}
	var id [idLen]byte
	copy(id[:], head[:idLen])
	n := int(binary.BigEndian.Uint16(head[idLen:]))
	if n == 0 || n > MaxIntegrityConsent {
		_, _ = conn.Write([]byte{statusRefuse})
		return
	}
	rest, err := readFull(conn, n+proofLen)
	if err != nil {
		return
	}
	payload := rest[:n]
	tag := rest[n:]

	refuse := func(key, reason string) {
		s.limited(key, "[signon] %s integrity consent refused: %s", source, reason)
		_, _ = conn.Write([]byte{statusRefuse})
	}

	var c IntegrityConsent
	if err := json.Unmarshal(payload, &c); err != nil {
		refuse("consent json "+source, "malformed JSON")
		return
	}
	ownHash := strings.ToLower(strings.TrimSpace(c.OwnDLLSHA256))
	if ownHash != "" && !validHexSHA256(ownHash) {
		refuse("consent hash "+source, "invalid own_dll_sha256")
		return
	}

	s.mu.Lock()
	sess, ok := s.sessions[id]
	live := ok && !sess.ended && s.cfg.Now().Sub(sess.created) < s.cfg.SessionLife && sess.consents < s.cfg.ConsentsPerSession
	active := s.requiresIntegrityConsentLocked()
	wantDigest := ""
	if active {
		wantDigest = s.integrity.Digest
	}
	var account string
	if live && active {
		wantMAC, macErr := integrityConsentMAC(sess.key, sess.transcript, id, payload)
		if macErr != nil || !hmac.Equal(wantMAC, tag) {
			s.mu.Unlock()
			refuse("consent mac "+source, "invalid MAC")
			return
		}
		if c.Digest == "" || c.Digest != wantDigest {
			s.mu.Unlock()
			refuse("consent digest "+source, "digest does not match current server policy")
			return
		}
		sess.consents++
		sess.consentedDigest = c.Digest
		sess.ownDLLSHA256 = ownHash
		account = sess.account
		s.mu.Unlock()
		short := c.Digest
		if len(short) > 12 {
			short = short[:12]
		}
		s.cfg.Log.Infof("[signon] %s recorded integrity consent for %q (digest %s)", source, account, short)
		_, _ = conn.Write([]byte{statusGo})
		return
	}
	s.mu.Unlock()
	if !active {
		refuse("consent inactive "+source, "integrity consent is not active")
		return
	}
	refuse("consent session "+source, "no live session or over limit")
}

// SendIntegrityConsent submits authenticated player consent for the server's active IntegrityDisclosure.
func (s *Session) SendIntegrityConsent(ctx context.Context, c IntegrityConsent) error {
	payload, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if len(payload) == 0 || len(payload) > MaxIntegrityConsent {
		return fmt.Errorf("%w: consent payload length %d", errProtocol, len(payload))
	}
	mac, err := integrityConsentMAC(s.key, s.transcript, s.id, payload)
	if err != nil {
		return err
	}
	dialer := net.Dialer{Timeout: DefaultDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := conn.SetDeadline(time.Now().Add(DefaultChannelTimeout)); err != nil {
		return err
	}
	req := append([]byte(magic), kindIntegrityConsent)
	req = append(req, s.id[:]...)
	req = appendU16(req, uint16(len(payload)))
	req = append(req, payload...)
	req = append(req, mac...)
	if _, err := conn.Write(req); err != nil {
		return err
	}
	status, err := readByte(conn)
	if err != nil {
		if closedByPeer(err) {
			return ErrIntegrityConsentRefused
		}
		return err
	}
	if status != statusGo {
		return ErrIntegrityConsentRefused
	}
	s.setConsentedDigest(c.Digest)
	return nil
}
