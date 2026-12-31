// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"math"
)

// Bounds is a model's bounding sphere in model space: its centre and its radius.
type Bounds struct {
	Centre Vec     `json:"c"`
	Radius float32 `json:"r"`
}

// ModelSphere is the bounding sphere of a 00C model, as the client's model resource holds it: the model loader copies
// the MDLC chunk's header into the resource field by field (the centre's four floats at +0x20, the radius at +0x30), and a
// TrackTargets candidate record of an entity with a model (component 4) but neither a size record (component 116) nor a
// character mover is that sphere (: resource +0x20 times the entity's scale, rotated and moved by its transform, the
// radius +0x30 times the largest scale component). False for a model with no MDLC chunk or a radius that is not a
// positive number.
func ModelSphere(data []byte) (sphere Bounds, ok bool) {
	defer func() {
		if recover() != nil {
			sphere, ok = Bounds{}, false
		}
	}()
	b := chunks(data)["MDLC"]
	if len(b) < 0x34 {
		return Bounds{}, false
	}
	f := func(at int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b[at:])) }
	sphere = Bounds{Centre: Vec{f(0x20), f(0x24), f(0x28)}, Radius: f(0x30)}
	r := float64(sphere.Radius)
	if !(r > 0) || math.IsInf(r, 0) || math.IsNaN(float64(sphere.Centre[0]+sphere.Centre[1]+sphere.Centre[2])) {
		return Bounds{}, false
	}
	return sphere, true
}
