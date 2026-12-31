// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"fmt"
	"math"
	"strconv"
)

// The Workshop value bounds (STUConfigVarCGLogicClamp) and the value as text (STUConfigVarGetCGLogicStringFromValue), from client lane c22's reading of stock code.

// workshopBounded is a value kept in the Workshop's bounds as keeps it (c22): an int whose bits read as a float
// lie in [-1e7, 1e7] stays, else it is clamped to [-10000000, 10000000]; a
// float outside [-1e8, 1e8] is clamped; a vector with any lane outside that range
// has every lane clamped; a list of more than 1000 items keeps its first 1000; anything else as it is.
func workshopBounded(v Value) Value {
	const limit = float32(1e8)
	inside := func(x float64) bool { return float32(x) >= -limit && float32(x) <= limit }
	clamp := func(x float64) float64 {
		m := float32(x)
		if !(m < limit) {
			m = limit
		}
		if !(m > -limit) {
			m = -limit
		}
		return float64(m)
	}
	switch x := v.(type) {
	case int:
		if f := math.Float32frombits(uint32(int32(x))); f >= -1e7 && f <= 1e7 {
			return x
		}
		return min(max(x, -10000000), 10000000)
	case float64:
		if !inside(x) {
			return clamp(x)
		}
	case Vec3:
		if !inside(x.X) || !inside(x.Y) || !inside(x.Z) {
			return Vec3{X: clamp(x.X), Y: clamp(x.Y), Z: clamp(x.Z)}
		}
	case Array:
		if len(x) > 1000 {
			return append(Array{}, x[:1000]...)
		}
	}
	return v
}

// ValueTextClass is STUConfigVarGetCGLogicStringFromValue {m_value (07DD813E, +0x10)}: a string. (c22): m_value evaluated (no value:
// the empty string), then prints it by type (a list by its first item, no quotes): an int or the null value "%d"; a
// float "%d" of it rounded half away from 0 when within 1.1920929e-5 of that, else "%.2f"; a string as it is; a vector
// "(%.2f, %.2f, %.2f)"; the null entity "0"; an empty list "0". Partial: a bool prints the text 0DE AC39 / AC3A, an id its
// name (4D4E the text 0DE B470; teams, heroes, maps, modes, Workshop names), an entity its name or the text 0DE BAC1 with
// its low 29 bits: the server holds no 0DE texts, so a bool prints true / false, an entity the number and an id nothing
// (HYPOTHESIS: the server's text is never shown; the clients print their own).
const ValueTextClass = "STUConfigVarGetCGLogicStringFromValue"

func valueText(o Config, ctx Context) string {
	if o["m_value"] == nil {
		return ""
	}
	v := Evaluate(o["m_value"], ctx)
	if v == nil {
		// c22's arm prints a null m_value "0" (the null type 0xff); its ledger reads a failed evaluation as the empty string,
		// which the server cannot tell from null (OPEN)
		return "0"
	}
	return printValue(v)
}

// printValue is 's text of one value (see ValueTextClass).
func printValue(v Value) string {
	switch x := v.(type) {
	case nil:
		return "0"
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		f := float32(x)
		r := RoundHalfAway(x)
		if d := float32(r) - f; d < 1.1920929e-5 && d > -1.1920929e-5 {
			return strconv.Itoa(r)
		}
		return strconv.FormatFloat(float64(f), 'f', 2, 64)
	case string:
		return x
	case *ClientText:
		return x.Text
	case Vec3:
		p := func(c float64) string { return strconv.FormatFloat(float64(float32(c)), 'f', 2, 64) }
		return "(" + p(x.X) + ", " + p(x.Y) + ", " + p(x.Z) + ")"
	case Entity:
		if !ValidEntity(x.ID) {
			return "0"
		}
		return strconv.FormatUint(uint64(x.ID&0x1FFFFFFF), 10)
	case Array:
		if len(x) == 0 {
			return "0"
		}
		return printValue(x[0])
	}
	return ""
}

// TextureTextClass is STUConfigVarStringTexture {m_texture (+0x10)}: a texture as text, the Workshop's icon string ("Ability Icon String":
// the Workshop value table of graph 0x1B4A, STUStatescriptStateCGLogicValues m_valueMap key 0D8:74DF, texture = STUConfigVarGetLoadoutIcon of the hero's
// button loadout).: m_texture evaluated (vt+0x20; none or a failed evaluation: 0), its asset GUID read by
// (an asset its GUID, a list its first item's, anything else 0); 0 answers the empty string, else prints
// the GUID with the format: "<tx%16llx>" (lowercase hex, space padded
// to 16), answered as a string.
const TextureTextClass = "STUConfigVarStringTexture"

// textureText is TextureTextClass's value.
func textureText(o Config, ctx Context) string {
	if o["m_texture"] == nil {
		return ""
	}
	guid := textureGUID(Evaluate(o["m_texture"], ctx))
	if guid == 0 {
		return ""
	}
	return fmt.Sprintf("<tx%16x>", guid)
}

// textureGUID is 's asset of a value: an asset's GUID, a list's first item's, else 0.
func textureGUID(v Value) uint64 {
	switch x := v.(type) {
	case Asset:
		return x.GUID
	case Array:
		if len(x) > 0 {
			return textureGUID(x[0])
		}
	}
	return 0
}
