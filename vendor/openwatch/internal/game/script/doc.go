// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package script is the root of the statescript layers; it holds no code. The packages below it, from the data
// upward (a package imports only those listed in its brackets):
//
//	data generic JSON of the graph data and its config vars (leaf)
//	expr config var values and the expression bytecode evaluator (data)
//	graph the statescript graphs from the data file (data)
//	rulesets the game ruleset defaults the graphs read (data)
//	codecs the client's per-state-class frame layouts (data, graph)
//	runtime graph instances on an entity: states, variables, events (data, expr, graph, rulesets)
//	nodes the state, action and condition classes the runtime models (runtime and below)
//	decode reads body statescript chunks back as the client does (codecs, expr, graph)
//	driver runs a hero body's graphs on the server and writes its frames (nodes and below, codecs)
//	scripttest helpers shared by the packages' tests (imported from _test.go files only)
//
// The match layer (internal/game/match) runs every hero's body through driver. The switches that both of them look at are in
// internal/game/bodyscript.
package script
