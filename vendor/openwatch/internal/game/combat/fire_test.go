// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/onfire"
	"openwatch/internal/jamcodec"
)

// fireShooter is a shooter with an On Fire score.
type fireShooter struct {
	shooterOf
	fire    *onfire.Tracker
	notices *[]fireNotice
}

func (s fireShooter) Fire() *onfire.Tracker { return s.fire }

type fireNotice struct {
	id    uint32
	value jamcodec.Message
}

func (s fireShooter) QueueReliable(id uint32, value jamcodec.Message) {
	if s.notices != nil {
		*s.notices = append(*s.notices, fireNotice{id, value})
	}
}

type fireArena struct {
	Arena
	players []Combatant
}

func (a fireArena) Combatants() []Combatant { return a.players }

func TestScoredFireActionUsesTheClientPopupWire(t *testing.T) {
	t.Parallel()
	rules, err := onfire.Load("../../../data")
	if err != nil {
		t.Fatal(err)
	}
	codec, err := messages.Load("../../../data")
	if err != nil {
		t.Fatal(err)
	}
	var own, other []fireNotice
	player := fireShooter{fire: rules.NewTracker(), notices: &own}
	teammate := fireShooter{fire: rules.NewTracker(), notices: &other}
	c := &Combat{cfg: Config{Fire: rules, Arena: fireArena{players: []Combatant{player, teammate}}}}
	if got := c.Score(player, 0x0D80000000002068, 10); got != 10 || len(own) != 1 || len(other) != 0 {
		t.Fatalf("fire points %d, recipient notices %v, teammate notices %v", got, own, other)
	}
	got, err := codec.Encode(own[0].id, own[0].value)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{2, 7, 10, 0, 0x5C, 0x1C, 0, 0, 0, 0, 0xE0, 0x0D}
	if !slices.Equal(got, want) {
		t.Fatalf("action popup %x, want %x", got, want)
	}
}

func TestFirePopupBatchesHealingAndAvoidsExtraKillNotices(t *testing.T) {
	t.Parallel()
	rules, err := onfire.Load("../../../data")
	if err != nil {
		t.Fatal(err)
	}
	var own, other []fireNotice
	player := fireShooter{fire: rules.NewTracker(), notices: &own}
	teammate := fireShooter{fire: rules.NewTracker(), notices: &other}
	c := &Combat{now: 10, cfg: Config{Fire: rules, Arena: fireArena{players: []Combatant{player, teammate}}}}
	c.Award(player, onfire.Earned{Event: onfire.HealingDone, Amount: 500})
	if len(own) != 0 {
		t.Fatalf("a partial healing batch sent %v", own)
	}
	c.Award(player, onfire.Earned{Event: onfire.HealingDone, Amount: 375})
	c.now = 14
	c.fireUpdate(4)
	if len(own) != 2 || len(other) != 0 {
		t.Fatalf("healing notices: recipient %v, teammate %v", own, other)
	}
	for i, points := range []uint64{25, 10} {
		popup := own[i]
		if popup.id != messages.PopupMessageID || jamcodec.UintAt(popup.value, "+0x78") != points ||
			jamcodec.UintAt(popup.value, "+0x80") != 0x0DE0000000001C5B {
			t.Fatalf("healing popup %d: %+v", i, popup)
		}
	}
	own = nil
	c.Award(player, onfire.Earned{Event: onfire.Elimination, Amount: 1}, onfire.Earned{Event: onfire.KillShare, Amount: 1})
	c.Award(player, onfire.Earned{Event: onfire.OffensiveAssist, Amount: 1}, onfire.Earned{Event: onfire.Assist, Amount: 0.5})
	if len(own) != 0 {
		t.Fatalf("kill/assist points sent an additional popup: %v", own)
	}
	c.Award(player, onfire.Earned{Event: onfire.PetElimination, Amount: 1}, onfire.Earned{Event: onfire.PetKillShare, Amount: 1})
	if len(own) != 1 || own[0].id != messages.PopupMessageID || jamcodec.UintAt(own[0].value, "+0x78") != 100 ||
		jamcodec.UintAt(own[0].value, "+0x80") != 0x0DE0000000001C58 {
		t.Fatalf("pet elimination popup: %v", own)
	}
}

// Catches: destroying an enemy's pet (a turret, D.Va's mech, a supercharger) earning no On Fire. The game's table (003F.054)
// weighs Pet Elimination 27 at 10 and its share 28 at 90: a pet of 200 health taken alone pays 100, one taken half pays 55.
func TestDestroyingAnEnemysPetPaysTheTablesPetElimination(t *testing.T) {
	t.Parallel()
	rules, err := onfire.Load("../../../data")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		dealt float64
		want  int
	}{{"alone", 200, 100}, {"half", 100, 55}} {
		shooter := fireShooter{shooterOf: shooterOf{team: 0}, fire: rules.NewTracker()}
		v := &Vitals{Most: [3]float64{200, 0, 0}}
		v.recordAttack(shooter, 0, c.dealt, nil)
		combat := &Combat{cfg: Config{Fire: rules}}
		if got := combat.Award(shooter, petKill(v, shooter)...); got != c.want || shooter.fire.Score() != float32(c.want) {
			t.Errorf("%s: paid %d (score %v), want %d", c.name, got, shooter.fire.Score(), c.want)
		}
	}
}
