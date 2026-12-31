// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bufio"
	"encoding/binary"
	enchex "encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/props"
	"openwatch/internal/game/world"
)

// The step oracle (s61): the stock client's own step is the oracle. The DLL's move dump (OW174_MOVEDUMP=FROM:TO, "movedump
// step" lines) writes, per predicted frame F, the client's raw state of F and of F+1 from one chain of its prediction ring.
// STEP_RECORDS=<dll log> with the replay's REPLAY_INPUTS (TestReplayInputsProbe drives the match, the doors and the commands)
// puts the client's state of F into the body right before the step of command F+1 (Mover.Impose: the place in the parent's
// frame, the velocity, the flags, the spring and the parent), runs that one step on a checkpoint, writes per frame every
// field of the result that differs from the client's state of F+1 (STEP_OUT, default <records>.oracle.txt), and puts the
// mover back so the replay goes on as before.
func TestStepOracleProbe(t *testing.T) {
	path := os.Getenv("STEP_RECORDS")
	if path == "" {
		t.Skip("STEP_RECORDS unset")
	}
	recs := readStepRecords(t, path)
	if len(recs) == 0 {
		t.Fatalf("%s: no movedump step records", path)
	}
	outPath := os.Getenv("STEP_OUT")
	if outPath == "" {
		outPath = path + ".oracle.txt"
	}
	out, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w := bufio.NewWriter(out)
	defer w.Flush()
	if os.Getenv("REPLAY_OUT") == "" {
		t.Setenv("REPLAY_OUT", filepath.Join(t.TempDir(), "replay.csv"))
	}
	fmt.Fprintln(w, "# frame F: client state F -> our step of command F+1 vs client state F+1; field client ours")
	steps, agree := 0, 0
	stepOracle = func(p *Player, mv *mover.Mover, c commands.Command, seconds float64, tick int) {
		r, ok := recs[c.Frame-1]
		if !ok || !r.stepped || r.done || p != replayPlayer || p.mover != mv { // the recording's player only: the other's frames are the bench's
			return
		}
		r.done = true
		start, end := decodeClientState(r.start), decodeClientState(r.end)
		cp, ok := mv.Checkpoint()
		if !ok {
			fmt.Fprintf(w, "%d: no checkpoint\n", r.frame)
			return
		}
		defer mv.Restore(cp)
		// STEP_LEAFPOSE=file of "F yy" lines (s64, measuring only): the leaf posed where the client's hull body stood when it ran the
		// step (the y row's y of the body's rotation, read from the stock run's movedump hull lines): the doors' lag searched to it.
		if yy, ok := leafPoseTargets()[int(r.frame)]; ok && leafPoseTargetsE != 0 {
			for i := range p.m.solids {
				sd := &p.m.solids[i]
				if sd.object.Entity() != leafPoseTargetsE || sd.slide == nil {
					continue
				}
				posedYY := func(lag float64) float64 {
					p.m.leafLag = lag
					sd.stamped = false
					p.m.refresh(sd, i)
					_, q, _ := nodeFramePose(sd.at, sd.rotation, sd.object.Scale, sd.posed[leafPoseTargetsN], true)
					return quatRow(q, 1)[1]
				}
				lo, hi := -3.0, 3.0 // the y row's y falls with the clip's time, so rises with the lag
				for it := 0; it < 40; it++ {
					mid := (lo + hi) / 2
					if posedYY(mid) < yy {
						lo = mid
					} else {
						hi = mid
					}
				}
				p.m.leafLag = (lo + hi) / 2
				sd.stamped = false
			}
		}
		// STEP_LEAFLAGS=s,s,..: the same step again with the doors' clip time that many seconds further behind (1000: shut),
		// one count of differing fields (parent or flags, place or velocity) each
		if lags := os.Getenv("STEP_LEAFLAGS"); lags != "" {
			base := p.m.leafLag
			var counts []string
			for _, tok := range strings.Split(lags, ",") {
				var add float64
				fmt.Sscanf(tok, "%g", &add)
				p.m.leafLag = base + add
				for i := range p.m.solids {
					p.m.solids[i].stamped = false
				}
				mv.Restore(cp)
				mv.Impose(start.ClientState)
				mv.Step(c, seconds, tick)
				vs := mv.Snapshot(int(c.Frame))
				pl := vs.Position
				if vs.Parent != 0 {
					pl = vs.Local
				}
				d := 0
				if vs.Parent != end.Parent || uint32(vs.Flags)|0x01000000 != uint32(end.Flags) {
					d++
				}
				for k := range pl {
					if math.Abs(pl[k]-end.Place[k]) > 0.6/1024 || math.Abs(vs.Velocity[k]-end.Velocity[k]) > 0.6/1024 {
						d++
						break
					}
				}
				counts = append(counts, fmt.Sprintf("%s:%d@%.3f,%.3f,%.3f/p%X/f%X", tok, d, vs.Position[0], vs.Position[1], vs.Position[2], vs.Parent, vs.Flags))
			}
			p.m.leafLag = base
			for i := range p.m.solids {
				p.m.solids[i].stamped = false
			}
			mv.Restore(cp)
			fmt.Fprintf(w, "%d: lagvariants leafLag=%.4f tick-F=%d %s\n", r.frame, base, tick-int(c.Frame), strings.Join(counts, " "))
		}
		restoreParent := stepParentPose(p, mv, start, end)
		defer restoreParent()
		mv.Impose(start.ClientState)
		if bf := os.Getenv("STEP_BUDGETFILE"); bf != "" {
			// STEP_BUDGETFILE="F budget" lines (the movedump livemods budget, mover +0x14E4, of rframe F): the client's adaptive
			// round budget, which lives outside the state ring, so the replay's own is not the client's.
			if b, err := os.ReadFile(bf); err == nil {
				for _, ln := range strings.Split(string(b), "\n") {
					var f, n int
					if k, _ := fmt.Sscanf(ln, "%d %d", &f, &n); k == 2 && f == int(r.frame) {
						mv.ImposeBudget(n)
						break
					}
				}
			}
		}
		cap0 := mv.Capsule()
		mv.Step(c, seconds, tick)
		s := mv.Snapshot(int(c.Frame))
		place := s.Position
		if s.Parent != 0 {
			place = s.Local
		}
		sp, sp2, spd := mv.Springs()
		var diffs []string
		vec := func(name string, cl, ours [3]float64, tol float64) {
			for k := range cl {
				if math.Abs(cl[k]-ours[k]) > tol {
					diffs = append(diffs, fmt.Sprintf("%s %.5f,%.5f,%.5f %.5f,%.5f,%.5f", name, cl[0], cl[1], cl[2], ours[0], ours[1], ours[2]))
					return
				}
			}
		}
		if end.Parent != s.Parent || end.Sub != s.ParentSub {
			diffs = append(diffs, fmt.Sprintf("parent %X:%d %X:%d", end.Parent, end.Sub, s.Parent, s.ParentSub))
		}
		if fl := uint32(s.Flags) | 0x01000000; uint32(end.Flags) != fl {
			diffs = append(diffs, fmt.Sprintf("flags %08X %08X", uint32(end.Flags), fl))
		}
		vec("place", end.Place, place, 0.6/1024)
		vec("velocity", end.Velocity, s.Velocity, 0.6/1024)
		vec("spring", [3]float64{end.Spring, end.Spring2, end.SpringSpeed}, [3]float64{sp, sp2, spd}, 0.6/1024)
		// the leaf's frame: ours (the carrier now and a tick before, as rows x, y, z and the origin) beside the memo of the
		// client's states (+0x300.., valid byte +0x40), and the end place in the world on both sides
		real := len(diffs)
		var leafE, leafN uint32
		fmt.Sscanf(os.Getenv("STEP_LEAF"), "%x:%d", &leafE, &leafN)
		if leafE != 0 {
			for _, before := range []bool{true, false} {
				if at, q, ok := p.m.carrierFunc()(leafE, leafN, before); ok {
					x, y, z := quatRow(q, 0), quatRow(q, 1), quatRow(q, 2)
					diffs = append(diffs, fmt.Sprintf("#ours(before=%v) %.4f,%.4f,%.4f/%.4f,%.4f,%.4f/%.4f,%.4f,%.4f/%.4f,%.4f,%.4f", before,
						x[0], x[1], x[2], y[0], y[1], y[2], z[0], z[1], z[2], at[0], at[1], at[2]))
				}
			}
		}
		if df := os.Getenv("STEP_DUMPSHAPES"); df != "" && fmt.Sprint(r.frame) == df {
			for i := range p.m.solids {
				sd := &p.m.solids[i]
				if sd.object.Entity() != leafE {
					continue
				}
				fr := sd.posed[leafN]
				inv := props.Quat{-fr.Q[0], -fr.Q[1], -fr.Q[2], fr.Q[3]}
				cap1 := mv.Capsule()
				t.Logf("S64 cap0 %v %v %v cap1 %v %v", cap0.A, cap0.B, cap0.Radius, cap1.A, cap1.B)
				for k, sh := range sd.shapes {
					for _, rc := range sh.Records {
						var ws []string
						for _, ix := range []int32{rc.A, rc.B, rc.C} {
							v := sh.Vertices[ix]
							w := rotateVec(sd.rotation, [3]float64{float64(v[0]), float64(v[1]), float64(v[2])})
							ws = append(ws, fmt.Sprintf("%.5f,%.5f,%.5f", w[0]+sd.at[0], w[1]+sd.at[1], w[2]+sd.at[2]))
						}
						t.Logf("S64 tri %d %s mask=%X", k, strings.Join(ws, " "), rc.Mask)
					}
				}
				t.Logf("S64 solid at=%v rot=%v scale=%v frame=%v", sd.at, sd.rotation, sd.object.Scale, fr)
				for k, sh := range sd.shapes {
					var vs []string
					for _, v := range sh.Vertices {
						l := rotateVec(inv, [3]float64{float64(v[0] - fr.T[0]), float64(v[1] - fr.T[1]), float64(v[2] - fr.T[2])})
						vs = append(vs, fmt.Sprintf("%.4f,%.4f,%.4f", l[0], l[1], l[2]))
					}
					t.Logf("S64 shape %d kind=%v node=%d mask=%X nverts=%d planes=%d A=%v B=%v R=%v verts=%s", k, sh.Kind, sh.Node, sh.Mask, len(sh.Vertices), len(sh.Planes), sh.A, sh.B, sh.Radius, strings.Join(vs, " "))
				}
			}
		}
		for i := range p.m.solids { // the leaf's posed node frame (the replay's REPLAY_POSED reading)
			sd := &p.m.solids[i]
			if leafE == 0 || sd.object.Entity() != leafE || sd.slide == nil {
				continue
			}
			if at, q, ok := nodeFramePose(sd.at, sd.rotation, sd.object.Scale, sd.posed[leafN], sd.posed[leafN] != (props.Frame{})); ok {
				x, y, z := quatRow(q, 0), quatRow(q, 1), quatRow(q, 2)
				diffs = append(diffs, fmt.Sprintf("#posed %.6f,%.6f,%.6f/%.6f,%.6f,%.6f/%.6f,%.6f,%.6f/%.6f,%.6f,%.6f", x[0], x[1], x[2], y[0], y[1], y[2],
					z[0], z[1], z[2], at[0], at[1], at[2]))
			}
			diffs = append(diffs, fmt.Sprintf("#slide alias=%X t=%.3f at=%.3f,%.3f,%.3f", sd.slide.alias, sd.slide.elapsed, sd.at[0], sd.at[1], sd.at[2]))
		}
		if os.Getenv("STEP_CEILING") != "" { // the room over the capsule's top sphere and under its bottom one, before and after our step
			cap1 := mv.Capsule()
			if wd := p.m.raysWorld(); wd != nil {
				for _, cp := range []contacts.Obstacle{cap0, cap1} {
					b, a := [3]float64{float64(cp.B[0]), float64(cp.B[1]), float64(cp.B[2])}, [3]float64{float64(cp.A[0]), float64(cp.A[1]), float64(cp.A[2])}
					up, triU, okU := wd.RayHit(b, [3]float64{0, 1, 0}, 3, collision.Shots, nil)
					down, tri, okD := wd.RayHit(a, [3]float64{0, -1, 0}, 3, collision.Shots, nil)
					diffs = append(diffs, fmt.Sprintf("#room top=%.4f up=%.4f(%v object=%X mask=%X tri=%v) down=%.4f(%v owner=%X) r=%.3f", b[1], up-float64(cp.Radius), okU, triU.Object, triU.Mask, triU.A, down-float64(cp.Radius), okD, tri.Owner, cp.Radius))
				}
			}
		}
		if posedLine != "" {
			diffs = append(diffs, posedLine)
		}
		diffs = append(diffs, "#memo start "+start.memo+" end "+end.memo)
		diffs = append(diffs, fmt.Sprintf("#world ours %.5f,%.5f,%.5f client %s", s.Position[0], s.Position[1], s.Position[2], end.world))
		steps++
		if real == 0 {
			agree++
		}
		fmt.Fprintf(w, "%d: start par=%X:%d place=%.5f,%.5f,%.5f v=%.4f,%.4f,%.4f fl=%08X raw2c..3c=%s fall=%s | cmd b=%X fw=%d r=%d y=%d | %s\n",
			r.frame, start.Parent, start.Sub, start.Place[0], start.Place[1], start.Place[2], start.Velocity[0], start.Velocity[1], start.Velocity[2],
			uint32(start.Flags), start.raw2c, start.fall, c.Buttons, c.Forward, c.Right, c.Yaw, strings.Join(diffs, " ; "))
	}
	defer func() { stepOracle = nil }()
	TestReplayInputsProbe(t)
	t.Logf("step oracle: %d of %d records stepped, %d agree in every field; table %s", steps, len(recs), agree, outPath)
}

// replayPlayer is the player TestReplayInputsProbe replays the recording's commands for (nil outside it).
var replayPlayer *Player

type stepRecord struct {
	frame      uint32
	start, end []byte
	done       bool
	stepped    bool // the step's states were read (a head line alone gives none)
}

type clientState struct {
	mover.ClientState
	raw2c, fall, memo, world string
	mat                      [16]float64 // the parent's matrix the client kept (+0x300, rows x y z and the origin)
	matValid                 bool
}

func quatRow(q props.Quat, k int) [3]float64 {
	var v [3]float64
	v[k] = 1
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	cx, cy, cz := y*v[2]-z*v[1], z*v[0]-x*v[2], x*v[1]-y*v[0]
	dx, dy, dz := y*cz-z*cy, z*cx-x*cz, x*cy-y*cx
	return [3]float64{v[0] + 2*(w*cx+dx), v[1] + 2*(w*cy+dy), v[2] + 2*(w*cz+dz)}
}

// readStepRecords reads the DLL's "movedump step s|e: F=<f> part=<k> <hex>" lines (4 parts of 0xDC bytes each).
func readStepRecords(t *testing.T, path string) map[uint32]*stepRecord {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs := map[uint32]*stepRecord{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		i := strings.Index(line, "movedump step ")
		if i < 0 {
			continue
		}
		var tag string
		var fr uint32
		var part int
		var hx string
		if n, _ := fmt.Sscanf(line[i+len("movedump step "):], "%1s: F=%d part=%d %s", &tag, &fr, &part, &hx); n != 4 || part < 0 || part > 3 {
			continue
		}
		b, err := enchex.DecodeString(hx)
		if err != nil || len(b) != 0xDC {
			continue
		}
		r := recs[fr]
		if r == nil {
			r = &stepRecord{frame: fr, start: make([]byte, 0x370), end: make([]byte, 0x370)}
			recs[fr] = r
		}
		dst := r.start
		if tag == "e" {
			dst = r.end
		}
		copy(dst[part*0xDC:], b)
		r.stepped = true
	}
	return recs
}

// posKey is the key chain the place +0x70/+0x78 is XORed with, from the seed +0x80.
var posKey = [8]uint64{0x7e1241736a5f3f75, 0x47419d508f1def6b, 0x65da6dd670682862, negKey(0x658e16f05f9857f5),
	negKey(0x4c51b423bbea69da), 0x6bc126701a3d8ee0, negKey(0x2a353705fc112eae), 0x13ef22566c3c80b9}

func negKey(x uint64) uint64 { return ^x + 1 } // the DLL table's negative constants, two's complement

func decodeClientState(s []byte) clientState {
	u32 := func(o int) uint32 { return binary.LittleEndian.Uint32(s[o:]) }
	f := func(o int) float64 { return float64(math.Float32frombits(u32(o))) }
	seed := binary.LittleEndian.Uint64(s[0x80:])
	key := seed + posKey[seed&7]
	var q [2]uint64
	for i := range q {
		q[i] = binary.LittleEndian.Uint64(s[0x70+8*i:]) ^ key
		key += posKey[key&7]
	}
	var c clientState
	c.Flags = int(u32(0))
	c.Place = [3]float64{float64(math.Float32frombits(uint32(q[0]))), float64(math.Float32frombits(uint32(q[0] >> 32))),
		float64(math.Float32frombits(uint32(q[1])))}
	c.Velocity = [3]float64{f(0x90), f(0x94), f(0x98)}
	c.Spring, c.Spring2, c.SpringSpeed = f(0x2C), f(0x30), f(0x3C)
	c.Parent, c.Sub = u32(0x360), u32(0x364)
	c.raw2c = fmt.Sprintf("%.5f,%.5f,%.5f,%.5f,%.5f", f(0x2C), f(0x30), f(0x34), f(0x38), f(0x3C))
	c.fall = fmt.Sprintf("%.4f,%.4f,%.4f", f(0x340), f(0x344), f(0x348))
	var m [16]float64
	for i := range m {
		m[i] = f(0x300 + 4*i)
	}
	c.mat, c.matValid = m, s[0x40] != 0
	c.memo = fmt.Sprintf("%d:%.6f,%.6f,%.6f/%.6f,%.6f,%.6f/%.6f,%.6f,%.6f/%.6f,%.6f,%.6f", s[0x40], m[0], m[1], m[2], m[4], m[5], m[6], m[8], m[9],
		m[10], m[12], m[13], m[14])
	if c.Parent == 0 {
		c.world = fmt.Sprintf("%.5f,%.5f,%.5f", c.Place[0], c.Place[1], c.Place[2])
	} else {
		var wd [3]float64
		for k := range wd {
			wd[k] = c.Place[0]*m[k] + c.Place[1]*m[4+k] + c.Place[2]*m[8+k] + m[12+k]
		}
		c.world = fmt.Sprintf("memo:%.5f,%.5f,%.5f", wd[0], wd[1], wd[2])
	}
	return c
}

var (
	leafPoseOnce     sync.Once
	leafPoseMap      map[int]float64
	leafPoseTargetsE uint32
	leafPoseTargetsN uint32
)

func leafPoseTargets() map[int]float64 {
	leafPoseOnce.Do(func() {
		leafPoseMap = map[int]float64{}
		fmt.Sscanf(os.Getenv("STEP_LEAF"), "%x:%d", &leafPoseTargetsE, &leafPoseTargetsN)
		b, err := os.ReadFile(os.Getenv("STEP_LEAFPOSE"))
		if err != nil {
			return
		}
		for _, l := range strings.Split(string(b), "\n") {
			var f int
			var yy float64
			if n, _ := fmt.Sscanf(l, "%d %g", &f, &yy); n == 2 {
				leafPoseMap[f] = yy
			}
		}
	})
	return leafPoseMap
}

//lint:ignore U1000 kept for work in progress on this branch; not called yet
func quantGrid(x float64) float64 { return math.Round(x*1024) / 1024 }

// stepParentPose (STEP_PARENTPOSE=aliases, hex, comma-separated: the clips the parent's definition links) poses the object a record's
// body rides on where the client had it: the clip and time among those whose node frame stands nearest the step's end matrix (+0x300)
// pose the hulls and the rider's frame (solid.poseAt), and the same clip a tick earlier is the carrier's pose before. A moving
// platform's step is so measured against the client's own parent and not the replay's. Undone by the returned function.
func stepParentPose(p *Player, mv *mover.Mover, start, end clientState) func() {
	env := os.Getenv("STEP_PARENTPOSE")
	if env == "" || end.Parent == 0 || !end.matValid {
		return func() {}
	}
	for i := range p.m.solids {
		sd := &p.m.solids[i]
		if !sd.carries || sd.object.Entity() != end.Parent || sd.slide == nil {
			continue
		}
		p.m.refresh(sd, i)
		lib := sd.slide.library
		def := sd.slide.definition
		off := func(alias uint64, t float64) float64 {
			c, ok := sd.slide.clips.ClipOf(def, alias)
			if !ok {
				return math.Inf(1)
			}
			fr := lib.ObjectFramesPosed(def, c.Poses(math.Min(math.Max(t, 0), c.Seconds)))
			at, q, _ := nodeFramePose(sd.at, sd.rotation, sd.object.Scale, fr[end.Sub], true)
			d := 0.0
			for k := 0; k < 3; k++ {
				d += math.Abs(at[k] - end.mat[12+k])
				row := quatRow(q, k)
				for j := range row {
					d += math.Abs(row[j] - end.mat[4*k+j])
				}
			}
			return d
		}
		best, bestT, bestD := uint64(0), 0.0, math.Inf(1)
		for _, tok := range strings.Split(env, ",") {
			var alias uint64
			fmt.Sscanf(tok, "%x", &alias)
			c, ok := sd.slide.clips.ClipOf(def, alias)
			if !ok {
				continue
			}
			for t := 0.0; t <= c.Seconds; t += world.TickSeconds {
				if d := off(alias, t); d < bestD {
					best, bestT, bestD = alias, t, d
				}
			}
		}
		if best == 0 {
			return func() {}
		}
		lo, hi := bestT-world.TickSeconds, bestT+world.TickSeconds
		for it := 0; it < 30; it++ { // the time nearest the matrix, the offset taken as one dip about the sampled best
			m1, m2 := lo+(hi-lo)/3, hi-(hi-lo)/3
			if off(best, m1) < off(best, m2) {
				hi = m2
			} else {
				lo = m1
			}
		}
		bestT = (lo + hi) / 2
		savedSlide, savedShapes, savedGeoms, savedPosed := *sd.slide, sd.shapes, sd.geoms, sd.posed
		sd.slide.built = false
		sd.poseAt(best, bestT, i)
		sd.stamped, sd.stamp = true, p.m.clock()
		c, _ := sd.slide.clips.ClipOf(def, best)
		before := lib.ObjectFramesPosed(def, c.Poses(math.Max(bestT-world.TickSeconds, 0)))[end.Sub]
		at0, rot0 := sd.poseBefore(p.m.clock())
		posedLine = fmt.Sprintf("#parentpose alias=%X t=%.4f off=%.5f", best, bestT, off(best, bestT))
		mv.SetCarrier(func(e, n uint32, b bool) ([3]float64, props.Quat, bool) {
			if e == end.Parent && n == end.Sub && b {
				return nodeFramePose(at0, rot0, sd.object.Scale, before, true)
			}
			return p.m.carrierPose(e, n, b)
		})
		return func() {
			*sd.slide, sd.shapes, sd.geoms, sd.posed = savedSlide, savedShapes, savedGeoms, savedPosed
			sd.buildAt(sd.at, sd.rotation, i)
			sd.stamped = false
			posedLine = ""
			mv.SetCarrier(p.m.carrierFunc())
		}
	}
	return func() {}
}

var posedLine string // stepParentPose's clip and time for the record's line

// quatOfRows is the rotation whose turned x, y and z axes are a matrix's rows 0..2 (quatRow's inverse; x y z w).
func quatOfRows(mt [16]float64) props.Quat {
	r := func(i, j int) float64 { return mt[4*j+i] } // r(i,j): component i of the turned axis j
	tr := r(0, 0) + r(1, 1) + r(2, 2)
	var x, y, z, w float64
	switch {
	case tr > 0:
		s := math.Sqrt(tr+1) * 2
		w, x, y, z = s/4, (r(2, 1)-r(1, 2))/s, (r(0, 2)-r(2, 0))/s, (r(1, 0)-r(0, 1))/s
	case r(0, 0) > r(1, 1) && r(0, 0) > r(2, 2):
		s := math.Sqrt(1+r(0, 0)-r(1, 1)-r(2, 2)) * 2
		w, x, y, z = (r(2, 1)-r(1, 2))/s, s/4, (r(0, 1)+r(1, 0))/s, (r(0, 2)+r(2, 0))/s
	case r(1, 1) > r(2, 2):
		s := math.Sqrt(1+r(1, 1)-r(0, 0)-r(2, 2)) * 2
		w, x, y, z = (r(0, 2)-r(2, 0))/s, (r(0, 1)+r(1, 0))/s, s/4, (r(1, 2)+r(2, 1))/s
	default:
		s := math.Sqrt(1+r(2, 2)-r(0, 0)-r(1, 1)) * 2
		w, x, y, z = (r(1, 0)-r(0, 1))/s, (r(0, 2)+r(2, 0))/s, (r(1, 2)+r(2, 1))/s, s/4
	}
	return props.Quat{float32(x), float32(y), float32(z), float32(w)}
}

func TestQuatOfRowsInvertsQuatRow(t *testing.T) {
	t.Parallel()
	for _, q := range []props.Quat{{0, 0, 0, 1}, {0, 0.7071068, 0, 0.7071068}, {0.1, 0.2, 0.3, 0.9273618}, {0.9, 0.1, -0.3, 0.3}} {
		n := math.Sqrt(float64(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]))
		for k := range q {
			q[k] = float32(float64(q[k]) / n)
		}
		var mt [16]float64
		for k := 0; k < 3; k++ {
			row := quatRow(q, k)
			copy(mt[4*k:], row[:])
		}
		got := quatOfRows(mt)
		for k := 0; k < 3; k++ {
			a, b := quatRow(q, k), quatRow(got, k)
			for j := range a {
				if math.Abs(a[j]-b[j]) > 1e-5 {
					t.Fatalf("%v: row %d %v back as %v", q, k, a, b)
				}
			}
		}
	}
}
