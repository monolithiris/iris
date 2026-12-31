// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import (
	"reflect"
	"testing"
)

// Every field of a Movement comes back from its packed form, one added later too; and none of those copied as bytes holds a pointer,
// which the collector would not see there.
func TestAPackedMovementGivesEveryFieldBack(t *testing.T) {
	var pointers func(reflect.Type) bool
	pointers = func(of reflect.Type) bool {
		switch of.Kind() {
		case reflect.Struct:
			for i := range of.NumField() {
				if pointers(of.Field(i).Type) {
					return true
				}
			}
			return false
		case reflect.Array:
			return pointers(of.Elem())
		}
		return of.Kind() < reflect.Bool || of.Kind() > reflect.Complex128 // every other kind but the numbers holds one
	}
	first, _ := reflect.TypeFor[Movement]().FieldByName("Position")
	var fill func(reflect.Value, int)
	fill = func(v reflect.Value, n int) {
		switch {
		case v.Kind() == reflect.Struct:
			for i := range v.NumField() {
				fill(v.Field(i), n+i)
			}
		case v.Kind() == reflect.Array:
			for i := range v.Len() {
				fill(v.Index(i), n+i)
			}
		case v.Kind() == reflect.Bool:
			v.SetBool(true)
		case v.CanInt():
			v.SetInt(int64(n + 1))
		case v.CanUint():
			v.SetUint(uint64(n + 1))
		case v.CanFloat():
			v.SetFloat(float64(n) + 0.5)
		}
	}
	for i := range reflect.TypeFor[Movement]().NumField() {
		field := reflect.TypeFor[Movement]().Field(i)
		if field.Offset < first.Offset {
			if field.Type.Kind() != reflect.Pointer {
				t.Errorf("%s stands among the pointers", field.Name)
			}
			continue
		}
		if pointers(field.Type) {
			t.Errorf("%s holds a pointer and stands after Position", field.Name)
		}
		var m Movement
		fill(reflect.ValueOf(&m).Elem().Field(i), i)
		p, ok := m.Pack()
		if got := p.Unpack(&UnpackedMovement{}); !ok || *got != m {
			t.Errorf("%s: %+v came back as %+v", field.Name, m, *got)
		}
		if m.Same(&Movement{}) {
			t.Errorf("%s: the same as a state without it", field.Name)
		}
	}
	a, b := 5, 5
	m, o := Movement{Frame: &a}, Movement{Frame: &b}
	p, _ := m.Pack()
	if got := p.Unpack(&UnpackedMovement{}); !got.Same(&m) || got.InputFrame != nil || got.CrouchFrame != nil || !m.Same(&o) {
		t.Errorf("the frame: %+v", got)
	}
	if b = 6; m.Same(&o) || m.Same(&Movement{}) || m.Same(nil) {
		t.Error("states of other frames are the same")
	}
	for i := range reflect.TypeFor[Movement]().NumField() {
		field := reflect.TypeFor[Movement]().Field(i)
		if field.Offset >= first.Offset || field.Type == reflect.TypeFor[*int]() {
			continue
		}
		var m Movement
		reflect.ValueOf(&m).Elem().Field(i).Set(reflect.New(field.Type.Elem()))
		if _, ok := m.Pack(); ok {
			t.Errorf("a state with %s is packed, which leaves it out", field.Name)
		}
	}
}
