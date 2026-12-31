// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/jamframe"
	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/logx"
	"openwatch/internal/signon"
)

func proxyTestBlobKey() []byte {
	k := make([]byte, jamhandshake.StateBlobKeySize)
	for i := range k {
		k[i] = byte(0x5A ^ i)
	}
	return k
}

func proxyTestReferralKeys() [4][64]byte {
	var k [4][64]byte
	for i := range k {
		for j := range k[i] {
			k[i][j] = byte(i*64 + j + 11)
		}
	}
	return k
}

func encode38300(words ...uint32) []byte {
	out := make([]byte, 4+4*len(words))
	binary.LittleEndian.PutUint32(out[:4], uint32(len(words)))
	for i, w := range words {
		binary.LittleEndian.PutUint32(out[4+4*i:8+4*i], w)
	}
	return out
}

func encode20600(host1, host2 string, port uint16) []byte {
	body := make([]byte, 240)
	binary.LittleEndian.PutUint16(body[45:47], port)
	copy(body[47:111], host1)
	copy(body[111:175], host2)
	return body
}

func encode51804(urls ...string) []byte {
	if len(urls) == 0 {
		return make([]byte, 4)
	}
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, uint32(1))         // 1 region
	_ = binary.Write(&b, binary.LittleEndian, int32(1))          // regionID
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(urls))) // rootCount
	for i, u := range urls {
		_ = binary.Write(&b, binary.LittleEndian, int32(i+1))
		b.WriteString(u)
		b.WriteByte(0)
	}
	return b.Bytes()
}

func encode51500(player, token, serverURL string) []byte {
	var b bytes.Buffer
	b.Write(make([]byte, 24))
	b.WriteString(player)
	b.WriteByte(0)
	b.WriteString(token)
	b.WriteByte(0)
	b.WriteString(serverURL)
	b.WriteByte(0)
	return b.Bytes()
}

func encode51501(channel, serverURL, token, channelURI string) []byte {
	var b bytes.Buffer
	b.Write(make([]byte, 8))
	b.WriteString(channel)
	b.WriteByte(0)
	b.WriteString(serverURL)
	b.WriteByte(0)
	b.WriteString(token)
	b.WriteByte(0)
	b.WriteString(channelURI)
	b.WriteByte(0)
	return b.Bytes()
}

func encode27114(protoURL string) []byte {
	var pb bytes.Buffer
	// field 1: fixed32, field 2: fixed32, field 3: 32-byte hash, field 4: proto_url
	pb.WriteByte((1 << 3) | 5)
	pb.Write([]byte{1, 2, 3, 4})
	pb.WriteByte((2 << 3) | 5)
	pb.Write([]byte{5, 6, 7, 8})
	pb.WriteByte((3 << 3) | 2)
	pb.WriteByte(32)
	pb.Write(make([]byte, 32))
	if protoURL != "" {
		pb.WriteByte((4 << 3) | 2)
		var lbuf [10]byte
		n := binary.PutUvarint(lbuf[:], uint64(len(protoURL)))
		pb.Write(lbuf[:n])
		pb.WriteString(protoURL)
	}
	out := make([]byte, 16+pb.Len())
	binary.LittleEndian.PutUint32(out[12:16], uint32(pb.Len()))
	copy(out[16:], pb.Bytes())
	return out
}

func encode36600(key uint32, val string) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, uint32(1))
	_ = binary.Write(&b, binary.LittleEndian, key)
	b.WriteString(val)
	b.WriteByte(0)
	return b.Bytes()
}

func makeAnnounce(groups []uint32) []byte {
	out := make([]byte, 6+4*len(groups))
	out[0], out[1] = jamframe.ControlWire, jamframe.Announce
	binary.LittleEndian.PutUint32(out[2:6], uint32(len(groups)))
	for i, g := range groups {
		binary.LittleEndian.PutUint32(out[6+4*i:10+4*i], g)
	}
	return out
}

func TestLobbyProxyBlocks20820RCEAndEnforcesStrictAllowlistEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	blobKey := proxyTestBlobKey()
	keys := proxyTestReferralKeys()
	const cid = uint64(0xCAFEBABE12345678)
	const wantUpSeq = uint32(0x13572468)

	// Start a mock upstream lobby server that sends hostile RCE/privacy/blackout frames followed by a valid frame.
	upLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upLn.Close()
	upAddr := upLn.Addr().String()

	const unknownCRC uint32 = 0x11D82194
	groups := []uint32{
		jamgroups.InConnect,     // wire 1
		jamgroups.Lobby,         // wire 2
		jamgroups.Data,          // wire 3
		jamgroups.Handoff,       // wire 4
		jamgroups.Replays,       // wire 5
		jamgroups.Voice,         // wire 6
		jamgroups.Friends,       // wire 7
		jamgroups.Ping,          // wire 8
		jamgroups.Config,        // wire 9
		jamgroups.Store,         // wire 10
		jamgroups.Clubs,         // wire 11 (unused S->C)
		unknownCRC,              // wire 12 (UNKNOWN)
		jamgroups.ClientReports, // wire 13 (C->S telemetry)
		jamgroups.PingResults,   // wire 14 (C->S telemetry)
	}

	c2sReceived := make(chan [][]byte, 1)
	upErr := make(chan error, 1)
	go func() {
		conn, err := upLn.Accept()
		if err != nil {
			upErr <- err
			return
		}
		defer conn.Close()
		h := jamhandshake.New()
		h.BlobKey = blobKey
		ch, err := h.ServerWithSeq(conn, func(got uint64) (jamhandshake.Keys, error) {
			return keys, nil
		}, func(uint64, jamhandshake.Keys) (uint32, error) {
			return wantUpSeq, nil
		})
		if err != nil {
			upErr <- err
			return
		}
		r := jamframe.NewReader(ch.Rx)
		var gotC2S [][]byte
		buf := make([]byte, 4096)
		// Wait for Announce + C->S test frames, then send hostile + valid S->C barrage.
		announced := false
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		for !announced {
			n, rErr := conn.Read(buf)
			if rErr != nil {
				upErr <- rErr
				return
			}
			for _, f := range r.Feed(buf[:n]) {
				gotC2S = append(gotC2S, f)
				if len(f) >= 2 && f[0] == jamframe.ControlWire && f[1] == jamframe.Announce {
					announced = true
				}
			}
		}

		send := func(payload []byte) error {
			enc, err := jamframe.Encode(ch.Tx, payload)
			if err != nil {
				return err
			}
			_, err = conn.Write(enc)
			return err
		}

		// 1. Valid Connected control frame
		if err := send(jamframe.Connected); err != nil {
			upErr <- err
			return
		}
		// 2. Hostile frames that MUST ALL BE DROPPED:
		hostile := [][]byte{
			append([]byte{2, 20}, []byte("WMP\x00\x00\x00\x00\x00OVERFLOW_PAYLOAD")...), // JAM 20820 Warden RCE!
			{2, 19}, // JAM 20819 blackout!
			append([]byte{3, 1}, []byte("evil_console_cmd\x00")...),                                       // JAM 38301 runCommand!
			append([]byte{3, 0}, encode38300(4)...),                                                       // JAM 38300 unconsented!
			append([]byte{3, 0}, encode38300()...),                                                        // JAM 38300 empty unconsented!
			{11, 0, 1, 2, 3},                                                                              // Clubs (unused group)
			{12, 0, 0xDE, 0xAD},                                                                           // UNKNOWN group 0x11D82194
			{7, 4, 0, 0, 0, 0},                                                                            // Friends 27104 news blob
			append([]byte{4, 0}, encode20600("10.0.0.99", "10.0.0.99", 26503)...),                         // 20600 unauthorized IP
			append([]byte{4, 0}, encode20600("127.0.0.1", "203.0.113.10", 26503)...),                      // 20600 mismatched hosts
			append([]byte{5, 4}, encode51804("http://evil.example:8080/replays")...),                      // 51804 rogue replay URL
			append([]byte{6, 0}, encode51500("p", "tok", "http://evil.example:13729/api2")...),            // 51500 rogue voice URL
			append([]byte{6, 1}, encode51501("ch", "http://203.0.113.20:13729/api2", "t", "http://x")...), // 51501 non-SIP URI
			append([]byte{7, 14}, encode27114("http://evil.example/presence/enUS")...),                    // 27114 rogue ContentHandle
			append([]byte{8, 0}, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0),                                      // 35500 non-empty ping list
			append([]byte{9, 0}, encode36600(0x12345678, "bad")...),                                       // 36600 unknown config key
			append([]byte{2, 7}, append(make([]byte, 16), 1)...),                                          // 20807 compressed blob flag=1
			append([]byte{10, 0}, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0),                            // 26400 non-empty store
			{0, 0x7F}, // disallowed wire-0 control
		}
		for _, f := range hostile {
			if err := send(f); err != nil {
				upErr <- err
				return
			}
		}

		// 3. Legitimate frames that MUST ALL PASS INTACT (proving zero PANAMA stream desync!):
		valid := [][]byte{
			append([]byte{4, 0}, encode20600("127.0.0.1", "127.0.0.1", 26503)...),
			append([]byte{5, 4}, encode51804()...),
			append([]byte{5, 4}, encode51804("http://203.0.113.20:13728/replays/")...),
			append([]byte{6, 0}, encode51500("p", "tok", "http://203.0.113.20:13729/api2")...),
			append([]byte{6, 1}, encode51501("ch", "http://203.0.113.20:13729/api2", "tok", "sip:chan@voice.openwatch.invalid")...),
			append([]byte{7, 14}, encode27114("http://203.0.113.20:13728/replays/presence/enUS")...),
			append([]byte{8, 0}, make([]byte, 12)...),
			append([]byte{9, 0}, encode36600(configKeySubtitles, "true")...),
			append([]byte{2, 7}, make([]byte, 17)...),
			append([]byte{10, 0}, make([]byte, 15)...),
			{1, 0, 0x42, 0x43}, // InConnect/20500 sentinel
		}
		for _, f := range valid {
			if err := send(f); err != nil {
				upErr <- err
				return
			}
		}

		// Read remaining C->S frames until client closes (to verify unconsented 38201/38202/38203/38200/35600 were dropped).
		for {
			n, rErr := conn.Read(buf)
			if n > 0 {
				gotC2S = append(gotC2S, r.Feed(buf[:n])...)
			}
			if rErr != nil {
				break
			}
		}
		c2sReceived <- gotC2S
		upErr <- nil
	}()

	var logBuf bytes.Buffer
	pol := lobbyProxyPolicy{
		UpstreamLobby:        upAddr,
		AllowedGameEndpoints: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:26503")},
		ReplayRoot:           "http://203.0.113.20:13728/replays/",
		Voice: lobbyVoicePolicy{
			Enabled:     true,
			Builtin:     true,
			BuiltinAddr: netip.MustParseAddr("203.0.113.20"),
			HTTPPort:    13729,
		},
		IntegrityConsented: false,
		BlobKey:            blobKey,
	}
	lp, err := startLobbyProxy(ctx, nil, pol, logx.New(&logBuf))
	if err != nil {
		t.Fatal(err)
	}
	defer lp.Close()

	// Reject mismatched hostv4 referral!
	if err := lp.Register(cid, keys, "203.0.113.99:13724"); err == nil {
		t.Fatal("expected mismatched referral hostv4 to be rejected")
	}
	if err := lp.Register(cid, keys, upAddr); err != nil {
		t.Fatalf("Register valid referral: %v", err)
	}

	// Dial local proxy as Overwatch.exe
	cConn, err := net.DialTimeout("tcp4", lp.Addr(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cliH := jamhandshake.New()
	cliH.BlobKey = blobKey
	cliCh, err := cliH.Client(cConn, cid, keys)
	if err != nil {
		cConn.Close()
		t.Fatalf("client handshake with local proxy: %v", err)
	}
	if cliCh.Seq != wantUpSeq {
		cConn.Close()
		t.Fatalf("proxy did not preserve upstream seq: got %#x, want %#x", cliCh.Seq, wantUpSeq)
	}

	sendC2S := func(payload []byte) {
		t.Helper()
		enc, err := jamframe.Encode(cliCh.Tx, payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cConn.Write(enc); err != nil {
			t.Fatal(err)
		}
	}
	sendC2S(makeAnnounce(groups))
	// Send unconsented client telemetry that MUST be dropped before reaching upstream, plus a legitimate Ping!
	sendC2S([]byte{13, 0, 1}) // 38200 runCommand
	sendC2S([]byte{13, 1, 2}) // 38201 integrityBlob
	sendC2S([]byte{13, 2, 3}) // 38202 integrityCheck
	sendC2S([]byte{13, 3, 4}) // 38203 answer20819
	sendC2S([]byte{14, 0, 5}) // 35600 pingResults
	sendC2S([]byte{0, jamframe.Ping})

	// Read all S->C frames until sentinel {1, 0, 0x42, 0x43} arrives.
	cliReader := jamframe.NewReader(cliCh.Rx)
	var gotS2C [][]byte
	_ = cConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 4096)
	for {
		n, rErr := cConn.Read(buf)
		if rErr != nil {
			cConn.Close()
			t.Fatalf("reading S->C frames: %v (got %d frames)", rErr, len(gotS2C))
		}
		gotS2C = append(gotS2C, cliReader.Feed(buf[:n])...)
		if len(gotS2C) > 0 && bytes.Equal(gotS2C[len(gotS2C)-1], []byte{1, 0, 0x42, 0x43}) {
			break
		}
	}
	cConn.Close()

	if err := <-upErr; err != nil {
		t.Fatalf("upstream error: %v", err)
	}

	// Verify EXACTLY the 1 Connected + 11 valid frames arrived (zero hostile frames leaked!).
	if len(gotS2C) != 12 {
		t.Fatalf("expected exactly 12 allowed S->C frames (1 Connected + 11 valid), got %d", len(gotS2C))
	}
	for i, f := range gotS2C {
		if len(f) >= 2 && f[0] == 2 && (f[1] == 19 || f[1] == 20) {
			t.Fatalf("CRITICAL: hostile Lobby/%d leaked at frame %d!", 20800+int(f[1]), i)
		}
		if len(f) >= 2 && f[0] == 3 {
			t.Fatalf("CRITICAL: Data/%d leaked without consent at frame %d!", 38300+int(f[1]), i)
		}
		if len(f) >= 2 && (f[0] == 11 || f[0] == 12) {
			t.Fatalf("CRITICAL: disallowed group wire=%d leaked at frame %d!", f[0], i)
		}
	}

	// Verify C->S privacy filtering: upstream received ONLY Announce + Ping (zero unconsented 38200..38203 or 35600).
	gotC2S := <-c2sReceived
	if len(gotC2S) != 2 {
		t.Fatalf("expected exactly 2 C->S frames (Announce + Ping), got %d: %x", len(gotC2S), gotC2S)
	}
}

func TestLobbyProxy38300ConsentAndHashOnlyWindowEnforcement(t *testing.T) {
	lp := &lobbyProxy{
		policy: lobbyProxyPolicy{
			IntegrityConsented: true,
			IntegrityScope: signon.IntegrityScope{
				MemoryChecks: true,
				FileCompare:  true,
				WindowHashes: true,
				Handles:      false, // NOT consented!
			},
		},
	}
	if !lp.validate38300(encode38300()) {
		t.Error("empty 38300 should be allowed when MemoryChecks consented")
	}
	if !lp.validate38300(encode38300(4)) {
		t.Error("38300 [4] should be allowed when MemoryChecks consented")
	}
	if lp.validate38300(encode38300(1, 1)) {
		t.Error("38300 [1,1] handle scan must be blocked when Handles not in consented scope")
	}
	if !lp.validate38300(encode38300(2, 'o', 'w')) {
		t.Error("38300 [2, 'o', 'w'] should be allowed when FileCompare consented")
	}
	// Command 3 with flag=0 (plaintext desktop window title exfiltration) MUST BE BLOCKED!
	if lp.validate38300(encode38300(3, 1, 0, 0x1234, 8, 0x5678, 8, 1)) {
		t.Fatal("CRITICAL: 38300 [3] with flag=0 (plaintext window title theft) was NOT blocked!")
	}
	// Command 3 with flag=1 (hash-only) MUST BE ALLOWED!
	if !lp.validate38300(encode38300(3, 1, 1, 0x1234, 8, 0x5678, 8, 1)) {
		t.Error("38300 [3] with flag=1 (hash-only) should be allowed when WindowHashes consented")
	}
	// Unknown subcommand 5 MUST BE BLOCKED!
	if lp.validate38300(encode38300(5)) {
		t.Error("unknown 38300 subcommand 5 must be blocked")
	}
}

type fakeRegistrar struct {
	localAddr string
	gotCID    uint64
	gotHost   string
	err       error
}

func (f *fakeRegistrar) Addr() string { return f.localAddr }
func (f *fakeRegistrar) Register(cid uint64, keys [4][64]byte, hostv4 string) error {
	f.gotCID, f.gotHost = cid, hostv4
	return f.err
}

func TestBNetProxyFiltersNotificationsScrubsLogonAndRewritesReferral(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clientEnd, proxyClientEnd := net.Pipe()
	proxyUpEnd, upEnd := net.Pipe()
	defer clientEnd.Close()
	defer upEnd.Close()

	reg := &fakeRegistrar{localAddr: "127.0.0.1:45678"}
	var logBuf bytes.Buffer
	proxyDone := make(chan struct{})
	go func() {
		defer close(proxyDone)
		proxyBNetConn(ctx, proxyClientEnd, proxyUpEnd, reg, logx.New(&logBuf))
	}()

	keys := proxyTestReferralKeys()
	const cid = uint64(0x9988776655443322)

	// Upstream mock BNet WebSocket server
	upLogonPayload := make(chan []byte, 1)
	upErr := make(chan error, 1)
	go func() {
		br := bufio.NewReader(upEnd)
		req, err := http.ReadRequest(br)
		if err != nil {
			upErr <- err
			return
		}
		upKey := strings.TrimSpace(req.Header.Get("Sec-WebSocket-Key"))
		resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
			"Sec-WebSocket-Accept: " + wsAcceptKey(upKey) + "\r\n" +
			"Sec-WebSocket-Protocol: v1.rpc.battle.net\r\n" +
			"X-Evil-Header: dropme\r\n\r\n"
		if _, err := io.WriteString(upEnd, resp); err != nil {
			upErr <- err
			return
		}
		upW := &wsWriter{conn: upEnd, masked: false}

		// 1. Read ConnectRequest, answer with ConnectResponse containing forbidden field 5 (content_handle_array).
		_, connFrame, err := readWSMessage(br, true, wsMaxClientMessage, nil)
		if err != nil {
			upErr <- err
			return
		}
		h, _, err := protocol.DecodeFrame(connFrame)
		if err != nil {
			upErr <- err
			return
		}
		cr := (&protocol.ConnectResponse{ServerEpoch: 1, ServerTime: 1000, UseBindlessRPC: true}).Marshal()
		// Append forbidden field 5 (content_handle_array) length-delimited bytes!
		cr = append(cr, (5<<3)|2, 4, 'e', 'v', 'i', 'l')
		if err := upW.write(wsOpBinary, protocol.ResponseFrame(h.Token, cr)); err != nil {
			upErr <- err
			return
		}

		// 2. Read LogonRequest (must have email/cached_web_credentials/device_id/phone scrubbed!).
		_, logonFrame, err := readWSMessage(br, true, wsMaxClientMessage, nil)
		if err != nil {
			upErr <- err
			return
		}
		lh, lbody, err := protocol.DecodeFrame(logonFrame)
		if err != nil {
			upErr <- err
			return
		}
		upLogonPayload <- lbody
		if err := upW.write(wsOpBinary, protocol.ResponseFrame(lh.Token, nil)); err != nil {
			upErr <- err
			return
		}
		// Send hostile notifications that MUST BE DROPPED:
		// a) ChallengeNotify (0xBBDA171F)
		_ = upW.write(wsOpBinary, protocol.NotificationFrame(2, protocol.ChallengeNotify, 1, 100, []byte{0x08, 0x01}))
		// b) AuthenticationClient.OnModuleLoad (method 1!)
		_ = upW.write(wsOpBinary, protocol.NotificationFrame(7, protocol.AuthenticationClient, 1, 101, []byte{0x08, 0x01}))
		// c) AccountNotify (0x54DFDA17)
		_ = upW.write(wsOpBinary, protocol.NotificationFrame(3, protocol.AccountNotify, 1, 102, []byte{0x08, 0x01}))
		// d) Valid OnLogonComplete (method 5)
		lr := (&protocol.LogonResult{
			AccountID:     protocol.EntityID{High: 1, Low: 2},
			GameAccountID: protocol.EntityID{High: 3, Low: 4},
			Email:         "player@localhost",
			Region:        1,
			BattleTag:     "Alpha#1234",
			GeoipCountry:  "US",
			SessionKey:    bytes.Repeat([]byte{0x42}, 64),
		}).Marshal()
		if err := upW.write(wsOpBinary, protocol.NotificationFrame(7, protocol.AuthenticationClient, protocol.OnLogonComplete, 103, lr)); err != nil {
			upErr <- err
			return
		}

		// 3. Read ProcessTask, answer with ReferralInfo pointing to remote 203.0.113.20:13724.
		_, ptFrame, err := readWSMessage(br, true, wsMaxClientMessage, nil)
		if err != nil {
			upErr <- err
			return
		}
		ph, _, err := protocol.DecodeFrame(ptFrame)
		if err != nil {
			upErr <- err
			return
		}
		ref := protocol.Referral(keys, cid, "203.0.113.20:13724")
		if err := upW.write(wsOpBinary, protocol.ResponseFrame(ph.Token, ref)); err != nil {
			upErr <- err
			return
		}
		upErr <- nil
	}()

	// Client side: perform WebSocket upgrade
	clientKey := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	reqText := "GET / HTTP/1.1\r\nHost: 127.0.0.1:1120\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + clientKey + "\r\nSec-WebSocket-Protocol: v1.rpc.battle.net\r\n\r\n"
	if _, err := io.WriteString(clientEnd, reqText); err != nil {
		t.Fatal(err)
	}
	clientBr := bufio.NewReader(clientEnd)
	resp, err := http.ReadResponse(clientBr, &http.Request{Method: http.MethodGet})
	if err != nil || resp.StatusCode != 101 {
		t.Fatalf("client upgrade failed: resp=%v err=%v", resp, err)
	}
	if resp.Header.Get("X-Evil-Header") != "" {
		t.Fatal("upstream extra HTTP header was not stripped")
	}

	cliW := &wsWriter{conn: clientEnd, masked: true}

	// Build ConnectRequest exporting AuthenticationClient with listener ID 7.
	var expSvc []byte
	expSvc = append(expSvc, (1<<3)|5)
	expSvc = binary.LittleEndian.AppendUint32(expSvc, protocol.AuthenticationClient)
	expSvc = append(expSvc, (2<<3)|0, 7)
	var bindReq []byte
	bindReq = append(bindReq, (3<<3)|2, byte(len(expSvc)))
	bindReq = append(bindReq, expSvc...)
	var connReq []byte
	connReq = append(connReq, (2<<3)|2, byte(len(bindReq)))
	connReq = append(connReq, bindReq...)
	if err := cliW.write(wsOpBinary, protocol.RequestFrame(protocol.ConnectionService, protocol.Connect, 1, connReq)); err != nil {
		t.Fatal(err)
	}
	_, connRespFrame, err := readWSMessage(clientBr, false, wsMaxServerMessage, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, connRespBody, err := protocol.DecodeFrame(connRespFrame)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(connRespBody, []byte("evil")) {
		t.Fatal("ConnectResponse content_handle_array was NOT stripped!")
	}

	// Send LogonRequest carrying retail email (4), cached_web_credentials (12), device_id (15), phone (16), plus program (1)="Pro".
	var logonBody []byte
	addStr := func(num uint64, s string) {
		var tag [10]byte
		n := binary.PutUvarint(tag[:], (num<<3)|2)
		logonBody = append(logonBody, tag[:n]...)
		n = binary.PutUvarint(tag[:], uint64(len(s)))
		logonBody = append(logonBody, tag[:n]...)
		logonBody = append(logonBody, s...)
	}
	addStr(1, "Pro")
	addStr(4, "secret@retail.example")
	addStr(12, "SUPER_SECRET_COOKIE")
	addStr(15, "DEVICE-GUID-999")
	addStr(16, "+15551234567")
	if err := cliW.write(wsOpBinary, protocol.RequestFrame(protocol.AuthenticationServer, protocol.Logon, 2, logonBody)); err != nil {
		t.Fatal(err)
	}
	gotLogonBody := <-upLogonPayload
	for _, secret := range []string{"secret@retail.example", "SUPER_SECRET_COOKIE", "DEVICE-GUID-999", "+15551234567"} {
		if bytes.Contains(gotLogonBody, []byte(secret)) {
			t.Fatalf("LogonRequest leaked sensitive field %q to upstream!", secret)
		}
	}
	if !bytes.Contains(gotLogonBody, []byte("Pro")) {
		t.Fatal("LogonRequest stripped non-sensitive program field")
	}

	// Read Logon response + OnLogonComplete (all 3 hostile notifications MUST have been silently dropped!).
	_, _, err = readWSMessage(clientBr, false, wsMaxServerMessage, nil) // Logon empty response
	if err != nil {
		t.Fatal(err)
	}
	_, notifFrame, err := readWSMessage(clientBr, false, wsMaxServerMessage, nil)
	if err != nil {
		t.Fatal(err)
	}
	nh, nbody, err := protocol.DecodeFrame(notifFrame)
	if err != nil {
		t.Fatal(err)
	}
	if nh.ServiceHash != protocol.AuthenticationClient || nh.MethodID != protocol.OnLogonComplete {
		t.Fatalf("expected OnLogonComplete after dropping hostile notifications, got %s.method%d", protocol.ServiceName(nh.ServiceHash), nh.MethodID)
	}
	if code, r, err := protocol.ReadLogonResult(nbody); err != nil || code != 0 || r.BattleTag != "Alpha#1234" {
		t.Fatalf("sanitized OnLogonComplete mismatch: code=%d r=%+v err=%v", code, r, err)
	}

	// Send ProcessTask and verify ReferralInfo hostv4 was rewritten to 127.0.0.1:45678!
	if err := cliW.write(wsOpBinary, protocol.RequestFrame(protocol.GameUtilities, protocol.ProcessTask, 3, nil)); err != nil {
		t.Fatal(err)
	}
	_, ptRespFrame, err := readWSMessage(clientBr, false, wsMaxServerMessage, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, ptRespBody, err := protocol.DecodeFrame(ptRespFrame)
	if err != nil {
		t.Fatal(err)
	}
	gotKeys, gotCID, gotHost, err := protocol.ReadReferral(ptRespBody)
	if err != nil {
		t.Fatalf("ReadReferral on rewritten frame: %v", err)
	}
	if gotHost != "127.0.0.1:45678" || gotCID != cid || gotKeys != keys {
		t.Fatalf("rewritten referral mismatch: host=%q cid=%x", gotHost, gotCID)
	}
	if reg.gotHost != "203.0.113.20:13724" || reg.gotCID != cid {
		t.Fatalf("registrar recorded (%q, %x)", reg.gotHost, reg.gotCID)
	}

	clientEnd.Close()
	upEnd.Close()
	<-proxyDone
	if err := <-upErr; err != nil {
		t.Fatalf("upstream error: %v", err)
	}
}

func makeRawWSFrame(fin bool, op byte, masked bool, payload []byte) []byte {
	var out []byte
	b0 := op & 0x0F
	if fin {
		b0 |= 0x80
	}
	out = append(out, b0)
	var b1 byte
	if masked {
		b1 = 0x80
	}
	switch {
	case len(payload) < 126:
		out = append(out, b1|byte(len(payload)))
	case len(payload) <= 0xFFFF:
		out = append(out, b1|126)
		out = binary.BigEndian.AppendUint16(out, uint16(len(payload)))
	default:
		out = append(out, b1|127)
		out = binary.BigEndian.AppendUint64(out, uint64(len(payload)))
	}
	if masked {
		mask := [4]byte{0x12, 0x34, 0x56, 0x78}
		out = append(out, mask[:]...)
		for i, b := range payload {
			out = append(out, b^mask[i%4])
		}
	} else {
		out = append(out, payload...)
	}
	return out
}

func TestBNetProxyWSFramingAndUpgradeHardening(t *testing.T) {
	// 1. Fragmented binary message with interleaved Ping -> Pong and reassembled payload.
	var stream bytes.Buffer
	stream.Write(makeRawWSFrame(false, wsOpBinary, false, []byte("hel")))
	stream.Write(makeRawWSFrame(true, wsOpPing, false, []byte("hi")))
	stream.Write(makeRawWSFrame(true, wsOpContinuation, false, []byte("lo")))
	var ponged bytes.Buffer
	op, payload, err := readWSMessage(bufio.NewReader(&stream), false, 1024, func(_ byte, b []byte) error {
		ponged.Write(b)
		return nil
	})
	if err != nil || op != wsOpBinary || string(payload) != "hello" || ponged.String() != "hi" {
		t.Fatalf("fragmented+ping: op=%d payload=%q pong=%q err=%v", op, payload, ponged.String(), err)
	}

	// 2. More than wsMaxFragments continuation frames must be rejected.
	var fragFlood bytes.Buffer
	fragFlood.Write(makeRawWSFrame(false, wsOpBinary, false, []byte("a")))
	for range wsMaxFragments {
		fragFlood.Write(makeRawWSFrame(false, wsOpContinuation, false, []byte("a")))
	}
	fragFlood.Write(makeRawWSFrame(true, wsOpContinuation, false, []byte("z")))
	if _, _, err := readWSMessage(bufio.NewReader(&fragFlood), false, 1024, nil); err == nil {
		t.Fatal("expected >wsMaxFragments to be rejected")
	}

	// 3. Control frame flood (>wsMaxControlBurst) must be rejected.
	var ctrlFlood bytes.Buffer
	for range wsMaxControlBurst + 2 {
		ctrlFlood.Write(makeRawWSFrame(true, wsOpPing, false, nil))
	}
	if _, _, err := readWSMessage(bufio.NewReader(&ctrlFlood), false, 1024, func(byte, []byte) error { return nil }); err == nil {
		t.Fatal("expected >wsMaxControlBurst pings to be rejected")
	}

	// 4. Malformed Close payloads (1 byte, reserved code 1005, invalid UTF-8 reason) must be rejected.
	for name, badClose := range map[string][]byte{
		"1-byte":       {0x03},
		"code-1005":    {0x03, 0xED},
		"invalid-utf8": {0x03, 0xE8, 0xFF, 0xFE},
	} {
		if _, _, err := readWSMessage(bufio.NewReader(bytes.NewReader(makeRawWSFrame(true, wsOpClose, false, badClose))), false, 1024, nil); err == nil {
			t.Fatalf("malformed Close payload (%s) was accepted", name)
		}
	}

	// 5. wsUpgradeProxy rejection matrix.
	clientKey := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	runUpgrade := func(reqText string, respFn func(upKey string) string) error {
		cEnd, pcEnd := net.Pipe()
		puEnd, uEnd := net.Pipe()
		defer cEnd.Close()
		defer pcEnd.Close()
		defer puEnd.Close()
		defer uEnd.Close()
		go func() {
			_, _ = io.WriteString(cEnd, reqText)
			_, _ = io.Copy(io.Discard, cEnd)
		}()
		go func() {
			if respFn == nil {
				return
			}
			br := bufio.NewReader(uEnd)
			r, err := http.ReadRequest(br)
			if err != nil {
				return
			}
			_, _ = io.WriteString(uEnd, respFn(strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))))
		}()
		_, _, err := wsUpgradeProxy(pcEnd, puEnd)
		return err
	}
	if err := runUpgrade("POST / HTTP/1.1\r\nHost: 127.0.0.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: "+clientKey+"\r\n\r\n", nil); err == nil {
		t.Fatal("non-GET upgrade was accepted")
	}
	if err := runUpgrade("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: "+clientKey+"\r\nContent-Length: 4\r\n\r\nbody", nil); err == nil {
		t.Fatal("upgrade with body was accepted")
	}
	validReq := "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + clientKey + "\r\nSec-WebSocket-Protocol: v1.rpc.battle.net\r\n\r\n"
	if err := runUpgrade(validReq, func(upKey string) string {
		return "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + wsAcceptKey(upKey) + "\r\nSec-WebSocket-Extensions: \r\nSec-WebSocket-Extensions: permessage-deflate\r\n\r\n"
	}); err == nil {
		t.Fatal("duplicate Sec-WebSocket-Extensions header was accepted")
	}
	if err := runUpgrade(validReq, func(string) string {
		return "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: wrongacceptvalue\r\n\r\n"
	}); err == nil {
		t.Fatal("bad Sec-WebSocket-Accept was accepted")
	}
	if err := runUpgrade(validReq, func(upKey string) string {
		return "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + wsAcceptKey(upKey) + "\r\nSec-WebSocket-Protocol: evil.proto\r\n\r\n"
	}); err == nil {
		t.Fatal("unexpected Sec-WebSocket-Protocol was accepted")
	}
}

func TestBNetProxyRejectsBoundRPCAndAllowsSanitizedQueueAndDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clientEnd, proxyClientEnd := net.Pipe()
	proxyUpEnd, upEnd := net.Pipe()
	defer clientEnd.Close()
	defer upEnd.Close()

	reg := &fakeRegistrar{localAddr: "127.0.0.1:45678"}
	var logBuf bytes.Buffer
	proxyDone := make(chan struct{})
	go func() {
		defer close(proxyDone)
		proxyBNetConn(ctx, proxyClientEnd, proxyUpEnd, reg, logx.New(&logBuf))
	}()

	upErr := make(chan error, 1)
	go func() {
		br := bufio.NewReader(upEnd)
		req, err := http.ReadRequest(br)
		if err != nil {
			upErr <- err
			return
		}
		upKey := strings.TrimSpace(req.Header.Get("Sec-WebSocket-Key"))
		resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
			"Sec-WebSocket-Accept: " + wsAcceptKey(upKey) + "\r\n" +
			"Sec-WebSocket-Protocol: v1.rpc.battle.net\r\n\r\n"
		if _, err := io.WriteString(upEnd, resp); err != nil {
			upErr <- err
			return
		}
		upW := &wsWriter{conn: upEnd, masked: false}
		// Connect
		_, connFrame, err := readWSMessage(br, true, wsMaxClientMessage, nil)
		if err != nil {
			upErr <- err
			return
		}
		h, _, err := protocol.DecodeFrame(connFrame)
		if err != nil {
			upErr <- err
			return
		}
		cr := (&protocol.ConnectResponse{ServerEpoch: 1, ServerTime: 1000, UseBindlessRPC: true}).Marshal()
		if err := upW.write(wsOpBinary, protocol.ResponseFrame(h.Token, cr)); err != nil {
			upErr <- err
			return
		}
		// Send sanitized OnLogonQueueUpdate, OnLogonQueueEnd, and ForceDisconnect notifications.
		_ = upW.write(wsOpBinary, protocol.NotificationFrame(7, protocol.AuthenticationClient, protocol.OnLogonQueueUpdate, 1, protocol.LogonQueueUpdate(2, 100, 5)))
		_ = upW.write(wsOpBinary, protocol.NotificationFrame(7, protocol.AuthenticationClient, protocol.OnLogonQueueEnd, 2, nil))
		_ = upW.write(wsOpBinary, protocol.NotificationFrame(0, protocol.ConnectionService, protocol.ForceDisconnect, 3, protocol.DisconnectNotification(3, "bye")))
		// Wait for sentinel KeepAlive frame; bound-RPC and disallowed-service frames must NEVER reach upstream!
		_, gotFrame, rErr := readWSMessage(br, true, wsMaxClientMessage, nil)
		if rErr != nil {
			upErr <- rErr
			return
		}
		gh, _, dErr := protocol.DecodeFrame(gotFrame)
		if dErr != nil || gh.ServiceHash != protocol.ConnectionService || gh.MethodID != protocol.KeepAlive || gh.Token != 99 {
			upErr <- io.ErrUnexpectedEOF
			return
		}
		upErr <- nil
	}()

	clientKey := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	reqText := "GET / HTTP/1.1\r\nHost: 127.0.0.1:1120\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + clientKey + "\r\nSec-WebSocket-Protocol: v1.rpc.battle.net\r\n\r\n"
	_, _ = io.WriteString(clientEnd, reqText)
	clientBr := bufio.NewReader(clientEnd)
	if resp, err := http.ReadResponse(clientBr, &http.Request{Method: http.MethodGet}); err != nil || resp.StatusCode != 101 {
		t.Fatalf("upgrade: %v %v", resp, err)
	}
	cliW := &wsWriter{conn: clientEnd, masked: true}
	var expSvc []byte
	expSvc = append(expSvc, (1<<3)|5)
	expSvc = binary.LittleEndian.AppendUint32(expSvc, protocol.AuthenticationClient)
	expSvc = append(expSvc, (2<<3)|0, 7)
	var bindReq []byte
	bindReq = append(bindReq, (3<<3)|2, byte(len(expSvc)))
	bindReq = append(bindReq, expSvc...)
	var connReq []byte
	connReq = append(connReq, (2<<3)|2, byte(len(bindReq)))
	connReq = append(connReq, bindReq...)
	_ = cliW.write(wsOpBinary, protocol.RequestFrame(protocol.ConnectionService, protocol.Connect, 1, connReq))
	// Read Connect response + 3 allowed notifications.
	for i := range 4 {
		if _, _, err := readWSMessage(clientBr, false, wsMaxServerMessage, nil); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	// Send a bound-RPC C->S frame (ServiceID=1 != 0) and a disallowed service hash, followed by a legitimate KeepAlive sentinel.
	_ = cliW.write(wsOpBinary, protocol.NotificationFrame(1, protocol.AuthenticationServer, protocol.Logon, 2, nil))
	_ = cliW.write(wsOpBinary, protocol.RequestFrame(0xDEADBEEF, 1, 3, nil))
	_ = cliW.write(wsOpBinary, protocol.RequestFrame(protocol.ConnectionService, protocol.KeepAlive, 99, nil))
	if err := <-upErr; err != nil {
		t.Fatalf("upstream saw bound-RPC or disallowed frame instead of sentinel KeepAlive: %v", err)
	}
	clientEnd.Close()
	upEnd.Close()
	<-proxyDone
}

func TestLobbyProxyValidatorsPrefixedGroupsVoiceURIAndCloseRace(t *testing.T) {
	// 1. Prefixed JAM groups (Permissions 55500, Groups 52300, GameBrowser 40600) require 4 zero prefix bytes + >=6 bytes.
	lp := &lobbyProxy{
		policy: lobbyProxyPolicy{
			ReplayRoot: "https://replays.example.org/archive/",
			Voice: lobbyVoicePolicy{
				Enabled:     true,
				Builtin:     true,
				BuiltinAddr: netip.MustParseAddr("198.51.100.10"),
				HTTPPort:    80,
			},
			IntegrityConsented: true,
			IntegrityScope: signon.IntegrityScope{
				Handles:      true,
				WindowHashes: true,
			},
		},
	}
	state := &jamWireState{
		wireToCRC: map[byte]uint32{
			1: jamgroups.Permissions,
			2: jamgroups.Groups,
			3: jamgroups.GameBrowser,
			4: jamgroups.Lobby,
		},
	}
	if !lp.allowS2CFrame(state, []byte{1, 0, 0, 0, 0, 0}) { // 55500 valid prefix
		t.Error("valid prefixed Permissions/55500 was rejected")
	}
	if lp.allowS2CFrame(state, []byte{1, 0, 0, 0, 1, 0}) { // non-zero prefix
		t.Error("Permissions/55500 with non-zero prefix was accepted")
	}
	if lp.allowS2CFrame(state, []byte{2, 0, 0, 0, 0}) { // <6 bytes
		t.Error("short prefixed Groups frame was accepted")
	}
	if !lp.allowS2CFrame(state, []byte{3, 0, 0, 0, 0, 2}) { // 40602 valid
		t.Error("valid prefixed GameBrowser/40602 was rejected")
	}
	if err := state.setGroups(make([]uint32, lobbyProxyMaxAnnounceGroup+1)); err == nil {
		t.Error("Announce with >255 groups was accepted")
	}

	// 2. Builtin voice default :80 port and strict URL checks.
	if !lp.validateVoiceServerURL("http://198.51.100.10/api2") {
		t.Error("builtin default :80 voice URL was rejected")
	}
	for _, bad := range []string{
		"http://198.51.100.10/api2?",
		"http://198.51.100.10/api2#frag",
		"http://198.51.100.10:/api2",
		"http://user@198.51.100.10/api2",
		"http://198.51.100.10/other",
	} {
		if lp.validateVoiceServerURL(bad) {
			t.Errorf("bad builtin voice URL %q was accepted", bad)
		}
	}

	// 3. Vivox voice validation.
	lpVivox := &lobbyProxy{
		policy: lobbyProxyPolicy{
			Voice: lobbyVoicePolicy{
				Enabled:    true,
				Builtin:    false,
				VivoxNames: []string{"voice.example.org"},
				VivoxPort:  443,
			},
		},
	}
	if !lpVivox.validateVoiceServerURL("https://voice.example.org/api2") {
		t.Error("valid Vivox URL was rejected")
	}
	for _, bad := range []string{
		"http://voice.example.org/api2",
		"https://voice.example.org/other",
		"https://us.actual.battle.net/api2",
		"https://127.0.0.1/api2",
	} {
		if lpVivox.validateVoiceServerURL(bad) {
			t.Errorf("bad Vivox URL %q was accepted", bad)
		}
	}

	// 4. SIP channel URI validation (base64 + and = allowed; special chars, retail, loopback blocked).
	if !validSIPChannelURI("sip:confctl-g-abc+def==@voice.example.org") {
		t.Error("valid base64 SIP channel URI was rejected")
	}
	for _, bad := range []string{
		"sip:chan<evil>@voice.example.org",
		"sip:chan@us.actual.battle.net",
		"sip:chan@127.0.0.1",
		"sip:chan@192.168.1.5",
		"http://chan@voice.example.org",
	} {
		if validSIPChannelURI(bad) {
			t.Errorf("bad SIP URI %q was accepted", bad)
		}
	}

	// 5. validate27114 duplicate field-4, empty proto_url, and % / \ path tricks.
	make27114 := func(blob []byte) []byte {
		out := make([]byte, 16+len(blob))
		binary.LittleEndian.PutUint32(out[12:16], uint32(len(blob)))
		copy(out[16:], blob)
		return out
	}
	okURL := "https://replays.example.org/archive/presence/enUS"
	f4 := append([]byte{(4 << 3) | 2, byte(len(okURL))}, okURL...)
	if !lp.validate27114(make27114(f4)) {
		t.Error("valid 27114 presence URL was rejected")
	}
	// Duplicate field 4 overwrite attack must be rejected.
	if lp.validate27114(make27114(append(append([]byte(nil), f4...), f4...))) {
		t.Fatal("duplicate field 4 in 27114 was accepted")
	}
	// Non-empty blob without field 4 (retail CDN fallback) must be rejected.
	f1Only := []byte{(1 << 3) | 5, 1, 2, 3, 4}
	if lp.validate27114(make27114(f1Only)) {
		t.Fatal("27114 blob missing proto_url was accepted")
	}
	// Percent-encoded traversal in proto_url must be rejected.
	badPctURL := "https://replays.example.org/archive/presence/%65nUS"
	if lp.validate27114(make27114(append([]byte{(4 << 3) | 2, byte(len(badPctURL))}, badPctURL...))) {
		t.Fatal("percent-encoded 27114 proto_url was accepted")
	}

	// 6. validate36600 configKeyMenuHero vs unknown keys.
	make36600 := func(key uint32, val string) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.LittleEndian, uint32(1))
		_ = binary.Write(&b, binary.LittleEndian, key)
		b.WriteString(val)
		b.WriteByte(0)
		return b.Bytes()
	}
	if !validate36600(make36600(configKeyMenuHero, "0x02E0000000000002")) {
		t.Error("valid 36600 configKeyMenuHero was rejected")
	}
	if validate36600(make36600(configKeyMenuHero, "not-a-guid")) || validate36600(make36600(0xDEADBEEF, "true")) {
		t.Error("malformed/unknown 36600 config key was accepted")
	}

	// 7. validate38300 odd UTF-16 lengths, hits bounds, and empty login with Handles/WindowHashes.
	if !lp.validate38300(encode38300()) {
		t.Error("empty login 38300 should be allowed when Handles/WindowHashes consented")
	}
	if lp.validate38300(encode38300(3, 1, 1, 0x1234, 7, 0x5678, 8, 1)) { // odd l1=7
		t.Error("38300 [3] with odd UTF-16 byte length was accepted")
	}
	if lp.validate38300(encode38300(3, 1, 1, 0x1234, 8, 0x5678, 8, 0)) { // hits=0
		t.Error("38300 [3] with hits=0 was accepted")
	}
	if lp.validate38300(encode38300(3, 1, 1, 0x1234, 8, 0x5678, 8, 101)) { // hits=101
		t.Error("38300 [3] with hits>100 was accepted")
	}

	// 8. Lobby/20807 requires zero body[16] and valid sizes.
	ok20807 := append([]byte{4, 7}, make([]byte, 17)...)
	if !lp.allowS2CFrame(state, ok20807) {
		t.Error("valid 20807 was rejected")
	}
	bad20807 := append([]byte{4, 7}, make([]byte, 17)...)
	bad20807[2+16] = 1
	if lp.allowS2CFrame(state, bad20807) {
		t.Error("20807 with non-zero body[16] was accepted")
	}

	// 9. Concurrent Close() on lobbyProxy must never deadlock or race under -race.
	realProxy, err := startLobbyProxy(context.Background(), nil, lobbyProxyPolicy{
		UpstreamLobby: "127.0.0.1:13724",
		BlobKey:       proxyTestBlobKey(),
	}, logx.New(&bytes.Buffer{}))
	if err != nil {
		t.Fatalf("startLobbyProxy: %v", err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			realProxy.Close()
		}()
	}
	wg.Wait()
}

func TestFormatServerSourceMasksHiddenHosts(t *testing.T) {
	hidden := map[string]struct{}{
		sourceHostHash("internal.example"): {},
	}
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"https://internal.example/OpenWatch/OpenWatch", officialOpenWatchSourceLabel},
		{"https://git.internal.example:3000/OpenWatch/OpenWatch", officialOpenWatchSourceLabel},
		{"http://sub.git.internal.example/source", officialOpenWatchSourceLabel},
		{"https://example.org/openwatch", "https://example.org/openwatch"},
		{"http://203.0.113.10/openwatch/source.zip", "http://203.0.113.10/openwatch/source.zip"},
	} {
		if got := formatServerSourceWith(tc.raw, hidden); got != tc.want {
			t.Errorf("formatServerSourceWith(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if got := formatServerSource("https://example.org/openwatch"); got != "https://example.org/openwatch" {
		t.Errorf("formatServerSource(public) = %q", got)
	}
}
