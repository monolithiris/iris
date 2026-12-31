// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"
)

// A server whose welcome names an SSH fallback ("fallback": an ssh:// address) answers a signed-in launcher's freeze
// probe (kind 5) on a connection of its own:
//
//	probe, launcher: session id (16)
//	probe, server: status (1 byte: 0 go on, 1 refused), then sealed length (2), sealed (nonce 12 and the AES-256-GCM
//	                 of the SSH server's key for the fallback login, empty for none), then ProbeBytes bytes
//
// Some networks freeze every connection to a data centre abroad after about its first 16 KB, with no reset (Russia
// since 2025-06): there a sign-in, which is small, gets through, and the game's Battle.net streams and matches then
// stall. The probe's bytes arrive whole on any other network, and stall on such a one, which is how a launcher tells
// that it must go through the SSH server; the key comes first, well inside what gets through. It is sealed under a key
// of the session's, the session id its additional data, as the probe's bytes and the welcome are seen on the way. A
// launcher that does not know the probe never asks, and a welcome without "fallback" offers none.
const (
	kindProbe = 5
	// ProbeBytes is what a probe brings after the key: past any freeze's threshold (16 KB, or 10 to 25 packets).
	ProbeBytes = 64 << 10
	// ProbeStall is how long a probe's bytes may stop before the launcher takes the connection for frozen.
	ProbeStall = 4 * time.Second
	// MaxFallbackKey is the largest SSH key a server sends and a launcher reads.
	MaxFallbackKey = 16 << 10
	// DefaultProbesPerSession is how many times one session may probe.
	DefaultProbesPerSession = 4
)

// Fallback is a server's SSH fallback: the ssh:// address its welcome names, and the private key of that address's
// login (OpenSSH format), which signed-in launchers get sealed. A non-empty key is required so launchers never fall
// back to offering personal SSH keys or an SSH agent.
type Fallback struct {
	Address string
	Key     []byte
}

// fallbackLookupWait bounds DNS resolution when validating a server-supplied SSH fallback host.
const fallbackLookupWait = 5 * time.Second

// fallbackLookupHost and fallbackInterfaceAddrs are test seams for fallback host validation.
var (
	fallbackLookupHost = func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}
	fallbackInterfaceAddrs = net.InterfaceAddrs
)

var (
	fallbackCGNAT     = netip.MustParsePrefix("100.64.0.0/10")
	fallbackBenchmark = netip.MustParsePrefix("198.18.0.0/15")
	fallbackIETF      = netip.MustParsePrefix("192.0.0.0/24")
)

func fallbackIsThisPC(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() {
		return false
	}
	if a.IsLoopback() {
		return true
	}
	addrs, err := fallbackInterfaceAddrs()
	if err != nil {
		return true // unknown: treat as this PC so a remote server cannot target it
	}
	for _, ia := range addrs {
		if p, err := netip.ParsePrefix(ia.String()); err == nil && p.Addr().Unmap() == a {
			return true
		}
	}
	return false
}

func fallbackIsPrivate(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() {
		return false
	}
	if a.IsPrivate() {
		return true
	}
	return a.Is4() && (fallbackCGNAT.Contains(a) || fallbackBenchmark.Contains(a))
}

func fallbackIsPublic(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || fallbackIsPrivate(a) {
		return false
	}
	if a.Is4() {
		b := a.As4()
		if b[0] == 0 || b[0] >= 224 || fallbackIETF.Contains(a) {
			return false
		}
	}
	return true
}

func parseFallbackSSHHost(raw string) (string, error) {
	rest, ok := strings.CutPrefix(raw, "ssh://")
	if !ok {
		return "", errors.New("not an ssh:// address")
	}
	login, dest, found := strings.Cut(rest, "/")
	if !found || strings.TrimSuffix(dest, "/") == "" {
		return "", errors.New("missing fallback target")
	}
	user, at, found := strings.Cut(login, "@")
	if !found || user == "" || at == "" {
		return "", errors.New("missing fallback login or host")
	}
	host := at
	if h, _, err := net.SplitHostPort(at); err == nil {
		host = h
	}
	if host == "" {
		return "", errors.New("empty fallback SSH host")
	}
	return strings.ToLower(host), nil
}

// validateFallbackAddress refuses a server-supplied SSH fallback whose SSH host targets this PC, loopback, private,
// link-local, unspecified, or non-public addresses, unless the sign-in connection itself reached loopback/private.
// On success it returns the validated IP address to pin when invoking ssh (preventing DNS rebinding TOCTOU).
func validateFallbackAddress(ctx context.Context, raw string, reached netip.Addr) (netip.Addr, error) {
	host, err := parseFallbackSSHHost(raw)
	if err != nil {
		return netip.Addr{}, err
	}
	reached = reached.Unmap()
	reachedThisPC := reached.IsValid() && fallbackIsThisPC(reached)
	reachedPrivate := reached.IsValid() && (reachedThisPC || fallbackIsPrivate(reached))

	checkIP := func(ip netip.Addr) error {
		ip = ip.Unmap()
		if !ip.IsValid() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
			return fmt.Errorf("fallback SSH host %q resolves to unusable address %s", host, ip)
		}
		if ip.Is4() {
			b := ip.As4()
			if b[0] == 0 || b[0] >= 224 {
				return fmt.Errorf("fallback SSH host %q resolves to unusable IPv4 address %s", host, ip)
			}
		}
		if fallbackIsThisPC(ip) {
			if reachedThisPC {
				return nil
			}
			return fmt.Errorf("remote server fallback SSH host %q targets this PC or loopback (%s)", host, ip)
		}
		if !fallbackIsPublic(ip) {
			if reachedPrivate {
				return nil
			}
			return fmt.Errorf("remote server fallback SSH host %q targets non-public address %s", host, ip)
		}
		return nil
	}

	if ip, err := netip.ParseAddr(host); err == nil {
		if err := checkIP(ip); err != nil {
			return netip.Addr{}, err
		}
		return ip.Unmap(), nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		if reachedThisPC {
			return netip.AddrFrom4([4]byte{127, 0, 0, 1}), nil
		}
		return netip.Addr{}, fmt.Errorf("remote server fallback SSH host %q targets loopback", host)
	}
	lookupCtx, cancel := context.WithTimeout(ctx, fallbackLookupWait)
	addrs, err := fallbackLookupHost(lookupCtx, host)
	cancel()
	if err != nil || len(addrs) == 0 {
		if reachedPrivate {
			return netip.Addr{}, nil
		}
		if err == nil {
			err = errors.New("no addresses returned")
		}
		return netip.Addr{}, fmt.Errorf("fallback SSH host %q could not be verified: %w", host, err)
	}
	var pinned netip.Addr
	for _, ip := range addrs {
		if err := checkIP(ip); err != nil {
			return netip.Addr{}, err
		}
		u := ip.Unmap()
		if !pinned.IsValid() || (!pinned.Is4() && u.Is4()) {
			pinned = u
		}
	}
	return pinned, nil
}

// ErrFrozen is a probe whose bytes stopped coming: the connection to the server froze.
var ErrFrozen = errors.New("signon: the connection to the server froze")

// ErrNoFallback is a server that names no SSH fallback, or that refused the probe.
var ErrNoFallback = errors.New("signon: the server offers no SSH fallback")

func fallbackAEAD(key, transcript []byte) (cipher.AEAD, error) {
	k, err := hkdf.Key(sha256.New, key, transcript, "openwatch signon v3 fallback key", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// serveProbe answers a probe: the session must be live, and may ask ProbesPerSession times.
func (s *Server) serveProbe(conn net.Conn) {
	source := sourceOf(conn)
	raw, err := readFull(conn, idLen)
	if err != nil {
		return
	}
	var id [idLen]byte
	copy(id[:], raw)
	s.mu.Lock()
	sess, ok := s.sessions[id]
	live := ok && !sess.ended && s.cfg.Now().Sub(sess.created) < s.cfg.SessionLife && sess.probes < s.cfg.ProbesPerSession
	var key, transcript []byte
	var account string
	if live {
		sess.probes++
		key, transcript, account = sess.key, sess.transcript, sess.account
	}
	s.mu.Unlock()
	if !live || s.cfg.Fallback.Address == "" || len(bytes.TrimSpace(s.cfg.Fallback.Key)) == 0 {
		s.limited("probe "+source, "[signon] %s a probe of no live session, or one over its limits, refused", source)
		_, _ = conn.Write([]byte{statusRefuse})
		return
	}
	aead, err := fallbackAEAD(key, transcript)
	if err != nil {
		_, _ = conn.Write([]byte{statusRefuse})
		return
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		_, _ = conn.Write([]byte{statusRefuse})
		return
	}
	sealed := aead.Seal(nonce, nonce, s.cfg.Fallback.Key, id[:])
	reply := append(appendU16([]byte{statusGo}, uint16(len(sealed))), sealed...)
	reply = append(reply, make([]byte, ProbeBytes)...)
	if _, err := conn.Write(reply); err != nil {
		s.cfg.Log.Infof("[signon] %s: the probe of %q did not go through (%v)", source, account, err)
		return
	}
	s.cfg.Log.Infof("[signon] %s sent the freeze probe to %q", source, account)
}

// Probe asks the server for its SSH fallback's key and the probe's bytes after it. It returns the non-empty key and
// how many of the bytes came; ErrFrozen when they stopped for ProbeStall, with the key, which came before them, or
// when the connection ended before all came (on a network that does not freeze them, they all come first);
// ErrNoFallback when the welcome offers none, names a disallowed fallback SSH host, or the server refuses. Empty SSH
// keys are rejected so a launcher never drops -i and offers personal SSH keys or an SSH agent.
func (s *Session) Probe(ctx context.Context) (key []byte, received int, err error) {
	if s.Welcome.Fallback == "" {
		return nil, 0, ErrNoFallback
	}
	pinned, err := validateFallbackAddress(ctx, s.Welcome.Fallback, s.reached)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrNoFallback, err)
	}
	s.setFallbackIP(pinned)
	dialer := net.Dialer{Timeout: DefaultDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return nil, 0, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := conn.SetDeadline(time.Now().Add(DefaultChannelTimeout)); err != nil {
		return nil, 0, err
	}
	if _, err := conn.Write(append(append([]byte(magic), kindProbe), s.id[:]...)); err != nil {
		return nil, 0, err
	}
	r := bufio.NewReader(conn)
	status, err := readByte(r)
	if err != nil {
		if closedByPeer(err) {
			return nil, 0, ErrNoFallback
		}
		return nil, 0, err
	}
	if status != statusGo {
		return nil, 0, ErrNoFallback
	}
	head, err := readFull(r, 2)
	if err != nil {
		return nil, 0, err
	}
	n := int(binary.BigEndian.Uint16(head))
	aead, err := fallbackAEAD(s.key, s.transcript)
	if err != nil {
		return nil, 0, err
	}
	if n <= aead.NonceSize()+aead.Overhead() || n > aead.NonceSize()+aead.Overhead()+MaxFallbackKey {
		return nil, 0, errProtocol
	}
	sealed, err := readFull(r, n)
	if err != nil {
		return nil, 0, err
	}
	key, err = aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], s.id[:])
	if err != nil {
		return nil, 0, fmt.Errorf("%w: the fallback's key does not open", errProtocol)
	}
	if len(bytes.TrimSpace(key)) == 0 {
		return nil, 0, fmt.Errorf("%w: the fallback's key is empty", errProtocol)
	}
	buf := make([]byte, 16<<10)
	for received < ProbeBytes {
		if err := conn.SetReadDeadline(time.Now().Add(ProbeStall)); err != nil {
			return key, received, err
		}
		m, err := r.Read(buf[:min(len(buf), ProbeBytes-received)])
		received += m
		if err != nil && received < ProbeBytes {
			why := "they stopped"
			if !errors.Is(err, os.ErrDeadlineExceeded) {
				why = err.Error()
			}
			return key, received, fmt.Errorf("%w after %d of %d bytes (%s)", ErrFrozen, received, ProbeBytes, why)
		}
	}
	return key, received, nil
}
