// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/observers"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// A PhaseOut state that is on keeps its entity out of its enemies' strikes, and one of m_type ENEMY_AND_FRIENDLY out of its
// allies' too: Wraith Form 0x0020 n1 (m_type 0) and Fade 0x0F7C n1 (m_type 1). An explosion reaches a phased ally only
// with m_affectPhasedOutAllies: Ana's Biotic Grenade 0x0B97 n1 sets it, 0x16DA n36 names 0. Catches: phasing taken from
// IsPhased alone, m_type not read (a Fade healed by an ally), m_affectPhasedOutAllies not read.
func TestAPhaseOutStateKeepsItsEntityOutByItsType(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		graph, pos    int
		allTooWhileOn bool
	}{{"Wraith Form", 0x0020, 1, false}, {"Fade", 0x0F7C, 1, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := nodeState(t, tc.graph, tc.pos)
			phase := func() (bool, bool) { return nodes.PhasedOut(s.Inst.Comp, s.Inst.Comp.Names()) }
			if on, _ := phase(); on {
				t.Fatal("phased before the state is on")
			}
			s.Begin(0)
			if on, all := phase(); !on || all != tc.allTooWhileOn {
				t.Fatalf("on: phased %v, from allies %v; want true, %v", on, all, tc.allTooWhileOn)
			}
			s.End(false)
			if on, _ := phase(); on {
				t.Fatal("still phased after the state ended")
			}
		})
	}
	for _, tc := range []struct {
		graph, pos int
		want       bool
	}{{0x0B97, 1, true}, {0x16DA, 36, false}} {
		s := nodeState(t, tc.graph, tc.pos)
		if got := phasedAlliesOf(s, data.Obj(s.Field("m_projectileExplosion"))); got != tc.want {
			t.Errorf("%04X n%d: reaches phased allies %v, want %v", tc.graph, tc.pos, got, tc.want)
		}
	}
}

type phasePackagePlayer struct {
	*told
	team int
}

func (p phasePackagePlayer) Team() int      { return p.team }
func (phasePackagePlayer) HasBody() bool    { return true }
func (phasePackagePlayer) Spawned() bool    { return true }
func (phasePackagePlayer) Crouched() bool   { return false }
func (phasePackagePlayer) Feet() Vec        { return Vec{} }
func (phasePackagePlayer) BodyGUID() uint64 { return 0x0400000000000022 }

type phasePackageArena struct {
	madeArena
	players []Combatant
}

func (a phasePackageArena) Combatants() []Combatant { return a.players }
func (phasePackageArena) Ghosts() []observers.Body  { return nil }

func TestPhaseOutRejectsEnemyGraphPackagesOutsideSpawn(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const targetID, enemyID, allyID = 0x101, 0x201, 0x301
	const pool = 11
	target := phasePackagePlayer{newTold(0, targetID), 0}
	enemy := phasePackagePlayer{newTold(1, enemyID), 1}
	ally := phasePackagePlayer{newTold(2, allyID), 0}
	comp := runtime.NewComponent(runtime.Config{Entity: targetID, Registry: nodes.New(), Names: scripttest.Names(), Graphs: store})
	target.Script().Comp = comp
	target.Script().World = &driver.BodyWorld{}
	phase, err := comp.Create(store.Graph(0x20), runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	phaseState := phase.NodeState(phase.Graph.Node(1))
	phaseState.Begin(0)
	v := NewVitals(targetID, 200, 0, 0)
	v.AddPart("barrier", world.ShieldsPool, pool, 100, true)
	c := &Combat{cfg: Config{Arena: phasePackageArena{players: []Combatant{target, enemy, ally}},
		Movers: mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()}),
		NoMods: true}, vitals: map[uint32]*Vitals{targetID: v}}
	if targets := c.targets(); len(targets) != 3 || !c.phased(targets[0]) {
		t.Fatalf("target is not phased in the combat arena: %+v", targets)
	}

	// Exercise the aura from 0x0B27 n93 with zero damage, isolating the aura-only path.
	spell := modifyHealthStateOf(t, store, 0x0B27, 995, enemyID)
	const aura = "m_applyAura"
	mark := data.Object{"m_behavior": 1, aura: data.Obj(spell.Field("m_modifyHealth"))[aura]}
	c.Modify(spell, mark, targetID, 1)
	if got := len(comp.Auras()); got != 0 {
		t.Errorf("enemy package started %d auras on the phased body, want none", got)
	}

	// Sound Barrier's pool handle (0x073B n4) names the pool being changed. Its own authored decay runs
	// on the recipient with the giver as instigator. An enemy's separate package can also name a pool.
	decay := modifyHealthStateOf(t, store, 0x73B, 132, targetID)
	decay.Inst.Instigator = allyID
	decay.Inst.FindVar(expr.InstanceScope, 5275, true).SetBase(expr.F32(pool))
	attack := modifyHealthStateOf(t, store, 0x73B, 132, enemyID)
	attack.Inst.FindVar(expr.InstanceScope, 5275, true).SetBase(expr.F32(pool))
	const cancel = "m_canceledByPhasedOut"
	amount := data.Object{"$": "STUConfigVarInt", "m_value": 10}
	damage := data.Object{"m_behavior": 1, "m_amount": amount}
	c.Modify(attack, damage, targetID, 1)
	if got, _, _ := v.PoolLeft("barrier", world.ShieldsPool); got != 100 {
		t.Errorf("enemy package left %v in the phased body's pool, want 100", got)
	}
	c.Modify(decay, data.Object{"m_behavior": 1, "m_amount": amount, cancel: data.Obj(decay.Field("m_modifyHealth"))[cancel]}, targetID, 1)
	if got, _, _ := v.PoolLeft("barrier", world.ShieldsPool); got != 90 {
		t.Errorf("the body's pool decay left %v while phased, want 90", got)
	}
	phaseState.End(false)
	c.Modify(spell, mark, targetID, 1)
	if got := len(comp.Auras()); got != 1 {
		t.Errorf("enemy package started %d auras on the unphased body, want 1", got)
	}
	c.Modify(attack, damage, targetID, 1)
	if got, _, _ := v.PoolLeft("barrier", world.ShieldsPool); got != 80 {
		t.Errorf("enemy package left %v in the unphased body's pool, want 80", got)
	}
}

// Under Meteor Strike's PhaseOut (0xC51 n161, m_type ENEMY_AND_FRIENDLY) an ally's heal stays off the body, and a heal that no
// player gives (a health pack's) lands. Catches: a landing on a health pack that takes the pack and heals nothing (the pack
// takes itself once 0xC51 drops #11252 at the dive's end, while n161 stays on to the strike's end).
func TestAPhasedBodyTakesAPacksHealButNotAnAllysHeal(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const targetID, allyID, padID = 0x101, 0x301, 0x800000B9
	target := phasePackagePlayer{newTold(0, targetID), 0}
	ally := phasePackagePlayer{newTold(2, allyID), 0}
	comp := runtime.NewComponent(runtime.Config{Entity: targetID, Registry: nodes.New(), Names: scripttest.Names(), Graphs: store})
	target.Script().Comp = comp
	target.Script().World = &driver.BodyWorld{}
	strike, err := comp.Create(store.Graph(0xC51), runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	strike.NodeState(strike.Graph.Node(161)).Begin(0)
	v := NewVitals(targetID, 250, 0, 0)
	v.Damage(150)
	c := &Combat{cfg: Config{Arena: phasePackageArena{players: []Combatant{target, ally}},
		Movers: mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()}),
		NoMods: true}, vitals: map[uint32]*Vitals{targetID: v}}
	body := c.targets()[0]
	if body.Entity != targetID || !c.phasedFromAllies(body) {
		t.Fatalf("the body is not phased from its allies: %+v", body)
	}
	c.healFrom(ally, body, 50, Package{}, 0)
	if got := v.Total(); got != 100 {
		t.Errorf("an ally's heal left the phased body at %v, want 100", got)
	}
	c.healFrom(nil, body, 50, Package{}, padID)
	if got := v.Total(); got != 150 {
		t.Errorf("a pack's heal left the phased body at %v, want 150", got)
	}
}

// Catches: a stuck projectile whose stick block pauses its lifetime (m_pauseLifetimeWhileStuck, the client's default) ageing while it is stuck.
func TestAStuckProjectileThatPausesKeepsItsLifetime(t *testing.T) {
	t.Parallel()
	c := &Combat{}
	paused := &Rocket{Flight: Flight{Stick: &Stick{Pause: true}}, Left: 1, Hold: 5, Stuck: true}
	c.attached(paused)
	if paused.Left != 1 {
		t.Fatalf("a paused stuck projectile has %v s left, want 1", paused.Left)
	}
	running := &Rocket{Flight: Flight{Stick: &Stick{}}, Left: 1, Hold: 5, Stuck: true}
	c.attached(running)
	if running.Left >= 1 {
		t.Fatalf("a stuck projectile that does not pause has %v s left, want less than 1", running.Left)
	}
}
