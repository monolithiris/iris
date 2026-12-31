// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// The hold of a unit's arrival (DATA, graph 0xF68, the ecology's m_defaultBodySpawnPerformanceGraph and an initial graph of
// the bodies 0x1E7D, 0x1EBB, 0x1EBD, 0x2279): its entry n0 takes 0x817 (.465 the performance into #10633, .46C the clip into
// #10161); n38 sets #13634 = 0; n8 (STUStatescriptActionFindAnimation, playBotAnimation) finds the clip and writes its length
// m_out_AnimDuration into #215 and its entry's metadata 0x2A0A into #10762, 0x2A0B into #10763 and 0x3542 into #13634
// (m_out_Metadata[2]); n43 begins n37, a StateWait of #215 + #13634 whose subgraph keeps the AI off (n4: global #888 = 1) and
// plays the clip (n36 -> n2, or n42 -> n40 for #13634 then n41); n37's begin starts n21 (SetMoverPosition for #10762) and n16
// (PhaseOut for #10763); its end aborts them and sends 0x9BE (n28), which the drop graph 0x13B4 takes (n5). Second reading
// agrees on every write of the graph.
const arrivalHoldTag = 0x3542

// ArrivalHold is how long 0xF68's n37 holds a unit that arrives with the alias for the performance (the spawn group) in the
// blend set: the clip's length under its entry's category plus the entry's metadata 0x3542, 0 for an entry that has none (n38).
// False when the set has no clip for the alias.
func ArrivalHold(graphs *graph.Store, set, group, alias uint64) (float64, bool) {
	s := graphs.BlendSet(set)
	if s == nil || alias == 0 {
		return 0, false
	}
	var entry *animset.Tagged
	for i := range s.Tagged {
		if e := &s.Tagged[i]; e.Alias == alias && slices.Contains(e.ExactIDs, uint32(group)) {
			entry = e
			break
		}
	}
	category := uint64(0)
	if entry != nil {
		category = entry.Category(botAnimCategoryTag)
	}
	clip, ok := s.ClipAt(alias, category, nil)
	if !ok {
		return 0, false
	}
	hold := float64(s.Seconds[clip])
	if entry != nil {
		if v, ok := botAnimTagValue(entry, arrivalHoldTag); ok {
			hold += expr.Float(v)
		}
	}
	return hold, true
}
