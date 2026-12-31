// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"fmt"

	"openwatch/internal/game/script/data"
)

// AIDifficultyProfile resolves an authored controller's profile at an exact
// difficulty identifier. A pawn follows its controller definition first.
// Unconfigured difficulties return nil; malformed/cyclic resource chains return
// an error so callers can retain the graph's own default instead of guessing.
func (s *Store) AIDifficultyProfile(definition, difficulty uint64) (map[uint64]float64, error) {
	seen := map[uint64]bool{}
	for definition != 0 {
		if seen[definition] || len(seen) >= 64 {
			return nil, fmt.Errorf("AI controller cycle at %016X", definition)
		}
		seen[definition] = true
		entity, ok := s.Definition(definition)
		if !ok {
			return nil, nil
		}
		behavior := entity.ComponentFields["STUAIBehaviorComponent"]
		for _, item := range data.Lst(behavior["m_difficultyProfiles"]) {
			profile := data.Obj(item)
			if data.GUID(profile["m_difficultyID"]) == difficulty {
				return s.aiProfileValues(data.GUID(profile["m_tuning"]), map[uint64]bool{})
			}
		}
		definition = entity.Controller
	}
	return nil, nil
}

func (s *Store) aiProfileValues(guid uint64, seen map[uint64]bool) (map[uint64]float64, error) {
	if guid == 0 {
		return map[uint64]float64{}, nil
	}
	if seen[guid] || len(seen) >= 64 {
		return nil, fmt.Errorf("AI difficulty profile cycle at %016X", guid)
	}
	seen[guid] = true
	record, ok := s.Record(guid)
	if !ok || record.Class != "STUAITuning" {
		return nil, fmt.Errorf("AI difficulty profile %016X is missing or has class %s", guid, record.Class)
	}
	values, err := s.aiProfileValues(data.GUID(record.Fields["m_parentTuning"]), seen)
	if err != nil {
		return nil, err
	}
	fields := data.Obj(record.Fields["m_valMap"])
	entries, present := fields["entries"]
	if !present {
		return nil, fmt.Errorf("AI difficulty profile %016X has no decoded map entries", guid)
	}
	for _, raw := range data.Lst(entries) {
		item := data.Obj(data.Obj(raw)["value"])
		identifier := data.GUID(item["m_identifier"])
		if identifier == 0 {
			continue
		}
		// The immutable installed records contain resolved literal entries,
		// including inherited editor copies. Preserve those actual values;
		// m_bInherited is retained as metadata, not assigned guessed semantics.
		values[identifier] = float64(float32(data.Float(item["m_val"])))
	}
	return values, nil
}
