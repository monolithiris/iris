// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// playedRuns are the run items a client's frames of body hold from update from on, as "graph/nnode" (decoded as the
// client decodes them).
func playedRuns(t *testing.T, a *bench, ups []*world.EntityUpdate, from int, body uint32, hero uint64) []string {
	t.Helper()
	d := &decode.Decoder{Codecs: a.m.deps.Encoder.Codecs, Graphs: a.m.deps.Graphs}
	client, err := d.BodyForHero(hero)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i, u := range ups {
		if u.Entity != body || u.Chunk == nil {
			continue
		}
		raw, _ := u.Chunk.Bytes()
		before := client.Applied
		f, err := client.Apply(raw, u.Chunk.Len())
		if err != nil {
			t.Fatalf("a chunk of %08X: %v", body, err)
		}
		if i < from {
			continue
		}
		for _, run := range f.Runs {
			if run.Frame != 0 && run.Frame <= before {
				continue
			}
			g := client.Instances[run.Instance]
			if gr := a.m.deps.Graphs.Graph(g); gr != nil {
				if n := gr.ByRID(run.Node); n != nil {
					out = append(out, fmt.Sprintf("%X/n%d", g, n.Pos))
				}
			}
		}
	}
	return out
}

// TestTheSprayersOwnClientIsSentItsSpraySound: the spray's sound is the play-effect 0x2CF n8 (a hit; n3 a miss) its state's
// enter follows, which the server runs and the other clients are told to play. The sprayer's client skips that enter when it
// applies the server's record of the state, so it is told too (runtime.Component.ForOwner). Seen 2026-11-12: the
// sprayer heard no spray live, and heard it in his Play of the Game and his replay, whose frames are the other clients' form.
func TestTheSprayersOwnClientIsSentItsSpraySound(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		pitch        int
		owner, other string // the run each client is sent, "" for none
	}{{"a hit", 12000, "2CF/n8", "2CF/n8"}, {"a miss", -12000, "2CF/n3", ""}} {
		s := newSceneTuned(t, [2]int{3, 3}, func(d *Deps) { d.Log = warnLog{t}; d.Collision = floorLibrary(t, practice([2]int{3, 3})) },
			sceneHero{"Alpha", guidname.HeroTracer, 0}, sceneHero{"Bravo", guidname.HeroTracer, 0})
		s.acked = map[*Player]int{}
		alpha, bravo := s.order[0], s.order[1]
		alpha.cosmetics = map[uint64]gamehost.Cosmetics{guidname.HeroTracer: {Sprays: []uint64{0x0250000000000626}}}
		look := actor{alpha, steady(input{pitch: c.pitch})}
		s.drive(0.5, look, actor{bravo, steady(input{})})
		alpha.mover.Pitch = c.pitch
		fa, fb := len(s.a.boxes[alpha].entities), len(s.a.boxes[bravo].entities)
		s.a.m.WheelChoice(alpha, jamcodec.Message{"+0x78": comms.SprayRing[0], "+0x80": false, "+0x84": jamcodec.Message{"+0x0": uint32(0)}})
		s.drive(1.5, look, actor{bravo, steady(input{})})
		owner := playedRuns(t, s.a, s.a.boxes[alpha].entities, fa, alpha.body, guidname.HeroTracer)
		other := playedRuns(t, s.a, s.a.boxes[bravo].entities, fb, alpha.body, guidname.HeroTracer)
		for _, w := range []struct {
			who  string
			runs []string
			want string
		}{{"the sprayer's client", owner, c.owner}, {"the other client", other, c.other}} {
			sound := slices.ContainsFunc(w.runs, func(r string) bool { return r == "2CF/n8" || r == "2CF/n3" })
			if w.want == "" && sound || w.want != "" && !slices.Contains(w.runs, w.want) {
				t.Errorf("%s: %s was sent runs %v, want %q", c.name, w.who, w.runs, w.want)
			}
		}
	}
}
