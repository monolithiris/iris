// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/testutil"
)

// TestDc3Ledge (DC3_PROBE=1, SP2_COLDIR=<collision cache with 0688.col and 0688.nav>) throws Widowmaker's grapple on the
// Practice Range with and without the map's navigation (the ledge assist's finder) and prints per aim whether the throw was
// assisted, the pull's first tick, the ledge flag 0x20 (mantle) and where the body ended. dc2's TestDc2Range copied only the
// .col, so its bench never had a ledge finder.
func TestDc3Ledge(t *testing.T) {
	t.Parallel()
	if os.Getenv("DC3_PROBE") == "" {
		t.Skip("probe")
	}
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Widowmaker" {
			guid = h.GUID
		}
	}
	for _, withNav := range []bool{false, true} {
		dir := t.TempDir()
		names := []string{"0688.col"}
		if withNav {
			names = append(names, "0688.nav")
		}
		for _, n := range names {
			blob, err := os.ReadFile(filepath.Join(os.Getenv("SP2_COLDIR"), n))
			if err != nil {
				t.Skip("no Practice Range cache: ", err)
			}
			os.WriteFile(filepath.Join(dir, n), blob, 0o644)
		}
		library, err := collision.NewLibrary(testutil.DataDir(t), dir, "", gamedatatest.Graphs(t), quiet{})
		if err != nil {
			t.Fatal(err)
		}
		for _, pitch := range []int{-1500, 0, 1500} {
			for yaw := 0; yaw < 65536; yaw += 8192 {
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
				pull, ledge := -1, -1
				for i := 0; i < 90; i++ {
					b := 0
					if i == 0 {
						b = btnShift
					}
					tick(b)
					if pull < 0 && p.mover.Flags()&0x10 != 0 {
						pull = i
					}
					if ledge < 0 && p.mover.Flags()&0x20 != 0 {
						ledge = i
					}
				}
				fmt.Printf("DC3 nav %v pitch %d yaw %d pull@%d ledge@%d end(%.2f %.2f %.2f)\n", withNav, pitch, yaw, pull, ledge,
					p.mover.Position[0], p.mover.Position[1], p.mover.Position[2])
			}
		}
	}
}
