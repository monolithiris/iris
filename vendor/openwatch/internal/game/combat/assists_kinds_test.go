// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stats"
)

// assistSource counts the three assist events on a stat of their own each, as the install's stat assets do (30 Assists,
// 47 Offensive Assists 0x...3D4, 48 Defensive Assists 0x...3DA).
type assistSource struct{}

const (
	statAssists   = 0x0860000000000527
	statOffensive = 0x08600000000003D4
	statDefensive = 0x08600000000003DA
)

func (assistSource) StatsOf(event int) []uint64 {
	switch event {
	case stats.EventAssist:
		return []uint64{statAssists}
	case stats.EventOffensiveAssist:
		return []uint64{statOffensive}
	case stats.EventDefensiveAssist:
		return []uint64{statDefensive}
	}
	return nil
}

func (assistSource) StatKind(uint64) (int, int, bool) { return 0, 0, false }

// teamed is a told player of a team, in an arena that lists it.
type teamed struct {
	*told
	team int
}

func (p teamed) Team() int { return p.team }

type assistArena struct {
	Arena
	players []Combatant
}

func (a assistArena) Combatants() []Combatant { return a.players }

func newTeamed(slot int, body uint32, team int) teamed {
	p := teamed{told: newTold(slot, body), team: team}
	p.record = stats.NewRecordOf(stats.NewTable(assistSource{}))
	return p
}

func assists(p teamed) (all, offensive, defensive float64) {
	return p.record.Value(statAssists), p.record.Value(statOffensive), p.record.Value(statDefensive)
}

// A death's assists: an ally who healed the killer in the last CreditWindow seconds gets a defensive assist; an ally whose
// effect link (a hack, a discord) still holds on the victim, or on the killer (a boost), gets an offensive one; each gets
// Assists too and one kind only. Not an assist: a heal older than the window, an enemy's link, the killer's own heal of
// itself, a player who already has the elimination for damage. Catches: every assist offensive (the old fixed 47), no
// assist at all (no rule), a stale heal or an enemy counted.
func TestADeathsAssistsAreOffensiveOrDefensive(t *testing.T) {
	t.Parallel()
	killer := newTeamed(0, 0x101, 0)
	healer := newTeamed(1, 0x102, 0)
	hacker := newTeamed(2, 0x103, 0)
	booster := newTeamed(3, 0x104, 0)
	stale := newTeamed(4, 0x105, 0)
	enemy := newTeamed(5, 0x201, 1)
	damager := newTeamed(6, 0x106, 0)
	all := []Combatant{killer, healer, hacker, booster, stale, enemy, damager}
	c := &Combat{cfg: Config{Arena: assistArena{players: all}}, now: 100}
	c.vitals = map[uint32]*Vitals{killer.Body(): {Entity: killer.Body()}}
	kv := c.vitals[killer.Body()]
	kv.recordHeal(healer, 98, 40)
	kv.recordHeal(stale, 100-CreditWindow-1, 40)
	kv.recordHeal(killer, 99, 40)
	const victim = 0x300
	c.EffectLink(nodes.EffectLink{Source: 0x401, Credit: hacker.Body(), Target: victim, Key: [3]int{1, 1, 1}}, true)
	c.EffectLink(nodes.EffectLink{Source: 0x402, Credit: booster.Body(), Target: killer.Body(), Key: [3]int{2, 2, 2}}, true)
	c.EffectLink(nodes.EffectLink{Source: 0x403, Credit: enemy.Body(), Target: killer.Body(), Key: [3]int{3, 3, 3}}, true)
	c.EffectLink(nodes.EffectLink{Source: 0x404, Credit: damager.Body(), Target: victim, Key: [3]int{4, 4, 4}}, true)
	v := &Vitals{Entity: victim, attacks: []Attack{{By: damager, At: 99, Amount: 30}}}
	assisters, solo := c.creditOthers(v, killer, nil, victim, victim)
	if solo {
		t.Error("a kill with assists counted as solo")
	}
	if len(assisters) != 3 {
		t.Errorf("%d assisters, want the hacker, the booster and the healer", len(assisters))
	}
	for _, tc := range []struct {
		name                string
		p                   teamed
		all, off, defensive float64
	}{
		{"healer", healer, 1, 0, 1}, {"hacker", hacker, 1, 1, 0}, {"booster", booster, 1, 1, 0},
		{"stale healer", stale, 0, 0, 0}, {"enemy", enemy, 0, 0, 0}, {"damager", damager, 0, 0, 0}, {"killer", killer, 0, 0, 0},
	} {
		a, o, d := assists(tc.p)
		if a != tc.all || o != tc.off || d != tc.defensive {
			t.Errorf("%s: assists %v, offensive %v, defensive %v; want %v, %v, %v", tc.name, a, o, d, tc.all, tc.off, tc.defensive)
		}
	}
	// a link that ended longer ago than its linger no longer holds
	c.EffectLink(nodes.EffectLink{Source: 0x401, Credit: hacker.Body(), Target: victim, Key: [3]int{1, 1, 1}}, false)
	c.now += 1
	again, _ := c.assistKinds(&Vitals{Entity: victim}, killer, nil, nil)
	for _, p := range again {
		if p.Slot() == hacker.Slot() {
			t.Error("an ended link still gave an assist")
		}
	}
}
