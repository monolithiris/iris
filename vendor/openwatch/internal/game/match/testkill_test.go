// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// killBench is botPressBench with the player as the given hero.
func killBench(t *testing.T, hero uint64) (*bench, *Player) {
	t.Helper()
	a := newBenchWith(t, practice([2]int{1, 0}), func(*Deps) {})
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, hero)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody {
		t.Fatal("no body of the pick")
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil {
		t.Fatalf("teleport: %v", err)
	}
	a.run(5)
	return a, p
}

// hurtByEnemySoldier has a Soldier: 76 bot fire at the player until the player's pools fall.
func hurtByEnemySoldier(t *testing.T, a *bench, p *Player) {
	t.Helper()
	spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotEnemy)
	full := healthNow(a, p)
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichEnemy}, Buttons: 0x01, Ticks: 30}); err != nil {
		t.Fatalf("press: %v", err)
	}
	for i := 0; i < 2*62 && healthNow(a, p) >= full; i++ {
		a.step()
	}
	if healthNow(a, p) >= full || a.m.combat.IsDead(p) {
		t.Fatalf("the Soldier did not hurt the player (%.1f of %.1f, dead %v)", healthNow(a, p), full, a.m.combat.IsDead(p))
	}
	a.run(40)
}

// testKillAndRespawn kills the player by the bot-hurt "me" 0 test command and wants the death and a new body.
func testKillAndRespawn(t *testing.T, a *bench, p *Player) {
	t.Helper()
	killByAndRespawn(t, a, p, "bot-hurt me 0", func() error {
		_, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0)
		return err
	})
}

// killByAndRespawn kills the player by the given test command and wants the death and a new body.
func killByAndRespawn(t *testing.T, a *bench, p *Player, what string, kill func() error) {
	t.Helper()
	body := p.body
	if err := kill(); err != nil {
		t.Fatalf("%s %s: %v", p.Describe(), what, err)
	}
	if !a.m.combat.IsDead(p) {
		v := a.m.combat.VitalsOf(p)
		t.Fatalf("the killed hero is not dead: pools %v of %v", v.Now, v.Most)
	}
	for i := 0; i < 30*62 && (p.body == body || !p.hasBody || a.m.combat.IsDead(p)); i++ {
		a.step()
	}
	if p.body == body || !p.hasBody || a.m.combat.IsDead(p) {
		t.Fatalf("no respawn in 30 s after the kill (body %v, has %v, dead %v)", p.body, p.hasBody, a.m.combat.IsDead(p))
	}
}

// Catches: under OW174_GOD_MODE (the game checks run with it on) the test command's kill of the player's hero logged the kill,
// but the spare kept the pools whole, so he never died nor came back. A command kill ends the life whatever the spare; the
// world's own kill and every strike still spare him. Reinhardt (armour), Torbjorn and D.Va in her mech (two bodies) alike, by
// bot-hurt "me" 0. With god mode on nobody is hurt first (the spare keeps the pools whole); with it off Reinhardt and Torbjorn
// are hurt first by an enemy Soldier: 76, D.Va is not (the Soldier hits her mech, healthNow reads her pilot).
func TestTheTestKillEndsTheLifeUnderGodMode(t *testing.T) {
	t.Parallel()
	for _, hero := range []uint64{guidname.HeroReinhardt, guidname.HeroTorbjorn, guidname.HeroDVa} {
		for _, god := range []bool{true, false} {
			a, p := killBench(t, hero)
			if god {
				setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
			} else if hero != guidname.HeroDVa { // her pilot, whose pools healthNow reads, sits in the mech the Soldier hits
				hurtByEnemySoldier(t, a, p)
			}
			testKillAndRespawn(t, a, p)
		}
	}
}

// Catches: the other two test-command kills under OW174_GOD_MODE. KillSelf (kill-self) and KillWithEnemyBot with the bot as
// the killer went through the same spared kill as bot-hurt "me" 0: logged, the pools kept whole, no death and no respawn.
// Each kill on its own bench with god mode on. KillSelf: Reinhardt (armour) and D.Va in her mech (two bodies). KillWithEnemyBot:
// Reinhardt and Torbjorn; D.Va in her mech refuses a killer's command kill with god mode on or off (both her bodies are
// invincible to it), which is not the spare's doing.
func TestTheOtherTestKillsEndTheLifeUnderGodMode(t *testing.T) {
	t.Parallel()
	for _, hero := range []uint64{guidname.HeroReinhardt, guidname.HeroDVa} {
		a, p := killBench(t, hero)
		setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
		killByAndRespawn(t, a, p, "KillSelf", func() error { return a.m.KillSelf(p) })
	}
	for _, hero := range []uint64{guidname.HeroReinhardt, guidname.HeroTorbjorn} {
		a, p := killBench(t, hero)
		setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
		bot := spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotEnemy)
		killByAndRespawn(t, a, p, "KillWithEnemyBot", func() error { return a.m.KillWithEnemyBot(p, true) })
		if a.m.combat.IsDead(bot) {
			t.Fatalf("%s: the bot that killed the player died", p.Describe())
		}
	}
}
