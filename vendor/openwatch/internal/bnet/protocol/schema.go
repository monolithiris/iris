// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import "errors"

// ErrMessage is returned for a message body that does not decode.
var ErrMessage = errors.New("protocol: malformed message")

// Wire schemas for incoming login RPC protobuf messages (proto2). A message is accepted as protobuf accepts it: a
// known field of an unexpected wire type is skipped like an unknown one, a repeated number may come packed or not,
// and a known message field must itself decode.

type kind uint8

const (
	kindVarint kind = iota + 1 // integers, bools and enums
	kindFixed32
	kindFixed64
	kindBytes // strings and bytes
	kindMessage
)

type fieldType struct {
	kind     kind
	repeated bool
	message  *schema
}

type schema map[uint64]fieldType

var (
	varint   = fieldType{kind: kindVarint}
	fixed32  = fieldType{kind: kindFixed32}
	fixed64  = fieldType{kind: kindFixed64}
	text     = fieldType{kind: kindBytes}
	texts    = fieldType{kind: kindBytes, repeated: true}
	fixed32s = fieldType{kind: kindFixed32, repeated: true}
)

func message(s *schema) fieldType  { return fieldType{kind: kindMessage, message: s} }
func messages(s *schema) fieldType { return fieldType{kind: kindMessage, repeated: true, message: s} }

var (
	processIDSchema     = schema{ProcessIDLabel: varint, ProcessIDEpoch: varint}
	objectAddressSchema = schema{ObjectAddressHost: message(&processIDSchema), ObjectAddressObjectID: varint}
	errorInfoSchema     = schema{
		ErrorInfoObjectAddress: message(&objectAddressSchema), ErrorInfoStatus: varint, ErrorInfoServiceHash: varint,
		ErrorInfoMethodID: varint,
	}
	fanoutTargetSchema = schema{FanoutTargetClientID: text, FanoutTargetKey: text, FanoutTargetObjectID: varint}
	headerSchema       = schema{
		HeaderServiceID:            varint,
		HeaderMethodID:             varint,
		HeaderToken:                varint,
		HeaderObjectID:             varint,
		HeaderSize:                 varint,
		HeaderStatus:               varint,
		HeaderError:                messages(&errorInfoSchema),
		HeaderTimeout:              varint,
		HeaderIsResponse:           varint,
		HeaderForwardTargets:       messages(&processIDSchema),
		HeaderServiceHash:          fixed32,
		HeaderClientID:             text,
		HeaderFanoutTarget:         messages(&fanoutTargetSchema),
		HeaderClientIDFanoutTarget: texts,
		HeaderClientRecord:         text,
		HeaderOriginalSender:       text,
		HeaderSenderToken:          varint,
		HeaderRouterLabel:          varint,
		HeaderErrorReason:          text,
	}

	boundServiceSchema = schema{BoundServiceHash: fixed32, BoundServiceID: varint}
	bindRequestSchema  = schema{
		BindRequestDeprecatedImportedServiceHash: fixed32s,
		BindRequestDeprecatedExportedService:     messages(&boundServiceSchema),
		BindRequestExportedService:               messages(&boundServiceSchema),
		BindRequestImportedService:               messages(&boundServiceSchema),
	}
	semanticVersionSchema = schema{
		SemanticVersionMajorVersion: varint, SemanticVersionMinorVersion: varint, SemanticVersionPatchVersion: varint,
		SemanticVersionVersionString: text,
	}
	sdkInfoSchema = schema{
		ClientSDKVersionInfoSDKName:         text,
		ClientSDKVersionInfoSDKVersion:      message(&semanticVersionSchema),
		ClientSDKVersionInfoProtocolVersion: message(&semanticVersionSchema),
	}
	connectRequestSchema = schema{
		ConnectRequestClientID:       message(&processIDSchema),
		ConnectRequestBindRequest:    message(&bindRequestSchema),
		ConnectRequestUseBindlessRPC: varint,
		ConnectRequestMeteringLevel:  varint,
		ConnectRequestClientSDKInfo:  message(&sdkInfoSchema),
	}

	logonRequestSchema = schema{
		LogonRequestProgram:                      text,
		LogonRequestPlatform:                     text,
		LogonRequestLocale:                       text,
		LogonRequestEmail:                        text,
		LogonRequestVersion:                      text,
		LogonRequestApplicationVersion:           varint,
		LogonRequestPublicComputer:               varint,
		LogonRequestAllowLogonQueueNotifications: varint,
		LogonRequestCachedWebCredentials:         text,
		LogonRequestUserAgent:                    text,
		LogonRequestDeviceID:                     text,
		LogonRequestPhoneNumber:                  text,
	}

	variantSchema = schema{
		VariantBoolValue: varint, VariantIntValue: varint, VariantFloatValue: fixed64, VariantStringValue: text,
		VariantBlobValue: text, VariantUintValue: varint,
	}
	attributeSchema           = schema{AttributeName: text, AttributeValue: message(&variantSchema)}
	processTaskRequestSchema  = schema{ProcessTaskRequestAttribute: messages(&attributeSchema), ProcessTaskRequestPayload: messages(&attributeSchema)}
	processTaskResponseSchema = schema{ProcessTaskResponseResult: messages(&attributeSchema)}

	// What a client reads.
	entityIDSchema    = schema{EntityIDHigh: fixed64, EntityIDLow: fixed64}
	logonResultSchema = schema{
		LogonResultErrorCode:       varint,
		LogonResultAccountID:       message(&entityIDSchema),
		LogonResultGameAccountID:   messages(&entityIDSchema),
		LogonResultEmail:           text,
		LogonResultAvailableRegion: {kind: kindVarint, repeated: true},
		LogonResultConnectedRegion: varint,
		LogonResultBattleTag:       text,
		LogonResultGeoipCountry:    text,
		LogonResultSessionKey:      text,
		LogonResultRestrictedMode:  varint,
		LogonResultClientID:        text,
	}
)

// wireOf is the wire type of a field kind's single value.
func wireOf(k kind) int {
	switch k {
	case kindVarint:
		return wireVarint
	case kindFixed32:
		return wireFixed32
	case kindFixed64:
		return wireFixed64
	}
	return wireBytes
}

// validate reports whether p is a well-formed message of schema s.
func validate(p []byte, s *schema) error {
	for len(p) > 0 {
		number, wire, n := consumeTag(p)
		if n < 0 || number > maxFieldNumber {
			return ErrMessage
		}
		p = p[n:]
		size := -2 // unknown: skipped by its wire type
		if t, ok := (*s)[number]; ok {
			size = t.consume(p, wire)
		}
		if size == -2 {
			size = consumeFieldValue(number, wire, p, maxGroupDepth)
		}
		if size < 0 {
			return ErrMessage
		}
		p = p[size:]
	}
	return nil
}

// consume returns the length of the field's value, -1 for a malformed one, or -2 when the wire type is not the
// field's and it is skipped as unknown.
func (t fieldType) consume(p []byte, wire int) int {
	if t.repeated && t.kind != kindBytes && t.kind != kindMessage && wire == wireBytes {
		packed, n := consumeBytes(p)
		if n < 0 {
			return -1
		}
		for len(packed) > 0 {
			size := consumeFieldValue(0, wireOf(t.kind), packed, 0)
			if size < 0 {
				return -1
			}
			packed = packed[size:]
		}
		return n
	}
	if wire != wireOf(t.kind) {
		return -2
	}
	if t.kind == kindMessage {
		sub, n := consumeBytes(p)
		if n < 0 || validate(sub, t.message) != nil {
			return -1
		}
		return n
	}
	return consumeFieldValue(0, wire, p, 0)
}
