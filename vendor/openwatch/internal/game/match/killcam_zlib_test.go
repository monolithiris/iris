// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/testutil"
)

// The kill cam combat sends (killCamReel) is the written reel with its frames zlib compressed (flag 0x01) by default, and the
// written reel while OW174_KILLCAM_ZLIB is off: the client's reader as servertest has it reads the same frames from both.
func TestTheKillCamIsCompressedUnlessItsSwitchIsOff(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 2, nil)
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, victim := ps[0], ps[1]
	a.m.combat.Kill(victim, killer)
	a.run(0.2)
	seconds := reel.KillCamSeconds(10)
	cut := a.m.killCamReel(codec)
	packed, _ := cut(killer, victim, seconds)
	setSwitches(a, map[string]string{bodyscript.EnvKillCamZlib: "off"})
	plain, _ := cut(killer, victim, seconds)
	if len(plain) == 0 || len(packed) == 0 {
		t.Fatalf("kill cams of %d and %d bytes", len(plain), len(packed))
	}
	if plain[0x48] != reel.FlagReelHeader || packed[0x48] != reel.FlagReelHeader|reel.FlagCompressed {
		t.Fatalf("flags %#x off and %#x on", plain[0x48], packed[0x48])
	}
	want, err := servertest.ReadReelWith(plain, codec)
	if err != nil {
		t.Fatal(err)
	}
	got, err := servertest.ReadReelWith(packed, codec)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Frames) != len(want.Frames) || got.LastTick != want.LastTick {
		t.Fatalf("compressed: %d frames to tick %d, plain %d to tick %d", len(got.Frames), got.LastTick, len(want.Frames), want.LastTick)
	}
	t.Logf("kill cam %d bytes, %d compressed (%.1f%%)", len(plain), len(packed), 100*float64(len(packed))/float64(len(plain)))
}
