// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"sort"
	"testing"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/game/stu/stuname"
)

// Catches: an absent m_value of the STUConfigVarFloat a GamePadVibration state holds as its speed (m_timeScalar) mapped to
// the float zero, so the server aborts the state at begin (speed <= 0.004) while the client holds it on. The client's
// loader asks the vibration class's default function for the path hash E75DF5AC ^ 07DD813E<<1 = E8E6F7D0 and it
// writes 1.0. Ashe's weapon graph 0x14FC n187 is such a state (s72: !i9n187 rollbacks on every shot).
func TestAnAbsentVibrationSpeedTakesTheClientsPathDefault(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	if got := schema.PathHash([]uint32{stuname.M_timeScalarHash, stuname.M_value_07DD813EHash}); got != 0xE8E6F7D0 {
		t.Fatalf("path hash %08X", got)
	}
	src := gamedatatest.Source(t)
	var guid uint64
	for _, g := range src.All() {
		if casc.AssetType(g) == 0x01B && g&0xFFFFFFFF == 0x14FC {
			guid = g
		}
	}
	raw, err := src.Open(guid)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := stu.Decode(raw, reg)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := graphmap.NewMapper(reg).Graph(0x14FC, doc)
	if err != nil {
		t.Fatal(err)
	}
	nodes, _ := g["nodes"].([]any)
	if len(nodes) <= 187 {
		t.Fatalf("%d nodes", len(nodes))
	}
	n := nodes[187].(graphmap.Object)
	if n["class"] != "STUStatescriptStateGamePadVibration" {
		t.Fatalf("n187 is %v", n["class"])
	}
	fields, _ := n["fields"].(graphmap.Object)
	speed, _ := fields["m_timeScalar"].(graphmap.Object)
	if speed == nil || speed["$"] != "STUConfigVarFloat" || speed["m_value"] != 1.0 {
		t.Fatalf("n187 speed %v, want STUConfigVarFloat m_value 1", fields["m_timeScalar"])
	}
}

// Catches: a do-not-react entry's absent death flag read as false, as the second decode of the data and the second reading
// of the graphs read it. 0x1231 n6's one STUDoNotReactDamageTag (tag 0x7E3) holds an STUConfigVarBool with no fields at all
// (field bag -1) as m_alsoIgnoreDeathReacts. The client's loader asks the tag class's default function (:
// 0C9123DDAh;.
func TestAnAbsentDoNotReactDeathFlagTakesTheClientsPathDefault(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	if got := schema.PathHash([]uint32{0xC6A93FA6, stuname.M_value_07DD813EHash}); got != 0xC9123DDA {
		t.Fatalf("path hash %08X", got)
	}
	src := gamedatatest.Source(t)
	var guid uint64
	for _, g := range src.All() {
		if casc.AssetType(g) == 0x01B && g&0xFFFFFFFF == 0x1231 {
			guid = g
		}
	}
	raw, err := src.Open(guid)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := stu.Decode(raw, reg)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := graphmap.NewMapper(reg).Graph(0x1231, doc)
	if err != nil {
		t.Fatal(err)
	}
	var n graphmap.Object
	for _, x := range g["nodes"].([]any) {
		if o := x.(graphmap.Object); o["class"] == "STUStatescriptStateAIHitReactions" {
			n = o
		}
	}
	if n == nil {
		t.Fatal("0x1231 has no hit reactions state")
	}
	tags, _ := n["fields"].(graphmap.Object)["m_globalDoNotReactToDamageTags"].([]any)
	if len(tags) != 1 {
		t.Fatalf("n6 do-not-react tags %v", tags)
	}
	flag, _ := tags[0].(graphmap.Object)["m_alsoIgnoreDeathReacts"].(graphmap.Object)
	if flag == nil || flag["$"] != "STUConfigVarBool" || flag["m_value"] != int64(1) {
		t.Fatalf("n6 m_alsoIgnoreDeathReacts %v, want STUConfigVarBool m_value 1", tags[0])
	}
}

// Catches: a path default given to an instance of another class than the default is for. Volley 0xDA4 n38 holds an STUConfigVarInt with
// no m_value as its range and as its lifetime. The volley's defaults (the floats 200 and 20) are for an STUConfigVarFloat there: its check
// refuses the int, so the client's loader leaves both 0. Read as 1128792064 and 1101004800, the Detonator's blast flew on.
func TestAPathDefaultIsLeftOutForAnotherClass(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	src := gamedatatest.Source(t)
	var guid uint64
	for _, g := range src.All() {
		if casc.AssetType(g) == 0x01B && g&0xFFFFFFFF == 0xDA4 {
			guid = g
		}
	}
	raw, err := src.Open(guid)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := stu.Decode(raw, reg)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := graphmap.NewMapper(reg).Graph(0xDA4, doc)
	if err != nil {
		t.Fatal(err)
	}
	fields, _ := g["nodes"].([]any)[38].(graphmap.Object)["fields"].(graphmap.Object)
	for _, name := range []string{"m_projectileRange", "m_projectileLifetime"} {
		r, _ := fields[name].(graphmap.Object)
		if r == nil || r["$"] != "STUConfigVarInt" || r["m_value"] != 0 {
			t.Errorf("0xDA4 n38 %s %v, want STUConfigVarInt m_value 0", name, fields[name])
		}
	}
}

// Catches: an absent asset reference that an owner's default function sets read as null. The kill feed line 0x0DEA's three
// STUConfigVarGetHeroIcon (items n52, n59, n60) each hold m_portrait is an STUConfigVarIdentifier with no m_identifier. The client's loader asks the
// GetHeroIcon class's default function for the path hash
// 6A1F48DB ^ 4D2DB658<<1 = F044246B and it writes the reference's GUID at +8: the portrait asked is 0x40C9, which every
// hero's m_portraits holds.
func TestAnAbsentPortraitIdTakesTheClientsPathDefault(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	if got := schema.PathHash([]uint32{0x6A1F48DB, 0x4D2DB658}); got != 0xF044246B {
		t.Fatalf("path hash %08X", got)
	}
	src := gamedatatest.Source(t)
	var guid uint64
	for _, g := range src.All() {
		if casc.AssetType(g) == 0x01B && g&0xFFFFFFFF == 0xDEA {
			guid = g
		}
	}
	raw, err := src.Open(guid)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := stu.Decode(raw, reg)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := graphmap.NewMapper(reg).Graph(0xDEA, doc)
	if err != nil {
		t.Fatal(err)
	}
	icons := heroIcons(g)
	if len(icons) != 3 {
		t.Fatalf("0xDEA holds %d STUConfigVarGetHeroIcon, want the feed line's 3 (n52, n59, n60)", len(icons))
	}
	icon := icons[0]
	portrait, _ := icon["m_portrait"].(graphmap.Object)
	if portrait == nil || portrait["$"] != "STUConfigVarIdentifier" || portrait["m_identifier"] != "0x0D800000000040C9" {
		t.Fatalf("0xDEA's first hero icon's portrait %v, want STUConfigVarIdentifier m_identifier 0x0D800000000040C9", icon["m_portrait"])
	}
}

// heroIcons are the STUConfigVarGetHeroIcon instances anywhere in a mapped graph, in walk order.
func heroIcons(x any) []graphmap.Object {
	var out []graphmap.Object
	switch v := x.(type) {
	case graphmap.Object:
		if v["$"] == "STUConfigVarGetHeroIcon" {
			out = append(out, v)
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, heroIcons(v[k])...)
		}
	case []any:
		for _, e := range v {
			out = append(out, heroIcons(e)...)
		}
	}
	return out
}
