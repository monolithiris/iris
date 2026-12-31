// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/game/workshop"
	"openwatch/internal/gamehost"
)

// Catches: the first match with a rule set opening the install itself after Warm (live 2026-11-27: the open held every
// match's ticks for 1.3 s inside CreateMatch). Warm opens it once in the background; a match's load then opens nothing.
func TestWarmOpensTheWorkshopSourceOnceBeforeAnyMatch(t *testing.T) {
	var opens atomic.Int32
	w := &WorkshopSource{Open: func() (workshop.Opener, error) {
		opens.Add(1)
		return nil, errors.New("no install in this test")
	}}
	w.Warm(nil, quiet{})
	for deadline := time.Now().Add(5 * time.Second); opens.Load() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("Warm opened nothing")
		}
		time.Sleep(time.Millisecond)
	}
	if _, _, err := w.load(nil); err == nil || opens.Load() != 1 {
		t.Fatalf("a match's load after Warm: err %v, %d opens; want Warm's error and 1 open", err, opens.Load())
	}
}

type warnings chan string

func (w warnings) Warnf(format string, args ...any) { w <- fmt.Sprintf(format, args...) }

// Catches: a panic in the background read ending the server, or leaving a later match a nil catalogue with no error.
func TestAPanicInTheWorkshopsWarmUpEndsOnlyTheWarmUp(t *testing.T) {
	warned := make(warnings, 1)
	w := &WorkshopSource{Open: func() (workshop.Opener, error) { panic("a broken install") }}
	w.Warm(nil, warned)
	select {
	case line := <-warned:
		if !strings.Contains(line, "the Workshop's names") {
			t.Errorf("the log says %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the panic was not logged")
	}
	if _, _, err := w.load(nil); err == nil {
		t.Error("a match's load after the panic gives no error")
	}
}

func TestTheMatchFactoryRejectsAnEmptyNumericWorkshopPreset(t *testing.T) {
	deps := *testDeps(t)
	deps.Workshop = nil
	factory := NewFactory(&deps)
	_, err := factory.NewMatch(gamehost.MapSpec{
		Practice: true, Custom: true, TeamSizes: [2]int{1, 0},
		WorkshopNative: json.RawMessage(`{"tree":{"Version":4,"Rules":[]}}`),
	}, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "no numeric rules") {
		t.Fatalf("empty numeric preset start = %v", err)
	}
}

func TestTheMatchFactoryRequiresWorkshopTextToBePrepared(t *testing.T) {
	deps := *testDeps(t)
	deps.Workshop = nil
	factory := NewFactory(&deps)
	game, err := factory.NewMatch(gamehost.MapSpec{
		Practice: true, Custom: true, TeamSizes: [2]int{1, 0},
		Workshop: `rule("Unprepared") { event { Ongoing - Global; } actions { Set Global Variable(A, 1); } }`,
	}, 0, nil)
	if err == nil || game != nil {
		t.Fatalf("unprepared Workshop text started a match: %v", err)
	}
}
