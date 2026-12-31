// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"

	"openwatch/internal/game/stu/stuname"
)

// Material is a model part's rigid-body material as the client's rigid-body part builder puts it in the shape def
// (CODE, reading the part's holder; the field defaults are the schema's, the same in STURigidBodyShape,
// STUBreakableShape and STURagdollShape): Density is m_densityFactor, which the builder multiplies by 1000.
// GravityScale is the largest m_gravityScale of the model's parts. Impulse is m_impulseFactor (def+0x24, the shape's +104 the impact flush
// scales its push by), Friction m_friction (def+0x18), Restitution m_bounce (def+0x1C), Rolling m_rollingResistance (def+0x20) and
// m_explosionFactor (def+0x28). What the solver makes of +0x18..+0x28 is not read (match/physprops.go: HYPOTHESIS names).
type Material struct {
	Density, GravityScale, Impulse, Friction, Restitution, Rolling, Second float64
}

// material field hashes
const (
	fieldDensity, fieldGravityScale, fieldImpulse = stuname.M_densityFactorHash, stuname.M_gravityScaleHash, stuname.M_impulseFactorHash
	fieldFriction, fieldRestitution, fieldRolling = stuname.M_frictionHash, stuname.M_bounceHash, stuname.M_rollingResistanceHash
	fieldSecond                                   = stuname.M_explosionFactorHash
)

// ModelMaterial is the material of a model's first physics part that has a shape (its holder's fields, the schema's defaults for
// those it leaves out), with the gravity scale over every part; false when the model has no part.
func ModelMaterial(data []byte) (m Material, ok bool, err error) {
	defer catch(&err)
	payload := chunks(data)["MSTU"]
	if len(payload) < 16 {
		return Material{}, false, nil
	}
	offset, size := int(int64(binary.LittleEndian.Uint64(payload))), int(int64(binary.LittleEndian.Uint64(payload[8:])))
	s := newStructured(clip(payload, offset, offset+size))
	number := func(holder int, field uint32, def float64) float64 {
		if v := s.raw(s.fields[holder], field); len(v) >= 4 {
			return float64(f32at(v, 0))
		}
		return def
	}
	scale := 0.0
	for _, item := range s.array(0, fieldShapes, 8) {
		if len(item) < 4 {
			continue
		}
		wrapper := i32(item, 0)
		if wrapper < 0 || wrapper >= len(s.hashes) {
			continue
		}
		holder := s.ref(wrapper, fieldHolder)
		if holder < 0 || s.ref(wrapper, fieldShape) < 0 {
			continue
		}
		scale = max(scale, number(holder, fieldGravityScale, 1))
		if ok {
			continue
		}
		m = Material{Density: number(holder, fieldDensity, 1), Impulse: number(holder, fieldImpulse, 1),
			Friction: number(holder, fieldFriction, 0.6), Restitution: number(holder, fieldRestitution, 0),
			Rolling: number(holder, fieldRolling, 0.2), Second: number(holder, fieldSecond, 1)}
		ok = true
	}
	m.GravityScale = scale
	return m, ok, nil
}
