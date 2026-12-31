// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

func chaseStep(elapsed int, rate float64) float64 {
	return expr.F32(expr.F32(float64(elapsed)*ms()) * rate)
}

func f32bits(v expr.Value) uint32 { return math.Float32bits(float32(v.(float64))) }

// Catches: the live read of Wrecking Ball's 0x1514 #11839 (ChaseVar n64: from 0 toward the Int 1 at the Float rate 0.5) at frame
// 81880 of playtest 20261108-live_7cc6ed57: the client read 3F178D51, the server 3F178D50. The server stands at start + the way
// of the 1184 ms since the begin (0.592); the client went on from the payload of 16 ms before (its value then and its time,
// which its reader takes as the copy's start and time) by the straight step, one ulp above.
func TestS135AToldValueAndTimeGiveTheLiveRead(t *testing.T) {
	t.Parallel()
	server, _ := clientToward(0.0, 1.0, chaseStep(1184, 0.5))
	if got := f32bits(server); got != 0x3F178D50 {
		t.Fatalf("from the start: %08X, want the server's 3F178D50", got)
	}
	told, _ := clientToward(0.0, 1.0, chaseStep(1168, 0.5))
	client, _ := clientToward(told, 1.0, chaseStep(16, 0.5))
	if got := f32bits(client); got != 0x3F178D51 {
		t.Fatalf("from the payload of ms 1168 (%08X): %08X, want the client's 3F178D51", f32bits(told), got)
	}
}

// Catches: a standing chase's payload carrying its value now and its time. Stock's writer writes +0x240 and the ms
// since +0x250, the setup's start and begin clock for a chase on its arrival timer, so the client's copy reads from the same
// start and time as the server's.
func TestS135AStandingChasesPayloadIsItsStartAndBegin(t *testing.T) {
	t.Parallel()
	c := &chaseVar{timed: true, start: 0.25, cur: 0.5, begun: 100, last: 600, dest: 1.0, rate: 0.5}
	p := c.Payload()
	if p["cur"] != 0.25 || p["last"] != 100 || p["remaining"] != nil {
		t.Fatalf("standing payload %v, want cur 0.25 last 100", p)
	}
	items := c.PayloadItems()
	if items[0].Value != 0.25 || items[1].Value != 100 {
		t.Fatalf("standing items %v", items)
	}
	c.hasDuration, c.durationMS = true, 2000
	if p := c.Payload(); p["remaining"] != 2000 {
		t.Fatalf("standing duration payload %v, want remaining 2000 (the whole duration)", p)
	}
	c.reached, c.cur, c.last = true, 1.0, 2100
	if p := c.Payload(); p["cur"] != 1.0 || p["last"] != 2100 {
		t.Fatalf("arrived payload %v, want the destination at its time", p)
	}
	s := &chaseVar{ticked: true, start: 0.25, cur: 0.5, begun: 100, last: 600}
	if p := s.Payload(); p["cur"] != 0.5 || p["last"] != 600 {
		t.Fatalf("stepped payload %v, want its value and time now", p)
	}
}

// Catches: the client's straight step in the wrong float32 order: (dy*dy + dx*dx) + dz*dz, one Newton step on the inverse root,
// direction d*n, length n*s, arrival when the length is not above step + 1.19e-5, and step*(d*n) + cur.
func TestS135TheClientsStraightStep(t *testing.T) {
	t.Parallel()
	if v, arrived := clientToward(0.0, 1.0, 0.25); arrived || v != 0.25 {
		t.Fatalf("0 -> 1 by 0.25: %v %v", v, arrived)
	}
	if v, arrived := clientToward(1.0, 0.0, 0.25); arrived || v != 0.75 {
		t.Fatalf("1 -> 0 by 0.25: %v %v", v, arrived)
	}
	if v, arrived := clientToward(0.0, 1.0, 1-expr.Epsilon/2); !arrived || v != 1.0 {
		t.Fatalf("within step + 1.19e-5 arrives: %v %v", v, arrived)
	}
	if v, arrived := clientToward(0.5, 0.5, 0.0); !arrived || v != 0.5 {
		t.Fatalf("no way left arrives: %v %v", v, arrived)
	}
	v, arrived := clientToward(expr.Vec3{}, expr.Vec3{X: 3, Y: 4}, 1)
	if want := (expr.Vec3{X: 0.6, Y: 0.8}); arrived || math.Abs(v.(expr.Vec3).X-want.X) > 1e-6 || math.Abs(v.(expr.Vec3).Y-want.Y) > 1e-6 {
		t.Fatalf("vector step %v %v", v, arrived)
	}
	// From 0.36 toward 1 by 0.008: the normalised direction is not exactly 1 and the client's sum differs from cur + step.
	cur := expr.F32(0.36)
	got, _ := clientToward(cur, 1.0, expr.F32(0.008))
	s := expr.F32(expr.F32(1-cur) * expr.F32(1-cur))
	r := expr.F32(1 / math.Sqrt(s))
	n := expr.F32(expr.F32(3-expr.F32(expr.F32(r*r)*s)) * expr.F32(r*0.5))
	if want := expr.F32(expr.F32(expr.F32(0.008)*expr.F32(expr.F32(1-cur)*n)) + cur); got != want {
		t.Fatalf("0.36 -> 1: %v, want %v", got, want)
	}
}

// The payload lists of a chase are the last ones while they say the same, to the bit, and new ones otherwise: snapshots hold the old.
func TestAChasesPayloadListsAreMadeAnewOnlyWhenTheyChange(t *testing.T) {
	t.Parallel()
	c := &chaseVar{ticked: true, reached: true, cur: 0.0, begun: 100, last: 600}
	join, items := c.JoinItems(), c.PayloadItems()
	if again := c.JoinItems(); &again[0] != &join[0] {
		t.Fatal("an unchanged chase made a new join list")
	}
	if again := c.PayloadItems(); &again[0] != &items[0] {
		t.Fatal("an unchanged chase made a new payload list")
	}
	c.cur = math.Copysign(0, -1)
	if again := c.JoinItems(); &again[0] == &join[0] || !math.Signbit(again[0].Value.(float64)) || math.Signbit(join[0].Value.(float64)) {
		t.Fatalf("0 went to -0: list %v, the old one %v", again, join)
	}
	c.cur, c.hasDuration, c.durationMS = expr.Vec3{X: 1}, true, 2000
	if got := c.JoinItems(); got[0].Value != (expr.Vec3{X: 1}) || got[2].Value != 2000 {
		t.Fatalf("join list %v", got)
	}
	c.last++
	if got := c.PayloadItems(); got[1].Value != 601 || items[1].Value != 600 {
		t.Fatalf("payload list %v, the old one %v", got, items)
	}
}
