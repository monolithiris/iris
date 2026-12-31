// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package animset

import (
	"math"
	"slices"
)

// Tagged is an entry of a set's tagged alias table (m_metadataItems, STUAnimBlendTree_CompiledMetadata, 0x48 bytes), the table the bot animation query of
// the client's animation component walks at the set's +0x118: an alias with
// exact tags (an id and a category word each) and range tags (an id and a range of 1/64 units each). MEASURED (Trooper's set
// 0x79C, 117 entries, 2026-11-06): the exact ids lead with the request's identifier (9567, 1980, 13294..) and then name the
// query's parameters (9701 9702 9692, 13458, 10644); the range ids (9689 9619 13473, 2913 13459, 10645 10762 10763 13634).
type Tagged struct {
	Alias    uint64   // m_animAliasGUID (+0x40)
	ExactIDs []uint32 // m_categoryIds (+0x10)
	Words    []uint32 // m_packedCategoryData (+0x30): a category word per exact id (low 31 bits under the category type; bit 31 exact), 0 any
	RangeIDs []uint32 // m_rangeIds (+0x00)
	Ranges   []uint32 // m_packedRangeData (+0x20): per range id two int16 in 1/64 units, the low word one end, the high word the other
}

// Exact is a tag a query asks for: the id an entry must carry and, when not 0, the category its word must count as.
type Exact struct {
	ID    uint32
	Value uint64
}

// Within is a range tag a query asks for: when an entry carries the id, the value must fall in its range.
type Within struct {
	ID uint32
	X  float32
}

// Query is the entries of the set's tagged table that answer the tags, in the table's order: an entry with no
// exact id when the query asks some is left out; each exact id must be among the entry's, and when the query gives a value
// and the entry's word names a category, the value must count as it; a range
// id the entry carries must hold the value, one it does not carry asks nothing.
func (s *Set) Query(exact []Exact, within []Within) []*Tagged {
	if s == nil {
		return nil
	}
	var out []*Tagged
	for k := range s.Tagged {
		e := &s.Tagged[k]
		if len(exact) > 0 && len(e.ExactIDs) == 0 {
			continue
		}
		ok := true
		for _, q := range exact {
			i := slices.Index(e.ExactIDs, q.ID)
			if i < 0 {
				ok = false
				break
			}
			if w := e.word(i); q.Value != 0 && w&0x7FFFFFFF != 0 && !s.countsAs(q.Value, categoryGUID(w), int32(w) < 0) {
				ok = false
				break
			}
		}
		for _, q := range within {
			if !ok {
				break
			}
			if i := slices.Index(e.RangeIDs, q.ID); i >= 0 {
				ok = inRange(e.rangeAt(i), q.X)
			}
		}
		if ok {
			out = append(out, e)
		}
	}
	return out
}

// Category is the category an entry's exact tag names (its word under the category type), 0 for none or no such tag.
func (e *Tagged) Category(id uint32) uint64 {
	if i := slices.Index(e.ExactIDs, id); i >= 0 {
		return categoryGUID(e.word(i))
	}
	return 0
}

// ExactScore is how well an entry's exact tag fits a category: 64 for the very category (or none for none), 4
// for a tag that names none, 0 for an exact tag that differs or a missing tag, else 64 less 4 per step from the asked category
// up its m_cachedParentIds list to the tag's.
func (s *Set) ExactScore(e *Tagged, id uint32, value uint64) int {
	i := slices.Index(e.ExactIDs, id)
	if i < 0 {
		return 0
	}
	w := e.word(i)
	c := categoryGUID(w)
	if c == value {
		return 64
	}
	if c == 0 {
		return 4
	}
	if int32(w) < 0 || value>>52 != categoryType {
		return 0
	}
	d := -1
	for k, p := range s.Parents[value] {
		if uint32(p) == uint32(c) {
			d = k + 1
			break
		}
	}
	if d < 0 {
		return 0
	}
	return max(64-4*d, 0)
}

// RangeScore is how near the middle of an entry's range tag a value is: 0 without the tag or outside it, 32 for
// a range given high end first, else 64 at the middle down to 1 at an end (64 - round(63 * distance / half width), clamped).
func (s *Set) RangeScore(e *Tagged, id uint32, x float32) int {
	i := slices.Index(e.RangeIDs, id)
	if i < 0 {
		return 0
	}
	r := e.rangeAt(i)
	if !inRange(r, x) {
		return 0
	}
	a, b := int16(r), int16(r>>16)
	if a > b {
		return 32
	}
	lo := float32(a) * 0.015625
	half := (float32(b)*0.015625 - lo) * 0.5
	d := float32(math.Abs(float64(x-(half+lo)))) / half
	if d != d || d > 1 { // 0/0 and x/0 read as the far end (fminf with 1)
		d = 1
	}
	d = max(d, 0)
	v := d * 63
	if v >= 0 {
		v += 0.5
	} else {
		v -= 0.5
	}
	return 64 - int(v)
}

// inRange says a value is in a range of two int16: between
// them when the low word is not above the high one, else at or above the low word or at or below the high one.
func inRange(r uint32, x float32) bool {
	v := int16(int32(min(max(x*64, -32767.5), 32767.5)))
	lo, hi := int16(r), int16(r>>16)
	if lo <= hi {
		return lo <= v && v <= hi
	}
	return v >= lo || v <= hi
}

func (e *Tagged) word(i int) uint32 {
	if i < len(e.Words) {
		return e.Words[i]
	}
	return 0
}

func (e *Tagged) rangeAt(i int) uint32 {
	if i < len(e.Ranges) {
		return e.Ranges[i]
	}
	return 0
}
