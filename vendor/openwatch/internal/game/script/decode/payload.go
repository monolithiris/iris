// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package decode

import (
	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
)

// Payload is a state's payload as the encoder's values: see Meaning.
type Payload = map[string]any

// PayloadParams say how one state payload is read: its codec class, the frame it sits in (the absolute time of the
// frame and its tick length in ms), whether the reader is the owner (H) or a full frame is read, and the client's
// instance table (id -> graph index) for the linked-state field.
type PayloadParams struct {
	Class     string
	FrameTime int
	FrameMS   int
	Owner     bool
	Full      bool
	Graphs    map[int]int
	base      int // the bit the frame payload starts at, for crash positions; set by the chunk reader
}

// ReadPayload reads a state's payload as the client does: by the codec table (its property block, then its class
// reader), shown as the values the encoder takes (statescript WritePayload).
func (d *Decoder) ReadPayload(r *bits.Reader, p PayloadParams) (Payload, error) {
	item := d.Codecs.Codec(p.Class)
	if item == nil {
		return nil, errf("no codec for the state class %s", p.Class)
	}
	if !item.Verified() {
		return nil, errf("the payload of %s is not read to the end in the client code (%s)", p.Class, item.Status)
	}
	fields, err := codecs.Read(r, item.Layout, p.Owner, p.Full,
		func(rr *bits.Reader) (any, error) {
			return d.link(&reader{Reader: rr, base: p.base}, p.Owner, p.Graphs)
		},
		func(rr *bits.Reader) (any, error) { return ReadValue(rr) })
	if err != nil {
		return nil, err
	}
	return meaning(item.Codec, fields, p.FrameTime, p.FrameMS), nil
}

func fint(f codecs.Fields, key string) int {
	switch x := f[key].(type) {
	case int:
		return x
	case uint64:
		return int(x)
	}
	return 0
}

func ffloat(f codecs.Fields, key string) float64 {
	v, _ := f[key].(float64)
	return v
}

func fbool(f codecs.Fields, key string) bool {
	switch x := f[key].(type) {
	case bool:
		return x
	case int:
		return x != 0
	case uint64:
		return x != 0
	}
	return false
}

func has(f codecs.Fields, key string) bool { _, ok := f[key]; return ok }

// intOr is the field as an int, def when it was not read.
func intOr(f codecs.Fields, key string, def int) int {
	if !has(f, key) {
		return def
	}
	return fint(f, key)
}

// meaningFunc fills out from the fields of one codec's payload.
type meaningFunc func(out Payload, f codecs.Fields, frameTime, frameMS int)

// payloadMeanings is read-only: the meaning of each codec's fields. A codec not listed (nor "none" or "link") passes its
// fields through unchanged, except "link".
var payloadMeanings = map[string]meaningFunc{
	"switch":    meaningSwitch,
	"stack":     meaningStack,
	"button":    meaningLinked,
	"counter2":  meaningLinked,
	"frames":    meaningLinked,
	"subscript": meaningLinked,
	"volley":    meaningVolley,
	"anim":      meaningAnim,
	"chase":     meaningChase,
	"ability":   meaningAbility,
	"targets":   meaningTargets,
	"message":   meaningMessage,
	"send":      meaningSend,
	"hits":      meaningHits,
	"flags13":   meaningFlags13,
	"pulser":    meaningPulser,
	"none":      func(Payload, codecs.Fields, int, int) {},
	"link":      func(Payload, codecs.Fields, int, int) {},
}

// meaning is the fields of a payload as the encoder's values: times relative to 16 * CmFD made absolute, optional
// parts filled with what the client uses for them.
func meaning(name string, f codecs.Fields, frameTime, frameMS int) Payload {
	out := Payload{}
	if f["link"] != nil {
		out["link"] = f["link"]
	}
	if read, ok := payloadMeanings[name]; ok {
		read(out, f, frameTime, frameMS)
		return out
	}
	for key, value := range f {
		if key != "link" {
			out[key] = value
		}
	}
	return out
}

func meaningSwitch(out Payload, f codecs.Fields, _, _ int) { out["current"] = fbool(f, "current") }

func meaningStack(out Payload, f codecs.Fields, _, _ int) {
	if has(f, "top") {
		out["top"], out["under"] = fbool(f, "top"), fbool(f, "under")
	}
}

// meaningLinked is the payloads that carry a counter, a target or a child.
func meaningLinked(out Payload, f codecs.Fields, _, _ int) {
	for _, key := range []string{"counter", "target", "child"} {
		if has(f, key) {
			out[key] = f[key]
		}
	}
}

func meaningVolley(out Payload, f codecs.Fields, frameTime, _ int) {
	out["offset"], out["volleys"], out["counter"] = intOr(f, "offset", 0), intOr(f, "volleys", 1), fint(f, "counter")
	if has(f, "t1") {
		out["start"] = frameTime - fint(f, "t1")
	}
	if has(f, "subindex") {
		out["subindex"] = fint(f, "subindex")
	}
}

func meaningAnim(out Payload, f codecs.Fields, _, _ int) {
	out["counter"] = fint(f, "counter")
	if fbool(f, "has_time") {
		out["clip"] = true
		out["time"] = 0
		if fbool(f, "time_set") {
			out["time"] = intOr(f, "time", 0)
		}
	}
}

func meaningChase(out Payload, f codecs.Fields, frameTime, frameMS int) {
	var cur any
	if fbool(f, "vector") {
		cur = expr.Vec3{X: ffloat(f, "x"), Y: ffloat(f, "y"), Z: ffloat(f, "z")}
	} else {
		cur = ffloat(f, "x")
	}
	var last any
	if fbool(f, "has_last") {
		last = frameTime + frameMS - fint(f, "t")
	}
	var remaining any
	if has(f, "remaining") {
		remaining = fint(f, "remaining")
	}
	out["cur"], out["reached"], out["remaining"], out["last"] = cur, fbool(f, "reached"), remaining, last
}

func meaningAbility(out Payload, f codecs.Fields, frameTime, frameMS int) {
	out["flags"] = fint(f, "flags")
	out["cur"], out["rate"] = 0.0, 1.0
	if has(f, "cur") {
		out["cur"] = ffloat(f, "cur")
	}
	if has(f, "rate") {
		out["rate"] = ffloat(f, "rate")
	}
	if fbool(f, "has_cur") {
		out["last"] = frameTime + frameMS - fint(f, "t")
	}
}

func meaningTargets(out Payload, f codecs.Fields, _, _ int) {
	if !fbool(f, "has_list") {
		return
	}
	items, _ := f["targets"].([]codecs.Fields)
	targets := make([]any, len(items))
	for i, item := range items {
		targets[i] = [2]int{fint(item, "entity"), fint(item, "age")}
	}
	out["targets"] = targets
}

func meaningMessage(out Payload, f codecs.Fields, _, _ int) {
	var sender any
	if fbool(f, "has_sender") {
		base := senderBase
		if fbool(f, "sender_kind") {
			base = senderKindBase
		}
		sender = base | fint(f, "sender")
	}
	out["sender"], out["stacked"] = sender, fbool(f, "stacked")
}

func meaningSend(out Payload, f codecs.Fields, _, _ int) {
	if fbool(f, "has_reply") {
		out["reply"] = f["reply"]
	}
}

func meaningHits(out Payload, f codecs.Fields, _, _ int) {
	items, _ := f["hits"].([]codecs.Fields)
	hits := make([]any, len(items))
	for i, item := range items {
		hits[i] = []any{item["value"], fint(item, "entity"), intOr(item, "extra", 0), fint(item, "w"), fbool(item, "a"), fbool(item, "b")}
	}
	out["hits"], out["flag"] = hits, fbool(f, "flag")
}

func meaningFlags13(out Payload, f codecs.Fields, _, _ int) {
	out["value"] = fint(f, "low") | intOr(f, "high", 0)<<6
}

func meaningPulser(out Payload, f codecs.Fields, _, _ int) {
	out["fresh"], out["count"] = fbool(f, "fresh"), fint(f, "count")
}
