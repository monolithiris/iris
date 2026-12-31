// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/jamcodec"
	"openwatch/internal/testutil"
)

// Input replay: REPLAY_INPUTS=<match>-inputs.jsonl
// REPLAY_OUT=<csv> feeds a playtest's recorded command frames (inputrec.go) through this build's match, headless, on the
// recording's map and mode with its collision, and writes the body after every fed frame:
// frame,x,y,z,parent,air,resync. The first hero line picks the hero (the commands before it are the hero select's and are
// skipped; the setup then runs its own countdown, as live); later hero lines with a different hero pick again. Each
// recorded pose line farther than REPLAY_RESYNC metres (default 0.5) from the replay's body puts the body at the recorded
// place and yaw (resync=1 on that frame), so one divergence does not cascade into every later frame. REPLAY_SEED (the
// VoiceSeed: which spawn room the round starts in) and REPLAY_TEAM (0) pick the live run's room; the log names the first
// recorded pose beside the replay's spawn. REPLAY_FROM/REPLAY_TO (recorded frames) cut the window written.
func TestReplayInputsProbe(t *testing.T) {
	path := os.Getenv("REPLAY_INPUTS")
	if path == "" {
		t.Skip("REPLAY_INPUTS unset")
	}
	lines := readReplayLines(t, path)
	if len(lines) == 0 || lines[0]["t"] != "match" {
		t.Fatalf("%s: no match line", path)
	}
	mapGUID, modeGUID := replayHex(lines[0]["map_guid"]), replayHex(lines[0]["mode"])
	game, ok := testDeps(t).Maps.Find(mapGUID, modeGUID, "", false, []int{1, 1})
	if !ok {
		t.Fatalf("map %X mode %X not in the map list", mapGUID, modeGUID)
	}
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		gamedatatest.Graphs(t), quiet{})
	if err != nil {
		t.Fatal(err)
	}
	game.Placeables = enteredOf(t, game.MapGUID, game.ModeGUID)
	seed, team := replayEnvInt("REPLAY_SEED", 0), replayEnvInt("REPLAY_TEAM", 0)
	resync := 0.5
	if v, err := strconv.ParseFloat(os.Getenv("REPLAY_RESYNC"), 64); err == nil {
		resync = v
	}
	from, to := uint32(replayEnvInt("REPLAY_FROM", 0)), uint32(replayEnvInt("REPLAY_TO", math.MaxInt32))
	a := newBenchWith(t, game, serverOnly(func(d *Deps) {
		d.Collision = library
		if seed != 0 {
			d.Settings.VoiceSeed = uint64(seed)
		}
	}))
	var player string
	for _, l := range lines {
		if l["t"] == "c" {
			player, _ = l["p"].(string)
			break
		}
	}
	p := a.join(1, player, team)
	replayPlayer = p
	defer func() { replayPlayer = nil }()
	other := a.join(2, "other", 1-team)
	a.spawn(p)
	a.spawn(other)
	library.Wait()

	out, err := os.Create(os.Getenv("REPLAY_OUT"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w := bufio.NewWriter(out)
	defer w.Flush()
	fmt.Fprintln(w, "frame,x,y,z,parent,lx,ly,lz,air,resync,live")

	exact := false // the recording has the datagrams as received (recordDatagram): hand them over at their ticks
	for _, l := range lines {
		if l["t"] == "dg" {
			exact = true
			break
		}
	}
	hero, picked, fed, resyncs, msgs := "", false, 0, 0, 0
	var drifts []float64 // pose lines whose window started in agreement (the pose before was not resynced)
	lastF, curF, lastDG := uint32(0), uint32(0), uint32(0)
	pending, prevResync := false, true
	pick := func(l map[string]any) {
		name, _ := l["hero"].(string)
		if name == hero {
			return
		}
		hero = name
		if !picked && !exact {
			for i := 0; i < 62*120 && modeStage(a) < stageSetup; i++ {
				a.skipIdle(p, 0, 1)
				a.step()
			}
		}
		a.pick(p, replayHex(l["guid"]))
		a.pick(other, replayHex(l["guid"]))
		if !exact {
			a.run(0.1)
		}
		if !picked && p.mover != nil {
			t.Logf("picked %s at stage %d tick %d, spawned at %.2f", name, modeStage(a), a.tick, p.mover.Position)
		}
		picked = true
	}
	until := func(k int) { // exact mode: run the match's ticks up to the recorded tick k
		for a.tick < k {
			a.step()
		}
	}
	write := func(f uint32) {
		// the body the controls drive (D.Va's mech while she rides, s126b): the client's own movement rows are of it, not
		// of the pilot parked in it (driving.go)
		mv, _ := p.steered()
		if mv == nil || f < from || f > to {
			return
		}
		pos, loc := mv.Position, mv.Local()
		air, rs := 0, 0
		if mv.Airborne() {
			air = 1
		}
		if pending {
			rs, pending = 1, false
		}
		fmt.Fprintf(w, "%d,%.5f,%.5f,%.5f,%X,%.5f,%.5f,%.5f,%d,%d,\n", f, pos[0], pos[1], pos[2], mv.Parent(), loc[0], loc[1], loc[2], air, rs)
		if scan := os.Getenv("REPLAY_SCAN"); scan != "" { // FRAME:X0:X1:Z:Y (s43): ground columns along x at that frame
			var sf uint32
			var x0, x1, sz, sy float64
			fmt.Sscanf(scan, "%d:%g:%g:%g:%g", &sf, &x0, &x1, &sz, &sy)
			if f == sf {
				for x := x0; x >= x1; x -= 0.25 {
					if g, ok := p.mover.World().Ground(x, sz, sy+3, sy-4, collision.Mover); ok {
						fmt.Fprintf(w, "#scan,%d,%.2f,%.3f,%X,%d,%.3f,%.3f,%.3f\n", f, x, g.Y, g.Owner, g.Part, g.Normal[0], g.Normal[1], g.Normal[2])
					}
				}
			}
		}
		if node := os.Getenv("REPLAY_NODE"); node != "" { // ENTITY:NODE hex: that carrier frame per frame (s39)
			var e, n uint32
			fmt.Sscanf(node, "%x:%x", &e, &n)
			if at, q, ok := a.m.carrierPose(e, n, false); ok {
				fmt.Fprintf(w, "#node,%d,%.4f,%.4f,%.4f,%.5f,%.5f,%.5f,%.5f\n", f, at[0], at[1], at[2], q[0], q[1], q[2], q[3])
			}
		}
		if node := os.Getenv("REPLAY_POSED"); node != "" { // ENTITY:NODE hex: that node's posed frame and clip time per frame (s56)
			var e, n uint32
			fmt.Sscanf(node, "%x:%x", &e, &n)
			for i := range a.m.solids {
				s := &a.m.solids[i]
				if s.object.Entity() != e || s.slide == nil {
					continue
				}
				if at, q, ok := nodeFramePose(s.at, s.rotation, s.object.Scale, s.posed[n], s.posed[n] != (props.Frame{})); ok {
					fmt.Fprintf(w, "#posed,%d,%d,%.4f,%.4f,%.4f,%.4f,%.5f,%.5f,%.5f,%.5f\n", f, a.tick, s.slide.elapsed, at[0], at[1], at[2], q[0], q[1], q[2], q[3])
				}
			}
		}
		if _, ss := p.steered(); os.Getenv("REPLAY_EVARS") != "" && ss != nil { // hex,hex..: those entity vars per frame (s113) of the body the controls drive (D.Va's mech, s128)
			ev := os.Getenv("REPLAY_EVARS")
			var vals []string
			for _, v := range strings.Split(ev, ",") {
				var id int
				fmt.Sscanf(v, "%x", &id)
				if x := ss.Comp.EntityVar(id, false); x != nil {
					vals = append(vals, fmt.Sprintf("%X=%v", id, x.Value()))
				}
			}
			fmt.Fprintf(w, "#evar,%d,%s\n", f, strings.Join(vals, " "))
		}
	}
	// the live stage changes (recorded "stage" lines, else REPLAY_STAGES="3@29982,..." = stage@command frame): the replay's
	// phase timer is set so that each comes at its live frame (doors open, the round starts with the live run's inputs)
	type stageAt struct{ stage, frame int }
	var stages []stageAt
	for _, l := range lines {
		if l["t"] == "stage" && l["p"] == player {
			stages = append(stages, stageAt{int(replayNum(l["stage"])), int(replayNum(l["f"]))})
		}
	}
	for _, tok := range strings.Split(os.Getenv("REPLAY_STAGES"), ",") {
		var st, fr int
		if _, err := fmt.Sscanf(tok, "%d@%d", &st, &fr); err == nil {
			stages = append(stages, stageAt{st, fr})
		}
	}
	lastStage := -2
	hold := func(f int) { // before command frame f: steer the phase timer toward the next live stage change
		if st := modeStage(a); st != lastStage {
			t.Logf("replay stage %d at frame %d (tick %d)", st, f, a.tick)
			lastStage = st
		}
		r := a.m.modePlay.mode
		if r == nil {
			return
		}
		for _, sa := range stages {
			if sa.frame < f || modeStage(a) >= sa.stage {
				continue
			}
			left, ok := r.Seconds()
			if !ok {
				return
			}
			want := math.Max(float64(sa.frame-f)*0.016, 0.016)
			if math.Abs(left-want) > 0.024 {
				if _, err := a.m.SetRemainingTime(p, want); err != nil {
					t.Logf("frame %d: phase time %.3f: %v", f, want, err)
				}
			}
			return
		}
	}
	// REPLAY_GRAPH=GRAPH hex[:var,var..][;GRAPH[:vars]..] (s42, s132, s142, s144; "E" for GRAPH: the entity's own vars):
	// #graph,frame,now ms,active states (node@start ms),vars (b<n>: n bindings),GRAPH at every command frame the body ran;
	// #owner,cmfd,tick,GRAPH:inst,items at every owner frame built for the player's client (its body, the pet it drives,
	// REPLAY_OWNER on): the snapshot the frame leaves the client with, items "v<var hex>=<value>[b<n>][*]" (the listed vars,
	// every var when none is listed) and "n<RID>=1[*]" per active state (its node's RID, the DLL rows' iNn<slot>), * = the frame carried that key. Values are
	// in the DLL desync rows' form (ownerValue), so desyncreplay.py scores ss rows by them.
	type graphSpec struct {
		graph int // -1: the entity's vars
		vars  []int
	}
	var specs []graphSpec
	for _, g := range strings.Split(os.Getenv("REPLAY_GRAPH"), ";") {
		if g = strings.TrimSpace(g); g == "" {
			continue
		}
		sp := graphSpec{graph: -1}
		head, list, _ := strings.Cut(g, ":")
		if head != "E" {
			fmt.Sscanf(head, "%x", &sp.graph)
		}
		for _, v := range strings.Split(list, ",") {
			if n, err := strconv.Atoi(v); err == nil {
				sp.vars = append(sp.vars, n)
			}
		}
		specs = append(specs, sp)
	}
	if len(specs) > 0 {
		bodyCommandRan = func(q *Player, script *driver.BodyScript, c commands.Command) {
			if q != p || c.Frame < from || c.Frame > to {
				return
			}
			for _, sp := range specs {
				for _, inst := range script.Comp.Instances() {
					if inst.Graph.Index != sp.graph {
						continue
					}
					var on, vals []string
					for _, st := range inst.States() {
						if st.Active {
							on = append(on, fmt.Sprintf("n%d@%d", st.Node.Pos, st.Start))
						}
					}
					for _, v := range inst.Vars() {
						if slices.Contains(sp.vars, v.ID) {
							one := fmt.Sprintf("#%d=%v", v.ID, v.Value())
							if len(v.Links) > 0 { // its bindings, as the DLL rows' b<n> (s142)
								one += fmt.Sprintf("b%d", len(v.Links))
							}
							vals = append(vals, one)
						}
					}
					fmt.Fprintf(w, "#graph,%d,%d,%s,%s,%X\n", c.Frame, script.Comp.Now, strings.Join(on, " "), strings.Join(vals, " "), sp.graph)
				}
			}
		}
		defer func() { bodyCommandRan = nil }()
		reported := map[*driver.BodyScript]int{}
		ownerFramesBuilt = func(q *Player, script *driver.BodyScript) {
			n := script.ReportCount()
			if q != p || n == reported[script] {
				return
			}
			reported[script] = n
			nodesOf := map[int]*graph.Graph{}
			for _, inst := range script.Comp.Instances() {
				nodesOf[inst.ID] = inst.Graph
			}
			reps := script.Reports()
			snap := script.Stream.LastSent()
			if len(reps) == 0 || snap == nil {
				return
			}
			rep := reps[len(reps)-1]
			if uint32(rep.CMFD) < from || uint32(rep.CMFD) > to {
				return
			}
			for _, sp := range specs {
				owners := map[int]bool{}
				if sp.graph < 0 {
					owners[0] = true
				}
				for id, info := range snap.Instances {
					if info.Graph == sp.graph {
						owners[id] = true
					}
				}
				for _, id := range slices.Sorted(maps.Keys(owners)) {
					var items []string
					for _, e := range snap.Vars.Flat() {
						if e.Key[0] != id || len(sp.vars) > 0 && !slices.Contains(sp.vars, e.Key[1]) {
							continue
						}
						one := fmt.Sprintf("v%X=%s", e.Key[1], ownerValue(e.Value.Value))
						if len(e.Value.Bindings) > 0 {
							one += fmt.Sprintf("b%d", len(e.Value.Bindings))
						}
						if rep.Keys[driver.Key{Kind: driver.KindVar, A: id, B: e.Key[1]}] {
							one += "*"
						}
						items = append(items, one)
					}
					for _, e := range snap.States.Flat() {
						if e.Key[0] != id || id == 0 || !e.Value.Active {
							continue
						}
						pos := -1 // the state node's RID: the DLL rows' iNn<slot> (D0A n68 = slot 64; their k..s<state> is the state index)
						if g := nodesOf[id]; g != nil && e.Key[1] < len(g.States) && g.States[e.Key[1]] != nil {
							pos = g.States[e.Key[1]].RID
						}
						one := fmt.Sprintf("n%d=1", pos)
						if rep.Keys[driver.Key{Kind: driver.KindState, A: id, B: e.Key[1]}] {
							one += "*"
						}
						items = append(items, one)
					}
					g := "E"
					if id != 0 {
						g = fmt.Sprintf("%X", sp.graph)
					}
					fmt.Fprintf(w, "#owner,%d,%d,%s:%d,%s\n", rep.CMFD, a.tick, g, id, strings.Join(items, " "))
				}
			}
		}
		defer func() { ownerFramesBuilt = nil }()
	}
	// REPLAY_OWNER (default on; "off": none, as before s144): the client acknowledges what it was sent, so the owner frames are
	// built as live (BodyScript.Frames needs the body's create and full frame acknowledged; without acks none was ever built
	// and the rollback's rules never ran, s134). The recording has no acks: each recorded datagram, when it arrives,
	// acknowledges every record queued REPLAY_TRIP ticks (default 1, the live LAN round trip of about 16 ms in the server
	// log's "round trips" lines) or more before (the transport's acks ride on the client's datagrams and are taken before
	// its commands run, Stream.takeApplied).
	owner, trip := os.Getenv("REPLAY_OWNER") != "off", replayEnvInt("REPLAY_TRIP", 1)
	box, acked, pendingAt := a.boxes[p], 0, 0
	ackTo := func(k int) {
		for ; owner && acked < len(box.entities) && box.ticks[acked] <= k-trip; acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
		}
	}
	t.Logf("owner frames %v (acks %d ticks after the record)", owner, trip)
	if exact {
		for _, l := range lines {
			if l["t"] == "dg" && l["p"] == player {
				a.tick = int(replayNum(l["k"])) - 80 // the first datagram's tick, less the join and spawn below
				break
			}
		}
		t.Logf("exact replay (dg lines) from tick %d", a.tick)
	}
	stop := uint32(replayEnvInt("REPLAY_STOP", 0)) // s148: end the replay after this command frame (a window's run)
replay:
	for _, l := range lines {
		if l["p"] != nil && l["p"] != player {
			continue
		}
		if stop > 0 && lastDG > stop {
			break replay
		}
		switch l["t"] {
		case "hero":
			if exact {
				until(int(replayNum(l["k"])))
			}
			pick(l)
		case "dg":
			until(int(replayNum(l["k"])))
			raw, _ := l["cs"].([]any)
			cs := make([]commands.Command, 0, len(raw))
			for _, r := range raw {
				v, _ := r.([]any)
				if len(v) < 13 {
					continue
				}
				n := func(i int) int { return int(replayNum(v[i])) }
				cs = append(cs, commands.Command{Frame: uint32(n(0)), Buttons: n(1), Forward: n(2), Right: n(3), Yaw: n(4), Pitch: n(5),
					Action: n(6), Extra: n(7), Subframe: n(8), ClickYaw: n(9), ClickPitch: n(10), HasClick: n(11) == 1, Follows: uint32(n(12))})
			}
			if len(cs) > 0 {
				hold(int(cs[0].Frame))
				ackTo(a.tick)
				if p.pending == nil {
					pendingAt = 0
				} else if pendingAt == 0 {
					pendingAt = a.tick
				}
				if pet := p.pending; pet != nil && (!owner || a.tick-pendingAt > 12) {
					// a control state named a pet (D.Va's mech): settlePossessions waits until the player's client has the
					// pet (petThere). Without acks (REPLAY_OWNER=off) the replay has no client to see its create, so the
					// pilot stayed parked at the pick place for the whole match (live 00061a4c: 128 m off, s126b); with acks
					// it settles itself unless the pet's frame is still unacknowledged 12 ticks on. Live, the client had it
					// 84 ms after the pick ("takes the controls of pet A0040001"): hand the controls over, without the
					// client's messages (p.out nil for the call: no ownPet/tellSlots), then make its frames the owner's.
					out := p.out
					p.out = nil
					a.m.settlePossessions()
					p.out = out
					if owner && p.driving == pet {
						a.m.ownPet(p, pet)
					}
				}
				if g, ok := l["g"]; ok { // the grid's tick the pace judged against, a stall's (GridTick)
					a.m.GridTick(int(replayNum(g)))
				}
				if h, ok := l["h"]; ok { // the newest frame its client had acknowledged (FrameArrived)
					p.ackedFrame = int(replayNum(h))
				}
				p.TakeCommands(cs)
				if a.recorded == nil { // from its first datagram on the body runs only what the client sent, late ones when they came
					a.recorded = map[*Player]bool{}
				}
				a.recorded[p] = true
				lastDG = cs[len(cs)-1].Frame
				fed += len(cs)
				for _, c := range cs {
					if c.Frame == lastDG {
						write(c.Frame)
					}
				}
			}
		case "msg":
			if exact {
				until(int(replayNum(l["k"])))
			}
			if feedRecordedMessage(t, a.m, p, l, false) {
				msgs++
			}
		case "pos":
			if !picked || p.mover == nil {
				continue
			}
			f := uint32(replayNum(l["f"]))
			if exact && f != lastDG || !exact && f != curF {
				continue // a pose inside a datagram: the body has run the datagram's later commands already
			}
			at := [3]float64{replayNum(l["x"]), replayNum(l["y"]), replayNum(l["z"])}
			pos := p.mover.Position
			d := math.Sqrt((pos[0]-at[0])*(pos[0]-at[0]) + (pos[1]-at[1])*(pos[1]-at[1]) + (pos[2]-at[2])*(pos[2]-at[2]))
			if !prevResync {
				drifts = append(drifts, d)
			}
			fmt.Fprintf(w, "#pose,%d,%.4f\n", f, d)
			prevResync = d > resync
			if prevResync {
				if mv, _ := p.steered(); mv != p.mover {
					// a pose line is the player's own body's (recordPose: the pilot riding the mech): move what the
					// controls drive by the same step, the pilot rides along with it
					mv.Resync([3]float64{mv.Position[0] + at[0] - pos[0], mv.Position[1] + at[1] - pos[1], mv.Position[2] + at[2] - pos[2]})
				}
				p.mover.Resync(at) // s148: keeps the speed and the fall (Relocate's rest and new fall are no part of the live run)
				p.mover.Yaw = int(replayNum(l["yaw"]))
				resyncs++
				pending = true
			}
		case "c":
			if exact || !picked {
				continue
			}
			f := uint32(replayNum(l["f"]))
			if lastF != 0 && f > lastF+1 && f-lastF < 30 { // frames the client never ran: the server's ticks go on without them
				for i := lastF + 1; i < f; i++ {
					a.step()
				}
			}
			lastF, curF = f, f
			hold(int(f))
			ackTo(a.tick + 1)
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Forward: int(replayNum(l["fw"])), Right: int(replayNum(l["r"])),
				Yaw: int(replayNum(l["y"])), Pitch: int(replayNum(l["pi"])), Buttons: int(replayNum(l["b"])), Action: int(replayNum(l["a"])),
				Subframe: commands.NoSubframe}})
			a.step()
			fed++
			write(f)
		}
	}
	sort.Float64s(drifts)
	within := func(m float64) int { return sort.SearchFloat64s(drifts, m) }
	med, p90 := 0.0, 0.0
	if len(drifts) > 0 {
		med, p90 = drifts[len(drifts)/2], drifts[len(drifts)*9/10]
	}
	t.Logf("replayed %d command frames and %d messages of %s (exact %v); %d resyncs over %.2f m", fed, msgs, player, exact, resyncs, resync)
	t.Logf("drift at %d pose lines after an agreeing pose (60 frames): <1cm %d, <5cm %d, <50cm %d; median %.3f m, p90 %.3f m",
		len(drifts), within(0.01), within(0.05), within(0.5), med, p90)
}

// ownerValue is a statescript value in the DLL desync rows' form (dll/desync.cpp: the client's 16-byte value as
// "<qword 0 hex>.<type hex><dword 2 hex, 8 digits>"): null 0.FF00000000, an int 2.200000000, a float its float32 bits with
// type 3, a vector y<<32|x then type 6 and z. Other forms are "?" and Go's text without spaces or commas.
func ownerValue(v expr.Value) string {
	f32 := func(x float64) uint64 { return uint64(math.Float32bits(float32(x))) }
	q0, kind, d2 := uint64(0), 0, uint64(0)
	switch x := v.(type) {
	case nil:
		kind = 0xFF
	case bool:
		kind = 1
		if x {
			q0 = 1
		}
	case int:
		q0, kind = uint64(uint32(int32(x))), 2
	case float64:
		q0, kind = f32(x), 3
	case expr.Asset:
		q0, kind = x.GUID, 4
	case expr.Vec3:
		q0, kind, d2 = f32(x.Y)<<32|f32(x.X), 6, f32(x.Z)
	case expr.Entity:
		q0, kind = uint64(x.ID), 0xA
	default:
		return "?" + strings.NewReplacer(" ", "_", ",", "_").Replace(fmt.Sprint(v))
	}
	return fmt.Sprintf("%X.%X%08X", q0, kind, d2)
}

// feedRecordedMessage hands a recorded "msg" line (recordMessage) to the method that took it live; with picks false the hero
// select's own messages are left out (the "hero" lines pick the hero). It reports whether the message was fed.
func feedRecordedMessage(t *testing.T, m *Match, p *Player, l map[string]any, picks bool) bool {
	text, _ := l["v"].(string)
	value, err := decodeRecorded(text)
	if err != nil || value == nil {
		t.Logf("a msg line that does not decode: %v", err)
		return false
	}
	// the live sender's entity and body are the replay's player's own
	own := map[uint32]uint32{uint32(replayNum(l["e"])): p.entity}
	if b, ok := l["body"]; ok && p.hasBody {
		own[uint32(replayNum(b))] = p.body
	}
	for _, key := range []string{"+0x78", "+0x84"} {
		if ref := jamcodec.MessageAt(value, key); ref != nil {
			if id, ok := own[uint32(jamcodec.UintAt(ref, "+0x0"))]; ok {
				ref["+0x0"] = uint64(id)
			}
		}
	}
	switch l["kind"] {
	case recordedGame:
		switch jamcodec.UintAt(value, "+0xA8") {
		case guidname.MessagePickHero, guidname.MessageOpenOrClose, guidname.MessageHoverHero, guidname.MessageHoverFlag, guidname.MessageAskClose:
			if !picks {
				return false
			}
		}
		m.GameMessage(p, value, m.now)
	case recordedWheel:
		m.WheelChoice(p, value)
	case recordedSetting:
		m.ChangeSetting(p, value)
	case recordedOptions:
		m.HeroOptions(p, value)
	case recordedCamera:
		m.SaveCamera(p, value)
	case recordedSpectate:
		m.SpectateOptions(p, value)
	default:
		return false
	}
	return true
}

func readReplayLines(t *testing.T, path string) []map[string]any {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var in io.Reader = f
	if strings.HasSuffix(path, ".gz") { // packed by the server (app.packRecordings)
		if in, err = gzip.NewReader(f); err != nil {
			t.Fatal(err)
		}
	}
	var out []map[string]any
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var l map[string]any
		if json.Unmarshal(sc.Bytes(), &l) == nil {
			if l["t"] == "match" { // its seed and a room's AI heroes are 64-bit: a float64 drops their low bits
				d := json.NewDecoder(bytes.NewReader(sc.Bytes()))
				d.UseNumber()
				_ = d.Decode(&l)
			}
			out = append(out, l)
		}
	}
	return out
}

func replayHex(v any) uint64 {
	s, _ := v.(string)
	if len(s) > 2 && s[:2] == "0x" {
		s = s[2:]
	}
	n, _ := strconv.ParseUint(s, 16, 64)
	return n
}

func replayNum(v any) float64 {
	if n, ok := v.(json.Number); ok {
		f, _ := n.Float64()
		return f
	}
	n, _ := v.(float64)
	return n
}

func replayEnvInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return def
}
