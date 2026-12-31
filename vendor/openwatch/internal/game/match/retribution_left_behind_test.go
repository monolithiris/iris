// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

const (
	rendezvousSkip = 0x024000000000070D // 0x14DA n8: the rendezvous' own message that ends it
	safePlaceVar   = 10384              // 0x125E's #10384e: the last safe ground of a player, where n80 puts him 1.8 s after a down
)

// leftBehind is a Retribution bench over the map's collision and doors in the rendezvous phase: the first player in the zone
// 0x14D4, two more behind its door 2726 (163.3 -1.2 -21.0).
func leftBehind(t *testing.T) (a *bench, p, q, r *Player) {
	t.Helper()
	a, p = collisionBench(t, guidname.CardRetributionAllHeroesNormal)
	a.m.deps.Settings.Corrector = correction.New(bodyscript.NewSettings(func(string) string { return "" }))
	q, r = a.join(2, "B", 0), a.join(3, "C", 0)
	a.spawn(q)
	a.spawn(r)
	a.jumpToPhase(archives.PhaseRendezvous)
	a.stormTeleport(q, [3]float64{140, -1.2, -21})
	a.stormTeleport(r, [3]float64{155, -1.2, -21})
	a.stormTeleport(p, archives.Rendezvous)
	a.idleAll(1)
	return a, p, q, r
}

// idleAll runs the match with every player's client sending commands of no key: its body falls and its graphs run.
func (a *bench) idleAll(seconds float64) {
	for end := a.now + seconds; a.now < end; {
		for _, p := range a.m.players {
			if p.bot == nil {
				p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Subframe: commands.NoSubframe}})
			}
		}
		a.step()
	}
}

func atRendezvous(p *Player) bool { return flat(p.feet(), archives.Rendezvous) < 3 }

func (a *bench) beginHold() {
	a.t.Helper()
	a.m.mode.Broadcast(rendezvousSkip, nil, GameModeEntity)
	for i := 0; i < 125 && a.m.objectivePhase(a.m.waves) < archives.PhaseHold; i++ {
		a.idleAll(0.016)
	}
	if got := a.m.objectivePhase(a.m.waves); got != archives.PhaseHold {
		a.t.Fatalf("phase %d, not the hold", got)
	}
}

// Catches: a downed player left behind the doors that shut as the hold begins. DATA: the zone's search 0x14D4 n1 (accept 0x40000,
// require 0x800000, not in its area) refuses no dead body, where 0x14DA n0 asks for health and 0x100B n18 refuses the dead bit; 0x125B
// n0, a search of the same class, finds the downed by that bit. The server showed a map object the living alone, so he stayed outside
// where no teammate could reach him, and his countdown's end (0x125E n16) lost the mission.
func TestARetributionHoldBringsADownedPlayerIn(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, _, q, r := leftBehind(t)
	a.m.combat.Kill(q, nil)
	a.idleAll(0.5)
	if !a.m.combat.IsDead(q) || atRendezvous(q) {
		t.Fatalf("B is not downed behind the door: dead %v at %v", a.m.combat.IsDead(q), q.feet())
	}
	a.beginHold()
	a.idleAll(1)
	if !atRendezvous(q) || !atRendezvous(r) {
		t.Fatalf("1 s into the hold the downed player is at %v and the living one at %v, want both in the zone", q.feet(), r.feet())
	}
	for end := a.now + 15; a.now < end && a.m.combat.IsDead(q); {
		a.idleAll(0.1)
	}
	if a.m.combat.IsDead(q) || !atRendezvous(q) || a.m.over() {
		t.Fatalf("dead %v at %v, mission over %v: not revived in the zone", a.m.combat.IsDead(q), q.feet(), a.m.over())
	}
}

// Catches: a body the world killed in the canal outside the zone keeps WorldKillKind where the zone puts it, so the resurrect searches
// (none-of 0x20000) skip it there: the place is safe at once, so 0x125E n80 does not move it, and only its move let go of the mark.
func TestARetributionHoldBringsAPlayerTheWorldKilledIn(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, _, q, _ := leftBehind(t)
	a.beginHold()
	q.mover.Relocate([3]float64{130, -5, -41})
	a.idleAll(0.5)
	if !a.m.combat.IsDead(q) || !atRendezvous(q) {
		t.Fatalf("dead %v at %v, want a downed player in the zone", a.m.combat.IsDead(q), q.feet())
	}
	if q.kindBits()&WorldKillKind != 0 {
		t.Error("the body in the zone still carries WorldKillKind")
	}
}

// Catches: a player downed on the extraction terrace put back in the street behind the shut doors, where the dropship phase holds no
// 0xA79 to bring him in: 0x125E n80 takes a body off ground that is not safe, and the server's bodySafeGround refused the terrace.
func TestARetributionPlayerDownedOnTheTerraceStaysThere(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, p, q, r := leftBehind(t)
	for _, c := range []struct {
		at   [3]float64
		safe bool
	}{{archives.Rendezvous, true}, {[3]float64{150, -1.49, -19}, true}, {[3]float64{-39, -2.25, -49}, false}} {
		if got := a.m.bodySafeGround(c.at); got != c.safe {
			t.Errorf("ground at %v safe %v, want %v", c.at, got, c.safe)
		}
	}
	a.beginHold()
	a.idleAll(1)
	a.jumpToPhase(archives.PhaseDropship)
	a.stormTeleport(p, [3]float64{195, 4.8, -18}) // out of the revive's reach
	a.stormTeleport(q, [3]float64{195, 4.8, -18})
	r.bodyScript.Comp.Set(safePlaceVar, expr.Vec3{X: 90, Y: -0.4, Z: -22}) // the street before the gallery's door 454
	a.m.combat.Kill(r, nil)
	a.idleAll(4) // 0x125E n87's 1 s and n74's 1.8 s, then n80
	if !a.m.combat.IsDead(r) || !atRendezvous(r) {
		t.Fatalf("the player downed on the terrace is at %v", r.feet())
	}
}

// Catches: a player left behind whose client is not told, or who arrives in a wall and cannot walk.
func TestARetributionHoldMovesTheLeftBehindPlayersClient(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, _, _, r := leftBehind(t)
	for _, u := range a.boxes[r].entities { // his client has his body's create
		if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
			s.Arrived(u.ChunkLast)
		}
	}
	before := r.mover.Break()
	a.beginHold()
	a.idleAll(0.1)
	if !atRendezvous(r) {
		t.Fatalf("the player is at %v", r.feet())
	}
	u := a.m.deps.Settings.Corrector.OwnRecord(correctionPlayer{r}, int(commandsOf(r)))
	if u == nil || u.Entity != r.body || u.Movement.Break == before || flat(u.Movement.Position, archives.Rendezvous) > 3 {
		t.Fatalf("his client is not told of the forced move: %+v (break counter before %d)", u, before)
	}
	a.idleAll(1)
	if ground, ok := a.m.groundUnder(r.feet()); !ok || r.feet()[1]-ground[1] > 0.1 {
		t.Fatalf("the player stands at %v, the ground under him is %v", r.feet(), ground)
	}
	from := r.feet()
	for range 62 {
		r.TakeCommands([]commands.Command{{Frame: commandsOf(r) + 1, Forward: 127, Yaw: 16384, Subframe: commands.NoSubframe}})
		a.step()
	}
	if d := flat(from, r.feet()); d < 3 {
		t.Fatalf("the player walked %.1f m in a second from %v", d, from)
	}
}

// Catches: the bodyguard bots left behind the doors, a hero, an NPC, and one that dies outside and comes back at its first place
// while the doors are shut (their bodies carry the players' kind bit 0x40000 and the team's 0x800000, all that 0x14D4 n1 asks).
func TestARetributionHoldBringsTheBodyguardsIn(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, p, _, _ := leftBehind(t)
	guard := func(hero uint64, at [3]float64) *Player {
		info, err := a.m.SpawnBot(p, hero, gamehost.BotOptions{Pocket: true})
		if err != nil {
			t.Fatal(err)
		}
		b := a.botPlayer(info.Entity)
		if !a.m.teleportOther(b.body, expr.Vec3{X: at[0], Y: at[1], Z: at[2]}) {
			t.Fatalf("%s was not put behind the door", b.name)
		}
		return b
	}
	street := [3]float64{-30, 1.8, -101}
	mercy, trooper, ana := guard(guidname.HeroMercy, street), guard(guidname.HeroTrooper, street), guard(guidname.HeroAna, street)
	ana.spawn.position = street // as one put in the match there: where it comes back
	a.m.combat.Kill(ana, nil)
	a.beginHold()
	a.idleAll(1)
	for _, b := range []*Player{mercy, trooper} {
		if !atRendezvous(b) {
			t.Errorf("%s is at %v, not in the zone", b.name, b.feet())
		}
	}
	for end := a.now + 20; a.now < end && !(atRendezvous(ana) && !a.m.combat.IsDead(ana)); {
		a.idleAll(0.1)
	}
	if a.m.combat.IsDead(ana) || !atRendezvous(ana) {
		t.Errorf("the bodyguard that came back outside is at %v, dead %v", ana.feet(), a.m.combat.IsDead(ana))
	}
}
