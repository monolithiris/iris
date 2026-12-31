// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"strings"
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/services"
)

func browserRoomWithWorkshop() *services.CustomRoom {
	room := &services.CustomRoom{
		Settings: jamcodec.Message{roomMapList: []any{jamcodec.Message{
			"+0x138": uint64(1), "+0x0": jamcodec.Message{"+0xB0": uint64(2)},
		}}},
	}
	setRoomWorkshop(room, jamcodec.Message{"+0xF0": encodeWorkshopText("rule(\"An editor rule\")\n" + strings.Repeat("x", 512<<10))})
	return room
}

func TestTheBrowserDoesNotBuildTheRoomsMatchSetup(t *testing.T) {
	room := browserRoomWithWorkshop()
	allocs := testing.AllocsPerRun(10, func() {
		if !filtersPass(nil, room, nil) {
			t.Fatal("an unfiltered search skipped the room")
		}
	})
	if allocs > 2 {
		t.Errorf("an unfiltered search allocated %.0f times, want at most 2", allocs)
	}
}

func BenchmarkBrowserFiltersWorkshopRoom(b *testing.B) {
	room := browserRoomWithWorkshop()
	for _, c := range []struct {
		name   string
		search jamcodec.Message
	}{
		{"included", nil},
		{"only", jamcodec.Message{filterWorkshop: uint64(workshopOnly)}},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				filtersPass(c.search, room, nil)
			}
		})
	}
}
