// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/guid"
	"openwatch/internal/lobby"
)

// find gives the GUID of the first item of the catalogue that fits, by what the account owns.
func (r *adminRig) find(account string, fits func(u *catalog.Unlock, owned bool) bool) string {
	r.t.Helper()
	collection := r.srv.lobby.Content.Collection
	owned := collection.OwnedSet(r.profile(account))
	for _, u := range collection.Select(content.Filter{}) {
		if fits(u, owned[u.GUID]) {
			return guid.Format(u.GUID)
		}
	}
	r.t.Fatal("the catalogue has no such item")
	return ""
}

// newItem is an item that the account does not own and that brings no partner along.
func (r *adminRig) newItem(account string) string {
	r.t.Helper()
	return r.find(account, func(u *catalog.Unlock, owned bool) bool { return !owned && u.Pair == 0 })
}

func (r *adminRig) owns(account, item string) bool {
	r.t.Helper()
	id, err := guid.Parse(item)
	if err != nil {
		r.t.Fatal(err)
	}
	return r.srv.lobby.Content.Collection.OwnedSet(r.profile(account))[id]
}

func TestAccountGive(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	r.player("Offline")
	item := r.newItem("Alpha")
	var reply itemChange
	text := r.must(&reply, "account.give", "name", "Alpha", "items", item)
	if reply.Changed != 1 || reply.Already != 0 || reply.Announced != 1 || !reply.Online || !slices.Equal(reply.Items, []string{item}) || !r.owns("Alpha", item) {
		t.Errorf("a new item: %s", text)
	}
	reply = itemChange{}
	text = r.must(&reply, "account.give", "name", "Alpha", "items", strings.ToLower(item))
	if reply.Changed != 0 || reply.Already != 1 || strings.Contains(text, "announced") {
		t.Errorf("an owned item: %s", text)
	}
	reply = itemChange{}
	text = r.must(&reply, "account.give", "name", "Offline", "items", item)
	if reply.Changed != 1 || reply.Online || strings.Contains(text, "announced") {
		t.Errorf("a player who is not connected: %s", text)
	}
}

// Catches: a count of items owned before that goes below 0, because the partner of a league skin is given but was not asked for.
func TestAccountGiveCountsThePartnerOfALeagueSkin(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	skin := r.find("Alpha", func(u *catalog.Unlock, owned bool) bool { return !owned && u.Pair != 0 })
	var reply itemChange
	text := r.must(&reply, "account.give", "name", "Alpha", "items", skin)
	if reply.Changed != 2 || reply.Already != 0 || len(reply.Items) != 2 {
		t.Errorf("the reply is %s", text)
	}
}

func TestAccountGiveOfEverythingIsNotAnnounced(t *testing.T) {
	r := newAdminRig(t)
	r.online("Alpha")
	r.edit("Alpha", func(p *accounts.Profile) { p.UnlockAll = false })
	var reply itemChange
	text := r.must(&reply, "account.give", "name", "Alpha", "items", "ALL")
	if reply.Changed <= lobby.MaxAnnounced || strings.Contains(text, `"announced"`) || strings.Contains(text, `"items":`) || !strings.Contains(reply.Message, "400") {
		t.Errorf("the reply is %s", text)
	}
}

func TestAccountTake(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	r.edit("Alpha", func(p *accounts.Profile) { p.UnlockAll = false })
	own := r.profile("Alpha").UnlockedGUIDs()
	starting := r.find("Alpha", func(u *catalog.Unlock, owned bool) bool { return owned && !own[u.GUID] })
	var reply itemChange
	text := r.must(&reply, "account.take", "name", "Alpha", "items", starting)
	if reply.Kept != 1 || reply.Changed != 0 || !r.owns("Alpha", starting) {
		t.Errorf("an item of the starting set: %s", text)
	}
	icon := r.find("Alpha", func(u *catalog.Unlock, owned bool) bool {
		return !owned && u.Pair == 0 && content.KindName(u.Type) == "icon"
	})
	r.must(nil, "account.give", "name", "Alpha", "items", icon)
	id, _ := guid.Parse(icon)
	r.edit("Alpha", func(p *accounts.Profile) { p.IconGUID = accounts.GUID(id) })
	reply = itemChange{}
	text = r.must(&reply, "account.take", "name", "Alpha", "items", icon+","+r.newItem("Alpha"))
	if reply.Changed != 1 || reply.Already != 1 || r.owns("Alpha", icon) {
		t.Errorf("a given item and one never owned: %s", text)
	}
	if now := r.profile("Alpha").IconGUID; uint64(now) == id {
		t.Error("the taken icon is still worn")
	}
}

func TestTheItemActsRefuseAWrongChoice(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	r.edit("Alpha", func(p *accounts.Profile) { p.UnlockAll = false })
	collection := r.srv.lobby.Content.Collection
	item := r.find("Alpha", func(u *catalog.Unlock, owned bool) bool {
		return !owned && collection.ListHero(u.GUID) == collection.Heroes[0]
	})
	before := len(r.profile("Alpha").UnlockedGUIDs())
	for _, c := range [][]string{
		{"items", ""}, {"items", " "}, {"items", ","}, {"items", "Pachimari"}, {"items", item + ",0x1234"},
		{"items", item, "hero", guid.Format(collection.Heroes[1])}, {"items", item, "hero", "none"}, {"items", item, "hero", "Nobody"}, {"items", item, "kind", "hat"},
	} {
		for _, act := range []string{"account.give", "account.take"} {
			r.refused(nil, act, append([]string{"name", "Alpha"}, c...)...)
		}
	}
	if after := len(r.profile("Alpha").UnlockedGUIDs()); after != before {
		t.Errorf("%d items after the refusals, before %d", after, before)
	}
	r.must(nil, "account.give", "name", "Alpha", "items", item, "hero", guid.Format(collection.Heroes[0]))
}

func TestItemsListsTheCatalogue(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	r.edit("Alpha", func(p *accounts.Profile) { p.UnlockAll = false })
	var all, mine itemsReply
	r.must(&all, "items")
	listed := 0
	for _, g := range all.Groups {
		for _, k := range g.Kinds {
			listed += len(k.Items)
			if k.Items[0].Owned != nil {
				t.Fatalf("an item of no account's list says who owns it: %+v", k.Items[0])
			}
		}
	}
	if all.Total != listed || listed < 5000 || all.Owned != nil || all.NamesError == "" {
		t.Errorf("total %d, listed %d, owned %v, names error %q", all.Total, listed, all.Owned, all.NamesError)
	}
	if last := all.Groups[len(all.Groups)-1]; last.Hero != "" {
		t.Errorf("the last group is %s, want the account's own list", last.Name)
	}
	r.must(&mine, "items", "account", "Alpha", "hero", "none", "kind", "Icon")
	have := 0
	for _, i := range mine.Groups[0].Kinds[0].Items {
		if *i.Owned {
			have++
		}
	}
	if len(mine.Groups) != 1 || len(mine.Groups[0].Kinds) != 1 || mine.Owned == nil || *mine.Owned != have || have == 0 || have == mine.Total {
		t.Errorf("Alpha's icons: %d groups, owned %v, counted %d of %d", len(mine.Groups), mine.Owned, have, mine.Total)
	}
}

func TestAccountBalance(t *testing.T) {
	r := newAdminRig(t)
	r.player("Alpha")
	r.edit("Alpha", func(p *accounts.Profile) {
		p.Credits, p.CompPoints, p.LeagueTokens, p.Level, p.FrameGUID = 100, math.MaxInt32, 0, 10, 0x1234
	})
	for _, c := range [][]string{
		{}, {"box_type", "golden"}, {"credits", "50", "level", "0"}, {"comp_points", "+1"}, {"league_tokens", "-1"}, {"credits", "x"}, {"level", "10000"},
		{"boxes", "+1001"}, {"boxes", "1001"}, {"boxes", "-1"}, {"credits", "50", "box_type", "cardboard"},
	} {
		r.refused(nil, "account.balance", append([]string{"name", "Alpha"}, c...)...)
	}
	p := r.profile("Alpha")
	if p.Credits != 100 || p.Level != 10 || p.FrameGUID == 0 {
		t.Errorf("a refusal changed the account: credits %d, level %d, frame %v", p.Credits, p.Level, p.FrameGUID)
	}
	var reply struct {
		Level, Credits int
		Boxes          []boxCount
		Online         bool
		Message        string
	}
	r.must(&reply, "account.balance", "name", "Alpha", "credits", "+50", "boxes", "3", "box_type", "Halloween Terror")
	if p := r.profile("Alpha"); p.FrameGUID == 0 {
		t.Error("the frame went although the level is the same")
	}
	if reply.Credits != 150 || len(reply.Boxes) != 1 || reply.Boxes[0].Count != 3 || reply.Boxes[0].Name != "Halloween Terror" {
		t.Errorf("the reply is %+v", reply)
	}
	r.must(&reply, "account.balance", "name", "Alpha", "level", "11", "boxes", "-1", "box_type", strconv.Itoa(reply.Boxes[0].Type))
	if p := r.profile("Alpha"); p.Level != 11 || p.FrameGUID != 0 || p.BoxCount(reply.Boxes[0].Type) != 2 {
		t.Errorf("level %d, frame %v, %d boxes; want 11, none, 2", p.Level, p.FrameGUID, p.BoxCount(reply.Boxes[0].Type))
	}
	r.must(nil, "account.balance", "name", "Alpha", "boxes", "1")
	if n := r.profile("Alpha").BoxCount(0); n != 1 {
		t.Errorf("%d standard boxes, want 1", n)
	}
}
