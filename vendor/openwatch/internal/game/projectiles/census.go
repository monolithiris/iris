// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
)

// Form is what the owner's client expects of a volley's projectile, read from the volley's data by the client's own rules
// (Classify), after commit c6a7e5c6 (projectiles/census.go).
type Form int

// The forms.
const (
	// FormNone: the volley names no projectile entity.
	FormNone Form = iota
	// FormLeased: the client predicts the volley (m_localPrediction, sync 1): it makes the entity under an id of a lease block of its
	// body and destroys it a few ticks later unless the server creates that id.
	FormLeased
	// FormLocal: sync SHOTS_ONLY or NONE: the client makes the entity itself, under a small local id, and needs no server
	// record for it.
	FormLocal
	// FormServer: sync 1 and not predicted: the owner's client never runs the volley, so the server's own entity and shot
	// record are all that is drawn, for the owner like any other client (Shot.Local).
	FormServer
)

// Volley is one projectile volley as the client reads it.
type Volley struct {
	// Definitions are the projectile definitions the volley names (a constant, the sides of a condition, the class default
	// of a nameless one), in key order; Named is false when the data stores none and the class default stands.
	Definitions []uint64
	Named       bool
	Predicted   bool
	Sync        int
	Form        Form
}

// Classify reads a volley state the way the client does. CODE: the client's volley update runs the volley on the
// owner's client only when the configuration's sync (+284) is 3, or when its prediction byte (+288, m_localPrediction) is set and the
// state is the owner's own; its projectile-entity allocator takes a lease for sync 1 (the test of +284
// against 1). So a sync 1 volley that does not predict is never run by its owner: the server's copy is the one drawn.
func Classify(state *runtime.State) Volley {
	n := names(state)
	v := Volley{Sync: Sync(state), Predicted: data.Truthy(state.Node.Field(n.LocalPrediction))}
	v.Definitions, v.Named = definitions(n, state.Node.Field(n.Projectile))
	switch {
	case len(v.Definitions) == 0:
		v.Form = FormNone
	case v.Sync != Predicted:
		v.Form = FormLocal
	case v.Predicted:
		v.Form = FormLeased
	default:
		v.Form = FormServer
	}
	return v
}
