// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// practicePartner is the Practice Range scene with its training partner made (two seconds in), and the partner.
func practicePartner(t *testing.T) (*scene, *Player, *Player) {
	t.Helper()
	s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.drive(2, actor{p, steady(input{})})
	for _, b := range s.a.m.heroBots() {
		if b.bot.dummy {
			if b.bot.brain == nil || b.bot.brain.failed {
				t.Fatalf("the partner %s has no AI controller", b.Describe())
			}
			return s, p, b
		}
	}
	t.Fatal("the computer made no training partner")
	return nil, nil, nil
}

// aiTestBot is a Skirmish on Workshop Expanse, with no foe about, and a test command's Tracer that is no passive target: she
// plays her hero's AI (heroBot.fights), which a dummy bot such as the training partner does not.
func aiTestBot(t *testing.T) (*scene, *Player, *Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapWorkshopExpanse, guidname.ModeSkirmish, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Skirmish data")
	}
	s := &scene{t: t, a: newBenchWith(t, game, nil), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guidname.HeroTracer)
	for sec := 0; sec < 90 && !p.hasBody; sec++ {
		s.a.run(1)
	}
	mapLoaded(t, s.a.m)
	info, err := s.a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Team: gamehost.BotSelf, Place: &gamehost.BotPlace{Ahead: 4}})
	if err != nil {
		t.Fatal(err)
	}
	s.drive(1, actor{p, steady(input{})})
	for _, b := range s.a.m.heroBots() {
		if b.entity == info.Entity {
			if b.bot.brain == nil || b.bot.brain.failed {
				t.Fatalf("the test bot %s has no AI controller", b.Describe())
			}
			return s, p, b
		}
	}
	t.Fatal("no test bot")
	return nil, nil, nil
}

// Catches: a hero bot standing while its AI asks it to move, aim and fire (tb7: the AI controller ran, but each tick the bot
// took a no-key command facing the way it was put). A move to a point 3 m along +x, an aim along +x and a trigger with the
// fire request's input, filed as its graphs file them (nodes.AIState through the engine's Request), must walk it toward the
// point, turn its yaw to +x and press primary fire; when the requests go off it stops and holds no button.
func TestATestBotMovesAimsAndFiresAsItsAIAsks(t *testing.T) {
	t.Parallel()
	s, p, bot := aiTestBot(t)
	m := s.a.m
	names := m.deps.Names.AI()
	start := bot.mover.Position
	target := expr.Vec3{X: start[0] + 3, Y: start[1], Z: start[2]}
	requests := []nodes.AIState{
		{Kind: names.Move, Key: [3]int{900, 1, 1}, Fields: map[string]expr.Value{}},
		{Kind: names.Target, Key: [3]int{900, 2, 1}, Fields: map[string]expr.Value{names.TargetPlace: target}},
		{Kind: names.AimAlong, Key: [3]int{900, 3, 1}, Fields: map[string]expr.Value{names.AimWay: expr.Vec3{X: 1}}},
		{Kind: names.Trigger, Key: [3]int{900, 4, 1}, Fields: map[string]expr.Value{}},
		{Kind: names.Fire, Key: [3]int{900, 5, 1}, Fields: map[string]expr.Value{names.FireField: expr.Asset{GUID: names.FireInput},
			// above its AI's own order (0x456 n83, priority 0x0C4..F7): an order on top of the shared slot holds the pawn,
			// so a fire request below it would rightly not fire
			names.Priority: expr.Priority{Level: math.MaxFloat64, Above: true}}},
	}
	for _, r := range requests {
		bot.bot.brain.engine.Request(r, true)
	}
	s.drive(1, actor{p, steady(input{})})
	at := bot.mover.Position
	if at[0]-start[0] < 1 || math.Abs(at[2]-start[2]) > 0.5 {
		t.Fatalf("asked to walk 3 m along +x the bot went from %v to %v", start, at)
	}
	c := bot.lastCommand
	if c == nil || c.Buttons&commands.Fire == 0 || c.Yaw != 16384 {
		t.Fatalf("the bot's command %+v: no primary fire or not aiming along +x (yaw 16384)", c)
	}
	for _, r := range requests {
		bot.bot.brain.engine.Request(r, false)
	}
	s.drive(0.5, actor{p, steady(input{})})
	if c := bot.lastCommand; c.Buttons != 0 || c.Forward != 0 || c.Right != 0 {
		t.Fatalf("with its requests off the bot still acts: %+v", c)
	}
}

func TestATestBotTakesMovementKeysFromItsAI(t *testing.T) {
	t.Parallel()
	s, p, bot := aiTestBot(t)
	inst := bot.bot.brain.script.Comp.Running(0x0C83)
	if inst == nil {
		t.Fatal("the bot has no unstick graph")
	}
	node := inst.Graph.Node(4)
	if node == nil || node.Class != pressButtonClass {
		t.Fatal("0x0C83 n4 is not a press-button state")
	}
	state := inst.NodeState(node)
	state.Begin(0)
	s.drive(0.1, actor{p, steady(input{})})
	if c := bot.lastCommand; c == nil || c.Forward != 127 || c.Right != 0 {
		t.Fatalf("the graph holds Forward, got command %+v", c)
	}
	bot.bot.press = botPress{until: s.a.m.tick + 20, right: -127}
	s.drive(0.1, actor{p, steady(input{})})
	if c := bot.lastCommand; c == nil || c.Forward != 0 || c.Right != -127 {
		t.Fatalf("an explicit press overrides the graph, got command %+v", c)
	}
	bot.bot.press = botPress{}
	state.End(false)
	s.drive(0.1, actor{p, steady(input{})})
	if c := bot.lastCommand; c == nil || c.Forward != 0 || c.Right != 0 {
		t.Fatalf("the graph released Forward, got command %+v", c)
	}
}

// Catches: the computer's re-pick (0x265F n28 takes the client's 0x1213 {0x8E6 hero, 0x8E7 confirm} in the section-126 child the
// computer's per-target state n25 makes on every player, relays 0x1214 to STUConfigVarGetPrimaryAndCurrentPossessedEntities{GetOwner}, the player's body by component
// 44, whose section-12 child (n2, the players at the computer) destroys the partner and creates the picked hero in her team and
// slot: training-partner.md 3) not reaching a new partner. The message is given to the player's section-126 child as
// the client's names it (runtime.takesEntry: the computer's whole graph takes no numbered entry).
func TestTheComputersRepickMakesThePickedHeroThePartner(t *testing.T) {
	t.Parallel()
	s, p, partner := practicePartner(t)
	m := s.a.m
	var soldier uint64
	for _, h := range m.spawnable().All() {
		if h.Name == "Soldier: 76" {
			soldier = h.GUID
		}
	}
	var computer uint32
	var at [3]float64
	for _, entity := range m.objects.All() {
		if r := m.objects.Runner(entity); r.Comp != nil && r.Comp.Running(0x265F) != nil {
			computer, at = entity, r.Position
		}
	}
	if computer == 0 {
		t.Fatal("no map object runs the computer's graph 0x265F")
	}
	if r := m.objects.Runner(computer); !r.Comp.Running(0x265F).Graph.TakesClientMessage(guidname.MessagePartnerPick) {
		t.Fatal("the computer's graph 0x265F does not whitelist the client message 0x1213 (" + stuname.M_validClientToServerGameMessages + ")")
	}
	s.a.pick(p, heroGUID(t, m.deps, "Soldier: 76"))
	s.drive(0.2, actor{p, steady(input{})})
	p.mover.Relocate([3]float64{at[0] + 0.5, at[1], at[2]}) // at the computer: its section-12 child on the player's body
	s.drive(0.5, actor{p, steady(input{})})
	comp := objectHost{m}.LaunchOn(nil, p.entity)
	var gallery *runtime.Instance
	for _, inst := range comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0x265F && inst.Section == 126 {
			gallery = inst
		}
	}
	if gallery == nil {
		t.Fatal("the computer's per-target state made no section-126 child on the player's entity")
	}
	params := &runtime.Params{ByID: map[int]expr.Value{0x8E6: expr.Asset{GUID: soldier}, 0x8E7: true}}
	for _, inst := range m.objects.Runner(computer).Comp.Instances() {
		if inst.Section == 0 && inst.Comp.SendMessageTo(inst, runtime.Delivery{Message: guidname.MessagePartnerPick, Params: params, Sender: p.entity}) > 0 {
			t.Fatalf("the computer's whole graph %04X takes the section-126 entry 0x1213", inst.Graph.Index)
		}
	}
	if comp.SendMessageTo(gallery, runtime.Delivery{Message: guidname.MessagePartnerPick, Params: params, Sender: p.entity}) == 0 {
		t.Fatal("the section-126 child took no 0x1213")
	}
	s.drive(1, actor{p, steady(input{})})
	var now *Player
	for _, b := range m.heroBots() {
		if b.bot.dummy && !b.gone {
			now = b
		}
	}
	if now == nil || now.hero.GUID != soldier || now.team != partner.team || now.bot.dummySlot != partner.bot.dummySlot {
		t.Fatalf("after the re-pick the partner is %v (want Soldier: 76 in team %d slot %d)", now, partner.team, partner.bot.dummySlot)
	}
	if now == partner || !partner.gone {
		t.Fatalf("the old partner %s was not destroyed", partner.Describe())
	}
}

// The player's wave sends 0xB9C to the bot. Its 0x174F waits and starts its own callout and wave.
func TestTheRangesFriendlyBotAnswersHello(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 0}), func(d *Deps) { d.Collision = beamFloor(t) })
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team == 0 && b.Hero == guidname.HeroFriendlyBot16C && !b.Dead {
			bot = b
			break
		}
	}
	if bot == nil {
		t.Fatal("the range made no friendly training bot")
	}
	// Put the bot in the sight test's lane before the client gets its first pose.
	bot.Carry(a.tick, [3]float64{100, 1, 100})
	p := a.join(1, "Player", bot.Team)
	view := viewOf(t, a, p)
	client := scene{a: a, acked: a.acked}
	a.onTick = func() {
		a.m.RemoteMovements(p)
		client.ack(p)
	}
	a.spawn(p)
	a.pick(p, guidname.HeroSoldier76)
	a.run(2)
	p.mover.Relocate([3]float64{100, 1, 97})
	p.mover.Yaw, p.mover.Pitch = 0, 0
	a.run(0.5)
	if !a.m.combat.Observers().Has(p, bot.Entity) {
		t.Fatal("the player has no statescript frame for the bot")
	}
	sent := len(a.boxes[p].sent)
	a.m.WheelChoice(p, jamcodec.Message{"+0x78": helloOption})
	a.run(3)

	var replied bool
	for _, out := range a.boxes[p].sent[sent:] {
		if out.id == messages.VoiceLineID && jamcodec.UintAt(out.value, "+0x88") == helloStimulus {
			speaker := jamcodec.UintAt(jamcodec.MessageAt(out.value, "+0x78"), "+0x0")
			replied = replied || speaker == uint64(bot.Entity) && jamcodec.UintAt(out.value, "+0x90") == robotHelloLine
		}
	}
	var waved bool
	for _, edge := range view.Edges(bot.Entity, waveGraph, waveState) {
		waved = waved || edge.On
	}
	if !replied || !waved {
		t.Fatalf("the training bot's Hello reply voice=%v wave=%v", replied, waved)
	}
}
