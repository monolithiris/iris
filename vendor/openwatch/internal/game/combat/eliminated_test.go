// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stats"
	"openwatch/internal/jamcodec"
)

// told is a combatant whose body script notes the game messages it is sent.
type told struct {
	Combatant
	slot     int
	body     uint32
	record   *stats.Record
	script   *driver.BodyScript
	messages []uint64
}

func newTold(slot int, body uint32) *told {
	p := &told{slot: slot, body: body, record: stats.NewRecord()}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body})
	comp.Mirror = func(message uint64) *runtime.Component {
		p.messages = append(p.messages, message)
		return nil
	}
	p.script = &driver.BodyScript{Comp: comp}
	return p
}

func (p *told) Slot() int                              { return p.slot }
func (p *told) Gone() bool                             { return false }
func (p *told) Connected() bool                        { return true }
func (p *told) Body() uint32                           { return p.body }
func (p *told) PlayerEntity() uint32                   { return p.body - 1 } // the player entity before its body, as a match numbers them
func (p *told) Name() string                           { return fmt.Sprintf("player %d", p.slot) }
func (p *told) Stats() *stats.Record                   { return p.record }
func (p *told) Script() *driver.BodyScript             { return p.script }
func (p *told) QueueReliable(uint32, jamcodec.Message) {}

// A player whose damage earns an elimination of a death they did not finish is told guidname.MessageEliminated (the listeners' branch
// without the final blow), as an ability's graph refunds on it; the killer is told it by the death itself, not here.
func TestAPlayerCreditedWithAnEliminationIsToldIt(t *testing.T) {
	t.Parallel()
	killer, helper := newTold(0, 0x101), newTold(1, 0x102)
	c := &Combat{}
	v := &Vitals{attacks: []Attack{{By: helper, Amount: 50}}}
	c.creditOthers(v, killer, nil, 0x200, 0x200)
	if len(helper.messages) != 1 || helper.messages[0] != guidname.MessageEliminated {
		t.Fatalf("the credited player was sent %#x, want Eliminated once", helper.messages)
	}
	if len(killer.messages) != 0 {
		t.Fatalf("the killer was sent %#x by the credits, want nothing", killer.messages)
	}
}

// toldPet is a pet that fights for a master (a match's madeGun): its own slot, its master's credit.
type toldPet struct {
	Combatant
	slot   int
	master Combatant
}

func (p *toldPet) Slot() int                          { return p.slot }
func (p *toldPet) Gone() bool                         { return false }
func (p *toldPet) Stats() *stats.Record               { return p.master.Stats() }
func (p *toldPet) MasterCombatant() (Combatant, bool) { return p.master, true }
func (p *toldPet) Connected() bool                    { return false } // no client: a madeGun
func (p *toldPet) Body() uint32                       { return uint32(0x300 + p.slot) }
func (p *toldPet) Name() string                       { return fmt.Sprintf("pet %d", p.slot) }

// Catches (#450 review): a master told Eliminated once for his own credit and once for each pet of his that also hurt the
// victim, or by the final blow and again by a credit, so his mode controller (0x0EEA/0x0EF0 n16 -> n20) counted the kill twice.
// Each receiver is told once a death.
func TestAMasterAndHisPetsAreToldOneEliminationOfADeath(t *testing.T) {
	t.Parallel()
	for _, k := range []struct {
		name              string
		killerIsTheTurret bool
	}{{"he kills, his turrets helped", false}, {"his turret kills, he and another turret helped", true}} {
		master, other := newTold(0, 0x101), newTold(1, 0x102)
		turret, sentry := &toldPet{slot: 2000, master: master}, &toldPet{slot: 2001, master: master}
		var killer Combatant = master
		attacks := []Attack{{By: turret, Amount: 20}, {By: sentry, Amount: 20}, {By: other, Amount: 20}}
		if k.killerIsTheTurret {
			killer = turret
			attacks = append(attacks, Attack{By: master, Amount: 20})
		}
		c := &Combat{}
		c.creditOthers(&Vitals{attacks: attacks}, killer, nil, 0x200, 0x200)
		if len(master.messages) != 0 {
			t.Errorf("%s: the master was sent %#x by the credits, want nothing (the final blow tells him)", k.name, master.messages)
		}
		if len(other.messages) != 1 {
			t.Errorf("%s: the other player was sent %#x, want Eliminated once", k.name, other.messages)
		}
	}
}

// TestDoomfistsKillLinesReadTheBlowsTagsFromEliminated: Rocket Punch's kill line copies guidname.MessageEliminated's 0x355 into #7287 at its
// entry (0D06 n172) and begins only when #7287 holds the punch's tag 0x2C26 (n105; Meteor Strike's 0C51 n147 tests 0x2AC4
// the same way), so guidname.MessageEliminated carries the killing blow's tags as 0x355 as well as 0x3D; a credit without the final blow
// carries none. Catches: 0x355 left out (#7287 empty, 0D06 n110 and 0C51 n142 never begin).
func TestDoomfistsKillLinesReadTheBlowsTagsFromEliminated(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	for _, tc := range []struct {
		graph, gate int
		tag         uint64
	}{{0x0D06, 105, guidname.IdentifierRocketPunchTag}, {0x0C51, 147, guidname.IdentifierMeteorStrikeTag}} {
		g := store.Graph(tc.graph)
		if g == nil || g.Node(tc.gate) == nil {
			t.Fatalf("no graph %04X n%d", tc.graph, tc.gate)
		}
		for _, blow := range []uint64{tc.tag, 0x0D80000000000001} {
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x101, World: &runtime.BaseWorld{},
				Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			if c.SendMessage(guidname.MessageEliminated, &runtime.Params{ByID: eliminatedParams(0x101, 0x200, true, false, false, false, false, []uint64{blow})}, 0x101) == 0 {
				t.Fatalf("%04X takes no Eliminated", tc.graph)
			}
			c.RunFrame(1, nil)
			got := expr.Truthy(inst.Evaluate(g.Node(tc.gate).Field("m_condition"), nil))
			if want := blow == tc.tag; got != want {
				t.Errorf("%04X n%d after Eliminated with blow tag %#x: %v, want %v", tc.graph, tc.gate, blow, got, want)
			}
		}
	}
	if p := eliminatedParams(0x101, 0x200, false, false, true, true, false, []uint64{guidname.IdentifierRocketPunchTag}); len(p[paramBlowTags].(expr.Array)) != 0 {
		t.Errorf("a credit without the final blow: 0x355 = %v, want empty", p[paramBlowTags])
	}
}

// Catches: a credit without the final blow told with no tags, so a graph that counts eliminations by the tag of the
// receiver's own hit never counts a credited one. 0x0043 n5 (uid 116) copies 0x3D into #510 and 0x355 into #7287 and the
// melee tag 0x302 on the first counts melee eliminations, on the second melee final blows: 0x3D carries the credited
// player's own hit's tags, 0x355 only the final blow's.
func TestACreditWithoutTheFinalBlowCarriesItsOwnHitsTags(t *testing.T) {
	t.Parallel()
	const melee, shot = 0x0D80000000000302, 0x0D80000000000001
	helper, other := newTold(1, 0x102), newTold(2, 0x103)
	v := &Vitals{}
	v.recordAttack(helper, 0, 30, []uint64{shot})
	v.recordAttack(other, 0, 10, []uint64{shot})
	v.recordAttack(helper, 0, 20, []uint64{melee})
	tags := v.creditTags(helper)
	if len(tags) != 1 || tags[0] != melee {
		t.Fatalf("the helper's credit tags are %#x, want its last hit's (melee)", tags)
	}
	p := eliminatedParams(0x102, 0x200, false, false, true, false, false, tags)
	if got := p[paramTags].(expr.Array); len(got) != 1 || got[0] != (expr.Asset{GUID: melee}) {
		t.Errorf("a credit's 0x3D = %v, want the helper's own hit's tag", got)
	}
	if got := p[paramBlowTags].(expr.Array); len(got) != 0 {
		t.Errorf("a credit's 0x355 = %v, want empty: it is the final blow's", got)
	}
	if p[paramCrit] != false {
		t.Errorf("a credit's critical = %v, want false", p[paramCrit])
	}
}

// TestReapersWasteNotReadsTheSoloFlagFromEliminated: graph 0x19 copies guidname.MessageEliminated's 0x356 into #7286 at its
// entry (n82) and counts Waste Not, Want Not (criterion 1BC2) only while #7286 is true (n79), so the final blow of a solo kill
// carries 0x356 true; a kill with an assister or a credit without the final blow carries it false. Catches: 0x356 left out
// (n79 never passes and the criterion never fires, as on 2026-11-17 in match 4703).
func TestReapersWasteNotReadsTheSoloFlagFromEliminated(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0x19)
	if g == nil || g.Node(79) == nil {
		t.Fatal("no graph 0019 n79")
	}
	for _, tc := range []struct {
		name              string
		final, solo, want bool
	}{{"a solo final blow", true, true, true}, {"a final blow with an assister", true, false, false},
		{"a credit without the final blow", false, true, false}} {
		c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x101, World: &runtime.BaseWorld{},
			Registry: nodes.New(), Graphs: store})
		inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		p := eliminatedParams(0x101, 0x200, tc.final, false, false, tc.solo, false, []uint64{0x0D800000000003BF})
		if p[paramSolo] != tc.want {
			t.Errorf("%s: 0x356 = %v, want %v", tc.name, p[paramSolo], tc.want)
		}
		if c.SendMessage(guidname.MessageEliminated, &runtime.Params{ByID: p}, 0x101) == 0 {
			t.Fatal("0019 takes no Eliminated")
		}
		c.RunFrame(1, nil)
		if got := expr.Truthy(inst.Evaluate(g.Node(79).Field("m_condition"), nil)); got != tc.want {
			t.Errorf("%s: 0019 n79 = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A death with an assister is not solo (creditOthers), so the killer's Eliminated carries 0x356 false.
func TestAKillWithAnAssisterIsNotSolo(t *testing.T) {
	t.Parallel()
	killer, helper := newTold(0, 0x101), newTold(1, 0x102)
	c := &Combat{}
	if _, solo := c.creditOthers(&Vitals{}, killer, nil, 0x200, 0x200); !solo {
		t.Error("a death nobody else touched is not solo")
	}
	if _, solo := c.creditOthers(&Vitals{attacks: []Attack{{By: helper, Amount: 50}}}, killer, nil, 0x200, 0x200); solo {
		t.Error("a death with a helper's damage is solo")
	}
}

// TestClearingTheAreaReadsTheEnvironmentalFlagFromEliminated: Clearing the Area (0x7B, criterion 1BBF) and Hog Wild (0x1EF)
// copy guidname.MessageEliminated's 0x142 into #2792 at their entry and count the kill only while it is true (0x7B n29,
// 0x1EF n43), so the final blow of the world's kill carries 0x142 true; any other kill, and a credit without the final blow,
// carry it false. Catches: 0x142 left out (n29 and n43 never pass).
func TestClearingTheAreaReadsTheEnvironmentalFlagFromEliminated(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	for _, gate := range []struct{ graph, node int }{{0x7B, 29}, {0x1EF, 43}} {
		g := store.Graph(gate.graph)
		if g == nil || g.Node(gate.node) == nil {
			t.Fatalf("no graph %04X n%d", gate.graph, gate.node)
		}
		for _, tc := range []struct {
			name                       string
			final, environmental, want bool
		}{{"the world's kill", true, true, true}, {"a kill by a hit", true, false, false},
			{"a credit without the final blow", false, true, false}} {
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x101, World: &runtime.BaseWorld{},
				Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			p := eliminatedParams(0x101, 0x200, tc.final, false, false, false, tc.environmental, nil)
			if c.SendMessage(guidname.MessageEliminated, &runtime.Params{ByID: p}, 0x101) == 0 {
				t.Fatalf("%04X takes no Eliminated", gate.graph)
			}
			c.RunFrame(1, nil)
			if got := expr.Truthy(inst.Evaluate(g.Node(gate.node).Field("m_condition"), nil)); got != tc.want {
				t.Errorf("%04X n%d, %s: %v, want %v", gate.graph, gate.node, tc.name, got, tc.want)
			}
		}
	}
}
