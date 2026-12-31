// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package commands

import (
	"strconv"
	"testing"

	"openwatch/internal/bits"
)

var benchmarkCommands []Command

func BenchmarkRead(b *testing.B)     { benchmarkRead(b, false) }
func BenchmarkReadInto(b *testing.B) { benchmarkRead(b, true) }

func benchmarkRead(b *testing.B, reuse bool) {
	for _, count := range []int{1, 4, 8, 16, MaxCommands} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			data, end := commandPacket(b, count, 1024)
			reader := bits.NewReader(data)
			reader.Bits(5)
			got, err := Read(reader)
			if err != nil || len(got) != count || reader.Pos() != end {
				b.Fatalf("read %d commands through bit %d: %v", len(got), reader.Pos(), err)
			}
			b.ReportAllocs()
			if reuse {
				var scratch [MaxCommands]Command
				for b.Loop() {
					reader := bits.NewReader(data)
					reader.Bits(5)
					benchmarkCommands, _ = ReadInto(reader, scratch[:0])
				}
				return
			}
			for b.Loop() {
				reader := bits.NewReader(data)
				reader.Bits(5)
				benchmarkCommands, _ = Read(reader)
			}
		})
	}
}
