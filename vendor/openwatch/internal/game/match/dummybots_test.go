// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: the Practice Range's training partner computer (map entity 0x3963, graph 0x265F) making no partner: its Destroy
// Dummy Bot (STUStatescriptActionRemoveDummy, n34) and Create Dummy Bot (STUStatescriptActionRequestDummy, n35) ran as plain nodes, so no Tracer (hero 075:...003) of
// team 1 stood at its spawn point 0x3992.
func TestThePracticeRangeComputerMakesItsTrainingPartner(t *testing.T) {
	t.Parallel()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.drive(2, actor{p, steady(input{})})
	var partner *Player
	for _, b := range s.a.m.heroBots() {
		if b.bot.dummy {
			if partner != nil {
				t.Fatalf("two dummy bots: %s and %s", partner.Describe(), b.Describe())
			}
			partner = b
		}
	}
	if partner == nil {
		t.Fatal("the computer made no training partner")
	}
	if partner.hero.GUID != guidname.HeroTracer || partner.team != 1 || partner.bot.dummySlot != 0 || !partner.hasBody {
		t.Fatalf("partner %s hero %016X team %d slot %d body %v", partner.Describe(), partner.hero.GUID, partner.team, partner.bot.dummySlot, partner.hasBody)
	}
	at := partner.mover.Position
	if d := (at[0]-34.24)*(at[0]-34.24) + (at[2]-22.97)*(at[2]-22.97); d > 1 {
		t.Fatalf("the partner stands at %v, not at the spawn point 0x3992 (34.24, 1.99, 22.97)", at)
	}
	if partner.bodyScript == nil || partner.bot.failed == partner.body {
		t.Fatalf("the partner runs no body script")
	}
}

// (The scene is the Practice Range, whose computer holds team 1 slot 0 with its Tracer: slot 2 is the test's.)
// Catches: a Destroy Dummy Bot leaving the bot of its team and slot, and a Create into a held slot making a second bot or
// replacing the first ("so long as the slot is available", 07C CA6B: 0x265F destroys its partner before each Create).
func TestADummyBotsSlotHoldsOneBotAndItsDestroyTakesItAway(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	m := s.a.m
	var tracer, soldier uint64
	for _, h := range m.spawnable().All() {
		switch h.Name {
		case "Tracer":
			tracer = h.GUID
		case "Soldier: 76":
			soldier = h.GUID
		}
	}
	host := objectHost{m}
	first, ok := host.CreateDummyBot(nil, nodes.DummyBot{Hero: tracer, Team: 1, Slot: 2})
	if !ok {
		t.Fatal("no dummy bot made")
	}
	if second, ok := host.CreateDummyBot(nil, nodes.DummyBot{Hero: soldier, Team: 1, Slot: 2}); ok {
		t.Fatalf("a create into the held slot made %08X (first %08X)", second, first)
	}
	s.drive(0.2, actor{p, steady(input{})})
	var held []*Player
	for _, b := range m.heroBots() {
		if b.bot.dummy && b.bot.dummySlot == 2 {
			held = append(held, b)
		}
	}
	if len(held) != 1 || held[0].entity != first || held[0].hero.GUID != tracer {
		for _, b := range held {
			t.Logf("%s %08X team %d slot %d gone %v", b.Describe(), b.entity, b.team, b.bot.dummySlot, b.gone)
		}
		t.Fatalf("slot 2 of team 1 holds %d bots", len(held))
	}
	host.DestroyDummyBot(nil, 0, 2) // another team's slot: nothing
	host.DestroyDummyBot(nil, 1, 2)
	for _, b := range m.heroBots() {
		if b.bot.dummy && b.bot.dummySlot == 2 {
			t.Fatalf("the destroyed dummy bot %s is still in the match", b.Describe())
		}
	}
	if _, shown := p.shown[first]; shown {
		t.Fatalf("the player still has the destroyed bot's entity")
	}
}

// Catches: the training partner standing with no AI controller (tb6): her body (the hero gameplay entity 0x1) names the AI
// definition 0x1853 in m_aiController, whose graphs (root 0x456; 0xC04, 0xD81, 0xC83) a controller playing her body runs, as the
// training bots' controllers run theirs.
func TestTheTrainingPartnersAIControllerRunsItsHerosAIGraphs(t *testing.T) {
	t.Parallel()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.drive(2, actor{p, steady(input{})})
	var partner *Player
	for _, b := range s.a.m.heroBots() {
		if b.bot.dummy {
			partner = b
		}
	}
	if partner == nil {
		t.Fatal("the computer made no training partner")
	}
	if ai := s.a.m.deps.Graphs.Bodies()[partner.ownBodyGUID()].AI; ai&0xFFFFFFFF != 0x1853 {
		t.Fatalf("the partner's body names AI definition %016X, not 0x1853", ai)
	}
	br := partner.bot.brain
	if br == nil || br.failed || br.script == nil {
		t.Fatalf("the partner has no AI controller (brain %v)", br)
	}
	if br.script.Comp.Running(0x456) == nil {
		t.Fatal("the partner's AI controller does not run the hero AI's root 0x456")
	}
	facts, ok := br.script.World.FilterFacts(partner.entity)
	if !ok || facts.Pawn != partner.body || !facts.Bot {
		t.Fatalf("the controller %08X's facts %+v: its pawn is not the partner's body %08X", partner.entity, facts, partner.body)
	}
}

// Catches: a hero whose body names an AI of its own (m_aiController: Zenyatta 0x1468, Torbjörn 0x1667) getting no AI controller
// (ce1): the graph data lacked those definitions, so heroAIGraphs was empty and heroBrainOf made nothing. The controller of
// such a body runs its AI's own graphs: the root 0x456 and Zenyatta's 0xBBB (whose SendGameMessage nodes send the orbs'
// 0x5EA/0x5EB) or Torbjörn's 0xC7C.
func TestAHeroWithItsOwnAIDefinitionGetsAnAIControllerRunningIt(t *testing.T) {
	t.Parallel()
	for name, own := range map[string]int{"Zenyatta": 0xBBB, "Torbjörn": 0xC7C} {
		s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		s.a.spawn(p)
		s.a.pick(p, heroNamed(t, name))
		s.drive(2, actor{p, steady(input{})})
		graphs, _ := s.a.m.heroAIGraphs(p)
		if !slices.Contains(graphs, own) || !slices.Contains(graphs, 0x456) {
			t.Errorf("%s: AI graphs %X, want 0x456 and %#x", name, graphs, own)
			continue
		}
		p.bot = &heroBot{dummy: true} // as the Practice Range's computer makes its training partner
		br := s.a.m.heroBrainOf(p)
		if br == nil || br.failed || br.script == nil || br.script.Comp.Running(0x456) == nil || br.script.Comp.Running(own) == nil {
			t.Errorf("%s: no AI controller running 0x456 and %#x (brain %v)", name, own, br)
		}
	}
}

// Catches: a reader of the dummy mark 0x5C89 (dummyBotVar) on a dummy bot's own entity seeing the training partner as a player.
// Both read it through the body's controller, the participant, whose variables the body's component answers (scriptOf):
// the computer 0x265F n1 tracks, 1.75 m about it, the targets whose controller lacks it (GetEntityController(target).0x5C89
// false and target.0x7139 false), so the player at the computer is tracked and the partner beside him is not; Sombra's
// 0x0B1B n50 widens its cone to 45 degrees for an owner whose possessor is an AI bot or has it (IsEntityAIBot ||
// possessor.0x5C89, else 30 times the ruleset's #9584), so the partner's body reads 45 and the player's does not.
func TestTheDummyMarksReadersSeeTheTrainingPartnerAsADummy(t *testing.T) {
	t.Parallel()
	s, p, partner := practicePartner(t)
	m := s.a.m
	s.a.pick(p, heroGUID(t, m.deps, "Soldier: 76")) // live the player plays a hero
	s.drive(0.2, actor{p, steady(input{})})
	cone := m.deps.Graphs.Graph(0x0B1B).Node(50).Field("m_coneWidthInDegrees")
	coneOf := func(q *Player) float64 {
		if q.bodyScript == nil {
			t.Fatalf("%s runs no body script", q.Describe())
		}
		for _, inst := range q.bodyScript.Comp.Instances() {
			return expr.Float(expr.Evaluate(cone, inst.Context(nil)))
		}
		t.Fatalf("%s runs no graph", q.Describe())
		return 0
	}
	scale := 0.0 // the player's #9584 (Soldier: 76 holds none: 0)
	if v := p.bodyScript.Comp.EntityVar(9584, false); v != nil {
		scale = expr.Float(v.Value())
	}
	if dummy, player := coneOf(partner), coneOf(p); dummy != 45 || player != 30*scale {
		t.Errorf("0x0B1B n50's cone on the partner's body %.1f and on the player's %.1f, want 45 and %.1f", dummy, player, 30*scale)
	}
	var computer *mapobjs.Runner
	for _, entity := range m.objects.All() {
		if r := m.objects.Runner(entity); r.Comp != nil && r.Comp.Running(0x265F) != nil {
			computer = r
		}
	}
	if computer == nil {
		t.Fatal("no map object runs the computer's graph 0x265F")
	}
	at := computer.Position
	tracked := map[uint32]bool{}
	for i := 0; i < 10; i++ {
		p.mover.Relocate([3]float64{at[0] + 0.5, at[1], at[2]})
		partner.mover.Relocate([3]float64{at[0] - 0.5, at[1], at[2]})
		s.drive(0.1, actor{p, steady(input{})})
		if v := computer.Comp.Running(0x265F).FindVar(expr.InstanceScope, 375, false); v != nil {
			for _, e := range expr.Entities(v.Value()) {
				tracked[e] = true
			}
		}
	}
	if !tracked[p.body] && !tracked[p.entity] || tracked[partner.body] || tracked[partner.entity] {
		t.Errorf("0x265F n1 tracked %v; want the player (body %08X) and not the partner (body %08X)", tracked, p.body, partner.body)
	}
}
