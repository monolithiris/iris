// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package heroes holds the few facts of heroes that are not a hero's own: a body's pools and the queue number of a role. A
// hero's play itself (its abilities, its weapons, a second body, a stat, a possession, whether its owner's client is put in the
// server's state of its body) is read from its graphs and run by the statescript VM: there is no code and no table of any
// hero. Outside the data files no code names a hero, a hero GUID or a hero's graph ids; the gate's content rules
// (tools/rules.py) refuse a commit that adds one.
//
// # Adding a hero
//
// 1. Roster: add the hero to data/game_heroes_174.json (GUID, name, role class, gameplay body) if it is missing. Its ruleset
// rows, its body's mover values and its graphs are read from the install. A hero needs nothing else.
// 2. A test: a small test of the class or rule it needs that no hero had before, and the keys (internal/replay/keyrun).
package heroes
