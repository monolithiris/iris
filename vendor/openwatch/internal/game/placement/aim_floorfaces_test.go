// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import "testing"

// edgeScene is flatScene whose sweeps meet the floor on an edge: the contact normal leans halfway to a wall (y 0.48, the
// s168 Hanamura ledge), and the faces about the point are the ones given (nil: the scene lists none).
type edgeScene struct {
	flatScene
	faces []Face
}

func (s *edgeScene) Sphere(c Cast) (Hit, bool) {
	h, ok := s.flatScene.Sphere(c)
	h.Normal = Vec{-0.62, 0.48, -0.62}
	return h, ok
}

func (s *edgeScene) FacesNear(Vec, float32) ([]Face, bool) { return s.faces, s.faces != nil }

// Catches (s171): the sample's floor test taken from the sweep's contact normal. The client's tests the faces of
// the triangles within 0.05 m of the point met: a ledge's top (y 1) beside its wall (y 0, passed over) is a floor though the
// sphere met it on the edge; with no face listed the contact normal decides, and the nearest face with an upward y decides
// over farther ones (a tie overturns a refusal, not a floor: glorp-doom's Standable).
func TestTheAimFloorTestReadsTheFacesAtThePointNotTheContactNormal(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		faces []Face
		found bool
	}{
		{"ledge top beside its wall", []Face{{UpY: 1}, {UpY: 0}}, true},
		{"no faces: the contact normal", nil, false},
		{"a steep face nearer", []Face{{UpY: 1, Distance2: 0.002}, {UpY: 0.5, Distance2: 0.001}}, false},
		{"a steep face as near as the top", []Face{{UpY: 1}, {UpY: 0.5}}, true},
		{"the top as near as a steep face", []Face{{UpY: 0.5}, {UpY: 1}}, true},
		{"a face turned down last", []Face{{UpY: 1}, {UpY: -1}}, true},
		{"a top that is not ground", []Face{{UpY: 1, NotWalkable: true}}, false},
	} {
		got := FindAim(&edgeScene{faces: c.faces}, barredQuery())
		if got.Found != c.found {
			t.Errorf("%s: found %v, want %v", c.name, got.Found, c.found)
		}
	}
}
