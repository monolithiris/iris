// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// The training bots' AI is their spawners' graphs run for their controllers: the patrol's (0xB8E) waits and route walk its
// bots off their spawners' places, and the shooter's (0xB92) trigger fires its bots' guns once the engine's "spawned" has
// quieted them for 2.75 s, where the bots walked and fired by hand-written timings.
func TestTheTrainingBotsWalkAndFireAsTheirSpawnersGraphsSay(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	if len(m.bots) == 0 {
		t.Skip("no training bots in the data")
	}
	start := map[uint32][3]float64{}
	for _, b := range m.bots {
		start[b.NoticeEntity] = b.Position
	}
	a.run(8)
	walked, fired := 0, 0
	for _, b := range m.bots {
		br := m.brains[b.NoticeEntity]
		if br == nil || br.failed {
			if len(b.Graphs()) > 0 {
				t.Errorf("the bot %08X has graphs %v and no AI", b.Entity, b.Graphs())
			}
			continue
		}
		s := start[b.NoticeEntity]
		if math.Hypot(b.Position[0]-s[0], b.Position[2]-s[2]) > 1 {
			walked++
		}
		if g := m.guns[b]; g != nil && g.fired > 0 {
			fired++
		}
	}
	if walked == 0 || fired == 0 {
		t.Errorf("%d bots walked and %d fired in 8 s", walked, fired)
	}
}

// A respawned bot keeps its controller's AI, and a bot replaced by one of another controller lets its controller's AI go, its
// script retired, where the match kept every brain it ever made.
func TestABotThatGoesLetsItsAIGo(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	var b *bots.Bot
	for _, bot := range m.bots {
		if m.brainOf(bot) != nil {
			b = bot
			break
		}
	}
	if b == nil {
		t.Skip("no training bot with an AI in the data")
	}
	respawned := bots.Respawned(b, b.Entity+0x100, m.tick)
	if !(arena{m}).ReplaceBot(b, respawned) || m.brains[b.NoticeEntity] == nil {
		t.Fatalf("a respawned bot lost its controller's AI")
	}
	gone := bots.Respawned(respawned, respawned.Entity+0x100, m.tick)
	gone.NoticeEntity = 0
	br := m.brains[b.NoticeEntity]
	if !(arena{m}).ReplaceBot(respawned, gone) {
		t.Fatal("the bot was not replaced")
	}
	if _, kept := m.brains[b.NoticeEntity]; kept {
		t.Errorf("the controller %08X's AI is kept after its bot went", b.NoticeEntity)
	}
	if !br.script.Retired() {
		t.Errorf("the gone controller's script is not retired")
	}
}

// A bot's movement records carry its body's gravity scale, its mover record's gravity_scale, and a definition with no mover record
// the default body's, where both were a hand 1.75.
func TestABotsGravityIsItsBodysRecord(t *testing.T) {
	t.Parallel()
	d := testDeps(t)
	m := newBenchWith(t, practice([2]int{1, 1}), nil).m
	for _, b := range m.bots {
		data, ok := d.Movers.Find(b.Body, d.Log)
		if !ok {
			continue
		}
		if got := d.gravityOf(b.Body); got != data.GravityScale || got == 0 {
			t.Errorf("the bot %08X's gravity %v, want its record's %v", b.Entity, got, data.GravityScale)
		}
	}
	if got, want := d.gravityOf(0), d.Movers.Default().GravityScale; got != want {
		t.Errorf("no record: gravity %v, want the default body's %v", got, want)
	}
}

// Catches: the bots' AI controller definition's own graphs never running. Every bot body (1403, 143E, 146E, 14ED) names its AI
// controller.1404 in m_defaultController, whose roots are the idle 0xBC1 and 0xC10; the match
// ran only the spawner's graph, so the six bots without one had no AI at all and the others no idle behaviour under theirs.
func TestEveryTrainingBotsControllerRunsItsDefinitionsGraphs(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	if len(m.bots) == 0 {
		t.Skip("no training bots in the data")
	}
	start := map[uint32][3]float64{}
	for _, b := range m.bots {
		start[b.NoticeEntity] = b.Position
	}
	a.run(8)
	const idle, other = 0xBC1, 0xC10
	for _, b := range m.bots {
		if s := start[b.NoticeEntity]; len(b.Graphs()) == 0 && math.Hypot(b.Position[0]-s[0], b.Position[2]-s[2]) > 0.5 {
			t.Errorf("the standing bot %08X left its spawner's place by the idle graph: %v -> %v", b.Entity, s, b.Position)
		}
		br := m.brainOf(b)
		if br == nil {
			t.Errorf("the bot %08X (%s, spawner graphs %v) has no AI", b.Entity, b.Name, b.Graphs())
			continue
		}
		for _, g := range append([]int{idle, other}, b.Graphs()...) {
			if br.script.Comp.Running(g) == nil {
				t.Errorf("the bot %08X's controller does not run %04X", b.Entity, g)
			}
		}
	}
}

// A training bot's gun (0xBA3) hits for the setting 0x1961's default, 8, not 19: its damage asks D3EB8D87(DB742151(self)),
// whether its controller carries the AI's component 0x5C, which the bot's AI controller does (its definition ...1404), and the
// game setting STUConfigVarGetAITuningValue then gives 8. Before, the gun had no controller and the body was the one taken for an AI: 19.
func TestATrainingBotsGunHitsForTheSettingAsItsControllerIsAnAI(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	a.run(1)
	checked := 0
	for _, b := range m.bots {
		g := m.gunOf(b)
		if g == nil || g.script == nil || b.NoticeEntity == 0 {
			continue
		}
		for _, inst := range g.script.Comp.Instances() {
			if inst.Graph == nil || inst.Graph.Index != 0xBA3 {
				continue
			}
			for _, node := range inst.Graph.Nodes {
				if node.Class != "STUStatescriptStateWeaponVolley" {
					continue
				}
				hit, _ := node.Fields["m_projectileImpact"].(data.Object)
				modify, _ := hit["m_modifyHealth"].(data.Object)
				if modify == nil {
					continue
				}
				checked++
				if got := expr.ToFloat(inst.Evaluate(modify["m_amount"], nil), -1); got != 8 {
					t.Errorf("the bot %08X's volley (0xBA3 n%d) hits for %v, want 8", b.Entity, node.Pos, got)
				}
			}
		}
	}
	if checked == 0 {
		t.Skip("no training bot runs 0xBA3")
	}
}

// Each training bot's AI controller draws its own random waits (the shooter's 0xB92 n2/n3 Wait 1.75-2.5 s), so the three
// shooters' bursts drift apart, where every controller's stream was seeded alike and the three fired in lockstep.
func TestTheTrainingBotShootersDrawTheirOwnBurstWaits(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	var shooters []*bots.Bot
	for _, b := range m.bots {
		for _, g := range b.Graphs() {
			if g == 0xB92 {
				shooters = append(shooters, b)
			}
		}
	}
	if len(shooters) < 2 {
		t.Skip("fewer than two shooters in the data")
	}
	counts := make([][]int, len(shooters))
	for step := 0; step < 120; step++ {
		a.run(0.1)
		for i, b := range shooters {
			n := 0
			if g := m.guns[b]; g != nil {
				n = g.fired
			}
			counts[i] = append(counts[i], n)
		}
	}
	if counts[0][len(counts[0])-1] == 0 {
		t.Fatalf("the shooter %08X never fired in 12 s", shooters[0].Entity)
	}
	same := true
	for i := 1; i < len(counts) && same; i++ {
		for k := range counts[0] {
			if counts[i][k] != counts[0][k] {
				same = false
				break
			}
		}
	}
	if same {
		t.Errorf("the %d shooters fired in lockstep for 12 s: %v", len(shooters), counts[0])
	}
}

// Every script of a match draws from ONE stream (scriptRand): the client's statescript random is the game thread's one
// SFMT generator, not a stream per instance or entity. Two AI
// controllers take the same source, the match's, and draws from it go on in turn, so the second controller's first draw
// is not the first's.
func TestEveryScriptOfAMatchDrawsFromTheOneStream(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	a.run(0.1)
	if m.random == nil {
		t.Fatal("the match has no script stream")
	}
	n := 0
	for controller, br := range m.brains {
		if br.script == nil {
			continue
		}
		if got := br.script.Comp.Rand(); got != m.random {
			t.Fatalf("the controller %08X draws from its own stream, not the match's", controller)
		}
		n++
	}
	if n < 2 {
		t.Skip("fewer than two AI controllers in the data")
	}
}

// A training bot's AI controller reaches the clients as stock makes it: the definition its body names (m_defaultController, ...1404),
// whose STUAIBot the client builds as component 92, with 26, the possessor 44 naming the bot's body and 92's hero (the
// name CD7F3617 gives it), and no 29 (the definition builds none, the client would refuse the frame); a respawned
// bot's controller is told its new body.
// Catches: the name-only player controller (guidname.EntityPlayer with 29) that left the client without 92 (D3EB8D87 false) and
// without the body's controller (F7262B36 unanswered) for every training bot.
func TestATrainingBotsControllerIsItsAIDefinitionWithTheBodyAndTheHero(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	checked := 0
	for _, b := range m.bots {
		def, ok := m.botControllerDefinition(b)
		if !ok {
			continue
		}
		checked++
		if hero, ok := m.botControllerHero(b.NoticeEntity); !ok || hero != b.Hero {
			t.Errorf("bot %08X: HeroOf its controller %#x (%v), want its hero %#x (75, the kill feed's victim portrait)", b.Entity, hero, ok, b.Hero)
		}
		r, err := m.botNoticeCreate(0, b)
		if err != nil {
			t.Fatal(err)
		}
		if r.Definition != def || def != m.deps.Graphs.Bodies()[b.Body].Controller {
			t.Errorf("bot %08X: controller definition %#x, want its body's %#x", b.Entity, r.Definition, def)
		}
		if slices.Contains(r.Declared, 44) || !slices.Contains(r.Declared, 75) || !slices.Contains(r.Declared, 92) || slices.Contains(r.Declared, 29) {
			t.Errorf("bot %08X: the controller's create names %v, want 75 and 92, no 44 (an update names the body) and no 29", b.Entity, r.Declared)
		}
		u := arena{m}.BotControllerUpdate(b)
		if u == nil || u.Entity != b.NoticeEntity || u.Op != world.OpUpdate {
			t.Fatalf("bot %08X: no update of its controller for a respawn (%+v)", b.Entity, u)
		}
		ur, err := u.Build(0)
		if err != nil || !slices.Equal(ur.Declared, []int{44}) {
			t.Errorf("bot %08X: respawn update %v (%v), want 44 alone", b.Entity, ur, err)
		}
	}
	if checked == 0 {
		t.Skip("no training bot whose body names an AI controller definition")
	}
}

// pacedFloor is a flat floor whose way searches are spared at will (bots.Pacer); it counts the searches.
type pacedFloor struct {
	spare    bool
	searches int
}

func (f *pacedFloor) Ground(x, z, top, bottom float64) (float64, bool) { return 0, true }
func (f *pacedFloor) Way(from, to [3]float64) ([][3]float64, bool)     { f.searches++; return nil, false }
func (f *pacedFloor) Spare(*bots.Bot, [3]float64, [3]float64) bool     { return f.spare }

// Catches: a bot that walks on, or ends its walk, while its leg waits for its way search, and a queue that starves a bot or keeps a bot
// that asks no more. One search a tick goes to the bot that has waited longest; a bot whose leg waits goes without keys and sets off
// once it is spared.
func TestTheTrainingBotsSearchOneWayATickTheLongestWaitingFirst(t *testing.T) {
	m := &Match{}
	a, b, c := &bots.Bot{}, &bots.Bot{}, &bots.Bot{}
	m.bots = []*bots.Bot{a, b, c}
	for _, step := range []struct {
		tick int
		who  []*bots.Bot
		want []bool
	}{
		{1, []*bots.Bot{a, b, c}, []bool{true, false, false}}, // b and c wait from tick 1
		{2, []*bots.Bot{a, c, b}, []bool{false, false, true}}, // b's turn: the first of the two that waited longest
		{3, []*bots.Bot{a}, []bool{false}},                    // kept for c, which asks no more; a waits from 3
		{4, []*bots.Bot{a}, []bool{true}},                     // c no longer waits: a's turn
		{5, []*bots.Bot{c, a}, []bool{true, false}},           // none waits: the first to ask
	} {
		m.tick = step.tick
		m.queueWays(step.tick)
		var got []bool
		for _, x := range step.who {
			got = append(got, m.spareWay(x))
		}
		if !slices.Equal(got, step.want) {
			t.Fatalf("tick %d: spared %v, want %v", step.tick, got, step.want)
		}
	}

	f := &pacedFloor{}
	bot := bots.New(bots.Entity, bots.Spawner{}, bots.HeroData{}, nil, bots.Speeds{Run: 4.5, Accel: 20, Brake: 67.5})
	to := [3]float64{0, 0, 10}
	bot.Goal(&to, 0)
	for tick := 1; tick <= 3; tick++ {
		bot.Step(tick, 0.016, f)
	}
	if f.searches != 0 || bot.Walking() || bot.Position != ([3]float64{}) {
		t.Fatalf("a bot waiting for its search: %d searches, walking %v at %v", f.searches, bot.Walking(), bot.Position)
	}
	f.spare = true
	for tick := 4; tick <= 30; tick++ {
		bot.Step(tick, 0.016, f)
	}
	if f.searches != 1 || !bot.Walking() || bot.Position[2] <= 0 {
		t.Fatalf("a spared bot: %d searches, walking %v at %v", f.searches, bot.Walking(), bot.Position)
	}
	f.spare = false
	back := [3]float64{0, 0, -10}
	bot.Goal(&back, 0)
	was := bot.Position
	for tick := 31; tick <= 60; tick++ {
		bot.Step(tick, 0.016, f)
		if bot.Throttles() != ([2]int{}) || bot.Outcome() != bots.Walking {
			t.Fatalf("tick %d: a bot waiting for its search holds keys %v or ended its walk", tick, bot.Throttles())
		}
	}
	if f.searches != 1 || bot.Position[2] < was[2] || bot.Velocity != ([3]float64{}) {
		t.Fatalf("a bot waiting mid-walk: %d searches, at %v from %v, speed %v", f.searches, bot.Position, was, bot.Velocity)
	}
	f.spare = true
	for tick := 61; tick <= 90; tick++ {
		bot.Step(tick, 0.016, f)
	}
	if f.searches != 2 || bot.Position[2] >= was[2] {
		t.Fatalf("a bot spared mid-walk: %d searches, at %v", f.searches, bot.Position)
	}
}
