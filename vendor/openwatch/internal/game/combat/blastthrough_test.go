// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"maps"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// standingPlayer is a teamed player with a Soldier: 76 body standing at feet, as targets lists one.
type standingPlayer struct {
	teamed
	feet Vec
}

func (p standingPlayer) HasBody() bool    { return true }
func (p standingPlayer) Spawned() bool    { return true }
func (p standingPlayer) Feet() Vec        { return p.feet }
func (p standingPlayer) Crouched() bool   { return false }
func (p standingPlayer) BodyGUID() uint64 { return guidname.EntitySoldier76 }

// standingArena is a creditArena whose players stand in the world.
type standingArena struct {
	creditArena
	players []Combatant
}

func (a standingArena) Combatants() []Combatant { return a.players }
func (a standingArena) Collision() Collision    { return nil }

// matrixScene is Baptiste (team 0, his Window of Opportunity 0x1902 running), an ally of his at (1, 0, 0) with 100 of 200,
// and his Amplification Matrix 0x1909 (n9 on, crediting him), in a combat whose players stand.
type matrixScene struct {
	c            *Combat
	healer, ally standingPlayer
	allyVitals   *Vitals
	woo          *runtime.Instance
	baptisteComp *runtime.Component
	matrixEntity uint32
}

func newMatrixScene(t *testing.T) *matrixScene {
	t.Helper()
	const baptiste, ally, matrix = 0x201, 0x202, 0x300
	store := scripttest.Graphs(t)
	mg := store.Graph(0x1909)
	if mg == nil || mg.Node(9) == nil {
		t.Fatal("no graph 1909 n9")
	}
	mcomp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: matrix, World: &petWorld{master: baptiste},
		Registry: nodes.New(), Graphs: store})
	mcomp.Launch(runtime.Launch{Graph: mg, Sender: baptiste, Instigator: baptiste})
	mcomp.StartLaunched()
	mcomp.RunFrame(1, nil)

	bcomp, inst := graphComponent(t, baptiste, 0x1902)
	bscript := &driver.BodyScript{Comp: bcomp, World: driver.NewBodyWorld(0, 0, baptiste, nil)}
	healer := standingPlayer{teamed: newTeamed(0, baptiste, 0), feet: Vec{-3, 0, 0}}
	healer.script = bscript
	friend := standingPlayer{teamed: newTeamed(1, ally, 0), feet: Vec{1, 0, 0}}
	friend.script.World = driver.NewBodyWorld(1, 0, ally, nil)
	v := NewVitals(ally, 200, 0, 0)
	v.Now[0] = 100
	arena := standingArena{creditArena: creditArena{through: map[uint32]*runtime.Component{matrix: mcomp},
		credited: madeScript{baptiste, bscript}}, players: []Combatant{healer, friend}}
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	c := &Combat{cfg: Config{Names: scripttest.Names(), Arena: arena, Movers: movers},
		vitals: map[uint32]*Vitals{ally: v, baptiste: NewVitals(baptiste, 200, 0, 0)}}
	return &matrixScene{c: c, healer: healer, ally: friend, allyVitals: v, woo: inst, baptisteComp: bcomp, matrixEntity: matrix}
}

// healAmplified is what Window of Opportunity took from guidname.MessageHealingAmplified: 0x74F into #20345, 0x5C into #20377.
func (s *matrixScene) healAmplified() (float64, uint32) {
	s.baptisteComp.RunFrame(1, nil)
	got := func(id int) expr.Value {
		if va := s.woo.FindVar(expr.InstanceScope, id, false); va != nil {
			return va.Value()
		}
		return nil
	}
	return expr.Float(got(20345)), expr.ToEntity(got(20377))
}

// An explosion of a rocket that flew through Baptiste's Amplification Matrix heals an ally under the matrix's modifiers, as
// its direct hit does: a healing blast of 30 through the matrix gives 60 and tells Baptiste the 30 it added (0xD9B, Window of
// Opportunity 0x1902 n70). Catches: the blast's package (rockets.go blast) sent without the flight's Package.Through, so
// the blast is not doubled and nobody is told.
func TestARocketsBlastThroughTheMatrixTakesItsModifiers(t *testing.T) {
	t.Parallel()
	s := newMatrixScene(t)
	blast := &HitDef{Amount: 30, Package: Package{Healing: true}, Reach: Reach{Allies: true}, Rings: []Ring{{Radius: 5, Scalar: 1}}}
	r := &Rocket{Shooter: s.healer, Blast: blast, through: []uint32{s.matrixEntity}}
	s.c.blast(r, Vec{0, 1, 0}, Target{})
	if s.allyVitals.Now[0] != 160 {
		t.Fatalf("the ally has %v after a 30 heal blast through the matrix from 100, want 160", s.allyVitals.Now[0])
	}
	if amount, healed := s.healAmplified(); amount != 30 || healed != s.ally.Body() {
		t.Errorf("1902 took %v for %#x, want the 30 the matrix added for the ally %#x", amount, healed, s.ally.Body())
	}
}

type blastReceiverArena struct {
	standingArena
	wall      Collision
	receivers []Target
}

func (a blastReceiverArena) Collision() Collision                { return a.wall }
func (a blastReceiverArena) MadeTargets(uint64, uint32) []Target { return a.receivers }

func TestBlastDamagesOnlyTheFirstExposedBarrierOnce(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	for _, row := range []struct {
		name string
		wall Collision
		want float64
	}{
		{name: "two rays to the same barrier", want: 160},
		{name: "wall before the barrier", wall: wallAt(2), want: 200},
		{name: "wall behind the barrier", wall: wallAt(5), want: 160},
	} {
		for _, launcher := range []string{"rocket", "script"} {
			t.Run(row.name+"/"+launcher, func(t *testing.T) {
				shooter := standingPlayer{teamed: newTeamed(0, 0x101, 0)}
				shooter.script = nil
				one := standingPlayer{teamed: newTeamed(1, 0x201, 1), feet: Vec{0, 0, 6}}
				two := standingPlayer{teamed: newTeamed(2, 0x203, 1), feet: Vec{0, 0, 7}}
				barrier := func(entity uint32, at float64) Target {
					return Target{Entity: entity, Pet: true, Team: 1, PetScript: madePet{entity}.Script,
						Hull: func(from, direction Vec, reach float64) (float64, bool) {
							d, _, hit := wallAt(at).RayHit(from, direction, reach, 0, nil)
							return d, hit
						}}
				}
				first, second := barrier(0x301, 3), barrier(0x302, 4)
				arena := blastReceiverArena{standingArena: standingArena{players: []Combatant{shooter, one, two}},
					wall: row.wall, receivers: []Target{second, first}}
				c := &Combat{cfg: Config{Arena: arena, Movers: movers, BlastFilter: 1, NoMods: true}, vitals: map[uint32]*Vitals{}}
				for _, id := range []uint32{shooter.Body(), one.Body(), two.Body(), first.Entity, second.Entity} {
					c.vitals[id] = NewVitals(id, 200, 0, 0)
				}
				if launcher == "rocket" {
					blast := &HitDef{Amount: 40, Reach: Reach{Enemies: true}, Rings: []Ring{{Radius: 8, Scalar: 1}}}
					c.blast(&Rocket{Shooter: shooter, Blast: blast}, Vec{0, 1, 0}, Target{})
				} else {
					c.Explode(shooter, Vec{0, 1, 0}, func(float64) float64 { return 40 }, 8)
				}
				if got := c.vitals[first.Entity].Total(); got != row.want {
					t.Errorf("first barrier health = %v, want %v", got, row.want)
				}
				for _, id := range []uint32{second.Entity, one.Body(), two.Body()} {
					if got := c.vitals[id].Total(); got != 200 {
						t.Errorf("health behind the first obstruction for %08X = %v, want 200", id, got)
					}
				}
			})
		}
	}
}

// madeBarrierArena is blastReceiverArena whose receivers are made barriers (Combat.isMadeBarrier).
type madeBarrierArena struct{ blastReceiverArena }

func (madeBarrierArena) IsMadeBarrier(uint32) bool { return true }

// TestARocketsDirectHitChargesItsBlastToTheBarrierWithNobodyBehind: a rocket that bursts on an enemy made barrier charges
// the barrier its explosion even when no body stands behind it, where no line of sight records the barrier (the impact's
// blastBlock in Combat.blast). Catches: a barrier hit in the open taking the impact alone.
func TestARocketsDirectHitChargesItsBlastToTheBarrierWithNobodyBehind(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	movers := mover.NewMovers(store, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	shooter := standingPlayer{teamed: newTeamed(0, 0x101, 0)}
	shooter.script = nil
	barrier := Target{Entity: 0x301, Pet: true, Team: 1, PetScript: madePet{0x301}.Script,
		Hull: func(from, direction Vec, reach float64) (float64, bool) {
			d, _, hit := wallAt(3).RayHit(from, direction, reach, 0, nil)
			return d, hit
		}}
	arena := madeBarrierArena{blastReceiverArena{standingArena: standingArena{players: []Combatant{shooter}}, receivers: []Target{barrier}}}
	c := &Combat{cfg: Config{Arena: arena, Movers: movers, BlastFilter: 1, NoMods: true}, vitals: map[uint32]*Vitals{}}
	for _, id := range []uint32{shooter.Body(), barrier.Entity} {
		c.vitals[id] = NewVitals(id, 200, 0, 0)
	}
	blast := &HitDef{Amount: 40, Reach: Reach{Enemies: true}, Rings: []Ring{{Radius: 8, Scalar: 1}}}
	c.blast(&Rocket{Shooter: shooter, Blast: blast}, Vec{0, 1, 3}, barrier)
	if got := c.vitals[barrier.Entity].Total(); got != 160 {
		t.Errorf("barrier health = %v after a 40 blast on it, want 160", got)
	}
}

// endingProjectiles is a projectile entity world whose end of an entity runs a graph's package on it (the grenade's 0x1C26
// n5 at its end), as the match's entities do when its end shows them.
type endingProjectiles struct {
	ProjectileEntities
	ended func(id uint32)
}

func (p endingProjectiles) Ended(id uint32, _ Vec, _ bool) { p.ended(id) }

// Baptiste's Biotic Launcher grenade that flew through his Amplification Matrix heals the allies around its end from its own
// entity's graph (0x29AD runs 0x1C26: n3 StateTrackTargets in a radius, n5 StateModifyHealth) under the matrix's modifiers, as
// its direct impact does: the area heal is doubled and Baptiste is told what the matrix added (0xD9B, Window of Opportunity
// 0x1902 n70). Catches: the shot's pass-through list (r.through) left on the rocket, so the made entity's heal (Modify,
// healFrom) meets no matrix: undoubled, and 0xD9B told to nobody.
func TestABioticGrenadesAreaHealThroughTheMatrixIsDoubledAndCredited(t *testing.T) {
	t.Parallel()
	const grenade = 0x29AD
	s := newMatrixScene(t)
	store := scripttest.Graphs(t)
	g := store.Graph(0x1C26)
	if g == nil || g.Node(5) == nil || g.Node(5).Class != "STUStatescriptStateModifyHealth" {
		t.Fatal("no graph 1C26 n5 StateModifyHealth")
	}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: grenade, World: &runtime.BaseWorld{},
		Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	inst.Instigator = s.healer.Body() // the grenade's graph runs as Baptiste's (the volley's launch)
	heal := inst.NodeState(g.Node(5))
	// n5's own package with its amount (#10428 * #17411: the volley's heal and its scale, written by the volley) as 30
	modify := data.Obj(heal.Field("m_modifyHealth"))
	if modify == nil {
		t.Fatal("1C26 n5 has no m_modifyHealth")
	}
	modify = maps.Clone(modify)
	modify["m_amount"] = 30.0
	amount, pkg := packageOf(heal, modify)
	if amount != 30 || !pkg.Healing {
		t.Fatalf("1C26 n5 is a package of %v (healing %v), want a heal of 30", amount, pkg.Healing)
	}
	s.allyVitals.Now[0] = 20 // room for the doubled heal under the ally's 200
	s.c.cfg.Projectile = endingProjectiles{ended: func(id uint32) {
		if id == grenade {
			s.c.Modify(heal, modify, s.ally.Body(), 1)
		}
	}}
	s.c.endEntity(&Rocket{Shooter: s.healer, Entity: grenade, through: []uint32{s.matrixEntity}})
	if want := 20 + 2*amount; s.allyVitals.Now[0] != want {
		t.Fatalf("the ally has %v after the grenade's %v area heal through the matrix from 20, want %v", s.allyVitals.Now[0], amount, want)
	}
	if added, healed := s.healAmplified(); added != amount || healed != s.ally.Body() {
		t.Errorf("1902 took %v for %#x, want the %v the matrix added for the ally %#x", added, healed, amount, s.ally.Body())
	}
}
