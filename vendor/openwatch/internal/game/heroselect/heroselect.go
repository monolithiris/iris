// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package heroselect builds the controller's statescript on a player's entity: the HUD and the hero select screen.
//
// Each team of a game mode names its controller graph. The Practice Range's is 13C1: its SubScript states start the
// HUD (state 42 -> graph 20E4) and hero select (state 43 -> 288A, whose state 0 -> 288B). The PvP modes use 0C90,
// whose state 119 starts 288A; its HUD graph is client-only, so the client makes that one itself. 288B presents the
// screen 008C.05A ("CHOOSE YOUR HERO") to the local player while v2438 (hero select is open, the server's) is on. v31435, which 288B's client-only nodes
// read, is the client's own: the stock server never replicates it (only client-only nodes write it), so the frame leaves it out
// (client docs/HERO_SELECT.md section 1). The client sends the pick as ClientOutInstance
// 21616 {entity, parameters, game message 1361.025, instance}, with the hero among the parameters; 1360.025 asks to
// open or close the screen. Retail OW2 traffic works the same way.
//
// This package builds the frame by hand, for the Practice Range, a match with no mode runner and a controller that was dropped. A
// controller that runs its own graph never comes here: v2438 is then that graph's, which its Stacks and what the player sends
// move, and match.sendController writes no copy of its own.
//
// More of the screen (read in the graphs and the client):
//
// - The skin selector shows while 288B's v25377 ("assembling heroes") is on. In retail the PvP mode script sets it
// for the assemble phase, and we do the same; in the Practice Range we set it whenever the screen is open, and
// hide the assemble title that comes with it (v8535). With it on, the client leaves the screen open after a
// pick, so the server closes it. A chosen skin goes to the lobby (24500), and the body wears it.
// - The team list: 288A's state 1 starts 288D, whose client-only nodes post their entity (game message 134F.025)
// to the local player's 288B unless it is an enemy. On our own entity that puts us in the list. Every other
// player's controller entity gets 288D as its only (root) instance, in a plain frame that also carries his pick
// (TeamEntryFrame); the list reads his name from his card (20308).
package heroselect

import (
	"encoding/binary"
	"fmt"
	"math"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/statescript"
)

// Variables and bits of the screen.
const (
	OpenSelect = 2438
	// SelectShown is v31435: the client's own (288B n220 copies v2438 into it), which only a mission's frame sends: the build that played the
	// line-up live sent it, and the frames of the other screens work without.
	SelectShown = 31435
	Assembling  = 0 // 288B's presence bit of v25377
	// HideAssemble is 288B's v8535, which feeds the screen's IsAssemblingHeroesHidden: on, "ASSEMBLE YOUR TEAM" and
	// its timer go. Only a client-only Stack writes it (on 06A7.025, which some mode graphs post), so a value from
	// the server stays.
	HideAssemble = 8535
	// PickParam is the pick's parameter that holds its hero (1361's 0x5D, in a list).
	PickParam = 0x5D
	// HeroType is the type bits of a 075 hero GUID.
	HeroType = 0x02E0
	// CurrentHero, Picked and PickedHero are the entity variables of a controller that the team list reads from
	// another player's entity: the hero he plays (0C90/13C1 set it once the hero is spawned), whether he has picked,
	// and the pick (288B sets both with the pick). The list shows v940, else the pick while v2114 is on, else
	// "still choosing".
	CurrentHero = 940
	Picked      = 2114
	PickedHero  = 13161
)

// Controller says how a mode's controller graph is laid out.
type Controller struct {
	Graph         statescript.Graph
	AllowBit      int // the presence bit of v8419, m_allowHeroSelect
	HeroSelectBit int // the HeroSelect state
	SelectBit     int // the SubScript state that starts 288A: its state bit
	SelectState   int // ... and its state index
	HasHUD        bool
	HUDBit        int // the SubScript state that starts 20E4, if the server has to
	HUDState      int
	// Mission: the root is the mode's own controller (statescript.MissionController), which plays Graph in its state 2 (owner
	// bit 2), and 288A's state 8 (bit 4: the graph 0x297B, which 288A's 0xA0F entry n8 starts) runs the line-up camera.
	Mission bool
	// MissionGraph is the authored root for a mode with the mission controller layout.
	MissionGraph statescript.Graph
}

// The mission controller's layout:
// - 0xF44 state 2 (bit 2) plays 0C90. State 0 (bit 0, n0) asks whether the player has a pawn; without one its false branch
// holds 0x68A (state 1, bit 1) and under it, once the player picked (#2114e: state 17, bit 14), sets #940 to the pick
// (state 18, bit 15) and starts n17/n22 (states 19, 20: bits 16, 17), which hold 0xA12 (the pick, to the line-up actors
// 0x1465 n3) and 0xA8B (to the local player's line-up) on the client.
// - 288A state 8 (bit 4) plays 0x297B, whose switch on #2438e (state 9, bit 4) holds 0xA31 to everyone (state 0, bit 0) and
// runs state 1 (bit 1) and the listener n3 for 0xA47 (state 2, bit 2) while the hero select is open; on 0xA47 (0x100B's
// outro, n237 -> n215) n3 begins n4 (state 3, bit 3), which holds 0xA30 to everyone: the staged camera 0x14A0 takes it
// (client-only n6, state 5 -> n8 #14135 = 2, the push-in clip its n5 maps). n3 and n4 are not client-only: the server
// runs them, so the client's camera gets 0xA30 only when the server's frame turns bit 3 on.
const (
	missionInner     = 2
	missionNoPawn    = 0
	missionHold      = 1
	missionPicked    = 14
	missionPickSet   = 15
	missionPickHolds = 16
	missionPickLocal = 17
	// round 48: #940's presence bit in 0xF44's instance (its m_syncVars with instance scope: #12164, #940, #9102). n17 holds 0xA12
	// with its #940 (param 0x5D), which the actors 0x1465 compare to theirs (n3 -> #13964, n2 contains(#13964, #940)); the server's
	// stack n29 sets it on retail's server and it syncs, so a frame without it gave the client's n17 no hero.
	missionPickVar = 1
	lineupState    = 8
	lineupBit      = 4
	lineupOpen     = 4
	lineupHold     = 0
	lineupView     = 1
	lineupListen   = 2
	lineupPushIn   = 3
)

// Mission is the Archives missions' controller: 0C90 under the mode's own 0xF44.
func Mission() Controller {
	c := PvP()
	c.Mission = true
	c.MissionGraph = statescript.MissionController
	return c
}

func switchPayload(current bool) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(current)
	return out
}

// buttonPayload is a StateLogicalButton's owner payload in a full frame after its X bit: the class is StEC (statescript
// writeState), so StAc on, then the codec "button"'s press counter, 0.
func buttonPayload() *bits.Writer {
	out := &bits.Writer{}
	out.Bit(true) // StAc
	out.Bits(0, 4)
	return out
}

// chasing is a StateChaseVar's owner payload for a scalar at the given clock origin (elapsedMS before the end of this frame).
func chasing(cur float64, elapsedMS int) *bits.Writer {
	out := &bits.Writer{}
	out.Bit(false) // vector
	out.Bit(false) // has_remaining
	out.Bit(false) // reached
	out.Bits(uint64(math.Float32bits(float32(cur))), 32)
	out.Bit(true) // last
	out.VarB(uint64(elapsedMS))
	return out
}

// noReply is a held message state's payload (STUStatescriptStateSendGameMessage, codec "send"): no reply.
func noReply() *bits.Writer { return switchPayload(false) }

// listening is a StateGameMessageEntry's owner payload (codec "message"): no sender, not stacked.
func listening() *bits.Writer {
	out := &bits.Writer{}
	out.Bit(false)
	out.Bit(false)
	return out
}

// Practice is the Practice Range's controller (13C1).
func Practice() Controller {
	return Controller{
		Graph: statescript.Controller, AllowBit: 5, HeroSelectBit: 25, SelectBit: 37, SelectState: 43,
		HasHUD: true, HUDBit: 36, HUDState: 42,
	}
}

// PvP is the controller of the PvP modes (0C90).
func PvP() Controller {
	return Controller{Graph: statescript.PvPController, AllowBit: 19, HeroSelectBit: 1, SelectBit: 103, SelectState: 119}
}

// IsPractice reports whether this is the Practice Range's controller.
func (c Controller) IsPractice() bool { return c.Graph.Index == statescript.Controller.Index }

// ControllerOf is the controller of a game mode.
func ControllerOf(mode uint64) Controller {
	switch mode {
	case guidname.ModePracticeRange:
		return Practice()
	case guidname.ModeStormRising:
		c := Mission()
		c.MissionGraph.Index = 0x194E // Storm Rising's team controller, with the F44 owner layout.
		return c
	}
	return PvP()
}

// FrameOptions are the choices of a controller frame.
type FrameOptions struct {
	CMFD       int
	SelectOpen bool
	// Skins turns on v25377, which shows the skin selector.
	Skins bool
	// HideAssemble hides the assemble title and timer that come with it.
	HideAssemble bool
	// Presence adds presence bits of the controller (the notices).
	Presence map[int]statescript.Value
	// Hero is the hero he plays (0 before the first pick): v940, which retail's controller graph sets on the server.
	// The F1 hero info (288A's client-only 2931) shows v940's hero while hero select is closed (2931 st3: v14152 =
	// v31435 ? the browsed hero : v940).
	Hero uint64
	// Extra are further entity variables (the assemble screen's); one replaces a variable of the
	// same number.
	Extra []statescript.Variable
	// Scripts are further root instances the entity holds for its client, after the others (the client-only graphs a
	// body's graph launches on the player's entity: 19EB's 25B5).
	Scripts []statescript.Graph
	// Mission controller only: NoPawn, the player has no body yet (the line-up); Picked, a hero is picked for it.
	NoPawn, Picked bool
	// Pick (mission controller only, with Picked): the picked hero, 0xF44's synced #940 (missionPickVar).
	Pick uint64
	// Outro: the mode graph holds 0xA47 (the line-up's last 1.8 s): 0x297B's n4 holds 0xA30, the staged camera's push-in.
	Outro bool
	// LineupPrearm holds 0xA31 before the hero selection opens.
	LineupPrearm bool
	// Skip (mission controller only): a movie plays that the team can vote to skip; 0xF44 state 6 plays 0x1194 for it.
	Skip *SkipVote
}

// SkipVote is the player's side of 0x1194. Voted is #9831 (n38 sets it once the hold of button 11 is full).
type SkipVote struct {
	Voted bool
	// Holding: the player holds the button and has not voted yet. 0x1194's button n40 (state 19, logical button 11, in n4's
	// false subgraph: on until the vote) begins the chase n39 (state 18) while it is down, and n39's ClientOnlyController n52
	// (state 27) runs the client's ring (n37 -> n36, effect 0x0300...1D68 on the local player); the panel fills by #154.
	Holding bool
	// HoldFrame is the command frame that started the chase. Pressed stays true after the first press for this movie (#14319).
	HoldFrame, FrameMS int
	Pressed            bool
	// Votes is #7566, one entry per watching teammate: his vote (round 49). DATA (graphs XML 0x1194, 0x1195): each controller's n0
	// holds 0x79C with param 0x4C4 = his #9831; 0x1195's n0 collects the holders' 0x4C4 into #12161 and n4 holds 0x8C8 with 0x4C6 =
	// #12161 to everyone; 0x1194's n1 takes 0x4C6 into #7566, n15 keeps the true ones (its filter tests the element itself, #142)
	// in #12989, and n17 picks the lit icons by count(#12989). Round 47 sent the team's entities, which all pass: all lit, always.
	Votes []bool
}

// 0x1194's owner slots and presence positions (from its data: owner states 0, 1, 3, 4, 5, 18, 19, 21, 25-28; presence #12164,
// #13252, #9830, #9831, #154, #7566, #14319). While the movie holds 0x6AF its n7 (state 5) has taken it, n3 (state 3) switches on
// #12164 and n4 (state 4) on #9831; under n4 always n0 (state 0) holds 0x79C to the mode (the vote's 0x1195 counts it), n50
// (state 25) lets the client's n33 take the movie's 0xA36 into the panel n2 ("HOLD SPACE TO SKIP"), and n1 (state 1) waits for
// 0x1195's 0x8C8, whose n51 (state 26) runs the client's voters n15/n17 (an icon per voter).
const (
	skipState      = 6 // 0xF44's state that plays 0x1194
	skipHold       = 0
	skipListen     = 1
	skipShown      = 2
	skipVoted      = 3
	skipMovie      = 4
	skipChase      = 5 // n39, state 18
	skipButton     = 6 // n40, state 19
	skipPanel      = 8
	skipVoters     = 9
	skipRing       = 10 // n52, state 27
	skipShared     = 11 // n54, state 28: shared variables read by client-only logic
	skipChaseState = 18 // authored state index, used by the variable binding
	skipShownVar   = 0  // presence #12164
	skipSecsVar    = 2  // #9830
	skipVotedVar   = 3  // #9831
	skipChasedVar  = 4  // #154
	skipTeamVar    = 5  // #7566
	skipPressedVar = 6  // #14319
)

// ControllerFrame is the owner full frame for the player's entity: the controller (1) with hero select 288A (2) ->
// 288B (3) under it, 13C1's HUD 20E4 (4), and 288A's team list entry 288D (the next index).
func ControllerFrame(c Controller, o FrameOptions) (*bits.Writer, error) {
	// base is the instance index of the controller (c.Graph): 1, or 2 under the mission's own controller
	base := 1
	var instances []statescript.Instance
	if c.Mission {
		base = 2
		outer := map[int]*bits.Writer{missionInner: statescript.Subscript(base), missionNoPawn: switchPayload(!o.NoPawn)}
		if o.NoPawn {
			outer[missionHold] = noReply()
			outer[missionPicked] = switchPayload(o.Picked)
			if o.Picked {
				stack := &bits.Writer{}
				stack.Bit(true) // top
				stack.Bit(false)
				outer[missionPickSet], outer[missionPickHolds], outer[missionPickLocal] = stack, nil, nil
			}
		}
		mission := statescript.Instance{Index: 1, Graph: c.MissionGraph, Active: outer}
		if o.NoPawn && o.Picked && o.Pick != 0 {
			mission.Presence = map[int]statescript.Value{missionPickVar: statescript.Asset(o.Pick)}
		}
		instances = append(instances, mission)
	}
	active := map[int]*bits.Writer{c.HeroSelectBit: nil, c.SelectBit: statescript.Subscript(base + 1)}
	presence := map[int]statescript.Value{c.AllowBit: statescript.Bool(true)}
	for k, v := range o.Presence {
		presence[k] = v
	}
	root := statescript.Instance{Index: base, Graph: c.Graph, Presence: presence, Active: active}
	if c.Mission {
		root.Parent = &[2]int{1, missionInner}
	}
	hostParent := [2]int{base, c.SelectState}
	host := statescript.Instance{
		Index: base + 1, Graph: statescript.HeroSelectHost, Parent: &hostParent,
		Active: map[int]*bits.Writer{0: statescript.Subscript(base + 2)},
	}
	screenParent := [2]int{base + 1, 0}
	screen := statescript.Instance{Index: base + 2, Graph: statescript.HeroSelect, Parent: &screenParent, Presence: map[int]statescript.Value{}}
	if o.Skins {
		screen.Presence[Assembling] = statescript.Bool(true)
	}
	if o.HideAssemble {
		screen.Extra = []statescript.Variable{{ID: HideAssemble, Value: statescript.Bool(true)}}
	}
	instances = append(instances, root, host, screen)
	if c.HasHUD {
		active[c.HUDBit] = statescript.Subscript(len(instances) + 1)
		hudParent := [2]int{base, c.HUDState}
		instances = append(instances, statescript.Instance{Index: len(instances) + 1, Graph: statescript.HUD, Parent: &hudParent})
	}
	entry := len(instances) + 1
	host.Active[1] = statescript.Subscript(entry)
	entryParent := [2]int{base + 1, 1}
	instances = append(instances, statescript.Instance{Index: entry, Graph: statescript.TeamEntry, Parent: &entryParent})
	if c.Mission {
		camera := len(instances) + 1
		host.Active[lineupBit] = statescript.Subscript(camera)
		cameraOn := o.SelectOpen || o.LineupPrearm
		cameraActive := map[int]*bits.Writer{lineupOpen: switchPayload(cameraOn)}
		if cameraOn {
			cameraActive[lineupHold] = noReply()
			cameraActive[lineupView], cameraActive[lineupListen] = nil, listening()
			if o.Outro {
				cameraActive[lineupPushIn] = noReply()
			}
		}
		instances = append(instances, statescript.Instance{Index: camera, Graph: statescript.LineupCamera,
			Parent: &[2]int{base + 1, lineupState}, Active: cameraActive})
	}
	for _, g := range o.Scripts {
		instances = append(instances, statescript.Instance{Index: len(instances) + 1, Graph: g})
	}
	if c.Mission && o.Skip != nil {
		index := len(instances) + 1
		instances[0].Active[skipState] = statescript.Subscript(index)
		progress := statescript.Float(0)
		if o.Skip.Voted {
			progress = 1
		}
		skip := statescript.Instance{Index: index, Graph: statescript.SkipVote, Parent: &[2]int{1, skipState},
			Presence: map[int]statescript.Value{skipShownVar: statescript.Bool(true), skipSecsVar: statescript.Int(1),
				skipVotedVar: statescript.Bool(o.Skip.Voted), skipChasedVar: progress,
				skipTeamVar: statescript.Bools(o.Skip.Votes), skipPressedVar: statescript.Bool(o.Skip.Pressed)},
			Active: map[int]*bits.Writer{skipMovie: listening(), skipShown: switchPayload(true), skipVoted: switchPayload(o.Skip.Voted),
				skipHold: noReply(), skipListen: listening(), skipPanel: nil, skipVoters: nil, skipShared: nil}}
		if !o.Skip.Voted {
			skip.Active[skipButton] = buttonPayload()
			if o.Skip.Holding {
				// With a time origin, the client reads the chase as a function of its clock and the graph's rate
				//
				// Give it the same origin if another vote triggers a full frame during this hold.
				age := max(0, (o.CMFD-o.Skip.HoldFrame+1)*o.Skip.FrameMS)
				skip.Active[skipChase], skip.Active[skipRing] = chasing(0, age), nil
				skip.PresenceBindings = map[int][]statescript.Binding{
					skipChasedVar: {{Instance: index, State: skipChaseState, Above: true, Dynamic: true}},
				}
			}
		}
		instances = append(instances, skip)
	}

	variables := []statescript.Variable{
		{ID: OpenSelect, Value: statescript.Bool(o.SelectOpen)},
	}
	if o.Hero != 0 {
		variables = append(variables, statescript.Variable{ID: CurrentHero, Value: statescript.Asset(o.Hero)})
	}
	for _, extra := range o.Extra {
		replaced := false
		for i := range variables {
			if variables[i].ID == extra.ID {
				variables[i], replaced = extra, true
			}
		}
		if !replaced {
			variables = append(variables, extra)
		}
	}
	return statescript.OwnerFullFrame(o.CMFD, instances, variables)
}

// TeamEntryFrame is a plain (H=0) full frame for another player's controller entity: 288D as its root instance 1,
// which puts him in this client's team list unless he is an enemy, and the variables the list reads from his
// entity. hero is the hero he plays (v940), 0 before his first body. pick is the hero he picked (v2114, v13161): the
// one he plays, or a locked pick that has no body yet (the assemble), 0 while he is still choosing. 288D has no
// presence bits and no states, so its instance block is a single bit.
func TeamEntryFrame(hero, pick uint64, extra ...statescript.Variable) (*bits.Writer, error) {
	if pick == 0 {
		pick = hero
	}
	var variables []statescript.Variable
	if hero != 0 {
		variables = append(variables, statescript.Variable{ID: CurrentHero, Value: statescript.Asset(hero)})
	}
	variables = append(variables, statescript.Variable{ID: Picked, Value: statescript.Bool(pick != 0)})
	if pick != 0 {
		variables = append(variables, statescript.Variable{ID: PickedHero, Value: statescript.Asset(pick)})
	}
	variables = append(variables, extra...)
	out := &bits.Writer{}
	out.Bit(false) // lead
	out.Bit(false) // H: not the owner's frame
	out.WU16(1)    // instance 1
	out.Bits(uint64(statescript.TeamEntry.Index), 16)
	out.Bit(false) // its owner is the entity's own
	out.Bit(false) // flag
	out.Bit(false) // no parent: a root instance
	out.Bit(false) // no references
	out.WU16(0)    // the instance list ends
	out.Bit(true)  // entity variables follow
	for _, v := range variables {
		out.VarB(uint64(v.ID))
		statescript.WriteVariable(out, v.Value)
	}
	out.VarB(0)
	out.Bit(false) // 288D's block: no extra ids
	out.Bits(0, 2) // the frame's event lists: none
	return out, out.Err()
}

// LineupEntryFrame is TeamEntryFrame for a teammate who picked in a mission's line-up (round 15; live round 14: another
// player's pick showed nothing on this client): his 288D (instance 1) and his 0xF44 (instance 2) with its pick branch on, the
// remote-synced states 1 (n1, the hold of 0x68A), 18 (n29, the stack under #2114e) and 19, 20 (n30, n31, STUStatescriptStateClientOnlyController), whose
// client-only children n17 hold 0xA12 with #940 to the line-up actors 0x1465 (n3: the actor of that hero takes his pose) and
// n22/n23 0xA8B to the local player's line-up (DATA: graph F44, its m_remoteSyncNodes 1, 7, 11, 13, 19, 27, 29, 30, 31,
// 33). The client starts no Entry on a server-made instance, so the states go as they are, not from n0 and n28 (neither is
// remote-synced: a remote full frame aborts them). INFERRED that n30 is the branch for every client and n31's n22 the local
// player's alone, and that the name over the hero is the sender's.
func LineupEntryFrame(enc *statescript.Encoder, entry, controller *graph.Graph, hero uint64) (*bits.Writer, error) {
	f44 := statescript.NewInstanceWire(2, controller, nil)
	for _, state := range []int{lineupEntryHold, lineupEntryStack, lineupEntryActors, lineupEntryLocal} {
		node := controller.State(state)
		if node == nil {
			return nil, fmt.Errorf("heroselect: graph %04X has no state %d", controller.Index, state)
		}
		f44.States[state] = statescript.StateWire{Class: node.Class, Active: true}
	}
	f44.Vars[CurrentHero] = statescript.VarWire{Value: expr.Asset{GUID: hero}} // round 48: n17's #940 (missionPickVar)
	vars := map[int]statescript.VarWire{
		CurrentHero: {Value: expr.Asset{GUID: hero}}, Picked: {Value: true}, PickedHero: {Value: expr.Asset{GUID: hero}},
	}
	return enc.RemoteFullFrame([]*statescript.InstanceWire{statescript.NewInstanceWire(1, entry, nil), f44}, vars,
		statescript.Graphs{1: entry, 2: controller})
}

// 0xF44's states (m_states indexes) of a teammate's pick (LineupEntryFrame).
const (
	lineupEntryHold   = 1
	lineupEntryStack  = 18
	lineupEntryActors = 19
	lineupEntryLocal  = 20
)

// Heroes tells which GUIDs are heroes the server plays.
type Heroes interface{ Known(guid uint64) bool }

// PickedHeroIn is the hero in a pick's parameters: an 8-byte little-endian GUID with the hero type bits (the pick in
// OW2's traffic carries it that way; its exact parameter layout is not certain). 0 when there is none.
func PickedHeroIn(parameters []byte, heroes Heroes) uint64 {
	for offset := 0; offset+8 <= len(parameters); offset++ {
		value := binary.LittleEndian.Uint64(parameters[offset:])
		if value>>48 == HeroType && heroes.Known(value) {
			return value
		}
	}
	return 0
}

// PickBag is the parameters of a pick as the game sends them (21616 with the game message 1361.025): the hero in a list at the parameter
// PickParam.
func PickBag(hero uint64) []byte {
	bag := []byte{0, 0, 0, 0, 0x01, 0xC1, PickParam, 0x40, 0x0A, 0x0C, 0x01, 0xFF, 0x04}
	bag = binary.LittleEndian.AppendUint64(bag, hero)
	return append(bag, make([]byte, 8)...)
}

// WantedOpen is 1360.025's one boolean parameter; found is false when it is not found. The parameters end with two
// u32 entities; the boolean before them is its type byte 1 and a value byte.
func WantedOpen(parameters []byte) (open, found bool) {
	if len(parameters) < 8 {
		return false, false
	}
	body := parameters[:len(parameters)-8]
	if len(body) >= 2 && body[len(body)-2] == 1 && body[len(body)-1] <= 1 {
		return body[len(body)-1] == 1, true
	}
	return false, false
}

// HeroesFunc makes a function a Heroes, for example one that asks the hero table.
type HeroesFunc func(guid uint64) bool

// Known implements Heroes.
func (f HeroesFunc) Known(guid uint64) bool { return f(guid) }
