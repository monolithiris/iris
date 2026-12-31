// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openwatch/internal/fileutil"
)

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	dir := t.TempDir()
	r, err := NewRegistry(dir, filepath.Join(dir, "no-template"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// handPut writes a profile file past the Registry, as a person or a tool does.
func handPut(t *testing.T, r *Registry, name string) {
	t.Helper()
	if err := Default().Save(filepath.Join(r.directory, name+".json")); err != nil {
		t.Fatal(err)
	}
}

// What the Registry makes and removes itself shows at once; the list reads the folder only when it has aged.
func TestTheSavedListFollowsTheRegistryAndAges(t *testing.T) {
	r := testRegistry(t)
	r.AllSaved() // the list stands now
	if _, err := r.Get("Made"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.AllSaved(), "Made") {
		t.Error("a new account is not listed")
	}
	handPut(t, r, "ByHand")
	if slices.Contains(r.AllSaved(), "ByHand") {
		t.Error("the list read the folder before it aged, so it saves nothing")
	}
	r.savedAt = time.Now().Add(-savedAge)
	if !slices.Contains(r.AllSaved(), "ByHand") {
		t.Error("an aged list does not show a profile put in the folder")
	}
	if _, err := r.Remove("Made", time.Now()); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(r.AllSaved(), "Made") {
		t.Error("a removed account is still listed: a lookup through the list would make it again")
	}
}

// A profile put in the folder while the list stands is found by the lookups that ask for it, and its id is seen by a new account's check.
func TestAStandingListHidesNoAccountFromALookup(t *testing.T) {
	r := testRegistry(t)
	r.AllSaved()
	handPut(t, r, "ById")
	if a, err := r.ByID(ID("ById")); err != nil || a == nil || a.Name != "ById" {
		t.Errorf("ByID: %v, %v", a, err)
	}
	r.AllSaved()
	handPut(t, r, "ByTag")
	tag := BattleTag(Default().PlayerName, ID("ByTag"))
	if a, err := r.ByBattleTag(tag); err != nil || a == nil || a.Name != "ByTag" {
		t.Errorf("ByBattleTag %q: %v, %v", tag, a, err)
	}
	if a, err := r.ByID(ID("nobody at all")); a != nil || err != nil {
		t.Errorf("ByID of nobody: %v, %v", a, err)
	}
}

func TestANewAccountsIDIsHeldAgainstTheFolderNotTheList(t *testing.T) {
	first, second := idTwins(t)
	r := testRegistry(t)
	r.AllSaved()
	handPut(t, r, first)
	if _, err := r.Get(second); err == nil {
		t.Errorf("%q has the id of %q, put in the folder while the list stood", second, first)
	}
}

func TestKnownIDLeavesOutCollisionsInTheRefreshedList(t *testing.T) {
	first, second := idTwins(t)
	r := testRegistry(t)
	handPut(t, r, first)
	if !r.KnownID(ID(first)) {
		t.Fatal("saved account ID was not known")
	}
	handPut(t, r, second)
	r.savedAt = time.Now().Add(-savedAge)
	r.AllSaved()
	if r.KnownID(ID(first)) {
		t.Fatal("an ambiguous account ID was accepted")
	}
}

// idTwins are two valid names with one id.
func idTwins(t *testing.T) (string, string) {
	t.Helper()
	seen := map[uint64]string{}
	random := rand.New(rand.NewPCG(1, 2))
	for range 1 << 20 {
		name := fmt.Sprintf("n%x", random.Uint64())
		if other, ok := seen[ID(name)]; ok {
			return other, name
		}
		seen[ID(name)] = name
	}
	t.Fatal("no two names share an id")
	return "", ""
}

// BenchmarkAllSaved is what the list saves per call over a thousand profiles on this disk, against reading the folder each time.
func BenchmarkAllSaved(b *testing.B) {
	dir := b.TempDir()
	r, err := NewRegistry(dir, filepath.Join(dir, "no-template"), nil)
	if err != nil {
		b.Fatal(err)
	}
	for i := range 1000 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%d.json", i)), []byte("{}"), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("listed", func(b *testing.B) {
		for b.Loop() {
			r.AllSaved()
		}
	})
	b.Run("folder", func(b *testing.B) {
		for b.Loop() {
			r.forgetSaved()
			r.AllSaved()
		}
	})
}

// BenchmarkProfileSave is the cost of one save of a played account's profile (16 KB) on this disk, fsync included, on average and at
// its slowest. A match's end costs up to twelve of them under the lobby's state lock.
func BenchmarkProfileSave(b *testing.B) {
	path := filepath.Join(b.TempDir(), "p.json")
	data := make([]byte, 16<<10)
	var slowest time.Duration
	for b.Loop() {
		began := time.Now()
		if err := fileutil.WriteAtomic(path, data, 0o644); err != nil {
			b.Fatal(err)
		}
		slowest = max(slowest, time.Since(began))
	}
	b.ReportMetric(float64(slowest.Microseconds()), "slowest-us")
}

// stagePair is two registries over folders of their own with the same template file (template writes it; it may write
// nothing): one opens accounts with Get alone, the other with Stage before each Get, as a login does.
func stagePair(t *testing.T, template func(path string)) (plain, staged *Registry) {
	t.Helper()
	for _, r := range []**Registry{&plain, &staged} {
		dir := t.TempDir()
		template(filepath.Join(dir, "template.json"))
		var err error
		if *r, err = NewRegistry(filepath.Join(dir, "profiles"), filepath.Join(dir, "template.json"), nil); err != nil {
			t.Fatal(err)
		}
	}
	return plain, staged
}

// sameFolders fails the test unless the two registries' folders hold the same files with the same bytes.
func sameFolders(t *testing.T, a, b *Registry) {
	t.Helper()
	read := func(r *Registry) map[string]string {
		entries, err := os.ReadDir(r.directory)
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		for _, e := range entries {
			raw, err := os.ReadFile(filepath.Join(r.directory, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[e.Name()] = string(raw)
		}
		return files
	}
	if got, want := read(b), read(a); !maps.Equal(got, want) {
		t.Errorf("the folders differ:\n got %v\nwant %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

// encoded is a profile as Save writes it.
func encoded(t *testing.T, p *Profile) string {
	t.Helper()
	data, err := p.encode()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// What Stage readies is what Get would have made or read, for every kind of template and for an account that has a file:
// the same files, byte for byte, and the same profile. Nothing shows before the Get, and nothing is left after it.
func TestAStagedProfileIsWhatGetWouldHaveOpened(t *testing.T) {
	legacy := Default()
	legacy.UnlockedItems = []any{"0x0250000000000001"}
	for _, tc := range []struct {
		name     string
		template func(path string)
	}{
		{"no template", func(string) {}},
		{"a template", func(path string) { _ = Default().Save(path) }},
		{"a template saved before the unlocks reset", func(path string) {
			raw, _ := json.Marshal(legacy) // unlocks_reset_v2 stays false, as in an old file
			_ = os.WriteFile(path, raw, 0o644)
		}},
		{"a template that is no profile", func(path string) { _ = os.WriteFile(path, []byte("not a profile"), 0o644) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plain, staged := stagePair(t, tc.template)
			want, err := plain.Get("Fresh")
			if err != nil {
				t.Fatal(err)
			}
			staged.Stage("Fresh")
			if slices.Contains(staged.AllSaved(), "Fresh") {
				t.Error("the staged account is listed before its Get")
			}
			if p, err := staged.ProfileOf("Fresh"); err == nil && p.PlayerName == "Fresh" {
				t.Error("ProfileOf before the Get reads the staged profile, not the template")
			}
			if _, err := os.Stat(staged.pathFor("Fresh")); !os.IsNotExist(err) {
				t.Errorf("the profile file is there before its Get: %v", err)
			}
			got, err := staged.Get("Fresh")
			if err != nil {
				t.Fatal(err)
			}
			if encoded(t, got.Profile) != encoded(t, want.Profile) {
				t.Error("the profiles differ")
			}
			staged.Unstage("Fresh")
			sameFolders(t, plain, staged)
		})
	}
	t.Run("an account with a file", func(t *testing.T) {
		plain, staged := stagePair(t, func(path string) { _ = Default().Save(path) })
		for _, r := range []*Registry{plain, staged} {
			handPut(t, r, "Held")
		}
		want, err := plain.Get("Held")
		if err != nil {
			t.Fatal(err)
		}
		staged.Stage("Held")
		got, err := staged.Get("Held")
		if err != nil {
			t.Fatal(err)
		}
		if encoded(t, got.Profile) != encoded(t, want.Profile) {
			t.Error("the profiles differ")
		}
		sameFolders(t, plain, staged)
	})
}

// What Stage readied is not taken when its file changed since: the template of a new account, the profile file of one
// that has it, or the staged file itself, gone. Get then reads the files as they are now.
func TestAStagedProfileIsDroppedWhenItsFileChanged(t *testing.T) {
	plain, staged := stagePair(t, func(path string) { _ = Default().Save(path) })
	staged.Stage("Fresh")
	for _, r := range []*Registry{plain, staged} {
		if err := r.SetTemplateEvents([]string{"winter"}); err != nil {
			t.Fatal(err)
		}
		a, err := r.Get("Fresh")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(a.Profile.Events, []string{"winter"}) {
			t.Errorf("events %v, want the template's as it is now", a.Profile.Events)
		}
	}
	staged.Stage("Lost")
	if err := os.Remove(staged.pathFor("Lost") + ".staged"); err != nil { // as the drop of an earlier Stage's file may
		t.Fatal(err)
	}
	for _, r := range []*Registry{plain, staged} {
		if _, err := r.Get("Lost"); err != nil {
			t.Fatal(err)
		}
	}
	sameFolders(t, plain, staged)

	handPut(t, staged, "Held")
	staged.Stage("Held")
	changed := Default()
	changed.Credits = 7
	if err := changed.Save(staged.pathFor("Held")); err != nil {
		t.Fatal(err)
	}
	if a, err := staged.Get("Held"); err != nil || a.Profile.Credits != 7 {
		t.Errorf("Get after the file changed: %v; want the file as it is now", err)
	}
}

// What Stage readied for a name is not taken by a Get of the account in another letter case, which names the profile and
// its file by its own spelling.
func TestAStagedProfileIsNotTakenInAnotherCase(t *testing.T) {
	plain, staged := stagePair(t, func(path string) { _ = Default().Save(path) })
	staged.Stage("Case")
	for _, r := range []*Registry{plain, staged} {
		a, err := r.Get("case")
		if err != nil {
			t.Fatal(err)
		}
		if a.Profile.PlayerName != "case" {
			t.Errorf("player name %q, want the Get's own spelling", a.Profile.PlayerName)
		}
	}
	sameFolders(t, plain, staged)
}

// What no Get takes is dropped: the folder is as if Stage had not run, and a later Get makes the account as ever.
func TestUnstageLeavesNothing(t *testing.T) {
	plain, staged := stagePair(t, func(path string) { _ = Default().Save(path) })
	staged.Stage("Gone")
	staged.Unstage("Gone")
	if entries, err := os.ReadDir(staged.directory); err != nil || len(entries) != 0 {
		t.Errorf("the folder holds %v (%v)", entries, err)
	}
	for _, r := range []*Registry{plain, staged} {
		if _, err := r.Get("Gone"); err != nil {
			t.Fatal(err)
		}
	}
	sameFolders(t, plain, staged)
}

// A Stage at the same time as a Get of the name (another holder of the lobby's lock opens it): whichever comes first, the
// account and its folder end as with Get alone.
func TestAStageBesideAGetOfTheName(t *testing.T) {
	plain, staged := stagePair(t, func(path string) { _ = Default().Save(path) })
	for i := range 20 {
		name := fmt.Sprintf("Both%d", i)
		want, err := plain.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			staged.Stage(name)
		}()
		got, err := staged.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		<-done
		if again, err := staged.Get(name); err != nil || again != got {
			t.Fatalf("a second Get of %s: %v, %v", name, again, err)
		}
		staged.Unstage(name)
		if encoded(t, got.Profile) != encoded(t, want.Profile) {
			t.Errorf("%s: the profiles differ", name)
		}
	}
	sameFolders(t, plain, staged)
}

// savedCredits is the credits of the profile file at path.
func savedCredits(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p := &Profile{}
	if err := json.Unmarshal(raw, p); err != nil {
		t.Fatal(err)
	}
	return p.Credits
}

// SaveLater's write keeps its place among the account's writes: a Save, a SaveLater or a Remove that comes before its
// WriteLater makes it first, so the file never goes back to older content.
func TestSaveLaterKeepsTheWritesInOrder(t *testing.T) {
	r := testRegistry(t)
	a, err := r.Get("Order")
	if err != nil {
		t.Fatal(err)
	}
	a.Profile.Credits = 1
	if err := a.SaveLater(nil); err != nil {
		t.Fatal(err)
	}
	if savedCredits(t, a.Path) == 1 {
		t.Error("SaveLater wrote at once")
	}
	a.Profile.Credits = 2
	if err := a.SaveLater(nil); err != nil {
		t.Fatal(err)
	}
	if got := savedCredits(t, a.Path); got != 1 {
		t.Errorf("a second SaveLater left %d in the file, want the first's 1", got)
	}
	a.Profile.Credits = 3
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	a.WriteLater() // its content went in before the Save's
	if got := savedCredits(t, a.Path); got != 3 {
		t.Errorf("the file holds %d, want the Save's 3", got)
	}

	a.Profile.Credits = 4
	if err := a.SaveLater(nil); err != nil {
		t.Fatal(err)
	}
	path := a.Path
	aside, err := r.Remove("Order", time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := savedCredits(t, filepath.Join(r.directory, aside)); got != 4 {
		t.Errorf("the file moved aside holds %d, want the SaveLater's 4", got)
	}
	a.WriteLater()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a write after the Remove: %v", err)
	}
}

// A SaveLater whose write fails is told once, whoever makes the write: its WriteLater, or a Save after it, which also
// returns its own failure.
func TestAFailedLaterWriteIsTold(t *testing.T) {
	r := testRegistry(t)
	a, err := r.Get("Fails")
	if err != nil {
		t.Fatal(err)
	}
	good := a.Path
	a.Path = filepath.Join(t.TempDir(), "missing", "Fails.json")
	var told []error
	failed := func(err error) { told = append(told, err) }
	if err := a.SaveLater(failed); err != nil {
		t.Fatal(err)
	}
	a.WriteLater()
	a.WriteLater()
	if len(told) != 1 {
		t.Errorf("told %d times, want once", len(told))
	}
	if err := a.SaveLater(failed); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(); err == nil {
		t.Error("the Save to a missing folder did not fail")
	}
	if len(told) != 2 {
		t.Errorf("told %d times after the Save, want 2", len(told))
	}
	a.Path = good
	a.Profile.Credits = 5
	if err := a.Save(); err != nil || savedCredits(t, good) != 5 {
		t.Errorf("a Save to the good path afterwards: %v", err)
	}
}

// Catches: a deleted name kept in other profiles' avoids, avoiders and players met, which a later list would load by name
// and make again. Unfriend takes it out of them too.
func TestUnfriendTakesANameOutOfTheAvoids(t *testing.T) {
	r, err := NewRegistry(t.TempDir(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	a.Profile.NoteMet("Gone", now)
	if _, err := a.Profile.AddAvoid("Gone", now); err != nil {
		t.Fatal(err)
	}
	a.Profile.NoteAvoidedBy("Gone", now)
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Unfriend("Gone"); err != nil || n != 0 {
		t.Fatalf("Unfriend: %d friends lists, %v", n, err)
	}
	if len(a.Profile.Avoids)+len(a.Profile.AvoidedBy)+len(a.Profile.Met) != 0 {
		t.Fatalf("left: avoids %v, avoided by %v, met %v", a.Profile.Avoids, a.Profile.AvoidedBy, a.Profile.Met)
	}
}

// A new name is a retail BattleTag's; an account made before that rule, with a longer name or a space, still opens.
func TestAnOldNameStillOpensThatANewAccountCannotTake(t *testing.T) {
	r := testRegistry(t)
	for _, old := range []string{"TestLongNameAccount1", "two words", "ab"} {
		if ValidNewName(old) == nil {
			t.Errorf("%q is taken as a new name", old)
		}
		handPut(t, r, old)
	}
	r.savedAt = time.Time{}
	for _, old := range []string{"TestLongNameAccount1", "two words", "ab"} {
		if !slices.Contains(r.AllSaved(), old) {
			t.Errorf("%q is not listed", old)
		}
		if a, err := r.Get(old); err != nil || a.Name != old {
			t.Errorf("%q does not open: %v", old, err)
		}
	}
}

// Catches: a lookup by the shown name or the BattleTag that opens every account, which then stay in memory, misses a player who was
// renamed, or reads the files again.
func TestALookupByTheShownNameOpensOnlyTheAccountItFinds(t *testing.T) {
	r := testRegistry(t)
	for name, shows := range map[string]string{"Ana": "Whatever", "Bob": "Bob", "Cid": "Cid"} {
		p := Default()
		p.PlayerName = shows
		if err := p.Save(filepath.Join(r.directory, name+".json")); err != nil {
			t.Fatal(err)
		}
	}
	r.ReadShown(t.Context())
	if len(r.shown) != 3 || len(r.byName) != 0 {
		t.Fatalf("%d names read, %d accounts opened", len(r.shown), len(r.byName))
	}
	for _, look := range []func() (*Account, error){
		func() (*Account, error) { return r.Shown("Nobody", 0) },
		func() (*Account, error) { return r.Shown("whatever", ID("Ana")) },
		func() (*Account, error) { return r.Tagged("Nobody#1234") },
	} {
		if a, err := look(); a != nil || err != nil || len(r.byName) != 0 {
			t.Errorf("found %v, %v with %d accounts opened", a, err, len(r.byName))
		}
	}
	if a, err := r.Tagged(BattleTag("whatever", ID("Ana"))); err != nil || a == nil || a.Name != "Ana" || len(r.byName) != 1 {
		t.Fatalf("Tagged: %v, %v with %d accounts opened", a, err, len(r.byName))
	}
	r.byName[key("Ana")].Profile.PlayerName = "Later"
	if a, _ := r.Shown("whatever", 0); a != nil {
		t.Errorf("%s is found by the name before", a.Name)
	}
	if a, _ := r.Shown("later", 0); a == nil || a.Name != "Ana" {
		t.Errorf("the renamed player is not found: %v", a)
	}
}
