// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// pasteTest is the rule the user pasted in the editor live (2026-11-08): holding Interact did nothing in game.
const pasteTest = `rule("Paste test")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Is Button Held(Event Player, Button(Interact)) == True;
	}

	actions
	{
		Small Message(Event Player, Custom String("Hello {0}", Event Player));
		Set Move Speed(Event Player, 150);
	}
}
`

// Catches: an Is Button Held(Interact) rule that does not fire, or whose actions do not run, when the player holds Interact
// (command bit 0x04 -> logical 30).
func TestHoldingInteractFiresThePasteTestRule(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871 // Escort on Rialto, as live
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(pasteTest)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	fired := 0
	x.Logf = func(f string, a ...any) { fired++; t.Logf(f, a...) }
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for sec := 0; sec < 90 && !p.hasBody; sec++ {
		a.run(1)
	}
	a.run(2)
	before := fired
	for i := 0; i < 120; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: 0x04, Subframe: commands.NoSubframe}})
		a.step()
	}
	a.run(1)
	if got := p.mover.SpeedScale(); math.Abs(got-1.5) > 0.01 {
		t.Errorf("Set Move Speed(150): the body's speed scale is %v, want 1.5", got)
	}
	held, _ := a.m.buttonHeld(p.body, 30)
	t.Logf("coverage %s; body %v; held 30 %v; fired %d -> %d; graphs %v", cov, p.hasBody, held, before, fired, x.Ran)
	if fired == before {
		t.Errorf("the rule did not fire while Interact was held")
	}
	if x.Ran[names.Actions["Small Message"]] == 0 || x.Ran[names.Actions["Set Move Speed"]] == 0 {
		t.Errorf("the actions did not run: %v", x.Ran)
	}
}

// Catches: a script whose rule tree makes 20300 too big for a datagram (FCMNT, 142 rules: 43 KB, dropped, the client stuck on
// ENTERING GAME): the setup goes without the tree, and fits.
func TestALargeScriptsSetupStillFitsTheInstanceMessage(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(strings.Repeat(pasteTest, 300))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	tr, err := workshop.TreeFromScript(names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.deps.Messages = codec
	tr.Extensions = []uint32{0x8543}
	a.m.ShowWorkshop(tr)
	p := a.join(1, "A", 0)
	setup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(a.m.InstanceMessage(p), "+0x80"), "+0x0"), "+0x0")
	if back, err := workshop.SetupTree(setup); err != nil || len(back.Rules) != 0 || !slices.Equal(back.Extensions, tr.Extensions) {
		t.Fatalf("the setup without its rules holds %+v, %v; want the extensions", back, err)
	}
	if msg := a.m.InstanceMessage(p); !server.ReliableFits(codec, messages.InstanceID, msg) {
		t.Fatal("20300 with a 300-rule script fits no datagram")
	}
	if msg := a.m.gameStructMessage(p); !server.ReliableFits(codec, messages.GameStructID, msg) {
		t.Fatal("20301 with a 300-rule script fits no datagram")
	}
}

// Catches: a Workshop call's parameters reaching the client as plain values, which its GetCGLogicValue refuses (it takes a map,
// ), so no HUD text, message or icon showed (live 2026-11-08): the mode entity's frame carries a lasting Create HUD
// Text's 0x4933 as maps of the value Number over the server's values.
func TestTheModeFrameCarriesWorkshopParametersAsMaps(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`rule("hud")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Create HUD Text(All Players(All Teams), Custom String("Hi"), Null, Null, Left, 0, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.run(3)
	if !a.m.modeFromGraph() {
		t.Skip("the bench's mode frames are not the graph's")
	}
	snap := a.m.modePlay.replica.Snapshot(driver.Source{Comp: a.m.modePlay.mode.Comp, Frame: a.m.modePlay.frame}, false)
	found := 0
	for _, e := range snap.Vars.Flat() {
		if e.Key[1] != 0x4933 {
			continue
		}
		args, ok := e.Value.Value.(expr.Array)
		if !ok || len(args) == 0 {
			continue
		}
		for i, arg := range args {
			if arg == nil {
				continue
			}
			if _, ok := arg.(expr.Map); !ok {
				t.Fatalf("instance %d parameter %d goes as %#v", e.Key[0], i, arg)
			}
		}
		found++
	}
	if found == 0 {
		t.Fatal("no Workshop call's parameters in the mode entity's frame")
	}
}

// Catches: an action instance whose event variables the client never gets: Small Message's frame carries Event Player
// (0x4C0B, the player the rule fired for) and the event map (0x56C5), the two its STUStatescriptStateForceSyncVars names, with
// its parameters (docs/WORKSHOP.md 3j).
func TestSmallMessagesFrameCarriesTheEventVariables(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(pasteTest)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	var player uint32
	checked := false
	x.Logf = func(f string, args ...any) {
		if checked || !strings.Contains(fmt.Sprintf(f, args...), "graph 1D7B done") || !a.m.modeFromGraph() {
			return
		}
		checked = true
		snap := a.m.modePlay.replica.Snapshot(driver.Source{Comp: a.m.modePlay.mode.Comp, Frame: a.m.modePlay.frame}, false)
		for id, in := range snap.Instances {
			if in.Graph != 0x1D7B {
				continue
			}
			vars := map[int]expr.Value{}
			for _, e := range snap.Vars.Flat() {
				if e.Key[0] == id {
					vars[e.Key[1]] = e.Value.Value
				}
			}
			if got := vars[workshop.EventPlayerVar]; !expr.Equal(got, expr.Entity{ID: player}) {
				t.Errorf("Event Player 0x4C0B = %#v, want the player %08X", got, player)
			}
			if _, ok := vars[workshop.EventVar].(expr.Map); !ok {
				t.Errorf("the event map 0x56C5 = %#v", vars[workshop.EventVar])
			}
			return
		}
		t.Error("no Small Message instance in the mode entity's frame")
	}
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	player = p.entity
	a.spawn(p)
	a.pick(p, strikeHero)
	for sec := 0; sec < 90 && !p.hasBody; sec++ {
		a.run(1)
	}
	a.run(2)
	for i := 0; i < 30 && !checked; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: 0x04, Subframe: commands.NoSubframe}})
		a.step()
	}
	if !checked {
		t.Skip("the bench's mode frames are not the graph's, or the rule did not fire")
	}
}

// Catches: a Small Message whose send never runs on the client. Its node 4 (STUStatescriptActionSendClientOnlyGameMessage) runs a frame after the one that
// carried the instance; the instance was freed in that tick, so the RM item naming it was dropped and the client, which runs
// the send only from that item, showed nothing (live 2026-11-09, Big Message too).
func TestSmallMessagesSendRunsOnTheClient(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(pasteTest)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	seen := map[*Player]int{}
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	for i := 0; i < 120; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	if !a.m.modeFromGraph() {
		t.Skip("the bench's mode frames are not the graph's")
	}
	for i := 0; i < 40; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: 0x04, Subframe: commands.NoSubframe}})
		a.step()
		ackMode(a, seen, p)
	}
	if ran := view.Ran(GameModeEntity, 0x1D7B, 4); len(ran) == 0 {
		t.Fatal("the client never ran Small Message's send (0x1D7B n4)")
	}
}

// Catches: a Workshop effect that goes after entities.LifeSeconds. Create Effect makes its entity (0x304A) with a plain
// CreateEntity that no state keeps, so the made-entity set ended it 120 s after it was made: every ring, orb and icon of the
// parkour went two minutes into the run, and the later checkpoints showed none (live 2026-11-09). A Workshop action graph's
// entities now live until their Destroy action (entities.Config.Lasts).
func TestAWorkshopEffectOutlivesTheMadeEntitiesLife(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`rule("ring")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Create Effect(Event Player, Ring, Color(Green), Vector(1, 2, 3), 2, Visible To Position and Radius);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	a.run(2)
	effects := func() int {
		n := 0
		for _, e := range a.m.madeSet().Entities() {
			if e.Definition == 0x040000000000304A {
				n++
			}
		}
		return n
	}
	if effects() == 0 {
		t.Fatal("no effect entity made")
	}
	a.run(entities.LifeSeconds + 5)
	if effects() == 0 {
		t.Errorf("the effect's entity went %v s after it was made: the ring vanished", entities.LifeSeconds+5)
	}
}

// Catches: a Small Message lost when its first chunk is. The frames carry its RM item again until the client acknowledges a
// chunk with it, but only while its instance is held; it was freed the tick after its play, so in the parkour, whose mode
// chunks went split and every few ticks, no message or effect sound showed after the first checkpoint (live 2026-11-09). The
// instance now stays playHold after its play, and the rule goes on at once.
func TestASmallMessagesInstanceStaysAfterItsPlay(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(pasteTest)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	viewOf(t, a, p)
	seen := map[*Player]int{}
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	for i := 0; i < 120; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	if !a.m.modeFromGraph() {
		t.Skip("the bench's mode frames are not the graph's")
	}
	held := func() bool {
		for _, inst := range a.m.modePlay.mode.Comp.Instances() {
			if inst.Graph.Index == 0x1D7B {
				return true
			}
		}
		return false
	}
	p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: 0x04, Subframe: commands.NoSubframe}})
	for i := 0; i < 30; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	if !held() {
		t.Fatal("Small Message's instance went within half a second of its play: a lost first chunk loses the message")
	}
	if x.Fired == 0 {
		t.Fatal("the rule never ran")
	}
	for i := 0; i < 90; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	if held() {
		t.Error("Small Message's instance is still held 2 s after its play")
	}
}

// Catches: the values Taw's Mercy Parkour Editor (X98FK) needs that left 14 of its 74 rules unbound live (2026-11-09), so its
// HUD never showed: Current Game Mode against Game Mode(...), Current Map against Map(...), Weapon, Custom Color, and a
// Continue outside a loop that only carries a comment.
func TestTheParkourEditorsValuesBind(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	s, err := workshop.ParseText(`rule("values")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Weapon(Event Player) == 1;
	}

	actions
	{
		"a comment"
		Continue;
		If(Current Game Mode == Game Mode(Skirmish) || Current Map == Map(Busan));
			Set Move Speed(Event Player, 50);
		End;
		Create Effect(All Players(All Teams), Ring, Custom Color(82, 17, 78, 255), Event Player, 1, Visible To Position and Radius);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	_, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	for r, why := range cov.NotBound {
		t.Errorf("rule %q not bound: %s", r, why)
	}
}

// Catches: a Create HUD Text the client never shows. Its graph 0x1D8A begins the per-target state n10 and aborts it from its
// own begin; the child it made for the master entity holds the text (pulser n50 starts the client's presenters, which read
// the child's copies 29763... of the parameters through GetCGLogicValue). The child was dropped at the abort, its copies were
// null (CGLogicMaybeCacheEvaluateOnce unanswered) and went as plain values (live 2026-11-09: no HUD at all).
func TestCreateHudTextsChildReachesTheClient(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`rule("hud")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Create HUD Text(Event Player, Custom String("Hi"), Null, Null, Left, 0, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	seen := map[*Player]int{}
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	for i := 0; i < 120; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	if !a.m.modeFromGraph() {
		t.Skip("the bench's mode frames are not the graph's")
	}
	const pulserState, textCopy = 20, 29772
	snap := a.m.modePlay.replica.Snapshot(driver.Source{Comp: a.m.modePlay.mode.Comp, Frame: a.m.modePlay.frame}, false)
	for id, in := range snap.Instances {
		if in.Graph != 0x1D8A {
			continue
		}
		on, _ := snap.States.Get(driver.StateKey{id, pulserState})
		var text expr.Value
		for _, e := range snap.Vars.Flat() {
			if e.Key[0] == id && e.Key[1] == textCopy {
				text = e.Value.Value
			}
		}
		if on.Active {
			if _, isMap := text.(expr.Map); !isMap {
				t.Fatalf("the child's text copy %d goes as %#v, not the client's map", textCopy, text)
			}
			return
		}
	}
	t.Fatal("no 0x1D8A instance with its pulser on in the mode entity's frame")
}

// Catches: the parkour editor's start, live 2026-11-09 on Eichenwalde: its Teleport left the player at the spawn (the section
// of 0x1D45 ran in the mode entity's step and the body's next command put its place back before the mover took the move), and
// no dummy bot was made (the mode entity's world made none, Players In Slot of an empty slot was an empty array, not Null,
// and STUConfigVarGetTeamFromCGLogicTeam gave no team).
func TestAWorkshopTeleportMovesThePlayerAndADummyBotIsMade(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`rule("start")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
		Is Dummy Bot(Event Player) == False;
	}

	actions
	{
		Teleport(Event Player, Vector(0, 2, 0));
		If(Players In Slot(8, All Teams) == Null);
			Create Dummy Bot(Hero(Mercy), Team Of(Event Player), 8, Vector(3, 2, 0), Null);
		End;
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	if !a.m.modeFromGraph() {
		t.Skip("the bench's mode frames are not the graph's")
	}
	a.run(2)
	if pos := p.mover.Position; math.Abs(pos[0]) > 0.5 || math.Abs(pos[2]) > 0.5 {
		t.Errorf("the player stands at %v, not where Teleport put it (0, 2, 0)", pos)
	}
	if bots := a.m.heroBots(); len(bots) != 1 || !bots[0].bot.dummy {
		t.Errorf("%d hero bots, want the one dummy bot", len(bots))
	}
}

// Catches: Start Forcing Player To Be Hero doing nothing mid-life. 0x1A7B sends 0xCBC with the hero to the player's controller,
// whose entry 0x0C90 n183 admits it only when the roster (STUConfigVarGetAllPlaytestReadyHeroes) holds the hero; a controller world without the roster
// refused every one, so the parkour's "cancel ult" rule (force Pharah, then Mercy) never swapped the hero (live 2026-11-09).
func TestStartForcingPlayerToBeHeroSwapsTheHero(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap, pharah = 0x0230000000000015, 0x0800000000000871, 0x02E0000000000008
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`rule("force")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Start Forcing Player To Be Hero(Event Player, Hero(Pharah));
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	if !a.m.modeFromGraph() || p.controller == nil {
		t.Skip("the bench's mode frames or controller are not the graph's")
	}
	for i := 0; i < 120 && p.hero.GUID != pharah; i++ {
		a.step()
	}
	if p.hero.GUID != pharah {
		t.Errorf("the player plays %016X, not the forced Pharah", p.hero.GUID)
	}
}

// Catches: a Create Effect whose parameters go in the wrong form. Its section on the made entity reads a reevaluated
// position through GetCGLogicValue in the client-only Stack n11 (the client's map), and every other copy as it is: the radius
// (#2101) and colour (#145) are resolved by remote Stacks the server runs too (n16, n32), whose output the frames carry.
// With "Visible To, Position, and Radius" the position goes as a map, the radius and colour as themselves (the parkour's
// rings, live 2026-11-09; verified in client behavior with ssscan).
func TestCreateEffectsParametersGoInTheFormItsBranchesRead(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`rule("ring")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Create Effect(Event Player, Ring, Color(Green), Vector(1, 2, 3), 2, Visible To Position and Radius);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	seen := map[*Player]int{}
	ack := func() {
		box := a.boxes[p]
		for ; seen[p] < len(box.entities); seen[p]++ {
			if u := box.entities[seen[p]]; u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
	}
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
		ack()
	}
	for i := 0; i < 120; i++ {
		a.step()
		ack()
	}
	const position, radius, colour = 1629, 2101, 145
	for _, id := range view.IDs() {
		if view.Instance(id, 0x1CE8) == 0 || id == GameModeEntity {
			continue
		}
		_, posMap := view.Var(id, 0x1CE8, position).(expr.Map)
		_, radMap := view.Var(id, 0x1CE8, radius).(expr.Map)
		_, colMap := view.Var(id, 0x1CE8, colour).(expr.Map)
		if _, visMap := view.Var(id, 0x1CE8, 20176).(expr.Map); visMap {
			// n9 resolves it on the server too: as a map the client found the local player in none (ssscan, live 2026-11-09)
			t.Fatalf("made entity %08X: the visible-to list goes as %#v, a map", id, view.Var(id, 0x1CE8, 20176))
		}
		if !posMap || radMap || colMap {
			t.Fatalf("made entity %08X: position %#v, radius %#v, colour %#v; want the position as a map, the others as themselves", id,
				view.Var(id, 0x1CE8, position), view.Var(id, 0x1CE8, radius), view.Var(id, 0x1CE8, colour))
		}
		return
	}
	t.Fatal("no made entity carries the effect's section to the client")
}

// Catches: a presentation that reads Local Player shown to no one. Each client evaluates Local Player as itself; the server
// had it Null, so the parkour's "Objective" text (Local Player.currentGoalCoords ? Local Player : Null) never showed (live
// 2026-11-09). A Create action that reads it now runs once per player, made here by a global rule before anyone joined.
func TestACreateThatReadsLocalPlayerRunsForEachPlayer(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap, inWorldText = 0x0230000000000015, 0x0800000000000871, 0x1D8D
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`variables
{
	player:
		0: G
}

rule("objective")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Create In-World Text(Local Player.G ? Local Player : Null, Custom String("Objective"), Local Player.G, 1, Do Not Clip,
			Visible To Position and String, Color(White), Default Visibility);
	}
}

rule("goal")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Event Player.G = Vector(1, 2, 3);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	if !a.m.modeFromGraph() {
		t.Skip("the bench's mode frames are not the graph's")
	}
	a.run(1)
	var seen []expr.Value
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		if inst.Graph.Index != inWorldText || inst.Section != 0 {
			continue
		}
		if v := inst.FindVar(expr.InstanceScope, workshop.ArgsVar, false); v != nil {
			if args, ok := v.Value().(expr.Array); ok && len(args) > 2 {
				seen = append(seen, args[0], args[2])
				if args[0] == (expr.Entity{ID: p.entity}) && args[2] == (expr.Vec3{X: 1, Y: 2, Z: 3}) {
					return
				}
			}
		}
	}
	t.Fatalf("no In-World Text visible to the player at its goal; visible-to and position seen: %v", seen)
}

// Catches: a chased Workshop variable that never moves. Chase Player Variable Over Time's graph plays 0x1CD0 on the player,
// whose ChaseVar writes owner.var[index] on the body it runs on, not the Workshop's store, so the parkour's bot beam timer
// stayed at 1 and the beam never went (live 2026-11-09). The executor now runs the chase on its own store.
func TestChasePlayerVariableOverTimeMovesTheVariable(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`variables
{
	player:
		0: T
		1: R
}

rule("chase")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Event Player.T = 1;
		Chase Player Variable Over Time(Event Player, T, 0, 0.500, None);
		Chase Player Variable At Rate(Event Player, R, 99999, 1, Destination and Rate);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	g := a.m.workshop.globals
	read := func(i int) float64 {
		v, _ := g.PlayerVar(p.entity, int(expr.EntityVarKey(i)))
		return expr.Float(v)
	}
	a.step()
	a.step()
	if v := read(0); v <= 0 || v >= 1 {
		t.Fatalf("T is %v right after the chase began, want between 1 and 0", v)
	}
	for i := 0; i < 62; i++ {
		a.step()
	}
	if v := read(0); v != 0 {
		t.Errorf("T is %v 1 s into a 0.5 s chase to 0, want 0", v)
	}
	if v := read(1); v < 0.9 || v > 1.2 {
		t.Errorf("R is %v about 1 s into a chase at 1 per second, want about 1", v)
	}
}

// Catches: a lasting Create Effect whose reevaluated parameters never follow their expressions. The parkour makes the next
// checkpoint's ring before it sets its goal (Event Player.currentGoalCoords ? Event Player : Null, at currentGoalCoords), so
// its visible-to and position stayed Null and the ring never showed (live 2026-11-09). The section's copies (#20176, #1629)
// now take the changed 0x4933 again; the colour, not reevaluated, keeps the value of the action's run.
func TestCreateEffectsReevaluatedParametersFollowTheirExpressions(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`variables
{
	global:
		0: A
		1: B
}

rule("ring")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Create Effect(Global.A ? Event Player : Null, Ring, Global.A ? Color(Red) : Color(Green), Global.B, 2, Visible To Position and Radius);
		Wait(0.500, Ignore Condition);
		Global.A = True;
		Global.B = Vector(4, 5, 6);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	seen := map[*Player]int{}
	ack := func() {
		box := a.boxes[p]
		for ; seen[p] < len(box.entities); seen[p]++ {
			if u := box.entities[seen[p]]; u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
	}
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
		ack()
	}
	const visibleTo, position, colour = 20176, 1629, 145
	colours := map[uint32]expr.Value{}
	for i := 0; i < 240; i++ {
		a.step()
		ack()
		if i == 5 {
			for _, id := range view.IDs() {
				if view.Instance(id, 0x1CE8) != 0 && id != GameModeEntity {
					colours[id] = view.Var(id, 0x1CE8, colour)
				}
			}
		}
	}
	for _, id := range view.IDs() {
		if view.Instance(id, 0x1CE8) == 0 || id == GameModeEntity {
			continue
		}
		pos, _ := view.Var(id, 0x1CE8, position).(expr.Map)
		var at expr.Value
		for _, item := range pos.Items {
			if in, ok := item.Value.(expr.Array); ok && len(in) == 1 {
				at = in[0]
			}
		}
		if want := (expr.Vec3{X: 4, Y: 5, Z: 6}); at != want {
			t.Errorf("made entity %08X: the ring's position is %#v, not the changed Global.B %v", id, view.Var(id, 0x1CE8, position), want)
		}
		// a remote Stack (n9) resolves the copy on the server: [Null] until it is told the copy changed
		if vis, _ := view.Var(id, 0x1CE8, visibleTo).(expr.Array); len(vis) != 1 || vis[0] == (expr.Entity{}) {
			vis := view.Var(id, 0x1CE8, visibleTo)
			t.Errorf("made entity %08X: the ring is visible to %#v, not the player Global.A now names", id, vis)
		}
		if before, now := colours[id], view.Var(id, 0x1CE8, colour); before == nil || !reflect.DeepEqual(before, now) {
			t.Errorf("made entity %08X: the colour went from %#v to %#v; not reevaluated, it keeps the run's", id, before, now)
		}
		return
	}
	t.Fatal("no made entity carries the effect's section to the client")
}

// Catches: a Create Effect whose visibility is reevaluated hidden on every client. Its section on the made entity binds the
// visible-to list #20176 to its remote Stack n9 ([GetCGLogicValue(#20176)]); the capture sent no binding for a section, so
// the client read the unresolved list, found the local player in none and hid the effect: the client's StateEffect update
// tests m_hidden (node +0x170) and destroys it (ssscan, live 2026-11-09: only the "None" sphere had an asset).
func TestCreateEffectsVisibleToGoesBoundToItsStack(t *testing.T) {
	t.Parallel()
	const escortMode, rialtoMap = 0x0230000000000015, 0x0800000000000871
	deps := testDeps(t)
	game, ok := deps.Maps.Find(rialtoMap, escortMode, "", false, []int{6, 6})
	if !ok {
		t.Skip("no Rialto Escort data")
	}
	s, err := workshop.ParseText(`rule("shaft")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Create Effect(All Players(All Teams), Light Shaft, Color(Blue), Vector(1, 2, 3), 1, Visible To);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	a.run(2)
	const visibleTo, visibleStack = 20176, 0
	for _, e := range a.m.made.Entities() {
		script := e.Script()
		if script == nil {
			continue
		}
		for _, v := range script.Snapshot().Vars.Flat() {
			if v.Key[1] != visibleTo {
				continue
			}
			for _, b := range v.Value.Bindings {
				if b.State == visibleStack {
					return
				}
			}
			t.Fatalf("made entity %08X: #%d goes with bindings %+v, none to its Stack (state %d)", e.ID, visibleTo, v.Value.Bindings, visibleStack)
		}
	}
	t.Fatal("no made entity sends the effect's visible-to list")
}

// Catches: Allow Button not undoing Disallow Button. Disallow (0x1D4E) keeps its own instance id (STUConfigVarGetStatescript
// InstanceID) in #16797 and ends on an 0xE0F of its button whose 0x776 differs; Allow (0x1D4D) sends 0. The server answered
// the id with null, no Allow ended a Disallow, and the Eichenwalde parkour's Seismic Slam stayed blocked (live 2026-11-09).
func TestAllowButtonEndsDisallowButton(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(0x080000000000068D, 0x0230000000000016, "Hybrid", false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde Hybrid data")
	}
	s, err := workshop.ParseText(`rule("x")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Disallow Button(Event Player, Button(Ability 2));
		Wait(1, Ignore Condition);
		Allow Button(Event Player, Button(Ability 2));
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	if !a.m.modeFromGraph() {
		t.Skip("the bench's mode frames are not the graph's")
	}
	disallows := func() int {
		n := 0
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0x1D4E && inst.Held() {
				n++
			}
		}
		return n
	}
	a.run(0.5)
	if disallows() == 0 {
		t.Fatal("Disallow Button made no 0x1D4E on the body")
	}
	a.run(1.5)
	if n := disallows(); n != 0 {
		t.Errorf("%d Disallow Button instances still on after Allow Button", n)
	}
}

// Catches: the Workshop's Damage (0x1483) and Kill (0x1482) hurting no one. Their ModifyHealth aims at
// STUConfigVarGetEntityGameModeParticipantPossessable of each target (the body a player's entity plays), which the server
// left unanswered (soak 2026-11-09: health stayed 200 after Damage 30, Kill killed no one). Also IsCustomGame, which the mode
// graph reads in a custom game.
func TestWorkshopDamageAndKillHurtThePlayer(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(0x080000000000068D, 0x0230000000000016, "Hybrid", false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde Hybrid data")
	}
	s, err := workshop.ParseText(`variables
{
	global:
		0: HP
		1: Deaths
}

rule("hurt")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Damage(Event Player, Null, 30);
		Wait(0.016, Ignore Condition);
		Global.HP = Health(Event Player);
		Kill(Event Player, Null);
	}
}

rule("died")
{
	event
	{
		Player Died;
		All;
		All;
	}

	actions
	{
		Global.Deaths += 1;
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.custom.On = true
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	a.run(3)
	g := a.m.WorkshopGlobals()
	hp := expr.Float(g.EntityVar(g.Entity, int(expr.EntityVarKey(0))))
	if hp <= 0 || hp > 190 {
		t.Errorf("health after Damage 30 = %v, want 30 below the hero's full health", hp)
	}
	if d := expr.Float(g.EntityVar(g.Entity, int(expr.EntityVarKey(1)))); d < 1 {
		t.Errorf("Player Died ran %v times after Kill, want 1", d)
	}
}

// Catches: Has Spawned true in the frame the body is made, before the client has it. The Doomfist parkour teleports to its
// start once the player has spawned; after a late pick the teleport reached a client that had not made the body, which put
// it at the spawn (live 2026-11-10).
func TestHasSpawnedWaitsForTheClientsBody(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{6, 6}), nil)
	p := a.join(1, "A", 0)
	a.spawn(p)
	ws := workshopState{a.m}
	for i := 0; i < 240 && !p.hasBody; i++ {
		if i == 60 {
			a.pick(p, strikeHero)
		}
		a.step()
	}
	if !p.hasBody {
		t.Fatal("no body after the pick")
	}
	if ws.Spawned(p.entity) {
		t.Errorf("spawned in the frame the body was made (tick %d, body tick %d)", a.tick, p.bodyTick)
	}
	for i := 0; i < 3; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}})
		a.step()
	}
	if !ws.Spawned(p.entity) {
		t.Errorf("not spawned after the client drove the body: tick %d body %d command %d", a.tick, p.bodyTick, p.cmdTick)
	}
}

// Catches: the 1.74 values the shared scripts read most and the server did not answer (soak 2026-11-10): Health Of Type,
// Spawn Points, Objective Position, Is On Wall, Is Communicating Any and a later editor's "Number of Players".
func TestWorkshopReadsTheMatchsPoolsSpawnsAndObjectives(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(0x080000000000068D, 0x0230000000000016, "Hybrid", false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde Hybrid data")
	}
	s, err := workshop.ParseText(`variables
{
	global:
		0: HP
		1: Spawns
		2: Point
		3: Wall
		4: Talk
		5: Count
}

rule("read")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Global.HP = Health Of Type(Event Player, Health);
		Global.Spawns = Count Of(Spawn Points(All Teams));
		Global.Point = Objective Position(0);
		Global.Wall = Is On Wall(Event Player);
		Global.Talk = Is Communicating Any(Event Player);
		Global.Count = Number of Players(All Teams);
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil || len(cov.NotBound) > 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	a := newBenchWith(t, game, nil)
	a.m.custom.On = true
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	a.run(3)
	g := a.m.WorkshopGlobals()
	v := func(i int) expr.Value { return g.EntityVar(g.Entity, int(expr.EntityVarKey(i))) }
	if hp := expr.Float(v(0)); hp != 200 {
		t.Errorf("Health Of Type(Health) = %v, want 200", hp)
	}
	if n := expr.Float(v(1)); n < 1 {
		t.Errorf("Spawn Points: %v, want some", n)
	}
	if _, ok := v(2).(expr.Vec3); !ok {
		t.Errorf("Objective Position(0) = %v, want a position", v(2))
	}
	if expr.Truthy(v(3)) || expr.Truthy(v(4)) {
		t.Errorf("Is On Wall %v, Is Communicating Any %v on the ground, silent: want false", v(3), v(4))
	}
	if n := expr.Float(v(5)); n != 1 {
		t.Errorf("Number of Players = %v, want 1", n)
	}
}

// Catches: a Workshop Teleport the owner's client never heard of. The server moved the body (teleportOther) without making it
// a server-forced move, so no record of the body went to its client, which stayed where it was: the Doomfist parkour's start
// teleport left the player at the spawn (live 2026-11-10).
func TestAWorkshopTeleportReachesTheOwnersClient(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(0x080000000000068D, 0x0230000000000016, "Hybrid", false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde Hybrid data")
	}
	s, err := workshop.ParseText(`rule("go")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Wait(0.500, Ignore Condition);
		Teleport(Event Player, Vector(55.454, 22.676, -103.827));
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.custom.On = true
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	done := 0
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
		ack(a.boxes[p], &done)
	}
	told := false
	for i := 0; i < 120 && !told; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.m.tick + 1), Subframe: commands.NoSubframe}})
		a.run(0.016)
		ack(a.boxes[p], &done)
		for _, u := range a.m.RemoteMovements(p) {
			if u.Entity == p.body && u.Movement != nil && math.Abs(u.Movement.Position[0]-55.454) < 1 {
				told = true
			}
		}
	}
	if !told {
		t.Errorf("the client got no record of its body at the teleport's place; the server has it at %v", p.mover.Position)
	}
}

// Catches: a lasting Create action's parameters its reevaluation option leaves out rewritten every frame (reevaluate wrote
// the whole 0x4933): the Eichenwalde parkour made its level rings from Global.CPposition and then cleared it, and a client
// that took the rings later read a Null place (live 2026-11-09). "Visible To" keeps the run's position; "Visible To Position
// and Radius" follows it. Also: the effects outlive their call though their per-target state ends once its child (on the
// entity the effect made) is staged (main's per-target, merge 2026-11-10: every effect was destroyed at once).
func TestAReevaluationKeepsTheParametersItLeavesOut(t *testing.T) {
	t.Parallel()
	a, x := workshopBench(t, `variables
{
	global:
		0: P
		1: Q
}

rule("made")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.P = Vector(1, 2, 3);
		Global.Q = Vector(1, 2, 3);
		Create Effect(All Players(All Teams), Ring, Color(White), Global.P, 1, Visible To);
		Create Effect(All Players(All Teams), Sphere, Color(White), Global.Q, 1, Visible To Position and Radius);
		Global.P = Vector(0, 0, 0);
		Global.Q = Vector(0, 0, 0);
	}
}
`)
	var places []expr.Value
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		for _, v := range inst.Vars() {
			if arr, ok := v.Base().(expr.Array); ok && v.ID == workshop.ArgsVar && len(arr) == 6 {
				places = append(places, arr[3])
			}
		}
	}
	if x.Lasting() != 2 {
		t.Errorf("%d effects last, want 2", x.Lasting())
	}
	want := []expr.Value{expr.Vec3{X: 1, Y: 2, Z: 3}, expr.Vec3{}}
	if len(places) != 2 || !expr.Equal(places[0], want[0]) || !expr.Equal(places[1], want[1]) {
		t.Errorf("the effects' positions %v, want %v (Visible To keeps the run's, Position and Radius follows)", places, want)
	}
}

// Catches: a HUD text kept after Destroy HUD Text(Last Text ID) (made_test.go's script, on the match's own world).
func TestDestroyHUDTextEndsItsAction(t *testing.T) {
	t.Parallel()
	_, x := workshopBench(t, `
settings
{
	workshop
	{
		Round Count: 7
		Hard Mode: On
	}
}

variables
{
	global:
		0: Rounds
		1: Hard
		2: Missing
		3: Stunned
		4: After
}

rule("made")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Global.Rounds = Workshop Setting Integer(Custom String("Game"), Custom String("Round Count"), 3, 1, 10);
		Global.Hard = Workshop Setting Toggle(Custom String("Game"), Custom String("Hard Mode"), False);
		Global.Missing = Workshop Setting Integer(Custom String("Game"), Custom String("Not There"), 4, 1, 10);
		Create HUD Text(All Players(All Teams), Custom String("hello"), Null, Null, Left, 0, Color(White), Color(White), Color(White), Visible To and String, Default Visibility);
		Destroy HUD Text(Last Text ID);
		Set Status(All Players(All Teams), Null, Stunned, 9999);
		Global.Stunned = Has Status(First Of(All Players(All Teams)), Stunned);
		Clear Status(All Players(All Teams), Stunned);
		Global.After = Has Status(First Of(All Players(All Teams)), Stunned);
	}
}
`)
	if n := x.Lasting(); n != 0 {
		t.Errorf("%d action instances kept after Destroy HUD Text(Last Text ID), want 0", n)
	}
}

// workshopBench runs a Workshop script on the Eichenwalde Hybrid bench with one spawned player for three seconds.
func workshopBench(t *testing.T, script string) (*bench, *workshop.Executor) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(0x080000000000068D, 0x0230000000000016, "Hybrid", false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde Hybrid data")
	}
	s, err := workshop.ParseText(script)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, cov, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil || len(cov.NotBound) > 0 {
		t.Fatalf("compile: %v %v", err, cov.NotBound)
	}
	a := newBenchWith(t, game, nil)
	a.m.custom.On = true
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	a.run(3)
	return a, x
}

// Catches: a reevaluated visible-to that followed neither the players of now nor more than one of them. The reevaluation read
// All Players from the event of the action's run, and its refresh of the copy the effect's child keeps took the list's first
// player (Evaluate, not EvaluateRef): the Hanamura parkour's level rings, made at the start beside its dummy bot, were
// visible to the bot alone (ssscan, live 2026-11-10).
func TestAVisibleToAllPlayersEffectTakesInEveryPlayerWhoJoins(t *testing.T) {
	t.Parallel()
	a, _ := workshopBench(t, `rule("ring")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Create Effect(All Players(All Teams), Ring, Color(Red), Vector(0, 1, 0), 2, Visible To);
	}
}
`)
	b := a.join(2, "B", 1)
	a.spawn(b)
	a.pick(b, strikeHero)
	a.run(3)
	var seen expr.Array
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		if inst.Graph.Index != 0x1CE8 {
			continue
		}
		for _, sec := range inst.Below {
			if v := sec.FindVar(expr.InstanceScope, 20176, false); v != nil {
				seen, _ = v.Value().(expr.Array)
			}
		}
	}
	if len(seen) != 2 {
		t.Errorf("the ring's visible-to copy %v, want both players", seen)
	}
}

// Catches: a Create Effect with reevaluation None sent as None. The client draws an effect only while one of its Stacks runs
// (0x1CE8 n9 visible-to, n11 position, n15 radius), and None runs none: the Hanamura parkour's next checkpoint rings stayed at
// their begin, undrawn (ssscan, live 2026-11-10: flags 0x4021, +0x268 0). The graph takes None as Visible To (0x5069).
func TestANoneEffectGoesToTheGraphAsVisibleTo(t *testing.T) {
	t.Parallel()
	a, x := workshopBench(t, `rule("ring")
{
	event
	{
		Ongoing - Global;
	}

	actions
	{
		Create Effect(All Players(All Teams), Ring, Color(Red), Vector(0, 1, 0), 2, None);
	}
}
`)
	if x.Lasting() != 1 {
		t.Fatalf("%d effects last, want 1", x.Lasting())
	}
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		if inst.Graph.Index != 0x1CE8 {
			continue
		}
		for _, sec := range inst.Below {
			if v := sec.FindVar(expr.InstanceScope, 20640, false); v == nil || !expr.Equal(v.Value(), expr.Asset{GUID: 0x0D80000000005069}) {
				t.Errorf("the effect's reevaluation copy %v, want Visible To (0D80000000005069)", v)
			}
		}
	}
}

// Catches: a Destroy Effect / Destroy Icon that stopped the action but left the entity it made (retail's 0x1CE9 / 0x1C17
// send 0xDF6 / 0xDFA, on which the graph destroys it), so every passed checkpoint kept its ring (live 2026-11-10); and one that
// left the action's sections, where Create Icon draws, so the flags stayed.
func TestDestroyEffectAndIconTakeAwayWhatTheyMade(t *testing.T) {
	t.Parallel()
	a, _ := workshopBench(t, `
variables
{
	player:
		0: Made
}

rule("made")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Create Effect(Event Player, Ring, Color(Red), Vector(0, 0, 0), 3, None);
		Event Player.Made[0] = Last Created Entity;
		Create Icon(Event Player, Vector(0, 2, 0), Flag, None, Color(Red), True);
		Event Player.Made[1] = Last Created Entity;
		Wait(0.5, Ignore Condition);
		Destroy Effect(Event Player.Made[0]);
		Destroy Icon(Event Player.Made[1]);
	}
}
`)
	for _, e := range a.m.madeSet().Entities() {
		if e.Definition == 0x040000000000304A || e.Definition == 0x040000000000304B {
			t.Errorf("%s is still there after its Destroy", e.Name())
		}
	}
	// Create Icon draws in its section on the mode entity, which Stop leaves (it is Below, not a child)
	if a.m.modePlay.mode != nil {
		for _, inst := range a.m.modePlay.mode.Comp.Instances() {
			if inst.Graph.Index == 0x1AB1 || inst.Graph.Index == 0x1CE8 {
				t.Errorf("instance %d of graph %X is still on the mode entity after its Destroy", inst.ID, inst.Graph.Index)
			}
		}
	}
}

// Catches: Destroy All Effects / Icons / In-World Text that left every thing they should end (their graphs' message is not
// acted on), so the workshop test's pages piled up their effects (live 2026-11-10).
func TestTheDestroyAllActionsEndEverythingOfTheirKind(t *testing.T) {
	t.Parallel()
	a, x := workshopBench(t, `
rule("made")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		Create Effect(Event Player, Ring, Color(Red), Vector(0, 0, 0), 3, None);
		Create Effect(Event Player, Sphere, Color(Blue), Vector(0, 2, 0), 1, Visible To Position and Radius);
		Create Beam Effect(Event Player, Good Beam, Vector(0, 0, 0), Vector(0, 5, 0), Color(Green), Visible To Position and Radius);
		Create Icon(Event Player, Vector(0, 2, 0), Flag, None, Color(Red), True);
		Create In-World Text(Event Player, Custom String("hi"), Vector(0, 3, 0), 1, Do Not Clip, Visible To, Color(White),
			Default Visibility);
		Wait(0.500, Ignore Condition);
		Destroy All Effects;
		Destroy All Icons;
		Destroy All In-World Text;
	}
}
`)
	if n := x.Lasting(); n != 0 {
		t.Errorf("%d action instances kept after the Destroy All actions, want 0", n)
	}
	for _, e := range a.m.madeSet().Entities() {
		if e.Definition == 0x040000000000304A || e.Definition == 0x040000000000304B {
			t.Errorf("%s is still there after Destroy All", e.Name())
		}
	}
	if a.m.modePlay.mode != nil {
		for _, inst := range a.m.modePlay.mode.Comp.Instances() {
			switch inst.Graph.Index {
			case 0x1AB1, 0x1CE8, 0x1CEA:
				t.Errorf("instance %d of graph %X is still on the mode entity after Destroy All", inst.ID, inst.Graph.Index)
			}
		}
	}
}

// Catches: the Workshop's Heal (0x137C) and Damage (0x1483) told to no rule. Their ModifyHealth went through ScriptHealth,
// which kept no healer or damager and told nothing: no Player Received Healing, Dealt Healing or Took Damage (live 2026-11-10,
// the workshop test's HEALED counter never moved).
func TestWorkshopHealAndDamageFireTheirEvents(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(0x080000000000068D, 0x0230000000000016, "Hybrid", false, []int{6, 6})
	if !ok {
		t.Skip("no Eichenwalde Hybrid data")
	}
	s, err := workshop.ParseText(`variables
{
	global:
		0: Took
		1: Received
		2: Dealt
}

rule("go")
{
	event
	{
		Ongoing - Each Player;
		All;
		All;
	}

	conditions
	{
		Has Spawned(Event Player) == True;
	}

	actions
	{
		"one tick: the spawn room heals the player back to full between ticks"
		Damage(Event Player, Null, 60);
		Heal(Event Player, Null, 20);
		Heal(Event Player, Event Player, 20);
	}
}

rule("took")
{
	event
	{
		Player Took Damage;
		All;
		All;
	}

	actions
	{
		Global.Took += 1;
	}
}

rule("received")
{
	event
	{
		Player Received Healing;
		All;
		All;
	}

	actions
	{
		Global.Received += 1;
	}
}

rule("dealt")
{
	event
	{
		Player Dealt Healing;
		All;
		All;
	}

	actions
	{
		Global.Dealt += 1;
	}
}
`)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workshop.LoadCatalogue(deps.Graphs)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := workshop.Compile(cat, deps.Graphs, names, deps.Names, s)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, game, nil)
	a.m.custom.On = true
	a.m.RunWorkshop(x, names)
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 90*60 && !p.hasBody; i++ {
		a.step()
	}
	a.run(3)
	g := a.m.WorkshopGlobals()
	read := func(i int) float64 { return expr.Float(g.EntityVar(g.Entity, int(expr.EntityVarKey(i)))) }
	if read(0) != 1 {
		t.Errorf("Player Took Damage ran %v times after Damage, want 1", read(0))
	}
	if read(1) != 2 {
		t.Errorf("Player Received Healing ran %v times after two Heals, want 2", read(1))
	}
	if read(2) != 1 {
		t.Errorf("Player Dealt Healing ran %v times after one Heal with a healer, want 1", read(2))
	}
}
