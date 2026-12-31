// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package observers

import (
	"slices"
	"testing"

	"openwatch/internal/game/world"
)

type listViewer struct {
	slot int
	sees []uint32
}

func (v *listViewer) Slot() int                    { return v.slot }
func (v *listViewer) Name() string                 { return "" }
func (v *listViewer) Ready() bool                  { return true }
func (v *listViewer) Seen(body uint32) bool        { return slices.Contains(v.sees, body) }
func (v *listViewer) Tracks(body uint32) bool      { return slices.Contains(v.sees, body) }
func (v *listViewer) SeenBodies() []uint32         { return v.sees }
func (v *listViewer) Queue(...*world.EntityUpdate) {}

type listRoster struct{ viewers []Viewer }

func (r *listRoster) Viewers() []Viewer { return r.viewers }
func (r *listRoster) Bodies() []Body    { return nil }
func (r *listRoster) Tick() int         { return 1 }
func (r *listRoster) Label() string     { return "" }

// Catches: the sweep of the watches skipped (dropUnseen) when one has to go: its body left a viewer's list, its viewer left, or it was
// made for a body the viewer does not see.
func TestAWatchGoesOnceItsViewerNoLongerSeesTheBody(t *testing.T) {
	a, b := &listViewer{0, []uint32{10, 11}}, &listViewer{1, []uint32{10, 11}}
	roster := &listRoster{[]Viewer{a, b}}
	o := New(roster, nil, nil, nil, false)
	check := func(what string, want ...watchKey) {
		t.Helper()
		o.dropUnseen()
		for slot := range int32(2) {
			for body := uint32(10); body <= 12; body++ {
				key := watchKey{slot, body}
				if has := o.watchOf(key) != nil; has != slices.Contains(want, key) {
					t.Errorf("%s: viewer %d's watch of %d: %v", what, slot, body, has)
				}
			}
		}
	}
	for _, key := range []watchKey{{0, 10}, {0, 11}, {1, 10}, {1, 11}} {
		o.setWatch(key, &Watch{})
	}
	check("all seen", watchKey{0, 10}, watchKey{0, 11}, watchKey{1, 10}, watchKey{1, 11})
	pass := o.pass
	check("nothing changed", watchKey{0, 10}, watchKey{0, 11}, watchKey{1, 10}, watchKey{1, 11})
	if o.pass != pass {
		t.Error("the watches were swept with nothing changed")
	}
	a.sees = a.sees[:1] // in place, as a player's own list changes
	check("a body left a list", watchKey{0, 10}, watchKey{1, 10}, watchKey{1, 11})
	o.setWatch(watchKey{0, 12}, &Watch{})
	check("a watch of an unseen body", watchKey{0, 10}, watchKey{1, 10}, watchKey{1, 11})
	b.sees[0], b.sees[1] = 11, 12
	check("another body in a list as long", watchKey{0, 10}, watchKey{1, 11})
	roster.viewers = roster.viewers[:1]
	check("a viewer left", watchKey{0, 10})
}
