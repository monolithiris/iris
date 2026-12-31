// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
)

// The Tutorial's Visor bots are tagged 0x249 by their own graph (0xA5B n21, an ApplyTargetTags state the client has no class
// for), and the Visor's scan (0x259 n36) takes only bots with that tag. The client learns the tag only from the bot's component
// 76 (field 0, the tags added to its definition's): the client must be told it, or its own scan finds no bot while the server's
// finds them all, and each scan rolls the Visor's icon back (user playtest 2026-11-03: the Visor icon flashing). Fails without
// Match.queueTargetTags.
func TestTheTutorialsVisorBotsTagIsToldToTheClient(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	w.m.spawnAI(guidname.IdentifierSpawnerTutorialBot172)
	w.idle(1, nil)
	b := w.m.bots[len(w.m.bots)-1]
	if b.Body != guidname.EntityTrainingBot170 {
		t.Fatalf("the spawner made body %X", b.Body)
	}
	if w.m.clientHasEntity(w.p, b.Entity) {
		t.Fatalf("the client has the bot %08X before its create arrived", b.Entity)
	}
	box := w.boxes[w.p]
	before := len(box.entities)
	w.m.queueTargetTags(w.p)
	if len(box.entities) != before {
		t.Fatalf("%d component 76 updates for entities the client does not have", len(box.entities)-before)
	}
	w.p.seen.add(b.Entity, true) // its create arrived (RemoteMovements marks it so a tick after the create)
	w.m.RemoteMovements(w.p)
	told := w.p.tagsTold[b.Entity]
	if !slices.Contains(told, 0x249) {
		t.Fatalf("the client was told the bot's added tags %x, not 0x249 (the server holds %x)", told,
			w.m.withHeld(b.Entity, w.m.tagsOf(b.Body)))
	}
	if slices.Contains(told, 0x2ED) || slices.Contains(told, 0x31D) {
		t.Fatalf("the told tags %x repeat the definition's own (0x2ED, 0x31D)", told)
	}
	delete(w.p.tagsTold, b.Entity)
	before = len(box.entities)
	w.m.queueTargetTags(w.p)
	updates := box.entities[before:]
	if len(updates) == 0 {
		t.Fatal("no component 76 update once the told tags are forgotten")
	}
	for _, u := range updates {
		if _, err := u.Build(1); err != nil {
			t.Fatalf("the update of %08X does not build: %v", u.Entity, err)
		}
	}
}

// withHeld keeps its list between asks: each add and take-back of a tag is seen at the next ask, a list once given does not
// change, and a body's own tags changing (another hero) are seen too.
func TestHeldTagsFollowEveryChange(t *testing.T) {
	t.Parallel()
	const entity = 7
	m := &Match{}
	router := tagRouter{m}
	own := []uint64{5, 3}
	if got := m.withHeld(entity, own); !slices.Equal(got, own) {
		t.Fatalf("nothing held: %x", got)
	}
	router.AddTags(entity, []uint64{9, 1, 3})
	first := m.withHeld(entity, own)
	if !slices.Equal(first, []uint64{5, 3, 1, 9}) {
		t.Fatalf("held 9, 1 and an own 3: %x", first)
	}
	router.AddTags(entity, []uint64{4})
	if got := m.withHeld(entity, own); !slices.Equal(got, []uint64{5, 3, 1, 4, 9}) {
		t.Fatalf("held 4 too: %x", got)
	}
	if !slices.Equal(first, []uint64{5, 3, 1, 9}) {
		t.Fatalf("the list given earlier changed: %x", first)
	}
	router.RemoveTags(entity, []uint64{9, 1, 3, 4})
	if got := m.withHeld(entity, own); !slices.Equal(got, own) {
		t.Fatalf("all taken back: %x", got)
	}
	router.AddTags(entity, []uint64{1})
	m.withHeld(entity, own)
	if got := m.withHeld(entity, []uint64{8}); !slices.Equal(got, []uint64{8, 1}) {
		t.Fatalf("other own tags: %x", got)
	}
}

// What the viewers' records share in a round (Match.frameRound: shownTags, shownObject, shownMade) is worked out again after a leave
// between two clients' frames, and for a viewer asked twice with no Update between; a tag held in between reaches the next viewer.
// Catches: the round not begun again, so the next viewer got the tags as the first viewer's records found them.
func TestSharedRecordsFollowALeaveAndAViewerAskedAgain(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 3, nil)
	viewer, other, leaver := ps[0], ps[1], ps[2]
	entity := viewer.body
	if a.m.held == nil {
		a.m.held = heldTags{}
	}
	a.m.held[entity] = map[uint64]int{0x7771: 1}
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(1)
	if definition, ok := a.m.tagDefinition(entity); !ok || !a.m.carriesTagComponent(definition) || !a.m.clientHasEntity(other, entity) {
		t.Skip("the hero's body has no component 76, or the other client has no body")
	}
	a.m.RemoteMovements(viewer) // the round's first viewer: the tags as they are now
	a.m.held[entity][0x7772] = 1
	a.m.Leave(leaver, "left")
	a.m.RemoteMovements(other)
	if told := other.tagsTold[entity]; !slices.Contains(told, 0x7772) {
		t.Fatalf("after a leave the next viewer was told %x, not the tag held before it", told)
	}
	a.m.held[entity][0x7773] = 1
	a.m.RemoteMovements(other) // asked again with no Update between
	if told := other.tagsTold[entity]; !slices.Contains(told, 0x7773) {
		t.Fatalf("a viewer asked again was told %x, not the tag held since", told)
	}
}

// Every body a player had keeps its held tags (its retired graph ends no state, and a body id comes round again after 255), but a
// frame round walks only the living entities' (shownHeld): the updates are those of a walk of every entity ever held, also for a
// gone body the client still has. Catches: every entity ever held sorted and walked for each viewer, a cost that grew with
// each death all match long.
func TestHeldTagsOfGoneBodiesAreKeptButNotWalked(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 4, nil)
	viewer := ps[0]
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	gone := ps[1].body
	for k := range 9 {
		a.m.combat.Kill(ps[1+k%3], ps[0])
		a.run(5)
	}
	live := 0
	for entity := range a.m.held {
		if _, ok := a.m.tagDefinition(entity); ok {
			live++
		}
	}
	if len(a.m.held) < live+6 || live > len(ps) {
		t.Fatalf("%d entities held, %d of them living: the bench made no new bodies", len(a.m.held), live)
	}
	if definition, ok := a.m.tagDefinition(viewer.body); !ok || !a.m.carriesTagComponent(definition) {
		t.Skip("the hero's body has no component 76")
	}
	tagRouter{a.m}.AddTags(ps[1].body, []uint64{0x7771}) // a living body's tag, told once
	tagRouter{a.m}.AddTags(gone, []uint64{0x7772})       // a gone body's, its destroy not yet arrived
	viewer.seen.add(gone, true)
	walked := func() []uint32 { // queueTargetTags as every entity ever held was walked
		var out []uint32
		for _, entity := range slices.Sorted(maps.Keys(a.m.held)) {
			definition, ok := a.m.tagDefinition(entity)
			if !ok || !a.m.carriesTagComponent(definition) || !a.m.clientHasEntity(viewer, entity) {
				continue
			}
			added := a.m.addedTags(entity, definition)
			if told, was := viewer.tagsTold[entity]; !slices.Equal(added, told) || !was && len(added) != 0 {
				out = append(out, entity)
			}
		}
		return out
	}
	want := walked()
	a.m.frameRound++
	var got []uint32
	box := a.boxes[viewer]
	before := len(box.entities)
	a.m.queueTargetTags(viewer)
	for _, u := range box.entities[before:] {
		got = append(got, u.Entity)
	}
	if !slices.Equal(got, want) || !slices.Contains(got, ps[1].body) {
		t.Fatalf("updates of %x, a walk of every entity held gives %x", got, want)
	}
	if len(a.m.heldOrder) != live {
		t.Fatalf("a round walked %d held entities, %d of the %d held live", len(a.m.heldOrder), live, len(a.m.held))
	}
}

// A search a player's body runs in his command finds the others where his client drew them for it, as the client's scan does
// inside its rewind scope: the candidates of Match.searchTargets stand where the hit test rewinds
// them (combat.SeenShift), not at their present places. Catches: the candidates taken at their present places while the Visor's
// direction and the hit test use the drawn ones (p110_tuult's open item), so a strafing bot the client locked was not the
// server's pick.
func TestAPlayersSearchInHisCommandFindsTheOthersWhereHisClientDrewThem(t *testing.T) {
	t.Parallel()
	w := walkBench(t)
	w.m.spawnAI(guidname.IdentifierSpawnerTutorialBot172)
	w.idle(1, nil)
	b := w.m.bots[len(w.m.bots)-1]
	for range 10 { // the bot strafes 0.2 m a tick
		b.Position[0] += 0.2
		w.send(0, 0, 0, 0, 0)
	}
	now := b.Position
	drawn := float64(w.m.tick) - 6 // six ticks behind
	shift, ok := w.m.combat.SeenShift(nil, b.Entity, drawn)
	if !ok || shift[0] > -0.5 {
		t.Fatalf("the bot's rewind six ticks back is %v (kept %v), want a metre or so behind", shift, ok)
	}
	find := func() (query.Facts, bool) {
		for _, f := range (searchWorld{w.m}).Candidates() {
			if f.Entity == b.Entity {
				return f, true
			}
		}
		return query.Facts{}, false
	}
	var seen query.Facts
	var found bool
	w.p.EvaluateAsSeen(drawn, func() { seen, found = find() })
	if !found {
		t.Fatal("the bot is no candidate")
	}
	if want := now[0] + shift[0]; math.Abs(seen.Position[0]-want) > 1e-6 {
		t.Fatalf("a candidate in the view drawn six ticks back stands at x %.2f, want %.2f where the client drew it (now %.2f)",
			seen.Position[0], want, now[0])
	}
	if present, _ := find(); math.Abs(present.Position[0]-now[0]) > 1e-6 {
		t.Fatalf("outside a view the candidate stands at x %.2f, want its present %.2f", present.Position[0], now[0])
	}
}
