// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"math"

	"openwatch/internal/bnet/protocol"
	"openwatch/internal/jamcodec"
)

// Presence records for 27113 (+0x78) and 27100 (+0xA8), read by the friends list, status dropdown, and name card.
// Each record has {+0x0 entity, +0x10 parent (zero for an account), +0x20 fields}, where each field has {+0x0 0 to set,
// +0x8 FieldKey protobuf, +0x30 Variant protobuf} (protocol.FieldKey*, protocol.VariantV1*). Group 1 is the account and
// group 2 is the game account.

// ProAccountBits are flipped in an account id to make its Overwatch game account id, so that the game account id is
// stable per player and never equals the account id.
const ProAccountBits uint64 = 0x0B0B0000

// GameAccountHigh is the high half of an Overwatch game account id: type 2, region 1, program "Pro".
const GameAccountHigh uint64 = 0x020000010050726F

// The status dropdown (message 27011 +0x78).
const (
	StatusOnline  = 1
	StatusAway    = 2
	StatusBusy    = 3
	StatusOffline = 4
)

// StatusNames are the status values' names.
var StatusNames = map[int]string{StatusOnline: "online", StatusAway: "away", StatusBusy: "busy", StatusOffline: "appear offline"}

const (
	programBN  = 0x424E   // "BN"
	programPro = 0x50726F // "Pro"
	platformPC = 1        // as in the player record (+0x3C)
	opSet      = 0
)

type presenceField struct{ program, group, field uint32 }

var (
	fieldBattleTag     = presenceField{programBN, 1, 4}
	fieldLastOnline    = presenceField{programBN, 1, 6}
	fieldAway          = presenceField{programBN, 1, 7}
	fieldBusy          = presenceField{programBN, 1, 11}
	fieldAppearOffline = presenceField{programBN, 1, 12}
	fieldOnline        = presenceField{programBN, 2, 1}
	fieldActivity      = presenceField{programBN, 2, 8}
	fieldPlayerID      = presenceField{programPro, 2, 3}
)

// Presence is an account's presence, in the player's own copy or as the player's friends see it.
type Presence struct {
	AccountLo uint64
	BattleTag string
	// LastOnline is the Unix time of the last login or logout; 0 when never.
	LastOnline int64
	// Status is what the reader is to see: in the own copy the status picked, in a friend's StatusOffline for a
	// player who is not connected or appears offline.
	Status   int
	Own      bool
	Activity PresenceActivity
}

// Records are the account's record and, in a friend's copy, its Overwatch game account's. The client takes its own
// status from the own copy's away, busy and appear-offline bools, so all three always go. A friend is listed only
// with a record, is online while the game account is, and is away or busy by the account's bools.
func (p Presence) Records() []any {
	micros := min(max(p.LastOnline, 0), math.MaxInt64/1_000_000) * 1_000_000
	records := []any{Message{
		"+0x0":  jamcodec.ID16(p.AccountLo),
		"+0x10": jamcodec.ID16Hi(0, 0),
		"+0x20": []any{
			setField(fieldBattleTag, stringValue(p.BattleTag)),
			setField(fieldLastOnline, intValue(micros)),
			setField(fieldAway, boolValue(p.Status == StatusAway)),
			setField(fieldBusy, boolValue(p.Status == StatusBusy)),
			setField(fieldAppearOffline, boolValue(p.Own && p.Status == StatusOffline)),
		},
	}}
	if p.Own {
		return records
	}
	fields := []any{
		setField(fieldOnline, boolValue(p.Status != StatusOffline)),
		setField(fieldPlayerID, messageValue(playerID(p.AccountLo))),
	}
	if p.Status != StatusOffline && p.Activity != PresenceNone {
		fields = append(fields, setField(fieldActivity, presenceActivityValue(p.Activity)))
	}
	return append(records, Message{
		"+0x0":  jamcodec.ID16Hi(p.AccountLo^ProAccountBits, GameAccountHigh),
		"+0x10": jamcodec.ID16(p.AccountLo),
		"+0x20": fields,
	})
}

// playerID is the game account's player id: the platform and the account id's high and low halves.
func playerID(accountLo uint64) []byte {
	b := appendVarintField(nil, 1, platformPC)
	b = appendVarintField(b, 2, jamcodec.DefaultHigh)
	return appendVarintField(b, 3, accountLo)
}

func setField(f presenceField, value []byte) Message {
	return Message{"+0x0": opSet, "+0x8": f.key(), "+0x30": value}
}

func (f presenceField) key() []byte {
	b := appendVarintField(nil, protocol.FieldKeyProgram, uint64(f.program))
	b = appendVarintField(b, protocol.FieldKeyGroup, uint64(f.group))
	b = appendVarintField(b, protocol.FieldKeyField, uint64(f.field))
	return appendVarintField(b, protocol.FieldKeyUniqueID, 0)
}

func boolValue(on bool) []byte {
	var v uint64
	if on {
		v = 1
	}
	return appendVarintField(nil, protocol.VariantV1BoolValue, v)
}

func intValue(v int64) []byte { return appendVarintField(nil, protocol.VariantV1IntValue, uint64(v)) }
func stringValue(s string) []byte {
	return appendBytesField(nil, protocol.VariantV1StringValue, []byte(s))
}
func messageValue(m []byte) []byte { return appendBytesField(nil, protocol.VariantV1MessageValue, m) }

func appendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func appendVarintField(b []byte, number int, v uint64) []byte {
	return appendVarint(appendVarint(b, uint64(number)<<3), v)
}

func appendBytesField(b []byte, number int, data []byte) []byte {
	b = appendVarint(appendVarint(b, uint64(number)<<3|2), uint64(len(data)))
	return append(b, data...)
}
