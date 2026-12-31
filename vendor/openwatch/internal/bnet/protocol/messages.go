// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import (
	"errors"
	"fmt"
	"strconv"
)

// ProcessID is a bgs.protocol.ProcessId as a request carried it: each field with whether it was set, and the
// fields the type does not know, so that it is written back as protobuf would write it.
type ProcessID struct {
	Label, Epoch       uint32
	HasLabel, HasEpoch bool
	unknown            []byte
}

func (p *ProcessID) merge(data []byte) {
	fields(data, func(f *field) {
		switch {
		case f.number == ProcessIDLabel && f.wire == wireVarint:
			p.Label, p.HasLabel = uint32(f.value), true
		case f.number == ProcessIDEpoch && f.wire == wireVarint:
			p.Epoch, p.HasEpoch = uint32(f.value), true
		default:
			p.unknown = append(p.unknown, f.raw...)
		}
	})
}

func (p *ProcessID) write() *writer {
	var w writer
	if p.HasLabel {
		w.varint(ProcessIDLabel, uint64(p.Label))
	}
	if p.HasEpoch {
		w.varint(ProcessIDEpoch, uint64(p.Epoch))
	}
	w.buf = append(w.buf, p.unknown...)
	return &w
}

// BoundService is a service in the client's bind request: its hash and the id the client gives it.
type BoundService struct{ Hash, ID uint32 }

// ConnectRequest is what the server reads of a ConnectionService.Connect request.
type ConnectRequest struct {
	ClientID       *ProcessID     // nil when the client sent none
	Exported       []BoundService // the listeners the client offers, in its order
	Imported       int            // how many services the client asks to use
	UseBindlessRPC bool           // the client's value, true (the field's default) when it sent none
}

// MaxServices is the most listeners, and the most services, a Connect may list; the game lists two and three.
const MaxServices = 64

// ErrTooManyServices is the error of a Connect that lists more than MaxServices listeners or services.
var ErrTooManyServices = errors.New("protocol: a Connect lists more services than a client has")

// DecodeConnectRequest reads a Connect request's body.
func DecodeConnectRequest(body []byte) (ConnectRequest, error) {
	if err := validate(body, &connectRequestSchema); err != nil {
		return ConnectRequest{}, err
	}
	r := ConnectRequest{UseBindlessRPC: true}
	exported := 0
	fields(body, func(f *field) {
		switch {
		case f.number == ConnectRequestClientID && f.wire == wireBytes:
			if r.ClientID == nil {
				r.ClientID = &ProcessID{}
			}
			r.ClientID.merge(f.data)
		case f.number == ConnectRequestBindRequest && f.wire == wireBytes:
			fields(f.data, func(g *field) {
				switch {
				case g.number == BindRequestExportedService && g.wire == wireBytes:
					if exported++; exported > MaxServices {
						return
					}
					var s BoundService
					fields(g.data, func(h *field) {
						switch {
						case h.number == BoundServiceHash && h.wire == wireFixed32:
							s.Hash = uint32(h.value)
						case h.number == BoundServiceID && h.wire == wireVarint:
							s.ID = uint32(h.value)
						}
					})
					r.Exported = append(r.Exported, s)
				case g.number == BindRequestImportedService && g.wire == wireBytes:
					r.Imported++
				}
			})
		case f.number == ConnectRequestUseBindlessRPC && f.wire == wireVarint:
			r.UseBindlessRPC = f.value != 0
		}
	})
	if exported > MaxServices || r.Imported > MaxServices {
		return ConnectRequest{}, fmt.Errorf("%w (%d listeners, %d services)", ErrTooManyServices, exported, r.Imported)
	}
	return r, nil
}

// CheckLogonRequest reports whether body decodes as an AuthenticationServer.Logon request. Nothing in it is
// read: it may hold the player's cached web credentials.
func CheckLogonRequest(body []byte) error { return validate(body, &logonRequestSchema) }

// CheckProcessTaskRequest reports whether body decodes as a GameUtilities.ProcessTask request.
func CheckProcessTaskRequest(body []byte) error { return validate(body, &processTaskRequestSchema) }

// ConnectResponse is the answer to Connect.
type ConnectResponse struct {
	ServerEpoch    uint32     // server_id is {label 0, epoch}
	ClientID       *ProcessID // the request's, copied when it had one
	Imported       int        // bind_response holds the ids 1 to Imported
	ServerTime     uint64     // Unix time in microseconds: the client compares it in milliseconds against its clock
	UseBindlessRPC bool
}

// Marshal writes the response, fields in number order.
func (r *ConnectResponse) Marshal() []byte {
	var w, server writer
	server.varint(ProcessIDLabel, 0)
	server.varint(ProcessIDEpoch, uint64(r.ServerEpoch))
	w.message(ConnectResponseServerID, &server)
	if r.ClientID != nil {
		w.message(ConnectResponseClientID, r.ClientID.write())
	}
	if r.Imported > 0 {
		ids := make([]uint32, r.Imported)
		for i := range ids {
			ids[i] = uint32(i + 1)
		}
		var bind writer
		bind.packedVarints(BindResponseImportedServiceID, ids)
		w.message(ConnectResponseBindResponse, &bind)
	}
	w.varint(ConnectResponseServerTime, r.ServerTime)
	w.boolean(ConnectResponseUseBindlessRPC, r.UseBindlessRPC)
	return w.buf
}

// EntityID is a bgs.protocol.EntityId.
type EntityID struct{ High, Low uint64 }

func (e EntityID) write() *writer {
	var w writer
	w.fixed64(EntityIDHigh, e.High)
	w.fixed64(EntityIDLow, e.Low)
	return &w
}

// LogonResult is the body of AuthenticationClient.OnLogonComplete: a logon without error, with one game
// account and one region, not restricted.
type LogonResult struct {
	AccountID     EntityID
	GameAccountID EntityID
	Email         string
	Region        uint32 // the one available region, and the connected one
	BattleTag     string
	GeoipCountry  string
	SessionKey    []byte
}

// Marshal writes the result, fields in number order.
func (r *LogonResult) Marshal() []byte {
	var w writer
	w.varint(LogonResultErrorCode, 0)
	w.message(LogonResultAccountID, r.AccountID.write())
	w.message(LogonResultGameAccountID, r.GameAccountID.write())
	w.bytes(LogonResultEmail, []byte(r.Email))
	w.varint(LogonResultAvailableRegion, uint64(r.Region))
	w.varint(LogonResultConnectedRegion, uint64(r.Region))
	w.bytes(LogonResultBattleTag, []byte(r.BattleTag))
	w.bytes(LogonResultGeoipCountry, []byte(r.GeoipCountry))
	w.bytes(LogonResultSessionKey, r.SessionKey)
	w.boolean(LogonResultRestrictedMode, false)
	return w.buf
}

// Error codes for a refused logon. Codes 0x34, 0x35, and 0x39 identify account status; 0x47 and 0x55
// disconnect like a closed socket; 0 means no game account; other codes N report BN-(N+42).
const (
	ErrorAccountBanned    = 0x34
	ErrorAccountSuspended = 0x35
	ErrorAccountLocked    = 0x39

	// Server-side refusal codes.
	ErrorNoProfile  = 0x0A // account profile could not be read (BN-052)
	ErrorSignInFull = 0x0B // sign-in table is full (BN-053)
)

// ShownLogonError returns a short description for a refused logon code; empty for codes handled by
// separate verification flows (18021, 18022, 40014).
func ShownLogonError(code uint32) string {
	switch code {
	case 18021, 18022, 40014:
		return ""
	case 0:
		return "account not found"
	case ErrorAccountBanned:
		return "account banned"
	case ErrorAccountSuspended:
		return "account suspended"
	case ErrorAccountLocked:
		return "account locked"
	case 0x47, 0x55:
		return "Disconnected"
	}
	return fmt.Sprintf("Error: BN-%03d", code+42)
}

// LogonRefusal is the body of AuthenticationClient.OnLogonComplete for a refused logon: its error code alone. The client
// shows a code only from a result that carries nothing else.
func LogonRefusal(code uint32) []byte {
	var w writer
	w.varint(LogonResultErrorCode, uint64(code))
	return w.buf
}

// DisconnectNotification is the body of ConnectionService.ForceDisconnect.
func DisconnectNotification(code uint32, reason string) []byte {
	var w writer
	w.varint(DisconnectNotificationErrorCode, uint64(code))
	w.bytes(DisconnectNotificationReason, []byte(reason))
	return w.buf
}

// LogonQueueUpdate is the body of AuthenticationClient.OnLogonQueueUpdate: the place in the queue, the server time
// in microseconds when the wait is expected to end, and its deviation in seconds.
func LogonQueueUpdate(position uint32, estimated, deviation uint64) []byte {
	var w writer
	w.varint(LogonQueueUpdateRequestPosition, uint64(position))
	w.varint(LogonQueueUpdateRequestEstimatedTime, estimated)
	w.varint(LogonQueueUpdateRequestEtaDeviationInSec, deviation)
	return w.buf
}

// ReadLogonResult reads what a client takes from a logon result: the error code, the account ids, the region,
// the BattleTag and the session key.
func ReadLogonResult(body []byte) (code uint32, r LogonResult, err error) {
	if err := validate(body, &logonResultSchema); err != nil {
		return 0, LogonResult{}, err
	}
	entity := func(data []byte) (e EntityID) {
		fields(data, func(f *field) {
			switch {
			case f.number == EntityIDHigh && f.wire == wireFixed64:
				e.High = f.value
			case f.number == EntityIDLow && f.wire == wireFixed64:
				e.Low = f.value
			}
		})
		return e
	}
	fields(body, func(f *field) {
		switch {
		case f.number == LogonResultErrorCode && f.wire == wireVarint:
			code = uint32(f.value)
		case f.number == LogonResultAccountID && f.wire == wireBytes:
			r.AccountID = entity(f.data)
		case f.number == LogonResultGameAccountID && f.wire == wireBytes:
			r.GameAccountID = entity(f.data)
		case f.number == LogonResultEmail && f.wire == wireBytes:
			r.Email = string(f.data)
		case f.number == LogonResultConnectedRegion && f.wire == wireVarint:
			r.Region = uint32(f.value)
		case f.number == LogonResultBattleTag && f.wire == wireBytes:
			r.BattleTag = string(f.data)
		case f.number == LogonResultGeoipCountry && f.wire == wireBytes:
			r.GeoipCountry = string(f.data)
		case f.number == LogonResultSessionKey && f.wire == wireBytes:
			r.SessionKey = append([]byte(nil), f.data...)
		}
	})
	return code, r, nil
}

// ReadReferral reads a ProcessTask answer as the client does: a ReferralInfo with the four 64-byte keys, a uint
// connection id and a string lobby address, or an error when one of them is missing.
func ReadReferral(body []byte) (keys [4][64]byte, cid uint64, hostv4 string, err error) {
	if err := validate(body, &processTaskResponseSchema); err != nil {
		return keys, 0, "", err
	}
	found := map[string]bool{}
	fields(body, func(f *field) {
		if f.number != ProcessTaskResponseResult || f.wire != wireBytes {
			return
		}
		var name string
		var value field
		fields(f.data, func(g *field) {
			switch {
			case g.number == AttributeName && g.wire == wireBytes:
				name = string(g.data)
			case g.number == AttributeValue && g.wire == wireBytes:
				fields(g.data, func(h *field) { value = *h })
			}
		})
		switch {
		case name == "response_type" && value.number == VariantStringValue && string(value.data) == "ReferralInfo":
		case len(name) == 2 && name[0] == 'k' && name[1] >= '0' && name[1] <= '3' && value.number == VariantBlobValue && len(value.data) == 64:
			copy(keys[name[1]-'0'][:], value.data)
		case name == "cid" && value.number == VariantUintValue && value.wire == wireVarint:
			cid = value.value
		case name == "hostv4" && value.number == VariantStringValue:
			hostv4 = string(value.data)
		default:
			return
		}
		found[name] = true
	})
	for _, name := range []string{"response_type", "k0", "k1", "k2", "k3", "cid", "hostv4"} {
		if !found[name] {
			return [4][64]byte{}, 0, "", ErrMessage
		}
	}
	return keys, cid, hostv4, nil
}

// RequestFrame is a client's request: the service by its hash, a method and the client's token.
func RequestFrame(serviceHash, method, token uint32, body []byte) []byte {
	var h writer
	h.varint(HeaderServiceID, 0)
	h.varint(HeaderMethodID, uint64(method))
	h.varint(HeaderToken, uint64(token))
	if len(body) > 0 {
		h.varint(HeaderSize, uint64(len(body)))
	}
	h.fixed32(HeaderServiceHash, serviceHash)
	return join(&h, body)
}

// Referral is the body of the ProcessTask answer that sends the client to the lobby: a ReferralInfo with the
// four 64-byte keys, the connection id and the lobby's IPv4 address and port, the attributes the client
// requires.
func Referral(keys [4][64]byte, cid uint64, hostv4 string) []byte {
	var w writer
	add := func(name string, value *writer) {
		var a writer
		a.bytes(AttributeName, []byte(name))
		a.message(AttributeValue, value)
		w.message(ProcessTaskResponseResult, &a)
	}
	var v writer
	v.bytes(VariantStringValue, []byte("ReferralInfo"))
	add("response_type", &v)
	for i := range keys {
		var k writer
		k.bytes(VariantBlobValue, keys[i][:])
		add("k"+strconv.Itoa(i), &k)
	}
	var c writer
	c.varint(VariantUintValue, cid)
	add("cid", &c)
	var h writer
	h.bytes(VariantStringValue, []byte(hostv4))
	add("hostv4", &h)
	return w.buf
}
