// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stats

// Agreement counts, for one match, the places where its players' clients and the server can come apart. A client sends
// its aim and how old the bodies it drew were, never what it thinks it hit, so these are no count of disagreements: Hits
// is what the server found along the aim, and whether the client drew the same takes the client's side to say. Rollbacks
// are not here either: a hero's body script goes out with C = 1 on every frame, and only the client knows whether its
// comparison then undid anything (its desync log's ss_rollback rows).
type Agreement struct {
	Shots       int // hitscan shots of players with a client
	Hits        int // of them, the ones that struck an enemy
	OldViews    int // of them, the ones whose view was older than the bodies' kept positions
	Volleys     int // projectile volleys of players with a client
	VolleyHits  int // projectiles of theirs that dealt a hit
	Corrections int // records of a client's own body (the server moved it)
}

// Add adds other's counts.
func (a *Agreement) Add(other Agreement) {
	a.Shots += other.Shots
	a.Hits += other.Hits
	a.OldViews += other.OldViews
	a.Volleys += other.Volleys
	a.VolleyHits += other.VolleyHits
	a.Corrections += other.Corrections
}
