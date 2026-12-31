// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

// A signed-in launcher that carries the game's datagrams itself (internal/gameroute) asks, on a connection of its own,
// that the matches of its session name the game server at 127.0.0.1 (kind 8):
//
//	loopback game, launcher: session id (16), the route report (10), then the HMAC-SHA256 of both under a key of the
//	                         session's (32)
//	loopback game, server: status (1 byte: 0 go on, 1 refused)
//
// The route report is what the launcher's pick measured, for the server's log: the picked route's median and 90th
// percentile round trip, the middle and slowest of every timed route's medians (u16 BE each, in 0.1 ms), the picked
// route's loss in percent and how many routes were timed (u8 each). The log line next to the match's own round trips
// shows what the pick gained over a route drawn at random.
//
// The lobby and voice keep the dialed host. The HMAC proves the session's key, which never crosses the network, so one
// who saw the id cannot cut another player off their game server. A server that does not know the kind closes the
// connection, and the launcher then lets the game go to the dialed host itself.
const kindLoopbackGame = 8

// DefaultLoopbackGamesPerSession bounds how many loopback-game route reports one session may submit.
const DefaultLoopbackGamesPerSession = 8

// LoopbackGameHost is the game server's host for a session that asked for loopback.
const LoopbackGameHost = "127.0.0.1"

// ErrNoLoopbackGame is a server that refused the request, or does not know it.
var ErrNoLoopbackGame = errors.New("signon: the server does not send the game to loopback")

// RouteReport is what a launcher's route pick measured; times are in 0.1 ms.
type RouteReport struct {
	Median, P90     uint16 // the picked route's
	Middle, Slowest uint16 // of every timed route's medians
	LossPercent     uint8  // the picked route's
	Routes          uint8  // how many were timed
}

const routeReportLen = 10

func (r RouteReport) bytes() []byte {
	b := make([]byte, 0, routeReportLen)
	b = binary.BigEndian.AppendUint16(b, r.Median)
	b = binary.BigEndian.AppendUint16(b, r.P90)
	b = binary.BigEndian.AppendUint16(b, r.Middle)
	b = binary.BigEndian.AppendUint16(b, r.Slowest)
	return append(b, r.LossPercent, r.Routes)
}

func routeReportFrom(b []byte) RouteReport {
	return RouteReport{Median: binary.BigEndian.Uint16(b), P90: binary.BigEndian.Uint16(b[2:]), Middle: binary.BigEndian.Uint16(b[4:]),
		Slowest: binary.BigEndian.Uint16(b[6:]), LossPercent: b[8], Routes: b[9]}
}

func loopbackGameMAC(key, transcript []byte, id [idLen]byte, report []byte) ([]byte, error) {
	k, err := hkdf.Key(sha256.New, key, transcript, "openwatch signon v3 loopback game", 32)
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, k)
	m.Write(id[:])
	m.Write(report)
	return m.Sum(nil), nil
}

func (s *Server) serveLoopbackGame(conn net.Conn) {
	source := sourceOf(conn)
	raw, err := readFull(conn, idLen+routeReportLen+sha256.Size)
	if err != nil {
		return
	}
	var id [idLen]byte
	copy(id[:], raw)
	report := raw[idLen : idLen+routeReportLen]
	s.mu.Lock()
	sess, ok := s.sessions[id]
	ok = ok && !sess.ended && s.cfg.Now().Sub(sess.created) < s.cfg.SessionLife && sess.loopbackGames < s.cfg.LoopbackGamesPerSession
	if ok {
		want, err := loopbackGameMAC(sess.key, sess.transcript, id, report)
		ok = err == nil && hmac.Equal(want, raw[idLen+routeReportLen:])
	}
	account := ""
	if ok {
		sess.loopbackGames++
		sess.gameHost = LoopbackGameHost
		account = sess.account
	}
	s.mu.Unlock()
	if !ok {
		s.limited("loopback "+source, "[signon] %s a loopback game request of no live session, over its limit, or a wrong proof, refused", source)
		_, _ = conn.Write([]byte{statusRefuse})
		return
	}
	r := routeReportFrom(report)
	s.limited("loopback-ok "+account, "[signon] %s's launcher carries the game on the best of %d routes: %.1f ms (p90 %.1f, %d%% lost); the routes' medians: middle %.1f, slowest %.1f",
		account, r.Routes, float64(r.Median)/10, float64(r.P90)/10, r.LossPercent, float64(r.Middle)/10, float64(r.Slowest)/10)
	_, _ = conn.Write([]byte{statusGo})
}

// LoopbackGame asks the server to name the game server at 127.0.0.1 in this session's matches, with what the pick
// measured for its log.
func (s *Session) LoopbackGame(ctx context.Context, report RouteReport) error {
	rb := report.bytes()
	mac, err := loopbackGameMAC(s.key, s.transcript, s.id, rb)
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
	req := append(append(append([]byte(magic), kindLoopbackGame), s.id[:]...), rb...)
	if _, err := conn.Write(append(req, mac...)); err != nil {
		return err
	}
	status, err := readByte(conn)
	if err != nil {
		if closedByPeer(err) {
			return ErrNoLoopbackGame
		}
		return err
	}
	if status != statusGo {
		return ErrNoLoopbackGame
	}
	return nil
}
