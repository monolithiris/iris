// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package decode reads body statescript chunks back the way the client does (the readers named in package
// statescript), for tests and logs: the frame header, the instance list, the variables with their bindings, the
// states with their payloads and the owner event lists. Every payload is read by the client's codec table (package
// codecs, data/statescript_codecs_174.json), not by the encoder's writers, so an encoder that writes a class
// differently from the client shows here.
//
// ReadChunk takes a chunk (statescript.Chunk) and the client's instance table (instance id -> graph index); a full
// frame's descriptors add to it. Like the client it reads every list by the graph of the instance it has under that
// id, and it fails with a *ClientCrash where the client would crash:
// - a variable is found by (instance id, variable id): there is none for id 0 (an m_syncVars
// entry without an identifier) or for an instance the table does not have, and the client uses it anyway: an
// own-instance binding reads its bag, stores the value;
// - a listed instance it does not have, a binding or an event list naming one (
//
// Body keeps that table from chunk to chunk as the client does.
package decode

import (
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/graph"
)

// Decoder reads chunks against the graph data and the client's codec table.
type Decoder struct {
	Codecs *codecs.Table
	Graphs *graph.Store
}

func (d *Decoder) graphOf(index int) (*graph.Graph, error) {
	g := d.Graphs.Graph(index)
	if g == nil {
		return nil, errf("graph %04X is not in the data", index)
	}
	return g, nil
}
