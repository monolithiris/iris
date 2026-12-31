// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"math"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// WritePayload is a state's payload in an owner frame (H = 1, a delta). frameTime is 16 * CmFD: the client takes the
// volley's and a start state's begin and the chase's and ability's last tick relative to it.
func (e *Encoder) WritePayload(out *bits.Writer, class string, p Payload, frameTime, frameMS int) error {
	return e.writePayloadOf(out, e.Family(class), class, p, frameTime, frameMS)
}

// writePayloadOf is WritePayload with the class's family in hand (FamilyOfNode).
func (e *Encoder) writePayloadOf(out *bits.Writer, kind, class string, p Payload, frameTime, frameMS int) error {
	switch kind {
	case "switch":
		out.Bit(getBool(p, "current"))
	case "stack":
		out.Bit(getBool(p, "top"))
		out.Bit(getBool(p, "under"))
	case "button":
		out.Bits(uint64(getInt(p, "counter", 0)&15), 4)
	case "volley":
		writeVolley(out, p, frameTime)
	case "anim":
		out.Bit(false) // no linked state
		out.Bits(uint64(getInt(p, "counter", 0)&7), 3)
		writeAnimTime(out, p)
	case "chase":
		writeChase(out, p, frameTime+frameMS)
	case "ability":
		writeAbility(out, p, frameTime+frameMS)
	case "targets": // TrackTargets: the list, each (32-bit entity, var_b age); an empty one when none
		list := targetList(p)
		out.Bit(true)
		out.WU16(uint64(len(list)))
		for _, t := range list {
			out.Bits(uint64(uint32(t[0])), 32)
			out.VarB(uint64(max(0, t[1])))
		}
	case "subscript":
		out.WU16(uint64(getInt(p, "child", 0)))
		out.Bit(getBool(p, "keep")) // node +0x1ca = m_continueSubScriptAfterStateEnds
	case "message":
		out.Bit(false) // no sender
		out.Bit(getBool(p, "stacked"))
	case "send", "link":
		out.Bit(false)
	case "hits":
		if item := e.Codecs.Codec(class); item != nil && item.Verified() {
			return e.writeLayout(out, class, hitFields(p), true, false)
		}
		out.WU16(0) // no codec: the empty list
		out.Bit(getBool(p, "flag"))
	case "flags13":
		value := getInt(p, "value", 0)
		out.Bits(uint64(value&63), 6)
		out.Bit(value>>6 != 0)
		if value>>6 != 0 {
			out.Bits(uint64(value>>6&127), 7)
		}
	case "frames":
		out.Bits(uint64(getInt(p, "target", 0))&0xFFFFFFFF, 32)
	case "counter2": // Effect: the activation counter & 3
		out.Bits(uint64(getInt(p, "counter", 0)&3), 2)
	case "pulser": // ClientOnlyPulser
		out.Bit(getBool(p, "fresh"))
		out.Bits(uint64(getInt(p, "count", 0)&0xFF), 8)
	case "unknown":
		return errf("no payload writer for %s", class)
	default:
		if byLayout(kind) {
			return e.writeLayout(out, class, layoutFields(kind, p, frameTime), true, false)
		}
	}
	return out.Err()
}

// layoutFields is the payload of a codec written by its layout as the layout's fields: a payload names its values by
// the layout's own fields, and a field it does not give is 0. Two come by other names: start, the state's begin, goes as
// t = 16 * CmFD - start, and due, the
// time a rewind or a teleport finishes, as the block field 0007BF47.
func layoutFields(kind string, p Payload, frameTime int) codecs.Fields {
	fields := codecs.Fields{}
	for name, value := range p {
		if entity, ok := value.(expr.Entity); ok {
			value = int(entity.ID)
		}
		fields[name] = value
	}
	switch kind {
	case "start":
		fields["t"] = frameTime - getInt(p, "start", frameTime)
	case "time16+s64", "two_vectors+s64":
		if due, ok := p["due"]; ok {
			fields[stuname.M_finalTime] = due
		}
		if kind == "two_vectors+s64" {
			// the teleport's points: the destination (+0x1d0) then the path start (+0x1c0), six floats
			dest, okDest := p["dest"].(expr.Vec3)
			from, okFrom := p["from"].(expr.Vec3)
			if okDest || okFrom {
				v := make([]codecs.Fields, 0, 6)
				for _, x := range []float64{dest.X, dest.Y, dest.Z, from.X, from.Y, from.Z} {
					v = append(v, codecs.Fields{"x": x})
				}
				fields["v"] = v
				delete(fields, "dest")
				delete(fields, "from")
			}
		}
	case "861D9015":
		for _, key := range []string{"v2", "v3", "v4"} {
			if f, ok := fields[key].(float64); ok {
				fields[key] = int(math.Float32bits(float32(f)))
			}
		}
	}
	return fields
}

// writeLayout writes fields by the class's codec layout; the linked state is always none.
func (e *Encoder) writeLayout(out *bits.Writer, class string, fields codecs.Fields, owner, full bool) error {
	item := e.Codecs.Codec(class)
	if item == nil || !item.Verified() {
		return errf("no verified codec for %s", class)
	}
	return codecs.Write(out, item.Layout, fields, owner, full, nil, func(w *bits.Writer, v any) error { return WriteValue(w, v) })
}

// writeVolley is t1 = 16 * CmFD - start (the client sets start = 16 * CmFD - t1), then the time offset and re-volley
// index (b), the volley counter (c, 1 when not sent) and the activation counter (q, 6 bits).
func writeVolley(out *bits.Writer, p Payload, frameTime int) {
	writeSignedVar(out, frameTime-getInt(p, "start", frameTime))
	if offset := getInt(p, "offset", 0); offset != 0 {
		out.Bit(true)
		writeSignedVar(out, offset)
		out.WU16(uint64(getInt(p, "subindex", 0)))
	} else {
		out.Bit(false)
	}
	volleys := getInt(p, "volleys", 1) & 0xFF
	if volleys == 1 {
		out.Bit(false)
	} else {
		out.Bit(true)
		out.WU16(uint64(volleys))
	}
	out.Bits(uint64(getInt(p, "counter", 0)&63), 6)
}

func writeChase(out *bits.Writer, p Payload, nextFrameTime int) {
	var parts []float64
	vec, vector := p["cur"].(expr.Vec3)
	if vector {
		parts = []float64{vec.X, vec.Y, vec.Z}
	} else {
		parts = []float64{getFloat(p, "cur", 0.0)}
	}
	remaining, hasRemaining := p["remaining"].(int)
	out.Bit(vector)
	out.Bit(hasRemaining)
	out.Bit(getBool(p, "reached"))
	for _, part := range parts {
		out.Bits(uint64(f32bits(part)), 32)
	}
	if hasRemaining {
		if remaining >= 1<<16 {
			out.Bit(true)
			out.Bits(uint64(remaining)&0xFFFFFFFF, 32)
		} else {
			out.Bit(false)
			out.Bits(uint64(max(0, remaining)), 16)
		}
	}
	last, hasLast := p["last"].(int)
	writeLast(out, last, hasLast, nextFrameTime)
}

func writeAbility(out *bits.Writer, p Payload, nextFrameTime int) {
	out.Bits(uint64(getInt(p, "flags", 0)&0xFF), 8)
	out.Bit(false) // no linked state
	cur := getFloat(p, "cur", 0.0)
	if cur <= 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.Bits(uint64(f32bits(cur)), 32)
	rate := getFloat(p, "rate", 1.0)
	out.Bit(rate != 1.0)
	if rate != 1.0 {
		out.Bits(uint64(f32bits(rate)), 32)
	}
	out.VarB(uint64(max(0, nextFrameTime-getInt(p, "last", nextFrameTime))))
}

// hitFields is the payload of a hit-list class (STUStatescriptStateForEachValue, STUStatescriptStateForEachTarget, STUStatescriptStateForEachIndex, STUStatescriptStateForEach: u16 count, per
// entry the tagged value, the entity id, for a valid entity the var_b extra, a u16 and two bits, then a trailing flag; the
// client's writer, its reader) as the layout's fields. p["hits"] lists the entries as the
// reader gives them back: []any{value, entity, extra, w, a, b}. The client writes an entry whose extra (the counter of
// the instance the entry runs, entry +28) is 0 with the null entity and no extra, and so does this.
// A payload with no list is the empty one.
func hitFields(p Payload) codecs.Fields {
	items, _ := p["hits"].([]any)
	hits := make([]codecs.Fields, 0, len(items))
	for _, item := range items {
		parts, ok := item.([]any)
		if !ok || len(parts) != 6 {
			continue
		}
		entry := Payload{"entity": parts[1], "extra": parts[2], "w": parts[3], "a": parts[4], "b": parts[5]}
		entity, extra := getInt(entry, "entity", 0), getInt(entry, "extra", 0)
		if entity == 0 || entity&0x1FFFFFFF == 0x1FFFFFFF || extra&0xFFFF == 0 {
			entity, extra = 0, 0
		}
		hits = append(hits, codecs.Fields{
			"value": parts[0], "entity": entity, "extra": extra & 0xFFFF, "w": getInt(entry, "w", 0) & 0xFFFF,
			"a": getBool(entry, "a"), "b": getBool(entry, "b"),
		})
	}
	return codecs.Fields{"n": len(hits), "hits": hits, "flag": getBool(p, "flag")}
}

// targetList is a TrackTargets payload's list: (entity, age) pairs.
func targetList(p Payload) [][2]int {
	items, _ := p["targets"].([]any)
	var out [][2]int
	for _, item := range items {
		if pair, ok := item.([2]int); ok {
			out = append(out, pair)
		}
	}
	return out
}

// writeLast is a last tick as t, with lastTick = 16 * (CmFD + 1) - t on the client.
func writeLast(out *bits.Writer, last int, has bool, nextFrameTime int) {
	if !has || nextFrameTime-last < 0 {
		out.Bit(false)
		return
	}
	out.Bit(true)
	out.VarB(uint64(nextFrameTime - last))
}

// remoteFields is a state's payload (the VM's values, as WritePayload takes them) as the codec layout's fields of an
// H = 0 frame, in fields (empty) when they are flat. The frame has no CmFD; the times it carries are a playing clip's and a timed chase's last,
// relative to frameEnd (the end of the frame the entity's component last ran, 0 for not known): the reader puts last =
// (its component's frame + 1) * frame ms - t back and sets the copy timed, so the copy runs from that
// frame as the server's from its own.
func (e *Encoder) remoteFields(class string, p Payload, frameEnd int, fields codecs.Fields) (codecs.Fields, error) {
	kind := e.Family(class)
	switch kind {
	case "volley":
		volleys := getInt(p, "volleys", 1) & 0xFF
		fields["has_volleys"], fields["volleys"], fields["counter"] = volleys != 1, volleys, getInt(p, "counter", 0)&63
		return fields, nil
	case "anim":
		time := getInt(p, "time", 0)
		if since, ok := p["since"].(int); ok && frameEnd > 0 { // a clip's begin (anim.JoinItems); the clock stands 1 ms before the end of a frame that ran (Component.RunFrame)
			time = frameEnd - 1 - since
		}
		fields["counter"], fields["has_time"], fields["time_set"], fields["time"] = getInt(p, "counter", 0)&7, getBool(p, "clip"), time > 0, max(0, time)
		return fields, nil
	case "chase":
		remaining, hasRemaining := p["remaining"].(int)
		vec, vector := p["cur"].(expr.Vec3)
		fields["vector"], fields["reached"], fields["has_remaining"] = vector, getBool(p, "reached"), hasRemaining
		if vector {
			fields["x"], fields["y"], fields["z"] = vec.X, vec.Y, vec.Z
		} else {
			fields["x"] = getFloat(p, "cur", 0.0)
		}
		if hasRemaining {
			fields["big"] = remaining >= 1<<16
			fields["remaining"] = max(0, remaining) & 0xFFFFFFFF
		}
		if last, ok := p["last"].(int); ok && getBool(p, "timed") && frameEnd > 0 && last <= frameEnd {
			fields["has_last"], fields["t"] = true, frameEnd-last
		}
		return fields, nil
	case "ability":
		cur := getFloat(p, "cur", 0.0)
		fields["flags"], fields["has_cur"] = getInt(p, "flags", 0)&0xFF, cur > 0
		if cur > 0 {
			rate := getFloat(p, "rate", 1.0)
			fields["cur"], fields["has_rate"], fields["rate"], fields["t"] = cur, rate != 1.0, rate, 0
		}
		return fields, nil
	case "switch":
		fields["current"] = getBool(p, "current")
		return fields, nil
	case "button", "counter2":
		fields["counter"] = getInt(p, "counter", 0)
		return fields, nil
	case "message":
		fields["stacked"] = getBool(p, "stacked")
		return fields, nil
	case "pulser":
		fields["fresh"], fields["count"] = getBool(p, "fresh"), getInt(p, "count", 0)&0xFF
		return fields, nil
	case "hits":
		return hitFields(p), nil
	case "flags13":
		fields["value"] = getInt(p, "value", 0)
		return fields, nil
	case "frames":
		for k, v := range p {
			fields[k] = v
		}
		return fields, nil
	case "targets": // a state that searched sends its list; one that never did, none
		if !getBool(p, "listed") {
			return fields, nil
		}
		list := targetList(p)
		items := make([]codecs.Fields, len(list))
		for i, t := range list {
			items[i] = codecs.Fields{"entity": int(uint32(t[0])), "age": max(0, t[1])}
		}
		return codecs.Fields{"has_list": true, "n": len(items), "targets": items}, nil
	case "none", "stack", "send", "link", "subscript":
		return fields, nil
	}
	if byLayout(kind) {
		return layoutFields(kind, p, 0), nil // no time relative to the frame is in an H = 0 layout
	}
	return nil, errf("no H=0 payload for %s", class)
}

// writeRemotePayload writes a payload of an H = 0 frame by the class's codec layout.
func (e *Encoder) writeRemotePayload(out *bits.Writer, class string, p Payload, full bool, frameEnd int) error {
	item := e.Codecs.Codec(class)
	if item == nil || !item.Verified() {
		return errf("no verified codec for %s", class)
	}
	room := remoteRoom.Get().(codecs.Fields)
	defer func() { clear(room); remoteRoom.Put(room) }()
	fields, err := e.remoteFields(class, p, frameEnd, room)
	if err != nil {
		return err
	}
	return codecs.Write(out, item.Layout, fields, false, full, nil, func(w *bits.Writer, v any) error { return WriteValue(w, v) })
}

// remoteRoom are empty field maps for writeRemotePayload: codecs.Write only reads them. MEASURED 2026-12-19, e2e TestPerfFight
// at 60 s, a new map a payload was some 60 MB of the fight's allocation.
var remoteRoom = sync.Pool{New: func() any { return codecs.Fields{} }}

// writeAnimTime is an anim's clip time as the client's writer sends it: a bit for a playing clip, then
// a bit for a time above 0 and the time (ms since the clip began) as var_b, after commit 5daa1767.
func writeAnimTime(out *bits.Writer, p Payload) {
	if !getBool(p, "clip") {
		out.Bit(false)
		return
	}
	out.Bit(true)
	time := getInt(p, "time", 0)
	out.Bit(time > 0)
	if time > 0 {
		out.VarB(uint64(time))
	}
}
