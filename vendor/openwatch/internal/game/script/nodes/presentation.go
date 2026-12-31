// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/script/runtime"
)

func registerPresentation(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks {
		return &cosmeticEntity{Base: runtime.Base{State: s}, kind: 1, field: "m_out_Handle"}
	}, "STUStatescriptStateCosmeticEntity")
	r.State(func(s *runtime.State) runtime.Hooks {
		return &cosmeticEntity{Base: runtime.Base{State: s}, kind: 4, field: "m_out_ViewModelHandle"}
	}, "STUStatescriptStateUXPresenter")
	r.State(newVibration, vibrationClass)
	r.State(func(s *runtime.State) runtime.Hooks { return chooseTargets(s) }, "STUStatescriptStateTrackTargets")
	r.State(func(s *runtime.State) runtime.Hooks { return &effect{Base: runtime.Base{State: s}} }, "STUStatescriptStateEffect", "STUStatescriptStateConsumptionEffect")
	r.State(func(s *runtime.State) runtime.Hooks { return &pulser{Base: runtime.Base{State: s}} }, "STUStatescriptStateClientOnlyPulser")
	r.State(func(s *runtime.State) runtime.Hooks { return &ReadState{Base: runtime.Base{State: s}} }, readStates...)
	r.Handler(followOutOnly, readActions...)
	r.Handler(rewindFloor, "STUStatescriptActionBlockRewinding")
}

// rewindFloor is "Action without settings" STUStatescriptActionBlockRewinding (vtable 0x266E4B0): execute 0xD2B040 raises the entity's movement
// state's (component 0x1C, 0xBE76F0) snap time +0x3A8 to now (0xBB7100 of the frame from 0xD24C00 vt+0x48, one frame on when
// m_behavior +0x90 is 1) through 0xC678D0, which copies it to component 0x18 (+0x2B0/+0x2B8): the clients' interpolation of
// the entity, which each client runs from its own copy of the graph, samples its past no earlier (0xBE71E0). No variable,
// message or sync field; the server keeps the floor so its rewind of a shot draws the body as the shooter's client did
// (combat.seen). After glorp-doom's nodes.rewindFloor. The getter skips it when component 25's flags have a 0x7800000 bit
// of the caller's mask (not modelled: neither the flags nor the masks are read). Then m_outPlug.
func rewindFloor(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	frame := inst.Comp.Frame
	if data.Truthy(node.Fields["m_behavior"]) {
		frame++
	}
	inst.Comp.RewindFloor = max(inst.Comp.RewindFloor, frame)
	return followOutOnly(inst, node, caller)
}

// readActions are actions whose stock execute (slot 10, which the shared executor 0x1B6EBA0 calls before it follows
// m_outPlug) was read and does no server work, so the server's part is to follow m_outPlug (followOutOnly).
var readActions = []string{
	// "End" STUStatescriptActionCancelToggleCrouch (vtable 0x261E8A8): execute 0x8E8680 asks the instance's owner (vt+0x70) whether it is a local
	// view (0x97A090), takes its view (0x978A30) and the view's HUD object (0x581330), and clears that object's flag +0x1588
	// with a refresh of kind 0x19 (0x5D0A40); with no local view it does nothing. Returns 1; no variable, message or sync.
	"STUStatescriptActionCancelToggleCrouch",
	// "Play an intro or outro" STUStatescriptActionRestartAnim (vtable 0x2622EE8): slot 9 is the shared executor 0x1B6EBA0, which calls slot 10,
	// ignores its result and follows m_outPlug (+0x88, 0x1B73FA0). Slot 10 0x90C830 evaluates the handle m_animID (+0x90),
	// returns when the owner's table at +0x5C0 already maps it (0xA09910), else finds the handle's entity (0x1B8D3B0,
	// 0x1B931C0; IsA 0x2D183F8) and starts its animated timeline (0xCBEEE0: the entity's own +0x228.. fields, +0x344 byte).
	// Slot 11 0x90C970 files the handle in that table (0xA08880 -> 0xA088A0: a 16-bucket list at +0x110). No variable,
	// message or sync field.
	"STUStatescriptActionRestartAnim",
	// "Play an animation" STUStatescriptActionPauseAnim (vtable 0x2622E70): slot 9 is the same shared executor 0x1B6EBA0 (slot 10, then
	// m_outPlug). Slot 10 0x90C2C0 evaluates the handle m_animID (+0x90) and the float at +0x98; when that is above 0 and
	// the owner's table at +0x5C0 does not hold the handle (0xA09910), it plays the animation on the handle's entity
	// (0x1B8D3B0 / 0x1B931C0, component 0x27 0xBCE970, 0x90BFC0 / 0x90D2F0). Slot 11 0x90C720 files the handle there
	// (0xA08880). No callee of either is the variable write 0x1B8D150, the message build 0x1BA7970 or the out-plug follow
	// 0x1B73FA0 (deob --full).
	"STUStatescriptActionPauseAnim",
	// The spectator camera's front-end actions (read 2026-11-23, the direct callees of each execute, slot 10): none calls the
	// variable write 0x1B72D60 or a statescript sender (0x905F80, 0x9064B0), so the server follows m_outPlug.
	// "Save a setting" STUStatescriptActionSetLocalPPlayerSetting (vtable 0x26506D0, 055A n195, 1155 n201): 0xACEAF0 writes the value into the local
	// player's settings record by key (0x4412B0, 0x441590) and saves it (0x77CA90); a changed setting reaches the server as
	// its own 21623 (Match.ChangeSetting).
	"STUStatescriptActionSetLocalPPlayerSetting",
	// "Cancel" STUStatescriptActionCancelCustomSpectatorOptions (vtable 0x2640680) and "Restore defaults" STUStatescriptActionRestoreCustomSpectatorOptionsToDefaults (vtable
	// 0x26406F8) of the custom spectator options screen 2AA1, which only the client plays (055A n219, a client-only branch,
	// button 124): 0xA60C90 -> 0xBAE3C0 and 0xA60CF0 -> 0xBAE450 (-> 0xBAE3C0, 0xBAED20) change the client manager's copy
	// of the options (0x2F586E0 +0x140 by 0xBDFB60, 0xBDB910). Commit's own slots are the shared ones.
	"STUStatescriptActionCancelCustomSpectatorOptions",
	"STUStatescriptActionRestoreCustomSpectatorOptionsToDefaults",
	// "Pause the replay" STUStatescriptActionReplayTogglePause (vtable 0x2632D68, 1155 and 1831, the replay's camera): 0x9BEBF0 finds the replay system
	// (0xBDCFA0) and toggles its pause (0x827600, 0x82F420). 0B6B plays 1155 only in a replay, kill cam or highlight scope
	// (n9), which the server never is.
	"STUStatescriptActionReplayTogglePause",
	// "Spectator camera setting" STUStatescriptActionSaveCameraBookmark (vtable 0x2624560, 0D04 n7, 1155 n86): 0x911FC0 online sends the server
	// 21620 {m_index, m_cameraFov} through the server link (0x611C10) and keeps nothing; in a replay it writes the client's own
	// store. The server's part is the message (Match.SaveCamera).
	"STUStatescriptActionSaveCameraBookmark",
}

// ReadState is a state whose stock client code was read slot by slot (or that the client never makes) and does no server
// work: the server's part is the base state's (on, its plugs and sub-graph, its end). Unlike PresentationState (a role table
// verdict, flagged stub), each class of readStates names the client code or the data that settles it.
type ReadState struct{ runtime.Base }

// readStates are the classes modelled as ReadState.
var readStates = []string{
	// "Look up a value" (STUStatescriptStateDataFlowMapping, vtable 0x262F640, sync codec none): begin 0x9A6B60 (and slot 25, 0x9AEB70, the same body)
	// finds the m_entity's data-flow component and registers the state as the provider of flow m_dataflow (0x8F63C0); end 0x9A6B70
	// -> 0x9AE8B0 unregisters it (0x64E050 -> 0x97B710, the store at component +0x1218). Slots 55 to 57 (0x9A6A80, 0x9A69D0,
	// 0x9A6910) are the provider's getters: each evaluates m_answer (STU +0xF0) when the store's reader asks (an int, an entity, a
	// float; no value: the null id) and writes nothing back. The store's readers are the client's UI and animation; no variable,
	// message or sync field of the graph comes from it, so the server only keeps the state on and off.
	"STUStatescriptStateDataFlowMapping",
	// "Stage with a second branch" (vtable 0x2637310, sync codec none): begin, end and update are the shared empty function
	// 0x1CE5640; its own slots 56 (0x9FB880: fires the plug m_clientOnlySubgraphPlug, STU +0xE8, through 0x1B73FA0) and 57 (0x9FB8D0: walks
	// the states of that plug, 0x1B70480 each) run only the plug's sub-graph, and every node that plug links is client-only
	// (TestStageSecondBranchLinksOnlyClientNodes), which the server's node filter never runs.
	"STUStatescriptStateClientOnlyController",
	// "Show a tip" (vtable 0x26392E8, sync codec none): begin 0x9FD280 takes a list of the client manager (0x2F586E0 +0x140,
	// a local service), builds the key of the state (0xD0F140: its graph's id, its state index, its entity, the entity's
	// component +0xB0) and adds it once (0x645240 -> 0x5F0FE0); end 0x9FD300 builds the same key and removes it (0x6452C0).
	// The tips HUD reads that list and the state's own fields; nothing is written to the graph or sent, so the server only
	// keeps the state on and off.
	"STUStatescriptStatePopulateTips",
	// "Send values from the server": the client never makes the class (no impl record: its node factory has no entry for it)
	// and its codec has no payload, so the client reads nothing of the state but its on/off. Its m_vars are variables its
	// graph already syncs (TestSendValuesStateListsOnlySyncedVariables: 98 of 98 over the install), which reach the client
	// through m_syncVars whether the state is on or not.
	"STUStatescriptStateForceSyncVars",
	// "Damage an area" (scriptedit's title; vtable 0x2620FF0, sync codec none): the audio mixer's threat importance of a sound
	// source. Begin 0x8EF100 only turns the state's update on (0x1B72DC0); its update (slot 15, 0x8EF2B0) and slots 56/57
	// (0x8EF140, 0x8EF200) feed the client's audio; none of them writes a variable (0x1B72D60), finishes the state
	// (0x1B712E0) or sends a message (0x905F80) in any callee (vq19, deob), and the role table's evidence agrees.
	"STUStatescriptStateSoundImportanceThreat",
	// "Override a value" (vtable 0x2630650, sync codec none): a model look picked by the fraction an expression gives of a
	// health variable (m_lookOverride: looks and thresholds) on m_modelOwner. Begin, end and update are the shared empty
	// 0x1CE5640; slot 14 (0x9AB7C0) sets the look through the entity's model component, slot 56 (0x9AAFA0) only refreshes
	// its watch (0x1B72D80), slot 57 (0x9AB6D0) reads the config: no variable written, no finish, no message (vq19). The
	// health variable and the entity already reach the client through the graph's sync.
	"STUStatescriptStateOverrideModelLook",
	// "Change a value over time" (vtable 0x261DD68, sync codec none): begin 0x8E6390, end 0x8E63E0 and refresh 0x8E6410 all
	// run 0x8F8820, which takes the entity's controller record (0xCC6EF0, component 0x2B by 0xBD4680) and stores there the
	// product of m_scalar and the least m_gyroScalar of the states of the class that are on (floats +0x274 and +0x2AC, the
	// scoped view's factors of Ana, Ashe, Baptiste, Widowmaker); begin and end also add and remove the state from that list
	// (0x1B72530 / 0x1B725C0). No callee writes a variable, finishes the state or sends a message (deob calls: 0xCC6EF0,
	// 0xBD4680, 0xB7C60, 0x1B717F0, 0x1B71C90, the config's evaluate, 0xF64C80, 0xF63740), so the server keeps it on and off.
	"STUStatescriptStateAimSpeed",
	// "Look up a value" STUStatescriptStatePublishGlobalDataFlow (vtable 0x263B7E8, sync codec none): a writer into the client manager's global data-flow
	// store (0x2F586E0 +0x140, slot 0x5FCD90, a local service). Begin 0x9FF580 (and slot 23) evaluates each m_values entry's
	// flow id (STUGlobalDataFlowValue +8, 0xF65540) and creates its store entry (0x5FC640); update 0x9FFBF0 evaluates each
	// entry's value by the flow's type (0xA072F0: float, two vector kinds, id, int) into the store entry +8; end 0x9FF730
	// removes them (0x5FCCF0). The store's other readers (0x5BA9F0, 0x62A630, 0x87AC00) are slots of vtables that are no
	// statescript class (UI bindings), and no graph variable, message or sync field is written, so the server keeps it on and off.
	"STUStatescriptStatePublishGlobalDataFlow",
	// "Play music or an effect" STUStatescriptStateGlobalSound (vtable 0x262C6C8, sync codec none): begin and end are the shared empty 0x1CE5640;
	// slot 14 0x97E3E0 and slots 25/35/36 0x97E3F0 run 0x992A90, which evaluates m_soundEffect (+0xE8) and swaps the client's
	// effect handle at state +0x210/+0x218 (0x1831460 / 0x182C890). No callee writes a variable (0x1B72D60), finishes the
	// state (0x1B712E0) or sends (0x905F80, 0x1BA5070), so the server keeps it on and off.
	"STUStatescriptStateGlobalSound",
	// "Move the camera" (STUStatescriptStateAnimatedCamera, vtable 0x2623A60, sync codec none): begin and end return; slots 15 0x90FE00, 25 0x90FDB0,
	// 56 0x90FD30 and 57/59 (0x90FD70 / 0x90FE50 -> 0x9D5020) evaluate the camera path into the local view (0x978A30) and
	// turn the update on (0x1B72DC0) and a watch (0x1B700C0); none of them or their callees writes a variable, finishes the
	// state or sends, so the server keeps it on and off.
	"STUStatescriptStateAnimatedCamera",
	// "Change gravity" STUStatescriptStateOwnerPhysicsGravityScalar (vtable 0x262FCE0, sync codec link): slots 16/25/56/57 run 0x9AD8C0, which takes the
	// entity's component 4 (0x1AEBB30: word 0 bit 4, the model's), returns when component 1's byte +0x230 bit 0 is set, and
	// otherwise stores in the model's object (+0x130) the product of m_scalar (+0xE8, 0x8F6350) over the states of the
	// class that are on (+0x9B0, start 1.0 at 0x25E17C0) and whether any is (+0xE40 bit 0); slot 55 0x9A7104 is the
	// destructor. No variable write, finish or send in any callee (0xCC6EF0, 0x1AEBB30, 0x1B0A1E0, 0x1B72E30, 0x1B717F0,
	// 0x1B71C90, 0x8F6350), so the server keeps it on and off.
	"STUStatescriptStateOwnerPhysicsGravityScalar",
	// "Change the controls" STUStatescriptStateCamera3P (vtable 0x2634760): begin and end are the base defaults; slot 17 0x9D1CE0 -> 0x9D2E70
	// copies its camera view parameters, slot 36 0x9D1CF0 (gated on the begun flag) -> 0x9D2630 hands them to the local view's
	// possessor (0x978a30, component 43); slots 56/57/59/60 run 0x9D2140, 0x9D2630 and 0x9D2E70 again. 0x9D2E70 writes only
	// the camera block at the state's +0x218 (+0xC4.. +0x218 from its config vars, 0x8F6350 / 0x1B721B0, and the list at
	// +0x210 from its 53rd config var through 0x1B7E940..0x1B7F700). No callee of any slot is the variable write 0x1B8D150, the message
	// build 0x1BA7970 or the out-plug follow 0x1B73FA0 (deob of each slot), so the server keeps it on and off.
	"STUStatescriptStateCamera3P",
	// "Zoom the view" STUStatescriptStateCameraTransform (vtable 0x26247A0): begin 0x912AA0, end 0x912AE0, slots 15/25/43 (0x912B30, 0x912B00,
	// 0x912B10) all run 0x916B00, which evaluates m_fovValue (field of view) and m_cameraType (mode) and pushes them to the local
	// camera (0xBF5330 through 0x978a30), between the base begin/end 0x1B72530 / 0x1B725C0; no callee is the variable write
	// 0x1B8D150, the message build 0x1BA7970 or the out-plug follow 0x1B73FA0 (deob of each slot).
	"STUStatescriptStateCameraTransform",
	// "Voice lines of an entity" STUStatescriptStateOverrideVoiceDef (vtable 0x2672DE0): begin 0xD43390 (+0x1C0 = -1, then 0xD529E0) pushes the voice
	// set m_override on m_target's voice component (0x8F6A20, res_acquire 0x173B8F0, 0xBE6830); end 0xD433A0 pops it (0xBE67A0);
	// slot 25 0xD439A0 is 0xD529E0 again. Client audio only: no callee is the variable write 0x1B8D150, the message build
	// 0x1BA7970 or the out-plug follow 0x1B73FA0 (deob of each slot).
	"STUStatescriptStateOverrideVoiceDef",
	// "Show a beam" STUStatescriptStateBeamEffect (vtable 0x262D1A0): slots 16 0x97FB90, 17 0x980900 and 58 0x97FB10 draw the effect m_beamEffect
	// between its entities (0x21EB2E0 only to reach the owner's view, 0x978A30); no callee is the variable write 0x1B8D150,
	// the message build 0x1BA7970 or the out-plug follow 0x1B73FA0 (deob --full of each slot). The server reads its fields as
	// data where it needs them (combat.shots' tethers).
	"STUStatescriptStateBeamEffect",
	// "Scope zoom" STUStatescriptDisableGyroUntilIronsight (vtable 0x261E0F8): begin is 0x9A8390 (0x1B94D50's flags on the state), slot 15 0x8E6730 ->
	// 0x8F8F70 evaluates m_shouldDisableGyro as a bool (0xF64940) and stores it in the byte +0x270 of the entity's (0xCC6EF0) component
	// 43 (0xBD4680) at 0x8F9258; end 0x8E64C0 clears that byte (0x8E6716). No callee is the variable write 0x1B8D150, the
	// message build 0x1BA7970 or the out-plug follow 0x1B73FA0 (deob --full): a flag of the client's own component.
	"STUStatescriptDisableGyroUntilIronsight",
	// "Hold a ledge" STUStatescriptStateDetachFirstPerson (vtable 0x2623CD8; begin and end the base defaults): slot 56 0x910050 evaluates its config
	// vars (0x8F6350, 0x1B721B0, 0xF65540; the hard point through 0x69E980) and hands a look target (matrix, entity, weight) to
	// the entity's component 43 (0xBD4680) through 0x803BD0; slot 57 0x910400 clears it (0x803BA0). No callee is 0x1B8D150,
	// 0x1BA7970 or 0x1B73FA0 (deob --full): the client's look target, not the ledge mover (STUStatescriptStateLedgeClimb, mover.LedgeStateClass).
	"STUStatescriptStateDetachFirstPerson",
	// "Touch detection" STUStatescriptStateContactSet (vtable 0x262D7C8; begin and end the shared empty 0x1CE5640): its update (slot 17 0x9841F0
	// -> 0x990080) loads the contact set m_contactSet (a STUConfigVarContactSet asset, 0x17D2ED0) and the model of the entity
	// m_contactableHandle (0xF65220, 0x1B8D3E0, vt+232) and files them in the client manager's contact service (0x2F586E0 +0x140 slot 11,
	// 0x6E2AA0; add 0x5F2660, refresh 0x5F3DB0); slot 58 0x9841B0 removes the entry (0x98B120 -> 0x5F3D00) or reschedules the
	// update (0x1B72EB0). No callee is 0x1B8D150, 0x1BA7970, 0x1B73FA0 or 0x1B712E0 (deob --full): the client's surface contact
	// effects, a local service; the server keeps the state on and off.
	"STUStatescriptStateContactSet",
	// "Steer" STUStatescriptStateModifyThrottle (vtable 0x26312C8): begin 0xD2D770 files the state in its instance's list of such states (0x1B717F0)
	// and turns its update on (0x1B72DC0); its update (slot 15 0x9B06A0) and end (0x9B06B0) run 0x9B2E50, which takes the
	// local player's input object (ctx vt+0x240, is-a 0x2CFF278, 0x581330) and, while the graph's entity is that player's
	// (0x5CD450 == 0xCC6EF0), writes there the steering of the last state of the list that is on: +0x1121 on, +0x1124
	// m_rawScaleX, +0x1128 m_rawScaleY (0x8F6350 floats), +0x1130 m_overrideClientForwardDir (0x1B721B0 vector). The input update (0x70C7E1 ->
	// 0x70E4E0) reads it: the client's own aim and move input, which reaches the server in its commands. No callee writes a
	// variable, sends a message, follows a plug or finishes the state.
	"STUStatescriptStateModifyThrottle",
	// "Touch detection" STUStatescriptStateOverrideContactSet and "Change this entity" STUStatescriptStateOverrideFoleySet (vtables 0x262D9B8, 0x262C4D0; one family, update
	// 0x993330 / 0x993750 on the entity m_targetEntity +0xF8): each clears the previous entity's component 15 (STUAudioOverrideComponent) override
	// (+0x20/+0x28, +0x30/+0x38) and sets it from the asset of the first active state of the class naming that entity
	// (+0xF0 of the 0xE8 asset field: 43994F1B's contact set m_contactSet, 93B8758C's m_foleySet). Client-local effect data:
	// nothing written back to a variable or the wire, no message, no follow.
	"STUStatescriptStateOverrideContactSet",
	"STUStatescriptStateOverrideFoleySet",
	// The spectator camera's presentation states (0B6B's graphs 055A, 11BB, 1155; read 2026-11-23, the direct callees of each own
	// slot): none of them calls the variable write 0x1B72D60, the state's finish 0x1B712E0 or a sender (0x905F80, 0x9064B0, the
	// server link 0x611C10), so the server keeps them on and off.
	// "Look at a point" STUStatescriptStateCameraLookAt (vtable 0x2624338, 055A n42, 11BB n21): slot 56 0x911920 evaluates its eye,
	// target and field of view into the local player's view (0x978A30) through its possessor component 43 (0xBD4680); slots 55
	// 0x911EEC, 57 0x911E50 and 59 0x911EB0 call only 0x1B45600, 0x1B6F980, 0x8F4480, 0x9135A0 and 0x6A14E0.
	"STUStatescriptStateCameraLookAt",
	// "Spectator camera" STUStatescriptStateSpectatorCamera (vtable 0x2634B48, 1155 n111): slot 25 0x9D45D0 evaluates m_viewOverride and its camera
	// floats (0x9D4700) and calls slot 36 0x9D46C0 when the entity changed, which hands them to the local player's view
	// (0x582B10, 0x978A30, component 43 0xBD4680); slots 55 0x9D4170, 56 0x9D4450, 57 0x9D45B0 and 59 0x9D4240 keep that view's
	// handle (0x9D48C0, 0x9D39B0).
	"STUStatescriptStateSpectatorCamera",
	// "Sound importance" STUStatescriptStateForceSoundImportance (vtable 0x261C4D0, 1155 n116): slot 28 0x8E3D60 caches m_targetEntity and m_importance;
	// slots 56 0x8E3B60 and 57 0x8E3CA0 give the local view's audio mixer the entity's importance (0x978A30, 0xD8D030) and
	// take it back.
	"STUStatescriptStateForceSoundImportance",
	// "Hide the low health effect" STUStatescriptStateSuppressLowHealthEffect (vtable 0x262CB28, 055A n1): slots 56 0x97F1C0 and 57 0x97F440 take the
	// state entity's possessor component 43 (0xCC6EF0, 0xBD4680) and hand it to 0x803B40 and 0x803EC0 (the screen effect by
	// the class's name, INFERRED); slot 55 0x9A7110 is the destructor.
	"STUStatescriptStateSuppressLowHealthEffect",
}

// cosmeticEntity is a state whose out variable holds a handle to it while active, {kind, instance, state, 0}: a cosmetic child
// entity (the gun model; kind 1, m_out_Handle: stock 0xd26d50 from the begin 0x9aaf20 links it through 0x1b73280, 0254 #49) and
// a UX presenter (kind 4, m_out_ViewModelHandle at +0x140: the stock begin 0xd597d0 links it through 0x1b72de0).
type cosmeticEntity struct {
	runtime.Base
	kind  int
	field string
	v     *runtime.Var
}

func (c *cosmeticEntity) OnBegin() {
	c.v = nil
	if target, ok := expr.Lvalue(c.Field(c.field)); ok {
		c.v = c.Link(target, 0, 0.0, true, false)
	}
}

func (c *cosmeticEntity) OnEnd(finished bool) {
	if c.v != nil {
		v := c.v
		c.v = nil
		if c.kind == 1 {
			// MEASURED (kit sweep 2026-11-14, the handle sent with its binding, driver outputWriter): after the end the client's
			// record holds an empty handle as the base, unbound (Ana #49, Ashe #7506, Roadhog #2712, Widowmaker #93)
			v.SetBase(expr.Handle{})
		}
		c.Unlink(v, false)
	}
}

func (c *cosmeticEntity) Output(slot int) expr.Value {
	return expr.Handle{Kind: c.kind, Instance: c.Inst.ID, State: c.Index}
}

// gamePadVibration ends itself after its vibration's length: the duration of the record m_vibration names (the graph
// file's records) over its speed (m_timeScalar; none = 1), to the millisecond. It is aborted at once when no record is
// named, when the speed is not above 0.004 (0 too) and when the length is not above 0, holding or not. One that holds (m_looping set),
// and one whose record or speed cannot be read, does not end by itself, as the recorded keys show such a state ended only
// with its parent. A re-begin starts the length again when m_resetOnReentry is set.
type gamePadVibration struct{ runtime.Base }

// vibrationClass is the class of the vibration states.
const vibrationClass = "STUStatescriptStateGamePadVibration"

// vibrationEnds is the param of the timer that ends the state; a speed not above smallestSpeed (as a float32) gives it no
// length.
const (
	vibrationEnds = 1
	smallestSpeed = 0.004
)

func newVibration(s *runtime.State) runtime.Hooks {
	return &gamePadVibration{Base: runtime.Base{State: s}}
}

func (g *gamePadVibration) OnEnter() { g.start() }

func (g *gamePadVibration) Reentry() {
	if restart := g.Field("m_resetOnReentry"); restart != nil && expr.Truthy(g.Evaluate(restart, false)) {
		g.Inst.CancelWhere(func(e *runtime.Event) bool {
			return e.State == g.State && e.Kind == runtime.Timer && e.Param == vibrationEnds
		})
		g.start()
	}
}

func (g *gamePadVibration) start() {
	named := g.Field("m_vibration")
	if named == nil {
		g.Request(runtime.Abort, 0)
		return
	}
	seconds, ok := g.duration(named)
	if !ok {
		return
	}
	speed := 1.0
	if field := g.Field("m_timeScalar"); field != nil {
		v := g.Evaluate(field, false)
		if !number(v) {
			return
		}
		speed = expr.Float(v)
	}
	length := 0.0
	if expr.F32(speed) > expr.F32(smallestSpeed) {
		length = expr.F32(expr.F32(seconds) / expr.F32(speed))
	}
	if length <= 0 {
		g.Request(runtime.Abort, 0)
		return
	}
	// the hold is read after the record, speed and length checks (stock begin 0xc87b30): a holding vibration with no record or
	// no length is aborted too
	if vibrationHolds(g.State) {
		return
	}
	g.TimerAt(max(secondsToMS(length), 0), vibrationEnds, false)
}

func (g *gamePadVibration) Timer(param int) {
	if param == vibrationEnds {
		g.RequestFinish(0)
	}
}

// duration is the length in seconds of the vibration record a config var names, itself or through a value that holds
// the record's GUID.
func (g *gamePadVibration) duration(named any) (float64, bool) {
	store := g.Inst.Comp.Graphs()
	if store == nil {
		return 0, false
	}
	if seconds, ok := store.Vibration(named); ok {
		return seconds, true
	}
	if asset, ok := g.Evaluate(named, false).(expr.Asset); ok {
		if record, ok := store.Record(asset.GUID); ok {
			return record.Seconds()
		}
	}
	return 0, false
}

// vibrationHolds says whether a vibration state is set to hold (m_looping), so that it does not end by itself.
func vibrationHolds(s *runtime.State) bool {
	hold := s.Field("m_looping")
	return hold != nil && expr.Truthy(s.Evaluate(hold, false))
}

// TargetSearcher is a world that runs the searches of TrackTargets states. SearchTargets is one scan, the best target first; false
// when the world runs none for the state, which then finds nobody and sends the empty list it always sent.
type TargetSearcher interface {
	SearchTargets(s *runtime.State) ([]uint32, bool)
}

// TargetMeasurer is a world that measures the targets of a search. MeasureTargets are the metres from the search to each of the
// entities, in their order; nil when they are not measured, and then no distances are written.
type TargetMeasurer interface {
	MeasureTargets(s *runtime.State, targets []uint32) []float64
}

// The fields the state reads itself, at the client's offsets (from 0xc95590, 0xca9460 and 0xcae3b0); the search's own are in
// query/search.go.
const (
	trackList = "m_out_Targets"
	// trackCount is the state's second output variable, the number of entities its list holds.
	trackCount = "m_out_CountOnly"
	// trackDistances (+0x1d0) gets a distance for each entry of the list, in the list's order: a blast's falloff looks its target's
	// up by the place in the list.
	trackDistances = "m_out_TargetDistances"     // +0x1c8, the variable the state keeps its entities in
	trackRate      = "m_updateRate"              // +0x214, the update rate: 1, 2, 3, 4 scan every 3, 6, 12, 30 frames, any other every frame
	trackRetest    = "m_allowTargetsToBeRemoved" // +0x21d, a member is tested again at each scan; without it a member stays for good
	trackLinger    = "m_delayBeforeRemoval"      // +0x1b8, seconds a member that fails its test again is kept after its first failing scan
	trackMostHeld  = "m_maxNumberOfTargets"      // +0x1c0, at most this many entities in the list
	trackOrder     = "m_sortTargetsBy"           // +0x210, and trackRanking +0x1e8: a state with either keeps its list sorted (0xcae3b0)
	trackRanking   = "m_sortTargetsRule"
)

// trackPeriods are the frames between the scans of a state, by its update rate (0xca9460); there is no rate 0.
var trackPeriods = [...]int{1: 3, 2: 6, 3: 12, 4: 30}

// trackTargets is STUStatescriptStateTrackTargets (vtable client routine, begin 0xc93570, update 0xc95590) in a TargetSearcher: it
// scans at its begin, then at most once in a command frame, when its rate says so
// (due), and keeps its entities in m_out_Targets as the client does (merge): a member stays until it is tested again and
// fails, and a state that does not test its members again keeps its list through an empty search. The payload is the list, each
// target with the age 0.
type trackTargets struct {
	runtime.Base
	targets  []uint32
	searches bool
	last     int            // the command frame of the last decision (client +0x4b0), -1 at the begin
	lost     map[uint32]int // when (ms) each member first failed its new test (client table +0x1c0, 0xc96c60)
	// struck is when (ms) this activation last struck each prop (strike).
	struck map[int]int
	held   []uint32 // search's list of what the variable holds, kept for the next: nobody else holds it
}

func (t *trackTargets) OnEnter() {
	t.targets, t.searches, t.last, t.lost, t.struck = t.listed(nil), false, -1, nil, nil
	if t.search() {
		t.Ticks()
	}
}

// listed are the entities the state's variable holds, appended to out (an empty list).
func (t *trackTargets) listed(out []uint32) []uint32 {
	target, ok := expr.Lvalue(t.Field(trackList))
	if !ok {
		return nil
	}
	if v := t.Inst.FindVar(target.Scope, target.ID, false); v != nil {
		return appendEntitiesOf(out, v.Value())
	}
	return nil
}

// holdsList says whether the state's list variable holds a list. The client's scan (0xcae3b0 at 0xcafa2a) finds the variable
// (0x1ba3490) and writes the list, an empty one too, when the variable is absent or its value is not of the array type 0xc
// (0x1ba3fa0), as well as when an entity joined or left. Without this write an empty search left #375 absent on the server
// while the owner's client held an empty list: every frame of Wrecking Ball's Fireball (0x1203 n58, on while the claw pulls)
// its client undid and reran the write (ds6, fresh_w139 item 2).
func (t *trackTargets) holdsList() bool { return holdsList(t.State, trackList) }

// holdsList says whether the state's list variable named by field holds a list (true when it names none). The Shockwave's
// update tests its list variable the same way (0xCADD95..0xCADDD1).
func holdsList(s *runtime.State, field string) bool {
	target, ok := expr.Lvalue(s.Field(field))
	if !ok {
		return true // no variable to write
	}
	v := s.Inst.FindVar(target.Scope, target.ID, false)
	if v == nil {
		return false
	}
	switch v.Value().(type) {
	case expr.Array, expr.Map:
		return true
	}
	return false
}

func (t *trackTargets) Tick() {
	if t.searches && t.due() {
		t.search()
	}
	t.Base.Tick()
}

// due reports whether the state scans at this update: it decides once in a command frame, at the frame's last ms.
func (t *trackTargets) due() bool {
	c := t.Inst.Comp
	if t.last >= 0 && c.Now%c.FrameMS != c.FrameMS-1 || t.last == c.Frame {
		return false
	}
	defer func() { t.last = c.Frame }() // rateDue asks for the decision before this one
	rate := data.Int(t.Field(trackRate))
	if rate < 1 || rate >= len(trackPeriods) {
		return true
	}
	return rateDue(uint32(t.Node.RID), c.Entity, c.Frame, t.last, trackPeriods[rate])
}

// rateDue is 0xca9460's test for a state with an update rate of period frames that last decided at frame last: due when
// the hash of the node and the entity makes the frame one of its period, or when a whole period has passed since.
func rateDue(rid, entity uint32, frame, last, period int) bool {
	h := uint32(0x811c9dc5) // FNV-1a over the id's bytes, the lowest first
	id := rid ^ entity
	for shift := 0; shift < 32; shift += 8 {
		h = (h ^ id>>shift&0xff) * 0x1000193
	}
	return int32(h+uint32(frame))%int32(period) == 0 || uint32(last+period) <= uint32(frame)
}

// search is one scan; false when the world runs none for the state.
func (t *trackTargets) search() bool {
	searcher, ok := t.Inst.Comp.World.(TargetSearcher)
	if !ok {
		return false
	}
	passing, runs := searcher.SearchTargets(t.State)
	if !runs {
		return false
	}
	t.searches = true
	t.last = t.Inst.Comp.Frame
	// The client compares with what the variable holds now, not with its last write: each scan reads the list var
	// (+0x1c8) into its held list (0xcaf31d..0xcaf39a, 0x1b7e940 iterator, append 0xd63730), counts a candidate that is
	// not held as joined (0xcaf56b..0xcaf674) and a held one that fails as left (0xcaf6c0..0xcaf6ef), and writes when
	// either count is above 0 (0xcafa5c..0xcafa95). So a list another node cleared is written again at the next scan:
	// Wrecking Ball's ball clear (0x1203 n197 -> n196 empties #468) is undone by n57's next scan, which the n169 watch
	// then follows into #1184 (wb5).
	// A state without a list var takes the other path (0xcafa02 -> 0xcb007a, not read here): it keeps comparing with its
	// last list, as before.
	held := t.listed(t.held[:0])
	t.held = held // merge makes found anew: no list holds held
	found := t.merge(held, passing)
	was := held
	if _, ok := expr.Lvalue(t.Field(trackList)); !ok {
		was = t.targets
	}
	if !slices.Equal(found, was) || !t.holdsList() {
		t.targets = found
		if target, ok := expr.Lvalue(t.Field(trackList)); ok {
			items := make(expr.Array, len(found))
			for i, id := range found {
				items[i] = expr.Entity{ID: id}
			}
			t.Inst.Write(target, true, items)
		}
		// How many it holds, in the state's second output variable (after LeSqueed's vm-casc-parser commit 5e64802f): 31 of
		// the install's states name it, 19 of them with no list, the mine's trigger among them; every graph reads it as "> 0"
		// or against another count (HYPOTHESIS for the meaning: a count, not a flag; gap-trace-states).
		if target, ok := expr.Lvalue(t.Field(trackCount)); ok {
			t.Inst.Write(target, true, len(found))
		}
	}
	t.measure(searcher, found)
	// strike (dm1's guess) is not run: its premise, the quick melee's blast taking nothing, was the mapper's zero for an absent
	// m_value; the client's path default gives that blast's prop damage -1 (s74), so its strength takes the zone through the
	// client's own path and the guess took the zone twice.
	return true
}

// propHitLevel is the level of a strike: the default of the client's other two hit records (the impact's 0xD8B3DC and the
// explosion's 0xD8CA2F, 3 each), as ModifyHealth names none.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
const propHitLevel = 3

// strike is the server's rule for what a search's health change does to the map's breakable props, which the search does not list:
// each prop in the state's volume takes the damage of the ModifyHealth states fed by the state's list, once, or once a period for
// a state with a period (modifyHealthState). It is the shared path of every source that hits through a search: melees, charges,
// slams, the beams of Winston and Moira, Doomfist's punch.
// RETIRED (s74, not called): it was a HYPOTHESIS from the user's report of retail, built on the quick melee's blast (graph 0x43
// m_damageOverride) taking nothing. That 0 was the mapper's zero for an absent nested m_value; the client's PhysicsExplosion default
// function (record of D8915B1D, path 6AF88C97) gives -1, so the blast takes its strength (0x1ABBE30) and melee, hammer, flail,
// Winston's beam, Swift Strike and Doomfist's punch break fences through the client's own path. Moira's beam has no blast.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
func (t *trackTargets) strike() {
	world, ok := t.Inst.Comp.World.(PropStriker)
	if !ok {
		return
	}
	damage, period := 0.0, 0
	for _, node := range t.feeds() {
		spec := data.Obj(node.Fields["m_modifyHealth"])
		amount := expr.Float(t.Evaluate(spec["m_amount"], false))
		if data.Int(spec["m_behavior"]) != 0 { // a damage package
			amount = -amount
		}
		if -amount > damage {
			damage, period = -amount, 0
			if data.Int(node.Fields["m_loopModification"]) != 0 && node.Fields["m_overTimeSeconds"] != nil {
				period = expr.RoundHalfAway(expr.Float(t.Evaluate(node.Fields["m_overTimeSeconds"], false)) * 1000)
			}
		}
	}
	if damage <= 0 {
		return
	}
	now := t.Now()
	world.StrikeProps(t.State, damage, propHitLevel, func(placeable int) bool {
		if at, was := t.struck[placeable]; was && (period <= 0 || now-at < period) {
			return false
		}
		if t.struck == nil {
			t.struck = map[int]int{}
		}
		t.struck[placeable] = now
		return true
	})
}

// feeds are the ModifyHealth states of the graph that name the state's list as their targets.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
func (t *trackTargets) feeds() []*graph.Node {
	if held, ok := feedsOf.Load(t.Node); ok {
		return held.([]*graph.Node)
	}
	var out []*graph.Node
	if list, ok := expr.Lvalue(t.Field(trackList)); ok {
		for _, node := range t.Inst.Graph.Nodes {
			if node.Class != "STUStatescriptStateModifyHealth" {
				continue
			}
			if target, ok := expr.Lvalue(node.Fields["m_healthPoolOwner"]); ok && target == list {
				out = append(out, node)
			}
		}
	}
	feedsOf.Store(t.Node, out)
	return out
}

// feedsOf keeps each TrackTargets node's feeds: the graphs do not change.
//
//lint:ignore U1000 kept for work in progress on this branch; not called yet
var feedsOf sync.Map

// measure writes the distances of the list at every scan: the entities move while the list stays the same.
func (t *trackTargets) measure(world any, found []uint32) {
	target, named := expr.Lvalue(t.Field(trackDistances))
	measurer, measures := world.(TargetMeasurer)
	if !named || !measures {
		return
	}
	distances := measurer.MeasureTargets(t.State, found)
	if distances == nil {
		return
	}
	items := make(expr.Array, len(distances))
	for i, d := range distances {
		items[i] = expr.F32(d)
	}
	t.Inst.Write(target, true, items)
}

// merge is the list after a scan (0xcae3b0) that found passing, the best first, of a state that held held. A member stays
// whatever the scan found of it; only a state that tests its members again (m_allowTargetsToBeRemoved) loses the ones that no longer
// pass. Such a member that fails is kept the state's linger (m_delayBeforeRemoval, seconds) from the first scan it failed,
// and a scan it passes in between forgets the failure. New ones join behind the members. A
// state with a ranking (m_sortTargetsBy or m_sortTargetsRule) sorts the list: here what passes stands in the order the search gave
// them, and the members kept without passing stand behind. HYPOTHESIS, since the client sorts them all by where they are now;
// refuted by a list with a failing member before a passing one that ranks better. At most
// m_maxNumberOfTargets stay.
func (t *trackTargets) merge(held, passing []uint32) []uint32 {
	var failing []uint32
	retests := data.Truthy(t.Field(trackRetest))
	for _, member := range held {
		if retests && !slices.Contains(passing, member) {
			failing = append(failing, member)
		} else {
			delete(t.lost, member)
		}
	}
	linger := 0 // ms
	if t.Field(trackLinger) != nil {
		linger = int(math.Round(expr.Float(t.EvalField(trackLinger, false)) * 1000))
	}
	now := t.Now()
	if linger > 0 {
		for _, id := range failing {
			if _, noted := t.lost[id]; !noted {
				if t.lost == nil {
					t.lost = map[uint32]int{}
				}
				t.lost[id] = now
			}
		}
		failing = nil
	}
	for id, since := range t.lost {
		if since+linger < now {
			if slices.Contains(held, id) {
				failing = append(failing, id)
			}
			delete(t.lost, id)
		}
	}
	var out []uint32
	join := func(ids []uint32, again bool) { // again: an entity that is in the list already is put in it again
		for _, id := range ids {
			if !slices.Contains(failing, id) && (again || !slices.Contains(out, id)) {
				out = append(out, id)
			}
		}
	}
	if data.Int(t.Field(trackOrder)) != 0 || t.Field(trackRanking) != nil {
		join(passing, true)
		join(held, false)
	} else {
		join(held, true)
		join(passing, false)
	}
	if t.Field(trackMostHeld) != nil {
		if most := max(expr.Int(t.EvalField(trackMostHeld, false)), 0); len(out) > most {
			out = out[:most]
		}
	}
	return out
}

// Payload is the list the state found: the entity and its age of each target. A state that never searched sends the
// empty list it always sent.
func (t *trackTargets) Payload() runtime.Payload {
	if !t.searches {
		return runtime.Payload{"targets": []any{}}
	}
	list := make([]any, len(t.targets))
	for i, id := range t.targets {
		list[i] = [2]int{int(id), 0}
	}
	return runtime.Payload{"targets": list, "listed": true}
}

// effect is an effect (StEC wire form): a plain state whose payload is its activation counter & 3 (reader
// client routine; the client keeps it as its own counter when the state is on).
type effect struct {
	runtime.Base
	items []runtime.PayloadItem // PayloadItems' list
}

func (e *effect) Payload() runtime.Payload { return runtime.Payload{"counter": e.Counter & 3} }

// PayloadItems is Payload as its list, made with no map, and the one list while the counter stays: a capture every tick only holds
// and compares it.
func (e *effect) PayloadItems() []runtime.PayloadItem {
	if counter := e.Counter & 3; e.items == nil || e.items[0].Value != counter {
		e.items = []runtime.PayloadItem{{Name: "counter", Value: counter}}
	}
	return e.items
}

// freshMS is how old a pulse may be to count as fresh.
const freshMS = 500

// pulser pulses its client-only subgraph (vtable client routine): OnEnter and every begin while active
// pulse once, and the client follows its plug m_clientOnlyPlug once per pulse. Its payload
// (reader client routine) is a bit and the 8-bit count of pulses: a count that moved on pulses the client as often
// (mod 256); a state the client reads for the first time pulses once only with the bit set (or the node's
// m_allowLatePulseIfClientJoinsLate, node +0xF0), else it takes the count as seen. The server sends its own pulse count, and the bit while
// a pulse is FRESH_MS old or younger and came FRESH_MS or more after the instance began, so that a pulser a later
// frame begins (01CF st108 at a death) pulses on the client and the ones on since the spawn do not (unverified: the
// server's writer is not in the client).
type pulser struct {
	runtime.Base
	pulses    int
	pulsedAt  int
	hasPulsed bool
}

func (p *pulser) OnEnter() { p.pulse() }

func (p *pulser) Reentry() { p.pulse() }

func (p *pulser) pulse() {
	p.pulses = (p.pulses + 1) & 0xFF
	if p.Now()-p.began() >= freshMS {
		p.pulsedAt, p.hasPulsed = p.Now(), true
	}
}

// began is when the pulser's age is counted from: the start of the component's earliest instance (the entity's own script),
// so that an instance started on an entity in play pulses fresh on a client that reads it for the first time, as a pulser a
// later frame begins does: an aura put on an entity in play (the visor's 0x25A mark on a bot, st4), and a graph launched on
// the mode entity at the end of the match (0x282 n15 -> n18, whose pulse is the client's only way into its client-only
// chain n16 -> n1 -> n7 -> n2 STUStatescriptStateSpoolReel, the Play of the Game's replay request: counted from 0x282's own start the
// pulse was stale, the client took the count as seen, and the replay controller 0x828840 never ran, live hl2_potg).
// CLIENT (hl4): the client keeps no age: reader 0x9FD760 takes a bit and an 8-bit count; on the first read (+0x248 == -1)
// it marks the count seen unless the bit or the node's m_allowLatePulseIfClientJoinsLate (+0xF0) is set, then +0x248 = count-1 (one pulse);
// update 0x9FD870 pulses once per count step (diff < 0x80) and skips the server steps in a frame it pulsed itself (list
// +0x218). 0x282 n18 has m_allowLatePulseIfClientJoinsLate = 0 and is the only way into n16 (client-only), so the stock server sent the bit in
// n18's first frame: a pulse in the frame its state first reaches the client is fresh. Whether a pulser begun with its
// entity (spawn) carried the bit is not in the client (the writer is server-only): HYPOTHESIS (pe13, hl3) they do not.
// Test match/TestThePlayOfTheGameStepPulsesTheClientIntoItsReplayRequest (fails without: fresh false).
func (p *pulser) began() int {
	start := p.Inst.Start
	for _, inst := range p.Inst.Comp.Instances() {
		if inst.Initialized && inst.Start < start {
			start = inst.Start
		}
	}
	return start
}

func (p *pulser) Payload() runtime.Payload {
	return runtime.Payload{"fresh": p.fresh(), "count": p.pulses}
}

// PayloadItems is Payload as the list sorted by name (runtime.PayloadItemsOf), made with no map.
func (p *pulser) PayloadItems() []runtime.PayloadItem {
	return []runtime.PayloadItem{{Name: "count", Value: p.pulses}, {Name: "fresh", Value: p.fresh()}}
}

func (p *pulser) fresh() bool { return p.hasPulsed && p.Now()-p.pulsedAt <= freshMS }

// PresentationState is a presentation-only state on the server: the role table (family "presentation") holds the client's own
// code for it (evidence CODE: its slots touch only the client's camera, audio, model look, effects or UI and write no variable
// and send nothing), so the server's part is the base state's: to be on, follow its plugs and sub-graph, and end.
type PresentationState struct{ runtime.Base }

// registerPresentationRoles models every class of the role family "presentation" whose evidence is the client's code and that
// no other file models: a state is a PresentationState, an action follows m_outPlug only (followOutOnly). Both are what the
// runtime did unmodelled, so behaviour is the same; the classes now carry the table's verdict instead of "has no model".
func registerPresentationRoles(r *runtime.Registry) {
	t := roles.Default()
	for _, m := range t.Members("presentation") {
		role := t.Roles[m.Role]
		if role.Kind != "presentation" || !strings.Contains(role.Evidence, "CODE") || r.Models(m.Class) {
			continue
		}
		r.State(func(s *runtime.State) runtime.Hooks { return &PresentationState{Base: runtime.Base{State: s}} }, m.Class)
		r.Handler(followOutOnly, m.Class)
		r.MarkStub(m.Class)
	}
}
