// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/testutil"
)

// dc2 probe (DC2_PROBE=1): Widowmaker's grapple (Shift) at a wall 9.85 m ahead, pressed DC2_AFTER ticks after a jump
// (0 = grounded, no jump): per tick her place, flags, air ticks and the owner-state changes.
func TestDc2Probe(t *testing.T) {
	t.Parallel()
	if os.Getenv("DC2_PROBE") == "" {
		t.Skip("probe")
	}
	after, _ := strconv.Atoi(os.Getenv("DC2_AFTER"))
	jump := -1
	if v := os.Getenv("DC2_JUMP"); v != "" {
		jump, _ = strconv.Atoi(v)
	}
	const spawn = 42.1474609375
	walls := wallPlane([3]float64{54.5654296875, 2.83, spawn + 9.85}, 0)
	deps := testDeps(t)
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Widowmaker" {
			guid = h.GUID
		}
	}
	game := practice([2]int{1, 0})
	library := solidLibrary(t, game, walls)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(6, nil)
	if w, _ := strconv.ParseFloat(os.Getenv("DC2_FIRST"), 64); w > 0 { // an earlier grapple in the same life, w seconds before
		drive(w, &input{buttons: btnShift})
		for i := 0; i < 100; i++ { // walk back from the wall
			drive(0.016, &input{forward: -127})
		}
		drive(1, nil)
		fmt.Printf("DC2 back at z=%.3f\n", p.mover.Position[2])
	}
	old := ds2States(p)
	press := 0
	for i := 0; i < 90; i++ {
		in := input{}
		if after > 0 && i == 0 {
			in.buttons = 0x40
		}
		if i == jump {
			in.buttons |= 0x40
		}
		if i == after {
			in.buttons |= btnShift
			press = i
		}
		drive(0.016, &in)
		cur := ds2States(p)
		ds2Diff("W", i, old, cur)
		old = cur
		fmt.Printf("DC2 t%d (press %d) y=%.3f z=%.3f flags=%#x air=%d\n", i, press, p.mover.Position[1], p.mover.Position[2], p.mover.Flags(), p.mover.AirTicks)
	}
}

// TestDc2Range (DC2_PROBE=1, SP2_COLDIR = the Practice Range collision cache): from the room point, for 8 yaws and 2 pitches,
// a grounded grapple vs one pressed 10 ticks after a jump: the tick the pull flag (0x10) first comes, -1 when it never does.
func TestDc2Range(t *testing.T) {
	t.Parallel()
	if os.Getenv("DC2_PROBE") == "" {
		t.Skip("probe")
	}
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	blob, err := os.ReadFile(filepath.Join(os.Getenv("SP2_COLDIR"), "0688.col"))
	if err != nil {
		t.Skip("no Practice Range collision cache: ", err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "0688.col"), blob, 0o644)
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, "", gamedatatest.Graphs(t), quiet{})
	if err != nil {
		t.Fatal(err)
	}
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Widowmaker" {
			guid = h.GUID
		}
	}
	for _, pitch := range []int{0, -4000} {
		for yaw := 0; yaw < 65536; yaw += 8192 {
			var res [2]string
			for k, after := range []int{0, 10} {
				s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
				p := s.a.join(1, "A", 0)
				s.order = append(s.order, p)
				s.a.spawn(p)
				s.a.pick(p, guid)
				acked := 0
				tick := func(buttons int) {
					s.drive(0.016, actor{p, steady(input{buttons: buttons, yaw: yaw, pitch: pitch, held: true})})
					box := s.a.boxes[p]
					for ; acked < len(box.entities); acked++ {
						if u := box.entities[acked]; u.Stream != nil {
							if a, ok := u.Stream.(interface{ Arrived(int) }); ok {
								a.Arrived(u.ChunkLast)
							}
						}
					}
				}
				for i := 0; i < 190; i++ {
					tick(0)
				}
				first, moveTo, air := -1, -1, 0
				for i := 0; i < 80; i++ {
					b := 0
					if after > 0 && i == 0 {
						b = 0x40
					}
					if i == after {
						b |= btnShift
					}
					tick(b)
					if first < 0 && p.mover.Flags()&0x10 != 0 {
						first, air = i-after, p.mover.AirTicks
					}
					for _, inst := range p.bodyScript.Comp.Instances() {
						for _, st := range inst.States() {
							if moveTo < 0 && inst.Graph.Index == 0x5A && st.Node.Pos == 2 && st.Active {
								moveTo = i - after
							}
						}
					}
				}
				res[k] = fmt.Sprintf("pull@%d moveTo@%d air%d end(%.2f %.2f %.2f)", first, moveTo, air, p.mover.Position[0], p.mover.Position[1], p.mover.Position[2])
			}
			fmt.Printf("DC2R pitch %d yaw %d ground[%s] air[%s]\n", pitch, yaw, res[0], res[1])
		}
	}
}
