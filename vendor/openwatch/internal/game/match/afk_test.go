// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

func sentMessagesOf(box *testBox, id uint32) []jamcodec.Message {
	var out []jamcodec.Message
	for _, m := range box.sent {
		if m.id == id {
			out = append(out, m.value)
		}
	}
	return out
}

func advanceMatch(a *bench, seconds float64, perTick func()) {
	ticks := int(seconds / 0.016)
	for i := 0; i < ticks; i++ {
		if perTick != nil {
			perTick()
		}
		a.step()
	}
}

func TestAFKIdleWarningAndBootWithInputReset(t *testing.T) {
	a := newBenchCard(t, catalog.GameMap{
		MapGUID:   guidname.MapKingsRow,
		ModeGUID:  guidname.ModeAssault,
		Name:      "King's Row",
		TeamSizes: [2]int{6, 6},
	}, 0, func(d *Deps) { d.Settings.NoAFK = false })

	var booted []string
	a.m.ReportBoots(func(p server.Player, reason string) {
		booted = append(booted, p.Name()+":"+reason)
		a.m.Leave(p, reason)
	})

	p1 := a.join(1, "IdleOne", 0)
	p2 := a.join(2, "Defender", 1)
	a.spawn(p1)
	a.spawn(p2)

	// Force Match playing phase cleanly after spawn/setup and keep the mode phase timer alive.
	a.m.assembleEnds.Set(a.now)
	a.m.assembled = true
	a.m.phase = combat.PhasePlaying
	keepPlaying := func() {
		if a.m.modePlay.mode != nil {
			if left, ok := a.m.modePlay.mode.Seconds(); ok && left < 120 {
				_, _ = a.m.SetRemainingTime(p1, 300)
			}
		}
	}

	// Neutral filler commands must NOT reset idle timer: after 32s, both should see AFKWarningID=true.
	advanceMatch(a, 32, keepPlaying)
	warns1 := sentMessagesOf(a.boxes[p1], messages.AFKWarningID)
	if len(warns1) == 0 || warns1[len(warns1)-1]["+0x78"] != true {
		t.Fatalf("after 32s idle, warnings for p1 = %+v, want active true", warns1)
	}

	// Genuine movement input on p1 clears its warning, while p2 also moves so only idle reset is tested here.
	for _, p := range []*Player{p1, p2} {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Forward: 127, Subframe: commands.NoSubframe}})
	}
	a.step()
	warns1 = sentMessagesOf(a.boxes[p1], messages.AFKWarningID)
	if len(warns1) == 0 || warns1[len(warns1)-1]["+0x78"] != false {
		t.Fatalf("after active input, warnings for p1 = %+v, want final active=false", warns1)
	}
	if len(booted) != 0 {
		t.Fatalf("unexpected boot after input reset: %v", booted)
	}

	// Let p1 sit completely idle past 45s while p2 stays active via movement+combat reset.
	advanceMatch(a, 46, func() {
		keepPlaying()
		a.m.afkCombatActivity(p2)
	})
	if len(booted) != 1 || !p1.gone || p2.gone {
		t.Fatalf("booted = %v, p1.gone=%v p2.gone=%v phase=%v over=%v now=%.2f p1.afk=%+v settings=%+v; want only p1 booted",
			booted, p1.gone, p2.gone, a.m.phase, a.m.over(), a.m.now, p1.afk, a.m.afk.settings)
	}
	if !slices.Contains(a.boxes[p1].reliable, messages.AFKWarningID) {
		t.Fatalf("expected AFKWarningID sent to booted player")
	}
}

func TestAFKClientAndScriptPausesAndSettings(t *testing.T) {
	a := newBenchCard(t, catalog.GameMap{
		MapGUID:   guidname.MapKingsRow,
		ModeGUID:  guidname.ModeDeathmatch,
		Name:      "King's Row DM",
		TeamSizes: [2]int{8, 0},
	}, 0, func(d *Deps) { d.Settings.NoAFK = false })

	var booted []*Player
	a.m.ReportBoots(func(p server.Player, reason string) {
		booted = append(booted, p.(*Player))
		a.m.Leave(p, reason)
	})

	p1 := a.join(1, "PausedClient", 0)
	p2 := a.join(2, "ActiveFiring", 0)
	a.spawn(p1)
	a.spawn(p2)
	a.m.assembleEnds.Set(a.now)
	a.m.assembled = true
	a.m.phase = combat.PhasePlaying

	// Advance Deathmatch's own CASC graph (0x0F73) through pre-match phases into its active AFKSettings state.
	var gotCfg nodes.AFKSettings
	var ok bool
	for i := 0; i < 62*20; i++ {
		if a.m.modePlay.mode != nil {
			if left, has := a.m.modePlay.mode.Seconds(); has && left > 0.2 {
				_, _ = a.m.SetRemainingTime(p1, 0.1)
			}
		}
		a.step()
		if gotCfg, ok = a.m.activeAFKSettings(); ok {
			break
		}
	}
	if !ok || !gotCfg.CombatEnabled || !gotCfg.HasCombatTimeout || gotCfg.CombatTimeout != 120 || gotCfg.CombatMinParticipants != 2 || !gotCfg.CombatNoXPOnly {
		t.Fatalf("Deathmatch 0x0F73 AFKSettings = %+v (ok=%v), want 120s no-XP combat AFK with minParticipants=2", gotCfg, ok)
	}
	a.m.assembleEnds.Set(a.now)
	a.m.assembled = true
	a.m.phase = combat.PhasePlaying
	_, _ = a.m.SetRemainingTime(p1, 300)

	keepMode := func() {
		if a.m.modePlay.mode != nil {
			if left, has := a.m.modePlay.mode.Seconds(); has && left < 120 {
				_, _ = a.m.SetRemainingTime(p1, 300)
			}
		}
	}

	// Override cleanly via a custom/mode AFKSettings state pushed on top (60s combat timeout).
	key := &runtime.State{}
	w := afkWorld{a.m}
	w.SetAFKSettings(key, nodes.AFKSettings{
		EnableAFK:             true,
		CombatEnabled:         true,
		HasCombatTimeout:      true,
		CombatTimeout:         60,
		CombatMinParticipants: 2,
		InActiveCombat:        true,
	}, true)

	// Send 21627 pause heartbeats for p1 for 70 seconds while keeping p2 alive via movement + ResetAFKTimer.
	for i := 0; i < 7; i++ {
		a.m.PauseAFK(p1, 15)
		advanceMatch(a, 10, func() {
			keepMode()
			p2.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Forward: 127, Subframe: commands.NoSubframe}})
			w.ResetAFKTimer(p2.entity)
		})
	}
	if p1.gone || p2.gone || len(booted) != 0 {
		t.Fatalf("players should not be booted while paused/reset: booted=%d p1.gone=%v p2.gone=%v", len(booted), p1.gone, p2.gone)
	}

	// Wait out remaining pause + 60s combat AFK timeout with only movement (no combat activity) on p2 -> p2 boots by combat AFK.
	advanceMatch(a, 62, func() {
		keepMode()
		a.m.PauseAFK(p1, 15)
		p2.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Yaw: a.tick % 50, Subframe: commands.NoSubframe}})
	})
	if !p2.gone || p1.gone {
		t.Fatalf("after 62s moving without combat, want p2 booted and p1 paused: p1.gone=%v p2.gone=%v phase=%v over=%v now=%.2f p2.afk=%+v settings=%+v",
			p1.gone, p2.gone, a.m.phase, a.m.over(), a.m.now, p2.afk, a.m.afk.settings)
	}
}

func TestAFKScriptWarnAndExemptModes(t *testing.T) {
	// Script ShowAFKWarning and BootPlayer send 20317 and Leave.
	a := newBenchCard(t, catalog.GameMap{
		MapGUID:   guidname.MapKingsRow,
		ModeGUID:  guidname.ModeAssault,
		Name:      "King's Row",
		TeamSizes: [2]int{6, 6},
	}, 0, func(d *Deps) { d.Settings.NoAFK = false })

	p := a.join(1, "ScriptTarget", 0)
	a.spawn(p)
	w := afkWorld{a.m}
	w.AFKWarn(p.entity, true, 15)
	w.AFKWarn(p.entity, false, 0)
	msgs := sentMessagesOf(a.boxes[p], messages.AFKWarningID)
	if len(msgs) != 2 || msgs[0]["+0x78"] != true || msgs[1]["+0x78"] != false {
		t.Fatalf("script AFKWarningID sequence = %+v, want [true false]", msgs)
	}
	w.BootPlayer(p.entity, 0)
	if !p.gone {
		t.Fatalf("script BootPlayer did not boot player when NoAFK=false")
	}

	// Practice Range and spectators must remain exempt from inactivity kicks.
	pr := newBenchCard(t, practice([2]int{6, 0}), 0, func(d *Deps) { d.Settings.NoAFK = false })
	prPlayer := pr.join(2, "Range", 0)
	spec := pr.join(3, "Spec", gamehost.SpectatorTeam)
	pr.spawn(prPlayer)
	pr.spawn(spec)
	advanceMatch(pr, 70, nil)
	if prPlayer.gone || spec.gone {
		t.Fatalf("exempt players booted: range=%v spec=%v", prPlayer.gone, spec.gone)
	}
}

func TestAFKDisabledInCustomGames(t *testing.T) {
	settings := nodes.AFKSettings{
		EnableAFK: true, InActiveCombat: true, HasIdleTimeout: true, IdleTimeout: 45,
	}
	for _, tt := range []struct {
		name string
		run  func(*Match, *Player)
	}{
		{"automatic", func(m *Match, _ *Player) {
			m.stepAFKAt(1)
			m.stepAFKAt(32)
			m.stepAFKAt(47)
		}},
		{"mode script", func(m *Match, p *Player) {
			world := afkWorld{m}
			world.AFKWarn(p.entity, true, 15)
			world.BootPlayer(p.entity, 0)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, p, box := afkTracker(settings, 1)
			m.custom.On = true
			p.entity = 0xA0000100

			tt.run(m, p)

			if p.afk.booted || len(sentMessagesOf(box, messages.AFKWarningID)) != 0 {
				t.Fatal("a custom match sent an inactivity warning or kicked the player")
			}
		})
	}
}

func afkTracker(settings nodes.AFKSettings, numPlayers int) (*Match, *Player, *testBox) {
	m := &Match{
		deps:     &Deps{Log: quiet{}},
		maps:     catalog.GameMap{ModeGUID: guidname.ModeDeathmatch},
		assembly: assembly{phase: combat.PhasePlaying},
		onBoot:   func(server.Player, string) {},
	}
	box := &testBox{}
	p := &Player{m: m, name: "Playing", account: 1, spawned: true, out: box}
	m.players = append(m.players, p)
	for i := 1; i < numPlayers; i++ {
		m.players = append(m.players, &Player{m: m, spawned: true, out: &testBox{}})
	}
	afkWorld{m}.SetAFKSettings(&runtime.State{}, settings, true)
	return m, p, box
}

func (m *Match) stepAFKAt(now float64) {
	m.now = now
	m.stepAFK(now)
}

func TestAFKCombatNoXPOnlyLetsAnActivePlayerFinish(t *testing.T) {
	settings := nodes.AFKSettings{EnableAFK: true, InActiveCombat: true, CombatEnabled: true, CombatMinParticipants: 2,
		CombatNoXPOnly: true}
	m, p, box := afkTracker(settings, 2)
	m.stepAFKAt(0)
	move := commands.Command{Forward: 127}
	for at := 5.0; at <= 120; at += 5 {
		m.now = at
		m.afkCommand(p, move)
		m.stepAFK(at)
	}
	if p.afk.booted {
		t.Fatal("no-XP combat timeout kicked a player who kept moving")
	}
	notices := sentMessagesOf(box, messages.SystemNoticeID)
	if len(notices) != 1 || jamcodec.UintAt(notices[0], "+0x78") != 0x0DE00000000075DC {
		t.Fatalf("notices %v, want one localized XP warning", notices)
	}
	if warnings := sentMessagesOf(box, messages.AFKWarningID); len(warnings) != 0 {
		t.Fatalf("combat no-XP timeout showed a boot warning: %v", warnings)
	}
	if got := m.result(p, accounts.Win); !got.NoXP {
		t.Fatalf("result %+v, want XP withheld", got)
	}
	m.afkCombatActivity(p)
	if !m.result(p, accounts.Win).NoXP {
		t.Fatal("combat restored XP under a rule that forbids it")
	}

	m.stepAFKAt(150)
	warnings := sentMessagesOf(box, messages.AFKWarningID)
	if len(warnings) != 1 || !jamcodec.BoolAt(warnings[0], "+0x78") || jamcodec.FloatAt(warnings[0], "+0x7C") != 15 {
		t.Fatalf("idle warning after combat timeout = %v, want 15s", warnings)
	}
	m.stepAFKAt(165)
	if !p.afk.booted {
		t.Fatal("ordinary idle timeout stopped working after combat XP was withheld")
	}
}

func TestAFKCombatXPWithholdingSurvivesRejoinUntilAllowedCombatReset(t *testing.T) {
	settings := nodes.AFKSettings{EnableAFK: true, InActiveCombat: true, CombatEnabled: true, CombatMinParticipants: 1,
		CombatNoXPOnly: true, CombatNoXPCanReset: true}
	m, p, _ := afkTracker(settings, 1)
	m.stepAFKAt(0)
	m.now = 120
	m.afkCommand(p, commands.Command{Forward: 127})
	m.stepAFK(120)
	if !m.result(p, accounts.Win).NoXP || p.afk.booted {
		t.Fatal("the active player should have withheld XP without being kicked")
	}

	rejoined := &Player{m: m, account: p.account, rejoinFrom: p}
	m.Connected(rejoined)
	if !m.result(rejoined, accounts.Win).NoXP {
		t.Fatal("rejoining removed the match's XP withholding")
	}
	m.afkCombatActivity(rejoined)
	if m.result(rejoined, accounts.Win).NoXP {
		t.Fatal("qualifying combat failed to restore XP when the rule allows it")
	}
}

func TestAFKCombatClockDoesNotChargeTimeBelowItsParticipantMinimum(t *testing.T) {
	settings := nodes.AFKSettings{EnableAFK: true, InActiveCombat: true, CombatEnabled: true, CombatMinParticipants: 2}
	m, p, box := afkTracker(settings, 1)
	m.stepAFKAt(0)
	for at := 5.0; at <= 150; at += 5 {
		m.now = at
		m.afkCommand(p, commands.Command{Forward: 127})
		m.stepAFK(at)
	}
	m.players = append(m.players, &Player{m: m, spawned: true, out: &testBox{}})
	m.stepAFKAt(151)
	if warnings := sentMessagesOf(box, messages.AFKWarningID); p.afk.booted || len(warnings) != 0 {
		t.Fatalf("second entrant activated a stale combat timeout: booted %v, warnings %v", p.afk.booted, warnings)
	}
}

func TestAFKFirstMovementCommandCountsAsInput(t *testing.T) {
	m, p, _ := afkTracker(nodes.AFKSettings{EnableAFK: true, InActiveCombat: true}, 1)
	m.stepAFKAt(0)
	m.now = 30
	m.afkCommand(p, commands.Command{Yaw: 123})
	if p.afk.lastIdle != 0 {
		t.Fatalf("an initial camera sample reset idle to %v", p.afk.lastIdle)
	}
	p.afk.viewSet = false
	m.afkCommand(p, commands.Command{Forward: 127, Yaw: 123})
	if p.afk.lastIdle != m.now {
		t.Fatalf("first real movement left idle at %v, want %v", p.afk.lastIdle, m.now)
	}
}

func TestAFKSnowballDeathmatchUsesTheAuthoredNoXPOnlyRule(t *testing.T) {
	const winterEcopoint = 0x080000000000070D
	game, ok := testDeps(t).Maps.Find(winterEcopoint, snowballDeathmatchMode, "Snowball Deathmatch", true, []int{8})
	if !ok {
		t.Fatal("Snowball Deathmatch data is unavailable")
	}
	a := newBenchCard(t, game, 0x0630000000000107, func(d *Deps) { d.Settings.NoAFK = false })
	p := a.join(1, "ActiveMei", 0)
	other := a.join(2, "OtherMei", 1)
	for _, player := range []*Player{p, other} {
		a.spawn(player)
		a.pick(player, guidname.HeroMei)
	}

	for range 62 * 20 {
		if s, found := a.m.activeAFKSettings(); found && s.EnableAFK && s.InActiveCombat {
			if !s.CombatNoXPOnly || !s.CombatEnabled || s.CombatTimeout != 120 {
				t.Fatalf("Snowball Deathmatch AFK settings: %+v", s)
			}
			a.m.assembleEnds.Set(a.now)
			a.m.assembled = true
			a.m.phase = combat.PhasePlaying
			a.m.resetPlayerAFK(p)
			start := a.m.now
			for at := 106.0; at <= 121; at += 15 {
				a.m.now = start + at
				a.m.afkCommand(p, commands.Command{Forward: 127, Buttons: 262144})
				a.m.afkCombatActivity(other)
				a.m.stepAFK(a.m.now)
			}
			if p.gone || p.afk.booted || !a.m.result(p, accounts.Win).NoXP {
				t.Fatalf("moving player at the combat deadline: gone=%v otherGone=%v phase=%v over=%v player=%+v",
					p.gone, other.gone, a.m.phase, a.m.over(), p.afk)
			}
			return
		}
		if a.m.modePlay.mode != nil {
			if left, ok := a.m.modePlay.mode.Seconds(); ok && left > 0.2 {
				_, _ = a.m.SetRemainingTime(p, 0.1)
			}
		}
		a.step()
	}
	t.Fatal("Snowball Deathmatch never entered its active AFK settings")
}

// Catches: a player who left (its entry stays for a rejoin) still listed in the match snapshot, so the admin match list grew
// by one row for every leave and rejoin (live, 2026-11-28: 40 rows in a 12-player match).
func TestSnapshotDoesNotListAPlayerWhoLeft(t *testing.T) {
	t.Parallel()
	a := newBenchCard(t, catalog.GameMap{MapGUID: guidname.MapKingsRow, ModeGUID: guidname.ModeAssault, Name: "King's Row", TeamSizes: [2]int{6, 6}}, 0, nil)
	p1 := a.join(1, "Stays", 0)
	p2 := a.join(2, "Leaves", 1)
	if got := len(a.m.Snapshot().Players); got != 2 {
		t.Fatalf("%d players listed, want 2", got)
	}
	a.m.Leave(p2, "left")
	if s := a.m.Snapshot(); len(s.Players) != 1 || s.Players[0].Name != p1.Name() {
		t.Fatalf("after a leave: %+v, want only %s", s.Players, p1.Name())
	}
}

// Catches: a hit on a mission's unit that left the combat clock running, so a player who fought all of Uprising was told they
// were inactive and lost the match's experience (the hammer's package, Fire Strike's projectile).
func TestAFKFightingAMissionsUnitsIsCombat(t *testing.T) {
	a, p := uprisingReinhardt(t)
	for name, button := range map[string]int{"hammer": btnPrimary, "fire strike": btnAbility2} {
		p.mover.Relocate([3]float64{-65.99, 0, 2.79})
		pawn, _ := makeEnemy(t, a, p, 0x040000000000184A, 0)
		a.run(1)
		before := pawn.PoolsNow()[0]
		p.afk.lastCombat = 0
		for i := 0; i < 62*3 && pawn.PoolsNow()[0] >= before; i++ {
			pawn.Mover().Relocate([3]float64{-63, 0, 2.79})
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: button, Yaw: 16384, Subframe: commands.NoSubframe}})
			a.step()
		}
		if pawn.PoolsNow()[0] >= before {
			t.Fatalf("%s: the Nulltrooper was not hit", name)
		}
		if p.afk.lastCombat == 0 {
			t.Errorf("%s: a hit on a Nulltrooper did not count as combat", name)
		}
		a.m.scriptHealth(pawn.ID, -10000)
		a.run(1)
	}
}
