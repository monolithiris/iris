// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"testing"

	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
)

// areaSource is an install that holds one file at most, and counts how often it is asked for one.
type areaSource struct {
	guid   uint64
	raw    []byte
	opened int
}

func (s *areaSource) Open(guid uint64) ([]byte, error) {
	s.opened++
	if s.raw == nil || guid != s.guid {
		return nil, errors.New("not there")
	}
	return s.raw, nil
}

func (s *areaSource) OfType(uint64) []uint64 { return nil }

const volumeMap = 0x0800000000000123

// sphereChunk is an area chunk with the one area {1}, a sphere of radius 2 about (0, 5, 0).
func sphereChunk() []byte {
	body := make([]byte, areaHead)
	binary.LittleEndian.PutUint16(body[areaCounts+2*shapeSphere:], 1)
	binary.LittleEndian.PutUint32(body[areaOffsets+4*shapeSphere:], areaHead)
	for _, f := range []float32{0, 5, 0, 2} {
		body = binary.LittleEndian.AppendUint32(body, math.Float32bits(f))
	}
	area := make([]byte, 24)
	area[0] = 1
	binary.LittleEndian.PutUint32(area[20:], uint32(24+len(body)))
	chunk := make([]byte, 16)
	binary.LittleEndian.PutUint32(chunk, 1)
	binary.LittleEndian.PutUint32(chunk[8:], 16)
	return append(append(chunk, area...), body...)
}

func damage(index int, area byte) props.Placeable {
	return props.Placeable{Index: index, Identifier: 0x10, Damage: &props.DamageArea{Area: props.UUID{area}, Amount: 0.1, Flags: [2]byte{1, 3}}}
}

func TestAMapWithoutDamageAreasOpensNothing(t *testing.T) {
	src := &areaSource{}
	volumes, issues := killVolumes(src, volumeMap, []props.Placeable{{Index: 1}}, 100)
	if volumes != nil || issues != nil || src.opened != 0 {
		t.Errorf("volumes %v, issues %v, %d files opened; want none", volumes, issues, src.opened)
	}
}

// Catches: a record the store does not read back as it was (its keys are the graph cache's), and the chunk read for each volume.
func TestTheStoreReadsTheKillVolumesBack(t *testing.T) {
	src := &areaSource{guid: ChunkGUID(chunkAreas, volumeMap), raw: sphereChunk()}
	volumes, issues := killVolumes(src, volumeMap, []props.Placeable{damage(1, 1), {Index: 2}, damage(3, 9)}, 100)
	if len(volumes) != 2 || len(issues) != 1 || src.opened != 1 {
		t.Fatalf("%d volumes, issues %q, %d files opened; want 2 volumes, an issue for the area not there, one file", len(volumes), issues, src.opened)
	}
	raw, err := json.Marshal(Object{"graphs": []any{}, "killVolumes": Object{guidText(volumeMap): volumes}})
	if err != nil {
		t.Fatal(err)
	}
	store, err := graph.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []graph.KillVolume{
		{Placeable: 101, Identifier: 0x10, Amount: 0.1, Flags: [2]byte{1, 3},
			Area: []graph.Box{{Shape: graph.SphereShape, Rotation: [4]float64{0, 0, 0, 1}, Centre: [3]float64{0, 5, 0}, Radius: 2}}},
		{Placeable: 103, Identifier: 0x10, Amount: 0.1, Flags: [2]byte{1, 3}},
	}
	if got := store.KillVolumes(volumeMap); !reflect.DeepEqual(got, want) {
		t.Errorf("the store reads %+v\nwant %+v", got, want)
	}
	if text := string(raw); !json.Valid(raw) || !reflect.DeepEqual(volumes[1].(Object)["area"], []any{}) {
		t.Errorf("a volume without shapes is written %s, want an empty area", text)
	}
}

func TestVolumesAreKeptWithoutTheirChunk(t *testing.T) {
	volumes, issues := killVolumes(&areaSource{}, volumeMap, []props.Placeable{damage(1, 1), damage(3, 1)}, 100)
	if len(volumes) != 2 || len(issues) == 0 {
		t.Fatalf("%d volumes, issues %q; want both volumes and the cause", len(volumes), issues)
	}
	for _, v := range volumes {
		if area := v.(Object)["area"]; !reflect.DeepEqual(area, []any{}) {
			t.Errorf("the area is %#v, want an empty list", area)
		}
	}
}
