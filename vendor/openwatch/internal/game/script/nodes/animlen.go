// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import "openwatch/internal/game/script/graph"

// animLength is how many seconds an Anim state without a duration of its own plays, from the blend-tree sets: the ones
// applied on the component (slots 1..3, set by ApplyBlendSet STUStatescriptStateSetOverrideAnimBlendTreeSet), else the set the entity's own model plays from
// (slot 0, the definition's model component: graph.Store.ModelBlendSet, after LeSqueed's vm-casc-parser commit b1a43d5d, as
// the client's Anim setup RVA 0xCC19A0 asks the animator for its clip's length, RVA 0xCBFE20). The alias is looked up in the
// sets from slot 3 down, the first set that answers it wins, and the set says which clip its tree plays for the alias under the
// state's category (animset.Set.Length): the sets are the install's own 021 assets, read into the graph data
// (graphmap.BlendSets).
//
// HYPOTHESIS: the order of the applied slots. The client looks the alias up through vtable slot +0x20 of the class that
// Animator_factory (0x6666d0) makes, which was not traced. Refuted by a recording in which two applied sets answer one alias
// differently and the state ends with the clip of the lower slot.
func animLength(graphs *graph.Store, slots [4]uint64, alias, category uint64) (float32, bool) {
	if alias == 0 {
		return 0, false
	}
	for slot := 3; slot >= 0; slot-- {
		if slots[slot] == 0 {
			continue
		}
		if seconds, ok := graphs.BlendSet(slots[slot]).Length(alias, category); ok {
			return seconds, true
		}
	}
	return 0, false
}
