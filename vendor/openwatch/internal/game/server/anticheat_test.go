// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"net"
	"strings"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/messages"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

type securityTestPlayer struct {
	namedPlayer
	name        string
	spawned     bool
	paceRejects int
	taken       []commands.Command
}

func (p *securityTestPlayer) Name() string                       { return p.name }
func (p *securityTestPlayer) Spawned() bool                      { return p.spawned }
func (p *securityTestPlayer) Quanta() int                        { return 16000 }
func (p *securityTestPlayer) TakeCommands(in []commands.Command) { p.taken = append(p.taken, in...) }
func (p *securityTestPlayer) TakePaceRejects() int {
	n := p.paceRejects
	p.paceRejects = 0
	return n
}

func TestSecurityEventFiresImmediatelyOnCheatGroups(t *testing.T) {
	t.Parallel()
	var events []SecurityEvent
	s := &Server{
		conn: &countConn{},
		cfg: Config{
			Log: &linesLog{},
			OnSecurityEvent: func(ev SecurityEvent) {
				events = append(events, ev)
			},
		},
	}
	r := &runner{server: s}
	c := &Client{server: s, runner: r, addr: &net.UDPAddr{}, player: &securityTestPlayer{name: "Suspect"}}
	now := time.Unix(1000, 0)

	// Benign unhandled stats message must NOT emit a security event.
	c.message(25701, jamcodec.Message{"+0x78": uint64(5)}, now)
	if len(events) != 0 {
		t.Fatalf("benign unhandled message emitted security event: %+v", events)
	}

	// All 3 debug/cheat groups (ClientOutCheats=30700, 741EC7B2=42800, 398E145E=42900) must fire immediately.
	for _, id := range []uint32{30700, 42800, 42900} {
		c.message(id, jamcodec.Message{}, now)
	}
	if len(events) != 3 {
		t.Fatalf("got %d cheat_group events, want 3: %+v", len(events), events)
	}
	wantGroups := []string{"ClientOutCheats", "741EC7B2", "398E145E"}
	for i, want := range wantGroups {
		if events[i].Account != "Suspect" || events[i].Kind != "cheat_group" || !strings.Contains(events[i].Detail, want) {
			t.Errorf("event[%d] = %+v, want Account=Suspect Kind=cheat_group Detail containing %s", i, events[i], want)
		}
	}
}

func TestSecurityEventFiresOnSustainedPaceAbuseWithCooldown(t *testing.T) {
	t.Parallel()
	var events []SecurityEvent
	s := &Server{
		conn: &countConn{},
		cfg: Config{
			Log: &linesLog{},
			OnSecurityEvent: func(ev SecurityEvent) {
				events = append(events, ev)
			},
		},
	}
	r := &runner{server: s}
	player := &securityTestPlayer{name: "Speedy", spawned: true}
	c := &Client{server: s, runner: r, addr: &net.UDPAddr{}, player: player}

	t0 := time.Unix(2000, 0)
	// Below threshold (29 rejections in 5s) must NOT fire.
	c.notePaceRejects(15, t0)
	c.notePaceRejects(14, t0.Add(2*time.Second))
	if len(events) != 0 {
		t.Fatalf("below-threshold pace rejects emitted %+v", events)
	}

	// Crossing >= 30 within 5s fires once.
	c.notePaceRejects(1, t0.Add(4*time.Second))
	if len(events) != 1 || events[0].Kind != "pace_abuse" || events[0].Account != "Speedy" {
		t.Fatalf("expected 1 pace_abuse event, got %+v", events)
	}

	// Another burst inside the 30s cooldown must NOT re-emit.
	c.notePaceRejects(40, t0.Add(15*time.Second))
	if len(events) != 1 {
		t.Fatalf("pace_abuse fired inside 30s cooldown: %+v", events)
	}

	// After 30s cooldown expires, a new sustained burst fires again.
	c.notePaceRejects(30, t0.Add(35*time.Second))
	if len(events) != 2 {
		t.Fatalf("expected second pace_abuse after 30s cooldown, got %+v", events)
	}

	// Also verify payloadIn pulls PaceReporter rejections from player automatically.
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Messages = codec
	var w bits.Writer
	w.Bit(false) // no message channel present
	w.Bit(true)  // input record present
	var rec bits.Writer
	rec.Bits(0, 24)    // latency, key flags
	rec.Bits(1, 8)     // 1 command
	rec.Bits(1000, 32) // frame
	rec.Bit(false)     // no throttle
	rec.Signed(0, 16)  // yaw
	rec.Signed(0, 16)  // pitch
	rec.Bits(0, 24)    // buttons
	rec.Bits(0, 8)     // action
	rec.Bits(50, 16)   // extra
	w.Bits(uint64(rec.Len()), 32)
	w.Append(&rec)
	payload, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	player.paceRejects = 35
	c.payloadIn(payload, t0.Add(70*time.Second))
	if len(events) != 3 || events[2].Kind != "pace_abuse" {
		t.Fatalf("payloadIn did not report PaceReporter rejects: events=%+v", events)
	}
}

func TestSecurityEventFiresOnSustainedViewDelaySpoofWithCooldown(t *testing.T) {
	t.Parallel()
	var events []SecurityEvent
	s := &Server{
		conn: &countConn{},
		cfg: Config{
			Log: &linesLog{},
			OnSecurityEvent: func(ev SecurityEvent) {
				events = append(events, ev)
			},
		},
	}
	r := &runner{server: s}
	player := &securityTestPlayer{name: "Rewinder", spawned: true}
	c := &Client{server: s, runner: r, addr: &net.UDPAddr{}, player: player}

	t0 := time.Unix(3000, 0)
	// Establish a 50ms round trip -> viewDelayLimit = 50 + 200 = 250ms.
	c.write(1, []byte{1}, t0)
	c.sampleRoundTrip(2, t0.Add(50*time.Millisecond))
	c.heard = t0.Add(50 * time.Millisecond)
	limit, ok := c.viewDelayLimit()
	if !ok || limit != 250 {
		t.Fatalf("viewDelayLimit = %d (%v), want 250", limit, ok)
	}

	// 1. Mild exceedance (limit + 100ms = 350ms, <= 150ms excess) for 25 ticks must NOT fire (zero FP on jitter).
	for i := uint32(1); i <= 25; i++ {
		c.checkViewDelaySpoof([]commands.Command{{Frame: 1000 + i, Extra: 350, Subframe: commands.NoSubframe}}, 16000, limit, t0.Add(time.Duration(i)*16*time.Millisecond))
	}
	if len(events) != 0 {
		t.Fatalf("mild view delay exceedance fired security event: %+v", events)
	}

	// 2. Overlapping command windows repeating the SAME single spoofed frame 30 times must NOT trigger.
	for i := range 30 {
		c.checkViewDelaySpoof([]commands.Command{{Frame: 2000, Extra: 900, Subframe: commands.NoSubframe}}, 16000, limit, t0.Add(time.Second+time.Duration(i)*16*time.Millisecond))
	}
	if len(events) != 0 {
		t.Fatalf("re-transmitted overlapping single spoofed frame triggered alert: %+v", events)
	}

	// 3. 19 more distinct frames (total 20 in 5s) claiming 900ms (> limit + 150ms = 400ms) MUST fire view_delay_spoof.
	base := t0.Add(2 * time.Second)
	for i := uint32(1); i <= 19; i++ {
		c.checkViewDelaySpoof([]commands.Command{{Frame: 2000 + i, Extra: 900, Subframe: commands.NoSubframe}}, 16000, limit, base.Add(time.Duration(i)*16*time.Millisecond))
	}
	if len(events) != 1 || events[0].Kind != "view_delay_spoof" || events[0].Account != "Rewinder" {
		t.Fatalf("expected 1 view_delay_spoof event, got %+v", events)
	}

	// 4. Another 25 spoofed frames within the 30s cooldown must NOT re-emit.
	for i := uint32(1); i <= 25; i++ {
		c.checkViewDelaySpoof([]commands.Command{{Frame: 3000 + i, Extra: 900, Subframe: commands.NoSubframe}}, 16000, limit, base.Add(10*time.Second+time.Duration(i)*16*time.Millisecond))
	}
	if len(events) != 1 {
		t.Fatalf("view_delay_spoof re-emitted inside 30s cooldown: %+v", events)
	}

	// 5. After 30s cooldown expires, 20 more distinct spoofed frames fire again.
	after := base.Add(35 * time.Second)
	for i := uint32(1); i <= 20; i++ {
		c.checkViewDelaySpoof([]commands.Command{{Frame: 4000 + i, Extra: 900, Subframe: commands.NoSubframe}}, 16000, limit, after.Add(time.Duration(i)*16*time.Millisecond))
	}
	if len(events) != 2 || events[1].Kind != "view_delay_spoof" {
		t.Fatalf("expected second view_delay_spoof after 30s cooldown, got %+v", events)
	}
}
