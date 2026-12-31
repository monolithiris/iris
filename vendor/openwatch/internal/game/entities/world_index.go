// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// A made entity's graphs reach the match's indexes as a body's do: INFERRED, the client evaluators and not read: the classes that use them have no world test (filter
// state 's begin, tag spec value, entity search, nt_sweep's census). Each answer comes from the Host when
// it has one.
var (
	_ runtime.TagDirectoryWorld = (*entityWorld)(nil)
	_ runtime.FlagIndexWorld    = (*entityWorld)(nil)
	_ runtime.Tagger            = (*entityWorld)(nil)
	_ nodes.EntityLister        = (*entityWorld)(nil)
	_ nodes.TaggedWorld         = (*entityWorld)(nil)
	_ nodes.Speaker             = (*entityWorld)(nil)
)

// TagDirectory implements runtime.TagDirectoryWorld.
func (w *entityWorld) TagDirectory() (runtime.Directory, bool) {
	dir, ok := w.set.cfg.Host.(runtime.Directory)
	return dir, ok
}

// FlagIndex implements runtime.FlagIndexWorld.
func (w *entityWorld) FlagIndex() (runtime.FlagDirectory, bool) {
	flags, ok := w.set.cfg.Host.(runtime.FlagDirectory)
	return flags, ok
}

// AddTags implements runtime.Tagger: the tags a made entity's graph gives (STUStatescriptStateApplyTargetTags, STUStatescriptActionAddTargetTags), kept by the host.
func (w *entityWorld) AddTags(entity uint32, tags []uint64) {
	if t, ok := w.set.cfg.Host.(runtime.Tagger); ok {
		t.AddTags(entity, tags)
	}
}

// RemoveTags implements runtime.Tagger.
func (w *entityWorld) RemoveTags(entity uint32, tags []uint64) {
	if t, ok := w.set.cfg.Host.(runtime.Tagger); ok {
		t.RemoveTags(entity, tags)
	}
}

// ListEntities implements nodes.EntityLister.
func (w *entityWorld) ListEntities(inst *runtime.Instance, tags nodes.TagFilter, hasTags bool, filter data.Object) ([]uint32, bool) {
	if l, ok := w.set.cfg.Host.(nodes.EntityLister); ok {
		return l.ListEntities(inst, tags, hasTags, filter)
	}
	return nil, false
}

// TaggedEntities implements nodes.TaggedWorld.
func (w *entityWorld) TaggedEntities(f nodes.TagFilter) []uint32 {
	found, _ := w.ListEntities(nil, f, true, nil)
	return found
}

// timedSpeaker is a Host that says a made entity's lines.
type timedSpeaker interface {
	SpeakFor(s nodes.Speech) (float64, bool)
}

// Speak implements nodes.Speaker: a line a made entity's graph asks (STUStatescriptActionCriteria, STUStatescriptStateVoiceStimulus).
func (w *entityWorld) Speak(s nodes.Speech) { w.SpeakFor(s) }

// SpeakFor gives the line's length, as a body's world does.
func (w *entityWorld) SpeakFor(s nodes.Speech) (float64, bool) {
	if t, ok := w.set.cfg.Host.(timedSpeaker); ok {
		return t.SpeakFor(s)
	}
	return 0, false
}
