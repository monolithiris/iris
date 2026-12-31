// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package rayfilter is the cast filter assets (class STURayCastType) the graphs' casts name and the client casts with
// when a node names none: which of the map's triangles a cast meets and which entities it counts. The assets come from the
// install, in the graph data's "rayFilters" section (stu/graphmap rayfilters.go, graph.Store.RayFilters), with the ray-cast
// receivers that answer for an entity the filter leaves undecided ("rayReceivers", receivers.go).
//
// The client's rule for an entity: the broad phase offers the
// entities whose scene-flag word (component 1, +0x270) shares a bit with the asset's word m_includeMask; then the asset's
// entries run in order: an entry whose test A holds on the scene flags ((A &
// flags) != 0 and (B & flags) == 0) gives its held result when its test B holds on the word of the entity's component 0x8D
// ((M10 == 0 or M10 & word != 0) and M18 & word == 0), else its other result; the first result that is not 2 decides: 0 the
// entity counts, 1 the cast ignores it. When none decides the entity's receiver answers (Receivers.Result).
//
// After commit c6a7e5c6 (internal/game/rayfilter), read from the graph data in place of a shipped
// table.
package rayfilter

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// Entry is one entity rule of a filter asset.
type Entry struct {
	A    uint64 `json:"a"`
	B    uint64 `json:"b"`
	M10  uint64 `json:"m10"`
	M18  uint64 `json:"m18"`
	Held int    `json:"held"`
	Else int    `json:"else"`
}

// The results of an entry (STURayCastGameplayFilterResult, default Next).
const (
	Counts  = 0
	Ignores = 1
	Next    = 2
)

// Filter is one filter asset.
type Filter struct {
	// Layers is m_excludeMask: a word the client's cast copies into its query beside the entity word,
	// not the triangles' category (some assets hold 0x0FFFFFFF, wider than a triangle's u16 mask). Not applied.
	Layers uint64
	// Category is m_category (+0x35) folded into a u16 by the client's: the cast's category word (the query's
	// +0x1DA), which a map triangle meets when its mask shares a bit with it; nil when the asset
	// leaves the struct out.
	Category *uint16
	// Include is m_collideWith (+0x28) folded the same way: the categories of the
	// proxies the cast pairs with (MeetsShapes); nil when the asset leaves it out.
	Include *uint16
	// Entities is m_includeMask: the scene-flag word of the entities the cast includes.
	Entities uint64
	// Entries are m_gameplayFilters, the entity rules in order.
	Entries []Entry
	// Shapes is m_tankMask (+0x42), which of a met entity's shapes the cast tests; its low two bits go into the query (CODE
	//
	Shapes uint64
}

// The bits of a filter's Shapes.
const (
	// ShapesHitVolumes: the cast tests a met entity's animated hit volumes
	// before its physics proxies; the proxies are tested
	// with or without it, each shape by the pair test. The hit volumes take no include test:
	// keeps a volume by the entity's active-volume word ([entity +0x3E8] or [+0x368], against the volume's qword at
	//) and the query's ignore list alone (gd6), so MeetsShapes meets any entity for it.
	ShapesHitVolumes = 1
	// ShapesAnyScene: the entity callback and the shape walk do not ask the entity's scene-flag bit 48.
	ShapesAnyScene = 2
)

// Proxy is a physics proxy's filter as the client keeps it (the broadphase record's u16 category and mask).
type Proxy struct {
	Category, Mask uint16
}

// Table is the filter assets by GUID. A nil Table holds none.
type Table struct {
	filters map[uint64]Filter
}

// record is a filter asset as the graph data has it: the two flag structs as their thirteen bytes in order.
type record struct {
	Entities uint64   `json:"entities"`
	Layers   uint64   `json:"layers"`
	Shapes   uint64   `json:"shapes"`
	Include  []uint64 `json:"include"`
	Category []uint64 `json:"category"`
	Entries  []Entry  `json:"entries"`
}

// Parse reads the graph data's "rayFilters" section; an empty one is a table that holds no asset.
func Parse(raw []byte) (*Table, error) {
	t := &Table{filters: map[uint64]Filter{}}
	if len(raw) == 0 || string(raw) == "null" {
		return t, nil
	}
	var file map[string]record
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("rayfilter: %w", err)
	}
	for key, r := range file {
		guid, err := strconv.ParseUint(key, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("rayfilter: asset %q: %w", key, err)
		}
		f := Filter{Layers: r.Layers, Entities: r.Entities, Shapes: r.Shapes, Entries: r.Entries}
		if f.Category, err = fold(r.Category); err == nil {
			f.Include, err = fold(r.Include)
		}
		if err != nil {
			return nil, fmt.Errorf("rayfilter: asset %q: %w", key, err)
		}
		t.filters[guid] = f
	}
	return t, nil
}

// fold is the client's fold of a STUDominoFlags struct into a u16: a[6] + 2*(a[8] + 2*(a[0] + 2*(a[9] +
// 2*(a[10] + 4*(a[4] + 2*(a[3] + 2*(a[1] + 2*(a[7] + 2*(a[11] + 2*(a[12] + 2*(a[2] + 2*a[5]))))))))))) over its thirteen
// bytes; nil for a struct the asset leaves out.
func fold(a []uint64) (*uint16, error) {
	if a == nil {
		return nil, nil
	}
	if len(a) != 13 {
		return nil, fmt.Errorf("a flag struct of %d fields, not 13", len(a))
	}
	b := func(i int) uint16 { return uint16(a[i]) }
	v := b(6) + 2*(b(8)+2*(b(0)+2*(b(9)+2*(b(10)+4*(b(4)+2*(b(3)+2*(b(1)+2*(b(7)+2*(b(11)+2*(b(12)+2*(b(2)+2*b(5))))))))))))
	return &v, nil
}

// Filter is the asset's filter; false for an asset the table does not hold.
func (t *Table) Filter(asset uint64) (Filter, bool) {
	if t == nil {
		return Filter{}, false
	}
	f, ok := t.filters[asset]
	return f, ok
}

// Category is the cast category of a filter asset (Filter.Category); false for an asset the table does not hold or one that
// leaves m_category out, whose casts take the caller's default.
func (t *Table) Category(asset uint64) (uint16, bool) {
	f, ok := t.Filter(asset)
	if !ok || f.Category == nil {
		return 0, false
	}
	return *f.Category, true
}

// DefaultFlags is an STUDominoFlags struct (STUDominoFlags) an asset leaves out, folded by the client's: the class
// default sets twelve of its thirteen fields to 1 and 0xB97596D2 (field 5, the top bit) to 0 (CODE, the field-default
// setter, registered with the class; props.go reads the same default for the shape masks).
const DefaultFlags = 0x1FDF

// SweepCategory is the map category of a projectile's world sweep whose volley casts with the asset: the asset's folded
// m_category, the class default (DefaultFlags) when it leaves the struct out or the table does not hold it (the client's
// fallback asset 0x0690000000000001, leaves it out too). CODE: the spawn path stores the volley's cast filter
// (spawn record +0xC8) in the sweep query's +0x58; the per-tick sweep
// looks the asset up and folds its +0x35 into the query's category word +0x1DA.
//
// pj3: the asset's m_excludeMask word (Layers, query filter +0x10 via
// asset +0x20) picks the map hulls the sweep meets: bit 0x04 the detailed hull (triangles with the Shots bit), bit
// 0x10 the team proxy hull (triangles with a team proxy bit). Practice Range rows 20261101-031610/031620/031632 at x 50.1..50.37,
// y 2.4: a 0x1B9F movement face at z ~13.9 before a 0x4C0 Shots face at ~13.3: Pharah's rocket copy (default filter 0x...02,
// layers 0x04) flew through 13.9 to the Shots face; Sombra's beacon copy (variable 8518 = 0x...113/114/112 by team, category 0x1F9F,
// layers 0) turned back at ~13.9 (radius 0.1). The orb row (031632) does not decide: Moira's orb is no volley projectile.
// pj4: CLIENT-ORACLE. Batch
// 20261101-034318 (pj4_batch.lst, server line "matrix: projectile ... at="): Pharah rocket (0x...02 -> 0x40) server 13.338, copy
// last 13.519 (Shots face, through the proxy face); Orisa's Halt! (0CCB n8, 0x...12A layers 0x15 -> 0x58) server 13.912, copy
// moving 0.31 m a frame gone after 14.148 (proxy face, not the Shots face); Orisa's Supercharger (0CF5 n29, 0x...F2 -> 0x18) server
// wall at 49.900,1.024,14.521, copy turned off the same wall side at z ~15.0 (sphere vs point: the server sweeps no radius).
// Symmetra's turret (157E n30) has no client copy; Wrecking Ball's mines (1517) flew over the faces (one dropped at the feet: both).
func (t *Table) SweepCategory(asset uint64) uint16 {
	c, ok := t.Category(asset)
	if !ok {
		c = DefaultFlags
	}
	f, held := t.Filter(asset)
	if !held {
		return c
	}
	return HullCategories(c) & LayerCategories(f.Layers)
}

// ShotsHullBits are the bits the detailed hull's triangles carry in the install's collision chunks, beside or with Shots (0x40):
// the cache keeps only Kept (0x58) of a triangle's mask, but the client's per-triangle test is the full mask against the cast's
// category. FILES (fx1a, every map chunk of collision_keys_174.json parsed with category 0xFFFF): the detailed hull's most common
// masks are 0x4C0 (17.1 M triangles), 0x6C0 (8.9 M), 0x7C0, 0x5C0, 0xC0, 0x3C0, 0x13C0, 0x640, 0x440, 0x240: bits 0x80, 0x100,
// 0x200, 0x400 and 0x1000 beside 0x40. So a category without the Shots bit but with one of these (Torbjorn's turret throw 0x...130:
// m_category 0x1F9F, layers 0x04) still meets the detailed hull (the floor): the stock turret lands on it.
const ShotsHullBits = 0x40 | 0x80 | 0x100 | 0x200 | 0x400 | 0x1000

// HullCategories is the cache categories (Kept) a full cast category meets: the team proxy bits it holds, and Shots when it
// shares a bit with the detailed hull's triangle masks (ShotsHullBits).
func HullCategories(c uint16) uint16 {
	m := c & 0x18
	if c&ShotsHullBits != 0 {
		m |= 0x40
	}
	return m
}

// The hull layers of a filter's Layers word (pj3, CLIENT-ORACLE pj4) and the map categories each lets a sweep or a cast meet.
// The team proxy hull is bit 0x01, not 0x10 (CLIENT-ORACLE, live 2026-12-02): Doomfist's slam ray (0x...2C, layers 0x14) met
// no team proxy face of King's Row's ledge in the client (DLL probe on the ray state: no hit at -96.62,-4.487, where
// the body stood on a proxy face at 6.725, and the detailed face at 6.821 under a proxy face at 6.939), while Halt's
// (0x...12A, layers 0x15) met one (pj4) and the shots' default (layers 0x04) met none (pj3). Sweeps with layers 0x14, CLIENT-ORACLE
// 2026-12-02 (Practice Range pj3 wall, entxf of the client's copies held against the map's hulls, FacesNear): Mei's Blizzard
// (0x...2A) came within 0.011 m of the proxy hull and stopped on the Shots face at z 13.276 (0.003 m), where the server stops it
// (13.275). Orisa's Supercharger (0x...F2, the same layers 0x14) is taken by that measurement: its copies flew 0.6 m off the
// server's path and met neither hull where the two are apart. The sweep meets map faces with its thin ray only: its
// radius stages (record +0x28/+0x2C, +0x30 m_collisionExpandDist_Environment) keep a hit only on an entity accepts.
const (
	LayerShots   = 0x04 // the detailed hull: triangles with the Shots bit (0x40)
	LayerProxies = 0x01 // the team proxy hull: triangles with a team proxy bit (0x08, 0x10)
)

// LayerCategories is the map categories a sweep with these layers meets; a word of 0 leaves no hull out (the beacon's team
// filters 0x...112/113/114, picked by 0C19 n37's SetVar of var 8518 from the target's team, carry layers 0 and category
// 0x1F9F, and the client's beacon copy turned back at the team proxy face, pj3 row 20261101-031610).
func LayerCategories(layers uint64) uint16 {
	if layers == 0 {
		return 0x58
	}
	var m uint16
	if layers&LayerShots != 0 {
		m |= 0x40
	}
	if layers&LayerProxies != 0 {
		m |= 0x18
	}
	return m
}

// Meets reports whether a cast with the asset counts an entity with these scene flags and component 0x8D word. An asset the
// table does not hold (a cast that names none) counts every entity.
func (t *Table) Meets(asset, flags, word uint64) bool { return t.Decide(asset, flags, word) != Ignores }

// Decide is the first decision of a filter asset's entries on an entity with these scene flags and component 0x8D word:
// Counts, Ignores, or Next when none decides (then the entity's receiver answers). An asset the table does not hold leaves
// every entity undecided; one whose entity word shares no bit with the flags ignores the entity (the broad phase does not
// offer it).
func (t *Table) Decide(asset, flags, word uint64) int {
	f, ok := t.Filter(asset)
	if !ok {
		return Next
	}
	if f.Entities&flags == 0 {
		return Ignores
	}
	for _, e := range f.Entries {
		if e.A&flags == 0 || e.B&flags != 0 {
			continue
		}
		result := e.Else
		if (e.M10 == 0 || e.M10&word != 0) && e.M18&word == 0 {
			result = e.Held
		}
		if result != Next {
			return result
		}
	}
	return Next
}

// MeetsShapes reports whether a cast with the asset and the category (the asset's Category, or the caller's default for an
// asset that leaves it out) meets one of an entity's shapes: any entity when the asset tests the hit volumes
// (ShapesHitVolumes), else one of its physics proxies that the client's pair test takes: the proxy's category
// shares a bit with the cast's Include and the cast's category one with the proxy's mask. An asset the table does not hold
// meets every entity.
func (t *Table) MeetsShapes(asset uint64, category uint16, proxies []Proxy) bool {
	return t.MeetsVolumes(asset) || t.MeetsProxies(asset, category, proxies)
}

// MeetsVolumes reports whether a cast with the asset tests a met entity's hit volumes (ShapesHitVolumes).
func (t *Table) MeetsVolumes(asset uint64) bool {
	f, ok := t.Filter(asset)
	return ok && f.Shapes&ShapesHitVolumes != 0
}

// MeetsProxies reports whether a cast with the asset and the category meets one of the physics proxies by the pair test
// (MeetsShapes). An asset the table does not hold meets every proxy.
func (t *Table) MeetsProxies(asset uint64, category uint16, proxies []Proxy) bool {
	f, ok := t.Filter(asset)
	if !ok {
		return true
	}
	include := uint16(0xFFFF) // every asset of the install holds m_collideWith
	if f.Include != nil {
		include = *f.Include
	}
	for _, p := range proxies {
		if p.Category&include != 0 && category&p.Mask != 0 {
			return true
		}
	}
	return false
}
