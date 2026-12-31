// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package protocol is the Battle.net (BGS) RPC protocol as the sign-in needs it: service hashes, method ids,
// frames and the messages read and written, with the field numbers of the client's own descriptors.
//
// Each WebSocket binary message is one RPC frame: a u16 big-endian header length, a protobuf Header, then the
// body. The header names the service and method of a request and carries a token that the answer repeats.
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// FNV1a32 is the hash a service is known by: FNV-1a 32 of its original "bnet.protocol.*" name.
func FNV1a32(text string) uint32 {
	value := uint32(0x811C9DC5)
	for i := 0; i < len(text); i++ {
		value = (value ^ uint32(text[i])) * 0x01000193
	}
	return value
}

// The services the client calls, then the listeners on the client's side that the server calls.
const (
	ConnectionService    uint32 = 0x65446991 // bnet.protocol.connection.ConnectionService
	AuthenticationServer uint32 = 0x0DECFC01 // bnet.protocol.authentication.AuthenticationServer
	AccountService       uint32 = 0x62DA0891 // bnet.protocol.account.AccountService
	GameUtilities        uint32 = 0x5DBB51C2 // bnet.protocol.game_utilities.v2.client.GameUtilities

	AuthenticationClient uint32 = 0x71240E35 // bnet.protocol.authentication.AuthenticationClient
	ChallengeNotify      uint32 = 0xBBDA171F // bnet.protocol.challenge.ChallengeNotify
	AccountNotify        uint32 = 0x54DFDA17 // bnet.protocol.account.AccountNotify
)

// ServiceName is the name of a service for logs, or its hash in hex.
func ServiceName(hash uint32) string {
	switch hash {
	case ConnectionService:
		return "ConnectionService"
	case AuthenticationServer:
		return "AuthenticationServer"
	case AccountService:
		return "AccountService"
	case GameUtilities:
		return "GameUtilities.v2"
	case AuthenticationClient:
		return "AuthenticationClient"
	case ChallengeNotify:
		return "ChallengeNotify"
	case AccountNotify:
		return "AccountNotify"
	}
	return fmt.Sprintf("0x%08x", hash)
}

// Method ids, by service.
const (
	Connect         = 1 // ConnectionService
	Bind            = 2
	Echo            = 3
	ForceDisconnect = 4
	KeepAlive       = 5
	Encrypt         = 6

	Logon                  = 1 // AuthenticationServer
	GenerateWebCredentials = 8

	ProcessTask = 1 // GameUtilities

	OnLogonComplete    = 5 // AuthenticationClient
	OnLogonQueueUpdate = 12
	OnLogonQueueEnd    = 13
)

// ResponseServiceID is the service id of every response.
const ResponseServiceID = 254

// ErrFrame is wrapped by every error a malformed frame causes.
var ErrFrame = errors.New("protocol: bad frame")

// Header is what the server reads of a request's header.
type Header struct {
	ServiceID   uint32
	MethodID    uint32
	Token       uint32
	ServiceHash uint32
}

// DecodeFrame splits one WebSocket binary message into its header and body; the body is all that follows the
// header.
func DecodeFrame(data []byte) (Header, []byte, error) {
	if len(data) < 2 {
		return Header{}, nil, fmt.Errorf("%w: %d bytes", ErrFrame, len(data))
	}
	n := int(binary.BigEndian.Uint16(data))
	if len(data) < 2+n {
		return Header{}, nil, fmt.Errorf("%w: a header of %d bytes in a frame of %d", ErrFrame, n, len(data))
	}
	head := data[2 : 2+n]
	if validate(head, &headerSchema) != nil {
		return Header{}, nil, fmt.Errorf("%w: the header does not decode", ErrFrame)
	}
	var h Header
	fields(head, func(f *field) {
		switch {
		case f.number == HeaderServiceID && f.wire == wireVarint:
			h.ServiceID = uint32(f.value)
		case f.number == HeaderMethodID && f.wire == wireVarint:
			h.MethodID = uint32(f.value)
		case f.number == HeaderToken && f.wire == wireVarint:
			h.Token = uint32(f.value)
		case f.number == HeaderServiceHash && f.wire == wireFixed32:
			h.ServiceHash = uint32(f.value)
		}
	})
	return h, data[2+n:], nil
}

// join puts the header's length before it and the body after it. A header's size field is the body's length,
// left out for an empty body (setting it, even to 0, would put it on the wire).
func join(head *writer, body []byte) []byte {
	out := binary.BigEndian.AppendUint16(make([]byte, 0, 2+len(head.buf)+len(body)), uint16(len(head.buf)))
	return append(append(out, head.buf...), body...)
}

// ResponseFrame is the answer to the request of a token: service id 254, method 0, status 0.
func ResponseFrame(token uint32, body []byte) []byte {
	var h writer
	h.varint(HeaderServiceID, ResponseServiceID)
	h.varint(HeaderMethodID, 0)
	h.varint(HeaderToken, uint64(token))
	if len(body) > 0 {
		h.varint(HeaderSize, uint64(len(body)))
	}
	h.varint(HeaderStatus, 0)
	return join(&h, body)
}

// NotificationFrame calls a listener of the client's: by the id the client gave it and by its hash, with a
// token of the server's own.
func NotificationFrame(serviceID, serviceHash, method, token uint32, body []byte) []byte {
	var h writer
	h.varint(HeaderServiceID, uint64(serviceID))
	h.varint(HeaderMethodID, uint64(method))
	h.varint(HeaderToken, uint64(token))
	if len(body) > 0 {
		h.varint(HeaderSize, uint64(len(body)))
	}
	h.fixed32(HeaderServiceHash, serviceHash)
	return join(&h, body)
}
