// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package fakeclient

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/jamhandshake"
)

// The client's side of a Battle.net RPC connection, as far as a sign-in goes: a WebSocket of its own over TCP, the
// Connect, Logon and ProcessTask requests, and the server's answers and close.

const (
	bnetSubprotocol = "v1.rpc.battle.net"
	wsGUID          = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	opBinary        = 0x2
	opClose         = 0x8
	closePolicy     = 1008
	// authListener is the id the client gives its AuthenticationClient listener in Connect.
	authListener = 3
)

// ErrRefused is a sign-in the server refused: it closed the connection with the policy code instead of answering.
var ErrRefused = errors.New("fakeclient: the Battle.net server refused the sign-in")

// closed is the server's close frame where an answer was expected.
type closed struct{ code int }

func (c closed) Error() string {
	return fmt.Sprintf("fakeclient: the Battle.net server closed with code %d", c.code)
}

// BattleNet is one Battle.net connection of the client.
type BattleNet struct {
	conn       net.Conn
	r          *bufio.Reader
	token      uint32
	sessionKey []byte // of the last logon
}

// DialBattleNet connects to the RPC server at addr and opens a WebSocket with the RPC subprotocol.
func DialBattleNet(addr string) (*BattleNet, error) {
	conn, err := net.DialTimeout("tcp", addr, ioTimeout)
	if err != nil {
		return nil, err
	}
	b := &BattleNet{conn: conn, r: bufio.NewReader(conn)}
	if err := b.upgrade(addr); err != nil {
		conn.Close()
		return nil, err
	}
	return b, nil
}

// BattleNetOver opens the WebSocket of a Battle.net connection over conn, as the relay's pipe carries it inside a
// sealed channel of a password sign-in; host is what the upgrade request names.
func BattleNetOver(conn net.Conn, host string) (*BattleNet, error) {
	b := &BattleNet{conn: conn, r: bufio.NewReader(conn)}
	if err := b.upgrade(host); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *BattleNet) upgrade(host string) error {
	if err := b.conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		return err
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	key := base64.StdEncoding.EncodeToString(nonce)
	request := "GET / HTTP/1.1\r\nHost: " + host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Protocol: " + bnetSubprotocol + "\r\n\r\n"
	if _, err := io.WriteString(b.conn, request); err != nil {
		return err
	}
	response, err := http.ReadResponse(b.r, nil)
	if err != nil {
		return err
	}
	response.Body.Close()
	sum := sha1.Sum([]byte(key + wsGUID))
	if response.StatusCode != http.StatusSwitchingProtocols ||
		response.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return fmt.Errorf("fakeclient: the WebSocket handshake was answered %s", response.Status)
	}
	return nil
}

// Close ends the connection.
func (b *BattleNet) Close() error { return b.conn.Close() }

// send writes one masked frame, as a client does.
func (b *BattleNet) send(opcode byte, payload []byte) error {
	frame := []byte{0x80 | opcode}
	switch n := len(payload); {
	case n < 126:
		frame = append(frame, 0x80|byte(n))
	case n <= 0xFFFF:
		frame = binary.BigEndian.AppendUint16(append(frame, 0x80|126), uint16(n))
	default:
		frame = binary.BigEndian.AppendUint64(append(frame, 0x80|127), uint64(n))
	}
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	frame = append(frame, mask...)
	for i, v := range payload {
		frame = append(frame, v^mask[i%4])
	}
	_, err := b.conn.Write(frame)
	return err
}

// read returns the next frame the server wrote, unmasked as a server's are.
func (b *BattleNet) read() (opcode byte, payload []byte, err error) {
	var head [2]byte
	if _, err := io.ReadFull(b.r, head[:]); err != nil {
		return 0, nil, err
	}
	if head[1]&0x80 != 0 {
		return 0, nil, errors.New("fakeclient: a server frame is masked")
	}
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var n [2]byte
		if _, err := io.ReadFull(b.r, n[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(n[:]))
	case 127:
		var n [8]byte
		if _, err := io.ReadFull(b.r, n[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(n[:])
	}
	if length > 1<<20 {
		return 0, nil, fmt.Errorf("fakeclient: a server frame of %d bytes", length)
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(b.r, payload); err != nil {
		return 0, nil, err
	}
	return head[0] & 0x0F, payload, nil
}

// call sends a request with the client's next token and returns the token.
func (b *BattleNet) call(service, method uint32, body []byte) (uint32, error) {
	if err := b.conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		return 0, err
	}
	b.token++
	return b.token, b.send(opBinary, protocol.RequestFrame(service, method, b.token, body))
}

// next is the next RPC frame; a close frame in its place, or a ForceDisconnect and the close, is a closed error.
func (b *BattleNet) next() (protocol.Header, []byte, error) {
	opcode, payload, err := b.read()
	if err != nil {
		return protocol.Header{}, nil, err
	}
	switch opcode {
	case opBinary:
		h, body, err := protocol.DecodeFrame(payload)
		if err == nil && h.ServiceHash == protocol.ConnectionService && h.MethodID == protocol.ForceDisconnect {
			return b.next() // the server's close follows its ForceDisconnect
		}
		return h, body, err
	case opClose:
		code := 0
		if len(payload) >= 2 {
			code = int(binary.BigEndian.Uint16(payload))
		}
		_ = b.send(opClose, payload[:min(len(payload), 2)])
		return protocol.Header{}, nil, closed{code}
	}
	return protocol.Header{}, nil, fmt.Errorf("fakeclient: a frame of opcode %d", opcode)
}

// response reads the answer to the request of token.
func (b *BattleNet) response(token uint32) ([]byte, error) {
	h, body, err := b.next()
	if err != nil {
		return nil, refusal(err)
	}
	if h.ServiceID != protocol.ResponseServiceID || h.Token != token {
		return nil, fmt.Errorf("fakeclient: %+v is not the answer to request %d", h, token)
	}
	return body, nil
}

func refusal(err error) error {
	var c closed
	if errors.As(err, &c) && c.code == closePolicy {
		return fmt.Errorf("%w (%v)", ErrRefused, err)
	}
	return err
}

// Connect is ConnectionService.Connect: the client's id, the listeners it offers and the services it uses.
func (b *BattleNet) Connect() error {
	bind := cat(
		pbBytes(protocol.BindRequestExportedService, boundService(protocol.AuthenticationClient, authListener)),
		pbBytes(protocol.BindRequestExportedService, boundService(protocol.ChallengeNotify, authListener+1)),
		pbBytes(protocol.BindRequestImportedService, boundService(protocol.AuthenticationServer, 0)),
		pbBytes(protocol.BindRequestImportedService, boundService(protocol.GameUtilities, 0)),
		pbBytes(protocol.BindRequestImportedService, boundService(protocol.AccountService, 0)),
	)
	token, err := b.call(protocol.ConnectionService, protocol.Connect,
		cat(pbBytes(protocol.ConnectRequestClientID, cat(pbVarint(protocol.ProcessIDLabel, 1),
			pbVarint(protocol.ProcessIDEpoch, clientEpoch))), pbBytes(protocol.ConnectRequestBindRequest, bind),
			pbVarint(protocol.ConnectRequestUseBindlessRPC, 1)))
	if err != nil {
		return err
	}
	_, err = b.response(token)
	return err
}

// KeepAlive is ConnectionService.KeepAlive, which the game sends every 21 seconds on the stream it keeps: the
// server's empty answer, or the reason there is none.
func (b *BattleNet) KeepAlive() error {
	token, err := b.call(protocol.ConnectionService, protocol.KeepAlive, nil)
	if err != nil {
		return err
	}
	_, err = b.response(token)
	return err
}

// Logon is AuthenticationServer.Logon with no cached credentials: the server's empty answer, then OnLogonComplete,
// whose result it returns. A server that closes with the policy code instead gives ErrRefused.
func (b *BattleNet) Logon() (protocol.LogonResult, error) {
	token, err := b.call(protocol.AuthenticationServer, protocol.Logon, cat(
		pbBytes(protocol.LogonRequestProgram, []byte("Pro")), pbBytes(protocol.LogonRequestPlatform, []byte("Wn")),
		pbBytes(protocol.LogonRequestLocale, []byte("enUS")), pbBytes(protocol.LogonRequestVersion, []byte("1.74.0.0.104319")),
		pbVarint(protocol.LogonRequestApplicationVersion, 104319), pbVarint(protocol.LogonRequestAllowLogonQueueNotifications, 1)))
	if err != nil {
		return protocol.LogonResult{}, err
	}
	if _, err := b.response(token); err != nil {
		return protocol.LogonResult{}, err
	}
	h, body, err := b.next()
	if err != nil {
		return protocol.LogonResult{}, refusal(err)
	}
	if h.ServiceID != authListener || h.ServiceHash != protocol.AuthenticationClient || h.MethodID != protocol.OnLogonComplete {
		return protocol.LogonResult{}, fmt.Errorf("fakeclient: %+v is not OnLogonComplete", h)
	}
	code, result, err := protocol.ReadLogonResult(body)
	if err != nil {
		return protocol.LogonResult{}, err
	}
	if code != 0 {
		return protocol.LogonResult{}, fmt.Errorf("fakeclient: the logon failed with code %d", code)
	}
	b.sessionKey = bytes.Clone(result.SessionKey)
	return result, nil
}

// Referral is GameUtilities.ProcessTask after a logon: the lobby's address and what the client takes there.
func (b *BattleNet) Referral() (SignIn, string, error) {
	if b.sessionKey == nil {
		return SignIn{}, "", errors.New("fakeclient: a referral asked for before a logon")
	}
	attribute := cat(pbBytes(protocol.AttributeName, []byte("Param_RequestType")),
		pbBytes(protocol.AttributeValue, pbBytes(protocol.VariantStringValue, []byte("GameServer"))))
	token, err := b.call(protocol.GameUtilities, protocol.ProcessTask, pbBytes(protocol.ProcessTaskRequestAttribute, attribute))
	if err != nil {
		return SignIn{}, "", err
	}
	body, err := b.response(token)
	if err != nil {
		return SignIn{}, "", err
	}
	keys, cid, lobby, err := protocol.ReadReferral(body)
	if err != nil {
		return SignIn{}, "", err
	}
	return SignIn{CID: cid, Keys: jamhandshake.Keys(keys), SessionKey: bytes.Clone(b.sessionKey)}, lobby, nil
}

// Closed waits up to wait for the server to close the connection, answers the close, and returns its code.
func (b *BattleNet) Closed(wait time.Duration) (int, error) {
	if err := b.conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
		return 0, err
	}
	for {
		_, _, err := b.next()
		var c closed
		if errors.As(err, &c) {
			return c.code, nil
		}
		if err != nil {
			return 0, err
		}
	}
}

// SignInBattleNet signs in on a new connection to the RPC server at addr as the 1.74 client does (Connect, Logon,
// ProcessTask) and returns what the lobby takes, the logon's result and the lobby's address. The connection is left
// open for its close.
func SignInBattleNet(addr string) (*BattleNet, SignIn, protocol.LogonResult, string, error) {
	b, err := DialBattleNet(addr)
	if err != nil {
		return nil, SignIn{}, protocol.LogonResult{}, "", err
	}
	return b.SignIn()
}

// SignIn is the 1.74 client's sign-in on an open Battle.net connection (Connect, Logon, ProcessTask); see
// SignInBattleNet.
func (b *BattleNet) SignIn() (*BattleNet, SignIn, protocol.LogonResult, string, error) {
	fail := func(err error) (*BattleNet, SignIn, protocol.LogonResult, string, error) {
		b.Close()
		return nil, SignIn{}, protocol.LogonResult{}, "", err
	}
	if err := b.Connect(); err != nil {
		return fail(err)
	}
	result, err := b.Logon()
	if err != nil {
		return fail(err)
	}
	signIn, lobby, err := b.Referral()
	if err != nil {
		return fail(err)
	}
	return b, signIn, result, lobby, nil
}

// The request bodies, written field by field.

func pbVarint(field int, v uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, uint64(field)<<3), v)
}

func pbFixed32(field int, v uint32) []byte {
	return binary.LittleEndian.AppendUint32(binary.AppendUvarint(nil, uint64(field)<<3|5), v)
}

func pbBytes(field int, data []byte) []byte {
	out := binary.AppendUvarint(nil, uint64(field)<<3|2)
	return append(binary.AppendUvarint(out, uint64(len(data))), data...)
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func boundService(hash, id uint32) []byte {
	return cat(pbFixed32(protocol.BoundServiceHash, hash), pbVarint(protocol.BoundServiceID, uint64(id)))
}

// clientEpoch is the epoch of the client's process id, any time will do (this one is 2023-07-06 19:04:14 UTC).
const clientEpoch = 0x64A7102E
