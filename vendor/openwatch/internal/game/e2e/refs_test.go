// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"sync"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stockcheck"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

var (
	fileTypesOnce sync.Once
	fileTypes     map[uint64]bool
	residency     *stockcheck.Residency
)

// checkRefs holds every game's creates and updates to stockcheck.Refs: a component "id" field holding a GUID of a type the
// install has assets of names one it holds (res_get gives NULL otherwise, and readers like
// go on unchecked: kr2's crash) and one field carries one type; a component "entity" field names 0, 0xFFFFFFFF
// or an entity the game was sent a create of and no destroy since. The game structs the game is sent (20300, 20301) give
// the setup's ruleset, which component 114 field 2 may name without being resident (stockcheck.Refs: the client looks it
// up unchecked only when the two differ). Statescript vars are checked offline on golden recordings
// (stockcheck.Refs.Asset/Entity), not here: the run keeps chunks as bits.
func (rep *report) checkRefs(defs *definitions) *rule {
	r := &rule{name: "reference_resolves", client: "every asset GUID a component field sends exists in the install (types with assets only) and matches the type the field carried before, and every entity field names an entity currently live on the client (stockcheck.Refs)"}
	fileTypesOnce.Do(func() {
		fileTypes = stockcheck.FileTypes(defs.res.All())
	})
	for _, g := range rep.run.games {
		refs := stockcheck.NewRefs(defs.res.Has)
		refs.Files = fileTypes
		refs.Residency, refs.Context = residency, stockcheck.Match // e2e games are matches (resident.go)
		walkRefs(refs, g.name, g.frames)
		for _, n := range refs.Checked {
			r.checked += n
		}
		for _, v := range refs.Violations {
			r.fail("%v", v)
		}
		for _, v := range refs.HeroOnly { // the in-match hero package requester is not read (stockcheck.Residency): unknown
			r.cannot("hero package not picked", "%v", v)
		}
	}
	return r
}

// walkRefs hands one game's frames to refs in the order the client takes them: per frame the reliable messages (the game
// structs' setups), the creates, the components, the destroys.
func walkRefs(refs *stockcheck.Refs, name string, frames []takenFrame) {
	for _, f := range frames {
		for _, m := range f.frame.Reliable {
			switch m.ID {
			case messages.InstanceID:
				refs.GameStruct(jamcodec.MessageAt(m.Value, "+0x80"))
			case messages.GameStructID:
				refs.GameStruct(jamcodec.MessageAt(m.Value, "+0x78"))
			}
		}
		for _, e := range f.frame.Entities {
			if e.Op == world.OpCreate {
				refs.Created(e.Entity)
			}
		}
		for _, e := range f.frame.Entities {
			where := fmt.Sprintf("%s, tick %d, entity %08X", name, f.tick, e.Entity)
			switch {
			case e.Op == world.OpCreate && e.Create != nil:
				refs.Components(where, e.Create.Components)
			case e.Op == world.OpUpdate:
				refs.Components(where, e.Update)
			}
		}
		for _, e := range f.frame.Entities {
			if e.Op == world.OpDestroy {
				refs.Destroyed(e.Entity)
			}
		}
	}
}

// Catches: the end-to-end rule refusing the mode entity's component 114 field 2 when it is the ruleset the game struct's setup
// carries (20301 +0x78 +0x0/+0x0 +0xA8), which the client never resolves unchecked (stockcheck.Refs), or not seeing a setup
// sent in the same frame before the creates. A story ruleset only the front end's queue card package loads: accepted after a
// game struct naming it, in the same frame or an earlier one; refused as not resident with no setup or another setup.
func TestReferenceResolvesHoldsTheModesRulesetToTheSetupSent(t *testing.T) {
	t.Parallel()
	const story, other = guidname.RulesetUprisingStory, guidname.RulesetStory
	res := stockcheck.NewResidency(map[uint64][]uint64{story: {guidname.PackageQueueCards}, other: {guidname.PackageQueueCards}})
	gameStruct := func(ruleset uint64) messages.ReliableIn {
		setup := jamcodec.Message{"+0xA8": ruleset, "+0xB0": uint64(guidname.ModeUprising)}
		return messages.ReliableIn{ID: messages.GameStructID, Value: jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": setup}}}}
	}
	mode := servertest.EntityBlock{Entity: 0x00010001, Op: world.OpCreate, Create: &servertest.Create{
		Components: servertest.Components{114: {1: uint64(guidname.ModeUprising), 2: uint64(story)}},
	}}
	for _, c := range []struct {
		name   string
		frames []takenFrame
		want   int // not_resident violations
	}{
		{"the setup in the create's frame", []takenFrame{{tick: 1, frame: &servertest.WorldFrame{Reliable: []messages.ReliableIn{gameStruct(story)}, Entities: []servertest.EntityBlock{mode}}}}, 0},
		{"the setup a frame before", []takenFrame{{tick: 1, frame: &servertest.WorldFrame{Reliable: []messages.ReliableIn{gameStruct(story)}}}, {tick: 2, frame: &servertest.WorldFrame{Entities: []servertest.EntityBlock{mode}}}}, 0},
		{"no setup", []takenFrame{{tick: 1, frame: &servertest.WorldFrame{Entities: []servertest.EntityBlock{mode}}}}, 1},
		{"another setup's ruleset", []takenFrame{{tick: 1, frame: &servertest.WorldFrame{Reliable: []messages.ReliableIn{gameStruct(other)}, Entities: []servertest.EntityBlock{mode}}}}, 1},
	} {
		refs := stockcheck.NewRefs(func(uint64) bool { return true })
		refs.Residency, refs.Context = res, stockcheck.Match
		walkRefs(refs, c.name, c.frames)
		n := 0
		for _, v := range refs.Violations {
			if v.Type != "not_resident" {
				t.Errorf("%s: %v", c.name, v)
			}
			n++
		}
		if n != c.want {
			t.Errorf("%s: %d not_resident violations (%v), want %d", c.name, n, refs.Violations, c.want)
		}
	}
}
