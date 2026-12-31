// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
)

// A signed-in launcher asks for the server's clean-install policy, the files its game install must hold before the
// launcher starts the game, on a connection of its own (kind 4), after the welcome:
//
//	policy, launcher: session id (16)
//	policy, server: status (1 byte: 0 a policy follows, 1 none or refused, 2 still preparing), then length (4), policy (JSON), MAC (32)
//
// The MAC binds the session id, transcript, length and exact JSON to the session key, as the welcome's does. A welcome
// whose "policy" is 0 or absent offers none; a launcher that does not know the request never sends it, and the welcome's
// other fields are as before, so an older launcher signs in as it did. The policy's own format is versioned inside it
// (package cleanpolicy).
const (
	kindPolicy          = 4
	statusPolicyPending = 2
	// PolicyVersion is the version of the policy request a welcome offers in its "policy" field.
	PolicyVersion = 1
	// MaxPolicy is the largest policy the server sends and a launcher reads.
	MaxPolicy = 1 << 20
	// DefaultPoliciesPerSession is how many completed policy responses one session may request.
	DefaultPoliciesPerSession = 4
	// DefaultPolicyPollsPerSession is how many pending policy polls one session may make while the server hashes its install.
	DefaultPolicyPollsPerSession = 120
)

// ErrNoPolicy is a server that offers no clean-install policy, or one that refused to send it.
var ErrNoPolicy = errors.New("signon: the server sends no clean-install policy")

// ErrPolicyPending reports that the server is still preparing its clean-install policy and the launcher should retry.
var ErrPolicyPending = errors.New("signon: the server is still preparing the clean-install policy")

func policyMAC(key, transcript, id, text []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("openwatch signon v3 policy\x00"))
	m.Write(transcript)
	m.Write(id)
	m.Write(appendU32(nil, uint32(len(text))))
	m.Write(text)
	return m.Sum(nil)
}

// servePolicy answers a policy request: the session must be live, and may ask PoliciesPerSession times.
func (s *Server) servePolicy(conn net.Conn) {
	source := sourceOf(conn)
	raw, err := readFull(conn, idLen)
	if err != nil {
		return
	}
	var id [idLen]byte
	copy(id[:], raw)
	refuse := func() { _, _ = conn.Write([]byte{statusRefuse}) }
	s.mu.Lock()
	sess, ok := s.sessions[id]
	live := ok && !sess.ended && s.cfg.Now().Sub(sess.created) < s.cfg.SessionLife &&
		sess.policies < s.cfg.PoliciesPerSession && sess.policyPolls < s.cfg.PolicyPollsPerSession
	var key, transcript []byte
	var account string
	if live {
		sess.policies++
		key, transcript, account = sess.key, sess.transcript, sess.account
	}
	s.mu.Unlock()
	if !live || s.cfg.Policy == nil {
		s.limited("policy "+source, "[signon] %s a policy request of no live session, or one over its limits, refused", source)
		refuse()
		return
	}
	text, err := s.cfg.Policy(account)
	if errors.Is(err, ErrPolicyPending) {
		s.mu.Lock()
		if sess.policies > 0 {
			sess.policies--
		}
		sess.policyPolls++
		over := sess.policyPolls > s.cfg.PolicyPollsPerSession
		s.mu.Unlock()
		if over {
			s.limited("policy "+source, "[signon] %s a policy request of no live session, or one over its limits, refused", source)
			refuse()
			return
		}
		_, _ = conn.Write([]byte{statusPolicyPending})
		return
	}
	if err == nil && len(text) > MaxPolicy {
		err = fmt.Errorf("the policy has %d bytes, maximum %d", len(text), MaxPolicy)
	}
	if err != nil {
		s.limited("policy error", "[signon] the clean-install policy for %q: %v", account, err)
		refuse()
		return
	}
	reply := append([]byte{statusGo}, appendU32(nil, uint32(len(text)))...)
	reply = append(append(reply, text...), policyMAC(key, transcript, id[:], text)...)
	if _, err := conn.Write(reply); err != nil {
		return
	}
	s.cfg.Log.Infof("[signon] %s sent the clean-install policy to %q", source, account)
}

// Policy asks the server for its clean-install policy and returns its JSON, checked against the session's key.
// ErrNoPolicy when the welcome offers none or the server refuses.
func (s *Session) Policy(ctx context.Context) ([]byte, error) {
	if s.Welcome.Policy != PolicyVersion {
		return nil, ErrNoPolicy
	}
	dialer := net.Dialer{Timeout: DefaultDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := conn.SetDeadline(time.Now().Add(DefaultChannelTimeout)); err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(append([]byte(magic), kindPolicy), s.id[:]...)); err != nil {
		return nil, err
	}
	r := bufio.NewReader(conn)
	status, err := readByte(r)
	if err != nil {
		if closedByPeer(err) {
			return nil, ErrNoPolicy
		}
		return nil, err
	}
	switch status {
	case statusGo:
	case statusPolicyPending:
		return nil, ErrPolicyPending
	default:
		return nil, ErrNoPolicy
	}
	head, err := readFull(r, 4)
	if err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head)
	if n > MaxPolicy {
		return nil, errProtocol
	}
	text, err := readFull(r, int(n))
	if err != nil {
		return nil, err
	}
	tag, err := readFull(r, proofLen)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(tag, policyMAC(s.key, s.transcript, s.id[:], text)) {
		return nil, fmt.Errorf("%w: the policy's MAC does not match", errProtocol)
	}
	return text, nil
}
