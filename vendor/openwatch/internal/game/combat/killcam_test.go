// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"io"
	"testing"

	"openwatch/internal/game/reel"
	"openwatch/internal/jamcodec"
	"openwatch/internal/logx"
)

// victimLink is a combatant whose connection notes what it is sent, in order.
type victimLink struct {
	*told
	order  []string
	ids    []uint32
	values []jamcodec.Message
	pieces [][]byte
}

func (v *victimLink) QueueReliable(id uint32, m jamcodec.Message) {
	v.order, v.ids, v.values = append(v.order, "msg"), append(v.ids, id), append(v.values, m)
}
func (v *victimLink) QueuePiece(b []byte, _ bool) {
	v.order, v.pieces = append(v.order, "piece"), append(v.pieces, b)
}

// A kill with a reel maker sends the victim's link 25010 (kind 1), every piece, then 25011 naming the killer's body; the
// maker is asked for the death script's length (min(10.5, 0.7 respawn)). Without a maker nothing is sent.
func TestAKillSendsTheVictimTheKillCamReel(t *testing.T) {
	t.Parallel()
	killer := newTold(0, 0x101)
	victim := &victimLink{told: newTold(1, 0x202)}
	reelBytes := make([]byte, 2*reel.PieceMax+10)
	var asked float64
	c := &Combat{cfg: Config{Log: logx.New(io.Discard), KillCamReel: func(k, _ Combatant, seconds float64) ([]byte, int32) {
		asked = seconds
		return reelBytes, 3
	}}}
	c.killCam(killer, victim, 7)
	want := []string{"msg", "piece", "piece", "piece", "msg"}
	if len(victim.order) != len(want) {
		t.Fatalf("sent %v, want %v", victim.order, want)
	}
	for i := range want {
		if victim.order[i] != want[i] {
			t.Fatalf("sent %v, want %v", victim.order, want)
		}
	}
	if victim.ids[0] != reel.AnnouncementID || victim.ids[1] != reel.ViewpointID || asked != 7 {
		t.Fatalf("messages %v, length asked %v", victim.ids, asked)
	}
	if a := victim.values[0]; a["+0x94"] != int64(reel.KindKillCam) || a["+0x98"] != int64(3) || a["+0x8C"] != int64(3) {
		t.Fatalf("announcement %v", a)
	}
	if got, err := reel.Assemble(len(reelBytes), 3, victim.pieces); err != nil || len(got) != len(reelBytes) {
		t.Fatalf("pieces: %v", err)
	}
	// the killer's player entity and name, not its body
	if e := victim.values[1]["+0x78"].(jamcodec.Message)["+0x0"]; e != uint64(killer.PlayerEntity()) || e == uint64(0x101) {
		t.Fatalf("viewpoint %v, want the killer's player entity %08X", e, killer.PlayerEntity())
	}
	if n := victim.values[1]["+0x80"]; n != killer.Name() {
		t.Fatalf("viewpoint name %v, want %q", n, killer.Name())
	}
	quiet := &victimLink{told: newTold(2, 0x303)}
	(&Combat{}).killCam(killer, quiet, 10)
	if len(quiet.order) != 0 {
		t.Fatalf("no reel maker, yet sent %v", quiet.order)
	}
}

// Catches: the death script's make replay (0x1CB n2) left without the id of the kill cam, so 0x55E stayed -1 and the client's
// play request had nothing to play; and a reel made at the death, which ends on the kill (nothing sent before n2 now). Not parallel: it turns the package switch on (parallel tests
// run after it).
func TestTheMakeReplayAnswersTheKillCamSentAtTheDeath(t *testing.T) {
	killer := newTold(0, 0x101)
	victim := &victimLink{told: newTold(1, 0x202)}
	c := &Combat{cfg: Config{Log: logx.New(io.Discard), KillCamReel: func(_, _ Combatant, _ float64) ([]byte, int32) { return []byte{1, 2, 3}, 4 }}}
	c.vitals = map[uint32]*Vitals{0x202: {HasDied: true, ByOther: true, camKiller: killer, camVictim: victim}}
	if len(victim.order) != 0 {
		t.Fatalf("sent %v before the make", victim.order)
	}
	if id, ok := c.KillCamReplay(0x202, 7); !ok || id != 4 {
		t.Fatalf("the make replay answers %d %v, want the sent replay 4", id, ok)
	}
	sent := len(victim.order)
	if id, ok := c.KillCamReplay(0x202, 7); !ok || id != 4 || sent == 0 || len(victim.order) != sent {
		t.Fatalf("a second ask answers %d %v and sent %d after %d: one reel a death", id, ok, len(victim.order), sent)
	}
	if c.SkipsKillCam(0x202) {
		t.Fatal("a kill by another with replays on skips the kill cam")
	}
	c.vitals[0x303] = &Vitals{HasDied: true}
	if _, ok := c.KillCamReplay(0x303, 7); ok || !c.SkipsKillCam(0x303) {
		t.Fatal("a death by the victim alone has a replay or takes the kill cam")
	}
}
