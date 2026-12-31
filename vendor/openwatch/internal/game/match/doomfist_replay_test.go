// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/testutil"
)

// replayUntil is the session frame the replay stops at (see TestDoomfistMovesAsGlorpMovedHim).
const replayUntil = 2260

// sessionRow is a row of a glorp-1.74 movement log: a command the client sent (cmd), or the old server's state of the
// body after a command frame (snap).
type sessionRow struct {
	K        string     `json:"k"`
	F        int        `json:"f"`
	Frame    int        `json:"frame"`
	Hero     string     `json:"hero"`
	Fwd      int        `json:"fwd"`
	Right    int        `json:"right"`
	Yaw      int        `json:"yaw"`
	Pitch    int        `json:"pitch"`
	Btn      int        `json:"btn"`
	Act      int        `json:"act"`
	Position [3]float64 `json:"position"`
}

// Doomfist's moves follow the server glorp-1.74 played them on: the commands of a recorded Practice Range session
// (testdata/doomfist_glorp_session.jsonl, cut after the command of frame replayUntil to stay under the gate's size
// limit) give the same body positions frame by frame as the old server's snaps, within 1.25 m:
// the slam's dive is OpenWatch's MoveTo, not the old homing (up to 0.56 m), and a slam leap from standing stays on the
// ground here (up to 1.19 m); his client does its own slam, uncorrected. The map is the
// Practice Range's collision of local/collision (built from an install); without it the test is skipped. No
// training bots: the recording's bots stood elsewhere, and a punch stops where it meets one.
//
// Only up to replayUntil: glorp-1.74 answered STUConfigVarGetEntityForwardVector with the pitched view and STUConfigVarGetEntityFacingVector level, the other way
// round from the generic answers (query.facingClass), so its slam and uppercut leapt along
// the view. From the session's air slam before that frame on, the two paths part (the slam now hops 8.22 m whatever the
// view, as the wiki and videos of the game show: TestDoomfistsSlamHopsTheSameWhereverHeLooks).
func TestDoomfistMovesAsGlorpMovedHim(t *testing.T) {
	cache := filepath.Join(filepath.Dir(testutil.DataDir(t)), "local", "collision")
	if _, err := os.Stat(filepath.Join(cache, "0688.col")); err != nil {
		t.Skip("no Practice Range collision in local/collision")
	}
	rows := readSession(t, "testdata/doomfist_glorp_session.jsonl")
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) {
		lib, err := collision.NewLibrary(testutil.DataDir(t), cache, filepath.Join(cache, "..", "game_path.txt"), testDeps(t).Graphs, quiet{}) // a stale cache is rebuilt
		if err != nil {
			t.Fatal(err)
		}
		mode := game.ModeGUID
		if lib.WorldFor(game.MapGUID, game.Name, true, &mode) == nil {
			t.Fatal("the Practice Range collision did not load")
		}
		d.Collision, d.Bots = lib, &bots.Table{}
	})
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	snaps := map[int][3]float64{}
	for _, r := range rows {
		if r.K == "snap" {
			snaps[r.Frame] = r.Position
		}
	}
	started, offset, compared, worst := false, 0, 0, 0.0
	for _, r := range rows {
		started = started || (r.K == "hero" && r.Hero == "02E000000000012F")
		if !started || r.K != "cmd" {
			continue
		}
		if offset == 0 {
			offset = a.tick + 2 - r.F // the frames in the bench's domain
		}
		doom.TakeCommands([]commands.Command{{Frame: uint32(r.F + offset), Forward: r.Fwd, Right: r.Right, Yaw: r.Yaw,
			Pitch: r.Pitch, Buttons: r.Btn, Action: r.Act, Subframe: commands.NoSubframe}})
		a.run(0.016)
		if r.F >= replayUntil {
			break
		}
		want, ok := snaps[r.F]
		if !ok {
			continue
		}
		p := doom.mover.Position
		off := math.Sqrt(math.Pow(p[0]-want[0], 2) + math.Pow(p[1]-want[1], 2) + math.Pow(p[2]-want[2], 2))
		if off > 1.25 {
			t.Fatalf("frame %d (buttons %d): at %.2f, the old server had %.2f (%.2f m off)", r.F, r.Btn, p, want, off)
		}
		worst = math.Max(worst, off)
		compared++
	}
	if compared < 400 {
		t.Fatalf("only %d frames compared", compared)
	}
	t.Logf("%d frames, worst %.2f m", compared, worst)
}

func readSession(t *testing.T, path string) []sessionRow {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []sessionRow
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<22)
	for sc.Scan() {
		var r sessionRow
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	return rows
}

// On a 32 degree slope of the Practice Range the Seismic Slam's take-off puts him back on the slope the tick after, whichever
// way he faces, as the client does: its landing limit (node 1, mod 36 = 99999) lands the body on any ground the probe finds,
// also while it still rises. MEASURED (ds1 run 20261126-175141): with a server that kept a rising body in the air the client
// stood on the slope there in all four directions (movement rows at frames 2106-2136, 2763-2767, 3446, 4142-4143). Yaw 0
// faces up the slope.
func TestDoomfistsSlamStandsOnASlopeAsTheClientDoes(t *testing.T) {
	cache := filepath.Join(filepath.Dir(testutil.DataDir(t)), "local", "collision")
	if _, err := os.Stat(filepath.Join(cache, "0688.col")); err != nil {
		t.Skip("no Practice Range collision in local/collision")
	}
	lib, err := collision.NewLibrary(testutil.DataDir(t), cache, filepath.Join(cache, "..", "game_path.txt"), testDeps(t).Graphs, quiet{}) // a stale cache is rebuilt
	if err != nil {
		t.Fatal(err)
	}
	game := practice([2]int{1, 1})
	mode := game.ModeGUID
	if lib.WorldFor(game.MapGUID, game.Name, true, &mode) == nil {
		t.Fatal("the Practice Range collision did not load")
	}
	spot := [3]float64{0, -9.59609515528181, 51} // ground sloped 32.2 degrees
	for _, c := range []struct {
		name string
		yaw  int
	}{{"up the slope", 0}, {"across", 16384}, {"down the slope", 32768}, {"across the other way", 49152}} {
		a := newBenchWith(t, game, func(d *Deps) { d.Collision, d.Bots = lib, &bots.Table{} })
		doom := a.join(1, "Doom", 0)
		a.spawn(doom)
		a.pick(doom, guidname.HeroDoomfist)
		a.run(1)
		doom.mover.Relocate(spot)
		for i := 0; i < 30; i++ {
			a.press(doom, 0, 0, 1, c.yaw, 0)
		}
		if at := doom.mover.Position; doom.mover.Airborne() || math.Abs(at[1]-spot[1]) > 0.3 || math.Hypot(at[0]-spot[0], at[2]-spot[2]) > 0.3 {
			t.Fatalf("%s: not standing on the slope before the slam (at %v)", c.name, at)
		}
		for i := 0; i < 3; i++ {
			a.press(doom, doomSlam, 1, 1, c.yaw, 0)
			if i == 1 && !doom.mover.Airborne() {
				t.Fatalf("%s: no take-off", c.name)
			}
		}
		if doom.mover.Airborne() {
			t.Errorf("%s: in the air the tick after the take-off (at %v, velocity %v), want on the slope", c.name, doom.mover.Position, doom.mover.Velocity)
		}
	}
}

// In the air near the Practice Range's raised platform, looking at its edge past a post (the user's slam at 19:24 on
// 2026-10-12, his client's own log): the view's sphere meets the post's edge where the ray passes it, and the finder
// lifts that contact along the post's normal, onto the platform, as his client's point (56.25..56.39, 5.00,
// 6.18..6.4) shows. Backing off along the view found no point there, and the slam waited for the server's.
func TestDoomfistsSlamFinderSeesPastAPost(t *testing.T) {
	cache := filepath.Join(filepath.Dir(testutil.DataDir(t)), "local", "collision")
	if _, err := os.Stat(filepath.Join(cache, "0688.col")); err != nil {
		t.Skip("no Practice Range collision in local/collision")
	}
	game := practice([2]int{1, 1})
	a := newBenchWith(t, game, func(d *Deps) {
		lib, err := collision.NewLibrary(testutil.DataDir(t), cache, filepath.Join(cache, "..", "game_path.txt"), testDeps(t).Graphs, quiet{}) // a stale cache is rebuilt
		if err != nil {
			t.Fatal(err)
		}
		mode := game.ModeGUID
		if lib.WorldFor(game.MapGUID, game.Name, true, &mode) == nil {
			t.Fatal("the Practice Range collision did not load")
		}
		d.Collision, d.Bots = lib, &bots.Table{}
	})
	doom := a.join(1, "Doom", 0)
	a.spawn(doom)
	a.pick(doom, guidname.HeroDoomfist)
	a.run(1)
	for k := 0; k < 6; k++ {
		doom.mover.Relocate([3]float64{67.11, 5.07, -3.53})
		a.press(doom, 0, 0, 1, -8893, 282) // the view (-0.753, -0.027, 0.658)
	}
	for _, inst := range doom.bodyScript.Comp.Instances() {
		if inst.Graph.Index != 0xB27 {
			continue
		}
		// the late pass's point and found: the finder's outputs #432 and #983 (with no hold, #431 and #1627 stay unwritten)
		point, ok := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 432, "m_global": 0}, nil).(expr.Vec3)
		found := inst.Evaluate(map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 983, "m_global": 0}, nil)
		if found != true || !ok || math.Hypot(point.X-56.3, point.Z-6.3) > 0.3 || math.Abs(point.Y-5) > 0.1 {
			t.Fatalf("found %v at %v, want a point on the platform near (56.3, 5.0, 6.3)", found, point)
		}
		return
	}
	t.Fatal("no slam graph")
}

// The tap Rocket Punch of the game run 2026-11-03 12:12 (check 8 'retries'; glorp's commands of 12:14:42.0 to 42.75 in
// testdata/doomfist_tap_punch_commands.jsonl): pressed at frame 7343 for 3 frames, the charge's 0.2 s wait (0D06 node 25
// st13) ends at 117688 ms and the dash, st5 (node 10, Wait #215 = 0.15 s), runs from there to 117838, in frame 7364 on
// both sides (MEASURED, the client's STATEWATCH2: st5 on at clock 117695, off at 117839). Its speed (node 76 st42, mod 0
// x8.18: 45 m/s) and its gravity (node 80 st44, mod 11 = 10: 17.5) are server-only MovementMods, so the client pins
// its mover for the dash (node 138 st67, STUStatescriptStateSuppressMovementPrediction) and takes the server's records. When its own st5 ended it had
// the server's records up to 7362 only (two frames of lead), and it predicted 7363 and 7364 from there without those
// mods: the "dash ending a frame early" of DIVEREC h, then the clamp to 6 m/s at st10's end (node 79) in 7365 as here.
// The server's records keep the dash through 7364, as the graph says; the client's resets after it come from its lead.
// On main the server's record of 7364, the frame the client's st5 ends its hold in, is its tick run again without the
// server-only mods (Match.restepAtHoldEnd, MEASURED dz3/dz4/dz5): the client steps 7364 itself (DIVEREC h above) and can never
// have them, so a record of 7364 with them is a misprediction whatever the client's lead (glorp-doom kept them, after its
// reading of the same run). So from 7364 on the gravity is the client's 1.75; 7363, still in the hold, keeps the dash's.
// shortcut: 7364's velocity and the places from 7364 on are not judged (no measurement of the client's prediction from the
// server's 7363); upgrade with a tap punch run that logs it.
func TestDoomfistsTapPunchDashEndsWhereTheClientsPinEnds(t *testing.T) {
	batches := readCommandLog(t, "testdata/doomfist_tap_punch_commands.jsonl", "", "", "")
	bits := func(s mover.Snapshot) [3]uint32 {
		return [3]uint32{math.Float32bits(float32(s.Gravity)), math.Float32bits(float32(s.Velocity[2])),
			math.Float32bits(float32(s.Position[2]))}
	}
	// records 7363 to 7366: the gravity scale (+24), the velocity's z and the place's z
	run := func(clientFrom int) (map[int][3]uint32, [2]int) {
		got, dash := map[int][3]uint32{}, [2]int{-1, -1}
		replay(t, batches, quiet{}, func(_ int, p *Player) {
			history := p.mover.History()
			last := history[len(history)-1].Frame
			if clientFrom > 0 && last >= clientFrom-1 {
				// what the client's mover has: the statescript's mods but the server-only states'
				mods, _ := statescriptMovement(p.bodyScript.Comp, p.mover)
				for _, inst := range p.bodyScript.Comp.Instances() {
					for _, s := range inst.States() {
						if s.Node.ServerOnly {
							for key := range mods {
								if key[0] == inst.ID && key[1] == s.Index {
									delete(mods, key)
								}
							}
						}
					}
				}
				p.mover.TrackMods(mods, last)
			}
			for _, s := range history {
				if s.Frame >= 7363 && s.Frame <= 7366 {
					got[s.Frame] = bits(s)
				}
			}
			for _, inst := range p.bodyScript.Comp.Instances() {
				if inst.Graph.Index != 0xD06 {
					continue
				}
				if st := inst.State(5); st != nil {
					if st.Active && dash[0] < 0 {
						dash[0] = st.Start
					} else if !st.Active && dash[0] >= 0 && dash[1] < 0 {
						dash[1] = p.bodyScript.Comp.Frame
					}
				}
			}
		})
		return got, dash
	}
	server, dash := run(0)
	if dash != [2]int{117688, 7364} {
		t.Errorf("0D06 st5 began at %d ms and ended in frame %d, the client's at 117688 and in 7364", dash[0], dash[1])
	}
	// 7363 the dash's (gravity 17.5, 45 m/s); from 7364 the client's gravity, and in 7365 the clamp to 6 m/s (node 79)
	if want := [3]uint32{0x418C0000, 0xC2340000, 0x420D4500}; server[7363] != want {
		t.Errorf("the server's record 7363 %08X, want %08X", server[7363], want)
	}
	for f := 7364; f <= 7366; f++ {
		if server[f][0] != 0x3FE00000 {
			t.Errorf("the server's record %d has gravity %08X, the client's 3FE00000", f, server[f][0])
		}
	}
	if server[7365][1] != 0xC0C00000 {
		t.Errorf("the server's record 7365 has velocity z %08X, the clamp's C0C00000", server[7365][1])
	}
	// the client's predictions of 7363 to 7365 (DIVEREC h, 12:14:42.590 and .603), from the server's 7362
	client, _ := run(7363)
	for f, w := range map[int][3]uint32{7363: {0x3FE00000, 0xC2136800, 0x420DCA00},
		7364: {0x3FE00000, 0xC1F11800, 0x420BDC00}, 7365: {0x3FE00000, 0xC0C00000, 0x420B7A00}} {
		if client[f] != w {
			t.Errorf("without the server-only mods from 7363 the record %d is %08X, the client's %08X", f, client[f], w)
		}
	}
}
