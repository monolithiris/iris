// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// The bot kit's 0xBA8 n41 scales its three-second wait by the mode's Training Bot Respawn Time Scalar.
func TestATrainingBotRespawnUsesTheModesTrainingBotScalar(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) {
		d.Settings.Rules = map[int]expr.Value{0x6C03: 2.0}
	})
	a.join(1, "Player", 0)
	a.run(1)
	m := a.m
	var victim *bots.Bot
	for _, b := range m.bots {
		if b.Body == guidname.EntityTrainingBot16B && len(b.Graphs()) == 0 {
			victim = b
			break
		}
	}
	if victim == nil {
		t.Fatal("no idle training bot")
	}
	if _, killed := m.combat.KillBotByWorld(victim); !killed || !victim.Dead {
		t.Fatalf("bot %08X did not die", victim.Entity)
	}
	a.run(5.8)
	if !slices.Contains(m.bots, victim) || !victim.Dead {
		t.Fatalf("bot %08X came back before its six-second wait ended", victim.Entity)
	}
	a.run(0.7)
	for _, b := range m.bots {
		if b.NoticeEntity == victim.NoticeEntity && b.Entity != victim.Entity && !b.Dead {
			return
		}
	}
	t.Fatalf("controller %08X did not get a fresh living body after 6.5 s", victim.NoticeEntity)
}

// The Practice Range sets a three-second wait. Only the bot whose kit runs 0xBA8 can respawn.
func TestATrainingBotRespawnsOnlyWhenItsKitAsks(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	a.join(1, "Player", 0)
	a.run(1)
	m := a.m
	if m.respawn != 3 {
		t.Fatalf("the Practice Range respawn time is %v, want 3 s", m.respawn)
	}
	var idle []*bots.Bot
	for _, b := range m.bots {
		if b.Body == guidname.EntityTrainingBot16B && len(b.Graphs()) == 0 {
			idle = append(idle, b)
		}
	}
	if len(idle) < 2 {
		t.Fatalf("%d idle training bots, want at least 2", len(idle))
	}
	control, disabled := idle[0], idle[1]
	spawn, yaw := control.Position, control.Yaw
	for _, b := range []*bots.Bot{control, disabled} {
		g := m.guns[b]
		if g == nil || g.script == nil {
			t.Fatalf("bot %08X has no body script", b.Entity)
		}
		kit := g.script.Comp.Running(0xBA8)
		if kit == nil {
			t.Fatalf("bot %08X does not run its kit 0xBA8", b.Entity)
		}
		if b == disabled && !g.script.Comp.Stop(kit) {
			t.Fatalf("could not stop bot %08X's kit", b.Entity)
		}
		if _, killed := m.combat.KillBotByWorld(b); !killed || !b.Dead {
			t.Fatalf("bot %08X did not die", b.Entity)
		}
	}
	a.run(2.8)
	for _, b := range []*bots.Bot{control, disabled} {
		if !slices.Contains(m.bots, b) || !b.Dead {
			t.Fatalf("bot %08X came back before 3 s", b.Entity)
		}
	}
	a.run(0.7)
	var fresh, withKitStopped *bots.Bot
	for _, b := range m.bots {
		switch b.NoticeEntity {
		case control.NoticeEntity:
			fresh = b
		case disabled.NoticeEntity:
			withKitStopped = b
		}
	}
	if withKitStopped == nil {
		t.Errorf("controller %08X lost its dead bot with the kit stopped", disabled.NoticeEntity)
	} else if withKitStopped != disabled || !withKitStopped.Dead {
		t.Errorf("controller %08X respawned with its kit stopped: old body %08X, current body %08X", disabled.NoticeEntity, disabled.Entity, withKitStopped.Entity)
	}
	if fresh == nil || fresh.Entity == control.Entity || fresh.Dead || slices.Contains(m.bots, control) {
		t.Fatalf("controller %08X did not get a fresh living body after 3.5 s", control.NoticeEntity)
	}
	at := fresh.Position
	if math.Hypot(at[0]-spawn[0], at[2]-spawn[2]) > 0.05 || math.Abs(at[1]-spawn[1]) > 0.05 ||
		math.Abs(math.Remainder(fresh.Yaw-yaw, 65536)) > 1 {
		t.Errorf("the fresh body has position %v and yaw %.1f, want %v and %.1f", at, fresh.Yaw, spawn, yaw)
	}
}

// A respawned training bot plays its respawn clip 0xA000000000039D7 (2.67 s, a drop from 6.66 m over its feet) for as long as the
// state that began it is on. Its centre hard point, which the sight test sees and a slam's ground walk starts from, is placed in
// that clip at its time: within the bot once the drop is over, not 6.66 m up in the clip's first frame (live match F088, a slam
// that landed on such a bot 2.4 s after its respawn hit nothing).
func TestARespawnedBotsCentreHardPointFollowsItsRespawnClip(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	a.join(1, "Player", 0)
	a.run(1)
	m := a.m
	var victim *bots.Bot
	for _, b := range m.bots {
		if b.Body == guidname.EntityTrainingBot16B && len(b.Graphs()) == 0 {
			victim = b
			break
		}
	}
	if victim == nil {
		t.Fatal("no idle training bot")
	}
	if _, killed := m.combat.KillBotByWorld(victim); !killed {
		t.Fatalf("bot %08X did not die", victim.Entity)
	}
	var fresh *bots.Bot
	for range 250 {
		a.run(1.0 / 62.5)
		for _, b := range m.bots {
			if b.NoticeEntity == victim.NoticeEntity && b.Entity != victim.Entity && !b.Dead {
				fresh = b
			}
		}
		if fresh != nil {
			break
		}
	}
	if fresh == nil {
		t.Fatalf("controller %08X got no fresh body", victim.NoticeEntity)
	}
	a.run(1.5)
	pose := m.entityPose(fresh.Entity)
	if pose.alias == 0 || pose.seconds < 1 {
		t.Fatalf("the fresh bot %08X plays no respawn clip 1.5 s after it came back: %+v", fresh.Entity, pose)
	}
	w := searchWorld{m}
	at, ok := w.HardPoint(fresh.Entity, m.deps.Names.Sight().Centre)
	if !ok {
		t.Fatalf("bot %08X has no centre hard point", fresh.Entity)
	}
	f, _ := w.Facts(fresh.Entity)
	if up := at[1] - fresh.Position[1]; up <= 0 || up >= f.Height {
		t.Errorf("%.2f s into clip %X the centre hard point is %.2f m over the bot's feet, want within its %.2f m", pose.seconds, pose.clip, up, f.Height)
	}
}
