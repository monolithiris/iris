// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/gamehost"
)

// An admin hero bot (SpawnBot, the lobby's `bot` command) is a Player of the match, so its body carries PlayerKind (kindBits) like a
// player's, in the word the server's searches read and in the word the clients are sent; Echo's Duplicate searches for kind 0x40000
// (0x19EB n23, n27, n217, n219) therefore find it, and Adaptability can be tested on bots. Only the training bots (m.bots, the range's
// and a mission's) lack the bit. This guards against a change that drops the bit from hero bots, which would leave Echo nothing to copy.
func TestEchoDuplicateSearchesFindAnAdminHeroBot(t *testing.T) {
	a := newBenchWith(t, practice([2]int{1, 0}), serverOnly(nil))
	a.m.bots = nil
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroEcho)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil { // the open floor out of the spawn room (botPressBench)
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	info, err := a.m.SpawnBot(p, guidname.HeroReaper, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &[3]float64{52, 1, 20}}})
	if err != nil {
		t.Fatal(err)
	}
	var b *Player
	for _, x := range a.m.heroBots() {
		if x.entity == info.Entity {
			b = x
		}
	}
	for i := 0; i < 10*62 && b != nil && !b.hasBody; i++ {
		a.step()
	}
	if b == nil || !b.hasBody {
		t.Fatal("the bot has no body")
	}
	a.play(p, 0, 1)
	if facts, ok := a.m.filterFacts(p, b.body); !ok || facts.Word&PlayerKind == 0 {
		t.Errorf("the bot's filter word %#x lacks PlayerKind", facts.Word)
	}
	for _, w := range word26(a.m.bodyComponents(b, p.teamBits())) {
		if w&PlayerKind == 0 {
			t.Errorf("the bot's body word sent to the clients %#x lacks PlayerKind", w)
		}
	}
	instances := p.bodyScript.Comp.Instances()
	if len(instances) == 0 {
		t.Fatal("Echo's body runs no graph")
	}
	w := searchWorld{a.m}
	for _, pos := range []int{23, 27, 217, 219} {
		fields := data.Object{}
		for k, v := range a.m.deps.Graphs.Graph(0x19EB).Node(pos).Fields {
			fields[k] = v
		}
		// the filter alone is asked: every body within 40 m, no cone, no sight line (as TestAPlayerKindSearch...)
		fields[stuname.M_coneWidthInDegrees], fields[stuname.M_lineOfSightRequired], fields["m_radius"] = nil, false, float64(40)
		if found := query.Search(w, fields, query.InstanceAsker(w, instances[0])); !slices.Contains(found, b.body) {
			t.Errorf("0x19EB n%d does not find the bot (found %v)", pos, found)
		}
	}
}
