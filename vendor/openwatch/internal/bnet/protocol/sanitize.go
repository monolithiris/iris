// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var (
	bindResponseSchema = schema{
		BindResponseImportedServiceID: {kind: kindVarint, repeated: true},
	}
	connectResponseSchema = schema{
		ConnectResponseServerID:                 message(&processIDSchema),
		ConnectResponseClientID:                 message(&processIDSchema),
		ConnectResponseBindResult:               varint,
		ConnectResponseBindResponse:             message(&bindResponseSchema),
		ConnectResponseContentHandleArray:       text,
		ConnectResponseServerTime:               varint,
		ConnectResponseUseBindlessRPC:           varint,
		ConnectResponseBinaryContentHandleArray: text,
		ConnectResponseCiid:                     text,
	}
	disconnectNotificationSchema = schema{
		DisconnectNotificationErrorCode: varint,
		DisconnectNotificationReason:    text,
	}
	logonQueueUpdateSchema = schema{
		LogonQueueUpdateRequestPosition:          varint,
		LogonQueueUpdateRequestEstimatedTime:     varint,
		LogonQueueUpdateRequestEtaDeviationInSec: varint,
	}
)

// DecodeHeaderStatus splits one WebSocket binary message into its header, RPC status, and body.
func DecodeHeaderStatus(data []byte) (Header, uint32, []byte, error) {
	if len(data) < 2 {
		return Header{}, 0, nil, fmt.Errorf("%w: %d bytes", ErrFrame, len(data))
	}
	n := int(binary.BigEndian.Uint16(data))
	if len(data) < 2+n {
		return Header{}, 0, nil, fmt.Errorf("%w: a header of %d bytes in a frame of %d", ErrFrame, n, len(data))
	}
	head := data[2 : 2+n]
	if validate(head, &headerSchema) != nil {
		return Header{}, 0, nil, fmt.Errorf("%w: the header does not decode", ErrFrame)
	}
	var h Header
	var status uint32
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
		case f.number == HeaderStatus && f.wire == wireVarint:
			status = uint32(f.value)
		}
	})
	return h, status, data[2+n:], nil
}

// ResponseFrameStatus builds a clean response frame carrying token, RPC status, and body.
func ResponseFrameStatus(token, status uint32, body []byte) []byte {
	var h writer
	h.varint(HeaderServiceID, ResponseServiceID)
	h.varint(HeaderMethodID, 0)
	h.varint(HeaderToken, uint64(token))
	if len(body) > 0 {
		h.varint(HeaderSize, uint64(len(body)))
	}
	h.varint(HeaderStatus, uint64(status))
	return join(&h, body)
}

// SanitizeLogonRequest validates an outbound AuthenticationServer.Logon body using a strict field allowlist,
// forwarding only benign client-metadata fields and stripping email (4), sso_id (8), cached_web_credentials (12),
// user_agent (14), device_id (15), phone_number (16), and all unknown fields.
func SanitizeLogonRequest(body []byte) ([]byte, error) {
	if err := validate(body, &logonRequestSchema); err != nil {
		return nil, err
	}
	var out []byte
	fields(body, func(f *field) {
		switch f.number {
		case LogonRequestProgram,
			LogonRequestPlatform,
			LogonRequestLocale,
			LogonRequestVersion,
			LogonRequestApplicationVersion,
			LogonRequestPublicComputer,
			LogonRequestAllowLogonQueueNotifications:
			out = append(out, f.raw...)
		}
	})
	return out, nil
}

// SanitizeConnectResponse validates a ConnectionService.Connect response and re-emits only safe core fields,
// stripping content_handle_array (5), binary_content_handle_array (8), ciid (9), and unknown fields.
func SanitizeConnectResponse(body []byte) ([]byte, error) {
	if err := validate(body, &connectResponseSchema); err != nil {
		return nil, err
	}
	var (
		hasServerID, hasClientID, hasBindResult, hasBindResp, hasTime, hasBindless bool
		serverID, clientID                                                         ProcessID
		bindResult                                                                 uint32
		importedIDs                                                                []uint32
		serverTime                                                                 uint64
		useBindless                                                                bool
		bad                                                                        bool
	)
	fields(body, func(f *field) {
		switch f.number {
		case ConnectResponseServerID:
			if f.wire != wireBytes {
				bad = true
				return
			}
			hasServerID = true
			mergeProcessIDClean(&serverID, f.data)
		case ConnectResponseClientID:
			if f.wire != wireBytes {
				bad = true
				return
			}
			hasClientID = true
			mergeProcessIDClean(&clientID, f.data)
		case ConnectResponseBindResult:
			if f.wire != wireVarint {
				bad = true
				return
			}
			hasBindResult, bindResult = true, uint32(f.value)
		case ConnectResponseBindResponse:
			if f.wire != wireBytes {
				bad = true
				return
			}
			hasBindResp = true
			fields(f.data, func(g *field) {
				if g.number != BindResponseImportedServiceID {
					return
				}
				switch g.wire {
				case wireVarint:
					if len(importedIDs) < MaxServices {
						importedIDs = append(importedIDs, uint32(g.value))
					} else {
						bad = true
					}
				case wireBytes:
					p := g.data
					for len(p) > 0 {
						v, n := consumeVarint(p)
						if n < 0 || len(importedIDs) >= MaxServices {
							bad = true
							return
						}
						importedIDs = append(importedIDs, uint32(v))
						p = p[n:]
					}
				}
			})
		case ConnectResponseServerTime:
			if f.wire != wireVarint {
				bad = true
				return
			}
			hasTime, serverTime = true, f.value
		case ConnectResponseUseBindlessRPC:
			if f.wire != wireVarint {
				bad = true
				return
			}
			hasBindless, useBindless = true, f.value != 0
		case ConnectResponseContentHandleArray, ConnectResponseBinaryContentHandleArray, ConnectResponseCiid:
			// Explicitly stripped.
		default:
			// Unknown fields stripped.
		}
	})
	if bad || !hasServerID || !serverID.HasLabel || !serverID.HasEpoch {
		return nil, ErrMessage
	}
	if hasBindless && !useBindless {
		return nil, errors.New("protocol: server attempted bound-RPC downgrade")
	}
	var w writer
	w.message(ConnectResponseServerID, serverID.write())
	if hasClientID {
		w.message(ConnectResponseClientID, clientID.write())
	}
	if hasBindResult {
		w.varint(ConnectResponseBindResult, uint64(bindResult))
	}
	if hasTime {
		w.varint(ConnectResponseServerTime, serverTime)
	}
	// Always force bindless RPC (and omit BindResponse service-ID bindings) so C->S requests always carry ServiceHash.
	w.boolean(ConnectResponseUseBindlessRPC, true)
	_ = hasBindResp
	_ = importedIDs
	return w.buf, nil
}

func mergeProcessIDClean(p *ProcessID, data []byte) {
	fields(data, func(f *field) {
		switch {
		case f.number == ProcessIDLabel && f.wire == wireVarint:
			p.Label, p.HasLabel = uint32(f.value), true
		case f.number == ProcessIDEpoch && f.wire == wireVarint:
			p.Epoch, p.HasEpoch = uint32(f.value), true
		}
	})
}

// ReadStrictReferral validates that body is a ProcessTaskResponse containing ONLY the exact seven ReferralInfo
// attributes (response_type="ReferralInfo", k0..k3 64-byte blobs, non-zero uint cid, string hostv4) with no duplicates,
// extra attributes, or unknown fields.
func ReadStrictReferral(body []byte) (keys [4][64]byte, cid uint64, hostv4 string, err error) {
	if err := validate(body, &processTaskResponseSchema); err != nil {
		return keys, 0, "", err
	}
	seen := map[string]bool{}
	bad := false
	attrCount := 0
	fields(body, func(f *field) {
		if f.number != ProcessTaskResponseResult || f.wire != wireBytes {
			bad = true
			return
		}
		attrCount++
		if attrCount > 7 {
			bad = true
			return
		}
		var (
			name          string
			hasName       bool
			hasVal        bool
			valFieldCount int
			val           field
		)
		fields(f.data, func(g *field) {
			switch {
			case g.number == AttributeName && g.wire == wireBytes && !hasName:
				name, hasName = string(g.data), true
			case g.number == AttributeValue && g.wire == wireBytes && !hasVal:
				hasVal = true
				fields(g.data, func(h *field) {
					valFieldCount++
					val = *h
				})
			default:
				bad = true
			}
		})
		if !hasName || !hasVal || valFieldCount != 1 || seen[name] {
			bad = true
			return
		}
		switch {
		case name == "response_type" && val.number == VariantStringValue && val.wire == wireBytes && string(val.data) == "ReferralInfo":
		case len(name) == 2 && name[0] == 'k' && name[1] >= '0' && name[1] <= '3' && val.number == VariantBlobValue && val.wire == wireBytes && len(val.data) == 64:
			copy(keys[name[1]-'0'][:], val.data)
		case name == "cid" && val.number == VariantUintValue && val.wire == wireVarint && val.value != 0:
			cid = val.value
		case name == "hostv4" && val.number == VariantStringValue && val.wire == wireBytes && len(val.data) > 0 && len(val.data) <= 64 && utf8.Valid(val.data) && !bytes.ContainsRune(val.data, 0):
			hostv4 = string(val.data)
		default:
			bad = true
			return
		}
		seen[name] = true
	})
	if bad || len(seen) != 7 {
		return [4][64]byte{}, 0, "", ErrMessage
	}
	return keys, cid, hostv4, nil
}

// SanitizeDisconnectNotification validates ConnectionService.ForceDisconnect and re-marshals clean fields only.
func SanitizeDisconnectNotification(body []byte) ([]byte, error) {
	if err := validate(body, &disconnectNotificationSchema); err != nil {
		return nil, err
	}
	var (
		hasCode bool
		code    uint32
		reason  string
		bad     bool
	)
	fields(body, func(f *field) {
		switch {
		case f.number == DisconnectNotificationErrorCode && f.wire == wireVarint:
			hasCode, code = true, uint32(f.value)
		case f.number == DisconnectNotificationReason && f.wire == wireBytes:
			if len(f.data) > 512 || !utf8.Valid(f.data) || bytes.ContainsRune(f.data, 0) {
				bad = true
				return
			}
			reason = string(f.data)
		default:
			bad = true
		}
	})
	if bad || !hasCode {
		return nil, ErrMessage
	}
	return DisconnectNotification(code, reason), nil
}

// SanitizeLogonQueueUpdate validates AuthenticationClient.OnLogonQueueUpdate and re-marshals clean fields only.
func SanitizeLogonQueueUpdate(body []byte) ([]byte, error) {
	if err := validate(body, &logonQueueUpdateSchema); err != nil {
		return nil, err
	}
	var (
		hasPos               bool
		pos                  uint32
		estimated, deviation uint64
		bad                  bool
	)
	fields(body, func(f *field) {
		switch {
		case f.number == LogonQueueUpdateRequestPosition && f.wire == wireVarint:
			hasPos, pos = true, uint32(f.value)
		case f.number == LogonQueueUpdateRequestEstimatedTime && f.wire == wireVarint:
			estimated = f.value
		case f.number == LogonQueueUpdateRequestEtaDeviationInSec && f.wire == wireVarint:
			deviation = f.value
		default:
			bad = true
		}
	})
	if bad || !hasPos {
		return nil, ErrMessage
	}
	return LogonQueueUpdate(pos, estimated, deviation), nil
}

// SanitizeLogonResult strictly validates AuthenticationClient.OnLogonComplete and re-marshals safe fields only.
// Rejects field 11 (client_id), unknown fields, oversize strings, and malformed session keys.
func SanitizeLogonResult(body []byte) ([]byte, error) {
	if err := validate(body, &logonResultSchema); err != nil {
		return nil, err
	}
	var (
		hasCode         bool
		code            uint32
		hasAccount      bool
		accountID       EntityID
		gameAccounts    []EntityID
		email           string
		availRegions    []uint32
		hasRegion       bool
		connectedRegion uint32
		battleTag       string
		geoipCountry    string
		sessionKey      []byte
		hasRestricted   bool
		restrictedMode  bool
		bad             bool
	)
	readEntity := func(data []byte) (EntityID, bool) {
		var e EntityID
		var gotHi, gotLo, entityBad bool
		fields(data, func(f *field) {
			switch {
			case f.number == EntityIDHigh && f.wire == wireFixed64:
				e.High, gotHi = f.value, true
			case f.number == EntityIDLow && f.wire == wireFixed64:
				e.Low, gotLo = f.value, true
			default:
				entityBad = true
			}
		})
		return e, !entityBad && gotHi && gotLo
	}
	validText := func(p []byte, maxLen int) bool {
		return len(p) <= maxLen && utf8.Valid(p) && !bytes.ContainsRune(p, 0)
	}
	fields(body, func(f *field) {
		switch f.number {
		case LogonResultErrorCode:
			if f.wire != wireVarint {
				bad = true
				return
			}
			hasCode, code = true, uint32(f.value)
		case LogonResultAccountID:
			if f.wire != wireBytes {
				bad = true
				return
			}
			e, ok := readEntity(f.data)
			if !ok {
				bad = true
				return
			}
			hasAccount, accountID = true, e
		case LogonResultGameAccountID:
			if f.wire != wireBytes || len(gameAccounts) >= 4 {
				bad = true
				return
			}
			e, ok := readEntity(f.data)
			if !ok {
				bad = true
				return
			}
			gameAccounts = append(gameAccounts, e)
		case LogonResultEmail:
			if f.wire != wireBytes || !validText(f.data, 256) {
				bad = true
				return
			}
			email = string(f.data)
		case LogonResultAvailableRegion:
			switch f.wire {
			case wireVarint:
				if len(availRegions) >= 8 {
					bad = true
					return
				}
				availRegions = append(availRegions, uint32(f.value))
			case wireBytes:
				p := f.data
				for len(p) > 0 {
					v, n := consumeVarint(p)
					if n < 0 || len(availRegions) >= 8 {
						bad = true
						return
					}
					availRegions = append(availRegions, uint32(v))
					p = p[n:]
				}
			default:
				bad = true
			}
		case LogonResultConnectedRegion:
			if f.wire != wireVarint {
				bad = true
				return
			}
			hasRegion, connectedRegion = true, uint32(f.value)
		case LogonResultBattleTag:
			if f.wire != wireBytes || !validText(f.data, 128) {
				bad = true
				return
			}
			battleTag = string(f.data)
		case LogonResultGeoipCountry:
			if f.wire != wireBytes || !validText(f.data, 16) || !isASCII(string(f.data)) {
				bad = true
				return
			}
			geoipCountry = string(f.data)
		case LogonResultSessionKey:
			if f.wire != wireBytes || len(f.data) != 64 {
				bad = true
				return
			}
			sessionKey = append([]byte(nil), f.data...)
		case LogonResultRestrictedMode:
			if f.wire != wireVarint {
				bad = true
				return
			}
			hasRestricted, restrictedMode = true, f.value != 0
		default:
			// Reject field 11 (client_id) and all unknown fields.
			bad = true
		}
	})
	if bad || !hasCode {
		return nil, ErrMessage
	}
	if code != 0 {
		// Reject retail web/authenticator verification flow codes so untrusted servers cannot trigger external flows.
		if code == 18021 || code == 18022 || code == 40014 {
			return nil, ErrMessage
		}
		return LogonRefusal(code), nil
	}
	if !hasAccount || len(gameAccounts) == 0 || !hasRegion || len(sessionKey) != 64 {
		return nil, errors.New("protocol: incomplete logon result")
	}
	var w writer
	w.varint(LogonResultErrorCode, 0)
	w.message(LogonResultAccountID, accountID.write())
	for _, ga := range gameAccounts {
		w.message(LogonResultGameAccountID, ga.write())
	}
	if email != "" {
		w.bytes(LogonResultEmail, []byte(email))
	}
	if len(availRegions) == 0 {
		w.varint(LogonResultAvailableRegion, uint64(connectedRegion))
	} else {
		for _, r := range availRegions {
			w.varint(LogonResultAvailableRegion, uint64(r))
		}
	}
	w.varint(LogonResultConnectedRegion, uint64(connectedRegion))
	w.bytes(LogonResultBattleTag, []byte(battleTag))
	if geoipCountry != "" {
		w.bytes(LogonResultGeoipCountry, []byte(geoipCountry))
	}
	w.bytes(LogonResultSessionKey, sessionKey)
	if hasRestricted {
		w.boolean(LogonResultRestrictedMode, restrictedMode)
	} else {
		w.boolean(LogonResultRestrictedMode, false)
	}
	return w.buf, nil
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7E {
			return false
		}
	}
	return !strings.ContainsRune(s, 0)
}
