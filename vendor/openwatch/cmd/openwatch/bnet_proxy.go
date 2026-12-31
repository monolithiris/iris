// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/logx"
	"openwatch/internal/tasks"
)

const (
	wsSubprotocol        = "v1.rpc.battle.net"
	wsGUID               = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsMaxHeaderBytes     = 16 << 10
	wsMaxControlSize     = 125
	wsMaxClientMessage   = 0x200000 // 2 MiB (matches internal/bnet/rpc.DefaultMaxMessage)
	wsMaxServerMessage   = 64 << 10 // 64 KiB (all legitimate S->C BNet RPC frames are < 1 KiB)
	wsUpgradeTimeout     = 15 * time.Second
	wsWriteTimeout       = 15 * time.Second
	wsMaxPendingRequests = 256
	wsPendingTTL         = 60 * time.Second
	wsMaxFragments       = 64
	wsMaxControlBurst    = 64

	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA
)

// referralRegistrar records validated lobby referrals from ProcessTaskResponse and returns the local proxy address
// to substitute into the rewritten ReferralInfo returned to the game client.
type referralRegistrar interface {
	Addr() string
	Register(cid uint64, keys [4][64]byte, hostv4 string) error
}

type pendingRPC struct {
	serviceHash uint32
	methodID    uint32
	createdAt   time.Time
}

type wsLimitedReader struct {
	r io.Reader
	n int64
}

func (l *wsLimitedReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errors.New("bnet proxy: HTTP upgrade header exceeds 16 KiB")
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= int64(n)
	return n, err
}

func wsAcceptKey(key string) string {
	sum := sha1.Sum([]byte(key + wsGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func wsTokens(values []string) []string {
	var out []string
	for _, v := range values {
		for _, item := range strings.Split(v, ",") {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
	}
	return out
}

func wsHasToken(values []string, want string) bool {
	for _, item := range wsTokens(values) {
		if strings.EqualFold(item, want) {
			return true
		}
	}
	return false
}

func wsValidHost(host string) bool {
	if host == "" {
		return false
	}
	for i := 0; i < len(host); i++ {
		b := host[i]
		if !('0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || strings.IndexByte("!$%&'()*+,-.:;=[]_~", b) >= 0) {
			return false
		}
	}
	return true
}

func wsValidPath(uri string) bool {
	if uri == "" || uri[0] != '/' || len(uri) > 1024 {
		return false
	}
	for i := 0; i < len(uri); i++ {
		if uri[i] < 0x21 || uri[i] >= 0x7F {
			return false
		}
	}
	return true
}

func wsUpgradeProxy(clientConn, upstreamConn net.Conn) (*bufio.Reader, *bufio.Reader, error) {
	deadline := time.Now().Add(wsUpgradeTimeout)
	_ = clientConn.SetDeadline(deadline)
	_ = upstreamConn.SetDeadline(deadline)
	ok := false
	defer func() {
		if !ok {
			_ = clientConn.SetDeadline(time.Time{})
			_ = upstreamConn.SetDeadline(time.Time{})
		}
	}()

	clientLim := &wsLimitedReader{r: clientConn, n: wsMaxHeaderBytes}
	clientBr := bufio.NewReader(clientLim)
	req, err := http.ReadRequest(clientBr)
	if err != nil {
		return nil, nil, fmt.Errorf("bnet proxy: client upgrade read: %w", err)
	}
	clientLim.n = 1<<63 - 1

	versions := req.Header.Values("Sec-WebSocket-Version")
	switch {
	case req.Method != http.MethodGet:
		return nil, nil, errors.New("bnet proxy: client upgrade method is not GET")
	case !req.ProtoAtLeast(1, 1):
		return nil, nil, errors.New("bnet proxy: client upgrade requires HTTP/1.1")
	case !wsHasToken(req.Header.Values("Connection"), "upgrade"):
		return nil, nil, errors.New("bnet proxy: missing Connection: Upgrade")
	case !wsHasToken(req.Header.Values("Upgrade"), "websocket"):
		return nil, nil, errors.New("bnet proxy: missing Upgrade: websocket")
	case len(versions) != 1 || strings.TrimSpace(versions[0]) != "13":
		return nil, nil, errors.New("bnet proxy: unsupported Sec-WebSocket-Version")
	case req.ContentLength != 0 || len(req.TransferEncoding) > 0:
		return nil, nil, errors.New("bnet proxy: upgrade request has a body")
	case !wsValidHost(req.Host) || req.URL.Host != "" || !wsValidPath(req.RequestURI):
		return nil, nil, errors.New("bnet proxy: malformed Host or Request-URI")
	}
	keys := req.Header.Values("Sec-WebSocket-Key")
	if len(keys) != 1 {
		return nil, nil, errors.New("bnet proxy: missing or repeated Sec-WebSocket-Key")
	}
	clientKey := strings.TrimSpace(keys[0])
	if decoded, err := base64.StdEncoding.DecodeString(clientKey); err != nil || len(decoded) != 16 {
		return nil, nil, errors.New("bnet proxy: invalid Sec-WebSocket-Key")
	}
	clientSubproto := ""
	for _, tok := range wsTokens(req.Header.Values("Sec-WebSocket-Protocol")) {
		if strings.EqualFold(tok, wsSubprotocol) {
			clientSubproto = tok
			break
		}
	}

	var freshRaw [16]byte
	if _, err := io.ReadFull(rand.Reader, freshRaw[:]); err != nil {
		return nil, nil, err
	}
	upstreamKey := base64.StdEncoding.EncodeToString(freshRaw[:])

	var upReq strings.Builder
	fmt.Fprintf(&upReq, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n",
		req.RequestURI, req.Host, upstreamKey)
	if clientSubproto != "" {
		fmt.Fprintf(&upReq, "Sec-WebSocket-Protocol: %s\r\n", clientSubproto)
	}
	upReq.WriteString("\r\n")
	if _, err := io.WriteString(upstreamConn, upReq.String()); err != nil {
		return nil, nil, fmt.Errorf("bnet proxy: upstream upgrade write: %w", err)
	}

	upLim := &wsLimitedReader{r: upstreamConn, n: wsMaxHeaderBytes}
	upBr := bufio.NewReader(upLim)
	resp, err := http.ReadResponse(upBr, req)
	if err != nil {
		return nil, nil, fmt.Errorf("bnet proxy: upstream upgrade read: %w", err)
	}
	upLim.n = 1<<63 - 1
	if resp.StatusCode != http.StatusSwitchingProtocols {
		return nil, nil, fmt.Errorf("bnet proxy: upstream returned HTTP %d", resp.StatusCode)
	}
	if !wsHasToken(resp.Header.Values("Connection"), "upgrade") || !wsHasToken(resp.Header.Values("Upgrade"), "websocket") {
		return nil, nil, errors.New("bnet proxy: upstream 101 missing Upgrade headers")
	}
	accepts := resp.Header.Values("Sec-WebSocket-Accept")
	if len(accepts) != 1 || strings.TrimSpace(accepts[0]) != wsAcceptKey(upstreamKey) {
		return nil, nil, errors.New("bnet proxy: upstream Sec-WebSocket-Accept mismatch")
	}
	for _, ext := range resp.Header.Values("Sec-WebSocket-Extensions") {
		if strings.TrimSpace(ext) != "" {
			return nil, nil, errors.New("bnet proxy: upstream negotiated forbidden WebSocket extensions")
		}
	}
	upProtos := resp.Header.Values("Sec-WebSocket-Protocol")
	if len(upProtos) > 1 {
		return nil, nil, errors.New("bnet proxy: upstream returned repeated Sec-WebSocket-Protocol")
	}
	upSubproto := ""
	if len(upProtos) == 1 {
		upSubproto = strings.TrimSpace(upProtos[0])
	}
	if upSubproto != "" && !strings.EqualFold(upSubproto, wsSubprotocol) {
		return nil, nil, fmt.Errorf("bnet proxy: upstream returned unexpected subprotocol %q", upSubproto)
	}

	var downResp strings.Builder
	downResp.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n")
	fmt.Fprintf(&downResp, "Sec-WebSocket-Accept: %s\r\n", wsAcceptKey(clientKey))
	if upSubproto != "" && clientSubproto != "" {
		fmt.Fprintf(&downResp, "Sec-WebSocket-Protocol: %s\r\n", clientSubproto)
	}
	downResp.WriteString("\r\n")
	if _, err := io.WriteString(clientConn, downResp.String()); err != nil {
		return nil, nil, fmt.Errorf("bnet proxy: client 101 write: %w", err)
	}

	_ = clientConn.SetDeadline(time.Time{})
	_ = upstreamConn.SetDeadline(time.Time{})
	ok = true
	return clientBr, upBr, nil
}

type wsFrame struct {
	fin     bool
	opcode  byte
	payload []byte
}

func readWSFrame(r *bufio.Reader, wantMasked bool, limit int) (wsFrame, error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return wsFrame{}, err
	}
	f := wsFrame{fin: head[0]&0x80 != 0, opcode: head[0] & 0x0F}
	if head[0]&0x70 != 0 {
		return f, errors.New("bnet proxy: WebSocket reserved bits set")
	}
	masked := head[1]&0x80 != 0
	if masked != wantMasked {
		return f, errors.New("bnet proxy: WebSocket mask bit violated RFC 6455")
	}
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var n [2]byte
		if _, err := io.ReadFull(r, n[:]); err != nil {
			return f, err
		}
		length = uint64(binary.BigEndian.Uint16(n[:]))
	case 127:
		var n [8]byte
		if _, err := io.ReadFull(r, n[:]); err != nil {
			return f, err
		}
		if length = binary.BigEndian.Uint64(n[:]); length>>63 != 0 {
			return f, errors.New("bnet proxy: WebSocket frame length top bit set")
		}
	}
	if f.opcode >= wsOpClose && (length > wsMaxControlSize || !f.fin) {
		return f, errors.New("bnet proxy: control frame fragmented or > 125 bytes")
	}
	if length > uint64(limit) {
		return f, errors.New("bnet proxy: WebSocket frame exceeds size limit")
	}
	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(r, maskKey[:]); err != nil {
			return f, err
		}
	}
	payload, err := wsReadGrowing(r, int(length))
	if err != nil {
		return f, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}
	f.payload = payload
	return f, nil
}

func wsReadGrowing(r io.Reader, n int) ([]byte, error) {
	const stepMax = 64 << 10
	buf := make([]byte, 0, min(n, stepMax))
	for len(buf) < n {
		step := min(n-len(buf), stepMax)
		buf = slices.Grow(buf, step)
		got, err := io.ReadFull(r, buf[len(buf):len(buf)+step])
		buf = buf[:len(buf)+got]
		if err != nil {
			return buf, err
		}
	}
	return buf, nil
}

type wsWriter struct {
	mu     sync.Mutex
	conn   net.Conn
	masked bool
}

func (w *wsWriter) write(opcode byte, payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	frame := make([]byte, 0, 14+len(payload))
	frame = append(frame, 0x80|opcode)
	maskBit := byte(0)
	if w.masked {
		maskBit = 0x80
	}
	switch n := len(payload); {
	case n < 126:
		frame = append(frame, maskBit|byte(n))
	case n <= 0xFFFF:
		frame = binary.BigEndian.AppendUint16(append(frame, maskBit|126), uint16(n))
	default:
		frame = binary.BigEndian.AppendUint64(append(frame, maskBit|127), uint64(n))
	}
	if w.masked {
		var key [4]byte
		if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
			return err
		}
		frame = append(frame, key[:]...)
		start := len(frame)
		frame = append(frame, payload...)
		for i := 0; i < len(payload); i++ {
			frame[start+i] ^= key[i%4]
		}
	} else {
		frame = append(frame, payload...)
	}
	_ = w.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	_, err := w.conn.Write(frame)
	return err
}

func wsValidCloseCode(code int) bool {
	switch {
	case code >= 3000 && code < 5000:
		return true
	case code >= 1000 && code <= 1011:
		return code != 1004 && code != 1005 && code != 1006
	}
	return false
}

func wsValidClosePayload(payload []byte) bool {
	if len(payload) == 0 {
		return true
	}
	if len(payload) == 1 {
		return false
	}
	code := int(binary.BigEndian.Uint16(payload[:2]))
	return wsValidCloseCode(code) && utf8.Valid(payload[2:])
}

func readWSMessage(r *bufio.Reader, wantMasked bool, maxMsg int, onControl func(opcode byte, payload []byte) error) (opcode byte, msg []byte, err error) {
	var inMsg bool
	var msgOp byte
	fragments := 0
	controls := 0
	for {
		limit := wsMaxControlSize
		if maxMsg-len(msg) > limit {
			limit = maxMsg - len(msg)
		}
		f, err := readWSFrame(r, wantMasked, limit)
		if err != nil {
			return 0, nil, err
		}
		if f.opcode < wsOpClose && len(msg)+len(f.payload) > maxMsg {
			return 0, nil, errors.New("bnet proxy: WebSocket message exceeds limit")
		}
		switch f.opcode {
		case wsOpPing, wsOpPong:
			controls++
			if controls > wsMaxControlBurst {
				return 0, nil, errors.New("bnet proxy: too many consecutive WebSocket control frames")
			}
			if onControl != nil {
				if err := onControl(f.opcode, f.payload); err != nil {
					return 0, nil, err
				}
			}
			continue
		case wsOpClose:
			if !wsValidClosePayload(f.payload) {
				return 0, nil, errors.New("bnet proxy: malformed WebSocket close frame")
			}
			if onControl != nil {
				if err := onControl(f.opcode, f.payload); err != nil {
					return 0, nil, err
				}
			}
			return wsOpClose, f.payload, io.EOF
		case wsOpText, wsOpBinary:
			if inMsg {
				return 0, nil, errors.New("bnet proxy: nested WebSocket message")
			}
			controls = 0
			fragments = 1
			inMsg, msgOp = true, f.opcode
		case wsOpContinuation:
			if !inMsg {
				return 0, nil, errors.New("bnet proxy: unexpected continuation frame")
			}
			controls = 0
			fragments++
			if fragments > wsMaxFragments {
				return 0, nil, errors.New("bnet proxy: WebSocket message exceeds fragment limit")
			}
		default:
			return 0, nil, fmt.Errorf("bnet proxy: unsupported WebSocket opcode %d", f.opcode)
		}
		msg = append(msg, f.payload...)
		if f.fin {
			if msgOp == wsOpText && !utf8.Valid(msg) {
				return 0, nil, errors.New("bnet proxy: invalid UTF-8 text frame")
			}
			return msgOp, msg, nil
		}
	}
}

type bnetFilter struct {
	mu                   sync.Mutex
	pending              map[uint32]pendingRPC
	pendingOrder         []uint32
	exportedAuthClientID uint32
	hasAuthClient        bool
	referrals            referralRegistrar
	log                  logx.Logger
	warnLimit            logx.Limiter
}

func newBNetFilter(referrals referralRegistrar, log logx.Logger) *bnetFilter {
	return &bnetFilter{
		pending:   make(map[uint32]pendingRPC),
		referrals: referrals,
		log:       log,
	}
}

func (f *bnetFilter) warnDropped(key, format string, args ...any) {
	if f.log == nil {
		return
	}
	if n := f.warnLimit.Hit(key); n > 0 {
		f.log.Warnf("[bnet-filter] "+format+" (x%d)", append(args, n)...)
	}
}

func bnetExpectsResponse(serviceHash, methodID uint32) bool {
	switch serviceHash {
	case protocol.ConnectionService:
		return methodID == protocol.Connect || methodID == protocol.KeepAlive || methodID == protocol.Echo
	case protocol.AuthenticationServer, protocol.AccountService, protocol.GameUtilities:
		return true
	default:
		return false
	}
}

func (f *bnetFilter) recordPendingLocked(token, serviceHash, methodID uint32, now time.Time) {
	// Prune expired entries so dropped/unanswered requests can never permanently saturate the table.
	if len(f.pending) >= wsMaxPendingRequests {
		kept := f.pendingOrder[:0]
		for _, tok := range f.pendingOrder {
			if entry, ok := f.pending[tok]; ok && now.Sub(entry.createdAt) < wsPendingTTL {
				kept = append(kept, tok)
			} else {
				delete(f.pending, tok)
			}
		}
		f.pendingOrder = kept
	}
	if _, exists := f.pending[token]; !exists {
		for len(f.pending) >= wsMaxPendingRequests && len(f.pendingOrder) > 0 {
			oldest := f.pendingOrder[0]
			f.pendingOrder = f.pendingOrder[1:]
			delete(f.pending, oldest)
		}
		f.pendingOrder = append(f.pendingOrder, token)
	}
	f.pending[token] = pendingRPC{serviceHash: serviceHash, methodID: methodID, createdAt: now}
}

// filterClientFrame enforces bindless RPC + C->S service allowlist, tracks pending requests, and scrubs LogonRequest.
func (f *bnetFilter) filterClientFrame(payload []byte) ([]byte, bool) {
	h, errBody, err := protocol.DecodeFrame(payload)
	if err != nil {
		return nil, false
	}
	// Fail closed on responses and bound-RPC calls (ServiceID != 0 or missing ServiceHash), preventing any bypass of
	// LogonRequest scrubbing via a server-induced bound-RPC downgrade.
	if h.ServiceID != 0 || h.ServiceHash == 0 {
		f.warnDropped("c2s_bound_rpc", "blocked C->S non-bindless frame serviceID=%d hash=0x%08x", h.ServiceID, h.ServiceHash)
		return nil, false
	}
	switch h.ServiceHash {
	case protocol.ConnectionService, protocol.AuthenticationServer, protocol.AccountService, protocol.GameUtilities:
	default:
		f.warnDropped(fmt.Sprintf("c2s_svc_%08x", h.ServiceHash), "blocked disallowed C->S BNet service 0x%08x.method%d", h.ServiceHash, h.MethodID)
		return nil, false
	}

	out := payload
	var (
		hasConnect bool
		newAuthID  uint32
		newHasAuth bool
	)
	if h.ServiceHash == protocol.ConnectionService && h.MethodID == protocol.Connect {
		req, decErr := protocol.DecodeConnectRequest(errBody)
		if decErr != nil {
			f.warnDropped("c2s_bad_connect", "dropped malformed C->S ConnectRequest")
			return nil, false
		}
		hasConnect = true
		for _, exp := range req.Exported {
			if exp.Hash == protocol.AuthenticationClient {
				newAuthID = exp.ID
				newHasAuth = true
				break
			}
		}
	} else if h.ServiceHash == protocol.AuthenticationServer && h.MethodID == protocol.Logon {
		clean, sErr := protocol.SanitizeLogonRequest(errBody)
		if sErr != nil {
			f.warnDropped("c2s_bad_logon", "dropped malformed C->S LogonRequest")
			return nil, false
		}
		out = protocol.RequestFrame(h.ServiceHash, h.MethodID, h.Token, clean)
	}

	now := time.Now()
	f.mu.Lock()
	if hasConnect {
		f.exportedAuthClientID = newAuthID
		f.hasAuthClient = newHasAuth
	}
	if bnetExpectsResponse(h.ServiceHash, h.MethodID) {
		f.recordPendingLocked(h.Token, h.ServiceHash, h.MethodID, now)
	}
	f.mu.Unlock()
	return out, true
}

// filterServerFrame enforces the strict S->C BNet RPC allowlist and rewrites validated ReferralInfo to the local lobby proxy.
func (f *bnetFilter) filterServerFrame(payload []byte) ([]byte, bool) {
	h, status, body, err := protocol.DecodeHeaderStatus(payload)
	if err != nil {
		f.warnDropped("s2c_decode", "dropped malformed S->C BNet frame (%d bytes)", len(payload))
		return nil, false
	}
	if h.ServiceID == protocol.ResponseServiceID {
		f.mu.Lock()
		req, ok := f.pending[h.Token]
		if ok {
			delete(f.pending, h.Token)
		}
		f.mu.Unlock()
		if !ok {
			f.warnDropped("unsolicited_resp", "dropped unsolicited S->C response token=%d", h.Token)
			return nil, false
		}
		if status != 0 {
			if len(body) != 0 {
				f.warnDropped("status_body", "dropped non-empty S->C error response status=%d", status)
				return nil, false
			}
			return protocol.ResponseFrameStatus(h.Token, status, nil), true
		}
		switch req.serviceHash {
		case protocol.ConnectionService:
			switch req.methodID {
			case protocol.Connect:
				clean, sErr := protocol.SanitizeConnectResponse(body)
				if sErr != nil {
					f.warnDropped("bad_connect_resp", "dropped malformed ConnectResponse: %v", sErr)
					return nil, false
				}
				return protocol.ResponseFrame(h.Token, clean), true
			default:
				if len(body) != 0 {
					f.warnDropped("nonempty_conn", "dropped non-empty ConnectionService.method%d response", req.methodID)
					return nil, false
				}
				return protocol.ResponseFrame(h.Token, nil), true
			}
		case protocol.AuthenticationServer, protocol.AccountService:
			if len(body) != 0 {
				f.warnDropped("nonempty_auth_acct", "dropped non-empty %s.method%d response (%d bytes)", protocol.ServiceName(req.serviceHash), req.methodID, len(body))
				return nil, false
			}
			return protocol.ResponseFrame(h.Token, nil), true
		case protocol.GameUtilities:
			if req.methodID != protocol.ProcessTask {
				if len(body) != 0 {
					f.warnDropped("nonempty_gu", "dropped non-empty GameUtilities.method%d response", req.methodID)
					return nil, false
				}
				return protocol.ResponseFrame(h.Token, nil), true
			}
			keys, cid, hostv4, rErr := protocol.ReadStrictReferral(body)
			if rErr != nil {
				f.warnDropped("bad_referral", "dropped invalid ProcessTaskResponse ReferralInfo: %v", rErr)
				return nil, false
			}
			if f.referrals == nil {
				f.warnDropped("no_lobby_proxy", "dropped ReferralInfo: no local lobby proxy configured")
				return nil, false
			}
			if err := f.referrals.Register(cid, keys, hostv4); err != nil {
				f.warnDropped("refused_referral", "dropped ReferralInfo to %q: %v", hostv4, err)
				return nil, false
			}
			rewritten := protocol.Referral(keys, cid, f.referrals.Addr())
			return protocol.ResponseFrame(h.Token, rewritten), true
		default:
			f.warnDropped("unknown_resp_svc", "dropped S->C response for unhandled service %s.method%d", protocol.ServiceName(req.serviceHash), req.methodID)
			return nil, false
		}
	}

	// Server -> Client Notification (strict positive allowlist).
	if h.ServiceHash == protocol.ConnectionService && h.ServiceID == 0 && h.MethodID == protocol.ForceDisconnect {
		clean, sErr := protocol.SanitizeDisconnectNotification(body)
		if sErr != nil {
			f.warnDropped("bad_disconnect", "dropped malformed ForceDisconnect: %v", sErr)
			return nil, false
		}
		return protocol.NotificationFrame(0, protocol.ConnectionService, protocol.ForceDisconnect, h.Token, clean), true
	}

	f.mu.Lock()
	authID, hasAuth := f.exportedAuthClientID, f.hasAuthClient
	f.mu.Unlock()
	if !hasAuth {
		authID = 0
	}
	if h.ServiceHash == protocol.AuthenticationClient && h.ServiceID == authID {
		switch h.MethodID {
		case protocol.OnLogonComplete:
			clean, sErr := protocol.SanitizeLogonResult(body)
			if sErr != nil {
				f.warnDropped("bad_logon_result", "dropped invalid OnLogonComplete: %v", sErr)
				return nil, false
			}
			return protocol.NotificationFrame(authID, protocol.AuthenticationClient, protocol.OnLogonComplete, h.Token, clean), true
		case protocol.OnLogonQueueUpdate:
			clean, sErr := protocol.SanitizeLogonQueueUpdate(body)
			if sErr != nil {
				f.warnDropped("bad_queue_update", "dropped invalid OnLogonQueueUpdate: %v", sErr)
				return nil, false
			}
			return protocol.NotificationFrame(authID, protocol.AuthenticationClient, protocol.OnLogonQueueUpdate, h.Token, clean), true
		case protocol.OnLogonQueueEnd:
			if len(body) != 0 {
				f.warnDropped("bad_queue_end", "dropped non-empty OnLogonQueueEnd")
				return nil, false
			}
			return protocol.NotificationFrame(authID, protocol.AuthenticationClient, protocol.OnLogonQueueEnd, h.Token, nil), true
		}
	}

	f.warnDropped(fmt.Sprintf("notif_%08x_%d", h.ServiceHash, h.MethodID),
		"blocked disallowed S->C BNet notification %s.method%d (serviceID=%d, %d bytes)",
		protocol.ServiceName(h.ServiceHash), h.MethodID, h.ServiceID, len(body))
	return nil, false
}

// proxyBNetConn terminates and filters one relayed BNet RPC WebSocket stream between the game client and upstream.
func proxyBNetConn(ctx context.Context, clientConn, upstreamConn net.Conn, referrals referralRegistrar, log logx.Logger) {
	stop := context.AfterFunc(ctx, func() {
		clientConn.Close()
		upstreamConn.Close()
	})
	defer stop()

	clientBr, upBr, err := wsUpgradeProxy(clientConn, upstreamConn)
	if err != nil {
		if ctx.Err() == nil {
			log.Warnf("[join] BNet upgrade failed: %v", err)
		}
		return
	}

	clientW := &wsWriter{conn: clientConn, masked: false}
	upW := &wsWriter{conn: upstreamConn, masked: true}
	filter := newBNetFilter(referrals, log)

	done := make(chan struct{}, 2)
	go func() {
		defer func() {
			upstreamConn.Close()
			clientConn.Close()
			done <- struct{}{}
		}()
		tasks.Contain(log, "BNet proxy C->S", func() {
			for {
				op, payload, err := readWSMessage(clientBr, true, wsMaxClientMessage, func(ctrl byte, p []byte) error {
					return upW.write(ctrl, p)
				})
				if err != nil {
					return
				}
				if op != wsOpBinary {
					continue
				}
				out, ok := filter.filterClientFrame(payload)
				if !ok {
					continue
				}
				if err := upW.write(wsOpBinary, out); err != nil {
					return
				}
			}
		})
	}()
	go func() {
		defer func() {
			clientConn.Close()
			upstreamConn.Close()
			done <- struct{}{}
		}()
		tasks.Contain(log, "BNet proxy S->C", func() {
			for {
				op, payload, err := readWSMessage(upBr, false, wsMaxServerMessage, func(ctrl byte, p []byte) error {
					return clientW.write(ctrl, p)
				})
				if err != nil {
					return
				}
				if op != wsOpBinary {
					filter.warnDropped("s2c_text", "blocked S->C WebSocket text frame (%d bytes)", len(payload))
					continue
				}
				out, ok := filter.filterServerFrame(payload)
				if !ok {
					continue
				}
				if err := clientW.write(wsOpBinary, out); err != nil {
					return
				}
			}
		})
	}()
	<-done
	<-done
}
