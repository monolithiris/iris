// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata

import (
	"encoding/binary"
	"fmt"
	"math"

	"openwatch/internal/catalog"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/game/stu/stuname"
)

// SeasonRecord reads the season record of a competitive card from the install: the one the competitive state (message 36300, +0x98)
// sends for the card. The card's asset (file type 0C7, STURulesetQueue) holds it in m_rankedData, an STUExtendedRankData, which is
// a kind of STURankedData. It is false for a card the install does not have or that has no such record.
//
// MEASURED 2026-10-18: for all 73 cards of data/lobby_seasons_174.json, a recorded 36300, the 1.74 install gives the same names,
// dates, tiers, rewards, id lists, ids, numbers and flag. The asset has no map pool (+0xD8), so Maps stays empty.
func (s *Source) SeasonRecord(reg *schema.Registry, card uint64) (catalog.SeasonCard, bool, error) {
	if !s.Has(card) {
		return catalog.SeasonCard{}, false, nil
	}
	raw, err := s.Open(card)
	if err != nil {
		return catalog.SeasonCard{}, false, err
	}
	doc, err := stu.Decode(raw, reg)
	if err != nil {
		return catalog.SeasonCard{}, false, err
	}
	if len(doc.Instances) == 0 {
		return catalog.SeasonCard{}, false, nil
	}
	record, _ := doc.Instances[0].Fields[stuname.M_rankedDataHash].(*stu.Instance)
	if record == nil || record.Class == nil {
		return catalog.SeasonCard{}, false, nil
	}
	r := seasonReader{reg}
	out := catalog.SeasonCard{
		Card:        card,
		Name:        seasonRef(record.Fields[stuname.M_seasonTitleHash]),
		Description: seasonRef(record.Fields[stuname.M_seasonNameHash]),
		Lists:       map[uint32][]uint64{},
		IDs:         map[uint32]uint64{},
		Numbers:     map[uint32]int{},
		Flags:       map[uint32]bool{},
	}
	for i, hash := range [...]uint32{stuname.M_seasonStartHash, stuname.M_heroicStartHash, stuname.M_matchesEndHash, stuname.M_seasonEndHash} {
		if out.Dates[i], err = seasonDate(record.Fields[hash]); err != nil {
			return out, false, fmt.Errorf("card %016X: %w", card, err)
		}
	}
	tiers, _ := record.Fields[stuname.M_seasonEndUnlocksHash].([]any)
	for _, item := range tiers {
		tier, _ := item.(*stu.Instance)
		if tier == nil {
			continue
		}
		out.Tiers = append(out.Tiers, catalog.SeasonTier{
			Unlocks: seasonUnlocks(tier.Fields[stuname.M_unlocksHash]),
			Low:     r.number(tier, stuname.M_minLevelHash),
			High:    r.number(tier, stuname.M_maxLevelHash),
		})
	}
	out.Lists[0x50] = seasonUnlocks(record.Fields[stuname.M_placementFinishedUnlocksHash]) // the competitor icon and spray
	out.Lists[0x68] = seasonUnlocks(record.Fields[stuname.M_heroicUnlocksHash])            // the Top 500 icon and spray
	out.Lists[0x80] = seasonRefs(record.Fields[stuname.M_newHeroesHash])
	out.Lists[0x98] = seasonRefs(record.Fields[stuname.M_newMapsHash])
	out.Lists[0xC0] = seasonRefs(record.Fields[stuname.M_denylistedAssetsHash])
	if image := seasonRef(record.Fields[stuname.M_dialogImageHash]); image != 0 {
		out.IDs[0xB0] = image
	}
	if image := seasonRef(record.Fields[stuname.M_cardImageHash]); image != 0 {
		out.IDs[0xB8] = image
	}
	out.Numbers[0x110] = r.number(record, stuname.M_requiredGameCountForHeroicHash)
	out.Numbers[0x114] = r.number(record, stuname.M_placementGameCountHash)
	out.Flags[0x11C] = r.number(record, stuname.M_heroicRequiresSMSProtectHash) != 0
	return out, true, nil
}

type seasonReader struct{ reg *schema.Registry }

// number is a whole number of an instance. An asset leaves out a field that has its class's default, so that is what a missing
// one reads as.
func (r seasonReader) number(inst *stu.Instance, hash uint32) int {
	value := inst.Fields[hash]
	if value == nil && inst.Class != nil {
		field, _ := r.reg.Field(inst.Class, hash)
		if n, ok := field.Default.(float64); ok && n == math.Trunc(n) {
			return int(n)
		}
	}
	switch n := value.(type) {
	case uint64:
		return int(int64(n))
	case int64:
		return int(n)
	}
	return 0
}

// seasonRef is the GUID of an asset reference, 0 for anything else.
func seasonRef(value any) uint64 {
	ref, _ := value.(stu.AssetRef)
	return ref.GUID
}

func seasonRefs(value any) []uint64 {
	var out []uint64
	list, _ := value.([]any)
	for _, item := range list {
		if ref, ok := item.(stu.AssetRef); ok {
			out = append(out, ref.GUID)
		}
	}
	return out
}

// seasonUnlocks are the unlocks an STUUnlocks lists.
func seasonUnlocks(value any) []uint64 {
	unlocks, _ := value.(*stu.Instance)
	if unlocks == nil {
		return nil
	}
	return seasonRefs(unlocks.Fields[stuname.M_unlocksHash])
}

// seasonDate is a date field in Unix seconds. A field that is not there reads as the packed date 0.
func seasonDate(value any) (int64, error) {
	var packed uint64
	if date, ok := value.(stu.Struct); ok {
		if len(date.Raw) != 8 {
			return 0, fmt.Errorf("a date of %d bytes", len(date.Raw))
		}
		packed = binary.LittleEndian.Uint64(date.Raw)
	}
	return catalog.DateSeconds(packed), nil
}
