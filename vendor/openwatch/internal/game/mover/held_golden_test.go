// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/world"
)

// The client's mover port replays these ticks too (OpenWatchClient crates/ow-world/src/mover.rs, mover_held.rs): held flights
// (pull.go, a MoveTo's modifier class 1), movement mods (data.go modded / intent, velocity.go shapeThrottles, the time scale)
// and the landing event (Mover.Landed). OW_MOVER_GOLDEN=<dir> writes mover_held_golden.json there. The pulls' configurations
// are test inputs (pull_test.go's dash values and variations), as a graph's MoveTo would configure them (driver BodyScript.Held);
// the graph ends its state when the status is 2 or 4 (StateMoveTo's update), so the pull is given until then.

type heldTick struct {
	goldenTick
	Landed     bool `json:"landed"`
	PullStatus int  `json:"pull_status"`
	AirTicks   int  `json:"air_ticks"`
}

type heldCommand struct {
	goldenCommand
	Pull bool `json:"pull"` // the pull is given to the mover before this command's step (SetPull)
}

type heldMod struct {
	Index    int     `json:"index"`
	Op       int     `json:"op"`
	Value    float64 `json:"value"`
	Start    int     `json:"start"`
	End      int     `json:"end"`
	HasEnd   bool    `json:"has_end"`
	Priority float64 `json:"priority"`
	Key      [3]int  `json:"key"`
}

type heldScenario struct {
	Name      string                `json:"name"`
	Triangles []collision.Triangle9 `json:"triangles"`
	Start     [3]float64            `json:"start"`
	Yaw       int                   `json:"yaw"`
	Mods      []heldMod             `json:"mods"`
	Pull      *PullConfig           `json:"pull"`
	Hangs     []heldHang            `json:"hangs"`
	Nodes     []nodeRecord          `json:"nodes,omitempty"` // the graph nodes whose settings the scenario took (graphnode_test.go)
	Commands  []heldCommand         `json:"commands"`
	Ticks     []heldTick            `json:"ticks"`
}

// heldCase is one scenario: the world, the commands, the mods, and the pull from frame pullFrom (its destination the place then
// plus offset, its configuration cfg with the way and top speed of driver BodyScript.Held).
type heldCase struct {
	name     string
	world    string
	cmds     func() []goldenCommand
	mods     []heldMod
	pullFrom int
	offset   [3]float64
	speed    float64
	duration float64
	cfg      PullConfig
	leapAt   int // Winston's leap (graph 0x10A) is used on this command frame, aimed pitch degrees up (leapCase)
	pitch    float64
	nodes    []nodeRecord
}

// modsOfNode are a MovementMod node's operations as the scenario's mods from frame start (to end when end > 0), keyed by the
// node (instance 3, the node's position, the operation's slot), as TrackMods hangs them.
func modsOfNode(ops []nodeOp, prios []float64, pos, start, end int) []heldMod {
	var out []heldMod
	for i, o := range ops {
		out = append(out, heldMod{Index: o.Index, Op: o.Op, Value: o.Value, Start: start, End: end, HasEnd: end > 0, Priority: prios[i],
			Key: [3]int{3, pos, i}})
	}
	return out
}

func walkThenRight(walk, right, last int) func() []goldenCommand {
	return func() []goldenCommand {
		var list []goldenCommand
		for f := 1; f <= last; f++ {
			c := goldenCommand{Frame: f, Yaw: 16384}
			if f <= walk {
				c.Forward = 127
			}
			if f > walk && f <= right {
				c.Right = 127
			}
			list = append(list, c)
		}
		return list
	}
}

func heldCases(t *testing.T) []heldCase {
	dash := PullConfig{Accel: 100, Lateral: 0.3, Progress: 1, Stuck: 0.3, CapFlat: 10000, CapUp: 10000, CapTotal: 0}
	charge := PullConfig{Accel: 100, Slow: 2, Lateral: 0.1, Progress: 0.5, Stuck: 0.25, CapFlat: 10, CapUp: 10, CapTotal: 10,
		ExitOnDrop: true, StopPast: true}
	past := PullConfig{Accel: 30, Slow: 1, Lateral: 0, Progress: 0.2, Stuck: 0.5, CapFlat: 4, CapUp: 2, CapTotal: 5,
		ExitOnDrop: true, StopPast: true}
	// The MoveTo settings of the graph data as nodes/heldflight.go configureFlight reads them (gdump 1DB / 5A, StateMoveTo):
	// a field left out takes nodes.moveto.*_default of client_constants_174.json (cap 10000, progress 0, stuck 0), m_decelDistance
	// and m_fixedDuration 0; STUConfigVarGetEntityScale (entity scale) is 1. StopPast is the graph nodes.moveto.stop_past_graph (0x5A).
	// - Genji's Swift Strike, 0x1DB n4: speed 50*scale, accel 100, lateral 0.3, progress 0.5*scale, stuck 0.1, cap total 0,
	// exit on drop (m_enforceEndSpeedOnAbort 1); destination var 8041 = owner + aim * var 1648 (15, n64) capsule-cast (m_robustDstResolve 1):
	// the aim is level along the facing (test input), the flat world leaves the cast's end in place;
	// - Widowmaker's Grappling Hook, 0x5A n2: speed 20, accel 100, lateral 0.3, progress 1, stuck 0.3, caps left out,
	// StopPast; destination the hook's point (var 1220/431, test input: 12 m ahead, 4 m up).
	// pr13: both are read from the graph data by graphnode_test.go (moveToNode), no longer typed in; the client's test reads the
	// same nodes and compares (mover_held tests).
	genji, genjiSpeed, _, genjiNode := moveToNode(t, 0x1DB, 4)
	grapple, grappleSpeed, _, grappleNode := moveToNode(t, 0x5A, 2)
	// Reinhardt's Charge (graph 0x7D): no MoveTo; the run is MovementMod n88 (state 36: forward intent 17 set 1, backward 18 and
	// strafe 19 set 0, speed (0) add 2, ground accel (1) x0.7, ground decel (4) x0.4, jump 20, crouch 21 and collision 22 set 0),
	// after n19 (state 5, the wind-up: intents 0, accel x0, decel x4). The order of the states and their lengths are test inputs
	// (HYPOTHESIS: n19 then n88, from the graph's state numbers); the turn limits n20/n21 (STUStatescriptStateSteer) act on the view, not the
	// mover. The pin marker n7 (STUStatescriptStateSuppressMovementPrediction, server_position) has the owner's client hold the body for the server's states
	// during the charge, so the client predicts none of it today; the golden proves the port for when it does.
	windOps, windPrios, windNode := movementModNode(t, 0x7D, 19)
	runOps, runPrios, runNode := movementModNode(t, 0x7D, 88)
	charge7D := append(modsOfNode(windOps, windPrios, 19, 6, 20), modsOfNode(runOps, runPrios, 88, 20, 0)...)
	return []heldCase{
		{name: "genji_swift_strike", world: "flat", cmds: walkThenRight(10, 10, 60), pullFrom: 11, offset: [3]float64{15, 0, 0}, speed: genjiSpeed, cfg: genji, nodes: []nodeRecord{genjiNode}},
		{name: "genji_swift_strike_ramp", world: "ramp", cmds: walkThenRight(0, 0, 60), pullFrom: 3, offset: [3]float64{15, 0, 0}, speed: genjiSpeed, cfg: genji, nodes: []nodeRecord{genjiNode}},
		{name: "widow_grapple", world: "flat", cmds: walkThenRight(5, 5, 80), pullFrom: 6, offset: [3]float64{12, 4, 0}, speed: grappleSpeed, cfg: grapple, nodes: []nodeRecord{grappleNode}},
		{name: "widow_grapple_wall", world: "wall", cmds: walkThenRight(0, 0, 80), pullFrom: 2, offset: [3]float64{20, 1, 0}, speed: grappleSpeed, cfg: grapple, nodes: []nodeRecord{grappleNode}},
		{name: "reinhardt_charge", world: "flat", cmds: walkThenRight(5, 5, 90), mods: charge7D, nodes: []nodeRecord{windNode, runNode}},
		{name: "reinhardt_charge_wall", world: "wall", cmds: walkThenRight(0, 0, 90), mods: charge7D, nodes: []nodeRecord{windNode, runNode}},
		{name: "dash", world: "flat", cmds: walkThenRight(10, 40, 70), pullFrom: 11, offset: [3]float64{6, 0.5, 1}, duration: 0.2, cfg: dash},
		{name: "dash_ramp", world: "ramp", cmds: walkThenRight(10, 30, 80), pullFrom: 12, offset: [3]float64{8, 0, 0}, speed: 10, cfg: dash},
		{name: "charge_wall", world: "wall", cmds: walkThenRight(4, 4, 90), pullFrom: 5, offset: [3]float64{20, 0, 0}, speed: 16, cfg: charge},
		{name: "pull_past", world: "flat", cmds: walkThenRight(0, 0, 60), pullFrom: 3, offset: [3]float64{3, 1, 0}, speed: 12, cfg: past},
		{name: "pull_off_ledge", world: "ledge", cmds: walkThenRight(0, 0, 80), pullFrom: 2, offset: [3]float64{4, 2, 0}, speed: 8, cfg: past},
		{name: "modded_walk", world: "step", cmds: goldenCommands, mods: []heldMod{
			{Index: modSpeed, Op: OpMultiply, Value: 1.5, Start: 1, End: 50, HasEnd: true, Key: [3]int{1, 1, 1}},
			{Index: modGravity, Op: OpMultiply, Value: 1.5, Start: 15, Key: [3]int{1, 2, 1}},
			{Index: landLimitMod, Op: OpSet, Value: -99999, Start: 15, End: 40, HasEnd: true, Priority: 1, Key: [3]int{1, 3, 1}},
			{Index: modAccelAir, Op: OpMultiply, Value: 0.25, Start: 18, End: 40, HasEnd: true, Key: [3]int{1, 4, 1}},
			{Index: timeScaleMod, Op: OpMultiply, Value: 0.5, Start: 55, End: 70, HasEnd: true, Key: [3]int{1, 5, 1}},
			{Index: forwardIntent, Op: OpMultiply, Value: 0.5, Start: 30, End: 45, HasEnd: true, Key: [3]int{1, 6, 1}},
			{Index: modJumpSpeed, Op: OpAdd, Value: 2, Start: 70, Key: [3]int{1, 7, 1}},
		}},
		{name: "winston_leap", world: "flat", cmds: walkThenRight(90, 90, 90), leapAt: 12, pitch: 20},
		{name: "winston_leap_steep", world: "step", cmds: walkThenRight(90, 90, 100), leapAt: 6, pitch: 55},
		{name: "modded_no_jump_crouch", world: "flat", cmds: goldenCommands, mods: []heldMod{
			{Index: JumpIntent, Op: OpSet, Value: 0, Start: 1, End: 30, HasEnd: true, Key: [3]int{2, 1, 1}},
			{Index: CrouchIntent, Op: OpSet, Value: 1, Start: 35, End: 60, HasEnd: true, Key: [3]int{2, 2, 1}},
			{Index: modSpeed, Op: OpSet, Value: 0, Start: 62, End: 66, HasEnd: true, Key: [3]int{2, 3, 1}},
			{Index: modDecelGround, Op: OpMultiply, Value: 3, Start: 61, Key: [3]int{2, 4, 1}},
			{Index: modTerminal, Op: OpSet, Value: 5, Start: 75, Key: [3]int{2, 5, 1}},
		}},
	}
}

func TestDumpMoverHeldGolden(t *testing.T) {
	dir := os.Getenv("OW_MOVER_GOLDEN")
	if dir == "" {
		t.Skip("OW_MOVER_GOLDEN not set")
	}
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	data := DefaultData()
	worlds := goldenWorlds()
	var scenarios []heldScenario
	for _, hc := range heldCases(t) {
		tris := worlds[hc.world]
		w := collision.NewWorld(tris, nil, nil, hc.name, nil)
		m := ms.New([3]float64{}, 16384, w, data, collision.Team0)
		sc := heldScenario{Name: hc.name, Triangles: tris, Yaw: 16384, Mods: hc.mods, Nodes: hc.nodes}
		if hc.leapAt > 0 {
			sc.Nodes = leapNodes(t)
		}
		for _, hm := range hc.mods {
			mod := &Mod{Index: hm.Index, Op: hm.Op, Value: hm.Value, Start: hm.Start, End: hm.End, HasEnd: hm.HasEnd,
				Priority: hm.Priority, Key: ModKey(hm.Key)}
			m.mods[mod.Key] = mod
		}
		leap := newLeapCase(hc.leapAt, hc.pitch)
		key := [3]int{7, 7, 7}
		var cfg *PullConfig
		ended := false
		prev := uint32(0)
		for _, gc := range hc.cmds() {
			if hc.leapAt > 0 {
				leap.before(m, &sc, gc.Frame)
			}
			if hc.pullFrom > 0 && gc.Frame == hc.pullFrom {
				c := hc.cfg
				c.Destination = add32(m.Position, hc.offset)
				var way float64
				c.Direction, way = PullDirection(m.Position, c.Destination)
				c.Top = PullTop(hc.speed, hc.duration, way)
				cfg, sc.Pull = &c, &c
			}
			on := cfg != nil && !ended
			if on {
				m.SetPull(cfg, key)
			} else {
				m.SetPull(nil, key)
			}
			c := commands.Command{Frame: uint32(gc.Frame), Follows: prev, Forward: gc.Forward, Right: gc.Right, Yaw: gc.Yaw,
				Buttons: gc.Buttons, Subframe: commands.NoSubframe}
			prev = c.Frame
			m.Step(c, world.TickSeconds, gc.Frame)
			if hc.leapAt > 0 {
				leap.after(m, gc.Frame)
			}
			status := m.PullStatus(key)
			if status == PullStopped || status == PullArrived {
				ended = true
			}
			sc.Commands = append(sc.Commands, heldCommand{goldenCommand: gc, Pull: on})
			sc.Ticks = append(sc.Ticks, heldTick{goldenTick: goldenTick{Frame: gc.Frame, Pos: m.Position, Vel: m.Velocity, Flags: m.flags,
				Spring: m.spring, SpringSpeed: m.springSpeed}, Landed: m.landed, PullStatus: status, AirTicks: m.AirTicks})
		}
		if hc.leapAt > 0 {
			sc.Mods = leap.mods()
		}
		scenarios = append(scenarios, sc)
	}
	r := ms.rules
	out := map[string]any{"dt": world.TickSeconds, "data": data, "category": collision.Team0, "scenarios": scenarios,
		"held_rules": map[string]float64{"time_scale": r.timeScale, "lift_speed": r.liftSpeed}}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mover_held_golden.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
