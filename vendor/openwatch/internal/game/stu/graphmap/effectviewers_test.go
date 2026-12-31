// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"errors"
	"testing"
)

// The effects of the remote-synced Play-effect actions are found in the graph records as the collection makes them (nodes as
// a list of records, the remote-sync place an integer of the schema's width, the effect a GUID's text), and an effect the
// source does not hold is an issue, not a viewer.
func TestTheEffectViewersAreTheRemoteSyncedEffectsOfTheGraphs(t *testing.T) {
	t.Parallel()
	node := func(class string, remote any, effect string) Object {
		return Object{"class": class, "remote": remote, "fields": Object{"m_effect": Object{"$": "STUConfigVarEffect", "m_effect": effect}}}
	}
	graphs := []Object{{"nodes": []any{
		node("STUStatescriptActionEffect", int32(29), "0x03000000000000B9"),
		node("STUStatescriptActionEffect", int32(-1), "0x03000000000000BA"), // not remote-synced
		node("STUStatescriptActionSetVar", int32(3), "0x03000000000000BB"),  // no Play effect
		nil,
	}}}
	src := effectSource{}
	viewers, issues := (&Mapper{}).EffectViewers(src, graphs)
	if len(viewers) != 0 || len(issues) != 1 || len(src) != 0 {
		t.Fatalf("viewers %v, issues %v", viewers, issues)
	}
}

// errNoFile is effectSource's answer for a file it does not hold.
var errNoFile = errors.New("no such file")

// effectSource holds no file.
type effectSource map[uint64][]byte

func (s effectSource) Open(guid uint64) ([]byte, error) {
	if raw, ok := s[guid]; ok {
		return raw, nil
	}
	return nil, errNoFile
}
func (s effectSource) OfType(uint64) []uint64 { return nil }
