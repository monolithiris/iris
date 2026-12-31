// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package heroselect_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/statescript"
)

func TestStormRisingOwnerFrameNamesItsMissionController(t *testing.T) {
	frame, err := heroselect.ControllerFrame(heroselect.ControllerOf(guidname.ModeStormRising),
		heroselect.FrameOptions{CMFD: 1, NoPawn: true, Skip: &heroselect.SkipVote{}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := frame.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(raw)
	r.Bits(3)
	r.VarB()
	if id, graph := r.WU16(), r.Bits(16); id != 1 || graph != 0x194E {
		t.Fatalf("first instance %d graph %04X, want 1 / 194E", id, graph)
	}
}

// The frames and the parameters of hero select and the team list, held to the vectors of testdata/reference_frames.json.
//
// The vectors come from another lobby server: its tests quote an entity block for a teammate's team list entry and for the
// controller of the Practice Range and of the PvP modes (the quoted blocks), and its code wrote the rest for more inputs.
// A pass shows agreement with that server and not with the client: no frame of the client's own is among them. Where that
// server's tests say where a frame came from, the file repeats it in "said"; the capture and the encoder named there are
// not in this tree.

type frameSpec struct {
	Kind         string           `json:"kind"`
	Hero         *string          `json:"hero"`
	Controller   string           `json:"controller"`
	CMFD         int              `json:"cmfd"`
	SelectOpen   bool             `json:"select_open"`
	Skins        bool             `json:"skins"`
	HideAssemble bool             `json:"hide_assemble"`
	Presence     map[string][]any `json:"presence"`
}

type blockCase struct {
	Name        string    `json:"name"`
	Test        string    `json:"test"`
	Said        string    `json:"said"`
	Entity      uint32    `json:"entity"`
	Frame       frameSpec `json:"frame"`
	PayloadBits int       `json:"payload_bits"`
	Block       string    `json:"block"`
}

type frameCase struct {
	frameSpec
	Bits    int    `json:"bits"`
	Payload string `json:"payload"`
}

type pickCase struct {
	Name       string  `json:"name"`
	Parameters string  `json:"parameters"`
	Hero       *string `json:"hero"`
}

type openCase struct {
	Name       string `json:"name"`
	Parameters string `json:"parameters"`
	Open       *bool  `json:"open"`
}

type vectorFile struct {
	About       string      `json:"about"`
	KnownHeroes []string    `json:"known_heroes"`
	Quoted      []blockCase `json:"quoted_blocks"`
	Frames      []frameCase `json:"frames"`
	Picks       []pickCase  `json:"picks"`
	Opens       []openCase  `json:"opens"`
}

func vectors(t *testing.T) vectorFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "reference_frames.json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var v vectorFile
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	if v.About == "" {
		t.Fatal("the vector file does not say where it comes from")
	}
	return v
}

func unhex(t *testing.T, text string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return raw
}

func guidOf(t *testing.T, text *string) uint64 {
	t.Helper()
	if text == nil {
		return 0
	}
	n, err := strconv.ParseUint(*text, 16, 64)
	if err != nil {
		t.Fatalf("%q: %v", *text, err)
	}
	return n
}

// presenceValue is a controller variable as the vector file names it: ["bool", true], ["int", -5], ["float", 1.5],
// ["asset", "02E0000000000002"] or ["entity", 2684354816].
func presenceValue(t *testing.T, v []any) statescript.Value {
	t.Helper()
	if len(v) == 2 {
		switch kind := v[0]; kind {
		case "bool":
			if b, ok := v[1].(bool); ok {
				return statescript.Bool(b)
			}
		case "int":
			if n, ok := v[1].(float64); ok {
				return statescript.Int(int(n))
			}
		case "float":
			if n, ok := v[1].(float64); ok {
				return statescript.Float(n)
			}
		case "asset":
			if s, ok := v[1].(string); ok {
				return statescript.Asset(guidOf(t, &s))
			}
		case "entity":
			if n, ok := v[1].(float64); ok {
				return statescript.Entity(uint32(n))
			}
		}
	}
	t.Fatalf("a controller variable the vector file names as %v", v)
	return nil
}

func (s frameSpec) String() string {
	hero := "none"
	if s.Hero != nil {
		hero = *s.Hero
	}
	if s.Kind == "team_entry" {
		return "team entry, hero " + hero
	}
	return fmt.Sprintf("controller %s, CmFD %d, open %v, skins %v, hide %v, hero %s, presence %v",
		s.Controller, s.CMFD, s.SelectOpen, s.Skins, s.HideAssemble, hero, s.Presence)
}

// build writes the frame the vector's inputs ask for.
func (s frameSpec) build(t *testing.T) *bits.Writer {
	t.Helper()
	hero := guidOf(t, s.Hero)
	var frame *bits.Writer
	var err error
	switch s.Kind {
	case "team_entry":
		frame, err = heroselect.TeamEntryFrame(hero, 0)
	case "controller":
		controller := heroselect.Practice()
		switch s.Controller {
		case "practice":
		case "pvp":
			controller = heroselect.PvP()
		default:
			t.Fatalf("a controller called %q", s.Controller)
		}
		options := heroselect.FrameOptions{
			CMFD: s.CMFD, SelectOpen: s.SelectOpen, Skins: s.Skins, HideAssemble: s.HideAssemble, Hero: hero,
		}
		if len(s.Presence) > 0 {
			options.Presence = map[int]statescript.Value{}
			for key, v := range s.Presence {
				bit, err := strconv.Atoi(key)
				if err != nil {
					t.Fatal(err)
				}
				options.Presence[bit] = presenceValue(t, v)
			}
		}
		frame, err = heroselect.ControllerFrame(controller, options)
	default:
		t.Fatalf("a frame of kind %q", s.Kind)
	}
	if err != nil {
		t.Fatalf("%v: %v", s, err)
	}
	return frame
}

// The frames the other server's code writes for more inputs: every hero's team list entry and the two controllers with
// their options, as the bits of the frame itself (no chunk, no entity around it).
// Catches: a hero select or team list frame of ours that is not what the other server sends.
// Oracle: 321 frames written by overwatch-1.74-lobby-server@3eae800e4b (TamakoCH).
func TestTheFramesAreTheOnesTheReferenceWritesForMoreInputs(t *testing.T) {
	v := vectors(t)
	if len(v.Frames) != 321 {
		t.Fatalf("the vector file holds %d frames, not 321", len(v.Frames))
	}
	differ := 0
	for _, c := range v.Frames {
		frame := c.build(t)
		got, err := frame.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		if frame.Len() != c.Bits || !bytes.Equal(got, unhex(t, c.Payload)) {
			differ++
			if differ <= 5 {
				t.Errorf("%v: %d bits %x, the reference has %d bits %s", c.frameSpec, frame.Len(), got, c.Bits, c.Payload)
			}
		}
	}
	if differ > 0 {
		t.Errorf("%d of %d frames differ", differ, len(v.Frames))
	}
}

// A pick's parameters hold the hero's GUID as eight bytes, wherever the client puts it, and a request to open or close the
// screen ends in one boolean before two entities.
// Catches: a pick taken for another hero.
// Oracle: 43 picks and 11 open requests as overwatch-1.74-lobby-server@3eae800e4b (TamakoCH) reads them.
func TestPicksAndOpenRequestsAreReadAsTheReferenceReadsThem(t *testing.T) {
	v := vectors(t)
	if len(v.KnownHeroes) != 32 || len(v.Picks) != 43 || len(v.Opens) != 11 {
		t.Fatalf("the vector file holds %d heroes, %d picks and %d open requests, not 32, 43 and 11",
			len(v.KnownHeroes), len(v.Picks), len(v.Opens))
	}
	known := map[uint64]bool{}
	for _, h := range v.KnownHeroes {
		known[guidOf(t, &h)] = true
	}
	table := heroselect.HeroesFunc(func(guid uint64) bool { return known[guid] })
	for _, c := range v.Picks {
		if got, want := heroselect.PickedHeroIn(unhex(t, c.Parameters), table), guidOf(t, c.Hero); got != want {
			t.Errorf("%s: the hero is %016X, the reference finds %016X", c.Name, got, want)
		}
	}
	for _, c := range v.Opens {
		open, found := heroselect.WantedOpen(unhex(t, c.Parameters))
		if found != (c.Open != nil) || (c.Open != nil && open != *c.Open) {
			t.Errorf("%s: open %v found %v, the reference has %v", c.Name, open, found, c.Open)
		}
	}
}
