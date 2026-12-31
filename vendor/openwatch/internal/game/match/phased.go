// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/script/nodes"
)

// PhasedKind and PhasedFromAlliesKind are the bits of a body's filter word (component 26) that say a PhaseOut state holds it out of
// its enemies' reach, and out of its allies' too (a state of type ENEMY_AND_FRIENDLY). Their names are the console build's
// (STUFilterBit PHASED_OUT 0x4, FRIENDLY_PHASED_OUT 0x200000): 176 filters reject the first, Hack's search 0x0B1B n50 among them, and
// the ally searches reject the second (0x006E n14, Guardian Angel). The client reads the state itself nowhere, so it learns it only
// from this word.
const (
	PhasedKind           uint64 = 0x4
	PhasedFromAlliesKind uint64 = 0x200000
	phasedKinds                 = PhasedKind | PhasedFromAlliesKind
)

// phasedKind is the bits the player's body has now, as the last tellPhased found them.
func (p *Player) phasedKind() uint64 {
	if p.phasedBody != p.body {
		return 0 // the body before this one was phased
	}
	return p.phased
}

// tellPhased brings the body's phased bits up to its script's states, once a tick, and sends each client that has the body its new
// word. A client whose create is on its way is owed the word until the create counts as seen.
func (m *Match) tellPhased(p *Player) {
	if !p.hasBody {
		return
	}
	var bits uint64
	if p.bodyScript != nil {
		phased, fromAllies := nodes.PhasedOut(p.bodyScript.Comp, m.deps.Names)
		if phased {
			bits = PhasedKind
		}
		if fromAllies {
			bits |= PhasedFromAlliesKind
		}
	}
	if bits != p.phasedKind() {
		p.phased, p.phasedBody = bits, p.body
		if p.bodyScript != nil && p.bodyScript.World.Filter != 0 {
			p.bodyScript.World.Filter = p.bodyScript.World.Filter&^phasedKinds | bits
		}
		p.phasedOwed = slices.Clone(m.players)
	}
	p.phasedOwed = slices.DeleteFunc(p.phasedOwed, func(viewer *Player) bool {
		if viewer.gone || !viewer.Ready() || (viewer != p && !viewer.seen.has(p.body)) {
			return true // a create to come carries the word
		}
		if viewer == p && !m.clientHasBody(p, p) || viewer != p && !viewer.seen.seen[p.body] {
			return false
		}
		m.sendBodyWordTo(p, viewer)
		return true
	})
}
