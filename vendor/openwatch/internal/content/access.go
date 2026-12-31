// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package content builds everything the lobby sends to the client, from a profile and the client's data.
//
// A message is a protocol group CRC, a message id and a value. The session maps the CRC to the wire index
// the client announced and encodes the value with the client's schema. The keys of a value are the field
// offsets inside the client's message struct ("+0x78"), as listed in data/schemas_174.json.
//
// Values are jamcodec.Message trees of Go integers, floats, strings, bools and byte slices, which the codec
// writes.
//
// Files: access.go (Message accessors and the malformed-data guard), clock.go (server date arithmetic) and
// content.go (the builders wired together and the login) are the shared part. Every other file is one screen or
// one message family: arcade, career, celebrations, collection (with ownership, loadout, progression), identity,
// leaderboard, menu, menuhero, passes, player, presence, queue and ranked.
package content

import (
	"fmt"

	"openwatch/internal/guid"
	"openwatch/internal/jamcodec"
)

// Message is a value as the codec takes it.
type Message = jamcodec.Message

// Msg is one message to send: its protocol group, id and value.
type Msg struct {
	CRC   uint32
	ID    uint32
	Value Message
}

// malformed is the panic value of the accessors below. A shape that is not what the builders expect means a
// damaged data file or a bug; constructors turn the panic into an error with guard.
type malformed string

// guard turns a malformed-data panic into an error. Use it as `defer guard(&err)`.
func guard(err *error) {
	if r := recover(); r != nil {
		m, ok := r.(malformed)
		if !ok {
			panic(r)
		}
		*err = fmt.Errorf("content: %s", string(m))
	}
}

func bad(format string, args ...any) { panic(malformed(fmt.Sprintf(format, args...))) }

// msg reads a nested Message.
func msg(v any, what string) Message {
	m, ok := v.(Message)
	if !ok {
		bad("%s is %T, not a message", what, v)
	}
	return m
}

// list reads a list.
func list(v any, what string) []any {
	l, ok := v.([]any)
	if !ok {
		bad("%s is %T, not a list", what, v)
	}
	return l
}

// u64 reads an unsigned number: a json.Number or a Go integer.
func u64(v any, what string) uint64 {
	n, ok := jamcodec.Uint(v)
	if !ok {
		bad("%s is %v (%T), not an unsigned number", what, v, v)
	}
	return n
}

// i64 reads a signed number.
func i64(v any, what string) int64 {
	n, ok := jamcodec.Int(v)
	if !ok {
		bad("%s is %v (%T), not a number", what, v, v)
	}
	return n
}

// ordered is a map that remembers the order its keys were first set in, like a Python dict. Lists the
// client receives are built by walking such maps, so the order is part of the message.
type ordered[K comparable, V any] struct {
	keys []K
	m    map[K]V
}

func newOrdered[K comparable, V any]() *ordered[K, V] { return &ordered[K, V]{m: map[K]V{}} }

// set stores a value; a key that exists keeps its place.
func (o *ordered[K, V]) set(k K, v V) {
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.m[k] = v
}

func (o *ordered[K, V]) get(k K) (V, bool) {
	v, ok := o.m[k]
	return v, ok
}

func (o *ordered[K, V]) has(k K) bool {
	_, ok := o.m[k]
	return ok
}

// guidText formats a GUID the way the profile stores it.
func guidText(id uint64) string { return guid.Format(id) }

// parseGUID reads GUID text with any base prefix.
func parseGUID(v any) (uint64, error) {
	switch x := v.(type) {
	case string:
		return guid.ParseLoose(x)
	}
	if n, ok := jamcodec.Uint(v); ok {
		return n, nil
	}
	return 0, fmt.Errorf("content: %v is not a GUID", v)
}
